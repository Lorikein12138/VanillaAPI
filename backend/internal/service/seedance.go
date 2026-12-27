package service

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	SeedanceEndpointAudio            GrokMediaEndpoint        = "seedance_audio"
	SeedanceEndpointCreate           GrokMediaEndpoint        = "seedance_create"
	SeedanceEndpointStatus           GrokMediaEndpoint        = "seedance_status"
	SeedanceEndpointDelete           GrokMediaEndpoint        = "seedance_delete"
	OpenAIEndpointCapabilitySeedance OpenAIEndpointCapability = "seedance"
)

func (e GrokMediaEndpoint) IsSeedance() bool {
	return e == SeedanceEndpointAudio || e == SeedanceEndpointCreate || e == SeedanceEndpointStatus || e == SeedanceEndpointDelete
}

// SeedanceTaskKey isolates ownership and billing keys from other video providers.
func SeedanceTaskKey(id string) string { return "seedance:" + strings.TrimSpace(id) }

const seedanceDefaultMaxAudioDurationMS = 360000

func ParseSeedanceRequest(body []byte) (GrokMediaRequestInfo, error) {
	var info GrokMediaRequestInfo
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return info, fmt.Errorf("request body must be a JSON object")
	}
	model := gjson.GetBytes(body, "model")
	if model.Type != gjson.String || strings.TrimSpace(model.String()) == "" {
		return info, fmt.Errorf("model is required")
	}
	content := gjson.GetBytes(body, "content")
	if !content.IsArray() || len(content.Array()) == 0 {
		return info, fmt.Errorf("content must be a non-empty array")
	}
	info.Model = strings.TrimSpace(model.String())
	info.AudioMaxDurationMS = seedanceDefaultMaxAudioDurationMS
	var texts []string
	for _, item := range content.Array() {
		switch item.Get("type").String() {
		case "text":
			texts = append(texts, item.Get("text").String())
		case "video_url":
			if item.Get("video_url.url").Type == gjson.String && strings.TrimSpace(item.Get("video_url.url").String()) != "" {
				info.AudioReferenceVideo = true
			}
		case "audio_url":
			if item.Get("role").String() == "separate_audio" {
				info.AudioMaxDurationMS = 2160000
			}
		case "image_url":
			info.InputImageURLs = append(info.InputImageURLs, item.Get("image_url.url").String())
		}
	}
	info.Prompt = strings.Join(texts, "\n")
	return info, nil
}

func buildSeedanceURL(base string, endpoint GrokMediaEndpoint, taskID string) (string, error) {
	base = strings.TrimRight(base, "/")
	// Accept an origin, a proxy prefix, or the full Ark API base.
	if !strings.HasSuffix(base, "/api/v3") && !strings.HasSuffix(base, "/v3") {
		base += "/api/v3"
	}
	base += "/contents/generations"
	if endpoint == SeedanceEndpointAudio {
		return base, nil
	}
	base += "/tasks"
	if endpoint != SeedanceEndpointCreate {
		if err := validateUpstreamPathSegment("Seedance task ID", taskID); err != nil || strings.TrimSpace(taskID) == "" {
			return "", fmt.Errorf("invalid Seedance task ID")
		}
		base += "/" + taskID
	}
	return base, nil
}

