//go:build unit

package handler

import (
	"encoding/json"
	"errors"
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

func compatibleVideoRequest(method, path, body string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := audioTaskRequest(method)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "task_no", Value: "job"}}
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.AllowImageGeneration = true
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"video-*"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{Resolution: "768p", MinDurationSeconds: 10, MaxDurationSeconds: new(25), PerRequestPrice: new(.2)}}}}
	return c, w
}
func TestCompatibleVideoTaskLifecycle(t *testing.T) {
	for _, scenario := range []string{"async", "504", "sync", "sync-ledger-failure", "failed", "transport", "succeeded-metadata", "changed-key", "conflict-sync", "conflict-status", "all-failed-sync", "partial-sync", "partial-status", "missing-price", "profit", "worker"} {
		t.Run(scenario, func(t *testing.T) {
			h, slots, _, u := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
			ledger := &testAudioLedger{failTransition: scenario == "sync-ledger-failure"}
			worker := service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
			for i := range u.accounts {
				u.accounts[i].Credentials["base_url"] = "https://mock.test/tenant/v1"
				u.accounts[i].Extra = map[string]any{service.OpenAIVideoGenerationsEnabledKey: i == 1}
			}
			done := `{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/1.mp4?signature=secret","duration_seconds":21,"resolution":"768p"},{"url":"https://result.test/2.mp4","duration":18,"resolution":"720p"}]}}`
			posts, gets := 0, 0
			u.call = func(req *http.Request, accountID int64) (*http.Response, error) {
				require.Equal(t, int64(2), accountID)
				if scenario != "changed-key" {
					require.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
				}
				require.Equal(t, "mock.test", req.URL.Host)
				if req.Method == http.MethodPost {
					posts++
					require.Equal(t, "/tenant/v1/video/generations", req.URL.Path)
					b, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.Contains(t, string(b), `"reference_videos":["https://reference.test/private"]`)
					require.Contains(t, string(b), `"duration":"20"`)
					require.NotContains(t, string(b), "group_id")
					require.NotContains(t, string(b), "estimated_cost")
					require.NotNil(t, ledger.task)
					switch scenario {
					case "transport":
						return nil, errors.New("connection lost")
					case "sync", "sync-ledger-failure":
						return audioTaskResponse(`{"data":[{"url":"https://result.test/1.mp4"},{"url":"https://result.test/2.mp4"}]}`)
					case "succeeded-metadata":
						return audioTaskResponse(`{"task_no":"job","status":"succeeded","model_code":"video-kling"}`)
					case "conflict-sync":
						return audioTaskResponse(`{"data":[{"status":"failed","url":"https://result.test/failed"}]}`)
					case "all-failed-sync":
						return audioTaskResponse(`{"data":[{"status":"failed"},{"status":"cancelled"}]}`)
					case "partial-sync":
						return audioTaskResponse(`{"data":[{"status":"succeeded","url":"https://result.test/1.mp4"},{"status":"failed"}]}`)
					case "failed":
						return audioTaskResponse(`{"task_no":"job","status":"failed"}`)
					case "504":
						r, _ := audioTaskResponse(`{"error":{"code":"task_incomplete","task_no":"job"},"poll_url":"https://evil.test/path"}`)
						r.StatusCode = 504
						return r, nil
					default:
						return audioTaskResponse(`{"task_no":"job","status":"pending","warning":"fallback","poll_url":"https://evil.test/path","estimated_cost":900}`)
					}
				}
				require.Equal(t, http.MethodGet, req.Method)
				gets++
				if strings.HasSuffix(req.URL.Path, "/events") {
					return audioTaskResponse(`{"items":[{"event_type":"completed","payload":{"task_no":"job","url":"https://result.test/1.mp4?signature=secret"}}]}`)
				}
				require.Equal(t, "/tenant/v1/tasks/job", req.URL.Path)
				if scenario == "conflict-status" {
					return audioTaskResponse(`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/1.mp4"},{"status":"running","url":"https://result.test/2.mp4"}]}}`)
				}
				if scenario == "partial-status" {
					return audioTaskResponse(`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://result.test/1.mp4?signature=secret"},{"status":"failed"}]}}`)
				}
				return audioTaskResponse(done)
			}
			c, w := compatibleVideoRequest(http.MethodPost, "/v1/video/generations", `{"model":"video-kling","duration":"20","resolution":"768p","count":2,"reference_videos":["https://reference.test/private"],"group_id":888,"estimated_cost":1000}`)
			key, _ := middleware.GetAPIKeyFromContext(c)
			if scenario == "missing-price" {
				key.Group.ModelPricing = nil
			}
			if scenario == "profit" {
				key.Group.ProfitControlEnabled = true
			}
			h.CompatibleVideoGeneration(c)
			switch scenario {
			case "missing-price", "profit":
				require.NotEqual(t, 200, w.Code, w.Body.String())
				require.Zero(t, posts)
				return
			case "transport", "sync-ledger-failure", "conflict-sync":
				require.NotEqual(t, 200, w.Code)
				require.NotContains(t, w.Body.String(), "result.test")
				require.Equal(t, 1, posts)
				require.True(t, ledger.task.Snapshot.Video.Unknown)
				require.False(t, ledger.released)
				return
			case "504":
				require.Equal(t, 504, w.Code, w.Body.String())
			default:
				require.Equal(t, 200, w.Code, w.Body.String())
			}
			if scenario == "failed" || scenario == "all-failed-sync" {
				require.True(t, ledger.released)
				require.Empty(t, u.usage.created)
				return
			}
			if scenario == "changed-key" {
				u.accounts[1].Credentials["api_key"] = "rotated-key"
				c2, w2 := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job", "")
				h.CompatibleVideoStatus(c2)
				require.NotEqual(t, 200, w2.Code)
				require.Zero(t, gets)
				require.False(t, ledger.released)
				found, err := worker.RunOnce(t.Context())
				require.True(t, found)
				require.Error(t, err)
				require.Zero(t, gets)
				u.accounts[1].Credentials["api_key"] = "test-key"
			}
			if scenario == "conflict-status" {
				c2, w2 := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job", "")
				h.CompatibleVideoStatus(c2)
				require.NotEqual(t, 200, w2.Code)
				require.NotContains(t, w2.Body.String(), "result.test")
				require.Empty(t, u.usage.created)
				require.False(t, ledger.released)
				return
			}
			if scenario != "sync" && scenario != "partial-sync" {
				require.Contains(t, w.Body.String(), "/v1/tasks/job")
				require.NotContains(t, w.Body.String(), "evil.test")
				require.NotContains(t, w.Body.String(), "estimated_cost")
				foreign, foreignW := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job", "")
				foreignKey, _ := middleware.GetAPIKeyFromContext(foreign)
				foreignKey.ID++
				h.CompatibleVideoStatus(foreign)
				require.Equal(t, 404, foreignW.Code)
				require.Zero(t, gets)
				if scenario == "worker" || scenario == "succeeded-metadata" {
					require.False(t, ledger.released)
					found, err := worker.RunOnce(t.Context())
					require.True(t, found)
					require.NoError(t, err)
				}
				events, eventsW := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job/events", "")
				h.CompatibleVideoEvents(events)
				require.Equal(t, 200, eventsW.Code, eventsW.Body.String())
				require.Contains(t, eventsW.Body.String(), "signature=secret")
				c2, w2 := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job", "")
				h.CompatibleVideoStatus(c2)
				require.Equal(t, 200, w2.Code, w2.Body.String())
			}
			require.Equal(t, 1, posts)
			require.True(t, ledger.released)
			require.Len(t, u.usage.created, 1)
			log := <-u.usage.created
			if scenario == "partial-sync" || scenario == "partial-status" {
				require.InDelta(t, .24, log.ActualCost, 1e-9)
				require.Equal(t, 1, log.VideoCount)
			} else {
				require.InDelta(t, .48, log.ActualCost, 1e-9)
				require.Equal(t, 2, log.VideoCount)
			}
			require.Equal(t, new(20), log.VideoRequestDurationSeconds)
			require.Nil(t, log.VideoActualDurationSeconds)
			require.True(t, *log.AccountStatsCostUnknown)
			snapshot, err := json.Marshal(ledger.task)
			require.NoError(t, err)
			require.NotContains(t, string(snapshot), "signature=secret")
			require.NotContains(t, string(snapshot), "reference.test")
			slots.assertReleased(t)
		})
	}
}

