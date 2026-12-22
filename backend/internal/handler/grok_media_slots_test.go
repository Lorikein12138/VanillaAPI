//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type grokMediaSlotsCache struct {
	testutil.StubConcurrencyCache
	mu                                             sync.Mutex
	accounts                                       map[string]int64
	users                                          map[string]int64
	acquired, released, userAcquired, userReleased int
	waiting, denied                                int
	full                                           bool
	queueFull                                      bool
	onWait                                         func()
	duplicateRelease                               bool
	peak                                           int
}

func (s *grokMediaSlotsCache) AcquireAccountSlot(_ context.Context, id int64, _ int, request string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.full || s.denied > 0 {
		if s.denied > 0 {
			s.denied--
		}
		return false, nil
	}
	s.accounts[request] = id
	s.acquired++
	if len(s.accounts) > s.peak {
		s.peak = len(s.accounts)
	}
	return true, nil
}

func (s *grokMediaSlotsCache) ReleaseAccountSlot(_ context.Context, _ int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.accounts[request]; !ok {
		s.duplicateRelease = true
	}
	delete(s.accounts, request)
	s.released++
	return nil
}

func (s *grokMediaSlotsCache) AcquireUserSlot(_ context.Context, id int64, _ int, request string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[request] = id
	s.userAcquired++
	return true, nil
}

func (s *grokMediaSlotsCache) ReleaseUserSlot(_ context.Context, _ int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[request]; !ok {
		s.duplicateRelease = true
	}
	delete(s.users, request)
	s.userReleased++
	return nil
}

func (s *grokMediaSlotsCache) IncrementAccountWaitCount(context.Context, int64, int) (bool, error) {
	s.mu.Lock()
	if s.queueFull {
		s.mu.Unlock()
		return false, nil
	}
	s.waiting++
	onWait := s.onWait
	s.mu.Unlock()
	if onWait != nil {
		onWait()
	}
	return true, nil
}

func (s *grokMediaSlotsCache) DecrementAccountWaitCount(context.Context, int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting--
	return nil
}

func (s *grokMediaSlotsCache) assertReleased(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Empty(t, s.accounts)
	require.Empty(t, s.users)
	require.Equal(t, s.acquired, s.released)
	require.Equal(t, s.userAcquired, s.userReleased)
	require.False(t, s.duplicateRelease)
	require.Zero(t, s.waiting)
}

type grokMediaSlotBindings struct {
	failPending bool
	testutil.StubGatewayCache
	owner     int64
	writes    int
	key       string
	billed    map[string]bool
	pending   map[string][]byte
	sourcesMu sync.Mutex
	sources   map[string]string
}

func (s *grokMediaSlotBindings) ClaimVideoSource(_ context.Context, source, token string, _ time.Duration) (bool, error) {
	s.sourcesMu.Lock()
	defer s.sourcesMu.Unlock()
	if s.sources == nil {
		s.sources = make(map[string]string)
	}
	if current := s.sources[source]; current != "" && current != token {
		return false, nil
	}
	s.sources[source] = token
	return true, nil
}

func (s *grokMediaSlotBindings) SetGrokVideoPendingBilling(_ context.Context, key string, body []byte, _ time.Duration) error {
	if s.failPending {
		return errors.New("pending unavailable")
	}
	if s.pending == nil {
		s.pending = make(map[string][]byte)
	}
	s.pending[key] = append([]byte(nil), body...)
	return nil
}
func (s *grokMediaSlotBindings) GetGrokVideoPendingBilling(_ context.Context, key string) ([]byte, error) {
	return s.pending[key], nil
}

