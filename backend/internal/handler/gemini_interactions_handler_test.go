//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type interactionsHandlerUpstream struct {
	service.HTTPUpstream
	mu          sync.Mutex
	accountIDs  []int64
	respBody    string
	statusCode  int
	contentType string
}

func (u *interactionsHandlerUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	if req.Body != nil {
		_, _ = io.ReadAll(req.Body)
	}
	u.mu.Lock()
	u.accountIDs = append(u.accountIDs, accountID)
	body := u.respBody
	status := u.statusCode
	contentType := u.contentType
	u.mu.Unlock()
	if status == 0 {
		status = http.StatusOK
	}
	if contentType == "" {
		contentType = "application/json"
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (u *interactionsHandlerUpstream) calledAccounts() []int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]int64(nil), u.accountIDs...)
}

func TestGeminiV1BetaInteractions_SkipsCodeAssistOAuthAndBills8K(t *testing.T) {
	env := newCachedBillingEnv(t, 500, 901, 902)
	env.group.AllowImageGeneration = true
	// Account 901 has higher priority (smaller Priority value) but is Code Assist OAuth (with project_id).
	env.accounts[901].Type = service.AccountTypeOAuth
	env.accounts[901].Priority = 0
	env.accounts[901].Credentials = map[string]any{"project_id": "code-assist-proj"}

	// Account 902 is a standard Gemini API Key account.
	env.accounts[902].Type = service.AccountTypeAPIKey
	env.accounts[902].Priority = 1
	env.accounts[902].Credentials = map[string]any{
		"api_key":  "gemini-key-902",
		"base_url": "https://generativelanguage.googleapis.com",
	}

	upstream := &interactionsHandlerUpstream{
		respBody: `{
			"id": "v1_int_sticky_902",
			"object": "interaction",
			"model": "gemini-nano-banana-3",
			"status": "completed",
			"outputs": [
				{"type": "image", "mime_type": "image/svg+xml", "data": "PHN2Zz48L3N2Zz4="},
				{"type": "image", "mime_type": "image/png", "data": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}
			],
			"usage": {"total_input_tokens": 40, "total_output_tokens": 2500}
		}`,
	}
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts},
		nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
	)

	rec := env.serve(
		http.MethodPost,
		"/v1beta/interactions",
		`{"model":"models/gemini-nano-banana-3","input":"logo","response_format":{"type":"image","image_size":"8K"}}`,
		nil,
		env.h.GeminiV1BetaInteractions,
	)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, []int64{902}, upstream.calledAccounts(), "Code Assist OAuth account must be skipped without upstream call")

	totals := env.waitForUsage(t, 1)
	require.InDelta(t, 0.3402, totals[0], 1e-6, "SVG+PNG preview at 8K should bill 1 image at Nano Banana 3 8K default rate")
	logEntry := env.usage.first()
	require.Equal(t, 1, logEntry.ImageCount)
	require.NotNil(t, logEntry.ImageSize)
	require.Equal(t, service.ImageBillingSize8K, *logEntry.ImageSize)
}

func TestGeminiV1BetaInteractions_OnlyIncompatibleAccountsReturns400(t *testing.T) {
	env := newCachedBillingEnv(t, 500, 901)
	env.group.AllowImageGeneration = true
	env.accounts[901].Type = service.AccountTypeOAuth
	env.accounts[901].Credentials = map[string]any{"project_id": "code-assist-only"}

	upstream := &interactionsHandlerUpstream{respBody: `{}`}
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts},
		nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
	)

	rec := env.serve(
		http.MethodPost,
		"/v1beta/interactions",
		`{"model":"gemini-2.5-flash","input":"hello"}`,
		nil,
		env.h.GeminiV1BetaInteractions,
	)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "No compatible Gemini accounts available for Interactions API")
	require.Empty(t, upstream.calledAccounts())
}

