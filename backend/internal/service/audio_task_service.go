package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
)

const (
	audioPending = "pending" // waiting for a trustworthy upstream observation
	audioReady   = "ready"   // duration frozen, safe to retry without contacting upstream
	audioSettled = "settled"
	audioFailed  = "failed"
)

var errAudioTaskConflict = errors.New("audio task identity or terminal state conflict")

// AudioTaskSnapshot is an explicit allowlist. Never serialize Account, APIKey,
// the original payload, a result URL, or upstream headers into the task ledger.
type AudioTaskSnapshot struct {
	WorkbenchJobID                            string             `json:",omitempty"`
	Video                                     *VideoTaskSnapshot `json:",omitempty"`
	ReconciliationID                          string
	Quote                                     GrokVideoPendingBilling
	SubscriptionID                            int64
	GroupPlatform, QuotaPlatform, AccountType string
	KeyQuota, KeyRate5h, KeyRate1d, KeyRate7d float64
	AccountQuota, AccountDaily, AccountWeekly float64
	InboundEndpoint, UpstreamEndpoint         string
	RequestHash, OriginHash                   string
	UserAgent, IPAddress, SessionID           string
	SyncBillingRequestID                      string
}

type AudioTask struct {
	ID, UpstreamID, PublicID, State      string
	UserID, APIKeyID, GroupID, AccountID int64
	DurationMS                           int64
	Snapshot                             AudioTaskSnapshot
}

// WorkbenchMediaState gates only private workbench jobs. The ordinary API
// retains the existing settlement path, including its synchronous responses.
type WorkbenchMediaState string

const (
	WorkbenchMediaWaiting WorkbenchMediaState = "waiting"
	WorkbenchMediaReady   WorkbenchMediaState = "ready"
	WorkbenchMediaSettled WorkbenchMediaState = "settled"
	WorkbenchMediaDiscard WorkbenchMediaState = "discard"
)

type AudioTaskRepository interface {
	WorkbenchReceipt(context.Context, *AudioTask) (WorkbenchMediaState, error)
	FindVideo(context.Context, string, string, int64, int64, int64) (*AudioTask, error)
	VideoIdentityOccupied(context.Context, string, string, int64) (bool, error)
	FindVideoReference(context.Context, string) (*AudioTask, error)
	SaveVideo(context.Context, string, VideoTaskChange) (*AudioTask, error)
	Insert(context.Context, *AudioTask) (bool, error)
	Get(context.Context, string) (*AudioTask, error)
	GetByUpstreamIdentity(context.Context, *AudioTask) (*AudioTask, error)
	ClaimDue(context.Context) (*AudioTask, error)
	Transition(ctx context.Context, id, from, to string, durationMS int64) (*AudioTask, error)
	SyncReservation(ctx context.Context, id string, update func(terminal bool, additional *TaskInflightReservation) error) error
}

type AudioTaskService struct {
	repo    AudioTaskRepository
	gateway *OpenAIGatewayService
	keys    *APIKeyService
	cancel  context.CancelFunc
	workers sync.WaitGroup
}

func NewAudioTaskService(repo AudioTaskRepository, gateway *OpenAIGatewayService, keys *APIKeyService) *AudioTaskService {
	s := &AudioTaskService{repo: repo, gateway: gateway, keys: keys}
	gateway.audioTasks = s
	return s
}

func (s *OpenAIGatewayService) AudioTasks() *AudioTaskService { return s.audioTasks }

// Colon is valid in a URL path segment but prohibited by the upstream ID
// guard. No queryable native video ID can overlap this public namespace.
const audioTaskPublicKeyPrefix = "seedance:va-audio:"

func isAudioTaskPublicKey(id string) bool {
	if !strings.HasPrefix(id, audioTaskPublicKeyPrefix) {
		return false
	}
	_, err := uuid.Parse(strings.TrimPrefix(id, audioTaskPublicKeyPrefix))
	return err == nil
}

func (s *AudioTaskService) Lookup(ctx context.Context, id string, userID, keyID int64, groupID *int64) (*AudioTask, error) {
	if s == nil || !isAudioTaskPublicKey(id) {
		return nil, nil
	}
	t, err := s.repo.Get(ctx, id)
	if err != nil || t == nil {
		return nil, err
	}
	if t.ID != id || t.UserID != userID || t.APIKeyID != keyID || t.GroupID != derefGroupID(groupID) {
		return nil, errAudioTaskConflict
	}
	return t, nil
}

