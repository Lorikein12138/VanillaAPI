package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtendedVideoBillingTiers(t *testing.T) {
	const model = "grok-imagine-video-2"
	prices := NormalizeVideoModelPrices(map[string]map[string]float64{
		model: {"768": 0.12, "960P": 0.18, "1440p": 0.40},
	})
	require.Equal(t, map[string]float64{"768p": 0.12, "960p": 0.18, "1440p": 0.40}, prices[model])
	svc := &BillingService{}
	for tier, price := range prices[model] {
		cost := svc.CalculateVideoCost(model, tier, 1, 5, &VideoPriceConfig{ModelPrices: prices}, 1.0)
		require.InDelta(t, price*5, cost.TotalCost, 1e-9)
	}
}

func TestCanonicalGrokImagineVideoPriceFamily(t *testing.T) {
	t.Parallel()
	require.Equal(t, VideoPriceFamilyGrokImagineVideo, CanonicalGrokImagineVideoPriceFamily("grok-imagine-video"))
	require.Equal(t, VideoPriceFamilyGrokImagineVideo15, CanonicalGrokImagineVideoPriceFamily("grok-imagine-video-1.5"))
	require.Equal(t, VideoPriceFamilyGrokImagineVideo15, CanonicalGrokImagineVideoPriceFamily("grok-imagine-video-1.5-preview"))
	require.Equal(t, VideoPriceFamilyGrokImagineVideo15, CanonicalGrokImagineVideoPriceFamily("xai/grok-video-1.5"))
	require.Equal(t, "grok-imagine-video-2", CanonicalGrokImagineVideoPriceFamily("grok-imagine-video-2"))
	require.Equal(t, "grok-imagine-video-2", CanonicalGrokImagineVideoPriceFamily("xai/grok-imagine-video-2"))
}

func TestNormalizeAndLookupVideoModelPrices(t *testing.T) {
	t.Parallel()
	raw := map[string]map[string]float64{
		"grok-imagine-video-1.5-preview": {"480p": 0.08, "720p": 0.14},
		"grok-imagine-video":             {"480p": 0.05},
		"grok-imagine-video-2":           {"1080p": 0.4},
	}
	norm := NormalizeVideoModelPrices(raw)
	require.NotNil(t, norm)
	require.Contains(t, norm, VideoPriceFamilyGrokImagineVideo15)
	require.Contains(t, norm, VideoPriceFamilyGrokImagineVideo)
	require.Contains(t, norm, "grok-imagine-video-2")

	p15 := LookupVideoModelPrice(norm, "grok-imagine-video-1.5", "480p")
	require.NotNil(t, p15)
	require.InDelta(t, 0.08, *p15, 1e-9)

	pBase := LookupVideoModelPrice(norm, "grok-imagine-video", "480p")
	require.NotNil(t, pBase)
	require.InDelta(t, 0.05, *pBase, 1e-9)
	// A missing model-specific tier must fall back to the flat tier price,
	// rather than borrowing another model-specific resolution.
	require.Nil(t, LookupVideoModelPrice(norm, "grok-imagine-video", "720p"))

	p2 := LookupVideoModelPrice(norm, "grok-imagine-video-2", "1080p")
	require.NotNil(t, p2)
	require.InDelta(t, 0.4, *p2, 1e-9)

	// Unmatched model → nil (caller falls back to flat columns / defaults).
	require.Nil(t, LookupVideoModelPrice(norm, "unknown-model", "480p"))
}

func TestNormalizeVideoModelPricesDropsUnknownResolutions(t *testing.T) {
	t.Parallel()
	// "1080i" and "potato" are not billable tiers. Collapsing them into 480p would
	// charge a 480p request at the operator's high-resolution price.
	norm := NormalizeVideoModelPrices(map[string]map[string]float64{
		"grok-imagine-video": {"480p": 0.05, "potato": 0.50, "1080i": 0.30},
	})
	require.NotNil(t, norm)
	require.Equal(t, map[string]float64{VideoBillingResolution480P: 0.05}, norm[VideoPriceFamilyGrokImagineVideo])

	// A model whose tiers are all unrecognized contributes no family at all.
	require.Nil(t, NormalizeVideoModelPrices(map[string]map[string]float64{
		"grok-imagine-video": {"potato": 0.50},
	}))
}

