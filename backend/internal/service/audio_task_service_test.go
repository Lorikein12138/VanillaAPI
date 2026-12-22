//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deletedAudioTaskKey struct{ APIKeyRepository }

type exhaustedAudioTaskKey struct{ APIKeyRepository }

func (exhaustedAudioTaskKey) GetByID(_ context.Context, id int64) (*APIKey, error) {
	return &APIKey{ID: id, UserID: 1, Key: "test-key", Status: StatusAPIKeyQuotaExhausted}, nil
}

func (deletedAudioTaskKey) GetByID(context.Context, int64) (*APIKey, error) {
	return nil, ErrAPIKeyNotFound
}

func TestAudioTaskRemovedKeyDoesNotCancelBalanceCharge(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	gateway := newOpenAIRecordUsageServiceForTest(logs, nil, nil, nil)
	charges := &simpleModeUsageBillingRepoStub{}
	gateway.usageBillingRepo = charges
	cache := newMemInflightCache(100)
	gateway.billingCacheService = newInflightSvc(t, cache, 60)
	svc := NewAudioTaskService(nil, gateway, &APIKeyService{apiKeyRepo: deletedAudioTaskKey{}})
	task := &AudioTask{ID: "seedance-audio-sync:owner-scoped", State: audioReady, UserID: 1, APIKeyID: 2, GroupID: 3, AccountID: 4, DurationMS: 10500,
		Snapshot: AudioTaskSnapshot{
			SyncBillingRequestID: "seedance-audio:4:generated",
			GroupPlatform:        PlatformOpenAI, QuotaPlatform: PlatformOpenAI, AccountType: AccountTypeAPIKey, KeyQuota: 100,
			Quote: GrokVideoPendingBilling{
				Model: "alias", OriginalModel: "public", UpstreamModel: "upstream", BillingModel: "priced", AudioChannelMappedModel: "mapped",
				AudioGeneration: true, AudioMaxDurationMS: 360000, CreatedAt: GrokVideoPendingCreatedAtNow(),
				AudioQuotedUnitPrice: new(0.0375), AudioQuotedStatsPrice: new(0.03), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0),
			},
		}}
	require.NoError(t, svc.record(t.Context(), task))
	require.Len(t, charges.cmds, 1)
	require.InDelta(t, 0.39375, charges.cmds[0].BalanceCost, 1e-9)
	require.Zero(t, cache.deducts.Load())
	require.Equal(t, "seedance-audio:4:generated", logs.lastLog.RequestID)
}

