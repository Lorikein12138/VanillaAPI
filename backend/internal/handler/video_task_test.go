//go:build unit

package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func createMockVideo(t *testing.T, l *testAudioLedger) (*OpenAIGatewayHandler, *grokMediaSlotUpstream) {
	t.Helper()
	h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, false)
	if l != nil {
		service.NewAudioTaskService(l, h.gatewayService, h.apiKeyService)
	}
	c, w := grokMediaSlotContext(t.Context(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.RateMultiplier = 2
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{MaxDurationSeconds: new(7), PerRequestPrice: new(.2)}}}}
	h.GrokVideoGeneration(c)
	if l == nil || l.failInsert {
		require.NotEqual(t, 200, w.Code)
		require.Zero(t, upstream.calls)
	} else {
		require.Equal(t, 1, upstream.calls)
		if l.failTransition {
			require.Equal(t, 503, w.Code)
			require.Equal(t, l.task.Snapshot.ReconciliationID, w.Header().Get("X-Video-Task-Ref"))
			require.Empty(t, l.task.UpstreamID)
			require.NotContains(t, w.Body.String(), "request_id")
		} else {
			require.Equal(t, 200, w.Code, w.Body.String())
		}
	}
	slots.assertReleased(t)
	bindings.owner = 0
	bindings.key = ""
	return h, upstream
}

const mockVideoDone = `{"request_id":"task","status":"done","video":{"url":"https://vidgen.x.ai/demo.mp4?signature=secret","duration":20,"resolution":"720p"}}`

func TestVideoTaskLedgerFailureNoReplay(t *testing.T) {
	createMockVideo(t, nil)
	createMockVideo(t, &testAudioLedger{failInsert: true})
	l := &testAudioLedger{failTransition: true}
	h, u := createMockVideo(t, l)
	found, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
	require.True(t, found)
	require.Error(t, err)
	l.failTransition = false
	_, err = h.gatewayService.AudioTasks().RunOnce(t.Context())
	require.NoError(t, err)
	require.Equal(t, "task", l.task.UpstreamID)
	require.Equal(t, 1, u.calls)
	require.False(t, l.released)
}

func TestVideoTaskNativeDeliveryGate(t *testing.T) {
	for _, mode := range []string{"status", "content", "worker"} {
		t.Run(mode, func(t *testing.T) {
			l := &testAudioLedger{}
			h, u := createMockVideo(t, l)
			u.call = func(r *http.Request, id int64) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, l.task.AccountID, id)
				if r.URL.Host == "vidgen.x.ai" {
					require.Equal(t, "settled", l.task.State)
					return audioTaskResponse("download")
				}
				return audioTaskResponse(mockVideoDone)
			}
			if mode == "worker" {
				found, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
				require.NoError(t, err)
				require.True(t, found)
			} else {
				for _, fail := range []bool{true, false, false} {
					l.failTransition = fail
					c, w := grokMediaSlotContext(t.Context(), false)
					if mode == "status" {
						h.GrokVideoStatus(c)
					} else {
						h.GrokVideoContent(c)
					}
					if fail {
						require.NotEqual(t, 200, w.Code)
						require.NotContains(t, w.Body.String(), "secret")
						require.NotContains(t, w.Body.String(), "download")
						require.Empty(t, u.usage.created)
						require.Equal(t, "pending", l.task.State)
					} else {
						require.Equal(t, 200, w.Code, w.Body.String())
						if mode == "content" {
							require.Equal(t, "download", w.Body.String())
						}
					}
				}
			}
			require.Equal(t, "settled", l.task.State)
			require.True(t, l.released)
			require.Len(t, u.usage.created, 1)
			log := <-u.usage.created
			require.InDelta(t, .4, log.ActualCost, 1e-8)
			require.Equal(t, new(6), log.VideoRequestDurationSeconds)
			require.Equal(t, new(20), log.VideoActualDurationSeconds)
			require.Equal(t, new("720p"), log.VideoActualResolution)
			require.Equal(t, new(service.VideoPricingUnitPerRequest), log.VideoPricingUnit)
			raw, err := json.Marshal(l.task)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "secret")
		})
	}
}

