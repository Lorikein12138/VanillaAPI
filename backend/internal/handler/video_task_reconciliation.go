package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// VideoTaskReconciliation returns an allowlisted view, never a task snapshot.
func (h *OpenAIGatewayHandler) VideoTaskReconciliation(c *gin.Context) {
	h.videoTaskAdmin(c, nil)
}

func (h *OpenAIGatewayHandler) ReconcileVideoTask(c *gin.Context) {
	middleware.SetAuditAction(c, "admin.video_task.reconcile")
	var in service.VideoTaskRecovery
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid reconciliation request")
		return
	}
	h.videoTaskAdmin(c, &in)
}

func (h *OpenAIGatewayHandler) videoTaskAdmin(c *gin.Context, in *service.VideoTaskRecovery) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || role != service.RoleAdmin {
		response.Error(c, http.StatusForbidden, "Administrator required")
		return
	}
	ctx := c.Request.Context()
	var key string
	if p := adminaccess.FromContext(ctx); p != nil {
		if !adminaccess.RouteAllowed(p.Policy, c.Request.Method, c.FullPath()) {
			response.Error(c, http.StatusForbidden, "Permission denied")
			return
		}
		key = p.KeyID
	}
	status, err := h.gatewayService.AudioTasks().ReconcileVideo(ctx, c.Param("ref"), in, subject.UserID, key)
	if err != nil {
		response.Error(c, http.StatusConflict, "Video task unavailable or reconciliation conflicts with its current state")
		return
	}
	response.Success(c, status)
}
