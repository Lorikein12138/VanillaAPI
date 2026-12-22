package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type TicketHandler struct {
	tickets  *service.TicketService
	settings *service.SettingService
}

func NewTicketHandler(tickets *service.TicketService, settings *service.SettingService) *TicketHandler {
	return &TicketHandler{tickets: tickets, settings: settings}
}

func ticketActor(c *gin.Context, admin bool) domain.TicketActor {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	actor := domain.TicketActor{UserID: subject.UserID, Admin: admin}
	if admin {
		if p := adminaccess.FromContext(c.Request.Context()); p != nil {
			actor.UserID, actor.KeyID, actor.KeyName = p.CreatorID, p.KeyID, p.KeyName
		} else if c.GetString("auth_method") == "admin_api_key" {
			actor.KeyID, actor.KeyName = "legacy-admin-api-key", "Legacy administrator key"
		}
	}
	return actor
}

func ticketPermitted(c *gin.Context, permissions ...string) bool {
	p := adminaccess.RestrictedFromContext(c.Request.Context())
	if p != nil {
		for _, permission := range permissions {
			if !slices.Contains(p.Policy.GlobalPermissions, permission) {
				c.Set("admin_key_denial_reason", "permission_denied")
				return false
			}
		}
	}
	return true
}

func ticketAllow(c *gin.Context, permissions ...string) bool {
	if !ticketPermitted(c, permissions...) {
		response.ErrorFrom(c, domain.ErrTicketForbidden)
		return false
	}
	return true
}

func ticketResult[T any](c *gin.Context, value T, err error) {
	if !response.ErrorFrom(c, err) {
		if detail, ok := any(value).(domain.TicketDetail); ok {
			middleware.SetAuditExtra(c, map[string]any{"ticket_id": detail.ID, "ticket_number": detail.Number, "ticket_status": detail.Status})
		}
		response.Success(c, value)
	}
}

func ticketID(c *gin.Context, param string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(param), 10, 64)
	if err != nil || id <= 0 {
		response.ErrorFrom(c, domain.ErrTicketInvalid)
		return 0, false
	}
	if param == "id" {
		middleware.SetAuditExtra(c, map[string]any{"ticket_id": id})
	}
	return id, true
}

func ticketJSON(reader io.Reader, payload any) error {
	d := json.NewDecoder(reader)
	d.DisallowUnknownFields()
	if err := d.Decode(payload); err != nil {
		return domain.ErrTicketInvalid
	}
	if d.Decode(new(any)) != io.EOF {
		return domain.ErrTicketInvalid
	}
	return nil
}

// Stream multipart data with the current configured limits and a bounded JSON part.
func ticketPayload(c *gin.Context, payload any, config *domain.TicketConfig) ([]domain.TicketFile, error) {
	const jsonLimit = 64 << 10
	mt, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil {
		return nil, domain.ErrTicketInvalid
	}
	if mt == "application/json" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, jsonLimit)
		return nil, ticketJSON(c.Request.Body, payload)
	}
	if config == nil || mt != "multipart/form-data" {
		return nil, domain.ErrTicketInvalid
	}
	fileLimit := int64(config.MaxAttachmentMiB) * service.TicketMiB
	countLimit := config.MaxAttachmentsPerMessage
	totalLimit := min(int64(countLimit)*fileLimit, int64(config.MaxTicketAttachmentMiB)*service.TicketMiB, int64(config.MaxUserAttachmentMiB)*service.TicketMiB)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, totalLimit+1<<20)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		return nil, domain.ErrTicketInvalid
	}
	var files []domain.TicketFile
	var seen bool
	var totalBytes int64
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, domain.ErrTicketInvalid
		}
		switch part.FormName() {
		case "payload":
			if seen || part.FileName() != "" {
				return nil, domain.ErrTicketInvalid
			}
			raw, err := io.ReadAll(io.LimitReader(part, jsonLimit+1))
			if err != nil || len(raw) > jsonLimit {
				return nil, domain.ErrTicketInvalid
			}
			if err := ticketJSON(bytes.NewReader(raw), payload); err != nil {
				return nil, err
			}
			seen = true
		case "files":
			if !ticketPermitted(c, "tickets.attachments.write") {
				return nil, domain.ErrTicketForbidden
			}
			// Parse the original filename because multipart.Part.FileName strips path components.
			_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if err != nil || params["filename"] == "" {
				return nil, domain.ErrTicketInvalid
			}
			if len(files) >= countLimit {
				return nil, domain.ErrTicketLimit
			}
			remaining := min(fileLimit, totalLimit-totalBytes)
			content, err := io.ReadAll(io.LimitReader(part, remaining+1))
			if err != nil {
				return nil, domain.ErrTicketInvalid
			}
			if int64(len(content)) > remaining {
				return nil, domain.ErrTicketLimit
			}
			totalBytes += int64(len(content))
			files = append(files, domain.TicketFile{Filename: params["filename"], Content: content})
		default:
			return nil, domain.ErrTicketInvalid
		}
		if err := part.Close(); err != nil {
			return nil, domain.ErrTicketInvalid
		}
	}
	if !seen {
		return nil, domain.ErrTicketInvalid
	}
	return files, nil
}

