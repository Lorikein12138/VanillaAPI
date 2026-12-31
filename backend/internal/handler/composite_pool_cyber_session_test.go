//go:build unit

package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeCodeOnlyFallbackBlocksCyberSessionBeforeOpenAIDelegation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	primaryID, fallbackID, ordinaryID := int64(6110), int64(6111), int64(6112)
	primary := &service.Group{
		ID: primaryID, Platform: service.PlatformAnthropic, Status: service.StatusActive,
		Hydrated: true, ClaudeCodeOnly: true, FallbackGroupID: &fallbackID,
	}
	fallback := &service.Group{
		ID: fallbackID, Platform: service.PlatformComposite, Status: service.StatusActive,
		Hydrated: true, AllowMessagesDispatch: true,
	}
	ordinary := &service.Group{ID: ordinaryID, Platform: service.PlatformAnthropic, Status: service.StatusActive, Hydrated: true}
	groupRepo := &multiGroupStubRepo{byID: map[int64]*service.Group{primaryID: primary, fallbackID: fallback, ordinaryID: ordinary}}
	openAI := &service.Account{
		ID: 6121, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
		Schedulable: true, Concurrency: 2, Priority: 1, GroupIDs: []int64{fallbackID},
		Credentials: map[string]any{"api_key": "mock-openai", "base_url": "https://openai.example/v1",
			"model_mapping": map[string]any{"shared-model": "gpt-5.4", "gpt-5.4": "gpt-5.4"}},
	}
	anthropic := &service.Account{
		ID: 6122, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
		Schedulable: true, Concurrency: 2, Priority: 10, GroupIDs: []int64{fallbackID, ordinaryID},
		Credentials: map[string]any{"api_key": "mock-anthropic", "base_url": "https://anthropic.example",
			"model_mapping": map[string]any{"shared-model": "claude-sonnet-4-5"}},
	}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	settings := service.NewSettingService(&contentModerationHandlerSettingRepo{values: map[string]string{
		service.SettingKeyCyberSessionBlockEnabled: "true",
	}}, cfg)
	gatewayCache := testutil.NewRedisGatewayCache(t)
	blockStore := gatewayCache.(service.CyberSessionBlockStore)
	openAIUpstream := &compositePoolFakeUpstream{}
	anthropicUpstream := &compositePoolFakeUpstream{respond: func(compositePoolUpstreamCall, int) *http.Response {
		return anthropicMessagesOKResponse()
	}}
	snapshot := service.NewSchedulerSnapshotService(&platformScopedSchedulerCache{fakeSchedulerCache{accounts: []*service.Account{openAI, anthropic}}}, nil, nil, nil, nil)
	billing := service.NewBillingService(cfg, nil)
	billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	usageRepo := &compositePoolUsageLogRepo{}
	oaService := service.NewOpenAIGatewayService(
		nil, usageRepo, nil, nil, nil, nil, gatewayCache, cfg, nil, nil, billing, nil, billingCache, openAIUpstream,
		service.NewDeferredService(nil, nil, 0), nil, nil, nil, nil, nil, settings, nil,
	)
	oaHandler := &OpenAIGatewayHandler{gatewayService: oaService, opsService: service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)}

	for _, tc := range []struct {
		name     string
		path     string
		protocol string
		input    string
		stream   bool
		single   bool
		group    *service.Group
	}{
		{"Messages pool", "/v1/messages", "messages", `"max_tokens":32,"messages":[{"role":"user","content":"hi"}]`, false, false, primary},
		{"Messages single with heartbeat", "/v1/messages", "messages", `"max_tokens":32,"messages":[{"role":"user","content":"hi"}]`, true, true, primary},
		{"Chat single", "/v1/chat/completions", "chat", `"messages":[{"role":"user","content":"hi"}]`, false, true, primary},
		{"Chat pool with heartbeat", "/v1/chat/completions", "chat", `"messages":[{"role":"user","content":"hi"}]`, true, false, primary},
		{"Responses pool", "/v1/responses", "responses", `"input":"hi"`, false, false, primary},
		{"Responses single with heartbeat", "/v1/responses", "responses", `"input":"hi"`, true, true, primary},
		{"Ordinary Anthropic", "/v1/messages", "messages", `"max_tokens":32,"messages":[{"role":"user","content":"hi"}]`, false, false, ordinary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupOpsErrorLogTestQueue(t, 3)
			resolver := service.NewCompositeRouteResolver(nil)
			if tc.single {
				resolver = service.NewCompositeRouteResolver(&compositeWSRouteRepo{routes: []service.CompositeModelRoute{{
					ID: 1, GroupID: fallbackID, PublicModel: "shared-model", MatchType: service.CompositeRouteMatchExact,
					TargetPlatform: service.PlatformOpenAI, UpstreamModel: "gpt-5.4", Endpoint: service.CompositeRouteEndpointAny, Enabled: true,
				}}})
			}
			rec := httptest.NewRecorder()
			concurrencyCache := &concurrencyCacheMock{
				acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return !tc.stream || rec.Flushed, nil },
				acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
			}
			concurrency := service.NewConcurrencyService(concurrencyCache)
			gateway := service.NewGatewayService(
				nil, groupRepo, usageRepo, nil, nil, nil, nil, nil, cfg, snapshot, concurrency, billing, nil, nil, nil,
				anthropicUpstream, service.NewDeferredService(nil, nil, 0), nil, nil, nil, nil, nil, nil, nil, nil, resolver, nil, nil,
			)
			resolver.SetModelOwnershipResolver(func(context.Context, int64, string) (service.CompositeModelOwnership, error) {
				return service.CompositeModelOwnership{
					Matched: true, CandidatePlatforms: []string{service.PlatformAnthropic, service.PlatformOpenAI},
					RequiredClaimStrength: service.CompositeClaimExplicit,
				}, nil
			})
			h := &GatewayHandler{
				gatewayService: gateway, openAIGatewayService: oaService, openAIHandler: oaHandler, billingCacheService: billingCache,
				cfg: cfg, maxAccountSwitches: 3, concurrencyHelper: NewConcurrencyHelper(concurrency, SSEPingFormatClaude, 5*time.Millisecond),
			}
			c, _ := gin.CreateTestContext(rec)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			body := fmt.Sprintf(`{"model":"shared-model","stream":%t,"prompt_cache_key":%q,%s}`, tc.stream, tc.name, tc.input)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body)).
				WithContext(context.WithValue(ctx, ctxkey.Group, tc.group))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("User-Agent", "curl/8.0")
			apiKey := &service.APIKey{
				ID: 6113, UserID: 6114, GroupID: &tc.group.ID, Group: tc.group,
				User: &service.User{ID: 6114, Concurrency: 5, Balance: 1},
			}
			c.Set(string(middleware2.ContextKeyAPIKey), apiKey)
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: apiKey.UserID, Concurrency: 5})
			blockKey := service.CyberSessionExplicitBlockKey(apiKey.ID, c, []byte(body))
			require.NotEmpty(t, blockKey)
			require.NoError(t, blockStore.SetCyberSessionBlocked(ctx, service.CyberSessionBlock{APIKeyID: apiKey.ID, Keys: []string{blockKey}}, time.Minute))

			switch tc.protocol {
			case "messages":
				h.Messages(c)
			case "chat":
				h.ChatCompletions(c)
			case "responses":
				h.Responses(c)
			}

			require.Empty(t, openAIUpstream.snapshot())
			require.Zero(t, atomic.LoadInt32(&concurrencyCache.releaseAccountCalled), rec.Body.String())
			require.Equal(t, int32(1), atomic.LoadInt32(&concurrencyCache.releaseUserCalled))
			require.Empty(t, anthropicUpstream.snapshot())
			effectiveGroup, ok := c.Request.Context().Value(ctxkey.Group).(*service.Group)
			require.True(t, ok)
			require.Equal(t, tc.group.ID, effectiveGroup.ID)
			require.Equal(t, int64(1), OpsErrorLogQueueLength())
			job := <-opsErrorLogQueue
			require.Equal(t, &tc.group.ID, job.entry.GroupID)
			require.Equal(t, &apiKey.ID, job.entry.APIKeyID)
			require.Equal(t, "cyber_policy_session_blocked", job.entry.ErrorType)

			response := rec.Body.String()
			if !tc.stream {
				require.Equal(t, http.StatusForbidden, rec.Code, response)
				require.Equal(t, "permission_error", gjson.Get(response, "error.type").String())
				if tc.protocol == "messages" {
					require.Equal(t, "error", gjson.Get(response, "type").String())
				} else {
					require.Equal(t, "session_blocked_by_cyber_policy", gjson.Get(response, "error.code").String())
				}
				return
			}
			require.Equal(t, http.StatusOK, rec.Code, response)
			streamErr, ok := service.GetOpsStreamError(c)
			require.True(t, ok)
			require.Equal(t, http.StatusForbidden, streamErr.IntendedStatus)
			require.False(t, streamErr.CountTowardsSLA)
			ping, wrongPing := SSEPingFormatComment, SSEPingFormatClaude
			if tc.protocol == "messages" {
				ping, wrongPing = SSEPingFormatClaude, SSEPingFormatComment
			}
			require.Contains(t, response, string(ping))
			require.NotContains(t, response, string(wrongPing))
			require.Equal(t, 1, strings.Count(response, cyberSessionBlockedClientMsg), response)
			if tc.protocol == "responses" {
				require.Equal(t, 1, strings.Count(response, "event: response.failed\n"), response)
				require.Contains(t, response, `"code":"permission_denied"`)
			} else {
				require.Equal(t, 1, strings.Count(response, "event: error\n"), response)
				if tc.protocol == "chat" {
					require.Contains(t, response, `"code":"session_blocked_by_cyber_policy"`)
				}
			}
			require.True(t, service.IsResponseCommitted(c))
			require.False(t, oaHandler.ensureForwardErrorResponse(c, true), "must not append a second terminal event")
		})
	}
}
