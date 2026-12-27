//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Roundtrip the snapshot to prevent accidental reliance
// on pointers to request objects that won't exist after a process restart.
type testAudioLedger struct {
	mu                                   sync.Mutex
	task                                 *service.AudioTask
	tasks                                map[string]*service.AudioTask
	releasedTasks                        map[string]bool
	released, failInsert, failTransition bool
	failRelease                          bool
	transientInsert, transientBind       bool
	leaseUntil                           time.Time
	lease                                time.Duration
}

func (l *testAudioLedger) Insert(_ context.Context, t *service.AudioTask) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.transientInsert {
		l.transientInsert = false
		return false, errors.New("transient insert failure")
	}
	if l.failInsert {
		return false, errors.New("insert rejected")
	}
	for _, existing := range l.tasks {
		if existing.ID == t.ID || sameAudioTaskUpstreamIdentity(existing, t) {
			return false, nil
		}
	}
	b, err := json.Marshal(t)
	if err != nil {
		return false, err
	}
	var saved service.AudioTask
	if err := json.Unmarshal(b, &saved); err != nil {
		return false, err
	}
	if l.tasks == nil {
		l.tasks = make(map[string]*service.AudioTask)
		l.releasedTasks = make(map[string]bool)
	}
	l.tasks[t.ID] = &saved
	if l.task == nil {
		l.task = &saved
	}
	return true, nil
}

func sameAudioTaskUpstreamIdentity(a, b *service.AudioTask) bool {
	return a.UpstreamID != "" && a.UpstreamID == b.UpstreamID && a.AccountID == b.AccountID &&
		a.UserID == b.UserID && a.APIKeyID == b.APIKeyID && a.GroupID == b.GroupID
}

func (l *testAudioLedger) FindVideoReference(_ context.Context, ref string) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range l.tasks {
		if v.Snapshot.ReconciliationID == ref {
			t := *v
			return &t, nil
		}
	}
	return nil, nil
}
func (l *testAudioLedger) FindVideo(_ context.Context, protocol, id string, userID, keyID, groupID int64) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range l.tasks {
		if v.VideoProtocol() == protocol && v.PublicID == id && v.UserID == userID && v.APIKeyID == keyID && v.GroupID == groupID {
			t := *v
			return &t, nil
		}
	}
	return nil, nil
}
func (l *testAudioLedger) VideoIdentityOccupied(_ context.Context, protocol, id string, accountID int64) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range l.tasks {
		if v.VideoProtocol() == protocol && (accountID == 0 && v.PublicID == id || accountID == v.AccountID && v.UpstreamID == id) {
			return true, nil
		}
	}
	return false, nil
}
func (l *testAudioLedger) SaveVideo(ctx context.Context, id string, c service.VideoTaskChange) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.UpstreamID != "" && l.transientBind {
		l.transientBind = false
		return nil, errors.New("transient bind failure")
	}
	if l.failTransition && !c.Arm && !c.Unknown {
		return nil, errors.New("video transition unavailable")
	}
	v := l.tasks[id]
	if v.State == "pending" {
		if c.Arm {
			v.Snapshot.Video.Preparing = false
		}
		if c.Unknown {
			v.Snapshot.Video.Unknown = true
			v.Snapshot.Video.CandidateID = c.CandidateID
			v.Snapshot.Video.CandidateSourceConflict = v.Snapshot.Video.CandidateSourceConflict || c.SourceConflict
		}
		if c.Decision != nil {
			v.Snapshot.Video.Decision = c.Decision
		}
		if c.UpstreamID != "" && v.UpstreamID == "" {
			v.PublicID = c.UpstreamID
			if c.ForceAlias {
				v.PublicID = "va-video-" + v.Snapshot.ReconciliationID
			}
			v.UpstreamID = c.UpstreamID
		}
		if c.Observation != nil {
			v.Snapshot.Video.Observation = c.Observation
			v.State = "ready"
			if c.Observation.Failed {
				v.State = "failed"
			}
		}
	}
	if c.ReserveAdditional != nil && v.State == "ready" && v.Snapshot.Video.Additional == nil {
		additional, _, err := c.ReserveAdditional(ctx, v, nil)
		if err != nil {
			return nil, err
		}
		v.Snapshot.Video.Additional = additional
	}
	t := *v
	return &t, nil
}

func (l *testAudioLedger) GetByUpstreamIdentity(_ context.Context, want *service.AudioTask) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, existing := range l.tasks {
		if sameAudioTaskUpstreamIdentity(existing, want) {
			copy := *existing
			return &copy, nil
		}
	}
	return nil, nil
}

