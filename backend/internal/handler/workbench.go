package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type WorkbenchHandler struct{ svc *service.WorkbenchService }

func NewWorkbenchHandler(s *service.WorkbenchService) *WorkbenchHandler {
	return &WorkbenchHandler{svc: s}
}

func (h *WorkbenchHandler) Start(gateway http.Handler) { h.svc.Start(gateway) }

type workbenchEndpoint func(*gin.Context, int64) (any, error)

func workbenchAuthenticated(endpoint workbenchEndpoint) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		sub, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || sub.UserID <= 0 {
			response.Unauthorized(c, "User not authenticated")
			return
		}
		if id := c.Param("id"); id != "" && !service.WorkbenchValidID(id) {
			response.ErrorFrom(c, service.ErrWorkbenchInvalid)
			return
		}
		data, err := endpoint(c, sub.UserID)
		if c.Writer.Written() || response.ErrorFrom(c, service.WorkbenchPublicError(err)) {
			return
		}
		response.Success(c, data)
	}
}

func (h *WorkbenchHandler) Register(parent *gin.RouterGroup) {
	g := parent.Group("/workbench")
	h.registerConversations(g)
	g.GET("/status", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		ok, err := h.svc.HasContent(c.Request.Context(), uid)
		return gin.H{"has_content": ok}, err
	}))
	g.GET("/catalog", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return h.svc.Catalog(c.Request.Context(), uid)
	}))
	g.POST("/quote", workbenchAuthenticated(h.quote))
	g.POST("/jobs", workbenchAuthenticated(h.submit))
	g.GET("/submissions/:key", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		job, err := h.svc.Submission(c.Request.Context(), uid, c.Param("key"))
		if errors.Is(err, service.ErrWorkbenchMissing) {
			return gin.H{"job": nil, "expired": true}, nil
		}
		return gin.H{"job": job}, err
	}))
	g.GET("/jobs", workbenchAuthenticated(h.listJobs))
	g.GET("/jobs/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return h.svc.Job(c.Request.Context(), uid, c.Param("id"))
	}))
	g.PATCH("/jobs/:id", workbenchAuthenticated(h.favorite))
	g.POST("/jobs/:id/recover", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return h.svc.Recover(c.Request.Context(), uid, c.Param("id"))
	}))
	g.POST("/jobs/:id/cancel", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return h.svc.Cancel(c.Request.Context(), uid, c.Param("id"))
	}))
	g.DELETE("/jobs/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return gin.H{}, h.svc.DeleteJob(c.Request.Context(), uid, c.Param("id"))
	}))
	g.POST("/assets", workbenchAuthenticated(h.upload))
	g.GET("/assets", workbenchAuthenticated(h.listAssets))
	g.GET("/assets/:id/content", workbenchAuthenticated(h.content))
	g.DELETE("/assets/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return gin.H{}, h.svc.DeleteAsset(c.Request.Context(), uid, c.Param("id"))
	}))
	g.GET("/drafts", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		items, err := h.svc.Drafts(c.Request.Context(), uid)
		return gin.H{"items": items}, err
	}))
	g.PUT("/drafts/:kind", workbenchAuthenticated(h.saveDraft))
	g.DELETE("/drafts/:kind", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return gin.H{}, h.svc.DeleteDraft(c.Request.Context(), uid, c.Param("kind"))
	}))
}

func readWorkbenchBody(c *gin.Context, dst any) error {
	if c.ContentType() != "application/json" {
		return service.ErrWorkbenchInvalid
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, service.WorkbenchDraftLimit+1024)
	d := json.NewDecoder(body)
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || !errors.Is(d.Decode(&struct{}{}), io.EOF) {
		return service.ErrWorkbenchInvalid
	}
	return nil
}

func (h *WorkbenchHandler) quote(c *gin.Context, uid int64) (any, error) {
	var in service.WorkbenchCreate
	if err := readWorkbenchBody(c, &in); err != nil {
		return nil, err
	}
	return h.svc.Quote(c.Request.Context(), uid, in)
}

