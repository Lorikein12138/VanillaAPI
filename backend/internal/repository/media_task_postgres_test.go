//go:build (unit && postgres) || integration

package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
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
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// One signed 16-bit mono PCM sample at 8 kHz.
const mockMediaWAV = "RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00"

type mockMediaTransport struct {
	service.HTTPUpstream
	posts        atomic.Int32
	syncResponse *http.Response
	pollResponse string
}

func (m *mockMediaTransport) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	fail := errors.New("unexpected media request")
	if req.Header.Get("Authorization") != "Bearer test-credential" || req.URL.RawQuery != "" {
		return nil, fail
	}
	status := 200
	var body string
	switch req.URL.Host {
	case "voice.example":
		switch req.Method + " " + req.URL.Path {
		case "POST /v1/audio/speech":
			raw, err := io.ReadAll(req.Body)
			if err != nil || gjson.GetBytes(raw, "model").String() != "voice-wire" || gjson.GetBytes(raw, "voice").String() != "warm" {
				return nil, fail
			}
			m.posts.Add(1)
			if gjson.GetBytes(raw, "response_format").String() == "sync" {
				if m.syncResponse != nil {
					return m.syncResponse, nil
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/wav"}, "X-Billable-Seconds": {"60"}}, Body: io.NopCloser(strings.NewReader(mockMediaWAV))}, nil
			}
			status = 504
			body = `{"error":{"code":"task_incomplete","task_no":"shared"}}`
		case "GET /v1/tasks/shared":
			body = `{"task_no":"shared","status":"succeeded","usage":{"billable_seconds":"3.125"},"output":{"audio_url":"https://voice.example/file"}}`
			if m.pollResponse != "" {
				body = m.pollResponse
			}
		case "GET /v1/tasks/shared/events":
			body = `{"items":[{"event_type":"completed","payload":{"progress":100,"audio_url":"https://voice.example/unpaid","account_id":6}}]}`
		default:
			return nil, fail
		}
	case "art.example":
		switch req.Method + " " + req.URL.Path {
		case "POST /v1/images/edits":
			if err := req.ParseMultipartForm(1 << 20); err != nil || req.FormValue("model") != "art-wire" || len(req.MultipartForm.File["image[]"]) != 1 {
				return nil, fail
			}
			m.posts.Add(1)
			body = `{"job":{"id":"shared","state":"queued"}}`
		case "GET /v1/tasks/shared":
			body = `{"job":{"id":"shared","state":"done"},"outputs":[{"url":"https://art.example/a"},{"url":"https://art.example/b"}]}`
		default:
			return nil, fail
		}
	default:
		return nil, fail
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestPostgresMediaTaskSettlement(t *testing.T) {
	if timezone.Name() == "Local" {
		require.NoError(t, timezone.Init("UTC"))
	}
	ctx := t.Context()
	db := openBaselineV0228Postgres(t, ctx)
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	g := &service.Group{Platform: service.PlatformOpenAI, RateMultiplier: 2}
	user := &service.User{Balance: 10}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO groups(name,platform) VALUES('media','openai') RETURNING id").Scan(&g.ID))
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('user@example.test','fixture',10) RETURNING id").Scan(&user.ID))
	key := &service.APIKey{Key: "test-client", Group: g, GroupID: &g.ID, User: user, UserID: user.ID, Quota: 10}
	require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name,quota) VALUES($1,$2,$3,'media',10) RETURNING id", user.ID, g.ID, key.Key).Scan(&key.ID))
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	keys := NewAPIKeyRepository(client, db)
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cache := NewBillingCache(rdb)
	require.NoError(t, cache.SetUserBalance(ctx, user.ID, 10))
	billing := service.NewBillingCacheService(cache, NewUserRepository(client, db), NewUserSubscriptionRepository(client), keys, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	transport := &mockMediaTransport{}
	repo := newAccountRepositoryWithSQL(client, db, nil)
	restart := func() *service.AudioTaskService {
		gateway := service.NewOpenAIGatewayService(repo, newUsageLogRepositoryWithSQL(client, db), NewUsageBillingRepository(client, db), nil, nil, nil, NewGatewayCache(rdb), cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, transport, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
		service.NewAudioTaskService(NewAudioTaskRepository(db), gateway, service.NewAPIKeyService(keys, nil, nil, nil, nil, nil, cfg))
		return gateway.AudioTasks()
	}
	seen := map[string]bool{}
	for _, kind := range []string{"voice", "art"} {
		a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test-credential", "base_url": "https://" + kind + ".example/v1"}, Extra: map[string]any{"openai_audio_speech_enabled": true, "openai_image_tasks_enabled": true}}
		credentials, err := json.Marshal(a.Credentials)
		require.NoError(t, err)
		require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO accounts(name,platform,type,credentials,extra) VALUES($1,'openai','apikey',$2::jsonb,'{"openai_audio_speech_enabled":true,"openai_image_tasks_enabled":true}') RETURNING id`, kind, string(credentials)).Scan(&a.ID))
		_, err = db.ExecContext(ctx, "INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", g.ID, a.ID)
		require.NoError(t, err)
		snapshot, err := repo.ListPlazaModelMembers(ctx, []int64{g.ID})
		require.NoError(t, err)
		require.NotEmpty(t, snapshot[g.ID])
		require.NotContains(t, snapshot[g.ID][0].Credentials, "api_key")
		require.Equal(t, true, snapshot[g.ID][0].Credentials["has_api_key"])
		require.True(t, snapshot[g.ID][0].SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySpeech))
		q := &service.VideoQuote{AccountMultiplier: 1, AccountID: a.ID, OriginalModel: kind, ChannelMappedModel: kind, UpstreamModel: kind + "-wire", Input: service.VideoPricingInput{Model: kind, RateMultiplier: 2, PricingAt: time.Now(), Count: 1}, Media: &service.MediaPriceSnapshot{Version: 1, Mode: service.BillingModeAudio, UnitPrice: .1, StatsUnitPrice: .05, EstimatedMS: 1000}, ReservedAmount: .2, QuotedAmount: .2}
		path, typ := service.SpeechPath, "application/json"
		body := []byte(`{"model":"voice","voice":"warm","input":"secret-prompt","wait":true}`)
		expected := .625
		if kind == "art" {
			q.Input.Count = 3
			q.Media = &service.MediaPriceSnapshot{Version: 1, Mode: service.BillingModeImage, UnitPrice: .25, StatsUnitPrice: .15, Tier: "2K", ReferenceCount: 1, ReferenceFee: .125}
			q.ReservedAmount, q.QuotedAmount = 1.625, 1.625
			path = "/v1/images/edits"
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			require.NoError(t, writer.WriteField("model", "art"))
			file, e := writer.CreateFormFile("image[]", "test.png")
			require.NoError(t, e)
			_, e = file.Write([]byte("secret-prompt"))
			require.NoError(t, e)
			require.NoError(t, writer.Close())
			body, typ = buf.Bytes(), writer.FormDataContentType()
			expected = 1.125
		}
		if kind == "voice" {
			key.Quota = .3
			key.RateLimit5h = .31
			_, err = db.ExecContext(ctx, "UPDATE api_keys SET quota=0.3,rate_limit_5h=0.31 WHERE id=$1", key.ID)
			require.NoError(t, err)
		}
		in := &service.OpenAIRecordUsageInput{APIKey: key, User: user, Account: a, InboundEndpoint: path, UpstreamEndpoint: path}
		result, err := restart().CreateMedia(ctx, nil, in, q, body, typ)
		require.NoError(t, err)
		require.Equal(t, 202, result.Status)
		public := gjson.GetBytes(result.Body, "task_no").String()
		require.True(t, strings.HasPrefix(public, "va-media-"))
		require.False(t, seen[public])
		seen[public] = true
		require.NoError(t, rdb.FlushDB(ctx).Err())
		tasks := restart()
		_, err = tasks.LookupVideo(ctx, service.VideoProtocolCompatible, public, user.ID, key.ID+1, key.GroupID)
		require.Error(t, err)
		task, err := tasks.LookupVideo(ctx, service.VideoProtocolCompatible, public, user.ID, key.ID, key.GroupID)
		require.NoError(t, err)
		require.True(t, task.IsProtocolMedia())
		saved, err := json.Marshal(task.Snapshot)
		require.NoError(t, err)
		for _, private := range []string{"secret-prompt", "test-credential", "test-client"} {
			require.NotContains(t, string(saved), private)
		}
		if kind == "voice" {
			events, err := tasks.ReadMedia(ctx, task, true)
			require.NoError(t, err)
			require.NotContains(t, string(events.Body), "unpaid")
			require.NotContains(t, string(events.Body), "account_id")
			var count int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs").Scan(&count))
			require.Zero(t, count)
			for _, pending := range []string{
				`{"task_no":"shared","status":"succeeded","output":{"audio_url":"https://voice.example/file"}}`,
				`{"task_no":"shared","billable_seconds":2,"billable_duration_ms":1,"output":{"audio_url":"https://voice.example/file"}}`,
				`{"task_no":"shared","billable_seconds":1,"output":{"b64_json":"ZXJyb3I="}}`,
				`{"billable_seconds":1,"data":{"output":{"status":"processing","outputs":[{"url":"https://voice.example/file"}]}}}`,
				`{"billable_seconds":1,"data":{"job":{"id":"shared","error":{"code":"task_incomplete"}},"outputs":[{"url":"https://voice.example/file"}]}}`,
			} {
				transport.pollResponse = pending
				progress, e := tasks.ReadMedia(ctx, task, false)
				require.NoError(t, e)
				require.Equal(t, "running", gjson.GetBytes(progress.Body, "status").String())
				require.NotContains(t, string(progress.Body), "voice.example/file")
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs").Scan(&count))
				require.Zero(t, count)
			}
			transport.pollResponse = ""
			require.Equal(t, int32(1), transport.posts.Load())
			_, err = tasks.ReadMedia(ctx, task, false)
			require.ErrorIs(t, err, service.ErrAPIKeyQuotaExhausted)
			_, err = db.ExecContext(ctx, "UPDATE api_keys SET quota=10 WHERE id=$1", key.ID)
			require.NoError(t, err)
			_, err = tasks.ReadMedia(ctx, task, false)
			require.ErrorIs(t, err, service.ErrAPIKeyRateLimit5hExceeded)
			_, err = db.ExecContext(ctx, "UPDATE api_keys SET rate_limit_5h=10 WHERE id=$1", key.ID)
			require.NoError(t, err)
			key.Quota, key.RateLimit5h = 10, 10
		}
		failures := make(chan error, 3)
		for range 3 {
			go func() {
				out, e := restart().ReadMedia(ctx, task, false)
				if e == nil && (!strings.Contains(string(out.Body), kind+".example/") || gjson.GetBytes(out.Body, "task_no").String() != public) {
					e = errors.New("incorrect public output")
				}
				failures <- e
			}()
		}
		for range 3 {
			require.NoError(t, <-failures)
		}
		var count, images, duration int
		var amount float64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*),sum(actual_cost),sum(image_count),coalesce(sum(audio_duration_ms),0) FROM usage_logs WHERE request_id=$1", task.ID).Scan(&count, &amount, &images, &duration))
		require.Equal(t, 1, count)
		require.InDelta(t, expected, amount, 1e-8)
		if kind == "voice" {
			require.Equal(t, 3125, duration)
			require.Zero(t, images)
			syncBody := []byte(`{"model":"voice","voice":"warm","input":"hello","response_format":"sync"}`)
			_, err = restart().CreateMedia(ctx, nil, in, q, syncBody, typ)
			require.ErrorIs(t, err, service.ErrInsufficientBalance)
			var failed int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM audio_generation_tasks WHERE video_id IS NULL AND state='failed' AND released_at IS NOT NULL").Scan(&failed))
			require.Equal(t, 1, failed, "sync delivery without an ID must never be charged on retry")
			for i, bad := range []struct{ typ, body, seconds string }{
				{"audio/wav", mockMediaWAV, ""},
				{"application/json", `{"status":"succeeded","output":{"audio_url":"https://voice.example/file"}}`, ""},
				{"application/json", `{"billable_seconds":2,"output":{"audio_url":"https://voice.example/file"}}`, "1"},
				{"audio/mpeg", "upstream error", "1"},
				{"application/octet-stream", strings.Repeat("\x00", 13), "1"},
				{"application/json", `{"billable_seconds":1,"data":[{"url":"https://voice.example/file","error":"failed"}]}`, ""},
				{"application/json", `{"billable_seconds":1,"data":[{"b64_json":"ZXJyb3I="}]}`, ""},
			} {
				header := http.Header{"Content-Type": {bad.typ}}
				if bad.seconds != "" {
					header.Set("X-Billable-Seconds", bad.seconds)
				}
				transport.syncResponse = &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(bad.body))}
				out, e := restart().CreateMedia(ctx, nil, in, q, syncBody, typ)
				require.Error(t, e)
				require.Nil(t, out)
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM audio_generation_tasks WHERE video_id IS NULL AND state='failed' AND released_at IS NOT NULL").Scan(&failed))
				require.Equal(t, i+2, failed, bad.typ)
			}
			for i, body := range []string{
				`{"billable_seconds":1,"output":{"status":"failed","error":{"message":"failed"},"audios":[{"url":"https://voice.example/error"}]}}`,
				`{"billable_seconds":1,"data":{"job":{"id":"rejected","error":{"message":"failed"}},"outputs":[{"url":"https://voice.example/error"}]}}`,
			} {
				transport.syncResponse = &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
				out, e := restart().CreateMedia(ctx, nil, in, q, syncBody, typ)
				require.NoError(t, e)
				require.Equal(t, "failed", gjson.GetBytes(out.Body, "status").String())
				require.NotContains(t, string(out.Body), "voice.example/error")
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM audio_generation_tasks WHERE state='failed' AND released_at IS NOT NULL").Scan(&count))
				require.Equal(t, failed+i+1, count)
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs").Scan(&count))
				require.Equal(t, 1, count)
			}
			transport.syncResponse = nil
			_, err = db.ExecContext(ctx, "UPDATE users SET balance=100 WHERE id=$1", user.ID)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, "UPDATE audio_generation_tasks SET next_attempt_at=NOW() WHERE video_id IS NULL")
			require.NoError(t, err)
			processed, err := restart().RunOnce(ctx)
			require.NoError(t, err)
			require.False(t, processed)
			var after float64
			require.NoError(t, db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", user.ID).Scan(&after))
			require.Equal(t, 100.0, after)
			_, err = db.ExecContext(ctx, "UPDATE users SET balance=9.375 WHERE id=$1", user.ID)
			require.NoError(t, err)
			_, err = restart().CreateMedia(ctx, nil, in, q, body, typ)
			require.Error(t, err)
			var blocked bool
			require.NoError(t, db.QueryRowContext(ctx, "SELECT snapshot#>>'{Video,CandidateSourceConflict}'='true' FROM audio_generation_tasks WHERE state='pending' AND video_id IS NULL").Scan(&blocked))
			require.True(t, blocked)
			var ref string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT snapshot->>'ReconciliationID' FROM audio_generation_tasks WHERE state='pending' AND video_id IS NULL").Scan(&ref))
			recovery := restart()
			status, err := recovery.ReconcileVideo(ctx, ref, nil, 90, "fixture")
			require.NoError(t, err)
			require.True(t, status.CandidateSourceConflict)
			require.Equal(t, "shared", status.CandidateID)
			req := service.VideoTaskRecovery{VideoTaskIdentity: status.VideoTaskIdentity, CandidateID: status.CandidateID, Action: "reject", Confirmed: true, Reason: "duplicate upstream identity confirmed"}
			for _, mutate := range []func(*service.VideoTaskRecovery){
				func(x *service.VideoTaskRecovery) { x.AccountID++ },
				func(x *service.VideoTaskRecovery) { x.UserID++ },
				func(x *service.VideoTaskRecovery) { x.APIKeyID++ },
				func(x *service.VideoTaskRecovery) { x.GroupID++ },
				func(x *service.VideoTaskRecovery) { x.Protocol = "" },
				func(x *service.VideoTaskRecovery) { x.CandidateID = "" },
				func(x *service.VideoTaskRecovery) { x.Confirmed = false },
				func(x *service.VideoTaskRecovery) { x.Reason = "" },
			} {
				altered := req
				mutate(&altered)
				_, err = recovery.ReconcileVideo(ctx, ref, &altered, 90, "fixture")
				require.Error(t, err)
			}
			duplicate, err := NewAudioTaskRepository(db).FindVideoReference(ctx, ref)
			require.NoError(t, err)
			reservation := duplicate.Snapshot.Quote.AudioReservation
			require.NotNil(t, reservation)
			require.NotEmpty(t, reservation.Scopes)
			assertHeld := func(expected bool) {
				renewer, ok := cache.(service.InflightBalanceReservationRenewer)
				require.True(t, ok)
				alive, e := renewer.RenewInflightBalance(ctx, user.ID, reservation.RequestID, time.Hour)
				require.NoError(t, e)
				require.Equal(t, expected, alive)
				for _, scope := range reservation.Scopes {
					_, hash := billingInflightScopeKeys(scope)
					require.Equal(t, expected, rdb.HExists(ctx, hash, reservation.RequestID).Val())
				}
			}
			assertHeld(true)
			resolved, err := recovery.ReconcileVideo(ctx, ref, &req, 90, "fixture")
			require.NoError(t, err)
			require.Equal(t, "failed", resolved.State)
			assertHeld(false)
			_, err = recovery.ReconcileVideo(ctx, ref, &req, 90, "fixture")
			require.Error(t, err)
			replay, err := recovery.ReadMedia(ctx, task, false)
			require.NoError(t, err)
			require.Contains(t, string(replay.Body), "https://voice.example/file")
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs").Scan(&count))
			require.Equal(t, 1, count)
		} else {
			require.Equal(t, 2, images)
			require.Zero(t, duration)
		}
	}
	require.Equal(t, int32(13), transport.posts.Load())
	var balance, spent float64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", user.ID).Scan(&balance))
	require.NoError(t, db.QueryRowContext(ctx, "SELECT quota_used FROM api_keys WHERE id=$1", key.ID).Scan(&spent))
	require.InDelta(t, 8.25, balance, 1e-8)
	require.InDelta(t, 1.75, spent, 1e-8)
}
