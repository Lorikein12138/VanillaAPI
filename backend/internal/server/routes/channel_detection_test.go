package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type detectionRouteSettings struct {
	service.SettingRepository
	values map[string]string
}

func (d detectionRouteSettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = d.values[key]
	}
	return values, nil
}

func (d detectionRouteSettings) GetValue(_ context.Context, key string) (string, error) {
	if key == service.SettingKeyAdminAPIKey {
		return "fixture-only-admin-key", nil
	}
	return `{"enabled":true,"public_ip_rpm":2}`, nil
}

type detectionRouteUsers struct {
	service.UserRepository
	users map[int64]*service.User
}

func (r detectionRouteUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	return r.users[id], nil
}

func (r detectionRouteUsers) GetFirstAdmin(context.Context) (*service.User, error) {
	return r.users[1], nil
}

func (r detectionRouteUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

func (r detectionRouteUsers) UpdateUserLastActiveAt(context.Context, int64, time.Time) error {
	return nil
}

func TestChannelDetectionActionsRequireAdminSession(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{JWT: config.JWTConfig{Secret: "fixture-only-jwt-secret", ExpireHour: 1}}
	auth := service.NewAuthService(nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	users := detectionRouteUsers{users: map[int64]*service.User{
		1: {ID: 1, Status: service.StatusActive, Role: service.RoleAdmin},
		2: {ID: 2, Status: service.StatusActive, Role: service.RoleUser},
	}}
	adminToken, err := auth.GenerateToken(ctx, users.users[1])
	require.NoError(t, err)
	userToken, err := auth.GenerateToken(ctx, users.users[2])
	require.NoError(t, err)
	repo := detectionRouteSettings{}
	settings := service.NewSettingService(repo, cfg)
	router := gin.New()
	admin := router.Group("/api/v1/admin", gin.HandlerFunc(middleware.NewAdminAuthMiddleware(auth, service.NewUserService(users, nil, nil, nil), settings, nil)))
	registerChannelDetectionActions(admin.Group("/channel-detection", detectionNoStore), service.NewChannelDetection(repo, nil, nil, nil))

	for _, endpoint := range []struct {
		method      string
		path        string
		body        string
		adminStatus int
	}{
		{http.MethodGet, "/results", "", http.StatusNotFound},
		{http.MethodPost, "/groups/1/trigger", "", http.StatusConflict},
		{http.MethodPost, "/vision/test", "", http.StatusBadRequest},
		{http.MethodPost, "/groups/1/samples/2cfb25be-f231-412a-a1d6-7aa1df2b2be1/confirm", "", http.StatusBadRequest},
		{http.MethodPost, "/groups/1/samples/2cfb25be-f231-412a-a1d6-7aa1df2b2be1/mark-obvious", `{"model":"fixture-model"}`, http.StatusConflict},
	} {
		for _, principal := range []struct {
			name   string
			bearer string
			apiKey string
			status int
		}{
			{name: "administrator", bearer: adminToken, status: endpoint.adminStatus},
			{name: "ordinary user", bearer: userToken, status: http.StatusForbidden},
			{name: "visitor", status: http.StatusUnauthorized},
			{name: "administrator key", bearer: adminToken, apiKey: "fixture-only-admin-key", status: http.StatusForbidden},
		} {
			t.Run(endpoint.path+"/"+principal.name, func(t *testing.T) {
				body := endpoint.body
				if body == "" {
					body = `{"scope_version":"` + strings.Repeat("0", 64) + `","account_id":1}`
				}
				request := httptest.NewRequest(endpoint.method, "/api/v1/admin/channel-detection"+endpoint.path, strings.NewReader(body))
				if principal.bearer != "" {
					request.Header.Set("Authorization", "Bearer "+principal.bearer)
				}
				if principal.apiKey != "" {
					request.Header.Set("x-api-key", principal.apiKey)
				}
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)
				require.Equal(t, principal.status, recorder.Code, recorder.Body.String())
				if principal.name == "administrator" || principal.apiKey != "" {
					require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
				}
			})
		}
	}
}

func TestChannelDetectionAnonymousRoutesNoStoreAndRateLimit(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	repo := detectionRouteSettings{}
	settings := service.NewSettingService(repo, &config.Config{})
	detection := service.NewChannelDetection(repo, nil, nil, nil)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	v1 := router.Group("/api/v1")
	admin := v1.Group("/admin", func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	RegisterChannelDetectionRoutes(v1, admin, detection, middleware.NewJWTAuthMiddleware(nil, nil, nil, nil), middleware.NewPanelRateLimiter(rdb, settings))

	request := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
		r.RemoteAddr = "203.0.113.42:10000"
		router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w
	}
	status := request("/channel-detection/status", http.StatusOK)
	require.Contains(t, status.Body.String(), `"enabled":false`)
	require.Equal(t, "no-store", status.Header().Get("Cache-Control"))
	off := request("/channel-detection", http.StatusNotFound)
	require.Equal(t, "no-store", off.Header().Get("Cache-Control"))
	limited := request("/channel-detection", http.StatusTooManyRequests)
	require.Equal(t, "no-store", limited.Header().Get("Cache-Control"))
	request("/admin/channel-detection", http.StatusUnauthorized)
}

func TestChannelDetectionAdminScheduleConfig(t *testing.T) {
	repo := detectionRouteSettings{values: map[string]string{
		service.SettingKeyChannelDetectionFeature: "on",
		service.SettingKeyChannelDetectionConfig:  `{"enabled":false,"interval_minutes":60,"groups":[]}`,
	}}
	router := gin.New()
	v1 := router.Group("/api/v1")
	RegisterChannelDetectionRoutes(v1, v1.Group("/admin"), service.NewChannelDetection(repo, nil, nil, nil), middleware.NewJWTAuthMiddleware(nil, nil, nil, nil), nil)
	request := func(method, body string, status int) string {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(method, "/api/v1/admin/channel-detection", strings.NewReader(body)))
		require.Equal(t, status, recorder.Code, recorder.Body.String())
		return recorder.Body.String()
	}
	body := request(http.MethodGet, "", http.StatusOK)
	require.Contains(t, body, `"suspend_minutes":1440`)
	require.Contains(t, body, `"auto_confirm_missing_svg":false`)
	require.Contains(t, body, `"suspension_enabled":false`)
	require.Contains(t, body, `"daily_anchor_time":""`)
	require.Contains(t, body, `"public_manual_enabled":false`)
	require.Contains(t, body, `"public_manual_cooldown_enabled":false`)
	require.Contains(t, body, `"public_manual_cooldown_minutes":60`)
	require.NotContains(t, body, "concurrent_groups")
	base := `{"enabled":false,"interval_minutes":60,"groups":[]`
	request(http.MethodPut, base+"}", http.StatusOK)
	body = request(http.MethodPut, base+`,"vision_reviewer":{"base_url":"https://127.0.0.1","model":"vision","api_key":"fixture-sensitive-key"}}`, http.StatusBadRequest)
	require.Contains(t, body, "CHANNEL_DETECTION_VISION_INVALID_URL")
	require.NotContains(t, body, "fixture-sensitive-key")
	for _, value := range []string{"0", "-1", "11", "1.5", `"3"`, "null"} {
		request(http.MethodPut, base+`,"concurrent_groups":`+value+"}", http.StatusOK)
	}
	for _, field := range []string{`"suspend_minutes":0`, `"suspend_minutes":10081`, `"suspend_minutes":1.5`, `"suspend_minutes":"30"`, `"daily_anchor_time":"8:00"`, `"daily_anchor_time":"24:00"`, `"daily_anchor_time":"07:60"`, `"auto_confirm_missing_svg":"true"`, `"suspension_enabled":"true"`,
		`"public_manual_enabled":"true"`, `"public_manual_cooldown_enabled":"true"`, `"public_manual_cooldown_minutes":0`, `"public_manual_cooldown_minutes":10081`, `"public_manual_cooldown_minutes":1.5`} {
		request(http.MethodPut, base+","+field+"}", http.StatusBadRequest)
	}
}

