package handler

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// SeedanceTasks exposes Ark's native asynchronous video task protocol.
func (h *OpenAIGatewayHandler) SeedanceTasks(c *gin.Context) {
	if c.Request.Method == http.MethodPost && c.GetHeader("Content-Type") != "" {
		mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err != nil || mediaType != "application/json" {
			h.errorResponse(c, http.StatusUnsupportedMediaType, "invalid_request_error", "Seedance requires application/json")
			return
		}
	}
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key.Group == nil || (key.Group.Platform != service.PlatformOpenAI && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Seedance requires an OpenAI or composite group")
		return
	}
	endpoint := service.SeedanceEndpointCreate
	if c.Request.Method == http.MethodPost && !strings.HasSuffix(c.Request.URL.Path, "/tasks") {
		endpoint = service.SeedanceEndpointAudio
	}
	if endpoint == service.SeedanceEndpointAudio {
		setActualUpstreamEndpoint(c, EndpointSeedanceAudio)
	} else {
		setActualUpstreamEndpoint(c, EndpointSeedanceTasks)
	}
	taskID := ""
	if c.Request.Method != http.MethodPost {
		taskID = service.SeedanceTaskKey(c.Param("task_id"))
		endpoint = service.SeedanceEndpointStatus
		if c.Request.Method == http.MethodDelete {
			endpoint = service.SeedanceEndpointDelete
		}
	}
	h.handleGrokMedia(c, endpoint, taskID)
}

// Ark reports actual completion tokens. Never infer tokens from duration or use
// Grok's per-second video tariff. Repeated polls share the durable task dedup key.
func prepareSeedanceCompletionBilling(ctx context.Context, h *OpenAIGatewayHandler, key *service.APIKey, subject middleware.AuthSubject, taskID string, result *service.OpenAIForwardResult) *service.OpenAIForwardResult {
	if result == nil || (result.Usage.OutputTokens <= 0 && result.AudioDurationMS <= 0) {
		return nil
	}
	pending, err := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskID, subject.UserID, key.ID)
	if err != nil || pending == nil {
		return nil
	}
	if pending.AudioGeneration && (!pending.ValidAudioBillingSnapshot() || result.AudioDurationMS <= 0 || result.AudioDurationMS > pending.AudioMaxDurationMS) {
		return nil
	}
	if !pending.AudioGeneration && result.Usage.OutputTokens <= 0 {
		return nil
	}
	if !pending.AudioGeneration {
		claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskID, subject.UserID, key.ID)
		if err != nil || !claimed {
			return nil
		}
	}
	merged := *result
	merged.Model = pending.Model
	merged.AudioReferenceVideo = pending.AudioReferenceVideo
	merged.AudioGeneration = pending.AudioGeneration
	merged.AudioOriginalModel = pending.OriginalModel
	merged.AudioChannelMappedModel = pending.AudioChannelMappedModel
	merged.AudioReservation = pending.AudioReservation
	merged.AudioQuotedUnitPrice = pending.AudioQuotedUnitPrice
	merged.AudioQuotedStatsPrice = pending.AudioQuotedStatsPrice
	merged.AudioQuotedMultiplier = pending.AudioQuotedMultiplier
	merged.AudioQuotedAccountMultiplier = pending.AudioQuotedAccountMultiplier
	if !pending.AudioGeneration {
		merged.AudioDurationMS = 0
	}
	merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model)
	merged.UpstreamModel = firstNonEmptyString(pending.UpstreamModel, result.UpstreamModel)
	merged.RequestID = service.StableGrokVideoBillingRequestID(taskID)
	merged.ResponseID = taskID
	merged.Duration = service.GrokVideoE2EDuration(pending.CreatedAt, time.Now())
	return &merged
}