func TestCompatibleVideoExplicitPriceModes(t *testing.T) {
	for _, scenario := range []string{"fixed", "seconds"} {
		t.Run(scenario, func(t *testing.T) {
			h, slots, _, u := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
			ledger := &testAudioLedger{}
			service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
			for i := range u.accounts {
				u.accounts[i].Credentials["base_url"] = "https://mock.test/v1"
				u.accounts[i].Extra = map[string]any{service.OpenAIVideoGenerationsEnabledKey: true}
			}
			u.call = func(req *http.Request, _ int64) (*http.Response, error) {
				require.Equal(t, http.MethodPost, req.Method)
				return audioTaskResponse(`{"data":[{"url":"https://result.test/1","duration":21,"resolution":"768p"},{"url":"https://result.test/2","duration":18,"resolution":"720p"}]}`)
			}
			body := `{"model":"video-kling","duration":20,"resolution":"768p","n":2}`
			if scenario == "fixed" {
				body = `{"model":"video-kling","n":2}`
			}
			c, w := compatibleVideoRequest(http.MethodPost, "/v1/video/generations", body)
			key, _ := middleware.GetAPIKeyFromContext(c)
			mode := service.BillingModeVideo
			price := .02
			expected := .936
			if scenario == "fixed" {
				mode = service.BillingModePerRequest
				price = .2
				expected = .48
			}
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"video-*"}, BillingMode: mode, PerRequestPrice: &price}}
			h.CompatibleVideoGeneration(c)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.True(t, ledger.released)
			require.Len(t, u.usage.created, 1)
			log := <-u.usage.created
			require.Equal(t, 2, log.VideoCount)
			require.InDelta(t, expected, log.ActualCost, 1e-8)
			if scenario == "fixed" {
				require.Nil(t, log.VideoRequestResolution)
				require.Nil(t, log.VideoRequestDurationSeconds)
			}
			slots.assertReleased(t)
		})
	}
}