func (s *grokMediaSlotBindings) GetSessionAccountID(_ context.Context, groupID int64, key string) (int64, error) {
	if groupID != 24 || key != s.key {
		return 0, service.ErrStickySessionNotFound
	}
	return s.owner, nil
}
func (s *grokMediaSlotBindings) SetSessionAccountID(_ context.Context, _ int64, key string, owner int64, _ time.Duration) error {
	s.key, s.owner = key, owner
	s.writes++
	return nil
}
func (s *grokMediaSlotBindings) RefreshSessionTTL(context.Context, int64, string, time.Duration) error {
	s.writes++
	return nil
}
func (s *grokMediaSlotBindings) DeleteSessionAccountID(context.Context, int64, string) error {
	s.writes++
	return nil
}

func (s *grokMediaSlotBindings) ClaimGrokVideoBilled(_ context.Context, key string, _ time.Duration) (bool, error) {
	if s.billed == nil {
		s.billed = make(map[string]bool)
	}
	if s.billed[key] {
		return false, nil
	}
	s.billed[key] = true
	return true, nil
}

type grokMediaSlotRepo struct {
	openAIImagesFailoverAccountRepo
	mismatch bool
}

func (r grokMediaSlotRepo) GetByID(ctx context.Context, id int64) (*service.Account, error) {
	if r.mismatch {
		return r.openAIImagesFailoverAccountRepo.GetByID(ctx, 2)
	}
	return r.openAIImagesFailoverAccountRepo.GetByID(ctx, id)
}

func (r grokMediaSlotRepo) UpdateExtra(context.Context, int64, map[string]any) error { return nil }

type grokMediaSlotUpstream struct {
	accounts []service.Account
	service.HTTPUpstream
	call  func(*http.Request, int64) (*http.Response, error)
	calls int
	usage *openAIWSUsageHandlerUsageLogRepoStub
}

func (u *grokMediaSlotUpstream) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	u.calls++
	return u.call(req, id)
}

type grokMediaSlotProber func(context.Context, int64) (bool, string, error)

func (p grokMediaSlotProber) ProbeMediaEligibility(ctx context.Context, id int64) (bool, string, error) {
	return p(ctx, id)
}