type audioTaskContextKey struct{}

func WithAudioTask(ctx context.Context, task *AudioTask) context.Context {
	return context.WithValue(ctx, audioTaskContextKey{}, task)
}

func audioTaskOrigin(a *Account) string {
	return HashUsageRequestPayload([]byte(strings.TrimRight(strings.TrimSpace(a.GetCredential("base_url")), "/")))
}

// Persist only the ordinary usage log fields, bounded to the existing schema.
// Drop injected control characters and any value containing the actual keys.
func audioTaskLogField(value string, maxLen int, key *APIKey, account *Account) string {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxLen || strings.ContainsFunc(value, unicode.IsControl) {
		return ""
	}
	for _, secret := range []string{key.Key, account.GetCredential("api_key")} {
		if secret != "" && strings.Contains(value, secret) {
			return ""
		}
	}
	return value
}

func newMediaTask(in *OpenAIRecordUsageInput, id string, q GrokVideoPendingBilling) *AudioTask {
	key, account := in.APIKey, in.Account
	t := &AudioTask{
		ID: id, State: audioPending,
		UserID: key.UserID, APIKeyID: key.ID, GroupID: *key.GroupID, AccountID: account.ID,
		Snapshot: AudioTaskSnapshot{
			WorkbenchJobID:   key.WorkbenchJobID,
			ReconciliationID: uuid.NewString(),
			Quote:            q, GroupPlatform: key.Group.Platform, QuotaPlatform: in.QuotaPlatform, AccountType: account.Type,
			KeyQuota: key.Quota, KeyRate5h: key.RateLimit5h, KeyRate1d: key.RateLimit1d, KeyRate7d: key.RateLimit7d,
			AccountQuota: account.GetQuotaLimit(), AccountDaily: account.GetQuotaDailyLimit(), AccountWeekly: account.GetQuotaWeeklyLimit(),
			InboundEndpoint: in.InboundEndpoint, UpstreamEndpoint: in.UpstreamEndpoint,
			RequestHash: in.RequestPayloadHash, OriginHash: audioTaskOrigin(account),
			UserAgent: audioTaskLogField(in.UserAgent, 512, key, account),
			SessionID: audioTaskLogField(sanitizeSessionID(in.SessionID), maxPersistedSessionIDLength, key, account),
		},
	}
	if clientIP := net.ParseIP(in.IPAddress); clientIP != nil {
		t.Snapshot.IPAddress = clientIP.String()
	}
	if key.Group.IsSubscriptionType() && in.Subscription != nil {
		t.Snapshot.SubscriptionID = in.Subscription.ID
	}

	return t
}

