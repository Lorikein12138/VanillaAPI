package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// GrokImages handles xAI image generation/editing through Grok groups.
func (h *OpenAIGatewayHandler) GrokImages(c *gin.Context) {
	endpoint := service.GrokMediaEndpointImagesGenerations
	if strings.Contains(c.Request.URL.Path, "/images/edits") {
		endpoint = service.GrokMediaEndpointImagesEdits
	}
	h.handleGrokMedia(c, endpoint, "")
}

// GrokVideoGeneration handles xAI video generation through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoGeneration(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosGenerations, "")
}

// GrokVideoEdit handles asynchronous xAI video edits through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoEdit(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosEdits, "")
}

// GrokVideoExtension handles asynchronous xAI video extensions through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoExtension(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosExtensions, "")
}

// GrokVideoStatus handles xAI video status retrieval through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoStatus(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideoStatus, c.Param("request_id"))
}

// GrokVideoContent proxies downloadable video content through the task's upstream account.
func (h *OpenAIGatewayHandler) GrokVideoContent(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideoContent, c.Param("request_id"))
}

func (h *OpenAIGatewayHandler) handleGrokMedia(c *gin.Context, endpoint service.GrokMediaEndpoint, requestID string) {
	platform := service.PlatformGrok
	noAccountCode, noAccountMessage := "grok_media_no_eligible_account", "No eligible Grok media accounts"
	if endpoint.IsCompatibleVideo() {
		platform = service.PlatformOpenAI
		noAccountCode, noAccountMessage = "video_generations_no_eligible_account", "No eligible compatible video accounts"
	}
	if endpoint.IsSeedance() {
		platform = service.PlatformOpenAI
		noAccountCode, noAccountMessage = "seedance_no_eligible_account", "No eligible Seedance accounts"
	}
	streamStarted := false
	defer h.recoverResponsesPanic(c, &streamStarted)

	requestStart := time.Now()
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	if endpoint.IsCompatibleVideo() && apiKey.Group != nil {
		if service.IsCompatibleVideoPlatform(apiKey.Group.Platform) {
			platform = apiKey.Group.Platform
		}
		if endpoint == service.CompatibleVideoCreate && apiKey.Group.Platform == service.PlatformComposite {
			// Text-oriented name detection can classify a video model under
			// its original vendor, even when its endpoint is served by a relay.
			// Explicit routes and account ownership remain authoritative.
			if source, _ := service.CompositeRouteSourceFromContext(c.Request.Context()); source == service.CompositeRouteSourceDetector {
				c.Request = c.Request.WithContext(service.WithoutCompositeRouteContext(c.Request.Context()))
			}
		}
		if target, ok := service.ResolvedTargetPlatformFromContext(c.Request.Context()); ok && apiKey.Group.Platform == service.PlatformComposite {
			if !service.IsCompatibleVideoPlatform(target) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Video model route requires a compatible video account")
				return
			}
			platform = target
		}
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}

	reqLog := requestLogger(
		c,
		"handler.openai_gateway.grok_media",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
		zap.String("endpoint", string(endpoint)),
	)
	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}

	var body []byte
	var err error
	if endpoint.RequiresRequestBody() {
		body, err = pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if handleRequestBodyReadError(c, reqLog, err) {
				return
			}
			status, message := requestBodyReadFailure(reqLog, c.Request, err)
			h.errorResponse(c, status, "invalid_request_error", message)
			return
		}
		if len(body) == 0 {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
			return
		}
	}

	contentType := c.GetHeader("Content-Type")
	requestInfo := service.ParseGrokMediaRequest(contentType, body)
	if endpoint == service.CompatibleVideoCreate {
		requestInfo, err = service.ParseCompatibleVideoRequest(contentType, body)
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	}
	if endpoint == service.SeedanceEndpointCreate || endpoint == service.SeedanceEndpointAudio {
		requestInfo, err = service.ParseSeedanceRequest(body)
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	}
	requestModel := requestInfo.Model
	routingModel := service.NormalizeGrokMediaModelForEndpoint(endpoint, requestModel, requestInfo.HasInputImage())
	if endpoint.IsGenerationRequest() && strings.TrimSpace(requestModel) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	if endpoint.IsVideoLookupRequest() && strings.TrimSpace(requestID) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "request_id is required")
		return
	}

	reqLog = reqLog.With(zap.String("model", requestModel))
	setOpsRequestContext(c, requestModel, false)
	setOpsEndpointContext(c, "", int16(service.RequestTypeSync))

	if endpoint.IsGenerationRequest() {
		if !endpoint.IsSeedance() && !service.GroupAllowsImageGeneration(apiKey.Group) {
			h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
			return
		}
		if moderationBody := requestInfo.ModerationBody(); len(moderationBody) > 0 {
			decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIImages, requestModel, moderationBody)
			if decision != nil && !decision.AllowNextStage {
				h.openAISecurityAuditError(c, decision)
				return
			}
		}
		if !endpoint.IsSeedance() {
			imageReleaseFunc, acquired := h.acquireImageGenerationSlot(c, streamStarted)
			if !acquired {
				return
			}
			if imageReleaseFunc != nil {
				defer imageReleaseFunc()
			}
		}
	}

	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog)
	if !acquired {
		return
	}
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
	compatiblePool := false
	if endpoint == service.CompatibleVideoCreate && apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite {
		_, resolved := service.ResolvedTargetPlatformFromContext(c.Request.Context())
		compatiblePool = !resolved
	}
	if quotaPlatform == "" && !compatiblePool {
		quotaPlatform = platform
	}
	var videoTask *service.VideoTask
	videoProtocol, videoID := service.VideoProtocolGrok, requestID
	if endpoint.IsCompatibleVideo() {
		videoProtocol = service.VideoProtocolCompatible
	}
	if endpoint.IsSeedance() {
		videoProtocol, videoID = service.VideoProtocolSeedance, strings.TrimPrefix(requestID, "seedance:")
	}
	tasks := h.gatewayService.AudioTasks()
	var audioTask *service.AudioTask
	if endpoint.IsSeedance() && endpoint.IsVideoLookupRequest() {
		audioTask, err = h.gatewayService.AudioTasks().Lookup(c.Request.Context(), requestID, subject.UserID, apiKey.ID, apiKey.GroupID)
		if err != nil {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Generation request not found")
			return
		}
	}
	if audioTask == nil && endpoint.IsVideoLookupRequest() {
		videoTask, err = tasks.LookupVideo(c.Request.Context(), videoProtocol, videoID, subject.UserID, apiKey.ID, apiKey.GroupID)
		if err != nil {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Generation request not found")
			return
		}
	}
	if endpoint.IsCompatibleVideo() && endpoint.IsVideoLookupRequest() && videoTask != nil {
		platform = videoTask.Snapshot.Video.AccountPlatform
	}
	if endpoint.IsCompatibleVideo() && endpoint.IsVideoLookupRequest() && videoTask == nil {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
		return
	}
	if videoTask != nil || audioTask != nil && endpoint == service.SeedanceEndpointStatus {
		err = h.billingCacheService.CheckAudioTaskReadRPM(c.Request.Context(), apiKey.User, apiKey.Group)
	} else {
		err = h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, quotaPlatform)
	}
	if err != nil {
		reqLog.Info("grok_media.billing_eligibility_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return
	}

	if videoTask.IsProtocolMedia() {
		result, readErr := tasks.ReadMedia(c.Request.Context(), videoTask, endpoint == service.CompatibleVideoEvents)
		if readErr != nil {
			h.mediaTaskError(c, readErr, videoTask.PublicID)
			return
		}
		c.Data(result.Status, result.ContentType, result.Body)
		return
	}
	// 余额模式在途预留（与计费同口径估算；计费任务扣减余额缓存后才释放）。
	inflightDone, inflightErr := inflightNoop, error(nil)
	if videoTask == nil && !endpoint.IsSeedance() && !endpoint.IsVideoCreate() {
		inflightDone, inflightErr = reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, grokMediaInflightEstimate(endpoint, routingModel, requestInfo, body))
	}
	if inflightErr != nil {
		status, code, message, retryAfter := billingErrorDetails(inflightErr)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return
	}
	defer inflightDone()

	sessionSeed := body
	if len(sessionSeed) == 0 && strings.TrimSpace(requestID) != "" {
		sessionSeed = []byte(requestID)
	}
	sessionHash := h.gatewayService.GenerateExplicitSessionHash(c, sessionSeed)
	legacyCtx := c.Request.Context()
	boundLookupAccountID := int64(0)
	if endpoint.IsVideoLookupRequest() {
		sessionHash = service.GrokMediaVideoRequestSessionHash(requestID, subject.UserID, apiKey.ID)
		if videoTask != nil {
			boundLookupAccountID = videoTask.AccountID
		} else if audioTask != nil {
			boundLookupAccountID = audioTask.AccountID
		} else {
			boundLookupAccountID, err = h.gatewayService.ResolveGrokMediaVideoRequestAccount(
				c.Request.Context(), apiKey.GroupID, requestID, subject.UserID, apiKey.ID,
			)
			if err == nil && boundLookupAccountID > 0 {
				legacyCtx, err = h.gatewayService.LegacyVideoContext(legacyCtx, apiKey, boundLookupAccountID, requestID)
			}
		}
		if err != nil || boundLookupAccountID <= 0 {
			reqLog.Info("grok_media.video_lookup_owner_binding_missing", zap.Error(err))
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
			return
		}
	}
	// Grok 媒体（图片/视频生成与视频查询）按媒体倍率计费，不在 token 利润门
	// 范围内：显式豁免，防止 service 层防御性装门按文本 D 误过滤媒体请求，
	// 也防止已计费的在途视频任务因绑定账号被门排除而查询返回伪 404。
	attachGatewayAdaptiveInput(c, body)
	requestCtx := service.WithOpenAIProfitControlSuppressed(legacyCtx)
	if audioTask != nil {
		requestCtx = service.WithAudioTask(requestCtx, audioTask)
	}
	if videoTask != nil {
		requestCtx = service.WithVideoTask(requestCtx, videoTask)
	}
	requestCtx = service.WithGatewayAdaptiveRequestModel(requestCtx, requestModel)
	if isGrokVideoCreateEndpoint(endpoint) && strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		requestCtx = service.WithAdaptiveGrokVideoDuration(requestCtx, requestInfo.DurationSeconds)
	}
	if apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite {
		if endpoint.IsCompatibleVideo() && endpoint.IsGenerationRequest() {
			if compatiblePool {
				platforms := service.CompositeCandidatePlatformsFromContext(requestCtx)
				if len(platforms) == 0 {
					platforms = []string{service.PlatformOpenAI, service.PlatformGrok}
				}
				var compatible []string
				for _, p := range platforms {
					if service.IsCompatibleVideoPlatform(p) {
						compatible = append(compatible, p)
					}
				}
				if len(compatible) == 0 {
					h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Video model route requires a compatible video account")
					return
				}
				requestCtx = service.WithCompositeCandidatePlatforms(requestCtx, compatible)
			} else {
				requestCtx = service.WithResolvedTargetPlatform(requestCtx, platform)
			}
		} else {
			requestCtx = service.WithResolvedTargetPlatform(service.WithoutCompositeRouteContext(requestCtx), platform)
		}
	}
	if endpoint.IsCompatibleVideo() && endpoint.IsGenerationRequest() && apiKey.GroupID != nil && !compatiblePool {
		routingModel = h.gatewayService.ResolveChannelMapping(requestCtx, *apiKey.GroupID, requestModel).MappedModel
	}
	if endpoint.IsSeedance() && endpoint.IsGenerationRequest() && apiKey.GroupID != nil {
		mapping := h.gatewayService.ResolveChannelMapping(requestCtx, *apiKey.GroupID, requestModel)
		routingModel = mapping.MappedModel
		requestCtx = service.WithSeedanceChannelMapping(requestCtx, requestModel, mapping)
	}
	profitVetoCount := 0
	videoProfitRejected := false
	poolDenials := newCompositePoolPlatformDenials()
	var poolQuotaErr error
	failedAccountIDs := make(map[int64]struct{})
	sameAccountRetryCount := make(map[int64]int)
	var lastFailoverErr *service.UpstreamFailoverError
	var oauth429FailoverState service.OpenAIOAuth429FailoverState
	mediaEligibilityRejected := false
	switchCount := 0
	videoCreateStartedAt := ""
	if isGrokVideoCreateEndpoint(endpoint) {
		videoCreateStartedAt = service.GrokVideoPendingCreatedAtNow()
	}
	maxAccountSwitches := h.maxAccountSwitches
	if maxAccountSwitches <= 0 {
		maxAccountSwitches = 3
	}
	routingStart := time.Now()
	requiredCapability := grokMediaRequiredCapability(endpoint)
	var accountReleaseFunc func()
	releaseAccount := func() {
		if accountReleaseFunc != nil {
			accountReleaseFunc()
			accountReleaseFunc = nil
		}
	}
	defer releaseAccount()

	for {
		releaseAccount()
		if failoverClientGone(c) {
			return
		}
		var selection *service.AccountSelectionResult
		var scheduleDecision service.OpenAIAccountScheduleDecision
		selectionCtx := requestCtx
		if compatiblePool {
			var remaining bool
			selectionCtx, remaining = compositePoolSelectionRetryContext(requestCtx, poolDenials)
			if !remaining {
				if poolQuotaErr != nil {
					respondCompositePoolAttemptPolicyFailure(c, compositePoolAttemptPolicyFailure{QuotaErr: poolQuotaErr}, h.errorResponse)
				} else {
					h.errorResponse(c, http.StatusServiceUnavailable, noAccountCode, noAccountMessage)
				}
				return
			}
		}
		if boundLookupAccountID > 0 {
			selection, scheduleDecision, err = h.gatewayService.SelectMediaVideoRequestAccount(
				requestCtx, apiKey.GroupID, sessionHash, boundLookupAccountID, routingModel, platform,
			)
		} else {
			selection, scheduleDecision, err = h.gatewayService.SelectAccountWithSchedulerForCapability(
				selectionCtx,
				apiKey.GroupID,
				"",
				sessionHash,
				routingModel,
				failedAccountIDs,
				service.OpenAIUpstreamTransportHTTPSSE,
				requiredCapability,
				false,
				false,
				false,
				platform,
			)
		}
		// Own an eagerly acquired slot before any rejection or eligibility probe.
		// Forwarding takes over the same once-only release after admission.
		if selection != nil && selection.Acquired {
			selection.ReleaseFunc = wrapReleaseOnDone(requestCtx, selection.ReleaseFunc)
			accountReleaseFunc = selection.ReleaseFunc
		}
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("grok_media.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if limited := refusalSelectionError(c, err); limited != nil {
				h.errorResponse(c, http.StatusForbidden, "permission_error", limited.Error())
				return
			}
			if boundLookupAccountID > 0 && errors.Is(err, service.ErrNoAvailableAccounts) {
				h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
				return
			}
			if poolQuotaErr != nil && errors.Is(err, service.ErrNoAvailableAccounts) {
				respondCompositePoolAttemptPolicyFailure(c, compositePoolAttemptPolicyFailure{QuotaErr: poolQuotaErr}, h.errorResponse)
				return
			}
			if videoProfitRejected && lastFailoverErr == nil && errors.Is(err, service.ErrNoAvailableAccounts) {
				h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
				return
			}
			reqLog.Warn("grok_media.account_select_failed",
				zap.Error(err),
				zap.Int("excluded_account_count", len(failedAccountIDs)),
			)
			if endpoint.IsGenerationRequest() && errors.Is(err, service.ErrNoAvailableAccounts) &&
				((len(failedAccountIDs) == 0 && !errors.Is(err, service.ErrChannelModelRestricted)) || (mediaEligibilityRejected && lastFailoverErr == nil)) {
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				h.errorResponse(c, http.StatusServiceUnavailable, noAccountCode, noAccountMessage)
				return
			}
			if len(failedAccountIDs) == 0 {
				cls := classifyNoAccountSelectionErrorFromGin(c, h.gatewayService, apiKey, routingModel, requestModel, platform, err)
				if !cls.ModelNotFound {
					markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				}
				h.errorResponse(c, cls.Status, cls.ErrType, cls.Message)
				return
			}
			if lastFailoverErr != nil {
				h.handleFailoverExhausted(c, lastFailoverErr, false)
			} else {
				h.errorResponse(c, http.StatusBadGateway, "api_error", "Upstream request failed")
			}
			return
		}
		if selection == nil || selection.Account == nil {
			if endpoint.IsGenerationRequest() {
				markOpsRoutingCapacityLimited(c)
				h.errorResponse(c, http.StatusServiceUnavailable, noAccountCode, noAccountMessage)
				return
			}
			cls := classifyNoAccountErrorFromGin(c, h.gatewayService, apiKey, routingModel, requestModel, platform)
			if !cls.ModelNotFound {
				markOpsRoutingCapacityLimited(c)
			}
			h.errorResponse(c, cls.Status, cls.ErrType, cls.Message)
			return
		}
		if failoverClientGone(c) {
			return
		}
		if boundLookupAccountID > 0 && selection.Account.ID != boundLookupAccountID {
			reqLog.Warn("grok_media.video_lookup_bound_account_unavailable",
				zap.Int64("bound_account_id", boundLookupAccountID),
				zap.Int64("selected_account_id", selection.Account.ID),
			)
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
			return
		}

		reqLog.Debug("grok_media.account_schedule_decision",
			zap.String("layer", scheduleDecision.Layer),
			zap.Bool("sticky_session_hit", scheduleDecision.StickySessionHit),
			zap.Int("candidate_count", scheduleDecision.CandidateCount),
			zap.Int("top_k", scheduleDecision.TopK),
			zap.Int64("latency_ms", scheduleDecision.LatencyMs),
			zap.Float64("load_skew", scheduleDecision.LoadSkew),
		)

		account := selection.Account
		attemptQuotaPlatform := quotaPlatform
		if compatiblePool {
			attemptQuotaPlatform = account.Platform
			policy := evaluateCompositePoolAttemptPolicy(requestCtx, h.billingCacheService, h.gatewayService, apiKey, subscription, account, requestModel, false)
			if policy.Failure.denied() {
				releaseAccount()
				if policy.Failure.QuotaErr != nil {
					poolQuotaErr = policy.Failure.QuotaErr
				}
				if policy.Failure.deniesPlatform() {
					poolDenials.deny(account.Platform)
				} else {
					failedAccountIDs[account.ID] = struct{}{}
				}
				continue
			}
		}
		if endpoint.IsGenerationRequest() && !endpoint.IsSeedance() && !endpoint.IsCompatibleVideo() {
			eligible, eligibilityReason, eligibilityErr := h.ensureGrokMediaAccountEligibility(requestCtx, account)
			if !eligible {
				releaseAccount()
				mediaEligibilityRejected = true
				failedAccountIDs[account.ID] = struct{}{}
				reqLog.Warn("grok_media.account_eligibility_rejected",
					zap.Int64("account_id", account.ID),
					zap.String("reason", eligibilityReason),
					zap.Bool("probe_failed", eligibilityErr != nil),
				)
				if switchCount >= maxAccountSwitches {
					markOpsRoutingCapacityLimited(c)
					h.errorResponse(c, http.StatusServiceUnavailable, "grok_media_no_eligible_account", "No eligible Grok media accounts")
					return
				}
				switchCount++
				continue
			}
		}
		if failoverClientGone(c) {
			return
		}
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		sessionHash = ensureOpenAIPoolModeSessionHash(sessionHash, account)
		setOpsSelectedAccount(c, account.ID, account.Platform)

		admissionSessionHash := sessionHash
		if boundLookupAccountID > 0 {
			// Waiting must not replace the video ownership TTL with text sticky TTL.
			admissionSessionHash = ""
		}
		var slotResult openAISlotAcquireResult
		accountReleaseFunc, slotResult = h.acquireResponsesAccountSlot(c, apiKey.GroupID, admissionSessionHash, selection, false, &streamStarted, reqLog)
		if slotResult == openAISlotAcquireProfitVetoed {
			// 媒体路径已显式豁免利润门（suppress 标记），此分支仅防御性兜底，
			// 同样受否决上限约束。
			if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
				h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
				return
			}
			continue
		}
		if slotResult != openAISlotAcquireOK {
			return
		}

		forwardCtx := requestCtx
		if compatiblePool {
			forwardCtx = service.WithResolvedTargetPlatform(requestCtx, account.Platform)
		}
		var seedanceReservation *service.InflightReservation
		var seedanceImageRelease func()
		if endpoint.IsSeedance() && endpoint.IsGenerationRequest() {
			upstreamModel, billingModel, quote, quoteErr := h.gatewayService.ResolveSeedanceAudioQuote(requestCtx, apiKey, account, requestInfo)
			if quoteErr != nil {
				releaseAccount()
				var veto *service.AudioProfitVetoError
				if errors.As(quoteErr, &veto) {
					if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
						h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
						return
					}
					continue
				}
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", quoteErr.Error())
				return
			}
			forwardCtx = service.WithSeedanceAudioQuote(forwardCtx, upstreamModel, billingModel, quote)
			if quote == nil {
				if endpoint == service.SeedanceEndpointAudio {
					releaseAccount()
					h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Audio pricing is required")
					return
				}
				if !service.GroupAllowsImageGeneration(apiKey.Group) {
					releaseAccount()
					h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
					return
				}
				var acquired bool
				seedanceImageRelease, acquired = h.acquireImageGenerationSlot(c, streamStarted)
				if !acquired {
					releaseAccount()
					return
				}

			} else {
				if h.gatewayService.AudioTasks() == nil || apiKey.UserID != subject.UserID {
					h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Audio task ledger unavailable")
					return
				}
				// usage_logs.model, requested_model and upstream_model are
				// VARCHAR(100). Reject unloggable orders before sending a POST.
				for _, model := range []string{requestModel, clientRequestedModel(c, requestModel), upstreamModel} {
					if utf8.RuneCountInString(model) > 100 || strings.ContainsRune(model, 0) {
						h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Audio model names must fit the 100-character usage log limit")
						return
					}
				}
				estimate := float64(quote.MaxDurationMS) / 1000 * quote.UnitPrice * quote.Multiplier
				var reserveErr error
				seedanceReservation, reserveErr = h.billingCacheService.ReserveAudioCharge(forwardCtx, apiKey.User, apiKey, apiKey.Group, subscription, estimate)
				if reserveErr != nil {
					releaseAccount()
					status, code, message, _ := billingErrorDetails(reserveErr)
					h.errorResponse(c, status, code, message)
					return
				}
				seedanceReservation.StartAudioFixedRenewal()
				forwardCtx = service.WithInflightReservation(forwardCtx, seedanceReservation)
				defer seedanceReservation.HandlerDone()
			}
		}
		var intent *service.VideoTask
		var videoReservation *service.InflightReservation
		var videoLegacyDone = inflightNoop
		var videoAdmissionErr error
		defer func() { videoReservation.HandlerDone(); videoLegacyDone() }()
		if endpoint.IsVideoCreate() {
			forwardCtx = service.WithVideoQuoteAdmission(forwardCtx, func(quote *service.VideoQuote) error {
				if quote == nil {
					_, videoLegacyDone, videoAdmissionErr = reserveInflightBalanceCtx(requestCtx, h.billingCacheService, h.gatewayService, apiKey, subscription, grokMediaInflightEstimate(endpoint, routingModel, requestInfo, body))
					return videoAdmissionErr
				}
				if tasks == nil || apiKey.UserID != subject.UserID {
					videoAdmissionErr = service.ErrBillingServiceUnavailable
					return videoAdmissionErr
				}
				videoReservation, videoAdmissionErr = h.billingCacheService.ReserveMediaCharge(requestCtx, apiKey.User, apiKey, apiKey.Group, subscription, quote.ReservedAmount)
				if videoAdmissionErr == nil {
					videoReservation.StartAudioFixedRenewal()
					intent, videoAdmissionErr = tasks.BeginVideo(requestCtx, videoProtocol, &service.OpenAIRecordUsageInput{
						APIKey: apiKey, Account: account, User: apiKey.User, Subscription: subscription,
						InboundEndpoint: GetInboundEndpoint(c), UpstreamEndpoint: GetUpstreamEndpoint(c, account.Platform),
						IPAddress: ip.GetClientIP(c), RequestPayloadHash: service.HashUsageRequestPayload(body), QuotaPlatform: attemptQuotaPlatform,
					}, quote, videoReservation)
					if intent != nil {
						c.Header("X-Video-Task-Ref", intent.Snapshot.ReconciliationID)
					}
				}
				return videoAdmissionErr
			})
		}
		service.SetOpsLatencyMs(c, service.OpsRoutingLatencyMsKey, time.Since(routingStart).Milliseconds())
		forwardStart := time.Now()
		writerSizeBeforeForward := c.Writer.Size()
		result, err := func() (*service.OpenAIForwardResult, error) {
			defer releaseAccount()
			if seedanceImageRelease != nil {
				defer seedanceImageRelease()
			}
			if endpoint.IsCompatibleVideo() {
				return h.gatewayService.ForwardCompatibleVideo(forwardCtx, c, account, endpoint, requestID, body, contentType)
			}
			if endpoint.IsSeedance() {
				return h.gatewayService.ForwardSeedance(forwardCtx, c, account, endpoint, requestID, body)
			}
			return h.gatewayService.ForwardGrokMedia(forwardCtx, c, account, endpoint, requestID, body, contentType)
		}()

		forwardDurationMs := time.Since(forwardStart).Milliseconds()
		upstreamLatencyMs, _ := getContextInt64(c, service.OpsUpstreamLatencyMsKey)
		responseLatencyMs := forwardDurationMs
		if upstreamLatencyMs > 0 && forwardDurationMs > upstreamLatencyMs {
			responseLatencyMs = forwardDurationMs - upstreamLatencyMs
		}
		service.SetOpsLatencyMs(c, service.OpsResponseLatencyMsKey, responseLatencyMs)

		if err != nil {
			var unknownVideoCreate *service.VideoCreateOutcomeUnknownError
			if errors.As(err, &unknownVideoCreate) {
				if intent != nil {
					if unknownVideoCreate.UpstreamTaskID != "" {
						_, err = tasks.AcceptVideo(requestCtx, intent, unknownVideoCreate.UpstreamTaskID)
					}
					if err != nil {
						tasks.MarkVideoUnknownAfterError(requestCtx, intent, unknownVideoCreate.UpstreamTaskID, err)
					}
					reqLog.Warn("video.create_outcome_unknown", zap.String("task_ref", intent.Snapshot.ReconciliationID), zap.Int64("account_id", account.ID), zap.String("upstream_task_id", unknownVideoCreate.UpstreamTaskID), zap.Int("upstream_status", unknownVideoCreate.StatusCode), zap.Bool("bound", err == nil))
				}
				h.errorResponse(c, http.StatusBadGateway, "upstream_error", "Video creation outcome unknown")
				return
			}
			if intent != nil {
				if rejectErr := tasks.RejectVideo(requestCtx, intent); rejectErr != nil {
					if !service.IsResponseCommitted(c) {
						h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Video reservation release pending")
					}
					return
				}
			}
			seedanceReservation.HandlerDone()
			videoReservation.HandlerDone()
			videoLegacyDone()
			if videoAdmissionErr != nil {
				status, code, message, _ := billingErrorDetails(videoAdmissionErr)
				h.errorResponse(c, status, code, message)
				return
			}
			var videoProfitErr *service.VideoProfitVetoError
			if errors.As(err, &videoProfitErr) {
				videoProfitRejected = true
				if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
					h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
					return
				}
				continue
			}
			if errors.Is(err, service.ErrVideoPriceNotFound) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
				return
			}
			var audioProfitErr *service.AudioProfitVetoError
			if errors.As(err, &audioProfitErr) {
				if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
					h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
					return
				}
				continue
			}
			var validationErr *service.GrokMediaInputValidationError
			if errors.As(err, &validationErr) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", validationErr.Error())
				return
			}
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				if failoverClientGone(c) {
					reqLog.Info("grok_media.failover_aborted_client_disconnected",
						zap.Int64("account_id", account.ID),
						zap.Int("upstream_status", failoverErr.StatusCode),
					)
					return
				}
				if failoverErr.ShouldReportAccountScheduleFailure() {
					h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, nil), false, nil)
				}
				if c.Writer.Size() != writerSizeBeforeForward {
					h.handleFailoverExhausted(c, failoverErr, true)
					return
				}
				if !failoverErr.ShouldRetryNextAccount() {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				if endpoint.IsVideoLookupRequest() {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				if failoverErr.RetryableOnSameAccount {
					retryLimit := effectiveSameAccountRetryLimit(failoverErr, account)
					if sameAccountRetryAllowed(failoverErr, sameAccountRetryCount[account.ID], retryLimit) {
						sameAccountRetryCount[account.ID]++
						retryDelay := sameAccountRetryDelayFor(failoverErr, sameAccountRetryCount[account.ID])
						reqLog.Warn("grok_media.pool_mode_same_account_retry",
							zap.Int64("account_id", account.ID),
							zap.Int("upstream_status", failoverErr.StatusCode),
							zap.Int("retry_limit", sameAccountRetryLogLimit(failoverErr, retryLimit)),
							zap.Int("retry_count", sameAccountRetryCount[account.ID]),
							zap.Duration("retry_delay", retryDelay),
							zap.Duration("retry_budget_remaining", sameAccountRetryBudgetRemaining(failoverErr)),
						)
						select {
						case <-requestCtx.Done():
							return
						case <-time.After(retryDelay):
						}
						continue
					}
				}
				h.gatewayService.RecordOpenAIAccountSwitch()
				failedAccountIDs[account.ID] = struct{}{}
				lastFailoverErr = failoverErr
				if switchCount >= maxAccountSwitches {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				switchCount++
				if h.gatewayService.ShouldStopOpenAIOAuth429Failover(account, failoverErr, switchCount, &oauth429FailoverState) {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				reqLog.Warn("grok_media.upstream_failover_switching",
					zap.Int64("account_id", account.ID),
					zap.Int("upstream_status", failoverErr.StatusCode),
					zap.Int("switch_count", switchCount),
					zap.Int("max_switches", maxAccountSwitches),
				)
				continue
			}
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, nil), false, nil)
			if !service.IsResponseCommitted(c) && c.Writer.Size() == writerSizeBeforeForward {
				h.errorResponse(c, http.StatusBadGateway, "upstream_error", "Upstream request failed")
			}
			reqLog.Warn("grok_media.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Error(err),
			)
			return
		}

		h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, result), true, nil)
		if result.VideoQuote != nil {
			if endpoint.IsCompatibleVideo() {
				if err = tasks.DeliverCompatibleVideoCreate(requestCtx, c, intent, result); err != nil {
					h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Video settlement pending")
				}
				return
			}
			if err = tasks.DeliverVideoCreate(requestCtx, c, intent, account, result); err != nil {
				h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Video settlement pending")
			}
			return
		}
		if videoTask != nil {
			return
		}
		if result.AudioGeneration {
			if endpoint.IsGenerationRequest() {
				err = h.gatewayService.AudioTasks().Accept(requestCtx, &service.OpenAIRecordUsageInput{
					Result: result, APIKey: apiKey, Account: account, User: apiKey.User, Subscription: subscription,
					InboundEndpoint: GetInboundEndpoint(c), UpstreamEndpoint: GetUpstreamEndpoint(c, account.Platform),
					UserAgent: c.GetHeader("User-Agent"), IPAddress: ip.GetClientIP(c), SessionID: service.ExtractClientSessionID(c),
					PricingAt: requestStart, RequestPayloadHash: service.HashUsageRequestPayload(body), QuotaPlatform: quotaPlatform,
					ChannelUsageFields: service.ChannelUsageFields{OriginalModel: clientRequestedModel(c, requestModel)},
				}, requestInfo.AudioMaxDurationMS, seedanceReservation)
			} else {
				err = h.gatewayService.AudioTasks().Observe(requestCtx, audioTask, result)
			}
			if err != nil {
				reqLog.Warn("seedance.audio_settlement_deferred", zap.Int64("account_id", account.ID))
				h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Audio settlement unavailable")
				return
			}
			h.gatewayService.WriteSeedanceResponse(c, result)
			return
		}
		if isGrokVideoCreateEndpoint(endpoint) && strings.TrimSpace(result.ResponseID) != "" {
			pending := service.GrokVideoPendingBilling{
				Model:                requestModel,
				BillingModel:         firstNonEmptyString(result.BillingModel, requestModel),
				UpstreamModel:        result.UpstreamModel,
				VideoResolution:      result.VideoResolution,
				VideoDurationSeconds: result.VideoDurationSeconds,
				OriginalModel:        clientRequestedModel(c, requestModel),
				// Wall-clock start for usage duration_ms: create accepted → first done discovery.
				CreatedAt: videoCreateStartedAt,
			}
			if err := h.gatewayService.PublishLegacyVideo(requestCtx, c, apiKey, account, endpoint, result, pending); err != nil {
				reqLog.Warn("grok_media.legacy_video_publication_failed", zap.Int64("account_id", account.ID))
				if !c.Writer.Written() && !service.IsResponseCommitted(c) {
					h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Video task binding unavailable")
				}
				return
			}
		}
		// Status poll OR content download can observe official done+video.url.
		// Both paths share the same claim key so the customer is charged once.
		if endpoint == service.SeedanceEndpointStatus {
			billResult := prepareSeedanceCompletionBilling(requestCtx, h, apiKey, subject, requestID, result)
			if billResult != nil {
				if recordErr := recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, billResult, billResult.Model, body, requestID, requestStart); recordErr != nil {
					h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Audio settlement unavailable")
					return
				}
			}
		} else if endpoint == service.GrokMediaEndpointVideoStatus || endpoint == service.GrokMediaEndpointVideoContent {
			taskID := strings.TrimSpace(requestID)
			if billResult := prepareGrokVideoCompletionBilling(requestCtx, h, reqLog, apiKey, subject, taskID, result); billResult != nil {
				_ = recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, billResult, billResult.Model, body, taskID, requestStart)
			}
		} else if shouldRecordGrokMediaUsage(endpoint, requestModel, result) {
			if recordErr := recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, result, requestModel, body, requestID, requestStart); recordErr != nil {
				h.errorResponse(c, http.StatusServiceUnavailable, "billing_error", "Audio settlement unavailable")
				return
			}
		}
		reqLog.Debug("grok_media.request_completed",
			zap.Int64("account_id", account.ID),
			zap.Int("switch_count", switchCount),
		)
		return
	}
}