func (l *testAudioLedger) Get(_ context.Context, id string) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tasks[id] == nil {
		return nil, nil
	}
	t := *l.tasks[id]
	return &t, nil
}

func (l *testAudioLedger) WorkbenchReceipt(context.Context, *service.AudioTask) (service.WorkbenchMediaState, error) {
	return service.WorkbenchMediaWaiting, nil
}

func (l *testAudioLedger) ClaimDue(context.Context) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released || l.task == nil || time.Now().Before(l.leaseUntil) {
		return nil, nil
	}
	l.leaseUntil = time.Now().Add(l.lease)
	t := *l.task
	return &t, nil
}

func (l *testAudioLedger) Transition(_ context.Context, id, from, to string, ms int64) (*service.AudioTask, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failTransition {
		return nil, errors.New("transition unavailable")
	}
	task := l.tasks[id]
	if task == nil {
		return nil, errors.New("wrong task")
	}
	if task.State == from {
		task.State, task.DurationMS = to, ms
	}
	t := *task
	return &t, nil
}

func (l *testAudioLedger) SyncReservation(_ context.Context, id string, update func(bool, *service.TaskInflightReservation) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	task := l.tasks[id]
	if task == nil {
		return errors.New("wrong task")
	}
	if l.releasedTasks[id] {
		return nil
	}
	terminal := task.State == "settled" || task.State == "failed"
	if terminal && l.failRelease {
		return errors.New("temporary release failure")
	}
	var extra *service.TaskInflightReservation
	if task.Snapshot.Video != nil && task.Snapshot.Video.Additional != nil {
		extra = task.Snapshot.Video.Additional.Hold
	}
	if err := update(terminal, extra); err != nil {
		return err
	}
	l.releasedTasks[id] = terminal
	if task == l.task {
		l.released = terminal
	}
	return nil
}

const audioTaskDone = `{"id":"audio-job","status":"succeeded","content":{"audios":[{"url":"https://example.test/done.wav"}]},"usage":{"duration_ms":10500,"completion_tokens":90000}}`

func audioTaskRequest(method string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := grokMediaSlotContext(context.Background(), method == http.MethodPost)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Key = "never-persist-client-key"
	key.Group.Platform = service.PlatformOpenAI
	key.Group.RateMultiplier = 1.2
	key.Group.AllowImageGeneration = false
	key.Group.ModelPricing = []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"seed-audio-1.5"}, BillingMode: service.BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}}
	path := "/api/v3/contents/generations/tasks"
	body := ""
	if method == http.MethodPost {
		body = `{"model":"seed-audio-1.5","content":[{"type":"video_url","video_url":{"url":"https://example.test/secret.mp4"}}]}`
	} else {
		path += "/audio-job"
		c.Params = gin.Params{{Key: "task_id", Value: "audio-job"}}
	}
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	return c, w
}

func audioTaskPublicRequest(method, taskID string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := audioTaskRequest(method)
	publicID := strings.TrimPrefix(taskID, "seedance:")
	c.Request.URL.Path = "/api/v3/contents/generations/tasks/" + publicID
	c.Params = gin.Params{{Key: "task_id", Value: publicID}}
	return c, w
}

