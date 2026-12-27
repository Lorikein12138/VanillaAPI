package handler

import (
	"io"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Read, export and erase remain available to the owner even if new
// generations have been disabled by the operator.
func (h *WorkbenchHandler) registerConversations(g *gin.RouterGroup) {
	g.GET("/conversations", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		items, err := h.svc.Conversations(c.Request.Context(), uid)
		return gin.H{"items": items}, err
	}))
	g.GET("/conversations/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		size, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
		if err != nil {
			return nil, service.ErrWorkbenchInvalid
		}
		var before int64
		if raw, ok := c.GetQuery("before"); ok {
			before, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || before < 1 {
				return nil, service.ErrWorkbenchInvalid
			}
		}
		return h.svc.Conversation(c.Request.Context(), uid, c.Param("id"), before, size)
	}))
	g.GET("/conversations/:id/export", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		id := c.Param("id")
		err := h.svc.ExportConversation(c.Request.Context(), uid, id, func(length int64) io.Writer {
			c.Header("Content-Disposition", `attachment; filename="conversation-`+id+`.txt"`)
			c.Header("Content-Type", "text/plain; charset=utf-8")
			c.Header("Content-Length", strconv.FormatInt(length, 10))
			return c.Writer
		})
		return nil, err
	}))
	g.PATCH("/conversations/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		var change service.WorkbenchConversationChange
		if err := readWorkbenchBody(c, &change); err != nil {
			return nil, err
		}
		return h.svc.UpdateConversation(c.Request.Context(), uid, c.Param("id"), change)
	}))
	g.DELETE("/conversations/:id", workbenchAuthenticated(func(c *gin.Context, uid int64) (any, error) {
		return gin.H{}, h.svc.DeleteConversation(c.Request.Context(), uid, c.Param("id"))
	}))
}