func TestVideoTaskTerminalOutcomes(t *testing.T) {
	for _, status := range []string{"unknown", "failed", "cancelled", "expired", "done"} {
		t.Run(status, func(t *testing.T) {
			l := &testAudioLedger{}
			h, u := createMockVideo(t, l)
			u.call = func(r *http.Request, id int64) (*http.Response, error) {
				return audioTaskResponse(`{"status":"` + status + `","video":null}`)
			}
			c, _ := grokMediaSlotContext(t.Context(), false)
			h.GrokVideoStatus(c)
			require.Empty(t, u.usage.created)
			require.Equal(t, status != "unknown", l.released)
		})
	}
}

func TestVideoTaskSeedanceRecovery(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	l := &testAudioLedger{}
	worker := service.NewAudioTaskService(l, h.gatewayService, h.apiKeyService)
	c, w := audioTaskRequest(http.MethodPost)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.AllowImageGeneration = true
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"seedance-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.2)}}}}
	c.Request = httptest.NewRequest(http.MethodPost, c.Request.URL.Path, strings.NewReader(`{"model":"seedance-video","duration":6,"resolution":"720p","content":[{"type":"text","text":"demo"}]}`))
	upstream.call = func(req *http.Request, _ int64) (*http.Response, error) {
		if req.Method == http.MethodPost {
			return audioTaskResponse(`{"id":"video-job","status":"queued"}`)
		}
		require.Equal(t, http.MethodGet, req.Method)
		require.True(t, strings.HasSuffix(req.URL.Path, "/video-job"))
		return audioTaskResponse(`{"id":"video-job","status":"succeeded","content":{"video_url":"https://example.test/video"}}`)
	}
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotNil(t, l.task)
	found, err := worker.RunOnce(t.Context())
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "settled", l.task.State)
	require.Len(t, upstream.usage.created, 1)
	log := <-upstream.usage.created
	require.Nil(t, log.VideoActualDurationSeconds)
	require.Nil(t, log.VideoActualResolution)
	require.Equal(t, new(true), log.AccountStatsCostUnknown)
	require.Nil(t, log.AccountStatsCost)
	require.InDelta(t, .24, log.ActualCost, 1e-8)
	slots.assertReleased(t)
}

func TestVideoTaskLegacyBindingMissingQuoteUnderTier(t *testing.T) {
	for _, pending := range []bool{true, false} {
		h, _, _, upstream := newGrokMediaSlotHandler(t, false, false)
		service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
		c, w := grokMediaSlotContext(t.Context(), false)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.1)}}}}
		if pending {
			require.NoError(t, h.gatewayService.StoreGrokVideoPendingBilling(t.Context(), "task", key.UserID, key.ID, service.GrokVideoPendingBilling{Model: "grok-imagine-video", VideoResolution: "480p", VideoDurationSeconds: 6}))
		}
		h.GrokVideoStatus(c)
		if pending {
			require.Equal(t, 200, w.Code)
			require.Equal(t, 1, upstream.calls)
		} else {
			require.NotEqual(t, 200, w.Code)
			require.Zero(t, upstream.calls)
		}
	}
}