func audioTaskResponse(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func acceptedAudioTask(t *testing.T) (*OpenAIGatewayHandler, *testAudioLedger, *grokMediaSlotUpstream) {
	t.Helper()
	h, slots, bindings, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	ledger := &testAudioLedger{}
	service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
	c, w := audioTaskRequest(http.MethodPost)
	c.Request.Header.Set("User-Agent", "audio-client/1.0")
	c.Request.Header.Set("X-Session-Id", "audio-session")
	c.Request.RemoteAddr = "192.0.2.5:1234"
	upstream.call = func(req *http.Request, _ int64) (*http.Response, error) {
		require.Equal(t, http.MethodPost, req.Method)
		return audioTaskResponse(`{"id":"audio-job","status":"queued"}`)
	}
	h.SeedanceTasks(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotNil(t, ledger.task)
	require.Equal(t, "audio-job", ledger.task.UpstreamID)
	require.True(t, strings.HasPrefix(ledger.task.ID, "seedance:va-audio:"))
	require.Contains(t, w.Body.String(), strings.TrimPrefix(ledger.task.ID, "seedance:"))
	require.NotContains(t, w.Body.String(), `"audio-job"`)
	require.Equal(t, "pending", ledger.task.State)
	require.Empty(t, bindings.pending)
	b, err := json.Marshal(ledger.task)
	require.NoError(t, err)
	for _, secret := range []string{"test-key", "never-persist-client-key", "secret.mp4", "ark.cn-beijing"} {
		require.NotContains(t, string(b), secret)
	}
	slots.assertReleased(t)
	return h, ledger, upstream
}

func TestSeedanceAudioWorkerRecoversWithoutClientPoll(t *testing.T) {
	_, ledger, _ := acceptedAudioTask(t)
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	worker := service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
	upstream.call = func(req *http.Request, id int64) (*http.Response, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, ledger.task.AccountID, id)
		require.Equal(t, "/api/v3/contents/generations/tasks/audio-job", req.URL.Path)
		require.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
		return audioTaskResponse(audioTaskDone)
	}
	found, err := worker.RunOnce(t.Context())
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, ledger.released)
	require.Equal(t, "settled", ledger.task.State)
	require.Len(t, upstream.usage.created, 1)
	log := <-upstream.usage.created
	require.Equal(t, "seedance-audio:task:"+strings.TrimPrefix(ledger.task.ID, "seedance:"), log.RequestID)
	require.Equal(t, "seed-audio-1.5", log.RequestedModel)
	require.Equal(t, new(int64(10500)), log.AudioDurationMS)
	require.Equal(t, new(true), log.AudioReferenceVideo)
	require.Equal(t, new("audio-client/1.0"), log.UserAgent)
	require.Equal(t, new("audio-session"), log.SessionID)
	require.Equal(t, new("192.0.2.5"), log.IPAddress)
	require.InDelta(t, 1.4175, log.ActualCost, 1e-10)
	require.Zero(t, log.OutputTokens)
	found, err = worker.RunOnce(t.Context())
	require.NoError(t, err)
	require.False(t, found)
	for _, other := range []string{"user", "key", "group", "owner"} {
		c, w := audioTaskPublicRequest(http.MethodGet, ledger.task.ID)
		key, _ := middleware.GetAPIKeyFromContext(c)
		switch other {
		case "user":
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 11, Concurrency: 5})
		case "key":
			key.ID++
		case "group":
			key.GroupID = new(int64(99))
		}
		h.SeedanceTasks(c)
		if other == "owner" {
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "done.wav")
			require.Contains(t, w.Body.String(), strings.TrimPrefix(ledger.task.ID, "seedance:"))
			require.NotContains(t, w.Body.String(), `"audio-job"`)
		} else {
			require.Equal(t, 404, w.Code)
			require.NotContains(t, w.Body.String(), "done.wav")
		}
		slots.assertReleased(t)
	}
	require.Empty(t, upstream.usage.created)
}

func TestSeedanceAudioTaskUnknownFailureAndCancellation(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	worker := h.gatewayService.AudioTasks()
	for _, body := range []string{"", `{"status":"failed","id":"other"}`, `{"id":"audio-job","status":"unknown"}`, `{"id":"audio-job","status":"succeeded","content":{"audios":[{"url":"unbilled.wav"}]}}`} {
		upstream.call = func(*http.Request, int64) (*http.Response, error) {
			if body == "" {
				return nil, context.DeadlineExceeded
			}
			return audioTaskResponse(body)
		}
		found, _ := worker.RunOnce(t.Context())
		require.True(t, found)
		require.False(t, ledger.released)
		require.Equal(t, "pending", ledger.task.State)
		require.Empty(t, upstream.usage.created)
	}
	for _, body := range []string{"", `{"id":"audio-job","status":"cancelled"}`, audioTaskDone} {
		upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(body) }
		method := http.MethodDelete
		if body == audioTaskDone {
			method = http.MethodGet
		}
		c, w := audioTaskPublicRequest(method, ledger.task.ID)
		h.SeedanceTasks(c)
		if body == audioTaskDone {
			require.Equal(t, 503, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), "done.wav")
		} else {
			require.Equal(t, 200, w.Code, w.Body.String())
		}
		require.Equal(t, body != "", ledger.released)
		require.Empty(t, upstream.usage.created)
	}
}

