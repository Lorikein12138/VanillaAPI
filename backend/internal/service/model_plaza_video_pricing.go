package service

import (
	"context"
	"maps"
	"reflect"
	"sort"
	"strconv"
)

var plazaVideoResolutions = videoQuoteResolutions

// fillVideoDisplayPricing uses the same selection path as video settlement.
// A video card's seconds fallback and its duration tiers can come from different
// sources, including legacy group prices. Split at every configured boundary.
func (s *ModelPlazaService) fillVideoDisplayPricing(ctx context.Context, m *PlazaModel, g *Group, directory *plazaGroupDirectory) bool {
	if g.Platform == PlatformComposite {
		ctx = WithResolvedTargetPlatform(ctx, m.Platform)
	}
	model := m.Name
	channel := m.Pricing
	group := matchVideoGroupModelPricing(ctx, g, model)
	mapping := ChannelMappingResult{MappedModel: model}
	if s.resolver != nil && s.resolver.channelService != nil {
		mapping = s.resolver.channelService.ResolveChannelMapping(ctx, g.ID, model)
	}
	upstreams := directory.compatibleVideoUpstreams(m.Platform, mapping.MappedModel)
	compatible := len(upstreams) > 0
	mediaCard := func(card *ChannelModelPricing) bool {
		return card != nil && (card.BillingMode == BillingModeVideo || card.BillingMode == BillingModePerRequest || card.BillingMode == BillingModeImage)
	}
	videoCard := func(card *ChannelModelPricing) bool {
		return card != nil && card.BillingMode == BillingModeVideo
	}
	legacyVideoPrice := func(model string) bool {
		for _, resolution := range plazaVideoResolutions {
			if price := g.GetVideoPriceForModel(model, resolution); price != nil && validVideoUnitPrice(*price) {
				return true
			}
		}
		return false
	}
	if s.resolver != nil && s.resolver.channelService != nil {
		preferred := model
		if mapping.BillingModelSource != BillingModelSourceRequested && mapping.MappedModel != "" {
			preferred = mapping.MappedModel
		}
		for _, candidate := range usageBillingModelCandidates(preferred, mapping.MappedModel, m.Name) {
			model = candidate
			group = matchVideoGroupModelPricing(ctx, g, model)
			channel = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, model)
			if videoCard(group) || videoCard(channel) || (compatible || g.ModelType == "video") && (mediaCard(group) || mediaCard(channel) || legacyVideoPrice(model)) {
				break
			}
		}
	}
	primaryVideo := videoCard(group) || videoCard(channel) || g.ModelType == "video" && (mediaCard(channel) || compatible && (mediaCard(group) || legacyVideoPrice(model)))
	var compatiblePrice *ChannelModelPricing
	var compatibleReasoning map[string]map[string]float64
	var compatibleOriginal *ChannelModelPricing
	var compatibleConditions plazaVideoQuoteConditions
	if compatible && s.billingService != nil {
		anyMedia, anyVideo := false, false
		for i, upstream := range upstreams {
			models := videoQuoteBillingModels(mapping.BillingModelSource, m.Name, mapping.MappedModel, upstream)
			var candidates []plazaVideoCandidate
			var original *ChannelModelPricing
			routeHasMedia := false
			for _, candidate := range models {
				groupCard := matchVideoGroupModelPricing(ctx, g, candidate)
				channelCard := m.Pricing
				if s.resolver != nil {
					var err error
					channelCard, err = s.resolver.lookupChannelPricingStrictNormalized(ctx, g.ID, candidate)
					if err != nil {
						m.VideoPriceDependsOnAccount = true
					}
				}
				if original == nil && mediaCard(channelCard) {
					original = channelCard
				}
				candidates = append(candidates, plazaVideoCandidate{candidate, groupCard, channelCard})
				routeHasMedia = routeHasMedia || mediaCard(groupCard) || mediaCard(channelCard) || legacyVideoPrice(candidate)
				anyVideo = anyVideo || videoCard(groupCard) || videoCard(channelCard)
			}
			anyMedia = anyMedia || routeHasMedia
			price := &ChannelModelPricing{BillingMode: BillingModeVideo}
			var reasoning map[string]map[string]float64
			var conditions plazaVideoQuoteConditions
			if routeHasMedia {
				price, reasoning, conditions = s.billingService.plazaVideoPricing(ctx, g, candidates, CompatibleVideoCreate)
			}
			if i == 0 {
				compatiblePrice, compatibleReasoning, compatibleOriginal = price, reasoning, original
				compatibleConditions = conditions
			} else {
				if !reflect.DeepEqual(compatiblePrice, price) || !reflect.DeepEqual(compatibleReasoning, reasoning) || !reflect.DeepEqual(compatibleConditions, conditions) {
					m.VideoPriceDependsOnAccount = true
				}
				if !reflect.DeepEqual(compatibleOriginal, original) {
					compatibleOriginal = nil
				}
			}
		}
		if !anyMedia && !primaryVideo && !m.VideoPriceDependsOnAccount {
			compatiblePrice = nil
		}
		primaryVideo = primaryVideo || g.ModelType == "video" && anyMedia || anyVideo && group == nil && channel == nil
		if m.VideoPriceDependsOnAccount {
			compatiblePrice = &ChannelModelPricing{BillingMode: BillingModeVideo}
			compatibleReasoning, compatibleOriginal = nil, nil
		}
	}
	if !primaryVideo {
		// A fixed request or image price can also be used by a compatible
		// video endpoint. Keep the other endpoint's displayed price intact.
		m.CompatibleVideoPricing, m.CompatibleVideoPriceReasoning = compatiblePrice, compatibleReasoning
		return false
	}
	if compatible {
		m.VideoPricingEndpoint = "/v1/video/generations"
		channel = compatibleOriginal
		m.OriginalPricing = nil
	}
	if channel != nil {
		m.OriginalPricing = channel
		if channel.BillingMode == BillingModePerRequest || channel.BillingMode == BillingModeImage {
			// A known video model's original fixed per-video price uses the same unit.
			original := channel.Clone()
			original.BillingMode = BillingModeVideo
			original.VideoRequestPriceTiers = nil
			for _, tier := range channel.Intervals {
				if resolution, ok := LookupVideoBillingResolution(tier.TierLabel); ok && tier.PerRequestPrice != nil {
					original.VideoRequestPriceTiers = append(original.VideoRequestPriceTiers, VideoRequestPriceTier{Resolution: resolution, PerRequestPrice: tier.PerRequestPrice})
				}
			}
			if channel.PerRequestPrice != nil {
				original.VideoRequestPriceTiers = append(original.VideoRequestPriceTiers, VideoRequestPriceTier{PerRequestPrice: channel.PerRequestPrice})
			}
			original.PerRequestPrice = nil
			original.Intervals = nil
			m.OriginalPricing = &original
		}
	}
	if s.billingService == nil {
		if group != nil && group.BillingMode == BillingModeVideo {
			m.Pricing = group
		} else {
			m.Pricing = channel
		}
		return true
	}
	if compatible {
		m.Pricing, m.VideoPriceReasoning = compatiblePrice, compatibleReasoning
	} else {
		m.Pricing, m.VideoPriceReasoning, _ = s.billingService.plazaVideoPricing(ctx, g, []plazaVideoCandidate{{model, group, channel}}, "")
	}
	return true
}

