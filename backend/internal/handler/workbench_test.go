//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type wbHandlerSettings struct {
	service.SettingRepository
	enabled bool
}

func (s *wbHandlerSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	if s.enabled {
		return map[string]string{service.SettingKeyCreationWorkbenchEnabled: "true"}, nil
	}
	return map[string]string{}, nil
}

type wbHandlerRepo struct {
	service.WorkbenchRepository
	owner    int64
	id       string
	revision int64
	failPage bool
}

func (r *wbHandlerRepo) Submission(_ context.Context, uid int64, key string) (*service.WorkbenchJob, error) {
	if uid != r.owner || key != r.id {
		return nil, nil
	}
	return &service.WorkbenchJob{ID: r.id}, nil
}

func (r *wbHandlerRepo) File(_ context.Context, uid int64, id string) (service.WorkbenchFile, error) {
	if uid != r.owner || id != r.id {
		return service.WorkbenchFile{}, service.ErrWorkbenchMissing
	}
	return service.WorkbenchFile{WorkbenchAsset: service.WorkbenchAsset{ID: id, Name: "file.png", MIME: "image/png", Size: 5}, Content: []byte("12345")}, nil
}
func (r *wbHandlerRepo) HasContent(_ context.Context, uid int64) (bool, error) {
	return uid == r.owner, nil
}
func (r *wbHandlerRepo) SaveDraft(_ context.Context, uid int64, d service.WorkbenchDraft) (service.WorkbenchDraft, error) {
	if uid != r.owner {
		return service.WorkbenchDraft{}, service.ErrWorkbenchMissing
	}
	d.Revision++
	return d, nil
}
func (r *wbHandlerRepo) Conversations(_ context.Context, uid int64) ([]service.WorkbenchConversation, error) {
	if uid != r.owner {
		return []service.WorkbenchConversation{}, nil
	}
	return []service.WorkbenchConversation{{ID: r.id, Title: "private title", Revision: r.revision}}, nil
}
func (r *wbHandlerRepo) Conversation(ctx context.Context, uid int64, id string, before int64, limit int) (service.WorkbenchConversationPage, error) {
	list, _ := r.Conversations(ctx, uid)
	if len(list) == 0 || id != r.id {
		return service.WorkbenchConversationPage{}, service.ErrWorkbenchMissing
	}
	if r.failPage && before > 21 {
		return service.WorkbenchConversationPage{}, service.ErrWorkbenchMissing
	}
	end := list[0].Revision
	if before > 0 && before <= end {
		end = before - 1
	}
	p := service.WorkbenchConversationPage{Conversation: list[0], HasMore: end > int64(limit)}
	for n := max(1, end-int64(limit)+1); n <= end; n++ {
		j := service.WorkbenchJob{ConversationID: id, ConversationTurn: n, Input: service.WorkbenchCreate{Prompt: "question"}, Text: "reply", Model: "model"}
		if n == 1 {
			j.Input.Messages = []service.WorkbenchMessage{{Role: "user", Text: "earlier"}, {Role: "assistant", Text: "before"}}
		}
		p.Items = append(p.Items, j)
	}
	return p, nil
}
func (r *wbHandlerRepo) DeleteConversation(_ context.Context, uid int64, id string) error {
	if uid != r.owner || id != r.id {
		return service.ErrWorkbenchMissing
	}
	return nil
}
func (r *wbHandlerRepo) UpdateConversation(_ context.Context, uid int64, id string, change service.WorkbenchConversationChange) (service.WorkbenchConversation, error) {
	if uid != r.owner || id != r.id {
		return service.WorkbenchConversation{}, service.ErrWorkbenchMissing
	}
	result := service.WorkbenchConversation{ID: id}
	if change.Title != nil {
		result.Title = *change.Title
	}
	if change.Favorite != nil {
		result.Favorite = *change.Favorite
	}
	return result, nil
}
func TestWorkbenchRoutesPrivateAndStrict(t *testing.T) {
	settings := &wbHandlerSettings{}
	repo := &wbHandlerRepo{owner: 11, id: uuid.NewString(), revision: 23}
	cfg := &config.Config{}
	srv := service.NewWorkbenchService(repo, nil, nil, nil, service.NewSettingService(settings, cfg), cfg)
	h := NewWorkbenchHandler(srv)
	request := func(method, path, body string, uid int64) *httptest.ResponseRecorder {
		eng := gin.New()
		parent := eng.Group("/api/v1")
		parent.Use(func(c *gin.Context) {
			if uid > 0 {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid})
			}
			c.Next()
		})
		h.Register(parent)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/workbench/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Range", "bytes=1-3")
		eng.ServeHTTP(rr, req)
		return rr
	}
	require.Equal(t, 400, request(http.MethodGet, "submissions/bad", "", 11).Code)
	require.Contains(t, request(http.MethodGet, "submissions/"+repo.id, "", 11).Body.String(), repo.id)
	require.Contains(t, request(http.MethodGet, "submissions/"+repo.id, "", 12).Body.String(), `"job":null`)
	thread := "conversations/" + repo.id
	file := "assets/" + repo.id + "/content"
	for _, path := range []string{"catalog", "status", "jobs", "drafts", "assets", "conversations", thread, thread + "/export", file, "submissions/" + repo.id} {
		require.Equal(t, 401, request(http.MethodGet, path, "", 0).Code, path)
	}
	require.Equal(t, 404, request(http.MethodGet, file, "", 12).Code)
	require.Equal(t, 400, request(http.MethodGet, "assets/invalid/content", "", 11).Code)
	record := request(http.MethodGet, file, "", 11)
	require.Equal(t, http.StatusPartialContent, record.Code)
	require.Contains(t, record.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, "nosniff", record.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "234", record.Body.String())
	require.Contains(t, request(http.MethodGet, "status", "", 11).Body.String(), `"has_content":true`)
	require.Contains(t, request(http.MethodGet, "status", "", 12).Body.String(), `"has_content":false`)
	require.Equal(t, 403, request(http.MethodGet, "catalog", "", 11).Code)
	require.Equal(t, 403, request(http.MethodPost, "assets", "", 11).Code)
	require.Equal(t, 403, request(http.MethodPut, "drafts/text", `{"revision":0,"data":{}}`, 11).Code)
	require.Equal(t, 403, request(http.MethodPatch, thread, `{"title":"new"}`, 11).Code)
	require.Equal(t, 200, request(http.MethodDelete, thread, "", 11).Code)
	require.Equal(t, 404, request(http.MethodDelete, thread, "", 12).Code)
	require.NotContains(t, request(http.MethodGet, "conversations", "", 12).Body.String(), "private title")
	require.Contains(t, request(http.MethodGet, thread, "", 11).Body.String(), `"has_more":true`)
	for _, path := range []string{thread, thread + "/export"} {
		missing := request(http.MethodGet, path, "", 12)
		require.Equal(t, 404, missing.Code)
		require.Empty(t, missing.Header().Get("Content-Disposition"))
		require.NotContains(t, missing.Body.String(), "private title")
	}
	export := request(http.MethodGet, thread+"/export", "", 11)
	require.Equal(t, 200, export.Code)
	require.Equal(t, "text/plain; charset=utf-8", export.Header().Get("Content-Type"))
	require.Contains(t, export.Header().Get("Content-Disposition"), repo.id+".txt")
	require.Contains(t, export.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, 23, strings.Count(export.Body.String(), "question"))
	require.Equal(t, 23, strings.Count(export.Body.String(), "reply"))
	require.Equal(t, 1, strings.Count(export.Body.String(), "earlier"))
	for _, n := range []int64{1, 19, 20, 21, 39, 40, 41} {
		repo.revision = n
		txt := request(http.MethodGet, thread+"/export", "", 11)
		require.EqualValues(t, n, strings.Count(txt.Body.String(), "question"))
		require.EqualValues(t, n, strings.Count(txt.Body.String(), "reply"))
		require.Equal(t, strconv.Itoa(txt.Body.Len()), txt.Header().Get("Content-Length"))
	}
	repo.failPage = true
	incomplete := request(http.MethodGet, thread+"/export", "", 11)
	require.Equal(t, http.StatusNotFound, incomplete.Code)
	require.NotContains(t, incomplete.Body.String(), "private title")
	require.Empty(t, incomplete.Header().Get("Content-Disposition"))
	repo.failPage = false
	for _, query := range []string{"?page_size=0", "?page_size=51", "?before=0", "?before=-9", "?before=x"} {
		require.Equal(t, 400, request(http.MethodGet, thread+query, "", 11).Code)
	}
	settings.enabled = true
	for _, body := range []string{`{}`, `{"title":" "}`, `{"title":"x","favorite":true}`, `{"title":"` + strings.Repeat("字", 81) + `"}`, `{"owner":99}`} {
		require.Equal(t, 400, request(http.MethodPatch, thread, body, 11).Code)
	}
	require.Contains(t, request(http.MethodPatch, thread, `{"title":"  新标题  "}`, 11).Body.String(), `"title":"新标题"`)
	require.Contains(t, request(http.MethodPatch, thread, `{"favorite":true}`, 11).Body.String(), `"favorite":true`)
	for _, field := range []string{"messages", "conversation_id", "conversation_revision"} {
		require.Equal(t, 400, request(http.MethodPut, "drafts/text", `{"revision":0,"data":{"`+field+`":1}}`, 11).Code)
	}
	record = request(http.MethodPut, "drafts/text", `{"revision":0,"data":{"prompt":"hello"}}`, 11)
	require.Equal(t, 200, record.Code, record.Body.String())
	require.Contains(t, record.Body.String(), `"revision":1`)
	for _, bad := range []string{`{"user_id":11}`, `{"data":{"prompt":"hello"},"revision":1}{}`, `{"data":null}`, `{"revision":0,"data":[]}`, `{"data":"` + strings.Repeat("x", service.WorkbenchDraftLimit) + `"}`} {
		record = request(http.MethodPut, "drafts/text", bad, 11)
		require.Equal(t, http.StatusBadRequest, record.Code)
	}
	for _, payload := range []string{`{"prompt":"x","account_id":23}`, `{"prompt":"hello","model":"other"}`, `{"prompt":"x","user_id":2}`, `{"prompt":"x","api_key":"secret"}`} {
		resp := request(http.MethodPost, "quote", payload, 11)
		require.Equal(t, 400, resp.Code)
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NotContains(t, string(b), "secret")
	}
}
