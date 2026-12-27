package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIGatewayHandler) Speech(c *gin.Context) {
	streamStarted := false
	defer h.recoverResponsesPanic(c, &streamStarted)
	key, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(c, "handler.openai_gateway.speech")
	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}
	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if handleRequestBodyReadError(c, reqLog, err) {
			return
		}
		status, message := requestBodyReadFailure(reqLog, c.Request, err)
		h.errorResponse(c, status, "invalid_request_error", message)
		return
	}
	model, estimate, audit, err := h.gatewayService.ResolveSpeechInput(body)
	if err != nil {
		h.errorResponse(c, 400, "invalid_request_error", "Invalid speech or music generation request")
		return
	}
	ensureCompositeTargetPlatform(c, key, model)
	if !compositeTargetPlatformAllowed(c, key, model, service.PlatformOpenAI) {
		h.errorResponse(c, 400, "invalid_request_error", "Model is not available for this endpoint")
		return
	}
	setOpsRequestContext(c, model, false)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(false, false)))
	if d := h.checkSecurityAudit(c, reqLog, key, subject, service.ContentModerationProtocolOpenAIResponses, model, audit); d != nil && !d.AllowNextStage {
		h.openAISecurityAuditError(c, d)
		return
	}
	releaseUser, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog)
	if !acquired {
		return
	}
	if releaseUser != nil {
		defer releaseUser()
	}
	sub, _ := middleware2.GetSubscriptionFromContext(c)
	ctx, _ := h.gatewayService.WithOpenAIRequestPricingContext(c.Request.Context(), key.GroupID)
	if err := h.billingCacheService.CheckBillingEligibility(ctx, key.User, key, key.Group, sub, service.QuotaPlatform(ctx, key)); err != nil {
		h.mediaBillingError(c, err)
		return
	}
	if resolved, ok := service.ResolvedUpstreamModelFromContext(ctx); ok {
		model = resolved
	}
	// Media rates and account cost are verified against a frozen channel quote.
	mapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(ctx, key.GroupID, model)
	ctx = service.WithMediaChannelMapping(service.WithOpenAIProfitControlSuppressed(ctx), model, mapping)
	excluded := map[int64]struct{}{}
	vetoes := 0
	for {
		selection, _, err := h.gatewayService.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", mapping.MappedModel, excluded, service.OpenAIUpstreamTransportHTTPSSE, service.OpenAIEndpointCapabilitySpeech, false, false, false, service.PlatformOpenAI)
		if err != nil || selection == nil || selection.Account == nil {
			if limited := refusalSelectionError(c, err); limited != nil {
				h.errorResponse(c, 403, "permission_error", limited.Error())
				return
			}
			h.errorResponse(c, 503, "api_error", "No available speech or music generation account")
			return
		}
		account := selection.Account
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		setOpsSelectedAccount(c, account.ID, account.Platform)
		release, slot := h.acquireResponsesAccountSlot(c, key.GroupID, "", selection, false, &streamStarted, reqLog)
		if slot != openAISlotAcquireOK {
			return
		}
		quote, err := h.gatewayService.QuoteMedia(ctx, key, account, model, nil, estimate)
		if err != nil {
			if release != nil {
				release()
			}
			if !recordOpenAIProfitVeto(excluded, account.ID, &vetoes) {
				h.handleOpenAIProfitVetoExhausted(c, false, reqLog, vetoes)
				return
			}
			continue
		}
		if release != nil {
			defer release()
		}
		h.createMedia(ctx, c, key, account, quote, nil, body)
		return
	}
}

func (h *OpenAIGatewayHandler) mediaBillingError(c *gin.Context, err error) {
	status, code, message, retryAfter := billingErrorDetails(err)
	if retryAfter > 0 {
		c.Header("Retry-After", strconv.Itoa(retryAfter))
	}
	h.errorResponse(c, status, code, message)
}

func (h *OpenAIGatewayHandler) createMedia(ctx context.Context, c *gin.Context, key *service.APIKey, account *service.Account, quote *service.VideoQuote, image *service.OpenAIImagesRequest, body []byte) {
	sub, _ := middleware2.GetSubscriptionFromContext(c)
	path := service.SpeechPath
	if image != nil {
		path = image.Endpoint
	}
	in := &service.OpenAIRecordUsageInput{
		APIKey: key, User: key.User, Account: account, Subscription: sub,
		InboundEndpoint: path, UpstreamEndpoint: path, IPAddress: ip.GetClientIP(c),
		RequestPayloadHash: service.HashUsageRequestPayload(body), QuotaPlatform: service.QuotaPlatform(ctx, key),
	}
	result, err := h.gatewayService.AudioTasks().CreateMedia(ctx, c, in, quote, body, c.GetHeader("Content-Type"))
	if err != nil {
		var taskID string
		if result != nil {
			taskID = result.TaskNo
		}
		h.mediaTaskError(c, err, taskID)
		return
	}
	if image != nil {
		if result.ImageError != nil {
			h.recordOpenAIImagesSafetyRefusal(c, key, account, quote.OriginalModel, image.Prompt, result.ImageError)
		}
	} else {
		h.recordOpenAISafetyIfMarked(c, key, account, quote.OriginalModel, body)
	}
	c.Data(result.Status, result.ContentType, result.Body)
}

func (h *OpenAIGatewayHandler) mediaTaskError(c *gin.Context, err error, taskID string) {
	for _, cause := range []error{service.ErrInsufficientBalance, service.ErrAPIKeyQuotaExhausted, service.ErrAPIKeyRateLimit5hExceeded, service.ErrAPIKeyRateLimit1dExceeded, service.ErrAPIKeyRateLimit7dExceeded, service.ErrDailyLimitExceeded, service.ErrWeeklyLimitExceeded, service.ErrMonthlyLimitExceeded, service.ErrBillingServiceUnavailable} {
		if !errors.Is(err, cause) {
			continue
		}
		if taskID == "" {
			h.mediaBillingError(c, cause)
			return
		}
		status, code, message, _ := billingErrorDetails(cause)
		c.JSON(status, gin.H{"task_no": taskID, "error": gin.H{"type": code, "message": message + " Check this task again after billing is available. Do not resubmit the generation."}})
		return
	}
	h.errorResponse(c, 502, "api_error", "Generation could not be confirmed")
}
