package upstreamrefusal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const configCacheTTL = 10 * time.Second

type cachedConfig struct {
	config Config
	expiry time.Time
	clock  sampledRedisClock
}

type Service struct {
	store    *redisStore
	cache    atomic.Pointer[cachedConfig]
	load     singleflight.Group
	saveMu   sync.Mutex
	lastWarn atomic.Int64
	life     context.Context
	cancel   context.CancelFunc
	workers  sync.WaitGroup
	queue    chan observation
}

func NewService(redisClient *redis.Client) *Service {
	life, cancel := context.WithCancel(context.Background())
	service := &Service{store: newRedisStore(redisClient), life: life, cancel: cancel, queue: make(chan observation, 128)}
	service.cache.Store(&cachedConfig{config: DefaultConfig()})
	for range 2 {
		service.workers.Go(func() {
			for {
				select {
				case <-life.Done():
					return
				case event := <-service.queue:
					service.write(life, event)
				}
			}
		})
	}
	subscription := service.store.read.Subscribe(life, configChannel)
	service.workers.Go(func() {
		defer func() { _ = subscription.Close() }()
		updates := subscription.Channel()
		for {
			select {
			case <-life.Done():
				return
			case update, ok := <-updates:
				if !ok {
					return
				}
				for cached := service.cache.Load(); cached != nil && cached.config.Version != update.Payload; cached = service.cache.Load() {
					if service.cache.CompareAndSwap(cached, &cachedConfig{config: cached.config, clock: cached.clock}) {
						break
					}
				}
			}
		}
	})
	return service
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.cancel()
	s.workers.Wait()
	readErr := s.store.read.Close()
	writeErr := s.store.write.Close()
	if readErr != nil {
		return readErr
	}
	return writeErr
}

func (s *Service) warn(operation string) {
	now := time.Now().Unix()
	previous := s.lastWarn.Load()
	if now-previous >= 30 && s.lastWarn.CompareAndSwap(previous, now) {
		slog.Warn("upstream refusal cooldown unavailable", "operation", operation)
	}
}

func (s *Service) snapshot(ctx context.Context) Config {
	return s.snapshotWithClock(ctx).config
}

func (s *Service) snapshotWithClock(ctx context.Context) *cachedConfig {
	if cached := s.cache.Load(); cached != nil && time.Now().Before(cached.expiry) {
		return cached
	}
	result := s.load.DoChan("config", func() (any, error) {
		previous := s.cache.Load()
		if previous != nil && time.Now().Before(previous.expiry) {
			return previous, nil
		}
		readCtx, cancel := context.WithTimeout(s.life, readTimeout)
		defer cancel()
		config, clock, err := s.store.load(readCtx, s.store.read)
		if err != nil {
			s.warn("read configuration")
			config = DefaultConfig()
		}
		next := &cachedConfig{config: config, clock: clock, expiry: time.Now().Add(configCacheTTL)}
		if !s.cache.CompareAndSwap(previous, next) {
			next = s.cache.Load()
		}
		return next, nil
	})
	select {
	case value := <-result:
		if cached, ok := value.Val.(*cachedConfig); ok && cached != nil {
			return cached
		}
	case <-ctx.Done():
	}
	return &cachedConfig{config: DefaultConfig()}
}

func (s *Service) GetConfig(ctx context.Context) (Config, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	config, _, err := s.store.load(ctx, s.store.write)
	return config, err
}

func (s *Service) SaveConfig(ctx context.Context, config Config) (Config, error) {
	if err := config.Validate(); err != nil {
		return Config{}, err
	}
	previous := config.Version
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Config{}, err
	}
	config.Version = hex.EncodeToString(nonce[:])
	config = config.normalized()
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	clock, err := s.store.save(ctx, previous, config)
	if err != nil {
		return Config{}, err
	}
	s.cache.Store(&cachedConfig{config: config, clock: clock, expiry: time.Now().Add(configCacheTTL)})
	return config.normalized(), nil
}

func (s *Service) List(ctx context.Context, offset, limit int) ([]ActiveRecord, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return s.store.active(ctx, offset, limit)
}

func (s *Service) Clear(ctx context.Context, id string) error {
	record, err := parseRecordID(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return s.store.clear(ctx, record)
}

func (s *Service) write(ctx context.Context, event observation) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.store.record(ctx, event)
	if err != nil {
		s.warn("record refusal")
		return
	}
	if len(result) == 2 && result[0] > 0 {
		slog.Info("upstream refusal observed", "user_id", event.user, "account_id", event.account,
			"group_id", event.group, "category", event.category, "count", result[0], "until_ms", result[1])
	}
}

