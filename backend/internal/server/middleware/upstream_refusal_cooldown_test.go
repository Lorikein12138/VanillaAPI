//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestUpstreamRefusalSiteCooldownAuthAndRelease(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	rules := upstreamrefusal.NewService(client)
	t.Cleanup(func() { require.NoError(t, rules.Close()) })
	ctx := upstreamrefusal.WithService(context.Background(), rules)
	settings := upstreamrefusal.DefaultConfig()
	settings.Mode, settings.OverflowScope, settings.AllowedCount = upstreamrefusal.ModeEnforce, upstreamrefusal.ScopeSite, 0
	_, err := rules.SaveConfig(ctx, settings)
	require.NoError(t, err)

	user := &service.User{ID: 7, Status: service.StatusActive, Role: service.RoleUser, TokenVersion: 1}
	admin := &service.User{ID: 8, Status: service.StatusActive, Role: service.RoleAdmin, TokenVersion: 1}
	router, auth := newJWTTestEnv(map[int64]*service.User{7: user, 8: admin})
	token, err := auth.GenerateToken(context.Background(), user)
	require.NoError(t, err)
	adminToken, err := auth.GenerateToken(context.Background(), admin)
	require.NoError(t, err)
	sent := httptest.NewRequest(http.MethodPost, "https://example.test/v1/messages", nil)
	upstream := &http.Response{StatusCode: http.StatusOK}
	for _, account := range []*service.User{user, admin} {
		rules.Observe(ctx, upstream, sent, account.ID, 9, 11).JSON([]byte(`{"stop_reason":"refusal","stop_details":{"type":"refusal"}}`))
	}
	_, err = auth.GenerateToken(ctx, user)
	var limited *upstreamrefusal.Limited
	require.ErrorAs(t, err, &limited)
	_, err = auth.GenerateToken(ctx, admin)
	require.NoError(t, err)

	call := func(r http.Handler, url, authHeader, value string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, url, nil).WithContext(ctx)
		req.Header.Set(authHeader, value)
		response := httptest.NewRecorder()
		r.ServeHTTP(response, req)
		return response
	}
	blocked := call(router, "/protected", "Authorization", "Bearer "+token)
	require.Equal(t, http.StatusForbidden, blocked.Code)
	require.Equal(t, "86400", blocked.Header().Get("Retry-After"))
	require.Equal(t, http.StatusOK, call(router, "/protected", "Authorization", "Bearer "+adminToken).Code)

	group := &service.Group{ID: 11, Name: "group", Status: service.StatusActive, Platform: service.PlatformAnthropic, Hydrated: true}
	keyRepo := &stubApiKeyRepo{getByKey: func(_ context.Context, value string) (*service.APIKey, error) {
		account := user
		if value == "admin-test" {
			account = admin
		}
		return &service.APIKey{ID: 100, UserID: account.ID, Key: value, Status: service.StatusActive, User: account, Group: group, GroupID: &group.ID}, nil
	}}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	keys := service.NewAPIKeyService(keyRepo, nil, nil, nil, nil, nil, cfg)
	regular := newAuthTestRouter(keys, nil, cfg)
	for _, value := range []string{"user-test", "other-user-key", "admin-test"} {
		blocked = call(regular, "/v1/usage", "x-api-key", value)
		require.Equal(t, http.StatusForbidden, blocked.Code)
		require.Equal(t, "86400", blocked.Header().Get("Retry-After"))
	}

	google := gin.New()
	google.Use(APIKeyAuthWithSubscriptionGoogle(keys, nil, cfg))
	google.GET("/v1beta/models", func(c *gin.Context) { c.Status(http.StatusOK) })
	blocked = call(google, "/v1beta/models", "x-goog-api-key", "user-test")
	require.Equal(t, http.StatusForbidden, blocked.Code)
	require.Contains(t, blocked.Body.String(), "PERMISSION_DENIED")
	require.NoError(t, rules.Clear(ctx, "site:7:0"))
	require.Equal(t, http.StatusOK, call(regular, "/v1/usage", "x-api-key", "user-test").Code)
	require.Equal(t, http.StatusOK, call(google, "/v1beta/models", "x-goog-api-key", "user-test").Code)
	require.Equal(t, http.StatusOK, call(router, "/protected", "Authorization", "Bearer "+token).Code)
	require.Equal(t, service.StatusActive, user.Status)
}