// Accept persists both queued tasks and synchronous successes before any client
// delivery. Only an acknowledged insert transfers ownership of the Redis holds.
func (s *AudioTaskService) Accept(ctx context.Context, in *OpenAIRecordUsageInput, maxMS int64, hold *InflightReservation) error {
	if s == nil {
		return errors.New("audio task ledger unavailable")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	key, account, result := in.APIKey, in.Account, in.Result
	if key.Group == nil || key.GroupID == nil || *key.GroupID <= 0 || key.UserID != in.User.ID || key.ID <= 0 || account.ID <= 0 {
		return errAudioTaskConflict
	}
	q := GrokVideoPendingBilling{
		Model: result.Model, OriginalModel: in.OriginalModel, BillingModel: result.BillingModel, UpstreamModel: result.UpstreamModel,
		AudioGeneration: result.AudioGeneration, AudioReferenceVideo: result.AudioReferenceVideo,
		AudioChannelMappedModel: result.AudioChannelMappedModel, AudioMaxDurationMS: maxMS,
		AudioQuotedUnitPrice: result.AudioQuotedUnitPrice, AudioQuotedStatsPrice: result.AudioQuotedStatsPrice,
		AudioQuotedMultiplier: result.AudioQuotedMultiplier, AudioQuotedAccountMultiplier: result.AudioQuotedAccountMultiplier,
		CreatedAt: in.PricingAt.UTC().Format(time.RFC3339Nano),
	}
	if !q.ValidAudioBillingSnapshot() || q.OriginalModel == "" || q.UpstreamModel == "" || q.AudioChannelMappedModel == "" {
		return errAudioTaskConflict
	}
	t := newMediaTask(in, result.ResponseID, q)
	if result.AudioDurationMS > 0 {
		if result.AudioDurationMS > maxMS || !strings.HasPrefix(result.RequestID, "seedance-audio:") || len(result.RequestID) > 255 {
			return errAudioTaskConflict
		}
		// Keep the synchronous usage billing ID compatible with its existing
		// (request_id, api_key_id) scope, while isolating the global ledger key.
		t.Snapshot.SyncBillingRequestID = result.RequestID
		t.ID = "seedance-audio-sync:" + HashUsageRequestPayload([]byte(fmt.Sprintf("%d:%d:%s", t.UserID, t.APIKeyID, result.RequestID)))
		t.State, t.DurationMS = audioReady, result.AudioDurationMS
	} else {
		if !strings.HasPrefix(t.ID, "seedance:") || !isSafeUpstreamPathSegment(strings.TrimPrefix(t.ID, "seedance:")) {
			return errAudioTaskConflict
		}
		t.UpstreamID = strings.TrimPrefix(t.ID, "seedance:")
		t.ID = audioTaskPublicKeyPrefix + uuid.NewString()
	}
	t.Snapshot.Quote.AudioReservation = hold.SnapshotForTask()
	inserted, err := s.repo.Insert(ctx, t)
	if err != nil {
		// Retry only the ledger write. Never repeat the upstream POST.
		inserted, err = s.repo.Insert(ctx, t)
		if err != nil {
			return err
		}
	}
	if !inserted {
		var existing *AudioTask
		if t.UpstreamID != "" {
			existing, err = s.repo.GetByUpstreamIdentity(ctx, t)
		} else {
			existing, err = s.repo.Get(ctx, t.ID)
		}
		if err != nil || existing == nil || existing.AccountID != t.AccountID || existing.UserID != t.UserID ||
			existing.APIKeyID != t.APIKeyID || existing.GroupID != t.GroupID || existing.UpstreamID != t.UpstreamID ||
			existing.Snapshot.SyncBillingRequestID != t.Snapshot.SyncBillingRequestID ||
			existing.Snapshot.OriginHash != t.Snapshot.OriginHash || existing.Snapshot.RequestHash != t.Snapshot.RequestHash ||
			(t.State == audioReady && existing.DurationMS != t.DurationMS) {
			return errAudioTaskConflict
		}
		t = existing
	}
	if hold != nil && t.Snapshot.Quote.AudioReservation != nil && t.Snapshot.Quote.AudioReservation.RequestID == hold.requestID {
		hold.DetachForTask()
		if err := s.syncReservation(ctx, t); err != nil {
			slog.Warn("audio task reservation refresh deferred", "account_id", t.AccountID)
		}
	}
	if t.State == audioReady {
		// The immutable success and exact charge are already durable. There
		// is no separate collection endpoint for synchronous audio. Returning
		// an error here would prompt a new POST for an already billable result.
		if err := s.settle(ctx, t); err != nil {
			slog.Warn("durable audio task settlement deferred", "account_id", t.AccountID)
		}
	}
	if t.State == audioFailed {
		return errAudioTaskConflict
	}
	if t.UpstreamID != "" {
		result.ResponseID = t.ID
		if err := rewriteSeedanceAudioTaskID(result, t.ID); err != nil {
			return err
		}
	}
	return nil
}

// Observe receives only identity-checked responses from ForwardSeedance. The
// first confirmed terminal observation wins. Unknown status, timeout or DELETE
// acknowledgement alone never releases a reservation.
func (s *AudioTaskService) Observe(ctx context.Context, t *AudioTask, result *OpenAIForwardResult) error {
	if t == nil || result == nil || !result.AudioGeneration {
		return errAudioTaskConflict
	}
	state := audioFailed
	if !result.AudioTaskTerminal {
		if result.AudioDurationMS == 0 {
			return nil
		}
		if result.AudioDurationMS < 0 || result.AudioDurationMS > t.Snapshot.Quote.AudioMaxDurationMS {
			return errAudioTaskConflict
		}
		state = audioReady
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	current, err := s.repo.Transition(ctx, t.ID, audioPending, state, result.AudioDurationMS)
	if err != nil {
		return err
	}
	if current == nil || current.DurationMS != result.AudioDurationMS ||
		(current.State != state && (state != audioReady || current.State != audioSettled)) {
		return errAudioTaskConflict
	}
	return s.settle(ctx, current)
}

func (s *AudioTaskService) abandonWorkbench(ctx context.Context, t *AudioTask) error {
	current, err := s.repo.Transition(ctx, t.ID, t.State, audioFailed, 0)
	if err != nil {
		return err
	}
	if current == nil || current.State != audioFailed {
		return errAudioTaskConflict
	}
	return s.syncReservation(ctx, current)
}

func (s *AudioTaskService) settle(ctx context.Context, t *AudioTask) error {
	if t.State == audioReady {
		paid := false
		if t.Snapshot.WorkbenchJobID != "" {
			state, err := s.repo.WorkbenchReceipt(ctx, t)
			if err != nil {
				return err
			}
			switch state {
			case WorkbenchMediaWaiting:
				// The private worker still needs the response to import the files.
				return nil
			case WorkbenchMediaDiscard:
				return s.abandonWorkbench(ctx, t)
			case WorkbenchMediaSettled:
				paid = true
			case WorkbenchMediaReady:
			default:
				return errAudioTaskConflict
			}
		}
		if !paid {
			if err := s.record(ctx, t); err != nil {
				return err
			}
		}
		// The deduplicated observer can win the race to this point before the
		// original writer updates Redis (or after it crashed post-commit).
		// Force the next admission to see committed usage before releasing.
		if err := s.invalidateBillingCache(ctx, t); err != nil {
			return err
		}
		current, err := s.repo.Transition(ctx, t.ID, audioReady, audioSettled, t.DurationMS)
		if err != nil {
			return err
		}
		if current == nil || current.State != audioSettled || current.DurationMS != t.DurationMS {
			return errAudioTaskConflict
		}
	}
	if t.State == audioPending {
		return errAudioTaskConflict
	}
	// The charge (or failure) is already durable. An unsuccessful release
	// stays on the due index for the worker and must not trigger a new charge.
	return s.syncReservation(ctx, t)
}

func (s *AudioTaskService) invalidateBillingCache(ctx context.Context, t *AudioTask) error {
	cache := s.gateway.billingCacheService
	if cache == nil {
		return nil
	}
	var err error
	if s.gateway.cfg == nil || s.gateway.cfg.RunMode != config.RunModeSimple {
		if t.Snapshot.SubscriptionID > 0 {
			err = cache.InvalidateSubscription(ctx, t.UserID, t.GroupID)
		} else {
			err = cache.InvalidateUserBalance(ctx, t.UserID)
		}
	}
	if t.Snapshot.KeyRate5h > 0 || t.Snapshot.KeyRate1d > 0 || t.Snapshot.KeyRate7d > 0 {
		err = errors.Join(err, cache.InvalidateAPIKeyRateLimit(ctx, t.APIKeyID))
	}
	return err
}

// Reconstruct only frozen billing inputs, so repricing, group changes and
// credential rotation cannot change a retry's financial identity.
func (s *AudioTaskService) record(ctx context.Context, t *AudioTask) error {
	p, q := t.Snapshot, t.Snapshot.Quote
	var rate float64
	if p.Video != nil {
		if p.Video.Observation == nil || p.Video.Observation.Count <= 0 || p.Video.Quote.AccountID != t.AccountID {
			return errAudioTaskConflict
		}
		rate = p.Video.Quote.Input.RateMultiplier
	} else {
		if !q.ValidAudioBillingSnapshot() || t.DurationMS <= 0 || t.DurationMS > q.AudioMaxDurationMS {
			return errAudioTaskConflict
		}
		rate = *q.AudioQuotedMultiplier
	}
	if s.gateway.usageBillingRepo == nil && (s.gateway.cfg == nil || s.gateway.cfg.RunMode != config.RunModeSimple) {
		return errors.New("durable media billing unavailable")
	}
	user := &User{ID: t.UserID}
	if s.gateway.balanceNotifyService != nil && s.gateway.userRepo != nil {
		// Reload notification preferences without persisting personal data.
		if current, err := s.gateway.userRepo.GetByID(ctx, t.UserID); err == nil && current != nil && current.ID == t.UserID {
			user = current
		}
	}
	group := &Group{ID: t.GroupID, Platform: p.GroupPlatform, RateMultiplier: rate}
	key := &APIKey{ID: t.APIKeyID, UserID: t.UserID, User: user, GroupID: &group.ID, Group: group,
		WorkbenchJobID: p.WorkbenchJobID,
		Quota:          p.KeyQuota, RateLimit5h: p.KeyRate5h, RateLimit1d: p.KeyRate1d, RateLimit7d: p.KeyRate7d}
	if key.Quota > 0 {
		// Needed only for auth-cache invalidation on quota exhaustion. The
		// billing repository still charges the owner after a key is deleted.
		live, err := s.keys.GetByID(ctx, t.APIKeyID)
		if err != nil && !errors.Is(err, ErrAPIKeyNotFound) {
			return err
		}
		if err == nil {
			if live == nil || live.UserID != t.UserID {
				return errAudioTaskConflict
			}
			key.Key = live.Key
		}
	}
	account := &Account{ID: t.AccountID, Type: p.AccountType, Platform: PlatformOpenAI, RateMultiplier: q.AudioQuotedAccountMultiplier,
		Extra: map[string]any{"quota_limit": p.AccountQuota, "quota_daily_limit": p.AccountDaily, "quota_weekly_limit": p.AccountWeekly}}
	var subscription *UserSubscription
	if p.SubscriptionID > 0 {
		group.SubscriptionType = SubscriptionTypeSubscription
		subscription = &UserSubscription{ID: p.SubscriptionID, UserID: t.UserID, GroupID: t.GroupID}
	}
	if v := p.Video; v != nil {
		account.Platform = v.AccountPlatform
		account.RateMultiplier = &v.Quote.AccountMultiplier
		group.DailyLimitUSD, group.WeeklyLimitUSD, group.MonthlyLimitUSD = v.DailyLimit, v.WeeklyLimit, v.MonthlyLimit
		return s.recordVideo(ctx, t, &OpenAIRecordUsageInput{
			APIKey: key, User: user, Account: account, Subscription: subscription,
			APIKeyService: s.keys, RequestPayloadHash: p.RequestHash, PricingAt: v.Quote.Input.PricingAt, QuotaPlatform: p.QuotaPlatform,
			InboundEndpoint: p.InboundEndpoint, UpstreamEndpoint: p.UpstreamEndpoint, IPAddress: p.IPAddress,
			ChannelUsageFields: ChannelUsageFields{OriginalModel: v.Quote.OriginalModel, ChannelMappedModel: v.Quote.ChannelMappedModel},
		})
	}
	pricingAt, err := time.Parse(time.RFC3339Nano, q.CreatedAt)
	if err != nil {
		return err
	}
	result := &OpenAIForwardResult{
		Model: q.Model, BillingModel: q.BillingModel, UpstreamModel: q.UpstreamModel, RequestID: t.ID,
		AudioGeneration: true, AudioDurationMS: t.DurationMS, AudioReferenceVideo: q.AudioReferenceVideo,
		AudioQuotedUnitPrice: q.AudioQuotedUnitPrice, AudioQuotedStatsPrice: q.AudioQuotedStatsPrice,
		AudioQuotedMultiplier: q.AudioQuotedMultiplier, AudioQuotedAccountMultiplier: q.AudioQuotedAccountMultiplier,
		Duration: min(GrokVideoE2EDuration(q.CreatedAt, time.Now()), math.MaxInt32*time.Millisecond),
	}
	payloadHash := p.RequestHash
	if t.UpstreamID != "" {
		result.RequestID = "seedance-audio:task:" + strings.TrimPrefix(t.ID, "seedance:")
		payloadHash = HashUsageRequestPayload([]byte(t.ID))
	} else {
		if p.SyncBillingRequestID == "" {
			return errAudioTaskConflict
		}
		result.RequestID = p.SyncBillingRequestID
	}
	return s.gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result: result, APIKey: key, User: user, Account: account, Subscription: subscription,
		APIKeyService: s.keys, RequestPayloadHash: payloadHash, PricingAt: pricingAt, QuotaPlatform: p.QuotaPlatform,
		InboundEndpoint: p.InboundEndpoint, UpstreamEndpoint: p.UpstreamEndpoint,
		UserAgent: p.UserAgent, IPAddress: p.IPAddress, SessionID: p.SessionID,
		ChannelUsageFields: ChannelUsageFields{OriginalModel: q.OriginalModel, ChannelMappedModel: q.AudioChannelMappedModel},
	})
}

