package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

func (e GrokMediaEndpoint) IsVideoCreate() bool {
	return e == CompatibleVideoCreate || e == GrokMediaEndpointVideosGenerations || e == GrokMediaEndpointVideosEdits || e == GrokMediaEndpointVideosExtensions || e == SeedanceEndpointCreate
}

// parseVideoQuoteSpec checks the final wire body independently of the legacy
// clamped parser. Unknown provider defaults must never select a request tier.
func parseVideoQuoteSpec(endpoint GrokMediaEndpoint, contentType string, body []byte) (VideoPricingInput, error) {
	if endpoint == CompatibleVideoCreate {
		return parseCompatibleVideoSpec(contentType, body)
	}
	fields := map[string]string{}
	add := func(name, value string) error {
		switch name {
		case "duration", "resolution", "n", "model":
			if _, exists := fields[name]; exists {
				return fmt.Errorf("duplicate video field %s", name)
			}
			fields[name] = value
		}
		return nil
	}
	decode := json.NewDecoder(bytes.NewReader(body))
	if json.Valid(body) {
		tok, err := decode.Token()
		if err != nil || tok != json.Delim('{') {
			return VideoPricingInput{}, fmt.Errorf("video body must be an object")
		}
		for decode.More() {
			key, err := decode.Token()
			if err != nil {
				return VideoPricingInput{}, err
			}
			var raw json.RawMessage
			if err := decode.Decode(&raw); err != nil {
				return VideoPricingInput{}, err
			}
			name, ok := key.(string)
			if !ok {
				return VideoPricingInput{}, fmt.Errorf("video body field must be a string")
			}
			value := string(raw)
			if name == "resolution" || name == "model" {
				var str string
				if err := json.Unmarshal(raw, &str); err != nil {
					str = ""
				}
				value = str
			}
			if err := add(name, value); err != nil {
				return VideoPricingInput{}, err
			}
		}
	} else {
		media, params, err := mime.ParseMediaType(contentType)
		if err != nil || media != "multipart/form-data" || params["boundary"] == "" {
			return VideoPricingInput{}, fmt.Errorf("invalid video request body")
		}
		reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return VideoPricingInput{}, err
			}
			if part.FileName() != "" {
				continue
			}
			if part.FormName() != "duration" && part.FormName() != "resolution" && part.FormName() != "n" && part.FormName() != "model" {
				continue
			}
			data, err := io.ReadAll(part)
			if err != nil {
				return VideoPricingInput{}, err
			}
			value := strings.TrimSpace(string(data))
			if part.FormName() == "model" {
				value = string(data)
			}
			if err := add(part.FormName(), value); err != nil {
				return VideoPricingInput{}, err
			}
		}
	}
	result := VideoPricingInput{Model: fields["model"], Count: 1}
	if n, exists := fields["n"]; exists && n != "1" {
		return result, fmt.Errorf("one output is supported per video task")
	}
	grok := endpoint == GrokMediaEndpointVideosGenerations || endpoint == GrokMediaEndpointVideosEdits || endpoint == GrokMediaEndpointVideosExtensions
	bounds := videoOutputBounds(endpoint)
	duration, exists := fields["duration"]
	if !exists && grok {
		duration = "8"
	}
	seconds, err := strconv.Atoi(duration)
	if err != nil || seconds <= 0 || (bounds.MaxDurationSeconds > 0 && seconds > bounds.MaxDurationSeconds) {
		return result, fmt.Errorf("invalid video duration")
	}
	resolution, exists := fields["resolution"]
	if !exists && grok {
		resolution = "480p"
	}
	resolution, ok := lookupNativeVideoBillingResolution(resolution)
	if !ok {
		return result, fmt.Errorf("invalid video resolution")
	}
	result.DurationSeconds = seconds
	result.Resolution = resolution
	return result, nil
}