// ForwardSeedance preserves the Ark protocol, including multimodal content and
// future fields. Only model is rewritten using the account's configured mapping.
func (s *OpenAIGatewayService) ForwardSeedance(ctx context.Context, c *gin.Context, account *Account, endpoint GrokMediaEndpoint, taskID string, body []byte) (*OpenAIForwardResult, error) {
	task, _ := ctx.Value(audioTaskContextKey{}).(*AudioTask)
	if task != nil && (!endpoint.IsVideoLookupRequest() || task.ID != taskID || task.AccountID != account.ID || task.Snapshot.OriginHash != audioTaskOrigin(account)) {
		return nil, errAudioTaskConflict
	}
	if !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance) || !endpoint.IsSeedance() {
		return nil, fmt.Errorf("seedance requires an OpenAI API key account with a custom base URL")
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	setWorkbenchMediaOrigin(ctx, base)
	upstreamTaskID := strings.TrimPrefix(taskID, "seedance:")
	if task != nil {
		upstreamTaskID = task.UpstreamID
	}
	videoTask, err := videoTaskForRequest(ctx, account, VideoProtocolSeedance, upstreamTaskID)
	if err != nil {
		return nil, err
	}
	if videoTask != nil {
		upstreamTaskID = videoTask.UpstreamID
	}
	alias, err := legacyVideoForRequest(ctx, account, VideoProtocolSeedance, upstreamTaskID)
	if err != nil {
		return nil, err
	}
	if alias != nil {
		upstreamTaskID = alias.UpstreamID
	}
	target, err := buildSeedanceURL(base, endpoint, upstreamTaskID)
	if err != nil {
		return nil, err
	}
	model, upstreamModel := "", ""
	var quote *SeedanceAudioQuote
	var videoQuote *VideoQuote
	var billingModel string
	method := http.MethodGet
	switch endpoint {
	case SeedanceEndpointCreate, SeedanceEndpointAudio:
		info, parseErr := ParseSeedanceRequest(body)
		if parseErr != nil {
			return nil, parseErr
		}
		model = info.Model
		if prepared, ok := ctx.Value(seedanceAudioQuoteContextKey{}).(preparedSeedanceAudioQuote); ok {
			upstreamModel, billingModel, quote = prepared.UpstreamModel, prepared.BillingModel, prepared.Quote
		} else {
			upstreamModel, billingModel, quote, err = s.ResolveSeedanceAudioQuote(ctx, getAPIKeyFromContext(c), account, info)
		}
		if err != nil {
			return nil, err
		}
		if endpoint == SeedanceEndpointAudio && quote == nil {
			return nil, fmt.Errorf("audio pricing is required")
		}
		body, err = sjson.SetBytes(body, "model", upstreamModel)
		if err != nil {
			return nil, err
		}
		if endpoint == SeedanceEndpointCreate && quote == nil {
			key := getAPIKeyFromContext(c)
			mapped, mapErr := s.videoChannelMapping(ctx, key, account, model)
			if mapErr != nil {
				return nil, mapErr
			}
			prospectiveModel := account.GetMappedModel(mapped)
			quotedBody, err := sjson.SetBytes(body, "model", prospectiveModel)
			if err != nil {
				return nil, err
			}
			prospectiveWireModel := gjson.GetBytes(quotedBody, "model").String()
			videoQuote, err = s.resolveVideoQuote(ctx, key, account, endpoint, model, mapped, prospectiveWireModel, "application/json", quotedBody)
			if err != nil {
				return nil, err
			}
			if videoQuote != nil {
				body, upstreamModel = quotedBody, prospectiveWireModel
			} else {
				// The prepared model may have been pinned before the strict
				// channel cache was refreshed. Resolve the body we will send.
				actualWireModel := gjson.GetBytes(body, "model").String()
				actualMapped := model
				if route, ok := ctx.Value(seedanceChannelMappingKey{}).(seedanceChannelMapping); ok && route.RequestedModel == model {
					actualMapped = route.Mapping.MappedModel
				} else if actualWireModel == prospectiveWireModel {
					actualMapped = mapped
				}
				if actualWireModel != prospectiveWireModel || actualMapped != mapped {
					videoQuote, err = s.resolveVideoQuote(ctx, key, account, endpoint, model, actualMapped, actualWireModel, "application/json", body)
					if err != nil {
						return nil, err
					}
				}
				upstreamModel = actualWireModel
			}
		}
		method = http.MethodPost
	case SeedanceEndpointDelete:
		method = http.MethodDelete
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, fmt.Errorf("seedance account missing api_key")
	}
	started := time.Now()
	if videoQuote != nil || videoTask != nil {
		ctx = WithHTTPUpstreamRedirectsDisabled(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if videoQuote != nil {
		req.GetBody = nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	if endpoint == SeedanceEndpointCreate && quote == nil {
		if videoQuote != nil {
			if err = validateVideoQuoteContentType("application/json", req.Header.Get("Content-Type"), body); err != nil {
				return nil, err
			}
		}
		if err = admitVideoQuote(ctx, videoQuote); err != nil {
			return nil, err
		}
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(started).Milliseconds())
	if err != nil {
		if videoQuote != nil {
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			return nil, unknownVideoCreateOutcome(videoQuote, resp, nil, "transport failure")
		}
		if quote != nil {
			// Even an upstream failover error can follow an accepted POST.
			// Do not expose it to the handler's automatic retry classifier.
			return nil, fmt.Errorf("audio creation outcome unknown")
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var tooLarge TooLargeWriter
	if c != nil && videoQuote == nil {
		tooLarge = openAITooLargeError
	}
	responseBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, tooLarge)
	if err != nil {
		if videoQuote != nil {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, nil, "response incomplete")
		}
		if quote != nil {
			return nil, fmt.Errorf("audio creation response incomplete")
		}
		return nil, err
	}
	// Do not retry ambiguous asynchronous creates: the upstream may already have
	// accepted a billable job. Preserve native error codes and response bodies.
	audioArtifacts := gjson.GetBytes(responseBody, "content.audios")
	audioArtifact := audioArtifacts.Exists() && audioArtifacts.Type != gjson.Null && (!audioArtifacts.IsArray() || len(audioArtifacts.Array()) > 0)
	if audioArtifact && resp.StatusCode >= 300 {
		if videoQuote != nil {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "unexpected artifact in upstream error")
		}
		return nil, fmt.Errorf("audio artifact returned with upstream error")
	}
	if videoTask != nil && resp.StatusCode >= 300 {
		return nil, fmt.Errorf("video upstream status %d", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		if videoQuote != nil && !definitiveVideoCreateRejection(resp.StatusCode, responseBody) {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "unconfirmed upstream rejection")
		}
		if endpoint == SeedanceEndpointCreate || endpoint == SeedanceEndpointAudio {
			observeAdaptiveCompletion(ctx, account, upstreamModel, started, resp.StatusCode, false)
		}
		if task != nil && gjson.GetBytes(responseBody, "id").Exists() {
			id := gjson.GetBytes(responseBody, "id")
			if id.Type != gjson.String || id.String() != upstreamTaskID {
				return nil, fmt.Errorf("audio error returned mismatched task ID")
			}
			responseBody, err = sjson.SetBytes(responseBody, "id", strings.TrimPrefix(task.ID, "seedance:"))
			if err != nil {
				return nil, err
			}
		}
		if c != nil && (quote == nil || !gjson.GetBytes(responseBody, "id").Exists()) {
			writeGrokMediaResponse(c, resp, responseBody, s.responseHeaderFilter)
		}
		return nil, fmt.Errorf("seedance upstream status %d", resp.StatusCode)
	}
	if videoQuote != nil {
		if videoCreateTaskID(endpoint, responseBody) == "" {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "missing or invalid task ID")
		}
		if seedanceAudioErrorPresent(responseBody) {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "error in accepted response")
		}
	}
	if endpoint != SeedanceEndpointDelete || len(responseBody) > 0 {
		if !gjson.ValidBytes(responseBody) || !gjson.ParseBytes(responseBody).IsObject() {
			return nil, fmt.Errorf("invalid seedance response JSON")
		}
	}
	if audioArtifact && (endpoint == SeedanceEndpointDelete || endpoint == SeedanceEndpointCreate || endpoint == SeedanceEndpointStatus && gjson.GetBytes(responseBody, "status").String() != "succeeded") {
		if videoQuote != nil {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "unexpected artifact in create response")
		}
		return nil, fmt.Errorf("audio artifact returned outside a settlement endpoint")
	}
	result := &OpenAIForwardResult{Model: model, BillingModel: billingModel, UpstreamModel: upstreamModel, Duration: time.Since(started), ResponseHeaders: resp.Header.Clone()}
	if quote != nil {
		result.AudioGeneration = true
		result.AudioOriginalModel = model
		result.AudioChannelMappedModel = quote.ChannelMappedModel
		result.AudioQuotedUnitPrice = &quote.UnitPrice
		result.AudioQuotedMultiplier = &quote.Multiplier
		result.AudioQuotedAccountMultiplier = &quote.AccountMultiplier
		result.AudioQuotedStatsPrice = quote.StatsPrice
		result.AudioReferenceVideo = quote.ReferenceVideo
	}
	if endpoint == SeedanceEndpointCreate || endpoint == SeedanceEndpointAudio {
		responseID := gjson.GetBytes(responseBody, "id")
		id := strings.TrimSpace(responseID.String())
		if responseID.Type != gjson.String || id == "" {
			return nil, fmt.Errorf("seedance create response missing task ID")
		}
		if quote != nil && endpoint == SeedanceEndpointCreate && gjson.GetBytes(responseBody, "status").String() == "succeeded" {
			return nil, fmt.Errorf("unexpected immediately completed audio task")
		}
		if quote != nil && endpoint == SeedanceEndpointCreate && (id != responseID.String() || !isSafeUpstreamPathSegment(id)) {
			return nil, fmt.Errorf("invalid upstream audio task ID")
		}
		if quote != nil && (seedanceAudioTerminalFailure(gjson.GetBytes(responseBody, "status").String()) || seedanceAudioErrorPresent(responseBody)) {
			return nil, fmt.Errorf("audio generation rejected by upstream")
		}
		if endpoint == SeedanceEndpointAudio {
			result.RequestID = fmt.Sprintf("seedance-audio:%d:%s", account.ID, id)
			info, _ := ParseSeedanceRequest(body)
			result.AudioReferenceVideo = info.AudioReferenceVideo
			result.AudioDurationMS = seedanceAudioDuration(responseBody)
			if result.AudioDurationMS <= 0 || result.AudioDurationMS > quote.MaxDurationMS || !seedanceAudioArtifactValid(responseBody) {
				return nil, fmt.Errorf("audio response missing valid usage.duration_ms")
			}
		} else {
			result.ResponseID = SeedanceTaskKey(id)
			result.AudioGeneration = quote != nil
		}
		observeAdaptiveCompletion(ctx, account, upstreamModel, started, resp.StatusCode, true)
	}
	if endpoint == SeedanceEndpointDelete {
		result.AudioTaskTerminal = seedanceAudioTerminalFailure(gjson.GetBytes(responseBody, "status").String())
	}
	if endpoint == SeedanceEndpointStatus {
		result.ResponseID = taskID
		result.UpstreamModel = gjson.GetBytes(responseBody, "model").String()
		status := gjson.GetBytes(responseBody, "status").String()
		result.AudioTaskTerminal = seedanceAudioTerminalFailure(status)
		if status == "succeeded" {
			result.Usage.OutputTokens = max(0, int(gjson.GetBytes(responseBody, "usage.completion_tokens").Int()))
			result.AudioDurationMS = seedanceAudioDuration(responseBody)
		}
	}
	if videoTask != nil {
		if audioArtifact {
			return nil, errVideoConflict
		}
		// A DELETE acknowledgement alone cannot prove cancellation.
		if endpoint != SeedanceEndpointDelete || len(responseBody) > 0 {
			if err = s.audioTasks.observeNativeVideo(ctx, videoTask, account, responseBody, false); err != nil {
				return nil, err
			}
			responseBody, err = rewriteVideoTaskIdentity(videoTask, responseBody)
			if err != nil {
				return nil, err
			}
		}
	} else if endpoint.IsVideoLookupRequest() {
		var pending *GrokVideoPendingBilling
		if task != nil {
			pending = &task.Snapshot.Quote
		} else if c != nil && getAPIKeyFromContext(c) != nil {
			key := getAPIKeyFromContext(c)
			var loadErr error
			pending, loadErr = s.LoadGrokVideoPendingBilling(ctx, taskID, key.UserID, key.ID)
			if loadErr != nil {
				return nil, loadErr
			}
		}
		if pending != nil && pending.AudioGeneration {
			result.AudioGeneration = true
			if endpoint == SeedanceEndpointStatus || result.AudioTaskTerminal || gjson.GetBytes(responseBody, "id").Exists() {
				id := gjson.GetBytes(responseBody, "id")
				if id.Type != gjson.String || id.String() != upstreamTaskID {
					return nil, fmt.Errorf("audio status returned mismatched task ID")
				}
				if gjson.GetBytes(responseBody, "status").String() == "succeeded" && (!pending.ValidAudioBillingSnapshot() || result.AudioDurationMS <= 0 || result.AudioDurationMS > pending.AudioMaxDurationMS || !seedanceAudioArtifactValid(responseBody)) {
					return nil, fmt.Errorf("audio completion missing valid artifact or duration")
				}
			}
			if task != nil && gjson.GetBytes(responseBody, "id").Exists() {
				responseBody, err = sjson.SetBytes(responseBody, "id", strings.TrimPrefix(task.ID, "seedance:"))
				if err != nil {
					return nil, err
				}
			}
		}
	}
	if alias != nil && len(responseBody) > 0 {
		responseBody, err = rewriteNativeVideoIdentity(alias.Protocol, alias.UpstreamID, alias.PublicID, responseBody)
		if err != nil {
			return nil, err
		}
	}
	if audioArtifact && !result.AudioGeneration {
		if videoQuote != nil {
			return nil, unknownVideoCreateOutcome(videoQuote, resp, responseBody, "unexpected audio artifact in video response")
		}
		return nil, fmt.Errorf("audio artifact lacks persisted pricing snapshot")
	}
	if videoQuote != nil {
		result.VideoQuote = videoQuote
		result.BillingModel = videoQuote.Input.Model
		result.VideoResponseBody = responseBody
		result.VideoResponseStatus = resp.StatusCode
	} else if result.AudioGeneration {
		result.SeedanceResponseBody = responseBody
		result.SeedanceResponseStatus = resp.StatusCode
	} else if s.deferLegacyVideoCreate(ctx, endpoint) {
		result.VideoResponseBody = responseBody
		result.VideoResponseStatus = resp.StatusCode
	} else if c != nil {
		writeGrokMediaResponse(c, resp, responseBody, s.responseHeaderFilter)
	}
	return result, nil
}

