package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

func workbenchGroupEligible(g *Group) bool {
	return g != nil && g.ID > 0 && g.IsActive() && !g.ClaudeCodeOnly && g.SubscriptionType == SubscriptionTypeStandard
}

// Resolve an operation from the configured group, actual account mapping and
// capability flags. The model name is opaque (including aliases and vendors).
func workbenchProtocol(ctx context.Context, g *Group, m PlazaModel, mapped string, accounts []Account) string {
	if !workbenchGroupEligible(g) || strings.TrimSpace(m.Name) == "" || strings.ContainsAny(m.Name, "*\\?#\r\n\x00") || (m.Platform == PlatformGemini && !isSafeUpstreamPathSegment(m.Name)) ||
		(g.Platform != PlatformComposite && g.Platform != m.Platform) || mapped == "" {
		return ""
	}
	kind := EffectiveGroupModelType(g.ModelType)
	var fallback string
	for i := range accounts {
		a := &accounts[i]
		mixed := a.Platform == PlatformAntigravity && a.IsMixedSchedulingEnabled() && plazaAntigravityServes(m.Platform)
		if a.Platform != m.Platform && !mixed {
			continue
		}
		if !a.IsSchedulableForModelWithContext(ctx, mapped) || !a.IsModelSupported(mapped) {
			continue
		}
		switch kind {
		case "text":
			switch m.Platform {
			case PlatformGemini:
				return "gemini"
			case PlatformAnthropic, PlatformAntigravity:
				return "messages"
			default:
				if domain.UsesOpenAIGateway(m.Platform) && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) {
					// Chat is the gateway's standard entry for heterogeneous chat/Responses
					// accounts. The account's own bridge selects the wire format.
					if m.Platform == PlatformOpenAI && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityResponses) {
						return "responses"
					}
					fallback = "chat"
				}
			}
		case "image":
			if !GroupAllowsImageGeneration(g) {
				continue
			}
			switch m.Platform {
			case PlatformOpenAI:
				if a.SupportsOpenAIImageCapability(OpenAIImagesCapabilitySync) {
					return "images"
				}
			case PlatformGrok:
				if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityGrokMediaGeneration) {
					return "grok_image"
				}
			case PlatformGemini:
				return "gemini_image"
			}
		case "audio":
			if m.Pricing != nil && m.Pricing.BillingMode == BillingModeAudio && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance) {
				return "ark_audio"
			}
			// Voice is a fixed /tts endpoint. Do not turn every arbitrary
			// model on an audio account into a copy of that endpoint.
			if g.Platform == PlatformGrok && g.AudioTTSPricePerMillionChars != nil &&
				WorkbenchVoiceAccount(a, mapped) {
				return "tts"
			}
		case "video":
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations) && compatibleVideoClaimStrength(a, mapped) != CompositeClaimNone {
				return "compatible_video"
			}
			if a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance) {
				fallback = "ark_video"
			}
			if m.Platform == PlatformGrok && GroupAllowsImageGeneration(g) && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityGrokMediaGeneration) {
				fallback = "grok_video"
			}
		}
	}
	return fallback
}

func WorkbenchVoiceAccount(a *Account, mapped string) bool {
	return a != nil && a.Platform == PlatformGrok && a.IsModelSupported(mapped) &&
		a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) && (mapped == "tts" || a.GetMappedModel(mapped) == "tts")
}

// The HTTP voice gateway bills the fixed endpoint "tts" in million-character
// units, even when account selection uses an alias. A channel/group request
// tariff for that endpoint takes precedence over the group voice fallback.
func workbenchTTSUnit(resolver *ModelPricingResolver, resolved *ResolvedPricing, g *Group) *float64 {
	if resolver != nil && resolved != nil && (resolved.Source == PricingSourceGroup || resolved.Source == PricingSourceChannel) && resolved.Mode == BillingModePerRequest {
		cost, err := resolver.billingService.calculatePerRequestCost(resolved, CostInput{SizeTier: "tts", UsageUnits: 1, RateMultiplier: 1, Resolver: resolver})
		if err != nil || !validVideoUnitPrice(cost.ActualCost) {
			return nil
		}
		return &cost.ActualCost
	}
	return g.AudioTTSPricePerMillionChars
}

func workbenchOptionID(gid int64, platform, model, operation, protocol string) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{platform, model, operation, protocol}, "\x00")))
	return fmt.Sprintf("%d-%x", gid, digest[:16])
}

func workbenchOptionGroupID(id string) int64 {
	raw, suffix, ok := strings.Cut(id, "-")
	if !ok || len(suffix) != 32 {
		return -1
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return -1
	}
	return n
}

