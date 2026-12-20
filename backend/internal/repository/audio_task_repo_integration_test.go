//go:build integration

package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAudioTaskLedgerMigration(t *testing.T) {
	var exists bool
	require.NoError(t, integrationDB.QueryRowContext(t.Context(), "SELECT to_regclass('audio_generation_tasks') IS NOT NULL").Scan(&exists))
	require.True(t, exists, "accepted tasks must survive loss of the gateway and Redis")
}

func TestAudioTaskLedgerUpstreamIdentityConcurrency(t *testing.T) {
	ctx := t.Context()
	ledger := NewAudioTaskRepository(integrationDB)
	rawID := uuid.NewString()
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DELETE FROM audio_generation_tasks WHERE upstream_id=$1", rawID)
		require.NoError(t, err)
	})
	makeTask := func(accountID, userID, keyID, groupID int64) *service.AudioTask {
		return &service.AudioTask{ID: "seedance:va-audio:" + uuid.NewString(), UpstreamID: rawID, State: "pending",
			AccountID: accountID, UserID: userID, APIKeyID: keyID, GroupID: groupID}
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			inserted, err := ledger.Insert(ctx, makeTask(1, 2, 3, 4))
			if err != nil {
				t.Errorf("insert: %v", err)
			}
			if inserted {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), accepted.Load())
	canonical, err := ledger.GetByUpstreamIdentity(ctx, makeTask(1, 2, 3, 4))
	require.NoError(t, err)
	require.NotNil(t, canonical)
	for _, other := range []*service.AudioTask{makeTask(2, 2, 3, 4), makeTask(1, 3, 5, 4), makeTask(1, 2, 6, 4), makeTask(1, 2, 3, 7)} {
		inserted, err := ledger.Insert(ctx, other)
		require.NoError(t, err)
		require.True(t, inserted)
		found, err := ledger.GetByUpstreamIdentity(ctx, other)
		require.NoError(t, err)
		require.Equal(t, other.ID, found.ID)
		require.NotEqual(t, canonical.ID, found.ID)
	}
}

type audioTaskUpstream struct {
	service.HTTPUpstream
	accountID int64
	rawID     string
	requests  atomic.Int32
}