// The winning ledger row supplies the public ID, including concurrent replays.
func rewriteSeedanceAudioTaskID(result *OpenAIForwardResult, taskID string) error {
	body, err := sjson.SetBytes(result.SeedanceResponseBody, "id", strings.TrimPrefix(taskID, "seedance:"))
	if err == nil {
		result.SeedanceResponseBody = body
	}
	return err
}

func seedanceAudioDuration(body []byte) int64 {
	value := gjson.GetBytes(body, "usage.duration_ms")
	if value.Type != gjson.Number || value.Float() != float64(value.Int()) || value.Int() <= 0 || value.Int() > 2160000 {
		return 0
	}
	if seedanceAudioErrorPresent(body) {
		return 0
	}
	return value.Int()
}

type SeedanceAudioQuote struct {
	UnitPrice          float64
	StatsPrice         *float64
	Multiplier         float64
	AccountMultiplier  float64
	ReferenceVideo     bool
	MaxDurationMS      int64
	ChannelMappedModel string
}

func (s *OpenAIGatewayService) ResolveSeedanceAudioQuote(ctx context.Context, key *APIKey, account *Account, info GrokMediaRequestInfo) (string, string, *SeedanceAudioQuote, error) {
	mapped := info.Model
	source := BillingModelSourceRequested
	if key != nil && key.GroupID != nil {
		mapping := s.ResolveChannelMapping(ctx, *key.GroupID, info.Model)
		if route, ok := ctx.Value(seedanceChannelMappingKey{}).(seedanceChannelMapping); ok && route.RequestedModel == info.Model {
			mapping = route.Mapping
		}
		mapped = mapping.MappedModel
		if mapping.BillingModelSource != "" {
			source = mapping.BillingModelSource
		}
	}
	upstream := account.GetMappedModel(mapped)
	billingModel := info.Model
	switch source {
	case BillingModelSourceUpstream, BillingModelSourceResponse:
		billingModel = upstream
	case BillingModelSourceChannelMapped:
		billingModel = mapped
	}
	for _, candidate := range usageBillingModelCandidates(billingModel, upstream, mapped, info.Model) {
		p := s.resolveOpenAIChannelPricing(ctx, candidate, key)
		if p == nil {
			continue
		}
		if p.Mode != BillingModeAudio {
			return upstream, info.Model, nil, nil
		}
		cost, err := calculateAudioDurationCost(p.channelPricing, 1000, info.AudioReferenceVideo, 1)
		if err != nil {
			return "", "", nil, err
		}
		quote := &SeedanceAudioQuote{UnitPrice: cost.TotalCost, ReferenceVideo: info.AudioReferenceVideo, MaxDurationMS: info.AudioMaxDurationMS, ChannelMappedModel: mapped, Multiplier: 1, AccountMultiplier: account.BillingRateMultiplier()}
		if quote.MaxDurationMS <= 0 {
			quote.MaxDurationMS = seedanceDefaultMaxAudioDurationMS
		}
		if key != nil && key.Group != nil && key.GroupID != nil {
			quote.StatsPrice = resolveAudioStatsCost(ctx, s.channelService, account.ID, *key.GroupID, info.Model, mapped, upstream, 1000, info.AudioReferenceVideo, quote.UnitPrice)
			if quote.StatsPrice == nil {
				quote.StatsPrice = &quote.UnitPrice
			}
			quote.Multiplier = s.ResolveUserGroupRateMultiplier(ctx, key.UserID, *key.GroupID, key.Group.RateMultiplier)
			if key.Group.ProfitControlEnabled {
				if account.RateMultiplier == nil || math.IsNaN(*account.RateMultiplier) || math.IsInf(*account.RateMultiplier, 0) || *account.RateMultiplier < 0 {
					return "", "", nil, &AudioProfitVetoError{}
				}
				statsRate := quote.UnitPrice
				if quote.StatsPrice != nil {
					statsRate = *quote.StatsPrice
				}
				if profitControlOverThreshold(statsRate*account.BillingRateMultiplier(), quote.UnitPrice*quote.Multiplier*(1-key.Group.ProfitMinMargin-key.Group.ProfitSafetyBuffer)) {
					return "", "", nil, &AudioProfitVetoError{}
				}
			}
		}
		if quote.Multiplier < 0 || !isFiniteContextPrice(quote.UnitPrice*float64(quote.MaxDurationMS)/1000*quote.Multiplier) || quote.AccountMultiplier < 0 || !isFiniteContextPrice(quote.AccountMultiplier) {
			return "", "", nil, fmt.Errorf("invalid audio pricing multiplier or reservation amount")
		}
		return upstream, candidate, quote, nil
	}
	return upstream, info.Model, nil, nil
}

