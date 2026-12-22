package handler

import (
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http"
)

func (h *OpenAIGatewayHandler) CompatibleVideoGeneration(c *gin.Context) {
	h.handleCompatibleVideo(c, service.CompatibleVideoCreate)
}
func (h *OpenAIGatewayHandler) CompatibleVideoStatus(c *gin.Context) {
	h.handleCompatibleVideo(c, service.CompatibleVideoStatus)
}
func (h *OpenAIGatewayHandler) CompatibleVideoEvents(c *gin.Context) {
	h.handleCompatibleVideo(c, service.CompatibleVideoEvents)
}
func (h *OpenAIGatewayHandler) handleCompatibleVideo(c *gin.Context, endpoint service.GrokMediaEndpoint) {
	key, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || key.Group == nil || (!service.IsCompatibleVideoPlatform(key.Group.Platform) && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video API is not supported for this platform")
		return
	}
	h.handleGrokMedia(c, endpoint, c.Param("task_no"))
}
