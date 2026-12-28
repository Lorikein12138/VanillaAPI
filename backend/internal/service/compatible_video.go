package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	CompatibleVideoCreate            GrokMediaEndpoint = "compatible_video_create"
	CompatibleVideoStatus            GrokMediaEndpoint = "compatible_video_status"
	CompatibleVideoEvents            GrokMediaEndpoint = "compatible_video_events"
	VideoProtocolCompatible                            = "video_generations"
	OpenAIVideoGenerationsEnabledKey                   = "openai_video_generations_enabled"
)

func validCompatibleVideoBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && u.RawQuery == "" && u.Fragment == ""
}

// IsCompatibleVideoPlatform identifies the account platforms that can opt into this protocol.
func IsCompatibleVideoPlatform(platform string) bool {
	return platform == PlatformOpenAI || platform == PlatformGrok
}

// The compatible endpoint uses its selected platform's channel mapping and
// the account's own model mapping, independent of text-model family detection.
func compatibleVideoSchedulingModelSupported(ctx context.Context, account *Account, requestedModel string) bool {
	mapped := resolveOpenAIVideoSchedulingModel(ctx, nil, nil, account, requestedModel)
	strength := compatibleVideoClaimStrength(account, mapped)
	if strength == CompositeClaimNone {
		return false
	}
	if source, _ := CompositeRouteSourceFromContext(ctx); source == CompositeRouteSourceAccountPool || source == CompositeRouteSourceAccount {
		required, ok := ctx.Value(ctxkey.CompositeRequiredClaimStrength).(CompositeClaimStrength)
		return !ok || strength >= required
	}
	return true
}

func compatibleVideoClaimStrength(account *Account, mapped string) CompositeClaimStrength {
	if !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations) || !account.isModelMappingSupported(mapped) {
		return CompositeClaimNone
	}
	mapping := account.GetModelMapping()
	if strength := compositeMappingClaimStrength(account, mapping, mapped); strength != CompositeClaimNone {
		return strength
	}
	// A deliberately unrestricted compatible account can serve relay-specific
	// model names, but a precise declared account mapping takes precedence.
	if len(mapping) == 0 || account.IsOpenAIPassthroughEnabled() && !account.IsOpenAIPassthroughModelFilterEnabled() {
		return CompositeClaimWildcard
	}
	return CompositeClaimNone
}

func (s *GatewayService) resolveCompatibleVideoModelOwnership(ctx context.Context, groupID int64, model string) (CompositeModelOwnership, error) {
	if s == nil || s.accountRepo == nil || groupID <= 0 || strings.TrimSpace(model) == "" {
		return CompositeModelOwnership{}, nil
	}
	platforms := []string{PlatformOpenAI, PlatformGrok}
	accounts, err := s.accountRepo.ListModelAvailabilityCandidates(ctx, &groupID, platforms, false)
	if err != nil {
		return CompositeModelOwnership{}, err
	}
	models := make(map[string]string, len(platforms))
	for _, platform := range platforms {
		models[platform] = s.ResolveChannelMapping(WithResolvedTargetPlatform(ctx, platform), groupID, model).MappedModel
	}
	strongPlatforms := make(map[string]struct{})
	wildcardPlatforms := make(map[string]struct{})
	for i := range accounts {
		account := &accounts[i]
		switch compatibleVideoClaimStrength(account, models[account.Platform]) {
		case CompositeClaimExplicit:
			strongPlatforms[account.Platform] = struct{}{}
		case CompositeClaimWildcard:
			wildcardPlatforms[account.Platform] = struct{}{}
		}
	}
	return compositeOwnershipFromClaims(CompositeModelOwnership{}, strongPlatforms, wildcardPlatforms), nil
}