func TestNormalizeVideoModelPricesIsDeterministicAcrossAliasConflicts(t *testing.T) {
	t.Parallel()
	// Both keys canonicalize onto grok-imagine-video-1.5 and disagree on 480p.
	// Whichever price wins, it must be the same one on every run — a Go map walk
	// would let two processes bill the same request differently.
	raw := map[string]map[string]float64{
		"grok-imagine-video-1.5":         {"480p": 0.08},
		"grok-imagine-video-1.5-preview": {"480p": 0.11},
		"grok-video-1.5":                 {"480p": 0.09},
	}
	first := NormalizeVideoModelPrices(raw)
	require.NotNil(t, first)
	for i := 0; i < 50; i++ {
		require.Equal(t, first, NormalizeVideoModelPrices(raw), "run %d diverged", i)
	}

	// Aliases within one model key normalize to the same tier deterministically too.
	aliased := map[string]map[string]float64{
		"grok-imagine-video": {"720": 0.12, "720p": 0.13, "hd": 0.14},
	}
	firstAliased := NormalizeVideoModelPrices(aliased)
	require.NotNil(t, firstAliased)
	for i := 0; i < 50; i++ {
		require.Equal(t, firstAliased, NormalizeVideoModelPrices(aliased), "run %d diverged", i)
	}
}

func TestLookupVideoBillingResolutionReportsUnknownTiers(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"480", "480p", "SD", "720", "hd", "1080", "full-hd", " fhd ", "4k", "2160p"} {
		normalized, ok := LookupVideoBillingResolution(in)
		require.True(t, ok, "input=%q", in)
		require.NotEmpty(t, normalized)
	}
	for _, in := range []string{"", "1080i", "potato"} {
		normalized, ok := LookupVideoBillingResolution(in)
		require.False(t, ok, "input=%q", in)
		require.Empty(t, normalized)
	}
	// Runtime billing still needs a tier for unrecognized upstream values.
	require.Equal(t, VideoBillingResolution480P, NormalizeVideoBillingResolutionOrDefault("potato"))
	require.Equal(t, VideoBillingResolution1080P, NormalizeVideoBillingResolutionOrDefault("full_hd"))
}

func TestVideoPriceConfigFromAPIKeyPreservesRawOverrides(t *testing.T) {
	// API key lookup keeps raw custom keys, while Group.VideoPriceConfig normalizes them.
	raw := &Group{VideoModelPrices: map[string]map[string]float64{" Custom ": {"720P": .5}}}
	require.Equal(t, raw.VideoModelPrices, videoPriceConfigFromAPIKey(&APIKey{Group: raw}).ModelPrices)
	require.Equal(t, .5, raw.VideoPriceConfig().ModelPrices["custom"]["720p"])
}

func TestVideoFlatPricesAndModelOverrides(t *testing.T) {
	group := &Group{
		VideoPrice480P: new(.1), VideoPrice720P: new(.2), VideoPrice768P: new(.3),
		VideoPrice960P: new(.4), VideoPrice1080P: new(.5), VideoPrice1440P: new(0.0),
		VideoModelPrices: map[string]map[string]float64{
			VideoPriceFamilyGrokImagineVideo: {"768p": 0, "960p": .9},
		},
	}
	config := group.VideoPriceConfig()
	require.Equal(t, config, videoPriceConfigFromAPIKey(&APIKey{Group: group}))
	require.Nil(t, videoPriceConfigFromAPIKey(nil))
	require.Nil(t, videoPriceConfigFromAPIKey(&APIKey{}))
	billing := &BillingService{}
	for tier, flat := range map[string]float64{"480p": .1, "720p": .2, "768p": .3, "960p": .4, "1080p": .5, "1440p": 0, "unknown": .1} {
		require.Equal(t, flat, *group.GetVideoPrice(tier), tier)
		require.Equal(t, flat, billing.getVideoUnitPrice(VideoPriceFamilyGrokImagineVideo15, tier, config), tier)
	}
	for tier, price := range map[string]float64{"768p": 0, "960p": .9, "1080p": .5} {
		require.Equal(t, price, *group.GetVideoPriceForModel(VideoPriceFamilyGrokImagineVideo, tier), tier)
		require.Equal(t, price, billing.getVideoUnitPrice(VideoPriceFamilyGrokImagineVideo, tier, config), tier)
	}
	require.Nil(t, group.GetVideoPriceForModel(VideoPriceFamilyGrokImagineVideo, "2160p"))
}

func TestVideoModelPriceMissingTierFallsBackToFlatTierPrice(t *testing.T) {
	t.Parallel()
	flat720P := 0.7
	service := &BillingService{}

	result := service.CalculateVideoCost("grok-imagine-video", "720p", 1, 1, &VideoPriceConfig{
		Price720P: &flat720P,
		ModelPrices: map[string]map[string]float64{
			VideoPriceFamilyGrokImagineVideo: {VideoBillingResolution480P: 0.05},
		},
	}, 1)

	require.InDelta(t, flat720P, result.TotalCost, 1e-9)
}