// The account header policy runs before admission. Ensure the declared wire
// content type still describes the exact body used to select the price.
func validateVideoQuoteContentType(original, actual string, body []byte) error {
	media, params, err := mime.ParseMediaType(actual)
	if err == nil {
		if json.Valid(body) && media == "application/json" && (params["charset"] == "" || strings.EqualFold(params["charset"], "utf-8")) {
			return nil
		}
		if !json.Valid(body) && media == "multipart/form-data" {
			_, expected, err := mime.ParseMediaType(original)
			if err == nil && params["boundary"] != "" && params["boundary"] == expected["boundary"] {
				return nil
			}
		}
	}
	return &GrokMediaInputValidationError{Reason: "video content type does not match the priced request body"}
}

// VideoOutputBounds are supplied by the native video protocol when its
// maximum output duration and possible resolutions are known.
type VideoOutputBounds struct {
	MaxDurationSeconds int
	Resolutions        []string
}

func videoOutputBounds(endpoint GrokMediaEndpoint) VideoOutputBounds {
	switch endpoint {
	case GrokMediaEndpointVideosGenerations, GrokMediaEndpointVideosEdits, GrokMediaEndpointVideosExtensions:
		return VideoOutputBounds{MaxDurationSeconds: 15, Resolutions: append([]string(nil), nativeVideoBillingResolutions...)}
	default:
		return VideoOutputBounds{}
	}
}

// For a workbench Ark request the editor always supplies a native resolution
// and bounded duration. Hold against the complete selectable range and reject
// a settlement over the confirmed limit. Do not assume that contract for API
// callers which may supply other durations or rely on provider defaults.
func workbenchVideoBounds(endpoint GrokMediaEndpoint) VideoOutputBounds {
	if endpoint == SeedanceEndpointCreate {
		return VideoOutputBounds{MaxDurationSeconds: VideoBillingMaxDurationSeconds, Resolutions: append([]string(nil), nativeVideoBillingResolutions...)}
	}
	return videoOutputBounds(endpoint)
}

// VideoQuote is a serializable snapshot of the selected account and terms at
// admission. The task ledger owns it after acceptance.
type VideoQuote struct {
	Media                *MediaPriceSnapshot `json:",omitempty"`
	Input                VideoPricingInput
	Customer             VideoPriceSelection
	AccountSelection     *VideoPriceSelection
	AccountSecondPrices  map[string]float64
	CustomerSecondPrices map[string]float64
	AccountMultiplier    float64
	AccountID            int64
	OriginalModel        string
	ChannelMappedModel   string
	UpstreamModel        string
	Endpoint             GrokMediaEndpoint
	OutputBounds         VideoOutputBounds
	QuotedAmount         float64
	ReservedAmount       float64
	ProfitThreshold      *float64
	ProfitRevenueFactor  float64
	AccountCostUnknown   bool
	CompletedOutputs     []VideoOutputSpec `json:",omitempty"`
	// Previously admitted tasks retain their original unquoted-output fallback.
	StrictResolution bool `json:",omitempty"`
}

func (q *VideoQuote) CustomerCost(count int, resolution string, duration int) (*CostBreakdown, error) {
	if len(q.CompletedOutputs) > 0 {
		clone := *q
		clone.CompletedOutputs = nil
		total := &CostBreakdown{BillingMode: string(BillingModeVideo)}
		for _, output := range q.CompletedOutputs {
			if q.StrictResolution && output.InvalidSpec {
				return nil, ErrVideoPriceNotFound
			}
			cost, err := clone.CustomerCost(1, output.Resolution, output.DurationSeconds)
			if err != nil {
				return nil, err
			}
			total.TotalCost += cost.TotalCost
			total.ActualCost += cost.ActualCost
		}
		if !validVideoUnitPrice(total.TotalCost) || !validVideoUnitPrice(total.ActualCost) {
			return nil, ErrVideoPriceNotFound
		}
		return total, nil
	}
	input := q.Input
	input.Count = count
	selection := q.Customer
	if selection.Unit == VideoPricingUnitPerSecond {
		if duration > 0 {
			input.DurationSeconds = duration
		}
		// A missing specification uses the admission contract. A different
		// measured short edge must have its own price in the frozen snapshot.
		if price, ok := q.CustomerSecondPrices[resolution]; ok {
			selection.UnitPrice = price
		} else if q.StrictResolution && resolution != "" && resolution != input.Resolution {
			return nil, ErrVideoPriceNotFound
		}
	} else if q.StrictResolution && resolution != "" && resolution != input.Resolution &&
		(customVideoResolution(input.Resolution) || customVideoResolution(resolution)) {
		// A fixed request tier cannot be reinterpreted as a different custom tier.
		return nil, ErrVideoPriceNotFound
	}
	return CalculateVideoPricing(input, selection)
}