func workbenchOptions(ctx context.Context, g *Group, m PlazaModel, mapped string, accounts []Account, rate float64, now time.Time) []WorkbenchOption {
	protocol := workbenchProtocol(ctx, g, m, mapped, accounts)
	if protocol == "" || m.VideoPriceDependsOnAccount || !validVideoUnitPrice(rate) {
		return nil
	}
	p := m.Pricing
	if protocol == "compatible_video" && m.CompatibleVideoPricing != nil {
		p = m.CompatibleVideoPricing
	}
	if protocol == "tts" {
		p = &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: g.AudioTTSPricePerMillionChars}
	}
	if p == nil {
		return nil
	}
	kind := EffectiveGroupModelType(g.ModelType)
	key := &APIKey{Group: g, GroupID: &g.ID}
	textRate, imageRate := computePeakAwareMultipliers(key, rate, now)
	op := kind
	switch kind {
	case "text":
		if p.BillingMode != BillingModeToken && p.BillingMode != BillingModePerRequest && p.BillingMode != "" {
			return nil
		}
		rate = textRate * workbenchTimeMultiplier(p, m.TimePricing, now)
	case "image":
		if p.BillingMode != BillingModePerRequest && p.BillingMode != BillingModeImage && p.BillingMode != BillingModeToken {
			return nil
		}
		rate = imageRate
	case "video":
		rate = resolveVideoRateMultiplier(key, rate)
	case "audio":
		if protocol == "tts" {
			rate = textRate
			op = "tts"
		}
	}
	var imageAccounts []Account
	if kind == "image" {
		for i := range accounts {
			a := &accounts[i]
			mixed := a.IsMixedSchedulingEnabled() && plazaAntigravityServes(m.Platform)
			if (a.Platform != m.Platform && !mixed) || !a.IsSchedulableForModelWithContext(ctx, mapped) || !a.IsModelSupported(mapped) {
				continue
			}
			if protocol == "images" {
				required := (&OpenAIImagesRequest{SyncOnly: true}).RequiredCapabilityForModel(mapped)
				if !a.SupportsOpenAIImageCapability(required) {
					continue
				}
			}
			imageAccounts = append(imageAccounts, *a)
		}
		if len(imageAccounts) == 0 {
			return nil
		}
	}
	makeOption := func(operation string) WorkbenchOption {
		o := WorkbenchOption{
			ID:      workbenchOptionID(g.ID, m.Platform, m.Name, operation, protocol),
			GroupID: g.ID, GroupName: g.Name, GroupPlatform: g.Platform, DisplayCategory: g.DisplayCategory,
			Model: m.Name, Platform: m.Platform, Kind: kind, Operation: operation,
			Fields: []WorkbenchField{}, Inputs: []WorkbenchInput{},
			protocol: protocol, pricing: p, multiplier: rate, group: g, billingModel: mapped,
		}
		o.configureFields(imageAccounts...)
		o.configureTextEnvelope(ctx, accounts)
		return o
	}
	option := makeOption(op)
	if !option.setDisplayPrice() {
		return nil
	}
	out := []WorkbenchOption{option}
	if kind == "image" {
		edit := makeOption("edit")
		if edit.setDisplayPrice() {
			out = append(out, edit)
		}
	}
	return out
}

func workbenchTimeMultiplier(p *ChannelModelPricing, s *TimePricingSchedule, now time.Time) float64 {
	if s == nil {
		if p.TimePricing != nil {
			return p.TimePricing.MultiplierAt(now)
		}
		return 1
	}
	c := ChannelTimePricing{Timezone: s.Timezone, WeekdaysOnly: s.WeekdaysOnly}
	for _, r := range s.Periods {
		c.Periods = append(c.Periods, ChannelTimePricingPeriod(r))
	}
	return c.MultiplierAt(now)
}

