//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSeedanceHandlerLifecycleAndOwnership(t *testing.T) {
	h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	var owner int64
	upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
		body := `{"id":"task-ark","status":"queued"}`
		if req.Method == http.MethodPost {
			owner = id
		} else {
			require.Equal(t, owner, id)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	newContext := func(method string) (*gin.Context, *httptest.ResponseRecorder) {
		c, w := grokMediaSlotContext(context.Background(), method == http.MethodPost)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.Group.Platform = service.PlatformOpenAI
		body := ""
		if method == http.MethodPost {
			body = `{"model":"doubao-seedance","content":[{"type":"text","text":"waves"}]}`
		}
		c.Request = httptest.NewRequest(method, "/api/v3/contents/generations/tasks", strings.NewReader(body))
		c.Params = gin.Params{{Key: "task_id", Value: "task-ark"}}
		return c, w
	}
	c, w := newContext(http.MethodPost)
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Positive(t, owner)
	require.Len(t, bindings.pending, 1)
	slots.assertReleased(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		c, w = newContext(method)
		h.SeedanceTasks(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		slots.assertReleased(t)
	}
	for _, other := range []string{"user", "key", "group", "task", "provider"} {
		c, w = newContext(http.MethodGet)
		key, _ := middleware.GetAPIKeyFromContext(c)
		switch other {
		case "user":
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 11, Concurrency: 5})
		case "key":
			key.ID = 21
		case "group":
			group := int64(25)
			key.GroupID = &group
		case "task":
			c.Params = gin.Params{{Key: "task_id", Value: "other"}}
		case "provider":
			c.Params = gin.Params{{Key: "request_id", Value: "task-ark"}}
		}
		before := upstream.calls
		if other == "provider" {
			h.GrokVideoStatus(c)
		} else {
			h.SeedanceTasks(c)
		}
		require.Equal(t, 404, w.Code, other+": "+w.Body.String())
		require.Equal(t, before, upstream.calls)
		slots.assertReleased(t)
	}
	c, _ = newContext(http.MethodGet)
	key, _ := middleware.GetAPIKeyFromContext(c)
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	result := &service.OpenAIForwardResult{Usage: service.OpenAIUsage{OutputTokens: 12345}, ResponseID: "seedance:task-ark"}
	for i := range 20 {
		billed := prepareSeedanceCompletionBilling(context.Background(), h, key, subject, result.ResponseID, result)
		if i == 0 {
			require.NotNil(t, billed)
			require.Equal(t, "doubao-seedance", billed.BillingModel)
			require.Equal(t, 12345, billed.Usage.OutputTokens)
			require.Zero(t, billed.VideoCount)
		} else {
			require.Nil(t, billed)
		}
	}
	require.Len(t, bindings.billed, 1)
}

func TestSeedanceAudioCompletionRetriesUseStableBillingID(t *testing.T) {
	h, _, bindings, _ := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	c, _ := grokMediaSlotContext(context.Background(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	taskID := "seedance:audio-task"
	pending := service.GrokVideoPendingBilling{Model: "audio-alias", BillingModel: "audio-priced", UpstreamModel: "audio-upstream", AudioGeneration: true, AudioReferenceVideo: true, AudioQuotedUnitPrice: new(0.1125), AudioQuotedStatsPrice: new(0.09), AudioQuotedMultiplier: new(1.0), AudioQuotedAccountMultiplier: new(1.0), AudioMaxDurationMS: 360000}
	require.NoError(t, h.gatewayService.StoreGrokVideoPendingBilling(context.Background(), taskID, subject.UserID, key.ID, pending))
	missing := &service.OpenAIForwardResult{Usage: service.OpenAIUsage{OutputTokens: 123}, ResponseID: taskID}
	require.Nil(t, prepareSeedanceCompletionBilling(context.Background(), h, key, subject, taskID, missing), "must never fall back to token billing")
	result := &service.OpenAIForwardResult{AudioDurationMS: 10500, ResponseID: taskID}
	first := prepareSeedanceCompletionBilling(context.Background(), h, key, subject, taskID, result)
	retry := prepareSeedanceCompletionBilling(context.Background(), h, key, subject, taskID, result)
	require.NotNil(t, first)
	require.NotNil(t, retry, "failed recording must be retryable")
	require.Equal(t, first.RequestID, retry.RequestID, "durable billing repository deduplicates this ID")
	require.Equal(t, "audio-priced", first.BillingModel)
	require.True(t, first.AudioReferenceVideo)
	require.InDelta(t, 0.1125, *first.AudioQuotedUnitPrice, 1e-12)
	require.Empty(t, bindings.billed, "do not claim before durable charging")
}

func TestSeedanceAudioHandlerNoImagePermissionAndValidatedArtifact(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
	for _, scenario := range []struct {
		name, response string
		status         int
	}{
		{"malformed JSON", `{"id":"audio-1","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}`, 502},
		{"numeric ID", `{"id":123,"content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}}`, 502},
		{"exceeds reservation", `{"id":"audio-1","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":360001}}`, 502},
		{"missing artifact", `{"id":"audio-1","usage":{"duration_ms":10500}}`, 502},
		{"missing duration", `{"id":"audio-1","content":{"audios":[{"url":"https://example.test/audio.wav"}]}}`, 502},
		{"valid", `{"id":"audio-1","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500,"final_duration_ms":1000}}`, 200},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c, w := grokMediaSlotContext(context.Background(), true)
			key, _ := middleware.GetAPIKeyFromContext(c)
			key.Group.Platform = service.PlatformOpenAI
			key.Group.AllowImageGeneration = false
			key.Group.RateMultiplier = 1
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"audio-alias"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}}
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations", strings.NewReader(`{"model":"audio-alias","content":[{"type":"video_url","video_url":{"url":"https://example.test/ref.mp4"},"role":"reference_video"}]}`))
			upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
				require.Equal(t, "/api/v3/contents/generations", req.URL.Path)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(scenario.response))}, nil
			}
			h.SeedanceTasks(c)
			require.Equal(t, scenario.status, w.Code, w.Body.String())
			slots.assertReleased(t)
			if scenario.status == 200 {
				select {
				case log := <-upstream.usage.created:
					require.Equal(t, new(int64(10500)), log.AudioDurationMS)
					require.Equal(t, new(true), log.AudioReferenceVideo)
					require.InDelta(t, 1.18125, log.ActualCost, 1e-10)
				default:
					t.Fatal("validated audio must record usage before responding")
				}
			} else {
				require.Empty(t, upstream.usage.created)
				require.NotContains(t, w.Body.String(), "audio-1")
			}
		})
	}
}