func TestAudioTaskRetryAfterBillingCommit(t *testing.T) {
	for _, subscriptionID := range []int64{0, 99} {
		logs := &openAIRecordUsageLogRepoStub{err: errors.New("log write interrupted")}
		gateway := newOpenAIRecordUsageServiceForTest(logs, nil, nil, nil)
		charges := &simpleModeUsageBillingRepoStub{}
		gateway.usageBillingRepo = charges
		cache := newMemInflightCache(100)
		if subscriptionID == 0 {
			gateway.billingCacheService = newInflightSvc(t, cache, 60)
		}
		svc := NewAudioTaskService(nil, gateway, &APIKeyService{})
		task := &AudioTask{ID: "seedance:va-audio:48de6069-5ffc-4283-90b5-2b1d2c21438e", UpstreamID: "audio-job", State: audioReady, UserID: 1, APIKeyID: 2, GroupID: 3, AccountID: 4, DurationMS: 10500,
			Snapshot: AudioTaskSnapshot{
				GroupPlatform: PlatformComposite, QuotaPlatform: PlatformOpenAI, AccountType: AccountTypeAPIKey, SubscriptionID: subscriptionID,
				AccountQuota: 100, Quote: GrokVideoPendingBilling{
					Model: "alias", OriginalModel: "public", UpstreamModel: "upstream", BillingModel: "priced", AudioChannelMappedModel: "mapped",
					AudioGeneration: true, AudioReferenceVideo: true, AudioMaxDurationMS: 360000, CreatedAt: GrokVideoPendingCreatedAtNow(),
					AudioQuotedUnitPrice: new(0.1125), AudioQuotedStatsPrice: new(0.09), AudioQuotedMultiplier: new(1.2), AudioQuotedAccountMultiplier: new(0.8),
				},
			}}
		task.Snapshot.Quote.CreatedAt = time.Now().UTC().Add(-30 * 24 * time.Hour).Format(time.RFC3339Nano)
		require.ErrorIs(t, svc.record(t.Context(), task), logs.err)
		logs.err = nil
		require.NoError(t, svc.record(t.Context(), task))
		require.Len(t, charges.cmds, 2)
		require.Equal(t, charges.cmds[0].RequestFingerprint, charges.cmds[1].RequestFingerprint)
		cmd := charges.cmds[0]
		require.Equal(t, "seedance-audio:task:va-audio:48de6069-5ffc-4283-90b5-2b1d2c21438e", cmd.RequestID)
		require.InDelta(t, 0.945, cmd.AccountQuotaCost, 1e-10)
		require.Equal(t, "public", logs.lastLog.RequestedModel)
		require.LessOrEqual(t, *logs.lastLog.DurationMs, math.MaxInt32)
		require.Equal(t, new("upstream"), logs.lastLog.UpstreamModel)
		require.InDelta(t, 0.945, *logs.lastLog.AccountStatsCost, 1e-10)
		require.InDelta(t, 0.8, *logs.lastLog.AccountRateMultiplier, 1e-10)
		if subscriptionID == 0 {
			require.Zero(t, cache.deducts.Load())
			require.InDelta(t, 1.4175, cmd.BalanceCost, 1e-9)
			require.Zero(t, cmd.SubscriptionCost)
		} else {
			require.Equal(t, new(int64(99)), cmd.SubscriptionID)
			require.InDelta(t, 1.4175, cmd.SubscriptionCost, 1e-9)
			require.Zero(t, cmd.BalanceCost)
		}
	}
}

func TestAudioTaskRestoreAndReleaseScopesAfterRedisLoss(t *testing.T) {
	cache := &fixedChargeCacheStub{balance: 100}
	svc := newInflightSvc(t, cache, 60)
	taskHold := &TaskInflightReservation{UserID: 1, RequestID: "saved", Scopes: []string{"sub:2", "apikey:3"}, Amount: 48.6}
	for range 2 {
		require.NoError(t, svc.syncAudioReservation(t.Context(), taskHold, false))
	}
	for _, scope := range taskHold.Scopes {
		require.Equal(t, map[string]float64{"saved": 48.6}, cache.reserved[scope])
	}
	for range 2 {
		require.NoError(t, svc.syncAudioReservation(t.Context(), taskHold, true))
	}
	for _, scope := range taskHold.Scopes {
		require.Empty(t, cache.reserved[scope])
	}
	balance := newMemInflightCache(1)
	svc = newInflightSvc(t, balance, 60)
	taskHold.HasBalance = true
	taskHold.Scopes = nil
	require.NoError(t, svc.syncAudioReservation(t.Context(), taskHold, false))
	require.InDelta(t, 48.6, balance.res["saved"], 1e-9)
	require.NoError(t, svc.syncAudioReservation(t.Context(), taskHold, true))
	require.Zero(t, balance.count())
}