// WorkbenchDirectory reuses the channel catalog and the gateway's actual
// schedulable members. Unlike the public catalog, it never exposes inaccessible
// groups. A quote or dispatch loads only the requested group's live members.
func (s *ModelPlazaService) WorkbenchDirectory(ctx context.Context, keys *APIKeyService, composite *CompositeRouteResolver, userID, onlyGroup int64, now time.Time) ([]WorkbenchOption, error) {
	allowed, err := keys.GetAvailableGroups(ctx, userID)
	if err != nil {
		return nil, err
	}
	groups := make([]Group, 0, len(allowed))
	for i := range allowed {
		g := &allowed[i]
		if workbenchGroupEligible(g) && (onlyGroup == 0 || g.ID == onlyGroup) {
			groups = append(groups, *g)
		}
	}
	out := []WorkbenchOption{}
	if len(groups) == 0 {
		return out, nil
	}
	rates, err := keys.GetUserGroupRates(ctx, userID)
	if err != nil {
		return nil, err
	}
	var accounts []Account
	if onlyGroup > 0 {
		accounts, err = s.accountRepo.ListSchedulableByGroupID(ctx, onlyGroup)
	} else {
		accounts, err = s.accountRepo.ListSchedulable(ctx)
	}
	if err != nil {
		return nil, err
	}
	members := make(map[int64][]Account, len(groups))
	for i := range accounts {
		a := &accounts[i]
		if !a.IsSchedulable() {
			continue
		}
		if onlyGroup > 0 {
			members[onlyGroup] = append(members[onlyGroup], *a)
			continue
		}
		for _, id := range a.GroupIDs {
			members[id] = append(members[id], *a)
		}
	}
	dirs := make(map[int64]*plazaGroupDirectory, len(groups))
	byID := make(map[int64]*Group, len(groups))
	for i := range groups {
		g := &groups[i]
		// A workbench selection is never permission to fall back to another group.
		g.FallbackGroupID = nil
		g.FallbackGroupIDOnInvalidRequest = nil
		dir := newPlazaGroupDirectory(members[g.ID])
		if g.ModelAllowlist.Enabled {
			// The worker uses this same group snapshot for gateway admission.
			g.ModelAllowlist = ResolveEffectiveGroupModelAllowlist(g.ModelAllowlist, dir.accounts)
			dir.allowlist = g.ModelAllowlist
		}
		byID[g.ID] = g
		dirs[g.ID] = dir
	}
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := s.listCatalogGroups(ctx, false, channels, groups, dirs)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(catalog, func(a, b PlazaGroup) int {
		if order := cmp.Compare(byID[a.ID].SortOrder, byID[b.ID].SortOrder); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	for _, pg := range catalog {
		g := byID[pg.ID]
		dir := dirs[g.ID]
		rate, ok := rates[g.ID]
		if !ok {
			rate = g.RateMultiplier
		}
		var groupModelPlatforms []string
		if g.DisplayCategory == "domestic" {
			for _, m := range pg.Models {
				if !slices.Contains(groupModelPlatforms, m.Platform) {
					groupModelPlatforms = append(groupModelPlatforms, m.Platform)
				}
			}
		}
		for _, m := range pg.Models {
			if dir.allowlist.Enabled && !dir.allowlist.Allows(m.Name) {
				continue
			}
			target := WithResolvedTargetPlatform(ctx, m.Platform)
			mapped := m.Name
			if s.resolver != nil && s.resolver.channelService != nil {
				mapping := s.resolver.channelService.ResolveChannelMapping(target, g.ID, m.Name)
				if mapping.MappedModel != "" {
					mapped = mapping.MappedModel
				}
			}
			optionGroup := g
			if g.Platform == PlatformGrok && EffectiveGroupModelType(g.ModelType) == "audio" && s.resolver != nil {
				resolved := s.resolver.resolveQuiet(target, PricingInput{Model: "tts", PricingAt: now, GroupID: &g.ID, Group: g})
				configured := *g
				configured.AudioTTSPricePerMillionChars = workbenchTTSUnit(s.resolver, resolved, g)
				optionGroup = &configured
			}
			options := workbenchOptions(target, optionGroup, m, mapped, dir.accounts, rate, now)
			if len(options) == 0 {
				continue
			}
			if g.Platform == PlatformComposite && !workbenchCompositeAllowed(ctx, composite, options[0]) {
				continue
			}
			for i := range options {
				options[i].group = g
				options[i].GroupModelPlatforms = groupModelPlatforms
			}
			out = append(out, options...)
		}
	}
	return out, nil
}

func workbenchCompositeAllowed(ctx context.Context, resolver *CompositeRouteResolver, o WorkbenchOption) bool {
	if resolver == nil {
		return false
	}
	var d CompositeRouteDecision
	var err error
	if o.protocol == "compatible_video" {
		d, err = resolver.ResolveCompatibleVideo(ctx, o.GroupID, o.Model)
	} else {
		endpoint := map[string]string{"responses": CompositeRouteEndpointResponses, "chat": CompositeRouteEndpointChatCompletions, "messages": CompositeRouteEndpointMessages, "images": CompositeRouteEndpointImages, "grok_image": CompositeRouteEndpointImages, "gemini": CompositeRouteEndpointGemini, "gemini_image": CompositeRouteEndpointGemini}[o.protocol]
		if endpoint == "" {
			endpoint = CompositeRouteEndpointAny
		}
		d, err = resolver.Resolve(ctx, o.GroupID, o.Model, endpoint)
	}
	return err == nil && d.Matched && d.TargetPlatform == o.Platform && (len(d.CandidatePlatforms) == 0 || (len(d.CandidatePlatforms) == 1 && slices.Contains(d.CandidatePlatforms, o.Platform)))
}