func TestSeedanceAudioHandlerChannelAndAccountMapping(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI, "mapped")
	service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
	c, w := grokMediaSlotContext(context.Background(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.Platform = service.PlatformOpenAI
	key.Group.RateMultiplier = 1
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations", strings.NewReader(`{"model":"audio-alias","content":[{"type":"text","text":"music"}]}`))
	upstream.call = func(req *http.Request, _ int64) (*http.Response, error) {
		b, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Contains(t, string(b), `"model":"upstream-audio"`)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"audio-1","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}}`))}, nil
	}
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	slots.assertReleased(t)
	select {
	case log := <-upstream.usage.created:
		require.Equal(t, "audio-alias", log.Model)
		require.InDelta(t, 0.39375, log.ActualCost, 1e-10)
		require.NotNil(t, log.AccountStatsCost)
		require.InDelta(t, 0.315, *log.AccountStatsCost, 1e-10)
	default:
		t.Fatal("usage not recorded")
	}
}

func TestSeedanceAudioHandlerRejectsArtifactsWithoutSettlement(t *testing.T) {
	h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
	c, w := grokMediaSlotContext(context.Background(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.Platform = service.PlatformOpenAI
	key.Group.RateMultiplier = 1
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"audio-alias"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(`{"model":"audio-alias","content":[{"type":"text","text":"music"}]}`))
	response := `{"id":"task-audio","status":"succeeded","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}}`
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	}
	h.SeedanceTasks(c)
	require.Equal(t, 502, w.Code, w.Body.String())
	require.Empty(t, bindings.pending)
	slots.assertReleased(t)
	require.NoError(t, h.gatewayService.BindGrokMediaVideoRequestAccount(context.Background(), key.GroupID, "seedance:task-audio", key.UserID, key.ID, 1))
	for _, scenario := range []struct{ method, status string }{{http.MethodGet, "succeeded"}, {http.MethodGet, "running"}, {http.MethodDelete, "succeeded"}} {
		c, w = grokMediaSlotContext(context.Background(), false)
		key, _ = middleware.GetAPIKeyFromContext(c)
		key.Group.Platform = service.PlatformOpenAI
		c.Request = httptest.NewRequest(scenario.method, "/api/v3/contents/generations/tasks/task-audio", nil)
		c.Params = gin.Params{{Key: "task_id", Value: "task-audio"}}
		response = `{"id":"task-audio","status":"` + scenario.status + `","content":{"audios":[{"url":"https://example.test/audio.wav"}]},"usage":{"duration_ms":10500}}`
		h.SeedanceTasks(c)
		require.Equal(t, 502, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "https://example.test/audio.wav")
		slots.assertReleased(t)
	}
	require.Empty(t, upstream.usage.created)
}

func TestSeedanceAudioCreateRequiresDurableOwnership(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	service.NewAudioTaskService(&testAudioLedger{failInsert: true}, h.gatewayService, h.apiKeyService)
	c, w := grokMediaSlotContext(context.Background(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.Platform = service.PlatformOpenAI
	key.Group.RateMultiplier = 1
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"audio-alias"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(`{"model":"audio-alias","content":[{"type":"text","text":"music"}]}`))
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":"task-not-saved","status":"queued"}`))}, nil
	}
	h.SeedanceTasks(c)
	require.Equal(t, 503, w.Code, "a Redis-only ownership record cannot guarantee settlement")
	require.NotContains(t, w.Body.String(), "task-not-saved")
	require.Equal(t, 1, upstream.calls, "never retry an ambiguous create")
	slots.assertReleased(t)
}
