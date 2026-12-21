//go:build unit

package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type narrowAdminGroupStub struct {
	service.AdminService
	group  *service.Group
	writes int
}

func (r *narrowAdminGroupStub) GetGroup(context.Context, int64) (*service.Group, error) {
	return r.group, nil
}
func (r *narrowAdminGroupStub) UpdateGroupNarrow(context.Context, int64, service.GroupNarrowPatch) (*service.Group, error) {
	r.writes++
	return r.group, nil
}

func TestNarrowGroupReadScopeAndWritePayload(t *testing.T) {
	stub := &narrowAdminGroupStub{group: &service.Group{ID: 7, Platform: "openai", DisplayCategory: "custom:test", Description: "PRIVATE_DESCRIPTION", RateMultiplier: 99}}
	h := NewGroupHandler(stub, nil, nil)
	for _, test := range []struct {
		permission, platform string
		group                int64
		want                 int
	}{
		{"groups.presentation.read", "openai", 7, 200}, {"groups.presentation.read", "openai", 9, 404}, {"groups.presentation.read", "anthropic", 7, 404}, {"groups.models.read", "openai", 7, 404},
	} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{test.permission}, GroupIDs: []int64{test.group}, Platforms: []string{test.platform}}}}}))
		})
		router.GET("/groups/:id/presentation", h.ReadNarrowGroup("presentation"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/groups/7/presentation", nil))
		require.Equal(t, test.want, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "PRIVATE_DESCRIPTION")
		require.NotContains(t, w.Body.String(), "rate_multiplier")
	}
	router := gin.New()
	router.PUT("/groups/:id/presentation", h.WriteNarrowGroup("presentation"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("PUT", "/groups/7/presentation", strings.NewReader(`{"display_category":"custom:demo","rate_multiplier":1}`)))
	require.Equal(t, 400, w.Code, w.Body.String())
	require.Zero(t, stub.writes)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("PUT", "/groups/7/presentation", strings.NewReader(`{"display_category":"custom:demo"}`)))
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, 1, stub.writes)
}
