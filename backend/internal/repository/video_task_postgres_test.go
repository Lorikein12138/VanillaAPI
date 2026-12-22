//go:build (unit && postgres) || integration

package repository

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type videoMockTransport struct{ service.HTTPUpstream }

func (videoMockTransport) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("unexpected generation request")
	}
	body := `{"request_id":"job","status":"done","video":{"url":"https://vidgen.x.ai/v.mp4?sig=private","duration":20,"resolution":"720p"}}`
	if r.URL.Host == "vidgen.x.ai" {
		body = "download"
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type videoLogFault struct {
	service.UsageLogRepository
	fail atomic.Bool
}

func (l *videoLogFault) Create(ctx context.Context, log *service.UsageLog) (bool, error) {
	if l.fail.Swap(false) {
		return false, errors.New("crash after financial commit")
	}
	return l.UsageLogRepository.Create(ctx, log)
}

func TestPostgresVideoTaskSettlement(t *testing.T) {
	ctx := t.Context()
	db := openBaselineV0228Postgres(t, ctx)
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	group := &service.Group{Platform: service.PlatformGrok, RateMultiplier: 2}
	user := &service.User{Balance: 10}
	a := &service.Account{Platform: service.PlatformGrok, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "private-credential"}}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO groups(name,platform) VALUES('video fixture','grok') RETURNING id").Scan(&group.ID))
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('video@example.test','fixture',10) RETURNING id").Scan(&user.ID))
	key := &service.APIKey{Key: "private-customer", User: user, UserID: user.ID, GroupID: &group.ID, Group: group, Quota: 10, RateLimit1d: 10}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name,quota,rate_limit_1d) VALUES($1,$2,$3,'video',10,10) RETURNING id", user.ID, group.ID, key.Key).Scan(&key.ID))
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO accounts(name,platform,type) VALUES('video fixture','grok','apikey') RETURNING id").Scan(&a.ID))
	logs := newUsageLogRepositoryWithSQL(client, db)
	fault := &videoLogFault{UsageLogRepository: logs}
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	keys := NewAPIKeyRepository(client, db)
	redisServer := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cache := NewBillingCache(rdb)
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 10))
	billing := service.NewBillingCacheService(cache, NewUserRepository(client, db), nil, keys, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	ledger := NewAudioTaskRepository(db)
	gatewayForTest := func() *service.OpenAIGatewayService {
		gateway := service.NewOpenAIGatewayService(NewAccountRepository(client, db, nil), fault, NewUsageBillingRepository(client, db), nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, videoMockTransport{}, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
		service.NewAudioTaskService(ledger, gateway, service.NewAPIKeyService(keys, nil, nil, nil, nil, nil, cfg))
		return gateway
	}
	worker := func() *service.AudioTaskService { return gatewayForTest().AudioTasks() }
	s := worker()
	in := &service.OpenAIRecordUsageInput{APIKey: key, User: user, Account: a, RequestPayloadHash: service.HashUsageRequestPayload([]byte("private prompt"))}
	quote := &service.VideoQuote{Input: service.VideoPricingInput{Model: "public", Resolution: "480p", DurationSeconds: 5, Count: 1, RateMultiplier: 2, PricingAt: time.Now()},
		Customer:            service.VideoPriceSelection{Unit: service.VideoPricingUnitPerSecond, Matched: true, UnitPrice: .1},
		AccountSelection:    &service.VideoPriceSelection{Unit: service.VideoPricingUnitPerSecond, Matched: true, UnitPrice: .12},
		AccountSecondPrices: map[string]float64{"720p": .14}, AccountMultiplier: 1.5, AccountID: a.ID, OriginalModel: "public", UpstreamModel: "upstream", ChannelMappedModel: "mapped", QuotedAmount: 1, ReservedAmount: 3, ProfitThreshold: new(.9), ProfitRevenueFactor: .9}
	hold, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
	require.NoError(t, err)
	intent, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, hold)
	require.NoError(t, err)
	hold.HandlerDone()
	var snapshot string
	require.NoError(t, db.QueryRowContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE task_id=$1 RETURNING snapshot::text", intent.ID).Scan(&snapshot))
	require.NotContains(t, snapshot, "private")
	redisServer.FlushAll()
	found, err := worker().RunOnce(ctx)
	require.NoError(t, err)
	require.True(t, found)
	renewer := cache.(service.InflightBalanceReservationRenewer)
	alive, err := renewer.RenewInflightBalance(ctx, user.ID, intent.Snapshot.Quote.AudioReservation.RequestID, time.Hour)
	require.NoError(t, err)
	require.True(t, alive)
	task, err := s.AcceptVideo(ctx, intent, "job")
	require.NoError(t, err)
	quote.Customer.UnitPrice = 999
	for _, ids := range [][3]int64{{user.ID + 1, key.ID, group.ID}, {user.ID, key.ID + 1, group.ID}, {user.ID, key.ID, group.ID + 1}} {
		_, err = worker().LookupVideo(ctx, service.VideoProtocolGrok, "job", ids[0], ids[1], &ids[2])
		require.Error(t, err)
	}
	other, err := s.LookupVideo(ctx, service.VideoProtocolSeedance, "job", user.ID, key.ID, key.GroupID)
	require.NoError(t, err)
	require.Nil(t, other)
	obs := service.VideoObservation{Count: 1, Resolution: "720p", DurationSeconds: 20}
	fault.fail.Store(true)
	require.ErrorContains(t, s.ObserveVideo(ctx, task, obs), "crash after financial commit")
	saved, err := ledger.Get(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "ready", saved.State)
	require.NotNil(t, saved.Snapshot.Video.Additional)
	require.InDelta(t, 1, saved.Snapshot.Video.Additional.Amount, 1e-8)
	require.Error(t, s.RejectVideo(ctx, task))
	_, err = db.ExecContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE task_id=$1", task.ID)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			gateway := gatewayForTest()
			var e error
			if i < 2 {
				_, e = gateway.AudioTasks().RunOnce(ctx)
			} else {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/job", nil)
				endpoint := service.GrokMediaEndpointVideoStatus
				if i%2 == 0 {
					endpoint = service.GrokMediaEndpointVideoContent
				}
				_, e = gateway.ForwardGrokMedia(service.WithVideoTask(ctx, task), c, a, endpoint, "job", nil, "")
				if e == nil && (rec.Code != 200 || rec.Body.Len() == 0 || (i%2 == 0 && rec.Body.String() != "download")) {
					t.Errorf("retry %d did not deliver the accepted output", i)
				}
			}
			if e != nil {
				t.Errorf("retry %d: %v", i, e)
			}
		})
	}
	wg.Wait()
	var balance, quota, rate float64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT u.balance,k.quota_used,k.usage_1d FROM users u JOIN api_keys k ON k.user_id=u.id WHERE k.id=$1", key.ID).Scan(&balance, &quota, &rate))
	require.InDelta(t, 6, balance, 1e-8)
	require.InDelta(t, 4, quota, 1e-8)
	require.InDelta(t, 4, rate, 1e-8)
	for _, r := range []*service.TaskInflightReservation{saved.Snapshot.Quote.AudioReservation, saved.Snapshot.Video.Additional.Hold} {
		alive, err = renewer.RenewInflightBalance(ctx, user.ID, r.RequestID, time.Hour)
		require.NoError(t, err)
		require.False(t, alive)
	}
	var count int
	var logID int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM usage_billing_dedup WHERE request_id=$1", task.ID).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*),MIN(id) FROM usage_logs WHERE request_id=$1", task.ID).Scan(&count, &logID))
	require.Equal(t, 1, count)
	log, err := logs.GetByID(ctx, logID)
	require.NoError(t, err)
	require.Equal(t, new(5), log.VideoRequestDurationSeconds)
	require.Equal(t, new("480p"), log.VideoRequestResolution)
	require.Equal(t, new(20), log.VideoActualDurationSeconds)
	require.Equal(t, new("720p"), log.VideoActualResolution)
	require.Equal(t, new(service.VideoPricingUnitPerSecond), log.VideoPricingUnit)
	require.Equal(t, new(false), log.AccountStatsCostUnknown)
	require.Equal(t, new(true), log.VideoProfitDeviation)
	require.Equal(t, new(2.8), log.AccountStatsCost)
	require.Equal(t, new(1.5), log.AccountRateMultiplier)
	require.Equal(t, 2., log.RateMultiplier)
	require.Equal(t, 4., log.ActualCost)
	require.Equal(t, 2., log.TotalCost)
	t.Run("single and batch preserve null zero and unknown", func(t *testing.T) {
		legacy := &service.UsageLog{RequestID: "legacy", UserID: user.ID, AccountID: a.ID, APIKeyID: key.ID, Model: "public", TotalCost: 10}
		inserted, err := logs.createSingle(ctx, db, legacy)
		require.NoError(t, err)
		require.True(t, inserted)
		history, err := logs.GetByID(ctx, legacy.ID)
		require.NoError(t, err)
		require.Nil(t, history.VideoRequestDurationSeconds)
		require.Nil(t, history.AccountStatsCostUnknown)
		var batch []string
		prepared := map[string]usageLogInsertPrepared{}
		for _, unknown := range []bool{true, false} {
			row := *log
			row.ID = 0
			row.RequestID = "known-zero"
			row.AccountStatsCost = new(0.)
			row.AccountStatsCostUnknown = new(unknown)
			row.BillingTier = new("720p:(0,5]")
			if unknown {
				row.RequestID = "unknown"
				row.AccountStatsCost = nil
			}
			k := usageLogBatchKey(row.RequestID, row.APIKeyID)
			batch = append(batch, k)
			prepared[k] = prepareUsageLogInsert(&row)
		}
		_, states, _, err := logs.batchInsertUsageLogs(db, batch, prepared)
		require.NoError(t, err)
		for i, k := range batch {
			row, err := logs.GetByID(ctx, states[k].ID)
			require.NoError(t, err)
			require.Equal(t, new(i == 0), row.AccountStatsCostUnknown)
			require.Equal(t, new("720p:(0,5]"), row.BillingTier)
			require.Equal(t, new(20), row.VideoActualDurationSeconds)
			if i == 0 {
				require.Nil(t, row.AccountStatsCost)
			} else {
				require.Equal(t, new(0.), row.AccountStatsCost)
			}
		}
		stats, err := logs.GetAccountWindowStats(ctx, a.ID, time.Now().Add(-time.Hour))
		require.NoError(t, err)
		require.InDelta(t, 14.2, stats.Cost, 1e-8)
	})
	t.Run("additional approval survives disabled reservations and exhausted balance", func(t *testing.T) {
		cfg.Billing.InflightReservation.Enabled = false
		quote.Customer.UnitPrice = .1
		hold, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
		require.NoError(t, err)
		require.Nil(t, hold)
		intent, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, hold)
		require.NoError(t, err)
		task, err := s.AcceptVideo(ctx, intent, "job-disabled")
		require.NoError(t, err)
		obs.DurationSeconds = 30
		fault.fail.Store(true)
		require.ErrorContains(t, s.ObserveVideo(ctx, task, obs), "crash after financial commit")
		require.NoError(t, worker().ObserveVideo(ctx, task, obs))
		require.NoError(t, db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", user.ID).Scan(&balance))
		require.Zero(t, balance)
	})
}