func newGrokMediaSlotHandler(t *testing.T, oauth, mismatch bool, platforms ...string) (*OpenAIGatewayHandler, *grokMediaSlotsCache, *grokMediaSlotBindings, *grokMediaSlotUpstream) {
	return newGrokMediaSlotHandlerWithBilling(t, oauth, mismatch, nil, platforms...)
}
func newGrokMediaSlotHandlerWithBilling(t *testing.T, oauth, mismatch bool, cache *service.BillingCacheService, platforms ...string) (*OpenAIGatewayHandler, *grokMediaSlotsCache, *grokMediaSlotBindings, *grokMediaSlotUpstream) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	accounts := make([]service.Account, 3)
	for i := range accounts {
		accounts[i] = service.Account{ID: int64(i + 1), Platform: service.PlatformGrok, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true, Concurrency: 50, Priority: i,
			GroupIDs: []int64{24}, Credentials: map[string]any{"api_key": "test-key", "access_token": "test-token"}}
		if len(platforms) > 0 {
			accounts[i].Platform = platforms[0]
			accounts[i].Credentials["base_url"] = "https://ark.cn-beijing.volces.com/api/v3"
			accounts[i].Credentials["openai_capabilities"] = []string{"seedance"}
		}
		if len(platforms) > 1 {
			accounts[i].Credentials["model_mapping"] = map[string]any{"channel-audio": "upstream-audio"}
		}
		if oauth {
			accounts[i].Type = service.AccountTypeOAuth
			accounts[i].Credentials["refresh_token"] = "test-refresh"
			accounts[i].Credentials["expires_at"] = time.Now().Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
		}
	}
	slots := &grokMediaSlotsCache{accounts: map[string]int64{}, users: map[string]int64{}}
	concurrency := service.NewConcurrencyService(slots)
	bindings := &grokMediaSlotBindings{owner: 1}
	upstream := &grokMediaSlotUpstream{accounts: accounts, call: func(*http.Request, int64) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"request_id":"task","status":"pending"}`))}, nil
	}}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.Scheduling.StickySessionWaitTimeout = 20 * time.Millisecond
	cfg.Gateway.Scheduling.StickySessionMaxWaiting = 3
	cfg.Gateway.OpenAIScheduler.StickyEscapeEnabled = true
	repo := grokMediaSlotRepo{openAIImagesFailoverAccountRepo: openAIImagesFailoverAccountRepo{accounts: accounts}, mismatch: mismatch}
	provider := service.NewGrokTokenProvider(repo, nil)
	if oauth {
		_, err := provider.GetAccessToken(context.Background(), &accounts[1])
		require.NoError(t, err)
	}
	upstream.usage = &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 10)}
	billingService := service.NewBillingService(cfg, nil)
	var channelService *service.ChannelService
	if len(platforms) > 1 {
		channelService = service.NewChannelService(&openAIWSUsageHandlerChannelRepoStub{channels: []service.Channel{{ID: 1, Name: "audio", Status: service.StatusActive, GroupIDs: []int64{24}, BillingModelSource: service.BillingModelSourceRequested, RestrictModels: true, AccountStatsPricingRules: []service.AccountStatsPricingRule{{GroupIDs: []int64{24}, Pricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"channel-audio"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.03), AudioReferenceVideoSecondPrice: new(0.09)}}}}, ModelMapping: map[string]map[string]string{service.PlatformOpenAI: {"audio-alias": "channel-audio"}}, ModelPricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"audio-alias"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}}}}, groupPlatforms: map[int64]string{24: service.PlatformOpenAI}}, nil, nil, nil, nil)
	}
	gateway := service.NewOpenAIGatewayService(repo, upstream.usage, nil, nil, nil, nil, bindings, cfg, nil, concurrency, billingService, nil, cache, upstream, &service.DeferredService{}, nil, provider, service.NewModelPricingResolver(channelService, billingService), channelService, nil, nil, nil)
	groupID := int64(24)
	require.NoError(t, gateway.BindGrokMediaVideoRequestAccount(context.Background(), &groupID, "task", 10, 20, 1))
	bindings.writes = 0
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	handler := NewOpenAIGatewayHandler(gateway, concurrency, billing, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
	return handler, slots, bindings, upstream
}

func grokMediaSlotContext(ctx context.Context, generation bool) (*gin.Context, *httptest.ResponseRecorder) {
	groupID := int64(24)
	method, path, body := http.MethodGet, "/v1/videos/task", ""
	if generation {
		method, path, body = http.MethodPost, "/v1/videos/generations", `{"model":"grok-imagine-video","prompt":"test","duration":6}`
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	if !generation {
		req.Header.Set("session-id", "unrelated-client-session")
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	c.Params = gin.Params{{Key: "request_id", Value: "task"}}
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{ID: 20, UserID: 10, GroupID: &groupID,
		Group: &service.Group{ID: groupID, Platform: service.PlatformGrok, AllowImageGeneration: true}, User: &service.User{ID: 10}})
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 10, Concurrency: 5})
	return c, w
}

func TestGrokMediaLookupSlotLifecycle(t *testing.T) {
	for _, scenario := range []string{"normal", "mismatch acquired", "mismatch wait", "full", "queue full", "cancel while waiting", "wait then acquired", "upstream error", "cancel", "panic"} {
		t.Run(scenario, func(t *testing.T) {
			h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, strings.HasPrefix(scenario, "mismatch"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "full" || scenario == "mismatch wait" || scenario == "queue full" || scenario == "cancel while waiting" {
				slots.full = true
			}
			if scenario == "queue full" {
				slots.queueFull = true
			}
			if scenario == "cancel while waiting" {
				slots.onWait = cancel
			}
			if scenario == "wait then acquired" {
				slots.denied = 1
			}
			original := upstream.call
			upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
				require.Equal(t, int64(1), id)
				switch scenario {
				case "upstream error":
					return nil, errors.New("upstream unavailable")
				case "cancel":
					cancel()
					return nil, context.Canceled
				case "panic":
					panic("test upstream panic")
				}
				return original(req, id)
			}
			for range 20 {
				c, w := grokMediaSlotContext(ctx, false)
				h.GrokVideoStatus(c)
				slots.assertReleased(t)
				if strings.HasPrefix(scenario, "mismatch") {
					require.Equal(t, 404, w.Code)
				}
				if scenario == "normal" || scenario == "wait then acquired" {
					require.Equal(t, 200, w.Code)
				}
				if scenario == "full" || scenario == "queue full" {
					require.Equal(t, http.StatusTooManyRequests, w.Code)
				}
			}
			require.Zero(t, bindings.writes, "lookups must preserve owner and TTL")
			if scenario == "mismatch acquired" {
				require.Equal(t, 20, slots.released)
			}
			if slots.full {
				require.Zero(t, slots.released)
				require.Zero(t, upstream.calls)
			}
			if scenario == "full" || strings.HasPrefix(scenario, "mismatch") {
				require.Zero(t, upstream.calls)
			}
			switch scenario {
			case "normal", "wait then acquired", "upstream error", "panic":
				require.Equal(t, 20, upstream.calls)
				require.Equal(t, 20, slots.released)
			case "cancel":
				require.Equal(t, 1, upstream.calls)
				require.Equal(t, 1, slots.released)
			}
		})
	}
}

func TestGrokMediaEligibilityReleasesBeforeSwitch(t *testing.T) {
	for _, scenario := range []string{"switch", "exhausted", "cancel during probe"} {
		t.Run(scenario, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandler(t, true, false)
			h.maxAccountSwitches = 1
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			probes := 0
			h.grokMediaEligibilityProber = grokMediaSlotProber(func(context.Context, int64) (bool, string, error) {
				probes++
				if scenario == "cancel during probe" {
					cancel()
					require.Eventually(t, func() bool { slots.mu.Lock(); defer slots.mu.Unlock(); return len(slots.accounts) == 0 }, time.Second, time.Millisecond)
				}
				if scenario == "switch" && probes == 2 {
					return true, "eligible", nil
				}
				return false, "billing_unobserved", errors.New("probe failed")
			})
			c, w := grokMediaSlotContext(ctx, true)
			h.GrokVideoGeneration(c)
			slots.assertReleased(t)
			require.Equal(t, 1, slots.peak, "rejected attempts must release before the next selection")
			if scenario == "switch" {
				events, _ := c.Get(service.OpsUpstreamErrorsKey)
				detail, err := json.Marshal(events)
				require.NoError(t, err)
				require.Equal(t, 200, w.Code, "body=%s probes=%d upstream=%d events=%s", w.Body.String(), probes, upstream.calls, detail)
				require.Equal(t, 1, upstream.calls)
			}
			if scenario == "exhausted" {
				require.Equal(t, 503, w.Code)
				require.Equal(t, 2, slots.released)
				require.Zero(t, upstream.calls)
			}
		})
	}
}

func TestGrokMediaVideoLookupOwnerIsolation(t *testing.T) {
	for _, other := range []string{"user", "api key", "group", "task"} {
		t.Run(other, func(t *testing.T) {
			h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, false)
			c, w := grokMediaSlotContext(context.Background(), false)
			key, ok := middleware2.GetAPIKeyFromContext(c)
			require.True(t, ok)
			switch other {
			case "user":
				c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 11, Concurrency: 5})
			case "api key":
				key.ID = 21
			case "group":
				groupID := int64(25)
				key.GroupID = &groupID
			case "task":
				c.Params = gin.Params{{Key: "request_id", Value: "other-task"}}
			}
			h.GrokVideoStatus(c)
			require.Equal(t, http.StatusNotFound, w.Code)
			slots.assertReleased(t)
			require.Zero(t, slots.acquired)
			require.Zero(t, upstream.calls)
			require.Zero(t, bindings.writes)
		})
	}
}

func TestGrokMediaVideoCompletionStillClaimsBillingOnce(t *testing.T) {
	h, _, bindings, _ := newGrokMediaSlotHandler(t, false, false)
	c, _ := grokMediaSlotContext(context.Background(), false)
	key, ok := middleware2.GetAPIKeyFromContext(c)
	require.True(t, ok)
	subject := middleware2.AuthSubject{UserID: 10, Concurrency: 5}
	result := &service.OpenAIForwardResult{ResponseID: "task", Model: "grok-imagine-video",
		VideoCount: 1, VideoDurationSeconds: 6}
	for i := range 20 {
		bill := prepareGrokVideoCompletionBilling(c.Request.Context(), h, zap.NewNop(), key, subject, "task", result)
		if i == 0 {
			require.NotNil(t, bill)
			require.Equal(t, service.StableGrokVideoBillingRequestID("task"), bill.RequestID)
		} else {
			require.Nil(t, bill)
		}
	}
	require.Len(t, bindings.billed, 1)
}

func TestGrokMediaVideoQuoteRejectsBeforePOST(t *testing.T) {
	for _, test := range []struct {
		name     string
		profit   bool
		duration string
		status   int
	}{
		{"missing_duration_tier", false, "6", http.StatusBadRequest},
		{"invalid_duration", false, "0", http.StatusBadRequest},
		{"all_profit_vetoed", true, "5", http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false)
			c, w := grokMediaSlotContext(t.Context(), true)
			key, _ := middleware2.GetAPIKeyFromContext(c)
			key.Group.ProfitControlEnabled = test.profit
			key.Group.RateMultiplier = 2
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{MaxDurationSeconds: new(5), PerRequestPrice: new(.1)}}}}
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/generations", strings.NewReader(`{"model":"grok-imagine-video","duration":`+test.duration+`}`))
			c.Request.Header.Set("Content-Type", "application/json")
			h.GrokVideoGeneration(c)
			require.Equal(t, test.status, w.Code, w.Body.String())
			require.Zero(t, upstream.calls)
			slots.assertReleased(t)
		})
	}
}

func TestGrokMediaVideoTaskDurableBeforePOST(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false)
	ledger := &testAudioLedger{transientBind: true, transientInsert: true}
	service.NewAudioTaskService(ledger, h.gatewayService, nil)
	c, w := grokMediaSlotContext(t.Context(), true)
	key, _ := middleware2.GetAPIKeyFromContext(c)
	key.Group.RateMultiplier = 1
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.1)}}}}
	call := upstream.call
	upstream.call = func(r *http.Request, id int64) (*http.Response, error) {
		require.NotNil(t, ledger.task, "no durable intent before POST")
		require.Empty(t, ledger.task.UpstreamID)
		require.Equal(t, id, ledger.task.AccountID)
		require.Empty(t, w.Body.String())
		return call(r, id)
	}
	h.GrokVideoGeneration(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "task", ledger.task.UpstreamID)
	require.Equal(t, "pending", ledger.task.State)
	require.Equal(t, 1, upstream.calls)
	slots.assertReleased(t)
}

func TestGrokMediaVideoQuoteAmbiguousCreateNeverReplays(t *testing.T) {
	for _, scenario := range []string{"eof", "accepted_error", "server_error"} {
		t.Run(scenario, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false)
			ledger := &testAudioLedger{}
			service.NewAudioTaskService(ledger, h.gatewayService, nil)
			c, w := grokMediaSlotContext(t.Context(), true)
			key, _ := middleware2.GetAPIKeyFromContext(c)
			key.Group.RateMultiplier = 1
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.1)}}}}
			upstream.call = func(*http.Request, int64) (*http.Response, error) {
				if scenario == "eof" {
					return nil, io.EOF
				}
				status, body := http.StatusBadGateway, `{"error":{"message":"upstream timeout"}}`
				if scenario == "accepted_error" {
					status, body = http.StatusTooManyRequests, `{"request_id":"task-accepted","error":{"message":"rate limited"}}`
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			h.GrokVideoGeneration(c)
			require.Equal(t, http.StatusBadGateway, w.Code, w.Body.String())
			require.Equal(t, 1, upstream.calls)
			require.NotNil(t, ledger.task)
			require.False(t, ledger.released)
			if scenario == "accepted_error" {
				require.Equal(t, "task-accepted", ledger.task.UpstreamID)
			} else {
				require.Empty(t, ledger.task.UpstreamID)
			}
			slots.assertReleased(t)
		})
	}
}

func TestGrokMediaVideoQuoteRejectedAttemptReleasesHoldBeforeRetry(t *testing.T) {
	for _, same := range []bool{true, false} {
		name := "switch"
		if same {
			name = "same_account"
		}
		t.Run(name, func(t *testing.T) {
			cache := newHandlerInflightCache(10)
			cfg := &config.Config{RunMode: config.RunModeStandard}
			cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
			billing := service.NewBillingCacheService(cache, &cachedBillingUserRepo{balance: 10}, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			h, slots, _, upstream := newGrokMediaSlotHandlerWithBilling(t, false, false, billing)
			ledger := &testAudioLedger{}
			service.NewAudioTaskService(ledger, h.gatewayService, nil)
			h.billingCacheService = billing
			c, w := grokMediaSlotContext(t.Context(), true)
			key, _ := middleware2.GetAPIKeyFromContext(c)
			key.Group.RateMultiplier = 1
			price := new(.1)
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: price}}}}
			var firstID int64
			var firstHold string
			upstream.call = func(req *http.Request, accountID int64) (*http.Response, error) {
				cache.mu.Lock()
				defer cache.mu.Unlock()
				require.Len(t, cache.res, 1)
				var id string
				var amount float64
				for id, amount = range cache.res {
				}
				if upstream.calls == 1 {
					firstHold, firstID = id, accountID
					require.Equal(t, .1, amount)
					*price = .2
					status, body := http.StatusUnprocessableEntity, `{"error":{"message":"failed to decode ModelInput"}}`
					if same {
						status, body = http.StatusTooManyRequests, `{"error":{"message":"The model is currently at capacity due to high demand"}}`
					}
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				require.NotEqual(t, firstHold, id)
				require.Equal(t, .2, amount)
				if same {
					require.Equal(t, firstID, accountID)
				} else {
					require.NotEqual(t, firstID, accountID)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"request_id":"accepted"}`))}, nil
			}
			h.GrokVideoGeneration(c)
			events, _ := c.Get(service.OpsUpstreamErrorsKey)
			require.Equal(t, 2, upstream.calls, "%s events=%v", w.Body.String(), events)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Equal(t, 1, cache.count())
			require.True(t, ledger.released)
			require.Len(t, ledger.tasks, 2)
			slots.assertReleased(t)
		})
	}
}

func TestGrokMediaVideoQuoteInsufficientBoundedBalance(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false)
	cache := newHandlerInflightCache(1)
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	billing := service.NewBillingCacheService(cache, &cachedBillingUserRepo{balance: 1}, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	h.billingCacheService = billing
	c, w := grokMediaSlotContext(t.Context(), true)
	key, _ := middleware2.GetAPIKeyFromContext(c)
	key.Group.RateMultiplier = 1
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, PerRequestPrice: new(.1), VideoRequestPriceTiers: []service.VideoRequestPriceTier{{MaxDurationSeconds: new(5), PerRequestPrice: new(.2)}}}}
	h.GrokVideoGeneration(c)
	require.Zero(t, upstream.calls, w.Body.String())
	require.NotEqual(t, http.StatusOK, w.Code)
	require.Zero(t, cache.count())
	slots.assertReleased(t)
}
