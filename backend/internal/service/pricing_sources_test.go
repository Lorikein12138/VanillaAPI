//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPricingUsesOnlyConfiguredCatalogAndOfficialFallbacks(t *testing.T) {
	pricing := NewPricingService(&config.Config{}, nil)
	data, _, err := pricing.buildPricingData([]byte(`{"glm-5.3-flash":{"input_cost_per_token":7e-6,"output_cost_per_token":9e-6}}`))
	require.NoError(t, err)
	require.NotContains(t, data, "glm-5.3-flashx")
	pricing.pricingData = data
	billing := NewBillingService(&config.Config{}, pricing)
	got, err := billing.GetModelPricing("glm-5.3-flash")
	require.NoError(t, err)
	require.Equal(t, 7e-6, got.InputPricePerToken)
	require.Equal(t, 9e-6, got.OutputPricePerToken)
	got, err = billing.GetModelPricing("glm-5.3-flashx")
	require.NoError(t, err)
	require.Equal(t, 0.37e-6, got.InputPricePerToken)
	require.Equal(t, 1.25e-6, got.OutputPricePerToken)
	_, err = billing.GetModelPricing("unlisted-preview-model")
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
}

func TestExplicitPricingSurvivesCatalogRemoval(t *testing.T) {
	pricing := NewPricingService(&config.Config{}, nil)
	channelPrices := []ChannelModelPricing{{
		Platform: "z_ai", Models: []string{"glm-5.3-flash"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(7e-6),
	}}
	channelBefore := channelPrices[0].Clone()
	billing, resolver := newTokenCostTestEnv(t, "z_ai", channelPrices, pricing)
	group := enabledGroup("z_ai")
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash", GroupID: &group.ID, Group: group})
	require.Equal(t, PricingSourceChannel, resolved.Source)
	cost, err := billing.CalculateCostUnified(billing.tokenCostInput(TokenCostRequest{
		Ctx: context.Background(), Model: "glm-5.3-flash", Group: group,
		Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
	}, resolved))
	require.NoError(t, err)
	require.InDelta(t, 1000*3e-6, cost.ActualCost, 1e-12)
	require.Equal(t, channelBefore, channelPrices[0], "pricing and billing never mutate channel configuration")

	groupCard := ChannelModelPricing{Models: []string{"glm-5.3-flash"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(5e-6), OutputPrice: testPtrFloat64(11e-6)}
	groupCardGroup := &Group{ID: 100, Platform: "z_ai", LongContextPricingEnabled: true, ModelPricing: []ChannelModelPricing{groupCard}}
	groupBefore := groupCardGroup.ModelPricing[0].Clone()
	groupResolved := resolver.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash", GroupID: &groupCardGroup.ID, Group: groupCardGroup})
	require.Equal(t, PricingSourceGroup, groupResolved.Source)
	groupCost, err := billing.CalculateCostUnified(billing.tokenCostInput(TokenCostRequest{
		Ctx: context.Background(), Model: "glm-5.3-flash", Group: groupCardGroup,
		Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
	}, groupResolved))
	require.NoError(t, err)
	require.InDelta(t, 1000*5e-6, groupCost.ActualCost, 1e-12)
	require.Equal(t, groupBefore, groupCardGroup.ModelPricing[0], "pricing and billing never mutate group configuration")
}

func TestExplicitOverrideAndZeroChannelPrices(t *testing.T) {
	const model = "glm-5.3-flash"
	pricing := newPricingServiceWithOverride(t, `{"glm-5.3-flash":{"input_cost_per_token":0.000003,"output_cost_per_token":0.000008,"cache_read_input_token_cost":0.0000002}}`)
	data, _, err := pricing.buildPricingData([]byte(hotReloadCatalogJSON))
	require.NoError(t, err)
	pricing.pricingData = data
	billing, resolver := newTokenCostTestEnv(t, "z_ai", []ChannelModelPricing{{Platform: "z_ai", Models: []string{model}, BillingMode: BillingModeToken, InputPrice: new(0.0), OutputPrice: new(0.0)}}, pricing)
	base, err := billing.GetModelPricing(model)
	require.NoError(t, err)
	require.Equal(t, 3e-6, base.InputPricePerToken)
	require.Equal(t, 8e-6, base.OutputPricePerToken)
	require.Equal(t, 2e-7, base.CacheReadPricePerToken)
	group := enabledGroup("z_ai")
	resolved := resolver.Resolve(t.Context(), PricingInput{Model: model, GroupID: &group.ID, Group: group})
	require.Equal(t, PricingSourceChannel, resolved.Source)
	cost, err := billing.CalculateTokenCostForRequest(TokenCostRequest{Ctx: t.Context(), Model: model, Group: group, Tokens: UsageTokens{InputTokens: 1000, OutputTokens: 500}, RateMultiplier: 1, Resolver: resolver, Resolved: resolved})
	require.NoError(t, err)
	require.Zero(t, cost.ActualCost)
}
