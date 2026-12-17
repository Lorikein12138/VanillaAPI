//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type displayPlatformRouteGroups struct{ service.AdminGroupRepository }

func (displayPlatformRouteGroups) Create(context.Context, *service.Group) error { return nil }
func (displayPlatformRouteGroups) Update(context.Context, *service.Group) error { return nil }
func (displayPlatformRouteGroups) GetByID(context.Context, int64) (*service.Group, error) {
	return &service.Group{ID: 1, Name: "test", Platform: service.PlatformOpenAI, DisplayCategory: "custom:Cloud", RateMultiplier: 1}, nil
}

func (displayPlatformRouteGroups) ListDisplayPlatformIcons(context.Context, []service.DisplayPlatformIconRef) (map[string]string, error) {
	return map[string]string{"custom:cloud": "fixture"}, nil
}

func TestGroupDisplayPlatformIconRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := service.NewAdminService(nil, nil, displayPlatformRouteGroups{}, &adaptiveScoreRouteAccounts{t: t}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	registerGroupRoutes(r.Group("/api/v1/admin"), &handler.Handlers{
		Admin: &handler.AdminHandlers{Group: adminhandler.NewGroupHandlerWithConfig(svc, nil, nil, nil)},
	}, nil)
	for _, tt := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "", `{"name":"test","rate_multiplier":1,"display_category":"custom:Cloud","display_platform_icon":"https://fixture.test"}`, 400},
		{"PUT", "/1", `{"display_platform_icon":"data:image/png;base64,AAAA"}`, 400},
		{"GET", "/display-platform-icons", "", 200},
	} {
		t.Run(tt.method, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/api/v1/admin/groups"+tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			require.Equal(t, tt.status, rec.Code)
			if tt.method == "GET" {
				require.Contains(t, rec.Body.String(), `"data":{"custom:cloud":"fixture"}`)
			}
		})
	}
}
