//go:build (unit && postgres) || integration

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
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
	if strings.HasSuffix(r.URL.Path, "/videos/collision") {
		body = `{"request_id":"collision","status":"done","video":{"url":"/v1/videos/collision/content","duration":5,"resolution":"720p"}}`
	}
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

type lostVideoAck struct {
	service.AudioTaskRepository
	inserts, supplements int
	failReads            bool
	id                   string
}

func (l *lostVideoAck) Get(ctx context.Context, id string) (*service.AudioTask, error) {
	if l.failReads {
		return nil, context.DeadlineExceeded
	}
	return l.AudioTaskRepository.Get(ctx, id)
}

func (l *lostVideoAck) Insert(ctx context.Context, t *service.AudioTask) (bool, error) {
	l.id = t.ID
	l.inserts++
	if l.inserts == 1 {
		_, err := l.AudioTaskRepository.Insert(ctx, t)
		if err != nil {
			return false, err
		}
	}
	return false, context.DeadlineExceeded
}
func (l *lostVideoAck) SaveVideo(ctx context.Context, id string, c service.VideoTaskChange) (*service.AudioTask, error) {
	if c.ReserveAdditional == nil {
		return l.AudioTaskRepository.SaveVideo(ctx, id, c)
	}
	l.supplements++
	if l.supplements == 1 {
		_, err := l.AudioTaskRepository.SaveVideo(ctx, id, c)
		if err != nil {
			return nil, err
		}
	}
	return nil, context.DeadlineExceeded
}

