package service

import (
	"context"
)

func mediaBillingCandidates(source, requested, mapped, upstream string) []string {
	primary := mapped
	switch source {
	case BillingModelSourceRequested:
		primary = requested
	case BillingModelSourceUpstream, BillingModelSourceResponse:
		primary = upstream
	}
	return usageBillingModelCandidates(primary, upstream, mapped, requested)
}

func usableMediaPrice(p *ChannelModelPricing) bool {
	positive := func(v *float64) bool { return v != nil && *v > 0 && validVideoUnitPrice(*v) }
	if p == nil {
		return false
	}
	switch p.BillingMode {
	case BillingModeAudio:
		return positive(p.AudioSecondPrice)
	case BillingModeImage, BillingModePerRequest:
		if positive(p.PerRequestPrice) {
			return true
		}
		for _, tier := range p.Intervals {
			if positive(tier.PerRequestPrice) && (p.BillingMode == BillingModeImage || tier.MinTokens == 0) {
				return true
			}
		}
		return false
	case BillingModeVideo:
		if len(p.VideoRequestPriceTiers) > 0 {
			return true
		}
	}
	return !pricingNeedsFallback(p)
}

// A price, an endpoint and the mapped model must all match the same live
// account. Never combine a disabled account's declaration with another key.
func (s *ModelPlazaService) availablePlazaPricing(ctx context.Context, d *plazaGroupDirectory, g *Group, ch *Channel, m SupportedModel) (*ChannelModelPricing, []string, bool) {
	if d.allowlist.Enabled && !plazaDisplayPatternAllows(d.allowlist.Models, m.Name) {
		return nil, nil, false
	}
	if g.Platform == PlatformComposite {
		ctx = WithResolvedTargetPlatform(ctx, m.Platform)
	}
	mapped := m.Name
	if s.resolver != nil && s.resolver.channelService != nil {
		mapped = s.resolver.channelService.ResolveChannelMapping(ctx, g.ID, m.Name).MappedModel
	}
	if m.Platform != PlatformOpenAI {
		return m.Pricing, nil, d.declares(m.Platform, m.Name) && (usableMediaPrice(m.Pricing) || usableMediaPrice(matchGroupModelPricing(g, m.Name)))
	}
	var legacy *ChannelModelPricing
	for i := range d.accounts {
		a := &d.accounts[i]
		if a.Platform != m.Platform || !a.IsSchedulableForModelWithContext(ctx, mapped) || !plazaDisplayPatternAllows(plazaAccountModelPatterns(a, m.Platform), mapped) || !a.isModelMappingSupported(mapped) {
			continue
		}
		upstream := a.GetMappedModel(mapped)
		if ch.RestrictModels && s.resolver != nil && s.resolver.channelService != nil {
			restricted := billingModelForRestriction(ch.BillingModelSource, m.Name, mapped)
			if restricted == "" {
				restricted = upstream
			}
			if s.resolver.channelService.IsModelRestricted(ctx, g.ID, restricted) {
				continue
			}
		}
		var price *ChannelModelPricing
		for _, candidate := range mediaBillingCandidates(ch.BillingModelSource, m.Name, mapped, upstream) {
			price = matchGroupModelPricing(g, candidate)
			if price == nil && s.resolver != nil && s.resolver.channelService != nil {
				price = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, candidate)
			}
			if price == nil {
				price = ch.GetModelPricingByPlatform(m.Platform, candidate)
			}
			if price != nil {
				break
			}
		}
		if price == nil || pricingNeedsFallback(price) && price.BillingMode == BillingModeToken {
			price = m.Pricing
		}
		if !usableMediaPrice(price) {
			continue
		}
		canServe := func(image *OpenAIImagesRequest) bool {
			if a.Credentials["has_api_key"] != true {
				return false
			}
			key := &APIKey{GroupID: &g.ID, Group: g}
			_, err := s.resolver.quoteMedia(ctx, key, a, m.Name, image, 1000, d.rate)
			return err == nil
		}
		switch price.BillingMode {
		case BillingModeAudio, BillingModePerRequest:
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySpeech) {
				if canServe(nil) {
					return price, []string{SpeechPath}, true
				}
				continue
			}
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance) {
				legacy = price
				continue
			}
			if price.BillingMode == BillingModePerRequest && g.ModelType != "audio" && (a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations) || a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions)) {
				legacy = price
			}
		case BillingModeImage:
			if !GroupAllowsImageGeneration(g) {
				continue
			}
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityImageTasks) {
				for _, tier := range []string{"2K", "1K", "4K", "8K"} {
					if a.SupportsOpenAIImageSizeTier(tier) && canServe(&OpenAIImagesRequest{N: 1, SizeTier: tier}) {
						if matchGroupModelPricing(g, mapped) == nil {
							price = plazaImageDisplayPricing(price, g)
						}
						return price, []string{openAIImagesGenerationsEndpoint, openAIImagesEditsEndpoint}, true
					}
				}
				continue
			}
			if (validateCompatibleImagesModel(mapped) == nil || isSeedreamCompatibleImageModel(mapped)) && a.SupportsOpenAIImageCapability(OpenAIImagesCapabilityBasic) {
				legacy = price
			}
		case BillingModeVideo:
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations) || a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance) {
				legacy = price
			}
		default:
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) || a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityEmbeddings) {
				legacy = price
			}
		}
	}
	return legacy, nil, legacy != nil
}