func TestVideoTaskRelayAndConflictingSpec(t *testing.T) {
	for _, path := range []string{"/v1/videos/task/content", "/videos/task/content", "/v1/videos/other/content", "//evil.test/videos/task/content", "/foo/videos/task/content", "https://evil.test/video.mp4", "https://evil.test/v1/videos/task/content", "https://api.x.ai/v1/videos/task/content"} {
		t.Run(path, func(t *testing.T) {
			l := &testAudioLedger{}
			h, u := createMockVideo(t, l)
			ok := path == "/v1/videos/task/content" || path == "/videos/task/content" || path == "https://api.x.ai/v1/videos/task/content"
			body := strings.Replace(mockVideoDone, "https://vidgen.x.ai/demo.mp4?signature=secret", path, 1)
			u.call = func(req *http.Request, id int64) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
				if strings.HasSuffix(req.URL.Path, "/content") {
					require.True(t, ok)
					return audioTaskResponse("download")
				}
				return audioTaskResponse(body)
			}
			_, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
			if !ok {
				require.Error(t, err)
				require.False(t, l.released)
				return
			}
			require.NoError(t, err)
			for _, download := range []bool{false, true} {
				c, w := grokMediaSlotContext(t.Context(), false)
				if download {
					h.GrokVideoContent(c)
					require.Equal(t, "download", w.Body.String())
				} else {
					h.GrokVideoStatus(c)
				}
				require.Equal(t, 200, w.Code)
			}
			require.Len(t, u.usage.created, 1)
		})
	}
	for _, spec := range []string{"", ",\"duration\":5,\"resolution\":\"720p\"", ",\"duration\":20,\"resolution\":\"480p\"", ",\"duration\":0"} {
		t.Run("conflict"+spec, func(t *testing.T) {
			l := &testAudioLedger{}
			h, u := createMockVideo(t, l)
			body := strings.Replace(mockVideoDone, ",\"duration\":20,\"resolution\":\"720p\"", spec, 1)
			u.call = func(req *http.Request, id int64) (*http.Response, error) { return audioTaskResponse(body) }
			_, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
			require.NoError(t, err)
			body = mockVideoDone
			for _, download := range []bool{false, true} {
				c, w := grokMediaSlotContext(t.Context(), false)
				if download {
					h.GrokVideoContent(c)
				} else {
					h.GrokVideoStatus(c)
				}
				require.NotEqual(t, 200, w.Code)
			}
			require.Len(t, u.usage.created, 1)
		})
	}
}

func TestVideoTaskAdminReconcile(t *testing.T) {
	l := &testAudioLedger{failTransition: true}
	h, u := createMockVideo(t, l)
	l.failTransition = false
	task := l.task
	ref := task.Snapshot.ReconciliationID
	r := gin.New()
	var perm string
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 999})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{KeyID: "test", Policy: adminaccess.Policy{GlobalPermissions: []string{perm}}}))
	})
	base := "/api/v1/admin/usage/video-tasks/"
	r.GET(base+":ref", h.VideoTaskReconciliation)
	r.POST(base+":ref/reconcile", h.ReconcileVideoTask)
	send := func(in *service.VideoTaskRecovery, want int) string {
		b, e := json.Marshal(in)
		require.NoError(t, e)
		method, path := http.MethodGet, base+ref
		if in != nil {
			method = http.MethodPost
			path += "/reconcile"
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(string(b))))
		require.Equal(t, want, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "snapshot")
		return w.Body.String()
	}
	perm = "usage.read"
	send(nil, 403)
	perm = "usage.video_tasks.read"
	require.Contains(t, send(nil, 200), ref)
	in := &service.VideoTaskRecovery{VideoTaskIdentity: service.VideoTaskIdentity{Protocol: task.VideoProtocol(), AccountID: task.AccountID, APIKeyID: task.APIKeyID, GroupID: task.GroupID, UserID: task.UserID}, Action: "bind", Confirmed: true, UpstreamID: "task"}
	send(in, 403)
	perm = "usage.video_tasks.reconcile"
	in.UserID++
	send(in, 409)
	in.UserID--
	in.UpstreamID = "wrong"
	send(in, 409)
	in.UpstreamID = "task"
	send(in, 200)
	send(in, 409)
	require.Equal(t, "task", task.UpstreamID)
	require.Equal(t, "test", task.Snapshot.Video.Decision.AdminKeyID)
	require.Equal(t, 1, u.calls)
}