func ticketBind(c *gin.Context, payload any) bool {
	_, err := ticketPayload(c, payload, nil)
	return !response.ErrorFrom(c, err)
}

func (h *TicketHandler) uploadConfig(c *gin.Context, admin bool) (*domain.TicketConfig, error) {
	config, err := h.tickets.Config(c.Request.Context())
	if err != nil {
		return nil, err
	}
	if !admin && !config.Enabled {
		return nil, domain.ErrTicketDisabled
	}
	return &config, nil
}

func (h *TicketHandler) Register(group *gin.RouterGroup, admin bool) {
	r := group.Group("/tickets")
	// Sensitive ticket data is never cached including JSON views and downloads.
	r.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Next()
	})
	r.GET("", func(c *gin.Context) {
		var f domain.TicketFilters
		if c.ShouldBindQuery(&f) != nil {
			response.ErrorFrom(c, domain.ErrTicketInvalid)
			return
		}
		v, e := h.tickets.List(c.Request.Context(), ticketActor(c, admin), f)
		ticketResult(c, v, e)
	})
	r.GET("/:id", func(c *gin.Context) {
		id, ok := ticketID(c, "id")
		if !ok {
			return
		}
		before, e := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
		if e != nil || before < 0 {
			response.ErrorFrom(c, domain.ErrTicketInvalid)
			return
		}
		v, e := h.tickets.Get(c.Request.Context(), ticketActor(c, admin), id, before)
		ticketResult(c, v, e)
	})
	r.GET("/categories", func(c *gin.Context) {
		v, e := h.tickets.Categories(c.Request.Context(), ticketActor(c, admin))
		ticketResult(c, v, e)
	})
	r.GET("/unread-count", func(c *gin.Context) {
		v, e := h.tickets.UnreadCount(c.Request.Context(), ticketActor(c, admin))
		ticketResult(c, gin.H{"count": v}, e)
	})
	r.GET("/references", func(c *gin.Context) {
		userID, e := strconv.ParseInt(c.DefaultQuery("user_id", "0"), 10, 64)
		if e != nil || userID < 0 {
			response.ErrorFrom(c, domain.ErrTicketInvalid)
			return
		}
		v, e := h.tickets.References(c.Request.Context(), ticketActor(c, admin), userID, c.Query("type"), c.Query("search"))
		ticketResult(c, v, e)
	})
	r.POST("", func(c *gin.Context) {
		if !ticketAllow(c, "tickets.read", "tickets.create") {
			return
		}
		var in domain.TicketCreate
		config, e := h.uploadConfig(c, admin)
		if response.ErrorFrom(c, e) {
			return
		}
		files, e := ticketPayload(c, &in, config)
		if response.ErrorFrom(c, e) {
			return
		}
		if len(files) > 0 && !ticketAllow(c, "tickets.attachments.write") {
			return
		}
		in.Files = files
		v, e := h.tickets.Create(c.Request.Context(), ticketActor(c, admin), in)
		ticketResult(c, v, e)
	})
	r.POST("/:id/messages", func(c *gin.Context) {
		if !ticketAllow(c, "tickets.read") {
			return
		}
		id, ok := ticketID(c, "id")
		if !ok {
			return
		}
		var in domain.TicketReply
		config, e := h.uploadConfig(c, admin)
		if response.ErrorFrom(c, e) {
			return
		}
		files, e := ticketPayload(c, &in, config)
		if response.ErrorFrom(c, e) {
			return
		}
		permission := "tickets.reply"
		if in.Visibility == domain.TicketInternal {
			permission = "tickets.note"
		}
		if !ticketAllow(c, permission) || (in.Status != "" && !ticketAllow(c, "tickets.manage")) || (len(files) > 0 && !ticketAllow(c, "tickets.attachments.write")) {
			return
		}
		in.Files = files
		v, e := h.tickets.Reply(c.Request.Context(), ticketActor(c, admin), id, in)
		ticketResult(c, v, e)
	})
	r.POST("/:id/read", func(c *gin.Context) {
		id, ok := ticketID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Sequence int64 `json:"sequence"`
		}
		if !ticketBind(c, &in) {
			return
		}
		ticketResult(c, nilValue{}, h.tickets.MarkRead(c.Request.Context(), ticketActor(c, admin), id, in.Sequence))
	})
	r.GET("/:id/attachments/:attachment_id", func(c *gin.Context) {
		id, ok := ticketID(c, "id")
		if !ok {
			return
		}
		fileID, ok := ticketID(c, "attachment_id")
		if !ok {
			return
		}
		v, data, e := h.tickets.Download(c.Request.Context(), ticketActor(c, admin), id, fileID)
		if response.ErrorFrom(c, e) {
			return
		}
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": v.Filename}))
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
		c.Data(http.StatusOK, v.MIMEType, data)
	})
	if admin {
		h.registerAdmin(r)
		return
	}
	r.PATCH("/:id/subject", func(c *gin.Context) { h.edit(c, false) })
	r.PATCH("/:id/messages/:message_id", func(c *gin.Context) { h.edit(c, true) })
	for _, action := range []struct{ path, status string }{{"close", domain.TicketClosed}, {"reopen", domain.TicketPending}} {
		r.POST("/:id/"+action.path, func(c *gin.Context) { h.update(c, false, action.status) })
	}
}

