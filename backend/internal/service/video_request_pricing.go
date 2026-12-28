package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	VideoPricingUnitPerRequest = "per_request"
	VideoPricingUnitPerSecond  = "per_second"
)

var ErrVideoPriceNotFound = infraerrors.BadRequest("VIDEO_PRICE_NOT_FOUND", "no configured video price matches the request")

// VideoRequestPriceTier is a fixed price for a single generated video. The
// duration interval is (min, max], with a nil maximum representing infinity.
type VideoRequestPriceTier struct {
	Resolution         string   `json:"resolution"`
	MinDurationSeconds int      `json:"min_duration_seconds"`
	MaxDurationSeconds *int     `json:"max_duration_seconds"`
	PerRequestPrice    *float64 `json:"per_request_price"`
}

func (t VideoRequestPriceTier) Clone() VideoRequestPriceTier {
	if t.MaxDurationSeconds != nil {
		max := *t.MaxDurationSeconds
		t.MaxDurationSeconds = &max
	}
	if t.PerRequestPrice != nil {
		price := *t.PerRequestPrice
		t.PerRequestPrice = &price
	}
	return t
}

func cloneVideoRequestPriceTiers(tiers []VideoRequestPriceTier) []VideoRequestPriceTier {
	if tiers == nil {
		return nil
	}
	result := make([]VideoRequestPriceTier, len(tiers))
	for i, tier := range tiers {
		result[i] = tier.Clone()
	}
	return result
}

// normalizeVideoRequestPriceTiers validates and sorts a detached copy, so an
// invalid admin update cannot partially modify another caller's configuration.
func normalizeVideoRequestPriceTiers(mode BillingMode, tiers []VideoRequestPriceTier) ([]VideoRequestPriceTier, error) {
	if len(tiers) == 0 {
		return tiers, nil
	}
	if mode != BillingModeVideo {
		return nil, fmt.Errorf("video request price tiers require video billing mode")
	}
	result := cloneVideoRequestPriceTiers(tiers)
	for i := range result {
		tier := &result[i]
		if strings.TrimSpace(tier.Resolution) != "" {
			resolution, ok := LookupVideoBillingResolution(tier.Resolution)
			if !ok {
				return nil, fmt.Errorf("tier #%d: invalid resolution %q", i+1, tier.Resolution)
			}
			tier.Resolution = resolution
		} else {
			tier.Resolution = ""
		}
		if tier.MinDurationSeconds < 0 || (tier.MaxDurationSeconds != nil && *tier.MaxDurationSeconds <= tier.MinDurationSeconds) {
			return nil, fmt.Errorf("tier #%d: invalid duration interval", i+1)
		}
		if tier.PerRequestPrice == nil || !validVideoUnitPrice(*tier.PerRequestPrice) {
			return nil, fmt.Errorf("tier #%d: per_request_price must be a finite number >= 0", i+1)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Resolution != result[j].Resolution {
			return result[i].Resolution < result[j].Resolution
		}
		return result[i].MinDurationSeconds < result[j].MinDurationSeconds
	})
	for i := 1; i < len(result); i++ {
		prev, current := result[i-1], result[i]
		if prev.Resolution == current.Resolution && (prev.MaxDurationSeconds == nil || *prev.MaxDurationSeconds > current.MinDurationSeconds) {
			return nil, fmt.Errorf("overlapping video request price tiers for resolution %q", current.Resolution)
		}
	}
	return result, nil
}

func validVideoUnitPrice(price float64) bool {
	return price >= 0 && !math.IsNaN(price) && !math.IsInf(price, 0)
}

type VideoPricingInput struct {
	Model           string
	Resolution      string
	DurationSeconds int
	Count           int
	PricingAt       time.Time
	RateMultiplier  float64
	ReasoningEffort string
}

type VideoPriceSelection struct {
	Source               string
	Unit                 string
	UnitPrice            float64
	Tier                 *VideoRequestPriceTier
	Matched              bool
	Explicit             bool
	ConflictingIntervals bool `json:",omitempty"`
	HasRequestTiers      bool
	ReasoningMultiplier  float64
}