func compatibleVideoPrincipal(a *Account) string {
	if a == nil || !IsCompatibleVideoPlatform(a.Platform) || a.Type != AccountTypeAPIKey {
		return ""
	}
	key := strings.TrimSpace(a.GetCredential("api_key"))
	if key == "" {
		return ""
	}
	// Header overrides cannot replace the Bearer credential, but a custom
	// tenant header may also identify the upstream principal.
	payload, err := json.Marshal(struct {
		Key       string
		Overrides map[string]string
	}{key, a.GetHeaderOverrides()})
	if err != nil {
		return ""
	}
	return HashUsageRequestPayload(append([]byte("compatible-video-principal-v1\x00"), payload...))
}

func (e GrokMediaEndpoint) IsCompatibleVideo() bool {
	return e == CompatibleVideoCreate || e == CompatibleVideoStatus || e == CompatibleVideoEvents
}

func compatibleVideoInteger(raw json.RawMessage) (int, error) {
	value := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &value); err != nil {
			return 0, err
		}
	}
	v, err := strconv.ParseInt(value, 10, 32)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("expected a positive integer")
	}
	return int(v), nil
}

// Parse the same resolution aliases in a request and each completed output.
// Keep numbers in their wire representation to reject fractions and exponents.
type compatibleVideoSize struct {
	resolution    string
	width, height int
}

func (s *compatibleVideoSize) add(name string, value gjson.Result) bool {
	raw := value.Raw
	if value.Type == gjson.String {
		raw = value.Str
	} else if value.Type != gjson.Number {
		return false
	}
	if name == "width" || name == "height" {
		n, ok := videoPixels(strings.TrimSpace(raw))
		if name == "width" {
			s.width = n
		} else {
			s.height = n
		}
		return ok
	}
	r, ok := LookupVideoBillingResolution(raw)
	if !ok || s.resolution != "" && s.resolution != r {
		return false
	}
	s.resolution = r
	return true
}

func (s compatibleVideoSize) resolve() (string, bool) {
	if s.width == 0 && s.height == 0 {
		return s.resolution, true
	}
	short := min(s.width, s.height)
	r := strconv.Itoa(short) + "p"
	if short == 0 || s.resolution != "" && s.resolution != r {
		return "", false
	}
	return r, true
}

func parseCompatibleVideoSpec(contentType string, body []byte) (VideoPricingInput, error) {
	input := VideoPricingInput{Count: 1}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || media != "application/json" || !json.Valid(body) {
		return input, fmt.Errorf("video generations requires a JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(body))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return input, fmt.Errorf("video generations requires a JSON object")
	}
	seen := map[string]bool{}
	var size compatibleVideoSize
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return input, err
		}
		name, ok := key.(string)
		if !ok {
			return input, fmt.Errorf("invalid video field name")
		}
		if seen[name] {
			return input, fmt.Errorf("duplicate video field %s", name)
		}
		seen[name] = true
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return input, err
		}
		switch name {
		case "model":
			if json.Unmarshal(raw, &input.Model) != nil || input.Model == "" || strings.TrimSpace(input.Model) != input.Model {
				return input, fmt.Errorf("invalid video model")
			}
		case "duration", "duration_seconds":
			v, err := compatibleVideoInteger(raw)
			if err != nil || input.DurationSeconds != 0 && input.DurationSeconds != v {
				return input, fmt.Errorf("invalid or conflicting video duration")
			}
			input.DurationSeconds = v
		case "size", "resolution", "width", "height":
			if !size.add(name, gjson.ParseBytes(raw)) {
				return input, fmt.Errorf("invalid or conflicting video resolution")
			}
		case "n", "count":
			v, err := compatibleVideoInteger(raw)
			other := "n"
			if name == "n" {
				other = "count"
			}
			if err != nil || seen[other] && input.Count != v {
				return input, fmt.Errorf("invalid or conflicting video count")
			}
			input.Count = v
		}
	}
	if input.Model == "" {
		return input, fmt.Errorf("model is required")
	}
	resolution, ok := size.resolve()
	if !ok {
		return input, fmt.Errorf("invalid or conflicting video resolution")
	}
	input.Resolution = resolution
	return input, nil
}

