//go:build unit

package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSeedanceAudioTaskIdentityNamespace(t *testing.T) {
	t.Run("independent keys can each create an upstream job with the same ID", func(t *testing.T) {
		h, ledger, upstream := acceptedAudioTask(t)
		c, w := audioTaskRequest(http.MethodPost)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.ID++
		before := upstream.calls
		h.SeedanceTasks(c)
		require.Equal(t, before+1, upstream.calls, "second POST reached upstream")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Len(t, ledger.tasks, 2)
		var second struct{ ID string }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &second))
		require.NotEqual(t, ledger.task.ID, service.SeedanceTaskKey(second.ID))
		c, w = audioTaskRequest(http.MethodPost)
		key, _ = middleware.GetAPIKeyFromContext(c)
		key.ID += 2
		key.UserID++
		key.User.ID = key.UserID
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 5})
		h.SeedanceTasks(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Len(t, ledger.tasks, 3)
		upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
			require.Equal(t, http.MethodGet, req.Method)
			require.Equal(t, "/api/v3/contents/generations/tasks/audio-job", req.URL.Path)
			return audioTaskResponse(audioTaskDone)
		}
		for _, task := range ledger.tasks {
			c, w := audioTaskPublicRequest(http.MethodGet, task.ID)
			key, _ := middleware.GetAPIKeyFromContext(c)
			key.ID = task.APIKeyID
			key.UserID = task.UserID
			key.User.ID = task.UserID
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: task.UserID, Concurrency: 5})
			h.SeedanceTasks(c)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), strings.TrimPrefix(task.ID, "seedance:"))
		}
		require.Len(t, upstream.usage.created, 3)
		requestIDs, users, keys := map[string]bool{}, map[int64]bool{}, map[int64]bool{}
		for range 3 {
			log := <-upstream.usage.created
			requestIDs[log.RequestID], users[log.UserID], keys[log.APIKeyID] = true, true, true
		}
		require.Len(t, requestIDs, 3)
		require.Len(t, keys, 3)
		require.Len(t, users, 2)
	})
	t.Run("audio job cannot shadow another key's legacy video", func(t *testing.T) {
		h, _, upstream := acceptedAudioTask(t)
		c, w := audioTaskRequest(http.MethodPost)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.ID++
		key.Group.ModelPricing = nil
		key.Group.AllowImageGeneration = true
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(`{"model":"seedance-video","content":[{"type":"text","text":"test"}]}`))
		h.SeedanceTasks(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		c, w = audioTaskRequest(http.MethodGet)
		key, _ = middleware.GetAPIKeyFromContext(c)
		key.ID++
		key.Group.ModelPricing = nil
		key.Group.AllowImageGeneration = true
		upstream.call = func(req *http.Request, _ int64) (*http.Response, error) {
			require.Equal(t, http.MethodGet, req.Method)
			return audioTaskResponse(`{"id":"audio-job","status":"running"}`)
		}
		h.SeedanceTasks(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	})
}

func TestSeedanceAudioTaskSameOwnerMultiAccountAndReplay(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	first := ledger.task
	c, w := audioTaskRequest(http.MethodPost)
	key, _ := middleware.GetAPIKeyFromContext(c)
	c.Request.Header.Set("session-id", "second-account-session")
	secondAccount := first.AccountID%3 + 1
	hash := h.gatewayService.GenerateExplicitSessionHash(c, nil)
	require.NoError(t, h.gatewayService.BindStickySession(t.Context(), key.GroupID, hash, secondAccount))
	upstream.call = func(req *http.Request, accountID int64) (*http.Response, error) {
		require.Equal(t, secondAccount, accountID)
		return audioTaskResponse(`{"id":"audio-job","status":"queued"}`)
	}
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	var created struct{ ID string }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	secondID := service.SeedanceTaskKey(created.ID)
	require.NotEqual(t, first.ID, secondID)
	require.Equal(t, secondAccount, ledger.tasks[secondID].AccountID)
	require.Len(t, ledger.tasks, 2)

	// The same owner/account/raw ID reuses the first acceptance and bill ID.
	c, w = audioTaskRequest(http.MethodPost)
	c.Request.Header.Set("session-id", "second-account-session")
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), created.ID)
	require.Len(t, ledger.tasks, 2)

	for _, task := range ledger.tasks {
		upstream.call = func(req *http.Request, accountID int64) (*http.Response, error) {
			require.Equal(t, task.AccountID, accountID)
			require.Equal(t, "/api/v3/contents/generations/tasks/audio-job", req.URL.Path)
			return audioTaskResponse(audioTaskDone)
		}
		for range 2 {
			c, w := audioTaskPublicRequest(http.MethodGet, task.ID)
			h.SeedanceTasks(c)
			require.Equal(t, 200, w.Code, w.Body.String())
		}
	}
	require.Len(t, upstream.usage.created, 2)
	firstLog, secondLog := <-upstream.usage.created, <-upstream.usage.created
	require.Equal(t, firstLog.APIKeyID, secondLog.APIKeyID)
	require.NotEqual(t, firstLog.AccountID, secondLog.AccountID)
	require.NotEqual(t, firstLog.RequestID, secondLog.RequestID)
}