func TestSeedanceAudioTaskRefusesDeliveryUntilSaved(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(audioTaskDone) }
	ledger.failTransition = true
	c, w := audioTaskPublicRequest(http.MethodGet, ledger.task.ID)
	h.SeedanceTasks(c)
	require.Equal(t, 503, w.Code)
	require.NotContains(t, w.Body.String(), "done.wav")
	require.False(t, ledger.released)
	require.Empty(t, upstream.usage.created)
	ledger.failTransition = false
	found, err := h.gatewayService.AudioTasks().RunOnce(t.Context())
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, ledger.released)
	require.Len(t, upstream.usage.created, 1)
}

func TestSeedanceAudioTaskNeverReplaysAmbiguousPost(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
	c, w := audioTaskRequest(http.MethodPost)
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return nil, &service.UpstreamFailoverError{StatusCode: 503, RetryableOnSameAccount: true}
	}
	h.SeedanceTasks(c)
	require.GreaterOrEqual(t, w.Code, 500)
	require.Equal(t, 1, upstream.calls)
	slots.assertReleased(t)
}

func TestSeedanceAudioWorkerStartStopFailureWithoutPoll(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	ledger.lease = time.Minute
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return audioTaskResponse(`{"id":"audio-job","status":"failed","error":{"code":"rejected"}}`)
	}
	worker := h.gatewayService.AudioTasks()
	worker.Start()
	defer worker.Stop()
	require.Eventually(t, func() bool {
		ledger.mu.Lock()
		defer ledger.mu.Unlock()
		return ledger.released && ledger.task.State == "failed"
	}, 3*time.Second, 10*time.Millisecond)
	require.Empty(t, upstream.usage.created)
}

func TestSeedanceAudioSyncDeliversDurableReadyResultOnTransitionFailure(t *testing.T) {
	for _, failure := range []string{"log", "transition", "release"} {
		t.Run(failure, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
			ledger := &testAudioLedger{failTransition: failure == "transition", failRelease: failure == "release"}
			if failure == "log" {
				upstream.usage.createErr = errors.New("log unavailable")
			}
			worker := service.NewAudioTaskService(ledger, h.gatewayService, h.apiKeyService)
			c, w := audioTaskRequest(http.MethodPost)
			c.Request.URL.Path = "/api/v3/contents/generations"
			upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(audioTaskDone) }
			h.SeedanceTasks(c)
			if failure == "release" {
				require.Equal(t, "settled", ledger.task.State)
			} else {
				require.Equal(t, "ready", ledger.task.State)
			}
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "done.wav")
			require.False(t, ledger.released)
			upstream.usage.createErr = nil
			ledger.failTransition = false
			ledger.failRelease = false
			found, err := worker.RunOnce(t.Context())
			require.True(t, found)
			require.NoError(t, err)
			require.Equal(t, 1, upstream.calls)
			require.Equal(t, "settled", ledger.task.State)
			require.True(t, ledger.released)
			slots.assertReleased(t)
		})
	}
}

type audioLookupRPM struct {
	service.UserRPMCache
	service.BillingCache
}

func (audioLookupRPM) IncrementUserRPM(context.Context, int64) (int, error)   { return 2, nil }
func (audioLookupRPM) GetUserBalance(context.Context, int64) (float64, error) { return 0, nil }

func TestSeedanceAudioOwnerStillLimitedByRPM(t *testing.T) {
	h, ledger, upstream := acceptedAudioTask(t)
	h.billingCacheService = service.NewBillingCacheService(audioLookupRPM{}, nil, nil, nil, audioLookupRPM{}, nil, &config.Config{RunMode: config.RunModeStandard}, nil)
	t.Cleanup(h.billingCacheService.Stop)
	c, w := audioTaskPublicRequest(http.MethodGet, ledger.task.ID)
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.User.RPMLimit = 1
	upstream.call = func(*http.Request, int64) (*http.Response, error) { return audioTaskResponse(audioTaskDone) }
	h.SeedanceTasks(c)
	require.Equal(t, 429, w.Code, w.Body.String())
	require.Equal(t, 1, upstream.calls)
}

func TestSeedanceAudioOverlongPublicModelRejectedBeforePOST(t *testing.T) {
	h, _, _, upstream := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	service.NewAudioTaskService(&testAudioLedger{}, h.gatewayService, h.apiKeyService)
	c, w := audioTaskRequest(http.MethodPost)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.RequestedPublicModel, strings.Repeat("a", 101)))
	upstream.call = func(*http.Request, int64) (*http.Response, error) {
		return audioTaskResponse(`{"id":"task","status":"queued"}`)
	}
	h.SeedanceTasks(c)
	require.Equal(t, 400, w.Code, w.Body.String())
	require.Zero(t, upstream.calls)
}