func (h *OpenAIGatewayHandler) ensureGrokMediaAccountEligibility(ctx context.Context, account *service.Account) (bool, string, error) {
	if account == nil {
		return false, "missing_account", errors.New("grok media account is required")
	}
	eligible, reason := account.GrokMediaGenerationEligibility()
	if eligible || reason != "billing_unobserved" {
		return eligible, reason, nil
	}
	if h == nil || h.grokMediaEligibilityProber == nil {
		return false, "billing_probe_unavailable", errors.New("grok media eligibility probe is not configured")
	}
	return h.grokMediaEligibilityProber.ProbeMediaEligibility(ctx, account.ID)
}

func grokMediaRequiredCapability(endpoint service.GrokMediaEndpoint) service.OpenAIEndpointCapability {
	if endpoint.IsCompatibleVideo() {
		return service.OpenAIEndpointCapabilityVideoGenerations
	}
	if endpoint.IsSeedance() {
		return service.OpenAIEndpointCapabilitySeedance
	}
	if endpoint.IsGenerationRequest() {
		return service.OpenAIEndpointCapabilityGrokMediaGeneration
	}
	return ""
}

func grokMediaScheduleModel(account *service.Account, routingModel string, result *service.OpenAIForwardResult) string {
	if result != nil && strings.TrimSpace(result.UpstreamModel) != "" {
		return result.UpstreamModel
	}
	if account == nil {
		return strings.TrimSpace(routingModel)
	}
	return account.GetMappedModel(routingModel)
}