func TestGeminiV1BetaInteractions_RejectsUnownedAndBackgroundBeforeForward(t *testing.T) {
	env := newCachedBillingEnv(t, 500, 901)
	upstream := &interactionsHandlerUpstream{respBody: `{"id":"completed-id","status":"completed","outputs":[{"type":"text","text":"hi"}]}`}
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts}, nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
	)
	for _, body := range []string{
		`{"model":"gemini-2.5-pro","input":"hello","previous_interaction_id":"guessed-id"}`,
		`{"model":"gemini-2.5-pro","input":"hello","background":true}`,
		`{"model":"gemini-2.5-pro","input":"hello","background":false,"background":true}`,
		`{"model":"gemini-2.5-pro","input":"hello","previous_interaction_id":""}`,
		`{"model":"gemini-2.5-pro","input":"hello","previous_interaction_id":false}`,
		`{"model":"gemini-2.5-pro","input":"hello","previousInteractionId":"guessed-id"}`,
		`{"model":"gemini-2.5-pro","input":"hello","previous_interaction_id":"guessed-id","previous\u005finteraction_id":"other-id"}`,
	} {
		rec := env.serve(http.MethodPost, "/v1beta/interactions", body, nil, env.h.GeminiV1BetaInteractions)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	require.Empty(t, upstream.calledAccounts())
}

func TestGeminiV1BetaInteractions_ImageBillingSurvivesDropOverflow(t *testing.T) {
	env := newCachedBillingEnv(t, 500, 901)
	env.group.AllowImageGeneration = true
	upstream := &interactionsHandlerUpstream{respBody: `{"id":"completed-id","status":"completed","outputs":[{"type":"image","mime_type":"image/png","data":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}],"usage":{"total_input_tokens":40,"total_output_tokens":2500}}`}
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts}, nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
	)
	pool := service.NewUsageRecordWorkerPoolWithOptions(service.UsageRecordWorkerPoolOptions{
		WorkerCount: 1, QueueSize: 1, TaskTimeout: time.Minute, OverflowPolicy: config.UsageRecordOverflowPolicyDrop,
	})
	t.Cleanup(pool.Stop)
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	started := make(chan struct{})
	require.Equal(t, service.UsageRecordSubmitModeEnqueued, pool.Submit(func(context.Context) { close(started); <-block }))
	<-started
	require.Equal(t, service.UsageRecordSubmitModeEnqueued, pool.Submit(func(context.Context) { <-block }))
	env.h.usageRecordWorkerPool = pool
	rec := env.serve(http.MethodPost, "/v1beta/interactions", `{"model":"gemini-nano-banana-3","input":"logo","response_format":{"type":"image","image_size":"8K"}}`, nil, env.h.GeminiV1BetaInteractions)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, env.usage.totals(), 1)
	require.Equal(t, 1, env.usage.first().ImageCount)

	upstream.respBody = `{"id":"text-id","status":"completed","outputs":[{"type":"text","text":"ok"}],"usage":{"total_input_tokens":40,"total_output_tokens":2}}`
	rec = env.serve(http.MethodPost, "/v1beta/interactions", `{"model":"gemini-2.5-pro","input":"hello"}`, nil, env.h.GeminiV1BetaInteractions)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, env.usage.totals(), 1, "ordinary text usage retains the configured drop policy")
}

type interactionOwnershipCache struct {
	testutil.StubGatewayCache
	bindings       map[string]int64
	readErr        error
	ownershipTTL   time.Duration
	ownerBindErr   error
	ownerBindCalls int
}

func (c *interactionOwnershipCache) GetSessionAccountID(_ context.Context, groupID int64, key string) (int64, error) {
	if c.readErr != nil {
		return 0, c.readErr
	}
	owner := c.bindings[fmt.Sprintf("%d:%s", groupID, key)]
	if owner == 0 {
		return 0, service.ErrStickySessionNotFound
	}
	return owner, nil
}

func (c *interactionOwnershipCache) SetSessionAccountID(_ context.Context, groupID int64, key string, accountID int64, _ time.Duration) error {
	c.bindings[fmt.Sprintf("%d:%s", groupID, key)] = accountID
	return nil
}

