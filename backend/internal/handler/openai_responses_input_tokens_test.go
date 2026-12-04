package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type refusalCountAccountRepo struct {
	codexModelsFailoverAccountRepo
}

func (r refusalCountAccountRepo) ListSchedulableByGroupIDAndPlatforms(_ context.Context, _ int64, _ []string) ([]service.Account, error) {
	return r.accounts, nil
}

func TestTokenCountHandlersReturnLocalRefusalCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	rules := upstreamrefusal.NewService(redisClient)
	t.Cleanup(func() { require.NoError(t, rules.Close()) })
	const user, account, group int64 = 7, 8, 9
	ctx := context.WithValue(upstreamrefusal.WithService(context.Background(), rules), ctxkey.UserID, user)
	settings := upstreamrefusal.DefaultConfig()
	settings.Mode = upstreamrefusal.ModeEnforce
	_, err := rules.SaveConfig(ctx, settings)
	require.NoError(t, err)
	sent := httptest.NewRequest(http.MethodPost, "https://upstream.test/v1/messages", nil)
	rules.Observe(ctx, &http.Response{StatusCode: http.StatusOK}, sent, user, account, group).
		JSON([]byte(`{"stop_reason":"refusal","stop_details":{"type":"refusal"}}`))

	cfg := &config.Config{RunMode: config.RunModeSimple}
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	for _, test := range []struct {
		name, path, model, platform string
	}{
		{"gateway messages count", "/v1/messages/count_tokens", "claude-sonnet-4-6", service.PlatformAnthropic},
		{"openai messages count", "/v1/messages/count_tokens", "gpt-5.1", service.PlatformOpenAI},
		{"openai responses input tokens", "/v1/responses/input_tokens", "gpt-5.1", service.PlatformOpenAI},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := refusalCountAccountRepo{codexModelsFailoverAccountRepo{accounts: []service.Account{{
				ID: account, Platform: test.platform, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
				Schedulable: true, Concurrency: 1, GroupIDs: []int64{group},
			}}}}
			targetGroup := &service.Group{ID: group, Platform: test.platform, Status: service.StatusActive, Hydrated: true, AllowMessagesDispatch: true}
			targetUser := &service.User{ID: user, Status: service.StatusActive}
			key := &service.APIKey{ID: 10, User: targetUser, Group: targetGroup, GroupID: &targetGroup.ID}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Set(string(middleware2.ContextKeyAPIKey), key)
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: user, Concurrency: 1})
			c.Request = httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(
				`{"model":"`+test.model+`","messages":[{"role":"user","content":"test"}],"input":"test"}`),
			).WithContext(context.WithValue(ctx, ctxkey.Group, targetGroup))
			if test.platform == service.PlatformAnthropic {
				h := newGatewayModelsHandlerForTest(repo)
				h.cfg, h.billingCacheService = cfg, billing
				h.CountTokens(c)
			} else {
				svc := service.NewOpenAIGatewayService(
					repo, nil, nil, nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil,
					nil, nil, nil, nil, nil, nil, nil, nil, nil,
				)
				h := &OpenAIGatewayHandler{
					gatewayService: svc, cfg: cfg, billingCacheService: billing, apiKeyService: &service.APIKeyService{},
					concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(&helperConcurrencyCacheStub{}), "", 0),
				}
				if strings.HasSuffix(test.path, "input_tokens") {
					h.ResponsesInputTokens(c)
				} else {
					h.CountTokens(c)
				}
			}
			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			require.NotEmpty(t, rec.Header().Get("Retry-After"))
			require.Contains(t, rec.Body.String(), "permission_error")
		})
	}
}

func TestResponsesInputTokensIsClassifiedAsTokenCountRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses/input_tokens", nil)

	require.True(t, isCountTokensRequest(c))
	require.True(t, isTokenCountRequestPath("/responses/input_tokens"))
	require.False(t, isTokenCountRequestPath("/v1/responses"))
}