func TestAudioTaskPreholdMustCoverEnabledScopes(t *testing.T) {
	user := &User{ID: 1}
	cache := &unavailableInflightCache{newMemInflightCache(100)}
	svc := newInflightSvc(t, cache, 60)
	svc.userRepo = &balanceLoadUserRepoStub{balance: 100}
	hold, err := svc.ReserveAudioCharge(t.Context(), user, nil, nil, nil, 10)
	require.Error(t, err, "do not forward billable audio after Redis rejected the balance hold")
	require.Nil(t, hold)
	balanceOnly := newMemInflightCache(100)
	svc = newInflightSvc(t, balanceOnly, 60)
	svc.userRepo = &balanceLoadUserRepoStub{balance: 100}
	svc.apiKeyRateLimitLoader = &fixedChargeAPIKeyRepoStub{data: &APIKeyRateLimitData{}}
	hold, err = svc.ReserveAudioCharge(t.Context(), user, &APIKey{ID: 2, Quota: 50}, nil, nil, 10)
	require.Error(t, err, "a partial balance-only hold does not protect the API key quota")
	require.Nil(t, hold)
	require.Zero(t, balanceOnly.count())
}

func TestAudioTaskReserveBalanceReadFailureReleasesAllScopes(t *testing.T) {
	cache := &fixedChargeCacheStub{balance: 100}
	svc := newInflightSvc(t, cache, 60)
	svc.userRepo = &mockUserRepo{getByIDErr: errors.New("balance unavailable")}
	svc.apiKeyRateLimitLoader = &fixedChargeAPIKeyRepoStub{data: &APIKeyRateLimitData{}}
	user, key := &User{ID: 1}, &APIKey{ID: 2, Quota: 50}
	hold, err := svc.ReserveAudioCharge(t.Context(), user, key, nil, nil, 10)
	require.ErrorIs(t, err, ErrBillingServiceUnavailable)
	require.Nil(t, hold)
	require.Empty(t, cache.reserved["user:1"])
	require.Empty(t, cache.reserved["apikey:2"])

	// Existing fixed charges still use the cached balance.
	hold, err = svc.ReserveFixedCharge(t.Context(), user, key, nil, nil, 10)
	require.NoError(t, err)
	require.NotNil(t, hold)
	hold.Release()
}

type audioScopeHandoffCache struct {
	*fixedChargeCacheStub
	beforeScope func()
}

func (c *audioScopeHandoffCache) ReserveInflightScope(ctx context.Context, scope, id string, amount float64, ttl time.Duration) (float64, error) {
	if c.beforeScope != nil {
		c.beforeScope()
		c.beforeScope = nil
	}
	return c.fixedChargeCacheStub.ReserveInflightScope(ctx, scope, id, amount, ttl)
}

func TestAudioTaskReserveScopesAcrossRelease(t *testing.T) {
	for _, tc := range []struct {
		name              string
		daily, quota, day float64
		want              error
	}{
		{"subscription", 10, 100, 100, ErrDailyLimitExceeded},
		{"key quota", 100, 10, 100, ErrAPIKeyQuotaExhausted},
		{"key window", 100, 100, 10, ErrAPIKeyRateLimit1dExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache := &audioScopeHandoffCache{fixedChargeCacheStub: &fixedChargeCacheStub{}}
			svc := newInflightSvc(t, cache, 60)
			user, sub := &User{ID: 1}, &UserSubscription{ID: 2}
			group := &Group{ID: 3, SubscriptionType: SubscriptionTypeSubscription, DailyLimitUSD: &tc.daily}
			key := &APIKey{ID: 4, Quota: tc.quota, RateLimit1d: tc.day}
			subUsage := &UserSubscription{ID: sub.ID, Status: SubscriptionStatusActive}
			keyUsage := &APIKeyRateLimitData{Window1dStart: new(time.Now())}
			svc.subRepo = &fixedChargeSubscriptionRepoStub{sub: subUsage}
			svc.apiKeyRateLimitLoader = &fixedChargeAPIKeyRepoStub{data: keyUsage}
			reserve := func() (*InflightReservation, error) {
				return svc.ReserveAudioCharge(t.Context(), user, key, group, sub, 10)
			}
			first, err := reserve()
			require.NoError(t, err)
			_, err = reserve()
			require.ErrorIs(t, err, tc.want, "the prior hold must count before settlement")
			cache.beforeScope = func() {
				subUsage.DailyUsageUSD, keyUsage.QuotaUsed, keyUsage.Usage1d = 10, 10, 10
				first.Release()
			}
			_, err = reserve()
			require.ErrorIs(t, err, tc.want, "committed usage must count after release")
			require.Empty(t, cache.reserved["sub:2"])
			require.Empty(t, cache.reserved["apikey:4"])
		})
	}
}

