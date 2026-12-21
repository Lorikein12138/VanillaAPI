//go:build unit && postgres

package repository

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type ticketCountingReader struct {
	io.Reader
	bytesRead int
}

func (r *ticketCountingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytesRead += n
	return n, err
}

func TestPostgresTicketHTTPIsolationAndPermissions(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	h := handler.NewTicketHandler(service.NewTicketService(repo), nil)
	r := gin.New()
	actor := ticketOwner
	var principal *adminaccess.Principal
	auth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: actor.UserID})
		if principal != nil {
			if !adminaccess.RouteAllowed(principal.Policy, c.Request.Method, c.FullPath()) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		}
		c.Next()
	}
	h.Register(r.Group("/api/v1", auth), false)
	h.Register(r.Group("/api/v1/admin", auth), true)
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, request)
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) domain.TicketDetail {
		var response struct {
			Data domain.TicketDetail `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
		return response.Data
	}

	d := decode(call("POST", "/tickets", `{"category_id":1,"subject":"HTTP test","body":"original","references":[{"type":"order","id":"1"}]}`, 200))
	path := fmt.Sprintf("/tickets/%d", d.ID)
	actor = ticketOther
	call("GET", path, "", 404)
	call("GET", "/tickets/references?type=order&user_id=1", "", 403)
	actor = ticketAdmin
	grant := func(permissions ...string) {
		principal = &adminaccess.Principal{KeyID: "fixture-scoped", KeyName: "Fixture", CreatorID: actor.UserID, Policy: adminaccess.Policy{GlobalPermissions: permissions}}
	}
	grant("tickets.reply")
	call("POST", "/admin"+path+"/messages", fmt.Sprintf(`{"version":%d,"visibility":"public","body":"cannot read"}`, d.Version), 403)
	grant("tickets.read", "tickets.reply")
	call("POST", "/admin"+path+"/messages", fmt.Sprintf(`{"version":%d,"visibility":"internal","body":"forbidden"}`, d.Version), 403)
	grant("tickets.read", "tickets.note")
	var deniedBody bytes.Buffer
	deniedForm := multipart.NewWriter(&deniedBody)
	require.NoError(t, deniedForm.WriteField("payload", fmt.Sprintf(`{"version":%d,"visibility":"internal","body":"denied"}`, d.Version)))
	deniedFile, err := deniedForm.CreateFormFile("files", "denied.txt")
	require.NoError(t, err)
	_, err = deniedFile.Write(bytes.Repeat([]byte("x"), 2<<20))
	require.NoError(t, err)
	require.NoError(t, deniedForm.Close())
	counting := &ticketCountingReader{Reader: &deniedBody}
	deniedReq := httptest.NewRequest("POST", "/api/v1/admin"+path+"/messages", counting)
	deniedReq.Header.Set("Content-Type", deniedForm.FormDataContentType())
	deniedRec := httptest.NewRecorder()
	r.ServeHTTP(deniedRec, deniedReq)
	require.Equal(t, 403, deniedRec.Code)
	require.Less(t, counting.bytesRead, 64<<10)
	grant("tickets.read", "tickets.note", "tickets.attachments.write")
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("payload", fmt.Sprintf(`{"version":%d,"visibility":"internal","body":"hidden-body"}`, d.Version)))
	file, err := form.CreateFormFile("files", "secret.txt")
	require.NoError(t, err)
	_, err = file.Write([]byte("private document"))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := httptest.NewRequest("POST", "/api/v1/admin"+path+"/messages", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	adminDetail := decode(rec)
	require.Len(t, adminDetail.Messages, 2)
	attachmentPath := fmt.Sprintf("%s/attachments/%d", path, adminDetail.Messages[1].Attachments[0].ID)
	grant("tickets.read")
	call("GET", "/admin"+attachmentPath, "", 403)
	grant("tickets.attachments.read")
	data := call("GET", "/admin"+attachmentPath, "", 200)
	require.Equal(t, "private document", data.Body.String())
	require.Equal(t, "private, no-store", data.Header().Get("Cache-Control"))
	require.Contains(t, data.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", data.Header().Get("X-Content-Type-Options"))
	principal = nil
	actor = ticketOwner
	user := call("GET", path, "", 200)
	require.NotContains(t, user.Body.String(), "hidden-body")
	require.NotContains(t, user.Body.String(), "secret.txt")
	require.Equal(t, d.Version, decode(user).Version)
	call("GET", attachmentPath, "", 404)
	call("POST", path+"/close", `{"version":1,"reason":"done","assignee_id":null}`, 403)
	actor = ticketAdmin
	config := domain.DefaultTicketConfig()
	encoded, err := json.Marshal(config)
	require.NoError(t, err)
	call("PUT", "/admin/tickets/settings", string(encoded), 200)
	actor = ticketOwner
	call("GET", path, "", 403)
	actor = ticketAdmin
	call("GET", "/admin"+path, "", 200)
	var eventCount int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM support_ticket_events WHERE ticket_id=$1", d.ID).Scan(&eventCount))
	require.Greater(t, eventCount, 0)
}

func TestPostgresTicketHTTPMultipartLimits(t *testing.T) {
	_, repo := setupTicketPostgres(t)
	h := handler.NewTicketHandler(service.NewTicketService(repo), nil)
	router := gin.New()
	h.Register(router.Group("/api/v1", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: ticketOwner.UserID})
		c.Next()
	}), false)
	config := domain.DefaultTicketConfig()
	config.Enabled = true
	config.MaxAttachmentMiB = 1
	config.MaxAttachmentsPerMessage = 1
	_, err := repo.SaveConfig(t.Context(), ticketAdmin, config)
	require.NoError(t, err)
	var observedBytes int
	call := func(payload string, sizes ...int) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		require.NoError(t, form.WriteField("payload", payload))
		for _, size := range sizes {
			file, err := form.CreateFormFile("files", "test.txt")
			require.NoError(t, err)
			_, err = file.Write(bytes.Repeat([]byte("x"), size))
			require.NoError(t, err)
		}
		require.NoError(t, form.Close())
		counting := &ticketCountingReader{Reader: &body}
		req := httptest.NewRequest("POST", "/api/v1/tickets", counting)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		observedBytes = counting.bytesRead
		return rec
	}
	payload := `{"category_id":1,"subject":"Limits","body":"message"}`
	require.Equal(t, 400, call(payload+strings.Repeat(" ", 65<<10)).Code)
	require.NotEqual(t, 200, call(payload, 2<<20).Code)
	require.Less(t, observedBytes, (1<<20)+(64<<10))
	require.NotEqual(t, 200, call(payload, 1, 1).Code)
	config.Enabled = false
	_, err = repo.SaveConfig(t.Context(), ticketAdmin, config)
	require.NoError(t, err)
	require.Equal(t, 403, call(payload+strings.Repeat(" ", 65<<10)).Code)
	require.Zero(t, observedBytes)
}

func TestPostgresTicketHTTPFinalCloseStatistics(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	router := gin.New()
	h := handler.NewTicketHandler(service.NewTicketService(repo), nil)
	h.Register(router.Group("/api/v1/admin", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: ticketAdmin.UserID})
		c.Next()
	}), true)
	stats := func() map[string]*float64 {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/tickets/statistics?days=7", nil))
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var result struct {
			Data map[string]*float64 `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Contains(t, result.Data, "final_close_seconds")
		return result.Data
	}
	empty := stats()
	require.Nil(t, empty["resolution_seconds"])
	require.Nil(t, empty["final_close_seconds"])

	d := createTestTicket(t, repo)
	_, err := db.Exec("UPDATE support_tickets SET created_at=now()-interval '3 days' WHERE id=$1", d.ID)
	require.NoError(t, err)
	d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "First resolution", Visibility: "public", Status: "resolved"})
	require.NoError(t, err)
	_, err = db.Exec("UPDATE support_tickets SET first_resolved_at=created_at+interval '1 day',resolved_at=created_at+interval '1 day' WHERE id=$1", d.ID)
	require.NoError(t, err)
	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, Status: "closed", Reason: "Confirmed"})
	require.NoError(t, err)
	_, err = db.Exec("UPDATE support_tickets SET closed_at=created_at+interval '2 days' WHERE id=$1", d.ID)
	require.NoError(t, err)
	closed := stats()
	require.Equal(t, 86400.0, *closed["resolution_seconds"])
	require.Equal(t, 172800.0, *closed["final_close_seconds"])

	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, Status: "pending", Reason: "Reopened"})
	require.NoError(t, err)
	reopened := stats()
	require.Equal(t, 86400.0, *reopened["resolution_seconds"])
	require.Nil(t, reopened["final_close_seconds"])
	require.Equal(t, 1.0, *reopened["reopen_rate"])

	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, Status: "closed", Reason: "Closed again"})
	require.NoError(t, err)
	var lastClose float64
	require.NoError(t, db.QueryRow("SELECT extract(epoch FROM closed_at-created_at) FROM support_tickets WHERE id=$1", d.ID).Scan(&lastClose))
	require.Greater(t, lastClose, 172800.0)

	other := createTestTicket(t, repo)
	_, err = db.Exec("UPDATE support_tickets SET created_at=now()-interval '2 days' WHERE id=$1", other.ID)
	require.NoError(t, err)
	other, err = repo.Reply(ctx, ticketAdmin, other.ID, domain.TicketReply{Version: other.Version, Body: "Resolution awaiting closure", Visibility: "public", Status: "resolved"})
	require.NoError(t, err)
	_, err = db.Exec("UPDATE support_tickets SET first_resolved_at=created_at+interval '12 hours',resolved_at=created_at+interval '12 hours' WHERE id=$1", other.ID)
	require.NoError(t, err)
	current := stats()
	require.Equal(t, 64800.0, *current["resolution_seconds"])
	require.InDelta(t, lastClose, *current["final_close_seconds"], 0.001)

	direct := createTestTicket(t, repo)
	direct, err = repo.Update(ctx, ticketAdmin, direct.ID, domain.TicketUpdate{Version: direct.Version, Status: "closed", Reason: "Direct closure"})
	require.NoError(t, err)
	var directClose float64
	require.NoError(t, db.QueryRow("SELECT extract(epoch FROM closed_at-created_at) FROM support_tickets WHERE id=$1", direct.ID).Scan(&directClose))
	final := stats()
	require.Equal(t, 3.0, *final["total"])
	require.Equal(t, 64800.0, *final["resolution_seconds"], "direct closure has no initial resolution")
	require.InDelta(t, (lastClose+directClose)/2, *final["final_close_seconds"], 0.001)
}