func (s *Service) submit(event observation, stream bool) {
	if !stream {
		s.write(s.life, event)
		return
	}
	select {
	case s.queue <- event:
	default:
		s.warn("enqueue refusal")
	}
}

type Limited struct {
	Scope   string
	Seconds int64
}

func (e *Limited) Error() string {
	return fmt.Sprintf("Upstream refusal cooldown active. Retry in %d seconds.", e.Seconds)
}

func (e *Limited) RetryAfter() string {
	return strconv.FormatInt(e.Seconds, 10)
}

func (e *Limited) Unwrap() error {
	return infraerrors.Forbidden("UPSTREAM_REFUSAL_COOLDOWN", e.Error()).WithMetadata(map[string]string{
		"retry_after": e.RetryAfter(), "scope": e.Scope,
	})
}

func limit(scope string, remaining time.Duration) *Limited {
	if remaining <= 0 {
		return nil
	}
	seconds := int64(remaining / time.Second)
	if remaining%time.Second != 0 {
		seconds++
	}
	return &Limited{Scope: scope, Seconds: seconds}
}

func (s *Service) CheckSite(ctx context.Context, user int64) *Limited {
	if s == nil || user <= 0 {
		return nil
	}
	config := s.snapshot(ctx)
	if config.Mode != ModeEnforce || slices.Contains(config.ExemptUserIDs, user) || slices.Contains(config.SiteExemptUsers, user) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	remaining, err := s.store.site(ctx, user)
	if err != nil {
		s.warn("read site cooldown")
		return nil
	}
	return limit(ScopeSite, remaining)
}

// DeferUserWaitHeartbeat leaves the response headers available for a local
// cooldown decision made after the user slot has been acquired.
func (s *Service) DeferUserWaitHeartbeat(ctx context.Context, user int64) bool {
	if s == nil || user <= 0 {
		return false
	}
	config := s.snapshot(ctx)
	return config.Mode == ModeEnforce && !slices.Contains(config.ExemptUserIDs, user)
}

type contextKey uint8

const serviceKey contextKey = iota

func WithService(ctx context.Context, s *Service) context.Context {
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, serviceKey, s)
}

func FromContext(ctx context.Context) *Service {
	s, _ := ctx.Value(serviceKey).(*Service)
	return s
}

type Candidates struct {
	deadlines localDeadlines
	config    Config
	earliest  time.Duration
	scope     string
}

func (s *Service) Candidates(ctx context.Context, user, group int64) *Candidates {
	if s == nil || user <= 0 {
		return nil
	}
	config := s.snapshot(ctx)
	if config.Mode != ModeEnforce || slices.Contains(config.ExemptUserIDs, user) ||
		(len(config.GroupIDs) != 0 && !slices.Contains(config.GroupIDs, group)) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	local, err := s.store.local(ctx, user)
	if err != nil {
		s.warn("read local cooldown")
		return nil
	}
	if len(local.scores) == 0 {
		return nil
	}
	return &Candidates{deadlines: local, config: config}
}

func (c *Candidates) deadline(account, group int64) (time.Duration, string) {
	if c == nil || (len(c.config.GroupIDs) != 0 && !slices.Contains(c.config.GroupIDs, group)) {
		return 0, ""
	}
	var remaining time.Duration
	if len(c.config.AccountIDs) == 0 || slices.Contains(c.config.AccountIDs, account) {
		remaining = c.deadlines.scores["account:"+strconv.FormatInt(account, 10)]
	}
	scope := ScopeAccount
	if groupRemaining := c.deadlines.scores["group:"+strconv.FormatInt(group, 10)]; groupRemaining > remaining {
		remaining, scope = groupRemaining, ScopeGroup
	}
	if remaining <= time.Since(c.deadlines.now) {
		return 0, ""
	}
	return remaining, scope
}

func (c *Candidates) Blocks(account, group int64) bool {
	remaining, _ := c.deadline(account, group)
	return remaining > 0
}

func (c *Candidates) Skip(account, group int64) bool {
	remaining, scope := c.deadline(account, group)
	if remaining == 0 {
		return false
	}
	if c.earliest == 0 || remaining < c.earliest {
		c.earliest, c.scope = remaining, scope
	}
	return true
}

func (c *Candidates) Failure() *Limited {
	if c == nil || c.earliest == 0 {
		return nil
	}
	return limit(c.scope, max(time.Millisecond, c.earliest-time.Since(c.deadlines.now)))
}
