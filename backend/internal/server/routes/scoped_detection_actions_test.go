//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestScopedDetectionActionExplicitGrants(t *testing.T) {
	settingsRepo := detectionRouteSettings{}
	settings := service.NewSettingService(settingsRepo, &config.Config{})
	settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
	users := service.NewUserService(&scopedRouteUsers{}, nil, nil, nil)
	router := gin.New()
	admin := router.Group("/api/v1/admin", gin.HandlerFunc(middleware.NewAdminAuthMiddleware(nil, users, settings, nil)))
	registerChannelDetectionActions(admin.Group("/channel-detection"), service.NewChannelDetection(settingsRepo, nil, nil, nil))
	for _, tc := range []struct {
		permission, method, path string
		status                   int
	}{
		{"detection.results.read", "GET", "/results", 404},
		{"detection.trigger", "POST", "/groups/1/trigger", 409},
		{"detection.vision.test", "POST", "/vision/test", 400},
		{"detection.confirm", "POST", "/groups/1/samples/2cfb25be-f231-412a-a1d6-7aa1df2b2be1/confirm", 400},
	} {
		for _, allow := range []bool{false, true} {
			t.Run(tc.permission+map[bool]string{true: "/allowed", false: "/denied"}[allow], func(t *testing.T) {
				p := adminaccess.Policy{GlobalPermissions: []string{"detection.config.read"}}
				want := 403
				if allow {
					p.GlobalPermissions = []string{tc.permission}
					want = tc.status
				}
				key, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{Name: "detection test", Enabled: true, Policy: p}, 9)
				require.NoError(t, err)
				req := httptest.NewRequest(tc.method, "/api/v1/admin/channel-detection"+tc.path, strings.NewReader(`{"invalid":true}`))
				req.Header.Set("x-api-key", key)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				require.Equal(t, want, rec.Code, rec.Body.String())
			})
		}
	}
}