func (h *TicketHandler) edit(c *gin.Context, message bool) {
	id, ok := ticketID(c, "id")
	if !ok {
		return
	}
	var messageID int64
	if message {
		messageID, ok = ticketID(c, "message_id")
		if !ok {
			return
		}
	}
	var in domain.TicketEdit
	if !ticketBind(c, &in) {
		return
	}
	v, err := h.tickets.Edit(c.Request.Context(), ticketActor(c, false), id, messageID, in)
	ticketResult(c, v, err)
}

type nilValue struct{}

func (h *TicketHandler) update(c *gin.Context, admin bool, status string) {
	if !ticketAllow(c, "tickets.read", "tickets.manage") {
		return
	}
	id, ok := ticketID(c, "id")
	if !ok {
		return
	}
	var in domain.TicketUpdate
	if !ticketBind(c, &in) {
		return
	}
	if !admin && (in.AdminFieldsSet || (in.Status != "" && in.Status != status)) {
		response.ErrorFrom(c, domain.ErrTicketForbidden)
		return
	}
	if status != "" {
		in.Status = status
	}
	v, e := h.tickets.Update(c.Request.Context(), ticketActor(c, admin), id, in)
	ticketResult(c, v, e)
}

func (h *TicketHandler) registerAdmin(r *gin.RouterGroup) {
	r.PATCH("/:id", func(c *gin.Context) { h.update(c, true, "") })
	r.GET("/assignees", func(c *gin.Context) {
		v, e := h.tickets.People(c.Request.Context(), ticketActor(c, true), true, c.Query("search"))
		ticketResult(c, v, e)
	})
	r.GET("/users", func(c *gin.Context) {
		v, e := h.tickets.People(c.Request.Context(), ticketActor(c, true), false, c.Query("search"))
		ticketResult(c, v, e)
	})
	r.GET("/statistics", func(c *gin.Context) {
		days, e := strconv.Atoi(c.DefaultQuery("days", "30"))
		if e != nil {
			response.ErrorFrom(c, domain.ErrTicketInvalid)
			return
		}
		v, e := h.tickets.Stats(c.Request.Context(), ticketActor(c, true), days)
		ticketResult(c, v, e)
	})
	r.GET("/settings", func(c *gin.Context) { v, e := h.tickets.Config(c.Request.Context()); ticketResult(c, v, e) })
	r.PUT("/settings", func(c *gin.Context) {
		in := domain.DefaultTicketConfig()
		if !ticketBind(c, &in) {
			return
		}
		if in.EmailEvents == nil || in.FirstResponseHours == nil {
			response.ErrorFrom(c, domain.ErrTicketInvalid)
			return
		}
		v, e := h.tickets.SaveConfig(c.Request.Context(), ticketActor(c, true), in)
		if e == nil && h.settings != nil {
			h.settings.NotifyTicketConfigChanged()
		}
		ticketResult(c, v, e)
	})
	saveCategory := func(c *gin.Context) {
		var in domain.TicketCategory
		if !ticketBind(c, &in) {
			return
		}
		if c.Request.Method == http.MethodPut {
			id, ok := ticketID(c, "id")
			if !ok {
				return
			}
			in.ID = id
		} else {
			in.ID = 0
		}
		v, e := h.tickets.SaveCategory(c.Request.Context(), ticketActor(c, true), in)
		ticketResult(c, v, e)
	}
	r.POST("/categories", saveCategory)
	r.PUT("/categories/:id", saveCategory)
	r.GET("/templates", func(c *gin.Context) {
		v, e := h.tickets.Templates(c.Request.Context(), ticketActor(c, true))
		ticketResult(c, v, e)
	})
	saveTemplate := func(c *gin.Context) {
		var in domain.TicketTemplate
		if !ticketBind(c, &in) {
			return
		}
		if c.Request.Method == http.MethodPut {
			id, ok := ticketID(c, "id")
			if !ok {
				return
			}
			in.ID = id
		} else {
			in.ID = 0
		}
		v, e := h.tickets.SaveTemplate(c.Request.Context(), ticketActor(c, true), in)
		ticketResult(c, v, e)
	}
	r.POST("/templates", saveTemplate)
	r.PUT("/templates/:id", saveTemplate)
}