func (h *WorkbenchHandler) submit(c *gin.Context, uid int64) (any, error) {
	var in struct {
		service.WorkbenchCreate
		QuoteID string `json:"quote_id"`
	}
	if err := readWorkbenchBody(c, &in); err != nil {
		return nil, err
	}
	return h.svc.Submit(c.Request.Context(), uid, c.GetHeader("Idempotency-Key"), in.QuoteID, in.WorkbenchCreate)
}

func workbenchFilter(c *gin.Context) (service.WorkbenchFilter, error) {
	f := service.WorkbenchFilter{Kind: c.Query("kind")}
	if f.Kind != "" && !service.WorkbenchValidKind(f.Kind) {
		return f, service.ErrWorkbenchInvalid
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1000000 {
		return f, service.ErrWorkbenchInvalid
	}
	size, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || size < 1 || size > 50 {
		return f, service.ErrWorkbenchInvalid
	}
	f.Page, f.PageSize = page, size
	f.Favorite, err = strconv.ParseBool(c.DefaultQuery("favorite", "false"))
	if err != nil {
		return f, service.ErrWorkbenchInvalid
	}
	return f, nil
}

func (h *WorkbenchHandler) listJobs(c *gin.Context, uid int64) (any, error) {
	f, err := workbenchFilter(c)
	if err != nil {
		return nil, err
	}
	switch c.Query("view") {
	case "history":
		f.History = true
	case "":
	default:
		return nil, service.ErrWorkbenchInvalid
	}
	rows, total, storage, err := h.svc.Jobs(c.Request.Context(), uid, f)
	return gin.H{"items": rows, "total": total, "storage": storage, "retained_generation_ids": storage.RetainedGenerationIDs, "retained_conversation_ids": storage.RetainedConversationIDs}, err
}

func (h *WorkbenchHandler) favorite(c *gin.Context, uid int64) (any, error) {
	var in struct {
		Favorite *bool `json:"favorite"`
	}
	if readWorkbenchBody(c, &in) != nil || in.Favorite == nil {
		return nil, service.ErrWorkbenchInvalid
	}
	return h.svc.Favorite(c.Request.Context(), uid, c.Param("id"), *in.Favorite)
}

func (h *WorkbenchHandler) saveDraft(c *gin.Context, uid int64) (any, error) {
	var in struct {
		Revision *int64          `json:"revision"`
		Data     json.RawMessage `json:"data"`
	}
	if readWorkbenchBody(c, &in) != nil || in.Revision == nil {
		return nil, service.ErrWorkbenchInvalid
	}
	return h.svc.SaveDraft(c.Request.Context(), uid, service.WorkbenchDraft{Kind: c.Param("kind"), Revision: *in.Revision, Data: in.Data})
}

func (h *WorkbenchHandler) listAssets(c *gin.Context, uid int64) (any, error) {
	f, err := workbenchFilter(c)
	if err != nil || f.Kind == "text" {
		return nil, service.ErrWorkbenchInvalid
	}
	rows, total, storage, err := h.svc.Assets(c.Request.Context(), uid, f)
	return gin.H{"items": rows, "total": total, "storage": storage}, err
}

func (h *WorkbenchHandler) upload(c *gin.Context, uid int64) (any, error) {
	if err := h.svc.RequireEnabled(c.Request.Context()); err != nil {
		return nil, err
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.WorkbenchFileLimit+65536)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		return nil, service.ErrWorkbenchInvalid
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		return nil, service.ErrWorkbenchInvalid
	}
	name := part.FileName()
	data, err := io.ReadAll(io.LimitReader(part, service.WorkbenchFileLimit+1))
	if err != nil || len(data) > service.WorkbenchFileLimit {
		return nil, service.ErrWorkbenchInvalid
	}
	if _, err = reader.NextPart(); !errors.Is(err, io.EOF) {
		return nil, service.ErrWorkbenchInvalid
	}
	return h.svc.Upload(c.Request.Context(), uid, name, data)
}

func (h *WorkbenchHandler) content(c *gin.Context, uid int64) (any, error) {
	file, err := h.svc.File(c.Request.Context(), uid, c.Param("id"))
	if err != nil {
		return nil, err
	}
	c.Header("Content-Type", file.MIME)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(c.Writer, c.Request, file.Name, file.CreatedAt, bytes.NewReader(file.Content))
	return nil, nil
}