func seedanceAudioTerminalFailure(status string) bool {
	return status == "failed" || status == "cancelled" || status == "canceled" || status == "expired"
}

func seedanceAudioErrorPresent(body []byte) bool {
	err := gjson.GetBytes(body, "error")
	return err.Exists() && err.Type != gjson.Null
}

func seedanceAudioArtifactValid(body []byte) bool {
	if seedanceAudioErrorPresent(body) {
		return false
	}
	status := gjson.GetBytes(body, "status").String()
	if status != "" && status != "succeeded" {
		return false
	}
	audios := gjson.GetBytes(body, "content.audios")
	if !audios.IsArray() || len(audios.Array()) == 0 {
		return false
	}
	for _, audio := range audios.Array() {
		if url := audio.Get("url"); url.Type != gjson.String || strings.TrimSpace(url.String()) == "" {
			return false
		}
	}
	return true
}

func (s *OpenAIGatewayService) WriteSeedanceResponse(c *gin.Context, result *OpenAIForwardResult) {
	if result == nil || result.SeedanceResponseStatus == 0 {
		return
	}
	response := &http.Response{StatusCode: result.SeedanceResponseStatus, Header: result.ResponseHeaders}
	writeGrokMediaResponse(c, response, result.SeedanceResponseBody, s.responseHeaderFilter)
}