// SelectVideoCardPricing is shared by customer and account statistics pricing.
// A zero-valued price is a valid match only when the price was configured.
func SelectVideoCardPricing(card *ChannelModelPricing, input VideoPricingInput, source string) VideoPriceSelection {
	selection := VideoPriceSelection{Source: source}
	if card == nil {
		return selection
	}
	selection.ReasoningMultiplier = reasoningEffortBillingMultiplier(input.ReasoningEffort, card.ReasoningEffortMultipliers)
	switch card.BillingMode {
	case BillingModeVideo:
		selection.Unit = VideoPricingUnitPerSecond
		selection.HasRequestTiers = len(card.VideoRequestPriceTiers) > 0
	case BillingModePerRequest, BillingModeImage:
		selection.Unit = VideoPricingUnitPerRequest
	default:
		return selection
	}
	resolution, validResolution := LookupVideoBillingResolution(input.Resolution)
	if selection.HasRequestTiers {
		if !validResolution || input.DurationSeconds <= 0 {
			return selection
		}
		if tier := matchVideoRequestPriceTier(card.VideoRequestPriceTiers, resolution, input.DurationSeconds); tier != nil {
			selection.Unit = VideoPricingUnitPerRequest
			selection.Tier = tier
			selection.UnitPrice = *tier.PerRequestPrice
			selection.Matched = true
			selection.Explicit = true
			return selection
		}
	} else if !validResolution {
		resolution = NormalizeVideoBillingResolutionOrDefault(input.Resolution)
	}
	// Legacy resolution tiers use TierLabel and a per-second price for video.
	// Legacy per_request/image cards retain their fixed per-video price.
	var intervalPrice *float64
	for _, interval := range card.Intervals {
		label, valid := LookupVideoBillingResolution(interval.TierLabel)
		if !valid || label != resolution || interval.PerRequestPrice == nil || !validVideoUnitPrice(*interval.PerRequestPrice) {
			continue
		}
		if intervalPrice != nil && *intervalPrice != *interval.PerRequestPrice {
			selection.ConflictingIntervals = true
			return selection
		}
		intervalPrice = interval.PerRequestPrice
	}
	if intervalPrice != nil {
		selection.UnitPrice = *intervalPrice
		selection.Matched = true
		selection.Explicit = true
		return selection
	}
	if !customVideoResolution(resolution) && card.PerRequestPrice != nil && validVideoUnitPrice(*card.PerRequestPrice) {
		selection.UnitPrice = *card.PerRequestPrice
		selection.Matched = true
		selection.Explicit = true
	}
	return selection
}

func matchVideoRequestPriceTier(tiers []VideoRequestPriceTier, resolution string, duration int) *VideoRequestPriceTier {
	var wildcard *VideoRequestPriceTier
	for _, tier := range tiers {
		if tier.PerRequestPrice == nil || !validVideoUnitPrice(*tier.PerRequestPrice) || duration <= tier.MinDurationSeconds || (tier.MaxDurationSeconds != nil && duration > *tier.MaxDurationSeconds) {
			continue
		}
		if strings.TrimSpace(tier.Resolution) == "" {
			copy := tier.Clone()
			wildcard = &copy
		} else if normalized, ok := LookupVideoBillingResolution(tier.Resolution); ok && normalized == resolution {
			copy := tier.Clone()
			copy.Resolution = normalized
			return &copy
		}
	}
	if customVideoResolution(resolution) {
		return nil
	}
	return wildcard
}

// ResolveVideoPricing applies the existing model matcher and video-specific
// precedence, where an unmatched duration tier requires an explicit fallback.
func (r *ModelPricingResolver) ResolveVideoPricing(ctx context.Context, input VideoPricingInput, groupID *int64, group *Group) (VideoPriceSelection, error) {
	return r.resolveVideoPricingForEndpoint(ctx, input, groupID, group, "")
}

func (r *ModelPricingResolver) resolveVideoPricingForEndpoint(ctx context.Context, input VideoPricingInput, groupID *int64, group *Group, endpoint GrokMediaEndpoint) (VideoPriceSelection, error) {
	var channel *ChannelModelPricing
	if groupID != nil {
		var err error
		channel, err = r.lookupChannelPricingStrictNormalized(ctx, *groupID, input.Model)
		if err != nil {
			return VideoPriceSelection{}, err
		}
	}
	return r.billingService.selectVideoPricingForEndpoint(ctx, input, group, channel, endpoint)
}