func TestCompatibleVideoMappedModelsAndReferences(t *testing.T) {
	for _, model := range []string{"seedance-2.0", "kling-v2.6", "minimax-hailuo-02", "grok-imagine-video", "gemini-omni", "wan2.6", "vidu-q3", "muse", "magi", "pixverse-v5"} {
		t.Run(model, func(t *testing.T) {
			h, slots, _, u := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
			ledger := &testAudioLedger{}
			service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
			alias := "video-alias-" + model
			for i := range u.accounts {
				u.accounts[i].Credentials["base_url"] = "https://mock.test/v1"
				u.accounts[i].Credentials["model_mapping"] = map[string]any{alias: model}
				u.accounts[i].Extra = map[string]any{service.OpenAIVideoGenerationsEnabledKey: true}
			}
			fields := map[string]any{
				"model": alias, "duration": "20", "size": "1366x768", "n": 2, "generation_mode": "reference",
				"first_frame": "https://reference.test/first", "last_frame_image": "https://reference.test/last",
				"image": "https://reference.test/image", "reference_images": []any{"https://reference.test/image2"},
				"reference_videos": []any{map[string]any{"url": "https://reference.test/video", "duration_seconds": 5.0}},
				"reference_audios": []any{"https://reference.test/audio"}, "format": "mp4",
			}
			raw, err := json.Marshal(fields)
			require.NoError(t, err)
			u.call = func(req *http.Request, _ int64) (*http.Response, error) {
				require.Equal(t, http.MethodPost, req.Method)
				b, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				var got map[string]any
				require.NoError(t, json.Unmarshal(b, &got))
				fields["model"] = model
				fields["n"] = 2.0
				require.Equal(t, fields, got)
				return audioTaskResponse(`{"data":[{"url":"https://result.test/output"}]}`)
			}
			c, w := compatibleVideoRequest(http.MethodPost, "/v1/video/generations", string(raw))
			key, _ := middleware.GetAPIKeyFromContext(c)
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{alias}, BillingMode: service.BillingModePerRequest, PerRequestPrice: new(.1)}}
			h.CompatibleVideoGeneration(c)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Equal(t, 1, u.calls)
			require.True(t, ledger.released)
			require.Len(t, u.usage.created, 1)
			log := <-u.usage.created
			require.Equal(t, 1, log.VideoCount)
			require.InDelta(t, .12, log.ActualCost, 1e-8)
			require.Equal(t, model, ledger.task.Snapshot.Video.Quote.UpstreamModel)
			require.Equal(t, "768p", ledger.task.Snapshot.Video.Quote.Input.Resolution)
			slots.assertReleased(t)
		})
	}
}