// freezeCustomerAmounts distinguishes admitted request revenue from the
// hold needed to cover any output within the provider's declared bounds.
func (q *VideoQuote) freezeCustomerAmounts() error {
	cost, err := q.CustomerCost(q.Input.Count, q.Input.Resolution, q.Input.DurationSeconds)
	if err != nil {
		return err
	}
	q.QuotedAmount = cost.ActualCost
	q.ReservedAmount = cost.ActualCost
	if q.Customer.Unit != VideoPricingUnitPerSecond {
		return nil
	}
	if q.OutputBounds.MaxDurationSeconds < q.Input.DurationSeconds || len(q.OutputBounds.Resolutions) == 0 {
		allFree := q.Customer.UnitPrice == 0
		for _, price := range q.CustomerSecondPrices {
			allFree = allFree && price == 0
		}
		if q.Input.RateMultiplier == 0 || allFree {
			return nil
		}
		if q.Endpoint == CompatibleVideoCreate && q.Input.DurationSeconds > 0 && q.Input.Resolution != "" {
			// The explicitly requested duration and resolution form the initial
			// contract; excess measured output requires a supplemental reservation.
			return nil
		}
		return &GrokMediaInputValidationError{Reason: "video per-second fallback requires a known output bound"}
	}
	for _, resolution := range q.OutputBounds.Resolutions {
		worst, err := q.CustomerCost(q.Input.Count, resolution, q.OutputBounds.MaxDurationSeconds)
		if err != nil {
			return err
		}
		q.ReservedAmount = math.Max(q.ReservedAmount, worst.ActualCost)
	}
	return nil
}

// ProfitDeviation compares completed account cost against both admission and
// completed customer revenue. The latter may fall for a shorter legacy output.
func (q *VideoQuote) ProfitDeviation(actualCustomerAmount float64, actualAccountCost *float64) bool {
	if q.ProfitThreshold == nil || actualAccountCost == nil {
		return false
	}
	actualCost := *actualAccountCost * q.AccountMultiplier
	return profitControlOverThreshold(actualCost, *q.ProfitThreshold) ||
		profitControlOverThreshold(actualCost, actualCustomerAmount*q.ProfitRevenueFactor)
}

// AdditionalReservationAmount gives the task ledger the amount beyond the
// reserved provider bounds before attempting to settle the completed output.
func (q *VideoQuote) AdditionalReservationAmount(actualCustomerAmount float64) float64 {
	return math.Max(0, actualCustomerAmount-q.ReservedAmount)
}