func ParseCompatibleVideoRequest(contentType string, body []byte) (GrokMediaRequestInfo, error) {
	spec, err := parseCompatibleVideoSpec(contentType, body)
	if err != nil {
		return GrokMediaRequestInfo{}, err
	}
	info := GrokMediaRequestInfo{Model: spec.Model, N: spec.Count, Resolution: spec.Resolution, DurationSeconds: spec.DurationSeconds, Prompt: gjson.GetBytes(body, "prompt").String()}
	for _, name := range []string{"image", "first_frame", "last_frame", "first_frame_image", "last_frame_image", "reference_images"} {
		field := gjson.GetBytes(body, name)
		if field.Type == gjson.String {
			info.InputImageURLs = append(info.InputImageURLs, field.String())
			continue
		}
		for _, item := range field.Array() {
			if item.Type == gjson.String {
				info.InputImageURLs = append(info.InputImageURLs, item.String())
			}
		}
	}
	return info, nil
}

// These fields belong to gateway billing and are never sent to a compatible
// provider. All generation-specific parameters are otherwise left intact.
var compatibleVideoPrivateFields = []string{"estimated_cost", "actual_cost", "total_cost", "cost", "billing_model", "billing_mode", "account_stats_cost", "account_id", "group_id", "user_id", "api_key_id", "rate_multiplier", "account_rate_multiplier", "video_request_price_tiers", "pricing", "quote"}

func compatibleVideoIdentityPresent(body []byte) bool {
	for _, path := range []string{"task_no", "error.task_no", "data.task_no"} {
		value := gjson.GetBytes(body, path)
		if value.Exists() && value.Type != gjson.Null {
			return true
		}
	}
	return false
}
func definitiveCompatibleVideoRejection(status int, body []byte) bool {
	if status < 400 || status >= 500 || status == http.StatusRequestTimeout || status == http.StatusConflict || compatibleVideoIdentityPresent(body) {
		return false
	}
	urls := map[string]bool{}
	collectCompatibleURLs(gjson.ParseBytes(body), urls)
	if len(urls) > 0 {
		return false
	}
	if definitiveVideoCreateRejection(status, body) {
		return true
	}
	return gjson.GetBytes(body, "error_code").String() != "" && gjson.GetBytes(body, "error_message").String() != ""
}
func compatibleVideoIncomplete(body []byte) bool {
	for _, path := range []string{"error.code", "error.type", "code", "error_code"} {
		if gjson.GetBytes(body, path).String() == "task_incomplete" {
			return true
		}
	}
	return false
}

func compatibleVideoID(body []byte) string {
	var id string
	for _, path := range []string{"task_no", "error.task_no", "data.task_no"} {
		value := gjson.GetBytes(body, path)
		if !value.Exists() || value.Type == gjson.Null {
			continue
		}
		if value.Type != gjson.String || !isSafeUpstreamPathSegment(value.String()) || id != "" && id != value.String() {
			return ""
		}
		id = value.String()
	}
	return id
}