func TestSeedanceAudioTaskDeleteIdentity(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	for _, tc := range []struct {
		body                       string
		upstreamStatus, wantStatus int
		terminal                   bool
	}{
		{`{"id":"other","status":"cancelled"}`, 200, 502, false},
		{`{"id":"audio-job","status":"cancelled"}`, 403, 403, false},
		{`{"id":"audio-job","status":"cancelled"}`, 200, 200, true},
	} {
		upstream.call = func(req *http.Request, accountID int64) (*http.Response, error) {
			require.Equal(t, http.MethodDelete, req.Method)
			require.Equal(t, ledger.task.AccountID, accountID)
			require.Equal(t, "/api/v3/contents/generations/tasks/audio-job", req.URL.Path)
			return &http.Response{StatusCode: tc.upstreamStatus, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}
		c, w := audioTaskPublicRequest(http.MethodDelete, ledger.task.ID)
		h.SeedanceTasks(c)
		require.Equal(t, tc.wantStatus, w.Code, w.Body.String())
		require.Equal(t, tc.terminal, ledger.released)
		require.NotContains(t, w.Body.String(), `"audio-job"`)
		if tc.wantStatus != 502 {
			require.Contains(t, w.Body.String(), strings.TrimPrefix(ledger.task.ID, "seedance:"))
		}
	}
	require.Empty(t, upstream.usage.created)
}

func TestSeedanceAudioAndLegacyVideoBillingNamespace(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	// Complete the audio first, then use the same key and native ID for video.
	upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(audioTaskDone) }
	c, w := audioTaskPublicRequest(http.MethodGet, ledger.task.ID)
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	audioLog := <-upstream.usage.created
	videoPricing := []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"seedance-video"}, BillingMode: service.BillingModeToken, OutputPrice: new(0.001)}}
	c, w = audioTaskRequest(http.MethodPost)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.ModelPricing = videoPricing
	key.Group.AllowImageGeneration = true
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(`{"model":"seedance-video","content":[{"type":"text","text":"test"}]}`))
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return audioTaskResponse(`{"id":"audio-job","status":"queued"}`)
	}
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"audio-job"`)
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return audioTaskResponse(`{"id":"audio-job","status":"succeeded","usage":{"completion_tokens":100,"duration_ms":10500}}`)
	}
	c, w = audioTaskRequest(http.MethodGet)
	key, _ = middleware.GetAPIKeyFromContext(c)
	key.Group.ModelPricing = videoPricing
	key.Group.AllowImageGeneration = true
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Len(t, upstream.usage.created, 1)
	videoLog := <-upstream.usage.created
	require.Equal(t, audioLog.APIKeyID, videoLog.APIKeyID)
	require.Equal(t, "grok-video:seedance:audio-job", videoLog.RequestID)
	require.NotEqual(t, audioLog.RequestID, videoLog.RequestID)
	require.Equal(t, 100, videoLog.OutputTokens)
	require.Nil(t, videoLog.AudioDurationMS)
}

func TestSeedanceSynchronousAudioPerAccountBillingNamespace(t *testing.T) {
	h, _, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	ledger := &testAudioLedger{}
	service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
	for _, accountID := range []int64{1, 2, 1} {
		c, w := audioTaskRequest(http.MethodPost)
		c.Request.URL.Path = "/api/v3/contents/generations"
		key, _ := middleware.GetAPIKeyFromContext(c)
		c.Request.Header.Set("session-id", "sync-account-session")
		hash := h.gatewayService.GenerateExplicitSessionHash(c, nil)
		require.NoError(t, h.gatewayService.BindStickySession(t.Context(), key.GroupID, hash, accountID))
		upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
			require.Equal(t, accountID, id)
			return audioTaskResponse(audioTaskDone)
		}
		h.SeedanceTasks(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), `"audio-job"`)
	}
	require.Len(t, ledger.tasks, 2)
	require.Len(t, upstream.usage.created, 2)
	require.Equal(t, "seedance-audio:1:audio-job", (<-upstream.usage.created).RequestID)
	require.Equal(t, "seedance-audio:2:audio-job", (<-upstream.usage.created).RequestID)
}

func TestSeedanceSynchronousAudioLedgerKeepsOwnerBillingScope(t *testing.T) {
	h, _, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	ledger := &testAudioLedger{}
	service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
	upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(audioTaskDone) }
	for _, offset := range []int64{0, 1, 1, 0} {
		c, w := audioTaskRequest(http.MethodPost)
		c.Request.URL.Path = "/api/v3/contents/generations"
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.ID += offset
		h.SeedanceTasks(c)
		require.Equal(t, 200, w.Code, w.Body.String())
	}
	require.Len(t, ledger.tasks, 2)
	require.Len(t, upstream.usage.created, 2)
	first, second := <-upstream.usage.created, <-upstream.usage.created
	require.NotEqual(t, first.APIKeyID, second.APIKeyID)
	require.Equal(t, first.RequestID, second.RequestID)
	require.Equal(t, "seedance-audio:1:audio-job", first.RequestID)
}

func TestSeedanceAudioConcurrentAcceptanceReusesPublicID(t *testing.T) {
	ledger := &testAudioLedger{}
	svc := service.NewAudioTaskService(ledger, &service.OpenAIGatewayService{}, nil)
	makeInput := func(hash string) *service.OpenAIRecordUsageInput {
		key := &service.APIKey{ID: 2, UserID: 1, Key: "client-secret", GroupID: new(int64(3)), Group: &service.Group{ID: 3, Platform: service.PlatformOpenAI}}
		return &service.OpenAIRecordUsageInput{APIKey: key, User: &service.User{ID: 1}, Account: &service.Account{ID: 4, Credentials: map[string]any{"api_key": "upstream-secret"}},
			UserAgent: "client/1.0 client-secret", SessionID: "upstream-secret", IPAddress: "invalid-address",
			PricingAt: time.Now(), RequestPayloadHash: hash, ChannelUsageFields: service.ChannelUsageFields{OriginalModel: "audio"},
			Result: &service.OpenAIForwardResult{ResponseID: "seedance:audio-job", SeedanceResponseBody: []byte(`{"id":"audio-job"}`),
				AudioGeneration: true, Model: "audio", BillingModel: "audio", UpstreamModel: "audio", AudioChannelMappedModel: "audio",
				AudioQuotedUnitPrice: new(0.1), AudioQuotedStatsPrice: new(0.1), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0)}}
	}
	const attempts = 12
	ids := make(chan string, attempts)
	var wg sync.WaitGroup
	for range attempts {
		wg.Go(func() {
			in := makeInput("same-hash")
			if err := svc.Accept(t.Context(), in, 360000, nil); err != nil {
				t.Errorf("replayed acceptance: %v", err)
				return
			}
			ids <- in.Result.ResponseID
		})
	}
	wg.Wait()
	close(ids)
	require.Len(t, ids, attempts)
	require.Len(t, ledger.tasks, 1)
	require.Empty(t, ledger.task.Snapshot.UserAgent)
	require.Empty(t, ledger.task.Snapshot.SessionID)
	require.Empty(t, ledger.task.Snapshot.IPAddress)
	for id := range ids {
		require.Equal(t, ledger.task.ID, id)
	}
	conflict := makeInput("different-hash")
	require.Error(t, svc.Accept(t.Context(), conflict, 360000, nil))
	require.Len(t, ledger.tasks, 1)
}