func (q *VideoQuote) AccountCost(count int, resolution string, duration int) *float64 {
	if q.AccountSelection == nil {
		return nil
	}
	if len(q.CompletedOutputs) > 0 {
		clone := *q
		clone.CompletedOutputs = nil
		total := 0.0
		for _, output := range q.CompletedOutputs {
			if q.AccountSelection.Unit == VideoPricingUnitPerSecond && (output.InvalidSpec || output.Resolution == "" || output.DurationSeconds <= 0) {
				return nil
			}
			cost := clone.AccountCost(1, output.Resolution, output.DurationSeconds)
			if cost == nil {
				return nil
			}
			total += *cost
		}
		if !validVideoUnitPrice(total) {
			return nil
		}
		return &total
	}
	selection := *q.AccountSelection
	input := q.Input
	input.Count = count
	input.RateMultiplier = 1
	if selection.Unit == VideoPricingUnitPerSecond {
		if duration > 0 {
			input.DurationSeconds = duration
		}
		if resolution != "" && resolution != input.Resolution {
			price, ok := q.AccountSecondPrices[resolution]
			if !ok {
				return nil
			}
			selection.UnitPrice = price
		}
	}
	cost, err := CalculateVideoPricing(input, selection)
	if err != nil {
		return nil
	}
	return &cost.TotalCost
}

// VideoCreateOutcomeUnknownError means a POST may already have created a
// billable task. It is deliberately not a failover error and carries only safe
// correlation identifiers and the admitted quote for the durable ledger.
type VideoCreateOutcomeUnknownError struct {
	Quote             *VideoQuote
	StatusCode        int
	UpstreamRequestID string
	UpstreamTaskID    string
	Reason            string
}

func (e *VideoCreateOutcomeUnknownError) Error() string {
	return "video creation outcome unknown: " + e.Reason
}

func unknownVideoCreateOutcome(quote *VideoQuote, resp *http.Response, body []byte, reason string) error {
	outcome := &VideoCreateOutcomeUnknownError{Quote: quote, Reason: reason}
	if resp != nil {
		outcome.StatusCode = resp.StatusCode
		id := firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("xai-request-id"))
		if isSafeUpstreamPathSegment(id) {
			outcome.UpstreamRequestID = id
		}
	}
	outcome.UpstreamTaskID = videoCreateTaskID(quote.Endpoint, body)
	return outcome
}

// Grok treats these fields as task identifiers at creation, on polling
// and when publishing an alias. Ark identifies a task by top-level id only.
func nativeVideoIdentityPaths(protocol string) []string {
	if protocol == VideoProtocolSeedance {
		return []string{"id"}
	}
	return []string{"request_id", "id", "data.request_id", "data.id", "video.request_id", "video.id", "task_id", "data.task_id", "video.task_id"}
}

// A durable identity must be a single unambiguous string interpreted by the
// corresponding provider's create protocol.
func videoCreateTaskID(endpoint GrokMediaEndpoint, body []byte) string {
	if endpoint == CompatibleVideoCreate {
		return compatibleVideoID(body)
	}
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return ""
	}
	protocol := VideoProtocolGrok
	if endpoint == SeedanceEndpointCreate {
		protocol = VideoProtocolSeedance
	}
	paths := nativeVideoIdentityPaths(protocol)
	var id string
	for _, path := range paths {
		v := gjson.GetBytes(body, path)
		if !v.Exists() {
			continue
		}
		if v.Type != gjson.String || !isSafeUpstreamPathSegment(v.String()) || (id != "" && id != v.String()) {
			return ""
		}
		id = v.String()
	}
	return id
}

// Only an explicit 4xx rejection without evidence of an upstream task is safe
// to hand back to the existing account failover policy.
func definitiveVideoCreateRejection(status int, body []byte) bool {
	if status < 400 || status >= 500 || status == http.StatusRequestTimeout || status == http.StatusConflict || !gjson.ValidBytes(body) || extractGrokMediaVideoRequestID(body) != "" {
		return false
	}
	e := gjson.GetBytes(body, "error")
	return (e.Type == gjson.String && strings.TrimSpace(e.String()) != "") ||
		(e.IsObject() && (e.Get("message").String() != "" || e.Get("code").String() != "")) ||
		(gjson.GetBytes(body, "code").Exists() && gjson.GetBytes(body, "message").String() != "")
}

type VideoProfitVetoError struct{}