// selectVideoPricingForEndpoint applies the compatible endpoint's fixed group
// pricing and its requirements for omitted resolution, shared by quote and plaza.
func (s *BillingService) selectVideoPricingForEndpoint(ctx context.Context, input VideoPricingInput, group *Group, channel *ChannelModelPricing, endpoint GrokMediaEndpoint) (VideoPriceSelection, error) {
	if endpoint == CompatibleVideoCreate && input.Resolution == "" {
		candidate := videoPricingCandidate{input.Model, matchVideoGroupModelPricing(ctx, group, input.Model), channel}
		return selectVideoPriceWithoutResolution(input, videoPricingResolutions(group, candidate), func(spec VideoPricingInput) (VideoPriceSelection, error) {
			return s.selectVideoPricingForEndpoint(ctx, spec, group, channel, endpoint)
		})
	}
	selection, err := s.selectVideoPricing(ctx, input, group, channel)
	if endpoint != CompatibleVideoCreate {
		return selection, err
	}
	groupCard := matchVideoGroupModelPricing(ctx, group, input.Model)
	if groupCard != nil && groupCard.BillingMode == BillingModePerRequest {
		selection = SelectVideoCardPricing(groupCard, input, PricingSourceGroup)
		err = nil
	}
	return selection, err
}

// Without an explicit resolution, the provider chooses it. A quote is safe
// only if all configured resolution choices have the same fixed price and any
// matched duration tier applies independently of resolution.
func selectVideoPriceWithoutResolution(input VideoPricingInput, resolutions []string, resolve func(VideoPricingInput) (VideoPriceSelection, error)) (VideoPriceSelection, error) {
	var first VideoPriceSelection
	for i, resolution := range resolutions {
		input.Resolution = resolution
		price, err := resolve(input)
		if err != nil {
			return price, err
		}
		if i == 0 {
			first = price
		}
		// An unconfigured model can still try its other billing aliases.
		// Never advance across aliases once a price card applies.
		if price.Source == PricingSourceFallback && !price.Explicit && !price.HasRequestTiers &&
			first.Source == PricingSourceFallback && !first.Explicit {
			continue
		}
		if !price.Matched || !price.Explicit || price.Unit != VideoPricingUnitPerRequest ||
			(price.Tier != nil && price.Tier.Resolution != "") ||
			price.Source != first.Source || price.UnitPrice != first.UnitPrice ||
			price.ReasoningMultiplier != first.ReasoningMultiplier || (price.Tier == nil) != (first.Tier == nil) {
			return VideoPriceSelection{}, ErrVideoPriceNotFound
		}
	}
	return first, nil
}

// matchVideoGroupModelPricing orders the applicable platform cards before
// using the existing literal, wildcard, and tag fallback matcher. A concrete
// provider wins an equal model match over generic composite and legacy cards.
func matchVideoGroupModelPricing(ctx context.Context, group *Group, model string) *ChannelModelPricing {
	if group == nil || len(group.ModelPricing) == 0 {
		return nil
	}
	platforms := matchingPlatforms(channelLookupPlatform(ctx, group.Platform))
	if group.Platform == PlatformComposite {
		platforms = append(platforms, PlatformComposite)
	}
	if group.Platform != "" {
		platforms = append(platforms, "")
	}
	applicable := &Group{ModelPricing: make([]ChannelModelPricing, 0, len(group.ModelPricing))}
	for _, platform := range platforms {
		for _, card := range group.ModelPricing {
			if card.Platform == platform {
				applicable.ModelPricing = append(applicable.ModelPricing, card)
			}
		}
	}
	return matchGroupModelPricing(applicable, model)
}