func (u *audioTaskUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.requests.Add(1)
	if req.Method != http.MethodGet || accountID != u.accountID || req.Header.Get("Authorization") != "Bearer rotated-token" ||
		req.URL.Path != "/api/v3/contents/generations/tasks/"+u.rawID {
		return nil, errors.New("incorrect polling account, credentials or path")
	}
	body := fmt.Sprintf(`{"id":%q,"status":"succeeded","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}}`, u.rawID)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type audioTaskLogFault struct {
	service.UsageLogRepository
	fail atomic.Bool
}

func (l *audioTaskLogFault) Create(ctx context.Context, log *service.UsageLog) (bool, error) {
	if l.fail.Swap(false) {
		return false, errors.New("interrupted after financial commit")
	}
	return l.UsageLogRepository.Create(ctx, log)
}

func TestAudioTaskDurableConcurrentSettlement(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	cfg := &config.Config{}
	cfg.Billing.InflightReservation.Enabled = true
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.test", Balance: 100})
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DELETE FROM users WHERE id=$1", user.ID)
		require.NoError(t, err)
	})
	group := mustCreateGroup(t, client, &service.Group{Name: uuid.NewString(), Platform: service.PlatformOpenAI, RateMultiplier: 1.2})
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DELETE FROM groups WHERE id=$1", group.ID)
		require.NoError(t, err)
	})
	key := mustCreateApiKey(t, client, &service.APIKey{Key: "sk-" + uuid.NewString(), UserID: user.ID, GroupID: &group.ID, Quota: 100, RateLimit1d: 100})
	t.Cleanup(func() {
		ctx := context.Background()
		for _, query := range []string{
			"DELETE FROM audio_generation_tasks WHERE api_key_id=$1",
			"DELETE FROM usage_billing_dedup WHERE api_key_id=$1",
			"DELETE FROM api_keys WHERE id=$1",
		} {
			_, err := integrationDB.ExecContext(ctx, query, key.ID)
			require.NoError(t, err)
		}
	})
	key.Group, key.User = group, user
	account := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{
		"api_key": "initial-token", "base_url": "https://example.test/api/v3", "openai_capabilities": []string{"seedance"},
	}})
	t.Cleanup(func() {
		ctx := context.Background()
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM usage_logs WHERE account_id=$1", account.ID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", account.ID)
		require.NoError(t, err)
	})
	apiKeys := NewAPIKeyRepository(client, integrationDB)
	keySvc := service.NewAPIKeyService(apiKeys, nil, nil, nil, nil, nil, cfg)
	cache := NewBillingCache(testRedis(t))
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 100))
	reservations := service.NewBillingCacheService(cache, NewUserRepository(client, integrationDB), nil, apiKeys, nil, nil, cfg, nil)
	t.Cleanup(reservations.Stop)
	hold, err := reservations.ReserveAudioCharge(ctx, user, key, group, nil, 48.6)
	require.NoError(t, err)
	require.NotNil(t, hold)
	defer hold.HandlerDone()
	upstream := &audioTaskUpstream{accountID: account.ID, rawID: uuid.NewString()}
	logs := &audioTaskLogFault{UsageLogRepository: NewUsageLogRepository(client, integrationDB)}
	ledger := NewAudioTaskRepository(integrationDB)
	newWorker := func() *service.AudioTaskService {
		gateway := service.NewOpenAIGatewayService(NewAccountRepository(client, integrationDB, nil), logs,
			NewUsageBillingRepository(client, integrationDB), nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil,
			reservations, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
		return service.NewAudioTaskService(ledger, gateway, keySvc)
	}
	id := service.SeedanceTaskKey(upstream.rawID)
	in := &service.OpenAIRecordUsageInput{
		Result: &service.OpenAIForwardResult{
			ResponseID: id, Model: "seed-audio-1.5", BillingModel: "channel-priced", UpstreamModel: "actual-upstream",
			AudioGeneration: true, AudioReferenceVideo: true, AudioChannelMappedModel: "channel-priced",
			AudioQuotedUnitPrice: new(0.1125), AudioQuotedStatsPrice: new(0.09),
			AudioQuotedMultiplier: new(1.2), AudioQuotedAccountMultiplier: new(0.8),
		},
		APIKey: key, User: user, Account: account, PricingAt: time.Now(), QuotaPlatform: service.PlatformOpenAI,
		ChannelUsageFields: service.ChannelUsageFields{OriginalModel: "public-alias"},
		RequestPayloadHash: service.HashUsageRequestPayload([]byte("test-body")),
	}
	require.NoError(t, newWorker().Accept(ctx, in, 360000, hold))
	id = in.Result.ResponseID
	require.NotEqual(t, service.SeedanceTaskKey(upstream.rawID), id)
	hold.HandlerDone()
	// Simulate complete worker replacement, upstream credential rotation and
	// Redis loss. The original quote and charge identity must still be usable.
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,'{api_key}','"rotated-token"') WHERE id=$1`, account.ID)
	require.NoError(t, err)
	claimed, err := ledger.Get(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	r := claimed.Snapshot.Quote.AudioReservation
	require.NotNil(t, r)
	require.Equal(t, []string{fmt.Sprintf("apikey:%d", key.ID)}, r.Scopes)
	require.NoError(t, cache.(service.InflightBalanceReservationCache).ReleaseInflightBalance(ctx, user.ID, r.RequestID))
	require.NoError(t, cache.(service.InflightScopeReservationCache).ReleaseInflightScope(ctx, r.Scopes[0], r.RequestID))
	var snapshot string
	require.NoError(t, integrationDB.QueryRowContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE task_id=$1 RETURNING snapshot::text", id).Scan(&snapshot))
	require.NotContains(t, snapshot, key.Key)
	require.NotContains(t, snapshot, "initial-token")
	logs.fail.Store(true)
	found, err := newWorker().RunOnce(ctx)
	require.True(t, found)
	require.ErrorContains(t, err, "interrupted after financial commit")
	task, err := ledger.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "ready", task.State)
	require.Equal(t, int64(10500), task.DurationMS)
	alive, err := cache.(service.InflightBalanceReservationRenewer).RenewInflightBalance(ctx, user.ID, r.RequestID, time.Hour)
	require.NoError(t, err)
	require.True(t, alive)
	// A late cancellation cannot undo an already observed success.
	require.Error(t, newWorker().Observe(ctx, claimed, &service.OpenAIForwardResult{AudioGeneration: true, AudioTaskTerminal: true}))
	_, err = integrationDB.ExecContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE task_id=$1", id)
	require.NoError(t, err)
	workers := []*service.AudioTaskService{newWorker(), newWorker()}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if i < 2 {
				_, e := workers[i].RunOnce(ctx)
				if e != nil {
					t.Errorf("worker retry: %v", e)
				}
				return
			}
			e := workers[i%2].Observe(ctx, claimed, &service.OpenAIForwardResult{AudioGeneration: true, AudioDurationMS: 10500})
			if e != nil {
				t.Errorf("client retry: %v", e)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), upstream.requests.Load(), "billing retries must not recontact upstream")
	var balance, quota, rate float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT u.balance,k.quota_used,k.usage_1d FROM users u JOIN api_keys k ON k.user_id=u.id WHERE k.id=$1`, key.ID).Scan(&balance, &quota, &rate))
	require.InDelta(t, 98.5825, balance, 1e-8)
	require.InDelta(t, 1.4175, quota, 1e-8)
	require.InDelta(t, 1.4175, rate, 1e-8)
	var logsCount, dedupCount int
	billID := "seedance-audio:task:" + strings.TrimPrefix(id, "seedance:")
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2`, billID, key.ID).Scan(&dedupCount))
	require.Equal(t, 1, dedupCount)
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_logs
		WHERE request_id=$1 AND api_key_id=$2 AND audio_duration_ms=10500 AND audio_reference_video
		AND billing_mode='audio' AND actual_cost=1.4175 AND account_stats_cost=0.945
		AND requested_model='public-alias' AND upstream_model='actual-upstream'`, billID, key.ID).Scan(&logsCount))
	require.Equal(t, 1, logsCount)
	alive, err = cache.(service.InflightBalanceReservationRenewer).RenewInflightBalance(ctx, user.ID, r.RequestID, time.Hour)
	require.NoError(t, err)
	require.False(t, alive)
	var released bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT state='settled' AND released_at IS NOT NULL FROM audio_generation_tasks WHERE task_id=$1", id).Scan(&released))
	require.True(t, released)
}