func (*VideoProfitVetoError) Error() string {
	return "video account exceeds profit control threshold or has unknown cost"
}

type videoQuoteAdmissionKey struct{}

// WithVideoQuoteAdmission installs the selected-account pre-POST reservation
// step. A nil quote identifies a request using the existing media pricing path.
func WithVideoQuoteAdmission(ctx context.Context, admit func(*VideoQuote) error) context.Context {
	return context.WithValue(ctx, videoQuoteAdmissionKey{}, admit)
}

func admitVideoQuote(ctx context.Context, quote *VideoQuote) error {
	if admit, ok := ctx.Value(videoQuoteAdmissionKey{}).(func(*VideoQuote) error); ok {
		return admit(quote)
	}
	if quote != nil {
		return ErrBillingServiceUnavailable
	}
	return nil
}

func videoSecondPrices(card *ChannelModelPricing, requested string) map[string]float64 {
	if card == nil {
		return nil
	}
	copy := card.Clone()
	copy.VideoRequestPriceTiers = nil
	if customVideoResolution(requested) {
		// Switching from a custom request to a built-in resolution also
		// requires an explicit price, never a generic default.
		copy.PerRequestPrice = nil
	}
	prices := map[string]float64{}
	for _, resolution := range videoPricingResolutions(nil, videoPricingCandidate{channel: card}) {
		selection := SelectVideoCardPricing(&copy, VideoPricingInput{Resolution: resolution}, "")
		if selection.Matched && selection.Unit == VideoPricingUnitPerSecond {
			prices[resolution] = selection.UnitPrice
		}
	}
	return prices
}

// videoChannelMapping reads the mapping from the same strict cache as video
// pricing, so cache failure cannot turn a mapped tier into a legacy request.
func (s *OpenAIGatewayService) videoChannelMapping(ctx context.Context, key *APIKey, account *Account, model string) (string, error) {
	if key == nil || key.GroupID == nil || s.channelService == nil {
		return model, nil
	}
	gid := *key.GroupID
	cache, err := s.channelService.loadCacheStrict(ctx)
	if err != nil {
		return "", err
	}
	channel := cache.channelByGroupID[gid]
	if channel == nil || !channel.IsActive() {
		return model, nil
	}
	ctx = WithResolvedTargetPlatform(ctx, account.Platform)
	lookup := &channelLookup{cache: cache, channel: channel, platform: channelLookupPlatform(ctx, cache.groupPlatform[gid])}
	return resolveMapping(lookup, gid, model).MappedModel, nil
}