func isGrokVideoCreateEndpoint(endpoint service.GrokMediaEndpoint) bool {
	switch endpoint {
	case service.CompatibleVideoCreate, service.SeedanceEndpointCreate, service.GrokMediaEndpointVideosGenerations,
		service.GrokMediaEndpointVideosEdits,
		service.GrokMediaEndpointVideosExtensions:
		return true
	default:
		return false
	}
}

// shouldRecordGrokMediaUsage gates usage writes for immediate (image) generation.
// Async video create never bills here — status polling does on official
// status=done with video.url (docs.x.ai Video Generation).
// Status/content polls, empty model, and failed generations with zero billable
// image units never bill via this helper.
func shouldRecordGrokMediaUsage(endpoint service.GrokMediaEndpoint, requestModel string, result *service.OpenAIForwardResult) bool {
	if result == nil {
		return false
	}
	if isGrokVideoCreateEndpoint(endpoint) || endpoint.IsVideoLookupRequest() {
		return false
	}
	if !endpoint.IsGenerationRequest() || strings.TrimSpace(requestModel) == "" {
		return false
	}
	return result.ImageCount > 0 || result.AudioDurationMS > 0
}

// prepareGrokVideoCompletionBilling claims one-shot billing for official done+video.url
// observations (status poll or content download). Duration/model prefer status body;
// resolution uses create-time request (status response does not document resolution).
func prepareGrokVideoCompletionBilling(
	ctx context.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	taskRequestID string,
	statusResult *service.OpenAIForwardResult,
) *service.OpenAIForwardResult {
	if h == nil || h.gatewayService == nil || apiKey == nil || statusResult == nil {
		return nil
	}
	// Forward already set VideoCount only when status=done && video.url (official).
	if statusResult.VideoCount <= 0 {
		return nil
	}
	taskRequestID = strings.TrimSpace(firstNonEmptyString(taskRequestID, statusResult.ResponseID))
	if taskRequestID == "" {
		return nil
	}
	// Load create-time snapshot before claim so we can fail-closed without burning the claim
	// when Redis lost pending and status cannot price the job.
	pending, loadErr := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskRequestID, subject.UserID, apiKey.ID)
	if loadErr != nil {
		reqLog.Warn("grok_media.video_pending_billing_load_failed", zap.String("request_id", taskRequestID), zap.Error(loadErr))
	}
	if pending == nil {
		// Status omits resolution; without pending we would silently default to 480p and underbill.
		// Allow billing only when official status carries duration (still may default resolution).
		if statusResult.VideoDurationSeconds <= 0 {
			reqLog.Error("grok_media.video_billing_skipped_missing_pending",
				zap.String("request_id", taskRequestID),
				zap.String("reason", "no create-time snapshot and status has no video.duration"),
			)
			return nil
		}
		reqLog.Error("grok_media.video_billing_without_pending",
			zap.String("request_id", taskRequestID),
			zap.Int("status_duration_seconds", statusResult.VideoDurationSeconds),
			zap.String("note", "resolution falls back to default 480p; investigate pending store failures"),
		)
	}
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskRequestID, subject.UserID, apiKey.ID)
	if err != nil {
		reqLog.Warn("grok_media.video_billing_claim_failed", zap.String("request_id", taskRequestID), zap.Error(err))
		return nil
	}
	if !claimed {
		reqLog.Debug("grok_media.video_billing_already_claimed", zap.String("request_id", taskRequestID))
		return nil
	}
	// Re-merge with pending: resolution is request-only; model/duration fill gaps.
	merged := *statusResult
	if pending != nil {
		if strings.TrimSpace(merged.Model) == "" {
			merged.Model = firstNonEmptyString(pending.BillingModel, pending.Model, pending.OriginalModel)
		}
		if strings.TrimSpace(merged.BillingModel) == "" {
			merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model, merged.Model)
		}
		if strings.TrimSpace(merged.UpstreamModel) == "" {
			merged.UpstreamModel = pending.UpstreamModel
		}
		// Official status omits resolution — always prefer create request.
		if strings.TrimSpace(pending.VideoResolution) != "" {
			merged.VideoResolution = pending.VideoResolution
		}
		if merged.VideoDurationSeconds <= 0 {
			merged.VideoDurationSeconds = pending.VideoDurationSeconds
		}
		if strings.TrimSpace(merged.ResponseID) == "" {
			merged.ResponseID = taskRequestID
		}
	}
	if strings.TrimSpace(merged.Model) == "" {
		merged.Model = "grok-imagine-video"
	}
	if strings.TrimSpace(merged.BillingModel) == "" {
		merged.BillingModel = merged.Model
	}
	// Always force durable task id so usage_billing_dedup survives multi-poll +
	// context-local request ids (do not prefer empty-only fill).
	merged.RequestID = service.StableGrokVideoBillingRequestID(firstNonEmptyString(merged.ResponseID, taskRequestID))
	merged.ResponseID = firstNonEmptyString(merged.ResponseID, taskRequestID)
	merged.VideoCount = 1
	// Pure video: do not keep legacy ImageCount (avoids image-path heuristics).
	merged.ImageCount = 0
	// Official default resolution is 480p when the create request omitted it.
	merged.VideoResolution = service.NormalizeVideoBillingResolutionOrDefault(merged.VideoResolution)
	// Official default duration is 8s when neither status nor create provided it.
	merged.VideoDurationSeconds = service.NormalizeVideoBillingDurationSecondsOrDefault(merged.VideoDurationSeconds)
	// E2E latency for async video: create accept → this discovery of done+url.
	// Bill on discovery (status/content), not after further client polls; duration
	// must not be only the single discovery hop (~hundreds of ms).
	if pending != nil {
		if e2e := service.GrokVideoE2EDuration(pending.CreatedAt, time.Now()); e2e > 0 {
			merged.Duration = e2e
		}
	}
	return &merged
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func recordGrokMediaUsage(
	c *gin.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	subscription *service.UserSubscription,
	account *service.Account,
	result *service.OpenAIForwardResult,
	requestModel string,
	body []byte,
	requestID string,
	pricingAt time.Time,
) error {
	userAgent := c.GetHeader("User-Agent")
	clientIP := ip.GetClientIP(c)
	sessionID := service.ExtractClientSessionID(c)
	payloadForHash := body
	if len(payloadForHash) == 0 && strings.TrimSpace(requestID) != "" {
		payloadForHash = []byte(requestID)
	}
	inboundEndpoint := GetInboundEndpoint(c)
	upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)
	quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
	// OriginalModel 记录客户端请求的模型：composite 分组下 body 已被改写为具体模型，
	// 公开别名需从 context 取回，与其他端点的用量归因口径一致（计费不受影响：
	// BillingModelSource 为空不会触发来源覆盖）。
	channelUsageFields := service.ChannelUsageFields{
		OriginalModel:      clientRequestedModel(c, requestModel),
		ChannelMappedModel: requestModel,
	}
	if result != nil && result.AudioGeneration {
		channelUsageFields.OriginalModel = firstNonEmptyString(result.AudioOriginalModel, channelUsageFields.OriginalModel)
		channelUsageFields.ChannelMappedModel = firstNonEmptyString(result.AudioChannelMappedModel, channelUsageFields.ChannelMappedModel)
	}
	// Async video: force durable task request id and release claim if billing fails.
	videoTaskID := ""
	if result != nil && (result.VideoCount > 0 || strings.HasPrefix(result.ResponseID, "seedance:")) {
		videoTaskID = strings.TrimSpace(firstNonEmptyString(requestID, result.ResponseID))
		if stable := service.StableGrokVideoBillingRequestID(firstNonEmptyString(result.ResponseID, requestID)); stable != "" {
			result.RequestID = stable
		}
		// Prefer task id hash for payload fingerprint stability across status/content.
		if len(body) == 0 && videoTaskID != "" {
			payloadForHash = []byte(videoTaskID)
		}
	}
	requestPayloadHash := service.HashUsageRequestPayload(payloadForHash)
	record := func(ctx context.Context) error {
		if err := h.gatewayService.RecordUsage(ctx, &service.OpenAIRecordUsageInput{
			Result:             result,
			PricingAt:          pricingAt,
			APIKey:             apiKey,
			User:               apiKey.User,
			Account:            account,
			Subscription:       subscription,
			InboundEndpoint:    inboundEndpoint,
			UpstreamEndpoint:   upstreamEndpoint,
			UserAgent:          userAgent,
			IPAddress:          clientIP,
			RequestPayloadHash: requestPayloadHash,
			APIKeyService:      h.apiKeyService,
			QuotaPlatform:      quotaPlatform,
			SessionID:          sessionID,
			ChannelUsageFields: channelUsageFields,
		}); err != nil {
			if videoTaskID != "" {
				// A detached billing write can outlive the worker's deadline.
				// Give claim cleanup its own short, bounded retry window.
				releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				if releaseErr := h.gatewayService.ReleaseGrokVideoBilling(releaseCtx, videoTaskID, subject.UserID, apiKey.ID); releaseErr != nil {
					reqLog.Warn("grok_media.video_billing_claim_release_failed",
						zap.String("request_id", videoTaskID),
						zap.Error(releaseErr),
					)
				}
			}
			logger.L().With(
				zap.String("component", "handler.openai_gateway.grok_media"),
				zap.Int64("user_id", subject.UserID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.Any("group_id", apiKey.GroupID),
				zap.String("model", requestModel),
				zap.Int64("account_id", account.ID),
			).Error("grok_media.record_usage_failed", zap.Error(err))
			reqLog.Debug("grok_media.record_usage_failed", zap.Error(err))
			return err
		} else if result.AudioReservation != nil {
			h.billingCacheService.ReleaseTaskInflightReservation(ctx, result.AudioReservation)
		}
		return nil
	}
	if result.AudioDurationMS > 0 && result.AudioGeneration {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 30*time.Second)
		defer cancel()
		return record(ctx)
	}
	h.submitMandatoryUsageRecordTask(c.Request.Context(), func(ctx context.Context) { _ = record(ctx) })
	return nil
}