func (c *interactionOwnershipCache) CompareAndBindSessionAccountID(_ context.Context, groupID int64, key string, accountID int64, replaceable []int64, ttl time.Duration) (bool, error) {
	cacheKey := fmt.Sprintf("%d:%s", groupID, key)
	if existing := c.bindings[cacheKey]; existing != 0 && existing != accountID {
		return false, nil
	}
	if strings.Contains(key, ":owner:") {
		c.ownerBindCalls++
		if c.ownerBindErr != nil {
			return false, c.ownerBindErr
		}
		c.ownershipTTL = ttl
	}
	c.bindings[cacheKey] = accountID
	return true, nil
}

type interactionTerminalProbeWriter struct {
	gin.ResponseWriter
	beforeWrite func(string)
}

func (w *interactionTerminalProbeWriter) Write(p []byte) (int, error) {
	w.beforeWrite(string(p))
	return w.ResponseWriter.Write(p)
}

func (w *interactionTerminalProbeWriter) WriteString(s string) (int, error) {
	w.beforeWrite(s)
	return w.ResponseWriter.WriteString(s)
}

func TestGeminiV1BetaInteractions_BindsOwnerBeforeTerminalDelivery(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, cacheFails := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/cache_fails=%t", stream, cacheFails), func(t *testing.T) {
				cache := &interactionOwnershipCache{bindings: map[string]int64{}}
				if cacheFails {
					cache.ownerBindErr = errors.New("cache write failed")
				}
				env := newCachedBillingEnvWithGatewayCache(t, nil, cache, 500, 901)
				env.group.AllowImageGeneration = true
				completed := `{"id":"owned-id","status":"completed","outputs":[{"type":"image","mime_type":"image/png","data":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}],"usage":{"total_input_tokens":40,"total_output_tokens":2500}}`
				upstream := &interactionsHandlerUpstream{respBody: completed}
				if stream {
					upstream.contentType = "text/event-stream"
					upstream.respBody = `data: {"event_type":"interaction.created","interaction":{"id":"owned-id","status":"in_progress"}}` + "\n\n" +
						`data: {"event_type":"interaction.completed","interaction":` + completed + `}` + "\n\n"
				}
				env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
					&cachedBillingAccountRepo{accounts: env.accounts}, nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
				)
				terminalWrites := 0
				rec := env.serve(http.MethodPost, "/v1beta/interactions",
					fmt.Sprintf(`{"model":"gemini-nano-banana-3","input":"logo","stream":%t,"response_format":{"type":"image","image_size":"8K"}}`, stream), nil,
					func(c *gin.Context) {
						c.Writer = &interactionTerminalProbeWriter{ResponseWriter: c.Writer, beforeWrite: func(chunk string) {
							if strings.Contains(chunk, `"status":"in_progress"`) {
								_, err := env.h.gatewayService.GetGeminiInteractionOwner(c.Request.Context(), env.apiKey, "owned-id")
								require.ErrorIs(t, err, service.ErrStickySessionNotFound)
							}
							if strings.Contains(chunk, `"status":"completed"`) {
								terminalWrites++
								require.Equal(t, 1, cache.ownerBindCalls, "ownership binding attempted before delivery")
								owner, err := env.h.gatewayService.GetGeminiInteractionOwner(c.Request.Context(), env.apiKey, "owned-id")
								if cacheFails {
									require.ErrorIs(t, err, service.ErrStickySessionNotFound)
								} else {
									require.NoError(t, err)
									require.EqualValues(t, 901, owner)
								}
							}
						}}
						env.h.GeminiV1BetaInteractions(c)
					})
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.Equal(t, 1, terminalWrites)
				require.Equal(t, 1, cache.ownerBindCalls)
				require.Equal(t, []int64{901}, upstream.calledAccounts(), "cache write failure must not replay the upstream request")
				require.InDelta(t, 0.3402, env.waitForUsage(t, 1)[0], 1e-6)
				if cacheFails {
					rec := env.serve(http.MethodPost, "/v1beta/interactions", `{"model":"gemini-nano-banana-3","input":"continue","previous_interaction_id":"owned-id"}`, nil, env.h.GeminiV1BetaInteractions)
					require.Equal(t, http.StatusBadRequest, rec.Code)
					require.Equal(t, []int64{901}, upstream.calledAccounts())
				}
			})
		}
	}
}