type audioHandoffLedger struct {
	AudioTaskRepository
	saved *AudioTask
}

func (r *audioHandoffLedger) Insert(_ context.Context, t *AudioTask) (bool, error) {
	r.saved = t
	return true, nil
}

func (r *audioHandoffLedger) SyncReservation(_ context.Context, _ string, update func(bool, *TaskInflightReservation) error) error {
	if r.saved == nil {
		return errors.New("reservation attempted before task persistence")
	}
	return update(false, nil)
}

func TestAudioTaskSaveBeforeRestoringExpiredHold(t *testing.T) {
	ctx := t.Context()
	cache := newMemInflightCache(100)
	billing := newInflightSvc(t, cache, 60)
	billing.userRepo = &balanceLoadUserRepoStub{balance: 100}
	user := &User{ID: 1}
	group := &Group{ID: 2, Platform: PlatformOpenAI}
	key := &APIKey{ID: 3, GroupID: &group.ID, Group: group, UserID: user.ID}
	hold, err := billing.ReserveAudioCharge(ctx, user, key, group, nil, 13.5)
	require.NoError(t, err)
	require.NotNil(t, hold)
	defer hold.HandlerDone()
	require.NoError(t, cache.ReleaseInflightBalance(ctx, user.ID, hold.requestID))
	ledger := &audioHandoffLedger{}
	svc := NewAudioTaskService(ledger, &OpenAIGatewayService{billingCacheService: billing}, nil)
	in := &OpenAIRecordUsageInput{
		User: user, APIKey: key, Account: &Account{ID: 5, Type: AccountTypeAPIKey}, PricingAt: time.Now(),
		ChannelUsageFields: ChannelUsageFields{OriginalModel: "alias"},
		Result: &OpenAIForwardResult{
			ResponseID: "seedance:created", Model: "alias", BillingModel: "mapped", AudioChannelMappedModel: "mapped", UpstreamModel: "actual",
			AudioGeneration: true, AudioQuotedUnitPrice: new(0.0375), AudioQuotedStatsPrice: new(0.03), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0),
		},
	}
	err = svc.Accept(ctx, in, 360000, hold)
	require.NotNil(t, ledger.saved, "a missing Redis member must never orphan an upstream task")
	require.NoError(t, err)
	hold.HandlerDone()
	require.True(t, isAudioTaskPublicKey(ledger.saved.ID))
	require.Equal(t, "created", ledger.saved.UpstreamID)
	require.Equal(t, ledger.saved.ID, in.Result.ResponseID)
	require.Equal(t, hold.requestID, ledger.saved.Snapshot.Quote.AudioReservation.RequestID)
	require.InDelta(t, 13.5, cache.res[hold.requestID], 1e-9)
}

type audioCacheInvalidation struct {
	*memInflightCache
	fail           bool
	invalidated    bool
	subInvalidated bool
	keyInvalidated bool
	subUsage       float64
	keyUsage       map[int64]float64
	generation     BillingCache
}

func (c *audioCacheInvalidation) ForBillingWrite(_ context.Context, _, _, _ int64) BillingCache {
	if c.generation != nil {
		return c.generation
	}
	return c
}

type audioConcurrentCharge struct {
	UsageBillingRepository
	cache *audioCacheInvalidation
}

func (c *audioConcurrentCharge) Apply(context.Context, *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	// Advance the live version during SQL. Only a target captured before
	// Apply can keep the queued writes tied to the old generation.
	c.cache.generation = nil
	return &UsageBillingApplyResult{Applied: true}, nil
}