func TestVideoTaskLegacyOtherOwnerCollision(t *testing.T) {
	for _, withPending := range []bool{true, false} {
		h, _, _, up := newGrokMediaSlotHandler(t, false, false)
		task := &service.AudioTask{ID: "foreign", PublicID: "task", UpstreamID: "task", UserID: 11, APIKeyID: 21, GroupID: 24, AccountID: 2, Snapshot: service.AudioTaskSnapshot{Video: &service.VideoTaskSnapshot{Protocol: service.VideoProtocolGrok, Quote: service.VideoQuote{AccountID: 2}}}}
		ledger := &testAudioLedger{task: task, tasks: map[string]*service.AudioTask{"foreign": task}}
		service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
		if withPending {
			require.NoError(t, h.gatewayService.StoreGrokVideoPendingBilling(t.Context(), "task", 10, 20, service.GrokVideoPendingBilling{Model: "grok-imagine-video", VideoDurationSeconds: 5}))
		}
		up.call = func(r *http.Request, a int64) (*http.Response, error) {
			require.Equal(t, int64(1), a)
			return audioTaskResponse(`{"request_id":"task","status":"pending"}`)
		}
		c, w := grokMediaSlotContext(t.Context(), false)
		h.GrokVideoStatus(c)
		if withPending {
			require.Equal(t, 200, w.Code)
			require.Equal(t, 1, up.calls)
		} else {
			require.Equal(t, 404, w.Code)
			require.Zero(t, up.calls)
		}
	}
}

func TestVideoTaskNestedID(t *testing.T) {
	for _, path := range []string{"id", "task_id", "request_id"} {
		l := &testAudioLedger{}
		h, u := createMockVideo(t, l)
		l.task.PublicID = "va-video-alias"
		u.call = func(r *http.Request, a int64) (*http.Response, error) {
			return audioTaskResponse(strings.Replace(mockVideoDone, `"video":{`, `"video":{"`+path+`":"other",`, 1))
		}
		_, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
		require.Error(t, err)
		require.False(t, l.released)
		require.Empty(t, u.usage.created)
	}
}

func TestVideoTaskLegacySelfCollision(t *testing.T) {
	h, _, bindings, up := newGrokMediaSlotHandler(t, false, false)
	l := &testAudioLedger{}
	service.NewAudioTaskService(l, h.gatewayService, h.apiKeyService)
	require.NoError(t, h.gatewayService.StoreGrokVideoPendingBilling(t.Context(), "task", 10, 20, service.GrokVideoPendingBilling{Model: "grok-imagine-video", VideoDurationSeconds: 5}))
	c, w := grokMediaSlotContext(t.Context(), true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.RateMultiplier = 2
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.2)}}}}
	var oldID, newID int64
	up.call = func(r *http.Request, a int64) (*http.Response, error) {
		require.Equal(t, http.MethodPost, r.Method)
		newID = a
		oldID = a%3 + 1
		bindings.owner = oldID
		return audioTaskResponse(`{"request_id":"task","status":"pending"}`)
	}
	h.GrokVideoGeneration(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotEqual(t, "task", l.task.PublicID)
	require.Contains(t, w.Body.String(), l.task.PublicID)
	for _, tt := range []struct {
		id      string
		account int64
	}{{"task", oldID}, {l.task.PublicID, newID}} {
		up.call = func(r *http.Request, a int64) (*http.Response, error) {
			require.Equal(t, tt.account, a)
			require.Equal(t, "/v1/videos/task", r.URL.Path)
			return audioTaskResponse(`{"request_id":"task","status":"pending"}`)
		}
		c, w = grokMediaSlotContext(t.Context(), false)
		c.Params[0].Value = tt.id
		h.GrokVideoStatus(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), tt.id)
	}
	// A changed legacy binding must not route a guessed raw ID to the new job.
	bindings.owner = newID
	c, w = grokMediaSlotContext(t.Context(), false)
	h.GrokVideoStatus(c)
	require.Equal(t, 404, w.Code)
	require.Equal(t, 3, up.calls)
}

