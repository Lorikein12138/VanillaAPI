package service

import (
	"context"
	"sort"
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
	eligible := func(card *ChannelModelPricing) bool {
		return card != nil && (card.BillingMode == BillingModeVideo ||
			g.ModelType == "video" && (card.BillingMode == BillingModePerRequest || card.BillingMode == BillingModeImage))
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
			if eligible(group) || eligible(channel) {
				break
			}
		}
	}
	if !eligible(group) && !eligible(channel) {
		return false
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
	m.Pricing = s.billingService.plazaVideoPricing(ctx, g, model, group, channel)
	return true
}

func (s *BillingService) plazaVideoPricing(ctx context.Context, g *Group, model string, group, channel *ChannelModelPricing) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeVideo}
	boundaries := map[int]bool{0: true}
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
	}
	edges := make([]int, 0, len(boundaries))
	for edge := range boundaries {
		edges = append(edges, edge)
	}
	sort.Ints(edges)
	for _, resolution := range plazaVideoResolutions {
		var seconds *float64
		for i, lower := range edges {
			// No representable integer duration above MaxInt.
			if lower == int(^uint(0)>>1) {
				continue
			}
			input := VideoPricingInput{Model: model, Resolution: resolution, DurationSeconds: lower + 1}
			selection, err := s.selectVideoPricing(ctx, input, g, channel)
			if g.ModelType == "video" && group != nil && group.Platform == PlatformOpenAI && group.BillingMode == BillingModePerRequest {
				selection, err = SelectVideoCardPricing(group, input, PricingSourceGroup), nil
			}
			if err != nil || !selection.Matched {
				continue
			}
			price := selection.UnitPrice
			if selection.Unit == VideoPricingUnitPerSecond {
				seconds = &price
				continue
			}
			tier := VideoRequestPriceTier{Resolution: resolution, MinDurationSeconds: lower, PerRequestPrice: &price}
			if i+1 < len(edges) {
				upper := edges[i+1]
				tier.MaxDurationSeconds = &upper
			}
			// Coalesce adjacent intervals that have the same price.
			if n := len(out.VideoRequestPriceTiers); n > 0 {
				previous := &out.VideoRequestPriceTiers[n-1]
				if previous.Resolution == resolution && previous.MaxDurationSeconds != nil &&
					*previous.MaxDurationSeconds == lower && *previous.PerRequestPrice == price {
					previous.MaxDurationSeconds = tier.MaxDurationSeconds
					continue
				}
			}
			out.VideoRequestPriceTiers = append(out.VideoRequestPriceTiers, tier)
		}
		if seconds != nil {
			out.Intervals = append(out.Intervals, PricingInterval{TierLabel: resolution, PerRequestPrice: seconds})
		}
	}
	if group != nil && group.BillingMode == BillingModeVideo {
		out.ReasoningEffortMultipliers = group.ReasoningEffortMultipliers
	} else if channel != nil {
		out.ReasoningEffortMultipliers = channel.ReasoningEffortMultipliers
	}
	return out
}