func TestGeminiV1BetaInteractions_ContinuationRequiresOwnershipAndPinnedAccount(t *testing.T) {
	cache := &interactionOwnershipCache{bindings: map[string]int64{}}
	env := newCachedBillingEnvWithGatewayCache(t, nil, cache, 500, 901, 902)
	env.accounts[901].Priority = 0
	upstream := &interactionsHandlerUpstream{respBody: `{"id":"owned-id","status":"completed","outputs":[{"type":"text","text":"hi"}],"usage":{"total_input_tokens":1,"total_output_tokens":1}}`}
	cfg := &config.Config{}
	cfg.Gateway.MaxSameAccountRetriesGemini = 2
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts}, nil, nil, nil, nil, nil, upstream, nil, cfg,
	)

	send := func(body string) int {
		return env.serve(http.MethodPost, "/v1beta/interactions", body, nil, env.h.GeminiV1BetaInteractions).Code
	}
	continuation := `{"model":"gemini-2.5-pro","input":"continue","previous_interaction_id":"owned-id"}`
	require.Equal(t, http.StatusBadRequest, send(continuation))
	require.Empty(t, upstream.calledAccounts())
	require.Equal(t, http.StatusOK, send(`{"model":"gemini-2.5-pro","input":"hello","background":false}`))
	require.Equal(t, time.Hour, cache.ownershipTTL)
	require.Equal(t, []int64{901}, upstream.calledAccounts())
	bound, err := env.h.gatewayService.BindGeminiInteractionOwner(context.Background(), env.apiKey, "owned-id", 902)
	require.NoError(t, err)
	require.False(t, bound)

	// A different API key (even in the same group and sharing the upstream)
	// and a different user cannot adopt this interaction ID.
	env.apiKey.ID++
	require.Equal(t, http.StatusBadRequest, send(continuation))
	env.apiKey.ID--
	env.apiKey.UserID++
	require.Equal(t, http.StatusBadRequest, send(continuation))
	env.apiKey.UserID--
	otherGroupID := int64(43)
	originalGroupID := env.apiKey.GroupID
	env.apiKey.GroupID = &otherGroupID
	require.Equal(t, http.StatusBadRequest, send(continuation))
	env.apiKey.GroupID = originalGroupID
	require.Equal(t, []int64{901}, upstream.calledAccounts())

	cache.readErr = errors.New("cache unavailable")
	require.Equal(t, http.StatusServiceUnavailable, send(continuation))
	cache.readErr = nil
	require.Equal(t, []int64{901}, upstream.calledAccounts())

	// Priority changes and new attempts cannot move an owned interaction.
	env.accounts[902].Priority = -1
	require.Equal(t, http.StatusOK, send(continuation))
	require.Equal(t, []int64{901, 901}, upstream.calledAccounts())
	upstream.statusCode = http.StatusServiceUnavailable
	upstream.respBody = `{"error":{"message":"temporary failure"}}`
	env.h.maxAccountSwitchesGemini = 3
	require.NotEqual(t, http.StatusOK, send(continuation))
	require.Equal(t, []int64{901, 901, 901}, upstream.calledAccounts())

	env.accounts[901].Schedulable = false
	require.Equal(t, http.StatusServiceUnavailable, send(continuation))
	require.Equal(t, []int64{901, 901, 901}, upstream.calledAccounts())

	for key := range cache.bindings {
		if strings.Contains(key, ":owner:") {
			delete(cache.bindings, key)
		}
	}
	require.Equal(t, http.StatusBadRequest, send(continuation))
	require.Equal(t, []int64{901, 901, 901}, upstream.calledAccounts())
}
