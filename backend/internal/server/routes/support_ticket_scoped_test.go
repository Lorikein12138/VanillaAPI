//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type ticketRouteRepo struct {
	service.TicketRepository
	calls int
	actor domain.TicketActor
}

func (r *ticketRouteRepo) Config(context.Context) (domain.TicketConfig, error) {
	return domain.DefaultTicketConfig(), nil
}

func (r *ticketRouteRepo) Reply(_ context.Context, actor domain.TicketActor, id int64, in domain.TicketReply) (domain.TicketDetail, error) {
	r.calls++
	r.actor = actor
	return domain.TicketDetail{TicketSummary: domain.TicketSummary{ID: id, Number: "TK-fixture", Status: "pending"}}, nil
}

func TestTicketScopedKeyRoutePermissionsAndAudit(t *testing.T) {
	for _, tc := range []struct {
		permissions []string
		visibility  string
		want        int
	}{
		{[]string{"users.read"}, "public", 403},
		{[]string{"tickets.reply"}, "public", 403},
		{[]string{"tickets.read", "tickets.reply"}, "internal", 403},
		{[]string{"tickets.read", "tickets.note"}, "public", 403},
		{[]string{"tickets.read", "tickets.note"}, "internal", 200},
		{[]string{"tickets.read", "tickets.reply"}, "public", 200},
	} {
		repo := &ticketRouteRepo{}
		settingsRepo := &narrowRouteSettingsRepo{channelMonitorRouteSettingRepoStub{values: map[string]string{service.SettingKeyAdminAPIKey: "fixture-current-secret"}}}
		settings := service.NewSettingService(settingsRepo, &config.Config{})
		settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
		key, item, err := settings.CreateScopedAdminKey(t.Context(), service.ScopedAdminKeyInput{Name: "Ticket test", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: tc.permissions}}, 9)
		require.NoError(t, err)
		auditRepo := &narrowRouteAuditRepo{}
		audit := service.NewAuditLogService(auditRepo, nil)
		audit.Start()
		r := gin.New()
		h := handler.NewTicketHandler(service.NewTicketService(repo), settings)
		g := r.Group("/api/v1/admin", gin.HandlerFunc(middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, audit)), gin.HandlerFunc(middleware.NewAuditLogMiddleware(audit)))
		h.Register(g, true)
		req := httptest.NewRequest("POST", "/api/v1/admin/tickets/3/messages", strings.NewReader(`{"version":1,"visibility":"`+tc.visibility+`","body":"secret-ticket-canary"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", key)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		audit.Stop()
		require.Equal(t, tc.want, rec.Code, rec.Body.String())
		require.Len(t, auditRepo.logs, 1)
		entry := auditRepo.logs[0]
		raw, err := json.Marshal(entry)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "secret-ticket-canary")
		require.NotContains(t, string(raw), key)
		require.Equal(t, item.ID, entry.Extra["admin_key_id"])
		require.Equal(t, tc.want, entry.StatusCode)
		if tc.want == 200 {
			require.Equal(t, 1, repo.calls)
			require.Equal(t, item.ID, repo.actor.KeyID)
			require.Equal(t, int64(9), repo.actor.UserID)
			require.Equal(t, "TK-fixture", entry.Extra["ticket_number"])
		} else {
			require.Zero(t, repo.calls)
		}
	}
}