func (s *OpenAIGatewayService) resolveVideoQuote(ctx context.Context, key *APIKey, account *Account, endpoint GrokMediaEndpoint, original, mapped, upstream, contentType string, body []byte) (*VideoQuote, error) {
	if key == nil || s.billingService == nil {
		return nil, nil
	}
	ctx = WithResolvedTargetPlatform(ctx, account.Platform)
	gid := key.GroupID
	var channel *Channel
	var err error
	if gid != nil && s.channelService != nil {
		channel, err = s.channelService.GetChannelForGroupStrict(ctx, *gid)
		if err != nil {
			return nil, err
		}
	}
	if public, ok := RequestedPublicModelFromContext(ctx); ok {
		original = public
	}
	billingModelSource := ""
	if channel != nil {
		billingModelSource = channel.BillingModelSource
	}
	spec, specErr := parseVideoQuoteSpec(endpoint, contentType, body)
	wireModel := spec.Model
	// Use normalized legacy spec solely for detecting whether a configured
	// card has tiers. Its values cannot determine the accepted quote.
	if specErr != nil {
		old := ParseGrokMediaRequest(contentType, body)
		spec.Resolution = old.Resolution
		spec.DurationSeconds = old.DurationSeconds
		spec.Count = 1
	}
	spec.PricingAt = inflightPricingAt(ctx)
	spec.ReasoningEffort = optionalStringValue(CanonicalRequestedReasoningEffort(body, upstream, original))
	baseRate := 1.0
	if s.cfg != nil {
		baseRate = s.cfg.Default.RateMultiplier
	}
	if key.Group != nil && gid != nil {
		baseRate = s.ResolveUserGroupRateMultiplier(ctx, key.UserID, *gid, key.Group.RateMultiplier)
	}
	spec.RateMultiplier = resolveVideoRateMultiplier(key, baseRate)
	resolver := s.resolver
	if resolver == nil {
		resolver = NewModelPricingResolver(s.channelService, s.billingService)
	}
	models := videoQuoteBillingModels(billingModelSource, original, mapped, upstream)
	hasAccountTiers, err := videoAccountHasRequestTiers(ctx, resolver, channel, key, account, models)
	if err != nil {
		return nil, err
	}
	if len(models) != 0 {
		model, selection, err := selectVideoQuoteCustomerPrice(spec, models, func(input VideoPricingInput) (VideoPriceSelection, error) {
			return resolver.resolveVideoPricingForEndpoint(ctx, input, gid, key.Group, endpoint)
		})
		spec.Model = model
		if err != nil && !selection.HasRequestTiers {
			return nil, err
		}
		// Workbench jobs need an account-bound task ID even for flat and
		// per-second prices, so they can resume after gateway restarts.
		if key.WorkbenchJobID == "" && endpoint != CompatibleVideoCreate && !selection.HasRequestTiers && !hasAccountTiers {
			return nil, nil
		}
		if !selection.Explicit && (selection.Source != PricingSourceFallback || endpoint == SeedanceEndpointCreate || endpoint == CompatibleVideoCreate) {
			return nil, ErrVideoPriceNotFound
		}

		if endpoint == CompatibleVideoCreate && selection.Unit == VideoPricingUnitPerSecond && (spec.DurationSeconds <= 0 || spec.Resolution == "") {
			return nil, &GrokMediaInputValidationError{Reason: "per-second video pricing requires explicit duration and resolution"}
		}
		if specErr != nil {
			return nil, &GrokMediaInputValidationError{Reason: specErr.Error()}
		}
		if err != nil {
			return nil, err
		}
		if wireModel == "" || wireModel != upstream {
			return nil, &GrokMediaInputValidationError{Reason: "video wire model does not match admitted upstream model"}
		}
		if !validVideoUnitPrice(spec.RateMultiplier) {
			return nil, fmt.Errorf("invalid video rate multiplier")
		}
		q := &VideoQuote{Input: spec, Customer: selection, AccountID: account.ID, AccountMultiplier: account.BillingRateMultiplier(), OriginalModel: original, ChannelMappedModel: mapped, UpstreamModel: upstream, Endpoint: endpoint, OutputBounds: videoOutputBounds(endpoint)}
		q.StrictResolution = endpoint == CompatibleVideoCreate
		if key.WorkbenchJobID != "" {
			q.OutputBounds = workbenchVideoBounds(endpoint)
		}
		if selection.Unit == VideoPricingUnitPerSecond {
			switch selection.Source {
			case PricingSourceGroup:
				card := matchVideoGroupModelPricing(ctx, key.Group, model)
				if card != nil {
					q.CustomerSecondPrices = videoSecondPrices(card, spec.Resolution)
				}
				if q.CustomerSecondPrices == nil {
					q.CustomerSecondPrices = map[string]float64{}
				}
				for _, resolution := range videoPricingResolutions(key.Group, videoPricingCandidate{model: model}) {
					if _, ok := q.CustomerSecondPrices[resolution]; !ok {
						if price := key.Group.GetVideoPriceForModel(model, resolution); price != nil {
							q.CustomerSecondPrices[resolution] = *price
						}
					}
				}
			case PricingSourceChannel:
				if gid != nil {
					card, err := resolver.lookupChannelPricingStrictNormalized(ctx, *gid, model)
					if err != nil {
						return nil, err
					}
					q.CustomerSecondPrices = videoSecondPrices(card, spec.Resolution)
				}
			case PricingSourceFallback:
				q.CustomerSecondPrices = map[string]float64{}
				for _, r := range videoQuoteResolutions {
					q.CustomerSecondPrices[r] = s.billingService.getDefaultVideoPrice(spec.Model, r)
				}
			}
			if q.CustomerSecondPrices == nil {
				q.CustomerSecondPrices = map[string]float64{}
			}
			q.CustomerSecondPrices[spec.Resolution] = selection.UnitPrice
		}
		if err := q.freezeCustomerAmounts(); err != nil {
			return nil, err
		}
		if err := q.resolveAccountPricing(ctx, resolver, channel, key, account); err != nil {
			return nil, err
		}
		if !validVideoUnitPrice(q.AccountMultiplier) {
			q.AccountSelection = nil
			q.AccountMultiplier = 1
		}
		q.AccountCostUnknown = q.AccountSelection == nil
		if key.Group != nil && key.Group.ProfitControlEnabled {
			if err := q.checkProfit(key.Group, account); err != nil {
				return nil, err
			}
		}
		return q, nil
	}
	return nil, nil
}

