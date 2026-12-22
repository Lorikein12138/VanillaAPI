package service

import (
	"context"
	"maps"
	"sort"
	"strconv"
)

var plazaVideoResolutions = []string{
	VideoBillingResolution480P, VideoBillingResolution720P, VideoBillingResolution768P,
	VideoBillingResolution960P, VideoBillingResolution1080P, VideoBillingResolution1440P,
}

// fillVideoDisplayPricing uses the same selection path as video settlement.
// A video card's seconds fallback and its duration tiers can come from different
// sources, including legacy group prices. Split at every configured boundary.
func (s *ModelPlazaService) fillVideoDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) bool {
	if g.Platform == PlatformComposite {
		ctx = WithResolvedTargetPlatform(ctx, m.Platform)
	}
	model := m.Name
	channel := m.Pricing
	group := matchVideoGroupModelPricing(ctx, g, model)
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
		mapping := s.resolver.channelService.ResolveChannelMapping(ctx, g.ID, model)
		preferred := model
		if mapping.BillingModelSource != BillingModelSourceRequested && mapping.MappedModel != "" {
			preferred = mapping.MappedModel
		}
		for _, candidate := range usageBillingModelCandidates(preferred, mapping.MappedModel, m.Name) {
			model = candidate
			group = matchVideoGroupModelPricing(ctx, g, model)
			channel = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, model)
			if videoCard(group) || videoCard(channel) || (m.compatibleVideo || g.ModelType == "video") && (mediaCard(group) || mediaCard(channel) || legacyVideoPrice(model)) {
				break
			}
		}
	}
	primaryVideo := videoCard(group) || videoCard(channel) || g.ModelType == "video" && (mediaCard(channel) || m.compatibleVideo && (mediaCard(group) || legacyVideoPrice(model)))
	if !primaryVideo {
		// A fixed request or image price can also be used by a compatible
		// video endpoint. Keep the other endpoint's displayed price intact.
		if m.compatibleVideo && s.billingService != nil && (mediaCard(group) || mediaCard(channel) || legacyVideoPrice(model)) {
			m.CompatibleVideoPricing, m.CompatibleVideoPriceReasoning = s.billingService.plazaVideoPricing(ctx, g, model, group, channel, CompatibleVideoCreate)
		}
		return false
	}
	var endpoint GrokMediaEndpoint
	if m.compatibleVideo {
		endpoint = CompatibleVideoCreate
		m.VideoPricingEndpoint = "/v1/video/generations"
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
	m.Pricing, m.VideoPriceReasoning = s.billingService.plazaVideoPricing(ctx, g, model, group, channel, endpoint)
	return true
}

func (s *BillingService) plazaVideoPricing(ctx context.Context, g *Group, model string, group, channel *ChannelModelPricing, endpoint GrokMediaEndpoint) (*ChannelModelPricing, map[string]map[string]float64) {
	out := &ChannelModelPricing{BillingMode: BillingModeVideo}
	boundaries := map[int]bool{0: true}
	efforts := make(map[string]bool)
	for _, card := range []*ChannelModelPricing{group, channel} {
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
	edges := make([]int, 0, len(boundaries))
	for edge := range boundaries {
		edges = append(edges, edge)
	}
	sort.Ints(edges)
	reasoning := make(map[string]map[string]float64)
	var tierReasoning []map[string]float64
	for _, resolution := range plazaVideoResolutions {
		var seconds *float64
		var secondReasoning map[string]float64
		for i, lower := range edges {
			// No representable integer duration above MaxInt.
			if lower == int(^uint(0)>>1) {
				continue
			}
			input := VideoPricingInput{Model: model, Resolution: resolution, DurationSeconds: lower + 1}
			selection, err := s.selectVideoPricingForEndpoint(ctx, input, g, channel, endpoint)
			if err != nil || !selection.Matched || endpoint == CompatibleVideoCreate && !selection.Explicit {
				continue
			}
			multipliers := make(map[string]float64)
			for effort := range efforts {
				input.ReasoningEffort = effort
				priced, _ := s.selectVideoPricingForEndpoint(ctx, input, g, channel, endpoint)
				if priced.ReasoningMultiplier > 0 && priced.ReasoningMultiplier != 1 {
					multipliers[effort] = priced.ReasoningMultiplier
				}
			}
			price := selection.UnitPrice
			if selection.Unit == VideoPricingUnitPerSecond {
				seconds = &price
				secondReasoning = multipliers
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
			return out, reasoning
		}
	}
	out.ReasoningEffortMultipliers = common
	return out, nil
}