type seedanceAudioQuoteContextKey struct{}
type preparedSeedanceAudioQuote struct {
	UpstreamModel string
	BillingModel  string
	Quote         *SeedanceAudioQuote
}

func WithSeedanceAudioQuote(ctx context.Context, upstreamModel, billingModel string, quote *SeedanceAudioQuote) context.Context {
	return context.WithValue(ctx, seedanceAudioQuoteContextKey{}, preparedSeedanceAudioQuote{upstreamModel, billingModel, quote})
}

// WithSeedanceChannelMapping pins the routing model and original billing alias.
func WithSeedanceChannelMapping(ctx context.Context, requested string, mapping ChannelMappingResult) context.Context {
	return WithMediaChannelMapping(ctx, requested, mapping)
}

// WithMediaChannelMapping keeps requested-model restrictions intact while
// the scheduler matches the channel alias against account model mappings.
func WithMediaChannelMapping(ctx context.Context, requested string, mapping ChannelMappingResult) context.Context {
	return context.WithValue(ctx, seedanceChannelMappingKey{}, seedanceChannelMapping{RequestedModel: requested, Mapping: mapping})
}

type seedanceChannelMappingKey struct{}
type seedanceChannelMapping struct {
	RequestedModel string
	Mapping        ChannelMappingResult
}

// ValidAudioBillingSnapshot prevents a missing frozen quote from falling back to live pricing.
func (p *GrokVideoPendingBilling) ValidAudioBillingSnapshot() bool {
	if p == nil || !p.AudioGeneration || strings.TrimSpace(p.Model) == "" || strings.TrimSpace(p.BillingModel) == "" {
		return false
	}
	for _, value := range []*float64{p.AudioQuotedUnitPrice, p.AudioQuotedStatsPrice, p.AudioQuotedMultiplier, p.AudioQuotedAccountMultiplier} {
		if value == nil || *value < 0 || !isFiniteContextPrice(*value) {
			return false
		}
	}
	return p.AudioMaxDurationMS > 0 && p.AudioMaxDurationMS <= 2160000
}