func TestVideoTaskConfiguredRelayContent(t *testing.T) {
	l := &testAudioLedger{}
	h, u := createMockVideo(t, l)
	base := "https://relay.example:8443/tenant/api/v1"
	l.task.Snapshot.OriginHash = service.HashUsageRequestPayload([]byte(base))
	a := &service.Account{ID: l.task.AccountID, Type: service.AccountTypeAPIKey, Platform: service.PlatformGrok, Credentials: map[string]any{"api_key": "test-key", "base_url": base}}
	u.call = func(r *http.Request, id int64) (*http.Response, error) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		require.Equal(t, a.ID, id)
		if strings.HasSuffix(r.URL.Path, "/content") {
			require.Equal(t, base+"/videos/task/content", r.URL.String())
			require.Equal(t, "settled", l.task.State)
			return audioTaskResponse("download")
		}
		require.Equal(t, base+"/videos/task", r.URL.String())
		return audioTaskResponse(strings.Replace(mockVideoDone, "https://vidgen.x.ai/demo.mp4?signature=secret", base+"/videos/task/content", 1))
	}
	c, w := grokMediaSlotContext(t.Context(), false)
	_, err := h.gatewayService.ForwardGrokMedia(service.WithVideoTask(t.Context(), l.task), c, a, service.GrokMediaEndpointVideoContent, "task", nil, "")
	require.NoError(t, err)
	require.Equal(t, "download", w.Body.String())
	require.Len(t, u.usage.created, 1)
}