func (c *audioCacheInvalidation) UpdateSubscriptionUsage(_ context.Context, _, _ int64, cost float64) error {
	c.subUsage += cost
	return nil
}

func (c *audioCacheInvalidation) UpdateAPIKeyRateLimitUsage(_ context.Context, keyID int64, cost float64) error {
	c.keyUsage[keyID] += cost
	return nil
}

func (c *audioCacheInvalidation) InvalidateSubscriptionCache(context.Context, int64, int64) error {
	c.subInvalidated = true
	return nil
}

func (c *audioCacheInvalidation) InvalidateAPIKeyRateLimit(context.Context, int64) error {
	c.keyInvalidated = true
	return nil
}

func (c *audioCacheInvalidation) InvalidateUserBalance(context.Context, int64) error {
	if c.fail {
		return errors.New("invalidation failed")
	}
	c.invalidated = true
	return nil
}

type audioSettlementLedger struct {
	AudioTaskRepository
	task     *AudioTask
	released bool
}

func (l *audioSettlementLedger) Transition(_ context.Context, _, _, to string, _ int64) (*AudioTask, error) {
	l.task.State = to
	return l.task, nil
}

func (l *audioSettlementLedger) SyncReservation(_ context.Context, _ string, update func(bool, *TaskInflightReservation) error) error {
	l.released = true
	return update(true, nil)
}

func TestAudioTaskDuplicateRequiresFreshBalanceBeforeRelease(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	gateway := newOpenAIRecordUsageServiceForTest(logs, nil, nil, nil)
	gateway.usageBillingRepo = &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: false}}
	cache := &audioCacheInvalidation{memInflightCache: newMemInflightCache(100), fail: true}
	gateway.billingCacheService = newInflightSvc(t, cache, 60)
	task := &AudioTask{ID: "seedance:va-audio:48de6069-5ffc-4283-90b5-2b1d2c21438e", UpstreamID: "duplicate", State: audioReady, UserID: 1, APIKeyID: 2, GroupID: 3, AccountID: 4, DurationMS: 10500,
		Snapshot: AudioTaskSnapshot{
			GroupPlatform: PlatformOpenAI, QuotaPlatform: PlatformOpenAI, AccountType: AccountTypeAPIKey,
			Quote: GrokVideoPendingBilling{
				Model: "alias", OriginalModel: "public", UpstreamModel: "upstream", BillingModel: "priced", AudioChannelMappedModel: "mapped",
				AudioGeneration: true, AudioMaxDurationMS: 360000, CreatedAt: GrokVideoPendingCreatedAtNow(),
				AudioQuotedUnitPrice: new(0.0375), AudioQuotedStatsPrice: new(0.03), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0),
			},
		}}
	ledger := &audioSettlementLedger{task: task}
	task.Snapshot.KeyQuota = 1
	auth := &authCacheStub{}
	keys := &APIKeyService{apiKeyRepo: exhaustedAudioTaskKey{}, cache: auth}
	svc := NewAudioTaskService(ledger, gateway, keys)
	require.Error(t, svc.settle(t.Context(), task))
	require.False(t, ledger.released)
	require.Equal(t, audioReady, task.State)
	cache.fail = false
	require.NoError(t, svc.settle(t.Context(), task))
	require.True(t, cache.invalidated)
	require.Contains(t, auth.deleteAuthKeys, keys.authCacheKey("test-key"), "a duplicate must recover auth invalidation missed after SQL commit")
	require.True(t, ledger.released)
}

