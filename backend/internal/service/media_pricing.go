package service

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

var ErrMediaPrice = errors.New("media price unavailable")

const SpeechPath = "/v1/audio/speech"

// MediaPriceSnapshot extends the existing immutable task quote. No request
// parameters, generated assets, owner credentials or signed URLs are stored.
type MediaPriceSnapshot struct {
	Version                   int
	Mode                      BillingMode
	UnitPrice, StatsUnitPrice float64
	ReferenceCount            int
	ReferenceFee              float64
	Tier                      string
	ChannelID                 int64
	EstimatedMS               int64
	BillingSource             string
	ImageRates                map[string]MediaImageRate `json:",omitempty"`
}

func (q *VideoQuote) mediaCost(count int, ms int64) (*CostBreakdown, error) {
	p := q.Media
	if p == nil || p.Version != 1 || count <= 0 || !validVideoUnitPrice(p.UnitPrice) || p.UnitPrice == 0 || !validVideoUnitPrice(p.ReferenceFee) || !validVideoUnitPrice(q.Input.RateMultiplier) {
		return nil, ErrMediaPrice
	}
	units := 1.0
	switch p.Mode {
	case BillingModeAudio:
		if ms <= 0 || ms > 3600000 {
			return nil, errMediaReceipt
		}
		units = float64(ms) / 1000
	case BillingModePerRequest:
	case BillingModeImage:
		units = float64(count)
	default:
		return nil, ErrMediaPrice
	}
	amount := units * p.UnitPrice
	cost := &CostBreakdown{BillingMode: string(p.Mode), TotalCost: amount + p.ReferenceFee, ActualCost: amount*q.Input.RateMultiplier + p.ReferenceFee}
	if !validVideoUnitPrice(cost.TotalCost) || !validVideoUnitPrice(cost.ActualCost) {
		return nil, ErrMediaPrice
	}
	return cost, nil
}

func (s *OpenAIGatewayService) QuoteMedia(ctx context.Context, key *APIKey, a *Account, model string, image *OpenAIImagesRequest, estimateMS int64) (*VideoQuote, error) {
	if key == nil || key.Group == nil || key.GroupID == nil || a == nil || s.resolver == nil {
		return nil, ErrMediaPrice
	}
	if compatibleVideoPrincipal(a) == "" {
		return nil, ErrMediaPrice
	}
	rate := s.ResolveUserGroupRateMultiplier(ctx, key.UserID, *key.GroupID, key.Group.RateMultiplier)
	return s.resolver.quoteMedia(ctx, key, a, model, image, estimateMS, rate)
}

