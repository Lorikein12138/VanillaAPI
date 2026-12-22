//go:build unit

package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveVideoPricingChannelLoadFailure(t *testing.T) {
	groupID := int64(12)
	group := &Group{ID: groupID, Platform: PlatformGrok}
	unavailable := errors.New("database unavailable")
	calls := 0
	failing := true
	repo := &mockChannelRepository{listAllFn: func(context.Context) ([]Channel, error) {
		calls++
		if failing {
			return nil, unavailable
		}
		return nil, nil
	}}
	channels := newTestChannelService(repo)
	resolver := NewModelPricingResolver(channels, &BillingService{})
	input := VideoPricingInput{Model: "grok-imagine-video", Resolution: "720p", DurationSeconds: 6, Count: 1, RateMultiplier: 1}
	selection, err := resolver.ResolveVideoPricing(t.Context(), input, &groupID, group)
	require.ErrorIs(t, err, unavailable)
	require.False(t, selection.Matched)
	selection, err = resolver.ResolveVideoPricing(t.Context(), input, &groupID, group)
	require.ErrorContains(t, err, "error backoff")
	require.False(t, selection.Matched)
	require.Equal(t, 1, calls)
	failing = false
	channels.clearCache()
	selection, err = resolver.ResolveVideoPricing(t.Context(), input, &groupID, group)
	require.NoError(t, err)
	require.True(t, selection.Matched)
	require.False(t, selection.HasRequestTiers)
	require.Equal(t, PricingSourceFallback, selection.Source)
	require.Equal(t, 2, calls)
}

func videoResolverCard(platform, model string, price float64, max *int) ChannelModelPricing {
	return ChannelModelPricing{Platform: platform, Models: []string{model}, BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: max, PerRequestPrice: &price}}}
}

func TestResolveVideoPricingCompositeGroupPlatform(t *testing.T) {
	group := &Group{ID: 12, Platform: PlatformComposite, ModelPricing: []ChannelModelPricing{
		videoResolverCard(PlatformOpenAI, "video", .25, nil),
		videoResolverCard(PlatformGrok, "video", .4, new(5)),
		videoResolverCard(PlatformComposite, "video", .5, nil),
		videoResolverCard(PlatformComposite, "common-*", .6, nil),
		videoResolverCard("", "legacy", .7, nil),
	}}
	group.ModelPricing[1].VideoRequestPriceTiers = append(group.ModelPricing[1].VideoRequestPriceTiers, VideoRequestPriceTier{PerRequestPrice: new(.9), MaxDurationSeconds: new(5)})
	resolver := NewModelPricingResolver(nil, &BillingService{})
	for range 2 {
		for _, tt := range []struct {
			platform, model, resolution string
			duration                    int
			price                       float64
			missing                     bool
		}{
			{PlatformOpenAI, "video", "720p", 5, .25, false},
			{PlatformGrok, "video", "720p", 5, .4, false},
			{PlatformGrok, "video", "480p", 5, .9, false},
			{PlatformGrok, "video", "720p", 6, 0, true},
			{PlatformGemini, "video", "720p", 6, .5, false},
			{PlatformGrok, "common-video", "720p", 6, .6, false},
			{PlatformGrok, "legacy", "720p", 6, .7, false},
		} {
			ctx := WithResolvedTargetPlatform(t.Context(), tt.platform)
			selection, err := resolver.ResolveVideoPricing(ctx, VideoPricingInput{Model: tt.model, Resolution: tt.resolution, DurationSeconds: tt.duration}, &group.ID, group)
			if tt.missing {
				require.ErrorIs(t, err, ErrVideoPriceNotFound)
				require.True(t, selection.HasRequestTiers)
				continue
			}
			require.NoError(t, err)
			require.True(t, selection.Matched)
			require.Equal(t, tt.price, selection.UnitPrice)
		}
		slices.Reverse(group.ModelPricing)
	}
}

func TestResolveVideoPricingChannelPlatformAliasAndMissing(t *testing.T) {
	group := &Group{ID: 31, Platform: PlatformComposite}
	channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{group.ID}, ModelPricing: []ChannelModelPricing{
		videoResolverCard(PlatformOpenAI, "video", .2, nil),
		videoResolverCard(PlatformGrok, "video", .4, nil),
		videoResolverCard(PlatformGrok, "video:fast", .5, new(5)),
		videoResolverCard(PlatformGrok, "clip-*", .6, nil),
	}}
	resolver := NewModelPricingResolver(newTestChannelService(makeStandardRepo(channel, map[int64]string{group.ID: PlatformComposite})), &BillingService{})
	for _, tt := range []struct {
		platform, model string
		duration        int
		price           float64
		missing         bool
	}{
		{PlatformOpenAI, "video", 6, .2, false},
		{PlatformGrok, "video:other", 6, .4, false},
		{PlatformGrok, "video:fast", 5, .5, false},
		{PlatformGrok, "video:fast", 6, 0, true},
		{PlatformGrok, "clip-one", 6, .6, false},
	} {
		ctx := WithResolvedTargetPlatform(t.Context(), tt.platform)
		selection, err := resolver.ResolveVideoPricing(ctx, VideoPricingInput{Model: tt.model, Resolution: "720p", DurationSeconds: tt.duration}, &group.ID, group)
		if tt.missing {
			require.ErrorIs(t, err, ErrVideoPriceNotFound)
			require.True(t, selection.HasRequestTiers)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, PricingSourceChannel, selection.Source)
		require.True(t, selection.Matched)
		require.Equal(t, tt.price, selection.UnitPrice)
	}
	// Exact tag and stripped-name group cards are both legal configurations.
	group.ModelPricing = []ChannelModelPricing{videoResolverCard(PlatformGrok, "video:fast", .8, new(5)), videoResolverCard(PlatformGrok, "video", .9, nil)}
	resolver = NewModelPricingResolver(nil, &BillingService{})
	ctx := WithResolvedTargetPlatform(t.Context(), PlatformGrok)
	input := VideoPricingInput{Model: "video:fast", Resolution: "720p", DurationSeconds: 6}
	selection, err := resolver.ResolveVideoPricing(ctx, input, &group.ID, group)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	require.True(t, selection.HasRequestTiers)
	input.Model = "video:other"
	selection, err = resolver.ResolveVideoPricing(ctx, input, &group.ID, group)
	require.NoError(t, err)
	require.Equal(t, .9, selection.UnitPrice)
}
