//go:build unit

package admin

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedSuspensionAdmin struct {
	scopedBulkAccountService
	account *service.Account
}

func (s *scopedSuspensionAdmin) GetAccount(context.Context, int64) (*service.Account, error) {
	return s.account, nil
}

func TestScopedSuspensionReadChecksGroupAndRedactsReason(t *testing.T) {
	until := time.Now().Add(time.Hour)
	a := &service.Account{ID: 42, Platform: "openai", Type: "oauth", GroupIDs: []int64{11}, TempUnschedulableUntil: &until, TempUnschedulableReason: `{"error_message":"PRIVATE_REASON","matched_keyword":"PRIVATE_KEYWORD","scope":"account","status_code":429}`}
	h := &AccountHandler{adminService: &scopedSuspensionAdmin{account: a}, rateLimitService: service.NewRateLimitService(&clearTempSuspensionRepo{account: a}, nil, &config.Config{}, nil, nil)}
	for _, tc := range []struct {
		permission string
		group      int64
		platform   string
		want       int
	}{
		{"accounts.suspension.read", 11, "openai", 200},
		{"accounts.suspension.read", 12, "openai", 404},
		{"accounts.suspension.read", 11, "anthropic", 404},
		{"accounts.read", 11, "openai", 404},
	} {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{tc.permission}, GroupIDs: []int64{tc.group}, Platforms: []string{tc.platform}, AccountTypes: []string{"oauth"}}}}}))
		})
		r.Use(h.ScopedAdminKeyAccounts)
		r.GET("/api/v1/admin/accounts/:id/temp-unschedulable", func(c *gin.Context) { t.Fatal("unrestricted handler reached") })
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/accounts/42/temp-unschedulable", nil))
		require.Equal(t, tc.want, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "PRIVATE_")
		if tc.want == 200 {
			require.Contains(t, rec.Body.String(), `"active":true`)
		}
	}
}