func TestPostgresVideoTaskSettlement(t *testing.T) {
	if timezone.Name() == "Local" {
		require.NoError(t, timezone.Init("UTC"))
	}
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
		gateway := service.NewOpenAIGatewayService(NewAccountRepository(client, db, nil), fault, NewUsageBillingRepository(client, db), nil, nil, nil, NewGatewayCache(rdb), cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, videoMockTransport{}, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
		service.NewAudioTaskService(ledger, gateway, service.NewAPIKeyService(keys, nil, nil, nil, nil, nil, cfg))
		return gateway
	}
	worker := func() *service.AudioTaskService { return gatewayForTest().AudioTasks() }
	s := worker()
	realLedger := ledger
	in := &service.OpenAIRecordUsageInput{APIKey: key, User: user, Account: a, RequestPayloadHash: service.HashUsageRequestPayload([]byte("private prompt"))}
	quote := &service.VideoQuote{Input: service.VideoPricingInput{Model: "public", Resolution: "480p", DurationSeconds: 5, Count: 1, RateMultiplier: 2, PricingAt: time.Now()},
		Customer:            service.VideoPriceSelection{Unit: service.VideoPricingUnitPerSecond, Matched: true, UnitPrice: .1},
		AccountSelection:    &service.VideoPriceSelection{Unit: service.VideoPricingUnitPerSecond, Matched: true, UnitPrice: .12},
		AccountSecondPrices: map[string]float64{"720p": .14}, AccountMultiplier: 1.5, AccountID: a.ID, OriginalModel: "public", UpstreamModel: "upstream", ChannelMappedModel: "mapped", QuotedAmount: 1, ReservedAmount: 3, ProfitThreshold: new(.9), ProfitRevenueFactor: .9}
	t.Run("abandoned preparation", func(t *testing.T) {
		lost := &lostVideoAck{AudioTaskRepository: realLedger, failReads: true}
		ledger = lost
		w := worker()
		ledger = realLedger
		h, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
		require.NoError(t, err)
		_, err = w.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, h)
		h.HandlerDone()
		require.Error(t, err)
		_, err = db.ExecContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE task_id=$1", lost.id)
		require.NoError(t, err)
		found, err := worker().RunOnce(ctx)
		require.NoError(t, err)
		require.True(t, found)
		var released bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT released_at IS NOT NULL AND state='failed' FROM audio_generation_tasks WHERE task_id=$1", lost.id).Scan(&released))
		require.True(t, released)
	})
	t.Run("manual recovery", func(t *testing.T) {
		for _, action := range []string{"bind", "reject"} {
			h, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
			require.NoError(t, err)
			v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, h)
			h.HandlerDone()
			require.NoError(t, err)
			ref := v.Snapshot.ReconciliationID
			status, err := s.ReconcileVideo(ctx, ref, nil, 99, "admin")
			require.NoError(t, err)
			req := &service.VideoTaskRecovery{VideoTaskIdentity: status.VideoTaskIdentity, Action: action, Confirmed: true}
			if action == "bind" {
				req.UpstreamID = "manual"
			}
			_, err = s.ReconcileVideo(ctx, ref, req, 99, "admin")
			require.Error(t, err)
			s.MarkVideoUnknown(ctx, v, "")
			req.AccountID++
			_, err = s.ReconcileVideo(ctx, ref, req, 99, "admin")
			require.Error(t, err)
			req.AccountID--
			recovered, err := worker().ReconcileVideo(ctx, ref, req, 99, "admin")
			require.NoError(t, err)
			_, err = s.ReconcileVideo(ctx, ref, req, 99, "admin")
			require.Error(t, err)
			row, err := ledger.Get(ctx, v.ID)
			require.NoError(t, err)
			require.Equal(t, "admin", row.Snapshot.Video.Decision.AdminKeyID)
			if action == "bind" {
				require.Equal(t, "manual", recovered.PublicID)
				require.NoError(t, s.RejectVideo(ctx, row))
			} else {
				require.Equal(t, "failed", recovered.State)
			}
		}
	})
	t.Run("reconciliation and automatic binding race", func(t *testing.T) {
		v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, nil)
		require.NoError(t, err)
		s.MarkVideoUnknown(ctx, v, "race-job")
		ref := v.Snapshot.ReconciliationID
		status, err := s.ReconcileVideo(ctx, ref, nil, 99, "admin")
		require.NoError(t, err)
		req := &service.VideoTaskRecovery{VideoTaskIdentity: status.VideoTaskIdentity, Action: "reject", Confirmed: true}
		_, err = s.ReconcileVideo(ctx, ref, req, 99, "admin")
		require.Error(t, err)
		req.Action = "bind"
		req.UpstreamID = "race-job"
		result := make(chan error, 1)
		go func() { _, e := worker().ReconcileVideo(ctx, ref, req, 99, "admin"); result <- e }()
		bound, err := worker().AcceptVideo(ctx, v, req.UpstreamID)
		require.NoError(t, err)
		manualErr := <-result
		final, err := ledger.Get(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "race-job", final.UpstreamID)
		require.Equal(t, manualErr == nil, final.Snapshot.Video.Decision != nil)
		require.NoError(t, worker().RejectVideo(ctx, final))
	})
	t.Run("legacy owner keeps original public ID", func(t *testing.T) {
		gw := gatewayForTest()
		for _, same := range []bool{true, false} {
			raw := "shared-old"
			oldUser, oldKey := user.ID, key.ID
			if !same {
				oldUser++
				oldKey++
				raw = "foreign-old"
			}
			require.NoError(t, gw.BindGrokMediaVideoRequestAccount(ctx, key.GroupID, raw, oldUser, oldKey, a.ID+1))
			require.NoError(t, gw.StoreGrokVideoPendingBilling(ctx, raw, oldUser, oldKey, service.GrokVideoPendingBilling{Model: "public", VideoDurationSeconds: 5, VideoResolution: "480p"}))
			v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, nil)
			require.NoError(t, err)
			bound, err := worker().AcceptVideo(ctx, v, raw)
			require.NoError(t, err)
			if same {
				require.NotEqual(t, raw, bound.PublicID)
			} else {
				require.Equal(t, raw, bound.PublicID)
			}
			legacy, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, raw, oldUser, oldKey, key.GroupID)
			require.NoError(t, err)
			require.Nil(t, legacy)
			current, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, bound.PublicID, user.ID, key.ID, key.GroupID)
			require.NoError(t, err)
			require.Equal(t, bound.ID, current.ID)
			_, err = worker().LookupVideo(ctx, service.VideoProtocolGrok, bound.PublicID, oldUser+10, oldKey+10, key.GroupID)
			require.Error(t, err)
			require.NoError(t, s.RejectVideo(ctx, bound))
		}
	})
	t.Run("mixed publication order and owner", func(t *testing.T) {
		gw := gatewayForTest()
		for _, mode := range []string{"durable-first", "simultaneous", "other-owner"} {
			t.Run(mode, func(t *testing.T) {
				raw := "mixed-" + mode
				v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, nil)
				require.NoError(t, err)
				legacyAccount := *a
				legacyAccount.ID += 10
				legacyKey := *key
				if mode == "other-owner" {
					legacyKey.UserID++
					legacyKey.ID++
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/generations", nil)
				result := &service.OpenAIForwardResult{ResponseID: raw, VideoResponseStatus: http.StatusOK, VideoResponseBody: []byte(`{"request_id":"` + raw + `","status":"pending"}`)}
				var accepted *service.VideoTask
				var bindErr error
				var wg sync.WaitGroup
				bind := func() { accepted, bindErr = s.AcceptVideo(ctx, v, raw) }
				if mode == "simultaneous" {
					wg.Go(bind)
				} else {
					bind()
				}
				legacyErr := gw.PublishLegacyVideo(ctx, c, &legacyKey, &legacyAccount, service.GrokMediaEndpointVideosGenerations, result, service.GrokVideoPendingBilling{Model: "public", VideoDurationSeconds: 5})
				wg.Wait()
				require.NoError(t, bindErr)
				require.NoError(t, legacyErr)
				var created struct {
					RequestID string `json:"request_id"`
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
				require.NotEmpty(t, created.RequestID)
				if mode == "other-owner" {
					require.Equal(t, raw, created.RequestID)
				} else {
					require.NotEqual(t, accepted.PublicID, created.RequestID)
				}
				selected, err := gw.ResolveGrokMediaVideoRequestAccount(ctx, key.GroupID, created.RequestID, legacyKey.UserID, legacyKey.ID)
				require.NoError(t, err)
				require.Equal(t, legacyAccount.ID, selected)
				_, err = gw.LegacyVideoContext(ctx, &legacyKey, selected, created.RequestID)
				require.NoError(t, err)
				durable, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, accepted.PublicID, user.ID, key.ID, key.GroupID)
				require.NoError(t, err)
				require.Equal(t, a.ID, durable.AccountID)
				legacy, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, created.RequestID, legacyKey.UserID, legacyKey.ID, legacyKey.GroupID)
				require.NoError(t, err)
				require.Nil(t, legacy)
				require.NoError(t, s.RejectVideo(ctx, durable))
			})
		}
	})
	t.Run("same provider source cannot gain another billing identity", func(t *testing.T) {
		legacyAccount := *a
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO accounts(name,platform,type) VALUES('source fixture','grok','apikey') RETURNING id").Scan(&legacyAccount.ID))
		legacyInput, legacyQuote := *in, *quote
		legacyInput.Account, legacyQuote.AccountID = &legacyAccount, legacyAccount.ID
		publish := func(gw *service.OpenAIGatewayService, k *service.APIKey, raw string) (string, error) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/generations", nil)
			result := &service.OpenAIForwardResult{ResponseID: raw, VideoResponseStatus: http.StatusOK, VideoResponseBody: []byte(`{"request_id":"` + raw + `","status":"pending"}`)}
			err := gw.PublishLegacyVideo(ctx, c, k, &legacyAccount, service.GrokMediaEndpointVideosGenerations, result, service.GrokVideoPendingBilling{Model: "public", VideoDurationSeconds: 5})
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(w.Body.String()), nil
		}
		const raw = "same-source"
		v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, nil)
		require.NoError(t, err)
		bound, err := s.AcceptVideo(ctx, v, raw)
		require.NoError(t, err)
		body, err := publish(gatewayForTest(), key, raw)
		require.NoError(t, err)
		var created struct {
			RequestID string `json:"request_id"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &created))
		require.NotEqual(t, raw, created.RequestID)
		for _, k := range []*service.APIKey{key, {UserID: key.UserID + 1, ID: key.ID + 1, GroupID: key.GroupID, Group: key.Group}} {
			_, err := publish(gatewayForTest(), k, raw)
			require.Error(t, err)
		}
		duplicate, err := s.BeginVideo(ctx, service.VideoProtocolGrok, &legacyInput, &legacyQuote, nil)
		require.NoError(t, err)
		_, err = worker().AcceptVideo(ctx, duplicate, raw)
		require.Error(t, err)
		status, err := worker().ReconcileVideo(ctx, duplicate.Snapshot.ReconciliationID, nil, 99, "admin")
		require.NoError(t, err)
		require.True(t, status.CandidateSourceConflict)
		require.Equal(t, raw, status.CandidateID)
		otherUser := service.User{Balance: 10}
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('source-owner@example.test','fixture',10) RETURNING id").Scan(&otherUser.ID))
		otherKey := service.APIKey{Key: "other-source-fixture", User: &otherUser, UserID: otherUser.ID, GroupID: key.GroupID, Group: group}
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name) VALUES($1,$2,$3,'source fixture') RETURNING id", otherUser.ID, group.ID, otherKey.Key).Scan(&otherKey.ID))
		foreignInput := legacyInput
		foreignInput.User, foreignInput.APIKey = &otherUser, &otherKey
		foreignTask, err := s.BeginVideo(ctx, service.VideoProtocolGrok, &foreignInput, &legacyQuote, nil)
		require.NoError(t, err)
		_, err = worker().AcceptVideo(ctx, foreignTask, raw)
		require.Error(t, err)
		require.NoError(t, s.RejectVideo(ctx, foreignTask))
		// A known duplicate may not become a new billing identity after the
		// time-limited legacy source claim expires. Keep its candidate for ops.
		s.MarkVideoUnknown(ctx, duplicate, raw)
		require.NoError(t, rdb.Del(ctx, fmt.Sprintf("%s%s:%d:%s", videoSourcePrefix, service.VideoProtocolGrok, legacyAccount.ID, raw)).Err())
		_, err = worker().AcceptVideo(ctx, duplicate, raw)
		require.Error(t, err)
		_, err = worker().ReconcileVideo(ctx, duplicate.Snapshot.ReconciliationID, &service.VideoTaskRecovery{VideoTaskIdentity: status.VideoTaskIdentity, CandidateID: raw, Action: "bind", Confirmed: true, UpstreamID: raw}, 99, "admin")
		require.Error(t, err)
		_, err = gatewayForTest().LegacyVideoContext(ctx, key, legacyAccount.ID, created.RequestID)
		require.NoError(t, err)
		require.NoError(t, s.RejectVideo(ctx, duplicate))
		require.NoError(t, s.RejectVideo(ctx, bound))
		// A simultaneous durable bind and legacy publication for the same source
		// must choose exactly one billing identity, even on separate gateways.
		const raceRaw = "same-source-race"
		raceTask, err := s.BeginVideo(ctx, service.VideoProtocolGrok, &legacyInput, &legacyQuote, nil)
		require.NoError(t, err)
		result := make(chan error, 1)
		go func() { _, e := worker().AcceptVideo(ctx, raceTask, raceRaw); result <- e }()
		_, legacyErr := publish(gatewayForTest(), key, raceRaw)
		durableErr := <-result
		require.NotEqual(t, legacyErr == nil, durableErr == nil)
		require.NoError(t, s.RejectVideo(ctx, raceTask))
	})
	t.Run("conflicting candidate recovery", func(t *testing.T) {
		const candidate = "existing-task"
		existing, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, nil)
		require.NoError(t, err)
		owner, err := s.AcceptVideo(ctx, existing, candidate)
		require.NoError(t, err)
		require.NoError(t, s.RejectVideo(ctx, owner))
		for _, action := range []string{"reject", "bind"} {
			hold, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
			require.NoError(t, err)
			v, err := s.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, hold)
			hold.HandlerDone()
			require.NoError(t, err)
			s.MarkVideoUnknown(ctx, v, candidate)
			stale, err := ledger.SaveVideo(ctx, v.ID, service.VideoTaskChange{Observation: &service.VideoObservation{Failed: true}, Decision: &service.VideoTaskDecision{CandidateID: "wrong", Action: "reject", Reason: "provider verified"}})
			require.NoError(t, err)
			require.Equal(t, "pending", stale.State)
			require.Nil(t, stale.Snapshot.Video.Decision)

			_, err = s.AcceptVideo(ctx, v, candidate)
			require.Error(t, err)
			ref := v.Snapshot.ReconciliationID
			status, err := s.ReconcileVideo(ctx, ref, nil, 99, "admin")
			require.NoError(t, err)
			req := &service.VideoTaskRecovery{VideoTaskIdentity: status.VideoTaskIdentity, Action: action, Confirmed: true}
			if action == "bind" {
				req.UpstreamID = "corrected"
			}
			for _, evidence := range [][2]string{{"wrong", "provider verified"}, {candidate, ""}} {
				req.CandidateID, req.Reason = evidence[0], evidence[1]
				_, err = s.ReconcileVideo(ctx, ref, req, 99, "admin")
				require.Error(t, err)
			}
			req.CandidateID, req.Reason = candidate, "provider verified"
			result, err := s.ReconcileVideo(ctx, ref, req, 99, "admin")
			require.NoError(t, err)
			var decision string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT snapshot#>>'{Video,Decision,Reason}' FROM audio_generation_tasks WHERE task_id=$1", v.ID).Scan(&decision))
			require.Equal(t, "provider verified", decision)
			if action == "bind" {
				require.Equal(t, "corrected", result.UpstreamID)
				require.NoError(t, s.RejectVideo(ctx, v))
			} else {
				require.Equal(t, "failed", result.State)
			}
			_, err = s.AcceptVideo(ctx, v, candidate)
			require.Error(t, err)
			alive, err := cache.(service.InflightBalanceReservationRenewer).RenewInflightBalance(ctx, user.ID, v.Snapshot.Quote.AudioReservation.RequestID, time.Hour)
			require.NoError(t, err)
			require.False(t, alive)
		}
	})
	t.Run("lost insert acknowledgements", func(t *testing.T) {
		ledger = &lostVideoAck{AudioTaskRepository: realLedger}
		defer func() { ledger = realLedger }()
		w := worker()
		h, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 3)
		require.NoError(t, err)
		candidate, err := w.BeginVideo(ctx, service.VideoProtocolGrok, in, quote, h)
		h.HandlerDone()
		require.NoError(t, err)
		other, e := billing.ReserveMediaCharge(ctx, user, key, group, nil, 8)
		require.Error(t, e)
		require.Nil(t, other)
		require.NoError(t, w.RejectVideo(ctx, candidate))
	})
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
	ledger = &lostVideoAck{AudioTaskRepository: realLedger, failReads: true}
	lostWriter := worker()
	ledger = realLedger
	require.ErrorIs(t, lostWriter.ObserveVideo(ctx, task, obs), context.DeadlineExceeded)
	extra, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 7)
	require.Error(t, err)
	require.Nil(t, extra)
	redisServer.FlushAll()
	fault.fail.Store(true)
	require.ErrorContains(t, s.ObserveVideo(ctx, task, obs), "crash after financial commit")
	saved, err := ledger.Get(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "ready", saved.State)
	require.NotNil(t, saved.Snapshot.Video.Additional)
	require.InDelta(t, 1, saved.Snapshot.Video.Additional.Amount, 1e-8)
	alive, err = renewer.RenewInflightBalance(ctx, user.ID, saved.Snapshot.Video.Additional.Hold.RequestID, time.Hour)
	require.NoError(t, err)
	require.True(t, alive)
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
		require.Equal(t, int64(1), stats.AccountCostUnknownCount)
		start, end := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		filtered, err := logs.GetStatsWithFilters(ctx, UsageLogFilters{AccountID: a.ID})
		require.NoError(t, err)
		require.Equal(t, int64(1), filtered.TotalAccountCostUnknownCount)
		usageHistory, err := logs.GetAccountUsageStats(ctx, a.ID, start, end)
		require.NoError(t, err)
		require.Equal(t, int64(1), usageHistory.Summary.AccountCostUnknownCount)
		require.NotEmpty(t, usageHistory.Models)
		require.Equal(t, int64(1), usageHistory.Models[0].AccountCostUnknownCount)
		require.NotEmpty(t, usageHistory.Endpoints)
		require.Equal(t, int64(1), usageHistory.Endpoints[0].AccountCostUnknownCount)
		gemini, err := logs.GetGeminiUsageTotalsBatch(ctx, []int64{a.ID}, start, end)
		require.NoError(t, err)
		require.Equal(t, int64(1), gemini[a.ID].ProUnknownCount)
		agg := newDashboardAggregationRepositoryWithSQL(db)
		require.NoError(t, agg.upsertHourlyAggregates(ctx, start.Truncate(time.Hour), end.Add(time.Hour)))
		require.NoError(t, agg.upsertDailyAggregates(ctx, start.Add(-time.Hour*24), end.Add(time.Hour*24)))
		direct, cached := &DashboardStats{}, &DashboardStats{}
		require.NoError(t, logs.fillDashboardUsageStatsFromUsageLogs(ctx, direct, start, end, start, time.Now()))
		require.NoError(t, logs.fillDashboardUsageStatsAggregated(ctx, cached, time.Now(), time.Now()))
		for _, d := range []*DashboardStats{direct, cached} {
			require.Equal(t, int64(1), d.TotalAccountCostUnknownCount)
			require.InDelta(t, 14.2, d.TotalAccountCost, 1e-8)
		}

	})
	t.Run("additional approval survives disabled reservations and exhausted balance", func(t *testing.T) {
		ledger = &lostVideoAck{AudioTaskRepository: realLedger}
		s = worker()
		ledger = realLedger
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
	t.Run("same provider ID on independent accounts", func(t *testing.T) {
		var owner service.User
		owner.Balance = 10
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('video-other@example.test','fixture',10) RETURNING id").Scan(&owner.ID))
		otherKey := &service.APIKey{User: &owner, UserID: owner.ID, Group: group, GroupID: &group.ID}
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name) VALUES($1,$2,'other-private','other') RETURNING id", owner.ID, group.ID).Scan(&otherKey.ID))
		for i, k := range []*service.APIKey{otherKey, otherKey, key} {
			other := *a
			require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO accounts(name,platform,type) VALUES('collision','grok','apikey') RETURNING id").Scan(&other.ID))
			next := *in
			next.Account = &other
			next.APIKey = k
			next.User = k.User
			q := *quote
			q.AccountID = other.ID
			v, err := worker().BeginVideo(ctx, service.VideoProtocolGrok, &next, &q, nil)
			require.NoError(t, err)
			bound, err := worker().AcceptVideo(ctx, v, "collision")
			require.NoError(t, err)
			require.Equal(t, "collision", bound.UpstreamID)
			if i == 1 {
				require.True(t, strings.HasPrefix(bound.PublicID, "va-video-"))
			} else {
				require.Equal(t, "collision", bound.PublicID)
			}
			restored, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, bound.PublicID, k.UserID, k.ID, k.GroupID)
			require.NoError(t, err)
			require.Equal(t, other.ID, restored.AccountID)
			if i == 2 {
				require.NoError(t, worker().RejectVideo(ctx, restored))
				continue
			}
			done := service.VideoObservation{Count: 1, DurationSeconds: 5, Resolution: "720p"}
			if i == 0 {
				result := make(chan error, 2)
				for _, n := range []int{5, 10} {
					go func() { o := done; o.DurationSeconds = n; result <- worker().ObserveVideo(ctx, restored, o) }()
				}
				first, second := <-result, <-result
				require.NotEqual(t, first == nil, second == nil)
			} else {
				require.NoError(t, worker().ObserveVideo(ctx, restored, done))
			}
			final, err := worker().LookupVideo(ctx, service.VideoProtocolGrok, bound.PublicID, k.UserID, k.ID, k.GroupID)
			require.NoError(t, err)
			require.Equal(t, "settled", final.State)
			winner := *final.Snapshot.Video.Observation
			require.NoError(t, worker().ObserveVideo(ctx, final, winner))
			if i == 1 {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/"+final.PublicID, nil)
				_, err = gatewayForTest().ForwardGrokMedia(service.WithVideoTask(ctx, final), c, &other, service.GrokMediaEndpointVideoStatus, final.PublicID, nil, "")
				require.NoError(t, err)
				require.Contains(t, recorder.Body.String(), `"request_id":"`+final.PublicID+`"`)
				require.Contains(t, recorder.Body.String(), "/v1/videos/"+final.PublicID+"/content")
			}
			var actual, upstream float64
			require.NoError(t, db.QueryRowContext(ctx, "SELECT actual_cost,account_stats_cost FROM usage_logs WHERE request_id=$1 AND account_id=$2", v.ID, other.ID).Scan(&actual, &upstream))
			require.InDelta(t, float64(winner.DurationSeconds)*.2, actual, 1e-8)
			require.InDelta(t, float64(winner.DurationSeconds)*.14, upstream, 1e-8)
		}
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs WHERE user_id=$1", owner.ID).Scan(&count))
		require.Equal(t, 2, count)
	})
}

type compatibleVideoMockTransport struct {
	service.HTTPUpstream
	gets       atomic.Int32
	statusBody string
}

type concurrentVideoObservationLedger struct {
	service.AudioTaskRepository
	observations atomic.Int32
	allObserved  chan struct{}
}

func (l *concurrentVideoObservationLedger) SaveVideo(ctx context.Context, id string, c service.VideoTaskChange) (*service.AudioTask, error) {
	if c.ReserveAdditional != nil && l.allObserved != nil {
		// Keep the durable attachment unavailable while peers attempt admission.
		select {
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	current, err := l.AudioTaskRepository.SaveVideo(ctx, id, c)
	if err == nil && c.Observation != nil && l.allObserved != nil {
		if l.observations.Add(1) == 3 {
			close(l.allObserved)
		}
		select {
		case <-l.allObserved:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return current, err
}

func (m *compatibleVideoMockTransport) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Host != "mock.test" || r.Header.Get("Authorization") != "Bearer fake-key" {
		return nil, errors.New("unexpected upstream request")
	}
	m.gets.Add(1)
	body := `{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/private-1","duration_seconds":5,"resolution":"720p"},{"url":"https://result.test/private-2","duration_seconds":10,"resolution":"768p"}]}}`
	if m.statusBody != "" {
		body = m.statusBody
	}
	if r.URL.Path == "/v1/tasks/job/events" {
		body = `{"items":[{"event_type":"completed","payload":{"task_no":"job","video_url":"https://result.test/private-2"}}]}`
	} else if r.URL.Path != "/v1/tasks/job" {
		return nil, errors.New("unexpected task path")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestPostgresCompatibleVideoTaskSettlement(t *testing.T) {
	for _, scenario := range []string{"mixed", "custom", "unquoted", "free", "subscription"} {
		t.Run(scenario, func(t *testing.T) { testPostgresCompatibleVideoTaskSettlement(t, scenario) })
	}
}
func testPostgresCompatibleVideoTaskSettlement(t *testing.T, scenario string) {
	if timezone.Name() == "Local" {
		require.NoError(t, timezone.Init("UTC"))
	}
	ctx := t.Context()
	db := openBaselineV0228Postgres(t, ctx)
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	group := &service.Group{Platform: service.PlatformOpenAI, RateMultiplier: 2}
	user := &service.User{Balance: 6}
	a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fake-key", "base_url": "https://mock.test/v1"}}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO groups(name,platform) VALUES('compatible video','openai') RETURNING id").Scan(&group.ID))
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('compatible@example.test','fixture',6) RETURNING id").Scan(&user.ID))
	var subscription *service.UserSubscription
	if scenario == "subscription" {
		daily := 6.0
		group.SubscriptionType, group.DailyLimitUSD = service.SubscriptionTypeSubscription, &daily
		subscription = &service.UserSubscription{UserID: user.ID, GroupID: group.ID}
		require.NoError(t, db.QueryRowContext(ctx, `
			INSERT INTO user_subscriptions(user_id,group_id,starts_at,expires_at)
			VALUES($1,$2,NOW(),NOW()+INTERVAL '1 day') RETURNING id`, user.ID, group.ID).Scan(&subscription.ID))
	}
	key := &service.APIKey{Key: "fake-user-key", User: user, UserID: user.ID, GroupID: &group.ID, Group: group, Quota: 10, RateLimit1d: 10}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name,quota,rate_limit_1d) VALUES($1,$2,$3,'compatible',10,10) RETURNING id", user.ID, group.ID, key.Key).Scan(&key.ID))
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO accounts(name,platform,type,credentials) VALUES('compatible','openai','apikey','{"api_key":"fake-key","base_url":"https://mock.test/v1"}'::jsonb) RETURNING id`).Scan(&a.ID))
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	keys := NewAPIKeyRepository(client, db)
	redisServer := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cache := NewBillingCache(rdb)
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 6))
	billing := service.NewBillingCacheService(cache, NewUserRepository(client, db), NewUserSubscriptionRepository(client), keys, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	ledger := &concurrentVideoObservationLedger{AudioTaskRepository: NewAudioTaskRepository(db)}
	transport := &compatibleVideoMockTransport{}
	gatewayForTest := func() *service.OpenAIGatewayService {
		gateway := service.NewOpenAIGatewayService(NewAccountRepository(client, db, nil), newUsageLogRepositoryWithSQL(client, db), NewUsageBillingRepository(client, db), nil, nil, nil, NewGatewayCache(rdb), cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, transport, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
		service.NewAudioTaskService(ledger, gateway, service.NewAPIKeyService(keys, nil, nil, nil, nil, nil, cfg))
		return gateway
	}
	gateway := gatewayForTest()
	q := &service.VideoQuote{Endpoint: service.CompatibleVideoCreate, Input: service.VideoPricingInput{Model: "public", Resolution: "720p", DurationSeconds: 5, Count: 2, RateMultiplier: 2, PricingAt: time.Now()}, Customer: service.VideoPriceSelection{Matched: true, Unit: service.VideoPricingUnitPerSecond, UnitPrice: .1}, CustomerSecondPrices: map[string]float64{"720p": .1, "768p": .2}, AccountSelection: &service.VideoPriceSelection{Matched: true, Unit: service.VideoPricingUnitPerSecond, UnitPrice: .03}, AccountSecondPrices: map[string]float64{"720p": .03, "768p": .04}, AccountMultiplier: 1.5, AccountID: a.ID, OriginalModel: "public", ChannelMappedModel: "mapped", UpstreamModel: "upstream", QuotedAmount: 2, ReservedAmount: 2}
	expected := 5.0
	expectedCount := 2
	if scenario == "custom" {
		q.StrictResolution = true
		q.Input.Resolution = "704p"
		q.CustomerSecondPrices = map[string]float64{"704p": .1, "928p": .2}
		q.AccountSecondPrices = map[string]float64{"704p": .03, "928p": .04}
		transport.statusBody = `{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/private-1","duration_seconds":5,"size":"1408x704"},{"url":"https://result.test/private-2","duration_seconds":10,"resolution":928}]}}`
	}
	if scenario == "unquoted" || scenario == "free" {
		// One successful unexpected resolution and one explicitly failed child.
		transport.statusBody = `{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/private-2","duration_seconds":30,"resolution":"768p","status":"succeeded"},{"status":"failed"}]}}`
		q.CustomerSecondPrices = map[string]float64{"720p": .1}
		q.AccountSecondPrices = map[string]float64{"720p": .03}
		expected = 6
		expectedCount = 1
		if scenario == "free" {
			q.Customer.UnitPrice = 0
			q.CustomerSecondPrices["720p"] = 0
			q.QuotedAmount = 0
			q.ReservedAmount = 0
			expected = 0
		}
	}
	hold, err := billing.ReserveMediaCharge(ctx, user, key, group, subscription, q.ReservedAmount)
	require.NoError(t, err)
	intent, err := gateway.AudioTasks().BeginVideo(ctx, service.VideoProtocolCompatible, &service.OpenAIRecordUsageInput{APIKey: key, User: user, Account: a, Subscription: subscription}, q, hold)
	hold.HandlerDone()
	require.NoError(t, err)
	task, err := gateway.AudioTasks().AcceptVideo(ctx, intent, "job")
	require.NoError(t, err)
	// An identical task number in a different upstream principal or account
	// cannot be queried using an old task context, even at the same origin.
	wrong := *a
	wrong.Credentials = map[string]any{"api_key": "other-fake-key", "base_url": "https://mock.test/v1"}
	_, err = gateway.ForwardCompatibleVideo(service.WithVideoTask(ctx, task), nil, &wrong, service.CompatibleVideoStatus, task.PublicID, nil, "")
	require.Error(t, err)
	wrong.ID++
	wrong.Credentials = a.Credentials
	_, err = gateway.ForwardCompatibleVideo(service.WithVideoTask(ctx, task), nil, &wrong, service.CompatibleVideoStatus, task.PublicID, nil, "")
	require.Error(t, err)
	require.Zero(t, transport.gets.Load())
	require.NoError(t, cache.InvalidateUserBalance(ctx, user.ID))
	require.NoError(t, rdb.FlushDB(ctx).Err())
	// Admission must read balance and quota using the lock transaction's
	// connection. A nested pool checkout would stall with a single connection.
	db.SetMaxOpenConns(1)
	expectedGETs := int32(4)
	if scenario == "mixed" {
		// Simulate a SQL write failure after admission, while the task row
		// remains locked. The supplemental hold must be released immediately.
		_, err = db.ExecContext(ctx, `
			CREATE FUNCTION reject_video_supplement() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF NEW.snapshot#>'{Video,Additional}' IS NOT NULL THEN
					RAISE EXCEPTION 'injected supplement write failure';
				END IF;
				RETURN NEW;
			END $$;
			CREATE TRIGGER reject_supplement BEFORE UPDATE OF snapshot ON audio_generation_tasks
			FOR EACH ROW EXECUTE FUNCTION reject_video_supplement()`)
		require.NoError(t, err)
		_, err = gateway.ForwardCompatibleVideo(service.WithVideoTask(ctx, task), nil, a, service.CompatibleVideoStatus, task.PublicID, nil, "")
		require.ErrorContains(t, err, "injected supplement write failure")
		expectedGETs++
		saved, err := ledger.Get(ctx, task.ID)
		require.NoError(t, err)
		require.Equal(t, "ready", saved.State)
		require.Nil(t, saved.Snapshot.Video.Additional)
		probe, err := billing.ReserveMediaCharge(ctx, user, key, group, nil, 4)
		require.NoError(t, err, "only the original $2 may remain reserved after the failed write")
		probe.HandlerDone()
		_, err = db.ExecContext(ctx, "DROP TRIGGER reject_supplement ON audio_generation_tasks")
		require.NoError(t, err)
	}
	if scenario == "unquoted" {
		// A genuinely insufficient balance must still deny the excess. After
		// replenishing the balance, retry the same frozen terminal evidence.
		_, err = db.ExecContext(ctx, "UPDATE users SET balance=5 WHERE id=$1", user.ID)
		require.NoError(t, err)
		require.NoError(t, cache.InvalidateUserBalance(ctx, user.ID))
		_, err = gateway.ForwardCompatibleVideo(service.WithVideoTask(ctx, task), nil, a, service.CompatibleVideoStatus, task.PublicID, nil, "")
		require.ErrorIs(t, err, service.ErrInsufficientBalance)
		expectedGETs++
		saved, err := ledger.Get(ctx, task.ID)
		require.NoError(t, err)
		require.Equal(t, "ready", saved.State)
		require.Nil(t, saved.Snapshot.Video.Additional)
		_, err = db.ExecContext(ctx, "UPDATE users SET balance=6 WHERE id=$1", user.ID)
		require.NoError(t, err)
		require.NoError(t, cache.InvalidateUserBalance(ctx, user.ID))
	}
	if subscription != nil {
		_, err = db.ExecContext(ctx, "UPDATE user_subscriptions SET daily_usage_usd=2 WHERE id=$1", subscription.ID)
		require.NoError(t, err)
		_, err = gateway.ForwardCompatibleVideo(service.WithVideoTask(ctx, task), nil, a, service.CompatibleVideoStatus, task.PublicID, nil, "")
		require.ErrorIs(t, err, service.ErrDailyLimitExceeded)
		expectedGETs++
		saved, err := ledger.Get(ctx, task.ID)
		require.NoError(t, err)
		require.Nil(t, saved.Snapshot.Video.Additional)
		_, err = db.ExecContext(ctx, "UPDATE user_subscriptions SET daily_usage_usd=0 WHERE id=$1", subscription.ID)
		require.NoError(t, err)
	}
	ledger.allObserved = make(chan struct{})
	// Reconstruct the service after losing Redis. Concurrent observations must
	// restore the original hold, reserve the excess and debit just once.
	errs := make(chan error, 3)
	for _, endpoint := range []service.GrokMediaEndpoint{service.CompatibleVideoStatus, service.CompatibleVideoEvents, service.CompatibleVideoStatus} {
		go func() {
			g := gatewayForTest()
			restored, e := g.AudioTasks().LookupVideo(ctx, service.VideoProtocolCompatible, task.PublicID, user.ID, key.ID, key.GroupID)
			if e != nil {
				errs <- e
				return
			}
			_, e = g.ForwardCompatibleVideo(service.WithVideoTask(ctx, restored), nil, a, endpoint, task.PublicID, nil, "")
			errs <- e
		}()
	}
	var observationErr error
	for range 3 {
		observationErr = errors.Join(observationErr, <-errs)
	}
	require.NoError(t, observationErr)
	restored, err := gatewayForTest().AudioTasks().LookupVideo(ctx, service.VideoProtocolCompatible, task.PublicID, user.ID, key.ID, key.GroupID)
	require.NoError(t, err)
	require.Equal(t, "settled", restored.State)
	require.Len(t, restored.Snapshot.Video.Observation.Outputs, expectedCount)
	if scenario == "unquoted" {
		require.NotNil(t, restored.Snapshot.Video.Additional)
		require.InDelta(t, 4, restored.Snapshot.Video.Additional.Amount, 1e-8)
	}
	var balance, actual, quota, rate float64
	var cost sql.NullFloat64
	var count, videoCount int
	var unknown bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", user.ID).Scan(&balance))
	if subscription != nil {
		require.InDelta(t, 6, balance, 1e-8)
		var daily float64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT daily_usage_usd FROM user_subscriptions WHERE id=$1", subscription.ID).Scan(&daily))
		require.InDelta(t, expected, daily, 1e-8)
	} else {
		require.InDelta(t, 6-expected, balance, 1e-8)
	}
	require.NoError(t, db.QueryRowContext(ctx, "SELECT quota_used,usage_1d FROM api_keys WHERE id=$1", key.ID).Scan(&quota, &rate))
	require.InDelta(t, expected, quota, 1e-8)
	require.InDelta(t, expected, rate, 1e-8)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*),sum(actual_cost),sum(account_stats_cost),bool_or(account_stats_cost_unknown),sum(video_count) FROM usage_logs WHERE request_id=$1", task.ID).Scan(&count, &actual, &cost, &unknown, &videoCount))
	require.Equal(t, 1, count)
	require.Equal(t, expectedCount, videoCount)
	require.InDelta(t, expected, actual, 1e-8)
	if scenario == "mixed" || scenario == "custom" || subscription != nil {
		require.True(t, cost.Valid)
		require.InDelta(t, .55, cost.Float64, 1e-8)
		require.False(t, unknown)
	} else {
		require.False(t, cost.Valid)
		require.True(t, unknown)
	}
	require.Equal(t, expectedGETs, transport.gets.Load())
	if scenario != "free" {
		renewer := cache.(service.InflightBalanceReservationRenewer)
		for _, reservation := range []*service.TaskInflightReservation{
			restored.Snapshot.Quote.AudioReservation, restored.Snapshot.Video.Additional.Hold,
		} {
			require.NotNil(t, reservation)
			alive, err := renewer.RenewInflightBalance(ctx, user.ID, reservation.RequestID, time.Hour)
			require.NoError(t, err)
			require.False(t, alive, "settled holds must be released")
			for _, scope := range reservation.Scopes {
				_, holdKey := billingInflightScopeKeys(scope)
				require.False(t, rdb.HExists(ctx, holdKey, reservation.RequestID).Val(), "settled scope hold must be released")
			}
		}
	}
	snapshot, err := json.Marshal(restored)
	require.NoError(t, err)
	for _, secret := range []string{"fake-key", "fake-user-key", "private-1", "private-2", "mock.test"} {
		require.NotContains(t, string(snapshot), secret)
	}
}