func videoQuoteBillingModels(source, original, mapped, upstream string) []string {
	preferred := original
	switch source {
	case BillingModelSourceChannelMapped:
		preferred = mapped
	case BillingModelSourceUpstream:
		preferred = upstream
	}
	return usageBillingModelCandidates(preferred, upstream, mapped, original)
}

// A legacy catalog fallback may try another billing alias. A configured price
// card (including an unmatched duration tier) ends the search for this quote.
func selectVideoQuoteCustomerPrice(input VideoPricingInput, models []string, resolve func(VideoPricingInput) (VideoPriceSelection, error)) (string, VideoPriceSelection, error) {
	var firstFallback *VideoPriceSelection
	for i, model := range models {
		input.Model = model
		selection, err := resolve(input)
		if err != nil && !selection.HasRequestTiers {
			return model, selection, err
		}
		if !selection.HasRequestTiers && selection.Source == PricingSourceFallback {
			if firstFallback == nil {
				firstFallback = &selection
			}
			if i < len(models)-1 {
				continue
			}
			return models[0], *firstFallback, err
		}
		return model, selection, err
	}
	return "", VideoPriceSelection{}, nil
}

func videoAccountHasRequestTiers(ctx context.Context, resolver *ModelPricingResolver, channel *Channel, key *APIKey, account *Account, models []string) (bool, error) {
	if channel == nil || key.GroupID == nil {
		return false, nil
	}
	for _, rule := range channel.AccountStatsPricingRules {
		if !matchAccountStatsRule(&rule, account.ID, *key.GroupID) {
			continue
		}
		group := &Group{Platform: account.Platform, ModelPricing: rule.Pricing}
		for _, model := range models {
			if card := matchVideoGroupModelPricing(ctx, group, model); card != nil && len(card.VideoRequestPriceTiers) > 0 {
				return true, nil
			}
		}
	}
	for _, model := range models {
		card, err := resolver.lookupChannelPricingStrictNormalized(ctx, *key.GroupID, model)
		if err != nil {
			return false, err
		}
		if card != nil && len(card.VideoRequestPriceTiers) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (q *VideoQuote) resolveAccountPricing(ctx context.Context, resolver *ModelPricingResolver, channel *Channel, key *APIKey, account *Account) error {
	if channel != nil && key.GroupID != nil {
		models := usageBillingModelCandidates(q.UpstreamModel, q.ChannelMappedModel, q.OriginalModel)
		rules := append([]AccountStatsPricingRule(nil), channel.AccountStatsPricingRules...)
		sort.SliceStable(rules, func(i, j int) bool { return rules[i].SortOrder < rules[j].SortOrder })
		set := func(card *ChannelModelPricing, source string) bool {
			if card == nil {
				return false
			}
			selection := SelectVideoCardPricing(card, q.Input, source)
			if q.Endpoint == CompatibleVideoCreate && q.Input.Resolution == "" {
				var err error
				resolutions := videoPricingResolutions(nil, videoPricingCandidate{channel: card})
				selection, err = selectVideoPriceWithoutResolution(q.Input, resolutions, func(spec VideoPricingInput) (VideoPriceSelection, error) {
					return SelectVideoCardPricing(card, spec, source), nil
				})
				if err != nil {
					// A configured media cost card whose resolution is unknown
					// cannot be replaced with a different provider's fallback.
					return card.BillingMode == BillingModeVideo || card.BillingMode == BillingModePerRequest || card.BillingMode == BillingModeImage
				}
			}
			if selection.ConflictingIntervals {
				return true
			}
			if selection.Matched {
				q.AccountSelection = &selection
				q.AccountSecondPrices = videoSecondPrices(card, q.Input.Resolution)
				return true
			}
			return false
		}
		for _, rule := range rules {
			if !matchAccountStatsRule(&rule, account.ID, *key.GroupID) {
				continue
			}
			group := &Group{Platform: account.Platform, ModelPricing: rule.Pricing}
			for _, model := range models {
				if set(matchVideoGroupModelPricing(ctx, group, model), "account_rule") {
					return nil
				}
			}
		}
		for _, model := range models {
			card, err := resolver.lookupChannelPricingStrictNormalized(ctx, *key.GroupID, model)
			if err != nil {
				return err
			}
			if set(card, PricingSourceChannel) {
				return nil
			}
		}
		if channel.ApplyPricingToAccountStats {
			selection := q.Customer
			q.AccountSelection = &selection
			q.AccountSecondPrices = q.CustomerSecondPrices
			return nil
		}
	}
	if price, ok := getDefaultGrokImagineVideoPrice(q.UpstreamModel, q.Input.Resolution); ok && account.Platform == PlatformGrok && q.Endpoint != CompatibleVideoCreate {
		q.AccountSelection = &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: price, Source: PricingSourceFallback}
		q.AccountSecondPrices = map[string]float64{}
		for _, resolution := range videoOutputBounds(q.Endpoint).Resolutions {
			if p, ok := getDefaultGrokImagineVideoPrice(q.UpstreamModel, resolution); ok {
				q.AccountSecondPrices[resolution] = p
			}
		}
	}
	return nil
}

func (q *VideoQuote) checkProfit(group *Group, account *Account) error {
	if account.RateMultiplier == nil || !validVideoUnitPrice(*account.RateMultiplier) || q.AccountSelection == nil {
		return &VideoProfitVetoError{}
	}
	cost := q.AccountCost(q.Input.Count, q.Input.Resolution, q.Input.DurationSeconds)
	if cost == nil {
		return &VideoProfitVetoError{}
	}
	worst := *cost
	if q.AccountSelection.Unit == VideoPricingUnitPerSecond {
		if q.OutputBounds.MaxDurationSeconds < q.Input.DurationSeconds || len(q.OutputBounds.Resolutions) == 0 {
			return &VideoProfitVetoError{}
		}
		for _, resolution := range q.OutputBounds.Resolutions {
			cost := q.AccountCost(q.Input.Count, resolution, q.OutputBounds.MaxDurationSeconds)
			if cost == nil {
				return &VideoProfitVetoError{}
			}
			worst = math.Max(worst, *cost)
		}
	}
	q.ProfitRevenueFactor = 1 - group.ProfitMinMargin - group.ProfitSafetyBuffer
	threshold := q.QuotedAmount * q.ProfitRevenueFactor
	q.ProfitThreshold = &threshold
	if profitControlOverThreshold(worst*q.AccountMultiplier, threshold) {
		return &VideoProfitVetoError{}
	}
	return nil
}
