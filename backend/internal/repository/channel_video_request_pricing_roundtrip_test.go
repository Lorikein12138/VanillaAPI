//go:build (unit && postgres) || integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func exerciseChannelVideoRequestPricingRoundTrip(t *testing.T, repo *channelRepository) {
	ctx := t.Context()
	zero, amount, max := 0.0, .4, 5
	userTiers := []service.VideoRequestPriceTier{
		{Resolution: "720p", MaxDurationSeconds: &max, PerRequestPrice: &zero},
		{Resolution: "704p", MaxDurationSeconds: &max, PerRequestPrice: &amount},
		{Resolution: "704p", MinDurationSeconds: max, PerRequestPrice: &amount},
		{Resolution: "1536p", MaxDurationSeconds: &max, PerRequestPrice: &amount},
	}
	accountTiers := []service.VideoRequestPriceTier{
		{Resolution: "", PerRequestPrice: &amount},
		{Resolution: "672p", PerRequestPrice: &amount},
		{Resolution: "928p", PerRequestPrice: &amount},
	}
	secondIntervals := []service.PricingInterval{
		{TierLabel: "672p", PerRequestPrice: &amount},
		{TierLabel: "704p", PerRequestPrice: &amount},
		{TierLabel: "928p", PerRequestPrice: &amount},
		{TierLabel: "1536p", PerRequestPrice: &amount},
	}
	channel := &service.Channel{
		Name: t.Name(), Status: service.StatusActive, BillingModelSource: service.BillingModelSourceRequested,
		ModelPricing:             []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"example-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: userTiers, Intervals: secondIntervals}},
		AccountStatsPricingRules: []service.AccountStatsPricingRule{{Name: "cost", GroupIDs: []int64{}, AccountIDs: []int64{}, Pricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"example-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: accountTiers}}}},
	}
	require.NoError(t, repo.Create(ctx, channel))
	t.Cleanup(func() { require.NoError(t, repo.Delete(context.Background(), channel.ID)) })
	assertStored := func(expectedUser, expectedAccount []service.VideoRequestPriceTier) *service.Channel {
		t.Helper()
		loaded, err := repo.GetByID(ctx, channel.ID)
		require.NoError(t, err)
		require.Equal(t, expectedUser, loaded.ModelPricing[0].VideoRequestPriceTiers)
		require.Len(t, loaded.ModelPricing[0].Intervals, len(secondIntervals))
		for i, want := range secondIntervals {
			require.Equal(t, want.TierLabel, loaded.ModelPricing[0].Intervals[i].TierLabel)
			require.Equal(t, want.PerRequestPrice, loaded.ModelPricing[0].Intervals[i].PerRequestPrice)
		}
		require.Equal(t, expectedAccount, loaded.AccountStatsPricingRules[0].Pricing[0].VideoRequestPriceTiers)
		batch, err := repo.batchLoadModelPricing(ctx, []int64{channel.ID})
		require.NoError(t, err)
		require.Equal(t, expectedUser, batch[channel.ID][0].VideoRequestPriceTiers)
		rules, err := repo.batchLoadAccountStatsPricingRules(ctx, []int64{channel.ID})
		require.NoError(t, err)
		require.Equal(t, expectedAccount, rules[channel.ID][0].Pricing[0].VideoRequestPriceTiers)
		return loaded
	}
	loaded := assertStored(userTiers, accountTiers)
	loaded.ModelPricing[0].VideoRequestPriceTiers = nil
	require.NoError(t, repo.UpdateModelPricing(ctx, &loaded.ModelPricing[0]))
	loaded = assertStored([]service.VideoRequestPriceTier{}, accountTiers)
	loaded.ModelPricing[0].VideoRequestPriceTiers = accountTiers
	loaded.AccountStatsPricingRules[0].Pricing[0].VideoRequestPriceTiers = nil
	require.NoError(t, repo.Update(ctx, loaded))
	assertStored(accountTiers, []service.VideoRequestPriceTier{})
}

func exerciseGroupVideoRequestPricingRoundTrip(t *testing.T, repo *groupRepository) {
	ctx := t.Context()
	zero, max := 0.0, 5
	tiers := []service.VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: &max, PerRequestPrice: &zero}, {Resolution: "1536p", MaxDurationSeconds: &max, PerRequestPrice: &zero}}
	group := &service.Group{Name: t.Name(), Platform: service.PlatformOpenAI, RateMultiplier: 1, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, ModelPricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"example-video"}, BillingMode: service.BillingModeVideo, VideoRequestPriceTiers: tiers}}}
	require.NoError(t, repo.Create(ctx, group))
	t.Cleanup(func() { require.NoError(t, repo.Delete(context.Background(), group.ID)) })
	loaded, err := repo.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, tiers, loaded.ModelPricing[0].VideoRequestPriceTiers)
	loaded.ModelPricing[0].VideoRequestPriceTiers = nil
	require.NoError(t, repo.Update(ctx, loaded))
	loaded, err = repo.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Empty(t, loaded.ModelPricing[0].VideoRequestPriceTiers)
	patched, err := repo.UpdateGroupNarrow(ctx, group.ID, "model-pricing", func(current *service.Group) error {
		current.ModelPricing[0].VideoRequestPriceTiers = tiers
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, tiers, patched.ModelPricing[0].VideoRequestPriceTiers)
	loaded, err = repo.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, tiers, loaded.ModelPricing[0].VideoRequestPriceTiers)
}
