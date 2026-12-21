package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNarrowGroupSettingsMergeAndValidate(t *testing.T) {
	g := &Group{Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeSubscription, RateMultiplier: 9, PeakRateEnabled: true, PeakStart: "09:00", PeakEnd: "18:00", PeakRateMultiplier: 2, ImagePrice8K: new(8.0), BatchImageHoldMultiplier: 2, BatchImageDiscountMultiplier: 1, AllowImageGeneration: true}
	require.Error(t, (GroupPeakPricing{PeakEnd: new("08:00")}).apply(g))
	g.PeakEnd = "18:00"
	require.NoError(t, (GroupPeakPricing{PeakRateMultiplier: new(3.0)}).apply(g))
	require.Equal(t, 3.0, g.PeakRateMultiplier)
	require.Equal(t, "09:00", g.PeakStart)
	require.NoError(t, (GroupMediaPricing{ImagePrice8K: new(-1.0), VideoPrice1080P: new(0.0)}).apply(g))
	require.Nil(t, g.ImagePrice8K)
	require.NotNil(t, g.VideoPrice1080P)
	require.Zero(t, *g.VideoPrice1080P)
	require.Error(t, (GroupMediaPricing{BatchImageDiscountMultiplier: new(10.0)}).apply(g))
	require.NoError(t, (GroupPresentation{DisplayCategory: new("custom:Example"), ModelPlazaOriginalPriceSource: new("catalog")}).apply(g))
	require.Equal(t, "catalog", g.ModelPlazaOriginalPriceSource)
	require.Error(t, (GroupPresentation{ModelPlazaOriginalPriceSource: new("invalid")}).apply(g))
	require.Equal(t, 9.0, g.RateMultiplier)
}