func (s *AudioTaskService) syncReservation(ctx context.Context, t *AudioTask) error {
	ctx, cancel := context.WithTimeout(ctx, inflightReservationRenewTimeout)
	defer cancel()
	return s.repo.SyncReservation(ctx, t.ID, func(terminal bool, additional *TaskInflightReservation) error {
		cache := s.gateway.billingCacheService
		return errors.Join(cache.syncAudioReservation(ctx, t.Snapshot.Quote.AudioReservation, terminal), cache.syncAudioReservation(ctx, additional, terminal))
	})
}

// RunOnce is shared by all worker instances. Only pending rows may issue a
// GET. No recovery path has the request body or issues a creation request.
func (s *AudioTaskService) RunOnce(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	t, err := s.repo.ClaimDue(ctx)
	if err != nil || t == nil {
		return false, err
	}
	report := func(reason string) {
		if GrokVideoE2EDuration(t.Snapshot.Quote.CreatedAt, time.Now()) >= time.Hour {
			// This random reference is searchable in snapshot->>'ReconciliationID'
			// without logging upstream IDs, credentials, URLs or raw errors.
			slog.Warn("unresolved media task", "task_ref", t.Snapshot.ReconciliationID, "account_id", t.AccountID, "state", t.State, "reason", reason)
		}
	}
	if t.State == audioSettled || t.State == audioFailed {
		err = s.syncReservation(ctx, t)
		if err != nil {
			report("reservation_release_failed")
		}
		return true, err
	}
	if v := t.Snapshot.Video; v != nil && v.Preparing {
		// An insert can commit without its acknowledgement. Only an armed
		// attempt can issue a POST. Cancel an abandoned preparation by CAS.
		current, e := s.saveVideo(ctx, t, VideoTaskChange{AbortPreparation: true})
		if e != nil {
			return true, e
		}
		return true, s.syncReservation(ctx, current)
	}
	if t.State == audioPending && t.Snapshot.WorkbenchJobID != "" {
		state, err := s.repo.WorkbenchReceipt(ctx, t)
		if err != nil {
			return true, err
		}
		if state == WorkbenchMediaDiscard {
			return true, s.abandonWorkbench(ctx, t)
		}
	}
	renewErr := s.syncReservation(ctx, t)
	if t.State == audioReady {
		err = errors.Join(renewErr, s.settle(ctx, t))
		if err != nil {
			report("settlement_retry_failed")
		}
		return true, err
	}
	if t.Snapshot.Video != nil && t.UpstreamID == "" {
		if id := t.Snapshot.Video.CandidateID; id != "" && !t.Snapshot.Video.CandidateSourceConflict {
			_, e := s.AcceptVideo(ctx, t, id)
			if e != nil {
				report("video_binding_failed")
			}
			return true, errors.Join(e, renewErr)
		}
		report("unknown_create_outcome")
		return true, renewErr
	}
	account, err := s.gateway.accountRepo.GetByID(ctx, t.AccountID)
	if err != nil || account == nil || account.ID != t.AccountID {
		report("account_unavailable")
		return true, fmt.Errorf("media task account unavailable")
	}
	if t.Snapshot.Video != nil {
		err = errors.Join(renewErr, s.pollVideo(ctx, t, account))
		if err != nil {
			report("video_status_or_settlement_failed")
		}
		return true, err
	}
	result, err := s.gateway.ForwardSeedance(WithAudioTask(ctx, t), nil, account, SeedanceEndpointStatus, t.ID, nil)
	if err != nil {
		report("upstream_status_unavailable_or_invalid")
		return true, errors.Join(renewErr, err)
	}
	err = errors.Join(renewErr, s.Observe(ctx, t, result))
	if err != nil {
		report("observation_or_renewal_failed")
	} else if !result.AudioTaskTerminal && result.AudioDurationMS == 0 {
		report("awaiting_terminal_status")
	}
	return true, err
}

func (s *AudioTaskService) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	for range 2 {
		s.workers.Go(func() {
			for ctx.Err() == nil {
				found, err := s.RunOnce(ctx)
				if err != nil && ctx.Err() == nil {
					// Upstream errors can include sensitive URLs and headers.
					slog.Warn("media task reconciliation deferred", "error_type", fmt.Sprintf("%T", err))
				}
				if !found {
					select {
					case <-ctx.Done():
						return
					case <-time.After(2 * time.Second):
					}
				}
			}
		})
	}
}

func (s *AudioTaskService) Stop() {
	if s.cancel != nil {
		s.cancel()
		s.workers.Wait()
	}
}