func (s *BillingService) selectVideoPricing(ctx context.Context, input VideoPricingInput, group *Group, channel *ChannelModelPricing) (VideoPriceSelection, error) {
	groupCard := matchVideoGroupModelPricing(ctx, group, input.Model)
	var groupSelection VideoPriceSelection
	if groupCard != nil && groupCard.BillingMode == BillingModeVideo {
		groupSelection = SelectVideoCardPricing(groupCard, input, PricingSourceGroup)
	}
	channelSelection := SelectVideoCardPricing(channel, input, PricingSourceChannel)
	resolution, valid := LookupVideoBillingResolution(input.Resolution)
	custom := customVideoResolution(resolution)
	hasTiers := groupSelection.HasRequestTiers || channelSelection.HasRequestTiers
	if hasTiers && (!valid || input.DurationSeconds <= 0) {
		return VideoPriceSelection{HasRequestTiers: true}, ErrVideoPriceNotFound
	}
	if groupSelection.ConflictingIntervals {
		return groupSelection, ErrVideoPriceNotFound
	}
	if groupSelection.Matched {
		groupSelection.HasRequestTiers = hasTiers
		return groupSelection, nil
	}
	// Retain the legacy zero-default card semantics when no new rules apply.
	if !custom && !hasTiers && groupSelection.Unit != "" {
		groupSelection.Matched = true
		return groupSelection, nil
	}
	if price := group.GetVideoPriceForModel(input.Model, input.Resolution); price != nil && validVideoUnitPrice(*price) {
		return VideoPriceSelection{Source: PricingSourceGroup, Unit: VideoPricingUnitPerSecond, UnitPrice: *price, Matched: true, Explicit: true, HasRequestTiers: hasTiers}, nil
	}
	// A non-video group card previously shadowed channel pricing. Preserve
	// that behavior for legacy requests; the video-specific ladder can resolve
	// independently when new tiers are configured.
	if groupCard == nil || hasTiers || custom {
		if channelSelection.ConflictingIntervals {
			return channelSelection, ErrVideoPriceNotFound
		}
		if channelSelection.Matched || (!custom && !hasTiers && channelSelection.Unit != "") {
			channelSelection.Matched = true
			channelSelection.HasRequestTiers = hasTiers
			return channelSelection, nil
		}
	}
	if hasTiers {
		return VideoPriceSelection{HasRequestTiers: true}, ErrVideoPriceNotFound
	}
	if custom {
		if groupSelection.Unit != "" || channelSelection.Unit != "" {
			return VideoPriceSelection{}, ErrVideoPriceNotFound
		}
		// An alias with no card may still resolve to a priced upstream model.
		return VideoPriceSelection{Source: PricingSourceFallback}, nil
	}
	return VideoPriceSelection{Source: PricingSourceFallback, Unit: VideoPricingUnitPerSecond, UnitPrice: s.getDefaultVideoPrice(input.Model, input.Resolution), Matched: true}, nil
}

// CalculateVideoPricing computes both amounts from the selected unit exactly
// once. New tier matches charge by successful output count alone.
func CalculateVideoPricing(input VideoPricingInput, selection VideoPriceSelection) (*CostBreakdown, error) {
	if !selection.Matched || !validVideoUnitPrice(selection.UnitPrice) {
		return nil, ErrVideoPriceNotFound
	}
	if input.Count < 0 || math.IsNaN(input.RateMultiplier) || math.IsInf(input.RateMultiplier, 0) {
		return nil, fmt.Errorf("invalid video pricing quantity or multiplier")
	}
	units := float64(input.Count)
	switch selection.Unit {
	case VideoPricingUnitPerSecond:
		if input.DurationSeconds <= 0 {
			return nil, fmt.Errorf("video duration must be positive")
		}
		units *= float64(input.DurationSeconds)
	case VideoPricingUnitPerRequest:
	default:
		return nil, fmt.Errorf("invalid video pricing unit %q", selection.Unit)
	}
	total := selection.UnitPrice * units
	if selection.ReasoningMultiplier > 0 {
		total *= selection.ReasoningMultiplier
	}
	actual := total * math.Max(input.RateMultiplier, 0)
	if !validVideoUnitPrice(total) || !validVideoUnitPrice(actual) {
		return nil, fmt.Errorf("invalid video cost")
	}
	return &CostBreakdown{TotalCost: total, ActualCost: actual, BillingMode: string(BillingModeVideo)}, nil
}