// quoteMedia is shared with the public catalog. Only the gateway handles
// actual credentials. Catalog callers use the presence flag from SQL.
func (s *ModelPricingResolver) quoteMedia(ctx context.Context, key *APIKey, a *Account, model string, image *OpenAIImagesRequest, estimateMS int64, rate float64) (*VideoQuote, error) {
	if s == nil || s.channelService == nil {
		return nil, ErrMediaPrice
	}
	capability := OpenAIEndpointCapabilitySpeech
	if image != nil {
		capability = OpenAIEndpointCapabilityImageTasks
	}
	if !a.SupportsOpenAIEndpointCapability(capability) {
		return nil, ErrMediaPrice
	}
	at := GatewayTokenRequestPricingAtFromContext(ctx)
	if at.IsZero() {
		at = time.Now()
	}
	mapping := s.channelService.ResolveChannelMapping(ctx, *key.GroupID, model)
	mapped := mapping.MappedModel
	if mapped == "" || !a.isModelMappingSupported(mapped) {
		return nil, ErrMediaPrice
	}
	upstream := a.GetMappedModel(mapped)
	var price *ResolvedPricing
	var billed string
	for _, candidate := range mediaBillingCandidates(mapping.BillingModelSource, model, mapped, upstream) {
		if matchGroupModelPricing(key.Group, candidate) == nil && s.lookupChannelPricingNormalized(ctx, *key.GroupID, candidate) == nil {
			continue
		}
		price = s.resolveQuiet(ctx, PricingInput{GroupID: key.GroupID, Group: key.Group, Model: candidate, PricingAt: at})
		if price != nil {
			billed = candidate
			break
		}
	}
	if price == nil || price.channelPricing == nil {
		return nil, ErrMediaPrice
	}
	p := &MediaPriceSnapshot{Version: 1, Mode: price.Mode, ChannelID: mapping.ChannelID, BillingSource: mapping.BillingModelSource}

	count := 1
	if image != nil {
		if price.Mode != BillingModeImage || image.Stream || image.N < 1 || image.N > math.MaxInt32 {
			return nil, ErrMediaPrice
		}
		count = image.N
		p.Tier = NormalizeImageBillingTierOrDefault(image.SizeTier)
		p.ReferenceCount = image.referenceImageCount()
		p.ReferenceFee = referenceImageSurcharge(price.channelPricing, p.ReferenceCount)
		_, rate = computePeakAwareMultipliers(key, rate, at)
	} else if p.Mode != BillingModeAudio && p.Mode != BillingModePerRequest {
		return nil, ErrMediaPrice
	}
	if p.Mode == BillingModeAudio {
		if price.channelPricing.AudioSecondPrice == nil {
			return nil, ErrMediaPrice
		}
		p.UnitPrice = *price.channelPricing.AudioSecondPrice
		p.EstimatedMS = estimateMS
		p.StatsUnitPrice = p.UnitPrice
		if stats := resolveAudioStatsCost(ctx, s.channelService, a.ID, *key.GroupID, model, mapped, upstream, 1000, false, p.UnitPrice); stats != nil {
			p.StatsUnitPrice = *stats
		}
	} else {
		// Freeze the card for every size. The receipt can legitimately report an
		// output size different from the requested size, including after restart.
		statsCard, err := s.mediaStatsCard(ctx, a.ID, *key.GroupID, model, mapped, upstream, p.Mode)
		if err != nil {
			return nil, err
		}
		units := func(tier string) MediaImageRate {
			unit := mediaRequestRate(price.channelPricing, tier)
			if price.Source == PricingSourceChannel && tier != "" {
				if override := key.Group.GetImagePrice(tier); override != nil {
					unit = *override
				}
			}
			stats := unit
			if statsCard != nil {
				stats = mediaRequestRate(statsCard, tier)
			}
			return MediaImageRate{Unit: unit, Stats: stats}
		}
		if p.Mode == BillingModeImage {
			p.ImageRates = map[string]MediaImageRate{}
			for _, tier := range []string{"1K", "2K", "4K", "8K"} {
				p.ImageRates[tier] = units(tier)
			}
			if price.Source == PricingSourceGroup {
				if card := s.lookupChannelPricingNormalized(ctx, *key.GroupID, billed); card != nil {
					p.ReferenceFee = referenceImageSurcharge(card, p.ReferenceCount)
				}
			}
		}
		chosen := units(p.Tier)
		p.UnitPrice, p.StatsUnitPrice = chosen.Unit, chosen.Stats
	}
	q := &VideoQuote{Media: p, Input: VideoPricingInput{Model: billed, PricingAt: at, RateMultiplier: rate, Count: count}, OriginalModel: model, UpstreamModel: upstream, ChannelMappedModel: mapped, AccountID: a.ID, AccountMultiplier: a.BillingRateMultiplier()}
	cost, err := q.mediaCost(count, p.EstimatedMS)
	if err != nil {
		return nil, err
	}
	q.ReservedAmount = cost.ActualCost
	q.QuotedAmount = cost.ActualCost
	if !validVideoUnitPrice(p.StatsUnitPrice) || !validVideoUnitPrice(q.AccountMultiplier) {
		return nil, ErrMediaPrice
	}
	if group := key.Group; group.ProfitControlEnabled {
		factor := 1 - group.ProfitMinMargin - group.ProfitSafetyBuffer
		if a.RateMultiplier == nil || !validVideoUnitPrice(*a.RateMultiplier) || profitControlOverThreshold(p.StatsUnitPrice*q.AccountMultiplier, p.UnitPrice*rate*factor) {
			return nil, &AudioProfitVetoError{}
		}
	}
	return q, nil
}

