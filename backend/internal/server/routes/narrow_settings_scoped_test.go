//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type narrowRouteSettingsRepo struct {
	channelMonitorRouteSettingRepoStub
}

func (s *narrowRouteSettingsRepo) SetMultiple(_ context.Context, updates map[string]string) error {
	for k, v := range updates {
		s.values[k] = v
	}
	return nil
}

type narrowRouteAuditRepo struct {
	service.AuditLogRepository
	logs []*service.AuditLog
}

func (s *narrowRouteAuditRepo) BatchInsert(_ context.Context, logs []*service.AuditLog) (int64, error) {
	s.logs = append(s.logs, logs...)
	return int64(len(logs)), nil
}

func TestNarrowSettingsRegisteredRoutesAndScopedAudit(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		grants                         []string
		path, body, setting, wantValue string
		status                         int
	}{
		{"write home", []string{"site.home.write"}, "/home-presentation", `{"custom_home_enabled":true}`, service.SettingKeyCustomHomeEnabled, "true", 200},
		{"deny old grant", []string{"groups.read"}, "/home-presentation", `{"custom_home_enabled":true}`, service.SettingKeyCustomHomeEnabled, "", 403},
		{"deny mixed body", []string{"site.home.write"}, "/home-presentation", `{"custom_home_enabled":true,"admin_api_key":"fixture-sensitive-canary"}`, service.SettingKeyCustomHomeEnabled, "", 400},
		{"deny broad settings", []string{"site.home.write"}, "", `{"custom_home_enabled":true}`, service.SettingKeyCustomHomeEnabled, "", 403},
		{"deny detection feature without policy", []string{"detection.feature.write", "detection.schedule.write"}, "/detection-feature", `{"enabled":true}`, service.SettingKeyChannelDetectionFeature, "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settingsRepo := &narrowRouteSettingsRepo{channelMonitorRouteSettingRepoStub{values: map[string]string{service.SettingKeyAdminAPIKey: "fixture-current-secret"}}}
			settings := service.NewSettingService(settingsRepo, &config.Config{})
			settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
			key, item, err := settings.CreateScopedAdminKey(t.Context(), service.ScopedAdminKeyInput{Name: "narrow setting test", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: tc.grants}}, 9)
			require.NoError(t, err)
			auditRepo := &narrowRouteAuditRepo{}
			audit := service.NewAuditLogService(auditRepo, nil)
			audit.Start()
			r := gin.New()
			admin := r.Group("/api/v1/admin", gin.HandlerFunc(middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, audit)))
			registerSettingsRoutes(admin, &handler.Handlers{Admin: &handler.AdminHandlers{Setting: adminhandler.NewSettingHandler(settings, nil, nil, nil, nil, nil, nil)}}, middleware.StepUpAuthMiddleware(func(c *gin.Context) { c.AbortWithStatus(403) }))
			req := httptest.NewRequest("PUT", "/api/v1/admin/settings"+tc.path, strings.NewReader(tc.body))
			req.Header.Set("x-api-key", key)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			audit.Stop()
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			require.Equal(t, tc.wantValue, settingsRepo.values[tc.setting])
			require.Equal(t, "fixture-current-secret", settingsRepo.values[service.SettingKeyAdminAPIKey])
			require.Len(t, auditRepo.logs, 1)
			entry := auditRepo.logs[0]
			require.Equal(t, item.ID, entry.Extra["admin_key_id"])
			require.Equal(t, tc.status, entry.StatusCode)
			raw, err := json.Marshal(entry)
			require.NoError(t, err)
			require.NotContains(t, string(raw), key)
			require.NotContains(t, string(raw), "fixture-sensitive-canary")
		})
	}
}