type detectionCardGroups struct{ service.AdminService }

func (detectionCardGroups) GetGroup(context.Context, int64) (*service.Group, error) {
	return &service.Group{ID: 1, Name: "Test", Status: service.StatusActive, ModelAllowlist: service.GroupModelAllowlist{Models: []string{"fixture-model"}}}, nil
}

func TestChannelDetectionPublicTriggerRequiresLoginAndOptIn(t *testing.T) {
	cfg := &config.Config{JWT: config.JWTConfig{Secret: "fixture-only-jwt-secret", ExpireHour: 1}}
	auth := service.NewAuthService(nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	users := detectionRouteUsers{users: map[int64]*service.User{
		1: {ID: 1, Status: service.StatusActive, Role: service.RoleAdmin},
		2: {ID: 2, Status: service.StatusActive, Role: service.RoleUser},
	}}
	adminToken, err := auth.GenerateToken(context.Background(), users.users[1])
	require.NoError(t, err)
	token, err := auth.GenerateToken(context.Background(), users.users[2])
	require.NoError(t, err)

	repo := detectionRouteSettings{values: map[string]string{
		service.SettingKeyChannelDetectionFeature: "on",
		service.SettingKeyChannelDetectionConfig:  `{"enabled":true,"interval_minutes":60,"groups":[]}`,
	}}
	router := gin.New()
	v1 := router.Group("/api/v1")
	admin := v1.Group("/admin", func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	jwtAuth := middleware.NewJWTAuthMiddleware(auth, service.NewUserService(users, nil, nil, nil), service.NewSettingService(repo, cfg), nil)
	repo.values[service.SettingKeyChannelDetectionConfig] = `{"enabled":true,"interval_minutes":60,"groups":[{"group_id":1,"model":"fixture-model"}]}`
	RegisterChannelDetectionRoutes(v1, admin, service.NewChannelDetection(repo, detectionCardGroups{}, nil, nil), jwtAuth, nil)
	for bearer, want := range map[string]int{"": http.StatusUnauthorized, token: http.StatusForbidden, adminToken: http.StatusOK} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/channel-detection/admin-cards", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		if want == http.StatusOK {
			require.Contains(t, rec.Body.String(), `"group_id":1`)
		}
	}

	for _, tc := range []struct {
		name       string
		id         string
		token      string
		wantStatus int
		wantReason string
	}{
		{name: "guest", id: "1", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", id: "1", token: "invalid-token", wantStatus: http.StatusUnauthorized},
		{name: "invalid group", id: "0", token: token, wantStatus: http.StatusBadRequest},
		{name: "administrator reaches admission", id: "1", token: adminToken, wantStatus: http.StatusConflict, wantReason: "CHANNEL_DETECTION_BUSY"},
		{name: "disabled", id: "1", token: token, wantStatus: http.StatusNotFound, wantReason: "CHANNEL_DETECTION_PUBLIC_MANUAL_DISABLED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/channel-detection/groups/"+tc.id+"/trigger", strings.NewReader(`{"role":"admin"}`))
			if tc.token != "" {
				request.Header.Set("Authorization", "Bearer "+tc.token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			require.Equal(t, tc.wantStatus, recorder.Code, recorder.Body.String())
			require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
			require.Contains(t, recorder.Body.String(), tc.wantReason)
		})
	}
}

func TestChannelDetectionDoesNotAuthenticatePublicOrUnmarkedRequests(t *testing.T) {
	public := gin.New()
	cfg := &config.Config{}
	auth := middleware.NewAPIKeyAuthMiddleware(nil, nil, cfg)
	private := RegisterGatewayRoutes(public, &handler.Handlers{}, auth, nil, nil, nil, nil, nil, cfg)
	for _, test := range []struct {
		handler http.Handler
		path    string
		status  int
	}{
		{public, "/v1/responses?internal=true&group_id=1", http.StatusUnauthorized},
		{private, "/v1/responses", http.StatusForbidden},
		{private, "/v1/responses/compact", http.StatusNotFound},
	} {
		request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{"model":"fixture","stream":false}`))
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Group-ID", "1")
		request.Header.Set("X-Channel-Detection", "true")
		request.Header.Set("User-Agent", "VanillaAPI-ChannelDetection/1")
		response := httptest.NewRecorder()
		test.handler.ServeHTTP(response, request)
		require.Equal(t, test.status, response.Code, response.Body.String())
	}
}