func TestVideoTaskDurableBeforeLegacyCollision(t *testing.T) {
	l := &testAudioLedger{}
	h, up := createMockVideo(t, l)
	a := l.task.AccountID
	up.accounts[a-1].Schedulable = false
	var b int64
	up.call = func(r *http.Request, id int64) (*http.Response, error) {
		require.Equal(t, http.MethodPost, r.Method)
		require.NotEqual(t, a, id)
		b = id
		return audioTaskResponse(`{"request_id":"task","status":"pending"}`)
	}
	legacyCtx := func(create bool) (*gin.Context, *httptest.ResponseRecorder) {
		c, w := grokMediaSlotContext(t.Context(), create)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.Group.RateMultiplier = 1
		key.Group.VideoPrice480P = new(.03)
		return c, w
	}
	c, w := legacyCtx(true)
	h.GrokVideoGeneration(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, 2, up.calls)
	up.accounts[a-1].Schedulable = true
	var created struct {
		ID string `json:"request_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)
	publicDurable := l.task.PublicID
	require.NotEqual(t, publicDurable, created.ID)
	// Provider B may return its existing upstream task on another POST.
	up.accounts[a-1].Schedulable = false
	c, w = legacyCtx(true)
	h.GrokVideoGeneration(c)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	require.Equal(t, 3, up.calls)
	// Switching pricing on the same upstream account must still conflict.
	c, w = legacyCtx(true)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformGrok, Models: []string{"grok-imagine-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.2)}}}}
	h.GrokVideoGeneration(c)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	require.NotEmpty(t, w.Header().Get("X-Video-Task-Ref"))
	duplicate, err := l.FindVideoReference(t.Context(), w.Header().Get("X-Video-Task-Ref"))
	require.NoError(t, err)
	require.NotNil(t, duplicate)
	require.Empty(t, duplicate.UpstreamID)
	require.True(t, duplicate.Snapshot.Video.CandidateSourceConflict)
	require.Equal(t, 4, up.calls)
	up.accounts[a-1].Schedulable = true
	for _, job := range []struct {
		id      string
		account int64
		cost    float64
	}{{created.ID, b, .15}, {publicDurable, a, .4}} {
		up.call = func(r *http.Request, id int64) (*http.Response, error) {
			require.Equal(t, http.MethodGet, r.Method)
			require.Equal(t, job.account, id)
			if strings.HasSuffix(r.URL.Path, "/content") {
				require.Equal(t, "/v1/videos/task/content", r.URL.Path)
				return audioTaskResponse("download-" + job.id)
			}
			require.Equal(t, "/v1/videos/task", r.URL.Path)
			return audioTaskResponse(`{"request_id":"task","status":"done","video":{"url":"/v1/videos/task/content","duration":5,"resolution":"480p"}}`)
		}
		for _, download := range []bool{true, false, true} {
			c, w = legacyCtx(false)
			c.Params[0].Value = job.id
			if download {
				h.GrokVideoContent(c)
				require.Equal(t, "download-"+job.id, w.Body.String())
			} else {
				h.GrokVideoStatus(c)
				require.Contains(t, w.Body.String(), "/v1/videos/"+job.id+"/content")
				require.Contains(t, w.Body.String(), `"request_id":"`+job.id+`"`)
			}
			require.Equal(t, 200, w.Code, w.Body.String())
		}
		require.Len(t, up.usage.created, 1)
		log := <-up.usage.created
		require.Equal(t, job.account, log.AccountID)
		require.InDelta(t, job.cost, log.ActualCost, 1e-8)
		if job.account == b {
			require.Equal(t, service.StableGrokVideoBillingRequestID(job.id), log.RequestID)
		}
	}

	before := up.calls
	require.NoError(t, h.gatewayService.BindGrokMediaVideoRequestAccount(t.Context(), new(int64(24)), created.ID, 10, 20, a))
	c, w = legacyCtx(false)
	c.Params[0].Value = created.ID
	h.GrokVideoStatus(c)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, before, up.calls)
}

func TestVideoTaskLegacyPublicationFailureNoReplay(t *testing.T) {
	h, _, bindings, up := newGrokMediaSlotHandler(t, false, false)
	l := &testAudioLedger{}
	service.NewAudioTaskService(l, h.gatewayService, h.apiKeyService)
	bindings.failPending = true
	c, w := grokMediaSlotContext(t.Context(), true)
	h.GrokVideoGeneration(c)
	require.Equal(t, 503, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "request_id")
	require.Equal(t, 1, up.calls)
}

func TestVideoTaskSeedanceDurableBeforeLegacyCollision(t *testing.T) {
	h, _, _, up := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	l := &testAudioLedger{}
	service.NewAudioTaskService(l, h.gatewayService, h.apiKeyService)
	var legacyID int64
	up.call = func(r *http.Request, id int64) (*http.Response, error) {
		require.Equal(t, http.MethodPost, r.Method)
		legacyID = id
		return audioTaskResponse(`{"id":"ark-task","status":"queued"}`)
	}
	var public string
	for _, tier := range []bool{true, false} {
		c, w := audioTaskRequest(http.MethodPost)
		key, _ := middleware.GetAPIKeyFromContext(c)
		key.Group.AllowImageGeneration = true
		key.Group.ModelPricing = nil
		if tier {
			key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"seedance-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: []service.VideoRequestPriceTier{{PerRequestPrice: new(.2)}}}}
		}
		c.Request = httptest.NewRequest(http.MethodPost, c.Request.URL.Path, strings.NewReader(`{"model":"seedance-video","duration":6,"resolution":"720p","content":[{"type":"text","text":"demo"}]}`))
		h.SeedanceTasks(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		var response struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		if tier {
			require.Equal(t, "ark-task", response.ID)
			up.accounts[l.task.AccountID-1].Schedulable = false
		} else {
			public = response.ID
		}
	}
	require.NotEmpty(t, public)
	require.NotEqual(t, l.task.PublicID, public)
	require.NotEqual(t, l.task.AccountID, legacyID)
	up.call = func(r *http.Request, id int64) (*http.Response, error) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, legacyID, id)
		require.Equal(t, "/api/v3/contents/generations/tasks/ark-task", r.URL.Path)
		return audioTaskResponse(`{"id":"ark-task","status":"running"}`)
	}
	c, w := audioTaskRequest(http.MethodGet)
	c.Params[0].Value = public
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), public)
	require.Equal(t, 3, up.calls)
}