func TestCompatibleVideoGrokDurationTier(t *testing.T) {
	for _, scenario := range []string{"grok", "composite-pool", "composite-target", "composite-detector"} {
		t.Run(scenario, func(t *testing.T) {
			groupPlatform := service.PlatformGrok
			if scenario != "grok" {
				groupPlatform = service.PlatformComposite
			}
			h, slots, _, u := newGrokMediaSlotHandler(t, false, false, service.PlatformGrok)
			ledger := &testAudioLedger{}
			service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
			for i := range u.accounts {
				u.accounts[i].Credentials["base_url"] = "https://mock.test/v1"
				u.accounts[i].Credentials["model_mapping"] = map[string]any{"video-muse": "muse-video"}
				u.accounts[i].Extra = map[string]any{service.OpenAIVideoGenerationsEnabledKey: i == 1}
			}
			posts, gets := 0, 0
			u.call = func(req *http.Request, id int64) (*http.Response, error) {
				require.Equal(t, int64(2), id)
				if req.Method == http.MethodPost {
					posts++
					require.Equal(t, "/v1/video/generations", req.URL.Path)
					return audioTaskResponse(`{"task_no":"job","status":"pending"}`)
				}
				gets++
				require.Equal(t, "/v1/tasks/job", req.URL.Path)
				return audioTaskResponse(`{"task_no":"job","status":"succeeded","output":{"video_url":"https://result.test/a.mp4"}}`)
			}
			c, w := compatibleVideoRequest(http.MethodPost, "/v1/video/generations", `{"model":"video-muse","duration":60}`)
			key, _ := middleware.GetAPIKeyFromContext(c)
			key.Group.Platform = groupPlatform
			if scenario == "composite-pool" {
				c.Request = c.Request.WithContext(service.WithCompositeCandidatePlatforms(c.Request.Context(), []string{service.PlatformOpenAI, service.PlatformGrok}))
			} else if scenario == "composite-target" {
				c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), service.PlatformGrok))
			} else if scenario == "composite-detector" {
				c.Request = c.Request.WithContext(service.WithCompositeRouteDecision(c.Request.Context(), service.CompositeRouteDecision{Matched: true, Source: service.CompositeRouteSourceDetector, PublicModel: "video-muse", TargetPlatform: service.PlatformGemini}))
			}
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"video-muse"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{MinDurationSeconds: 59, MaxDurationSeconds: new(60), PerRequestPrice: new(.2)}}}}
			h.CompatibleVideoGeneration(c)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Equal(t, 1, posts)
			require.Equal(t, service.PlatformGrok, ledger.task.Snapshot.Video.AccountPlatform)
			require.Equal(t, service.PlatformGrok, ledger.task.Snapshot.QuotaPlatform)
			require.Equal(t, 60, ledger.task.Snapshot.Video.Quote.Input.DurationSeconds)
			require.InDelta(t, .24, ledger.task.Snapshot.Video.Quote.ReservedAmount, 1e-8)
			status, sw := compatibleVideoRequest(http.MethodGet, "/v1/tasks/job", "")
			statusKey, _ := middleware.GetAPIKeyFromContext(status)
			statusKey.Group.Platform = groupPlatform
			h.CompatibleVideoStatus(status)
			require.Equal(t, 200, sw.Code, sw.Body.String())
			require.Equal(t, 1, gets)
			require.Len(t, u.usage.created, 1)
			log := <-u.usage.created
			require.InDelta(t, .24, log.ActualCost, 1e-8)
			slots.assertReleased(t)
		})
	}
}