func TestAudioTaskNoCacheDeltaAfterAuthoritativeReload(t *testing.T) {
	for _, tc := range []struct {
		name  string
		subID int64
	}{
		{"balance", 0},
		{"subscription", 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := newOpenAIRecordUsageServiceForTest(&openAIRecordUsageLogRepoStub{inserted: true}, nil, nil, nil)
			charges := &simpleModeUsageBillingRepoStub{}
			gateway.usageBillingRepo = charges
			cache := &audioCacheInvalidation{memInflightCache: newMemInflightCache(100)}
			// Suspend the workers until the post-commit invalidation and reload
			// complete. The ordinary request uses exactly the same scopes.
			queue := make(chan cacheWriteTask, 10)
			gateway.billingCacheService = &BillingCacheService{cache: cache, cacheWriteChan: queue}
			old := &audioCacheInvalidation{memInflightCache: newMemInflightCache(100), keyUsage: make(map[int64]float64)}
			cache.generation = old
			groupID := int64(3)
			ordinary := &postUsageBillingParams{
				Cost: &CostBreakdown{TotalCost: 1, ActualCost: 1}, User: &User{ID: 1},
				APIKey: &APIKey{ID: 2, GroupID: &groupID, RateLimit7d: 5}, Account: &Account{ID: 4},
				APIKeyService: &APIKeyService{}, IsSubscriptionBill: tc.subID > 0,
			}
			if tc.subID > 0 {
				ordinary.Subscription = &UserSubscription{ID: tc.subID}
			}
			applied, err := applyUsageBilling(t.Context(), "ordinary", nil, ordinary, gateway.billingDeps(), &audioConcurrentCharge{cache: cache})
			require.NoError(t, err)
			require.True(t, applied)
			task := &AudioTask{ID: "seedance:va-audio:48de6069-5ffc-4283-90b5-2b1d2c21438e", UpstreamID: "cache", State: audioReady, UserID: 1, APIKeyID: 2, GroupID: 3, AccountID: 4, DurationMS: 10000,
				Snapshot: AudioTaskSnapshot{
					GroupPlatform: PlatformOpenAI, QuotaPlatform: PlatformOpenAI, AccountType: AccountTypeAPIKey,
					SubscriptionID: tc.subID, KeyRate7d: 5,
					Quote: GrokVideoPendingBilling{
						Model: "alias", OriginalModel: "public", UpstreamModel: "upstream", BillingModel: "priced", AudioChannelMappedModel: "mapped",
						AudioGeneration: true, AudioMaxDurationMS: 360000, CreatedAt: GrokVideoPendingCreatedAtNow(),
						AudioQuotedUnitPrice: new(0.0375), AudioQuotedStatsPrice: new(0.03), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0),
					},
				}}
			ledger := &audioSettlementLedger{task: task}
			svc := NewAudioTaskService(ledger, gateway, &APIKeyService{})
			require.NoError(t, svc.settle(t.Context(), task))
			require.True(t, ledger.released)
			require.Equal(t, tc.subID == 0, cache.invalidated)
			require.Equal(t, tc.subID > 0, cache.subInvalidated)
			require.True(t, cache.keyInvalidated)
			require.Len(t, charges.cmds, 1)
			cmd := charges.cmds[0]
			require.InDelta(t, 0.375, cmd.APIKeyRateLimitCost, 1e-9)
			// A new admission reloads the committed amounts from SQL before the
			// old queue drains. Replaying that queue must not count them again.
			balance, sub := 100-cmd.BalanceCost, cmd.SubscriptionCost
			if tc.subID > 0 {
				sub++
			} else {
				balance--
			}
			cache.balance, cache.subUsage = balance, sub
			cache.keyUsage = map[int64]float64{task.APIKeyID: 1 + cmd.APIKeyRateLimitCost}
			close(queue)
			gateway.billingCacheService.cacheWriteWg.Add(1)
			gateway.billingCacheService.cacheWriteWorker(queue)
			require.Equal(t, 1.0, old.keyUsage[task.APIKeyID])
			require.Equal(t, balance, cache.balance)
			require.Equal(t, sub, cache.subUsage)
			require.Equal(t, 1+cmd.APIKeyRateLimitCost, cache.keyUsage[task.APIKeyID])
		})
	}
}