func (q *VideoQuote) mediaStatsCost(r *OpenAIForwardResult) *float64 {
	p := q.Media
	units := 1.0
	switch p.Mode {
	case BillingModeAudio:
		units = float64(r.AudioDurationMS) / 1000
	case BillingModeImage:
		units = float64(r.ImageCount)
	}
	return new(p.StatsUnitPrice * units)
}

func (s *OpenAIGatewayService) mediaImageModel(ctx context.Context, groupIDs []*int64, group *Group, model string) bool {
	if len(groupIDs) == 0 || groupIDs[0] == nil || strings.TrimSpace(model) == "" || s.channelService == nil || s.resolver == nil {
		return false
	}
	gid := *groupIDs[0]
	mapping := s.ResolveChannelMapping(ctx, gid, model)
	if mapping.BillingModelSource == BillingModelSourceUpstream || mapping.BillingModelSource == BillingModelSourceResponse {
		return true
	}
	for _, m := range mediaBillingCandidates(mapping.BillingModelSource, model, mapping.MappedModel, "") {
		p := matchGroupModelPricing(group, m)
		if p == nil {
			p = s.resolver.lookupChannelPricingNormalized(ctx, gid, m)
		}
		if p != nil {
			return p.BillingMode == BillingModeImage
		}
	}
	return false
}

type MediaImageRate struct{ Unit, Stats float64 }

func mediaRequestRate(card *ChannelModelPricing, tier string) float64 {
	if tier != "" {
		for _, iv := range card.Intervals {
			if strings.EqualFold(iv.TierLabel, tier) && iv.PerRequestPrice != nil {
				return *iv.PerRequestPrice
			}
		}
	} else if iv := FindMatchingInterval(card.Intervals, 0); iv != nil && iv.PerRequestPrice != nil {
		return *iv.PerRequestPrice
	}
	if card.PerRequestPrice != nil {
		return *card.PerRequestPrice
	}
	return 0
}

func (s *ModelPricingResolver) mediaStatsCard(ctx context.Context, accountID, groupID int64, requested, mapped, upstream string, mode BillingMode) (*ChannelModelPricing, error) {
	if s.channelService == nil {
		return nil, nil
	}
	ch, err := s.channelService.GetChannelForGroupStrict(ctx, groupID)
	if ch == nil || err != nil {
		return nil, err
	}
	platform := channelLookupPlatform(ctx, s.channelService.GetGroupPlatform(ctx, groupID))
	for _, rule := range ch.AccountStatsPricingRules {
		if !matchAccountStatsRule(&rule, accountID, groupID) {
			continue
		}
		for _, model := range usageBillingModelCandidates(upstream, mapped, requested) {
			if p := findPricingForModel(rule.Pricing, platform, strings.ToLower(model)); p != nil && p.BillingMode == mode {
				return p, nil
			}
		}
	}
	for _, model := range usageBillingModelCandidates(requested, mapped, upstream) {
		if p := s.channelService.GetChannelModelPricing(ctx, groupID, model); p != nil && p.BillingMode == mode {
			return p, nil
		}
	}
	return nil, nil
}

func (q VideoQuote) withMediaOutput(tier string) VideoQuote {
	if p := q.Media; p != nil && p.Mode == BillingModeImage && tier != "" && p.ImageRates != nil {
		pricing := *p
		unit := p.ImageRates[tier]
		pricing.UnitPrice, pricing.StatsUnitPrice = unit.Unit, unit.Stats
		q.Media = &pricing
	}
	return q
}
