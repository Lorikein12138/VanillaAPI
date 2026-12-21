package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GroupHandler) ReadNarrowGroup(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.rejectUnsupportedSimpleModeOperation(c, "advanced") {
			return
		}
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid group ID")
			return
		}
		g, err := h.adminService.GetGroup(c.Request.Context(), id)
		if response.ErrorFrom(c, err) {
			return
		}
		if g == nil {
			response.Error(c, 404, "Group not found")
			return
		}
		if principal := adminaccess.RestrictedFromContext(c.Request.Context()); principal != nil && !principal.Policy.AllowsGroupConfig("groups."+operation+".read", g.ID, g.Platform) {
			response.Error(c, 404, "Group not found")
			return
		}
		switch operation {
		case "presentation":
			response.Success(c, service.GroupPresentationFromGroup(g))
		case "peak-pricing":
			response.Success(c, service.GroupPeakPricingFromGroup(g))
		case "model-pricing":
			response.Success(c, service.GroupModelPricingSettingsFromGroup(g))
		case "multimedia-pricing":
			response.Success(c, service.GroupMediaPricingFromGroup(g))
		default:
			response.BadRequest(c, "Invalid group configuration operation")
		}
	}
}

func (h *GroupHandler) WriteNarrowGroup(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.rejectUnsupportedSimpleModeOperation(c, "advanced") {
			return
		}
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid group ID")
			return
		}
		var patch service.GroupNarrowPatch
		switch operation {
		case "presentation":
			patch = &service.GroupPresentation{}
		case "display-icon":
			patch = &service.GroupDisplayIcon{}
		case "peak-pricing":
			patch = &service.GroupPeakPricing{}
		case "model-pricing":
			patch = &service.GroupModelPricingSettings{}
		case "multimedia-pricing":
			patch = &service.GroupMediaPricing{}
		default:
			response.BadRequest(c, "Invalid group configuration operation")
			return
		}
		if !bindNarrowGroup(c, patch) {
			return
		}
		api, ok := h.adminService.(interface {
			UpdateGroupNarrow(context.Context, int64, service.GroupNarrowPatch) (*service.Group, error)
		})
		if !ok {
			response.Error(c, 503, "Narrow group management unavailable")
			return
		}
		updated, err := api.UpdateGroupNarrow(c.Request.Context(), id, patch)
		if !response.ErrorFrom(c, err) {
			response.Success(c, gin.H{"id": updated.ID})
		}
	}
}

func bindNarrowGroup(c *gin.Context, input any) bool {
	// Group display icons permit 64 KiB decoded images, with base64 overhead.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid group configuration payload")
		return false
	}
	return true
}