func (s *OpenAIGatewayService) ForwardCompatibleVideo(ctx context.Context, c *gin.Context, account *Account, endpoint GrokMediaEndpoint, publicID string, body []byte, contentType string) (*OpenAIForwardResult, error) {
	if account == nil || !endpoint.IsCompatibleVideo() {
		return nil, errVideoConflict
	}
	task, err := videoTaskForRequest(ctx, account, VideoProtocolCompatible, publicID)
	if err != nil {
		return nil, err
	}
	if endpoint == CompatibleVideoCreate {
		if !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations) {
			return nil, errVideoConflict
		}
	} else if task == nil || task.Snapshot.Video.PrincipalHash == "" || task.Snapshot.Video.PrincipalHash != compatibleVideoPrincipal(account) {
		return nil, errVideoConflict
	} else if headerOverrideScopeFromContext(ctx) == nil {
		// Worker polls carry the same owner-scoped header variables as the creation.
		ctx = WithHeaderOverrideRequestScope(ctx, task.UserID, task.APIKeyID, &task.GroupID)
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	setWorkbenchMediaOrigin(ctx, base)
	key := strings.TrimSpace(account.GetCredential("api_key"))
	if key == "" {
		return nil, errVideoConflict
	}
	if endpoint != CompatibleVideoCreate {
		strict := task.Snapshot.Video.Quote.StrictResolution
		if o := task.Snapshot.Video.Observation; strict && o != nil && o.Failed && o.InvalidSpec {
			return videoSpecFailed(c, task.PublicID)
		}
		statusBody, statusResponse, err := s.compatibleVideoGET(ctx, account, base, key, "/v1/tasks/"+task.UpstreamID)
		if err != nil {
			var duplicate *duplicateVideoSpecError
			if !strict || !errors.As(err, &duplicate) || duplicate.taskID != "" && duplicate.taskID != task.UpstreamID {
				return nil, err
			}
			if duplicate.completed {
				return s.audioTasks.handleVideoSpecConflict(ctx, c, task)
			}
			if !duplicate.failed {
				return nil, err
			}
			statusBody, err = json.Marshal(gin.H{"task_no": task.UpstreamID, "status": "failed"})
			if err != nil {
				return nil, err
			}
		}
		if statusResponse.StatusCode != http.StatusOK {
			if c == nil {
				return nil, errVideoConflict
			}
			c.JSON(statusResponse.StatusCode, gin.H{"error": gin.H{"type": "upstream_error", "message": "Video task status unavailable"}})
			return &OpenAIForwardResult{}, nil
		}
		responseBody, err := rewriteCompatibleVideoBody(statusBody, task.UpstreamID, task.PublicID)
		if err != nil {
			return nil, err
		}
		observation, err := compatibleVideoObservationForSnapshot(statusBody, task.UpstreamID, false, strict)
		if err != nil {
			return nil, err
		}
		if observation.Count == 0 && !observation.Failed {
			responseBody, err = compatibleVideoPendingMetadata(responseBody)
			if err != nil {
				return nil, err
			}
		}
		if err = s.audioTasks.ObserveVideo(ctx, task, observation); err != nil {
			if errors.Is(err, errVideoSpecPending) {
				return s.audioTasks.handleVideoSpecConflict(ctx, c, task)
			}
			return nil, err
		}
		response := statusResponse
		if endpoint == CompatibleVideoEvents {
			responseBody, response, err = s.compatibleVideoGET(ctx, account, base, key, "/v1/tasks/"+task.UpstreamID+"/events")
			if err != nil {
				return nil, err
			}
			if response.StatusCode != http.StatusOK {
				return nil, errVideoConflict
			}
			if err = validateCompatibleVideoSnapshotEvents(responseBody, statusBody, observation, strict); err != nil {
				return nil, err
			}
			responseBody, err = rewriteCompatibleVideoBody(responseBody, task.UpstreamID, task.PublicID)
			if err != nil {
				return nil, err
			}
		}
		if c != nil {
			c.Data(response.StatusCode, "application/json", responseBody)
		}
		return &OpenAIForwardResult{}, nil
	}
	info, err := parseCompatibleVideoSpec(contentType, body)
	if err != nil {
		return nil, &GrokMediaInputValidationError{Reason: err.Error()}
	}
	apiKey := getAPIKeyFromContext(c)
	mapped, err := s.videoChannelMapping(ctx, apiKey, account, info.Model)
	if err != nil {
		return nil, err
	}
	if !account.isModelMappingSupported(mapped) {
		return nil, &GrokMediaInputValidationError{Reason: "video mapped model is not enabled on selected account"}
	}
	upstream := account.GetMappedModel(mapped)
	body, err = sjson.SetBytes(body, "model", upstream)
	if err != nil {
		return nil, err
	}
	for _, field := range compatibleVideoPrivateFields {
		body, err = sjson.DeleteBytes(body, field)
		if err != nil {
			return nil, err
		}
	}
	quote, err := s.resolveVideoQuote(ctx, apiKey, account, endpoint, info.Model, mapped, upstream, contentType, body)
	if err != nil {
		return nil, err
	}
	if quote == nil {
		return nil, ErrVideoPriceNotFound
	}
	upstreamCtx, cancel := detachUpstreamContext(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(upstreamCtx), http.MethodPost, buildOpenAIEndpointURL(base, "/v1/video/generations"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	if err = validateVideoQuoteContentType(contentType, req.Header.Get("Content-Type"), body); err != nil {
		return nil, err
	}
	if err = admitVideoQuote(ctx, quote); err != nil {
		return nil, err
	}
	start := time.Now()
	defer func() { SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(start).Milliseconds()) }()
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	response, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, unknownVideoCreateOutcome(quote, response, nil, "transport failure")
	}
	defer func() { _ = response.Body.Close() }()
	responseBody, err := ReadUpstreamResponseBody(response.Body, s.cfg, c, nil)
	if err != nil {
		return nil, unknownVideoCreateOutcome(quote, response, nil, "unreadable response")
	}
	responseBody, err = canonicalCompatibleVideoJSON(responseBody)
	var duplicate *duplicateVideoSpecError
	if errors.As(err, &duplicate) && duplicate.taskID != "" {
		// Recover only safe protocol metadata. The duplicate fields never
		// reach the caller, the observation ledger or the cost calculator.
		metadata := videoSpecPending(duplicate.taskID)
		switch {
		case response.StatusCode == http.StatusGatewayTimeout && duplicate.incomplete:
			metadata["error_code"] = "task_incomplete"
		case response.StatusCode < 300 && duplicate.failed:
			metadata = gin.H{"task_no": duplicate.taskID, "status": "failed"}
		}
		responseBody, err = json.Marshal(metadata)
	}
	if err != nil {
		return nil, unknownVideoCreateOutcome(quote, response, nil, "invalid response JSON")
	}
	id := compatibleVideoID(responseBody)
	observation, obsErr := compatibleVideoObservation(responseBody, id, true)
	if response.StatusCode >= 300 {
		incomplete := response.StatusCode == http.StatusGatewayTimeout && id != "" && compatibleVideoIncomplete(responseBody)
		rejected := definitiveCompatibleVideoRejection(response.StatusCode, responseBody)
		if incomplete {
			// The caller must poll this accepted task; do not treat 504 as retryable.
			urls := map[string]bool{}
			collectCompatibleURLs(gjson.ParseBytes(responseBody), urls)
			if len(urls) > 0 {
				return nil, unknownVideoCreateOutcome(quote, response, responseBody, "incomplete task contains unverified result")
			}
		} else if !rejected {
			return nil, unknownVideoCreateOutcome(quote, response, responseBody, "unconfirmed upstream rejection")
		}
	} else if obsErr != nil || id == "" && observation.Count == 0 && !observation.Failed {
		return nil, unknownVideoCreateOutcome(quote, response, responseBody, "unconfirmed upstream response")
	}
	return &OpenAIForwardResult{Model: info.Model, UpstreamModel: upstream, VideoQuote: quote, VideoResponseBody: responseBody, VideoResponseStatus: response.StatusCode, ResponseHeaders: response.Header}, nil
}

func (s *OpenAIGatewayService) compatibleVideoGET(ctx context.Context, account *Account, base, key, path string) ([]byte, *http.Response, error) {
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), http.MethodGet, buildOpenAIEndpointURL(base, path), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	response, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := ReadUpstreamResponseBody(response.Body, s.cfg, nil, nil)
	if err == nil && response.StatusCode == http.StatusOK {
		body, err = canonicalCompatibleVideoJSON(body)
	}
	return body, response, err
}