type plazaVideoCandidate struct {
	model          string
	group, channel *ChannelModelPricing
}

// These conditions are internal to the comparison between compatible routes.
// They never expose the selected upstream model or its mapping to plaza clients.
type plazaVideoQuoteConditions struct {
	omittedSpecs []plazaVideoOmittedSpecPrice
	secondModels map[string]string
}

type plazaVideoOmittedSpecPrice struct {
	resolution string
	duration   int
	price      float64
	reasoning  map[string]float64
}

func (s *BillingService) plazaVideoPricing(ctx context.Context, g *Group, candidates []plazaVideoCandidate, endpoint GrokMediaEndpoint) (*ChannelModelPricing, map[string]map[string]float64, plazaVideoQuoteConditions) {
	out := &ChannelModelPricing{BillingMode: BillingModeVideo}
	conditions := plazaVideoQuoteConditions{}
	boundaries := map[int]bool{0: true}
	efforts := make(map[string]bool)
	models := make([]string, 0, len(candidates))
	channels := make(map[string]*ChannelModelPricing, len(candidates))
	for _, candidate := range candidates {
		models = append(models, candidate.model)
		channels[candidate.model] = candidate.channel
		for _, card := range []*ChannelModelPricing{candidate.group, candidate.channel} {
			if card == nil {
				continue
			}
			for _, tier := range card.VideoRequestPriceTiers {
				boundaries[tier.MinDurationSeconds] = true
				if tier.MaxDurationSeconds != nil {
					boundaries[*tier.MaxDurationSeconds] = true
				}
			}
			for effort := range card.ReasoningEffortMultipliers {
				efforts[effort] = true
			}
		}
	}
	selectPrice := func(input VideoPricingInput) (string, VideoPriceSelection, error) {
		return selectVideoQuoteCustomerPrice(input, models, func(candidate VideoPricingInput) (VideoPriceSelection, error) {
			return s.selectVideoPricingForEndpoint(ctx, candidate, g, channels[candidate.Model], endpoint)
		})
	}
	reasoningFor := func(input VideoPricingInput) map[string]float64 {
		multipliers := make(map[string]float64)
		for effort := range efforts {
			input.ReasoningEffort = effort
			_, priced, _ := selectPrice(input)
			if priced.ReasoningMultiplier > 0 && priced.ReasoningMultiplier != 1 {
				multipliers[effort] = priced.ReasoningMultiplier
			}
		}
		return multipliers
	}
	edges := make([]int, 0, len(boundaries))
	for edge := range boundaries {
		edges = append(edges, edge)
	}
	sort.Ints(edges)
	resolutions := plazaVideoResolutions
	if endpoint == CompatibleVideoCreate {
		// Compare every effective omitted-resolution duration interval between
		// account routes, including long-duration-only rules.
		omitted := []VideoPricingInput{{}}
		for _, lower := range edges {
			if lower < int(^uint(0)>>1) {
				omitted = append(omitted, VideoPricingInput{DurationSeconds: lower + 1})
			}
		}
		for _, resolution := range plazaVideoResolutions {
			omitted = append(omitted, VideoPricingInput{Resolution: resolution})
		}
		for _, input := range omitted {
			_, selection, err := selectPrice(input)
			if err == nil && selection.Matched && selection.Explicit && selection.Unit == VideoPricingUnitPerRequest {
				conditions.omittedSpecs = append(conditions.omittedSpecs, plazaVideoOmittedSpecPrice{input.Resolution, input.DurationSeconds, selection.UnitPrice, reasoningFor(input)})
			}
		}
		resolutions = append(append([]string(nil), plazaVideoResolutions...), "")
	} else {
		resolutions = nativeVideoBillingResolutions
	}
	reasoning := make(map[string]map[string]float64)
	var tierReasoning []map[string]float64
	for _, resolution := range resolutions {
		var seconds *float64
		var secondReasoning map[string]float64
		for i, lower := range edges {
			// No representable integer duration above MaxInt.
			if lower == int(^uint(0)>>1) {
				continue
			}
			input := VideoPricingInput{Resolution: resolution, DurationSeconds: lower + 1}
			model, selection, err := selectPrice(input)
			if err != nil || !selection.Matched || endpoint == CompatibleVideoCreate && !selection.Explicit {
				continue
			}
			multipliers := reasoningFor(input)
			// A duration-only compatible tier already describes every
			// resolution where omission is safe. Publish one wildcard row.
			if endpoint == CompatibleVideoCreate && selection.Tier != nil {
				_, omitted, err := selectPrice(VideoPricingInput{DurationSeconds: input.DurationSeconds})
				if resolution != "" && err == nil && omitted.Tier != nil && omitted.UnitPrice == selection.UnitPrice {
					continue
				}
			} else if resolution == "" {
				continue // legacy fixed cards retain their existing explicit display
			}
			price := selection.UnitPrice
			if selection.Unit == VideoPricingUnitPerSecond {
				seconds = &price
				secondReasoning = multipliers
				if endpoint == CompatibleVideoCreate {
					// Actual output resolution can use other frozen prices from
					// this selected model. Keep different sources conditional.
					if conditions.secondModels == nil {
						conditions.secondModels = make(map[string]string)
					}
					conditions.secondModels[resolution] = model + ":" + selection.Source
				}
				continue
			}
			tier := VideoRequestPriceTier{Resolution: resolution, MinDurationSeconds: lower, PerRequestPrice: &price}
			if i+1 < len(edges) {
				upper := edges[i+1]
				tier.MaxDurationSeconds = &upper
			}
			// Coalesce adjacent intervals only when price and reasoning agree.
			if n := len(out.VideoRequestPriceTiers); n > 0 {
				previous := &out.VideoRequestPriceTiers[n-1]
				if previous.Resolution == resolution && previous.MaxDurationSeconds != nil &&
					*previous.MaxDurationSeconds == lower && *previous.PerRequestPrice == price && maps.Equal(tierReasoning[n-1], multipliers) {
					previous.MaxDurationSeconds = tier.MaxDurationSeconds
					continue
				}
			}
			out.VideoRequestPriceTiers = append(out.VideoRequestPriceTiers, tier)
			tierReasoning = append(tierReasoning, multipliers)
		}
		if seconds != nil {
			out.Intervals = append(out.Intervals, PricingInterval{TierLabel: resolution, PerRequestPrice: seconds})
			reasoning["second-"+resolution] = secondReasoning
		}
	}
	for i, tier := range out.VideoRequestPriceTiers {
		upper := ""
		if tier.MaxDurationSeconds != nil {
			upper = strconv.Itoa(*tier.MaxDurationSeconds)
		}
		key := "video-" + tier.Resolution + "-" + strconv.Itoa(tier.MinDurationSeconds) + "-" + upper
		reasoning[key] = tierReasoning[i]
	}
	var common map[string]float64
	first := true
	for _, multipliers := range reasoning {
		if first {
			common, first = multipliers, false
		} else if !maps.Equal(common, multipliers) {
			return out, reasoning, conditions
		}
	}
	out.ReasoningEffortMultipliers = common
	return out, nil, conditions
}
