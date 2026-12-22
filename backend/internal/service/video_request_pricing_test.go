package service

import (
	"encoding/json"
	"math"
	"net/http"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func videoTierPtr[T any](v T) *T { return &v }

func TestVideoRequestPriceTierValidation(t *testing.T) {
	for _, test := range []struct {
		name, rule string
		mode       BillingMode
	}{
		{"missing price", `{"resolution":"720p"}`, BillingModeVideo},
		{"invalid resolution", `{"resolution":"1080i","per_request_price":1}`, BillingModeVideo},
		{"negative price", `{"per_request_price":-1}`, BillingModeVideo},
		{"negative minimum", `{"min_duration_seconds":-1,"per_request_price":1}`, BillingModeVideo},
		{"empty interval", `{"min_duration_seconds":3,"max_duration_seconds":3,"per_request_price":1}`, BillingModeVideo},
		{"wrong mode", `{"per_request_price":1}`, BillingModeToken},
		{"overlap aliases", `{"resolution":"hd","max_duration_seconds":5,"per_request_price":1},{"resolution":"720p","min_duration_seconds":4,"per_request_price":1}`, BillingModeVideo},
	} {
		t.Run(test.name, func(t *testing.T) {
			var p ChannelModelPricing
			require.NoError(t, json.Unmarshal([]byte(`{"models":["grok-imagine-video"],"per_request_price":0,"video_request_price_tiers":[`+test.rule+`]}`), &p))
			p.BillingMode = test.mode
			err := validatePricingEntries([]ChannelModelPricing{p})
			require.Error(t, err)
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		})
	}
}

func TestVideoRequestPriceTierMatching(t *testing.T) {
	var p ChannelModelPricing
	require.NoError(t, json.Unmarshal([]byte(`{"models":["video"],"billing_mode":"video","video_request_price_tiers":[{"resolution":"HD","min_duration_seconds":5,"max_duration_seconds":10,"per_request_price":0.4},{"resolution":"","max_duration_seconds":10,"per_request_price":0.5},{"resolution":"720","max_duration_seconds":5,"per_request_price":0.25},{"resolution":"720p","min_duration_seconds":10,"per_request_price":0}]}`), &p))
	require.NoError(t, validatePricingEntries([]ChannelModelPricing{p}))
	entries := []ChannelModelPricing{p}
	require.NoError(t, validatePricingEntries(entries))
	require.Equal(t, "", entries[0].VideoRequestPriceTiers[0].Resolution)
	require.Equal(t, "720p", entries[0].VideoRequestPriceTiers[1].Resolution)
	require.Equal(t, 5, *entries[0].VideoRequestPriceTiers[1].MaxDurationSeconds)
	require.Equal(t, 5, entries[0].VideoRequestPriceTiers[2].MinDurationSeconds)
	for _, v := range []struct {
		res      string
		duration int
		price    float64
		matched  bool
	}{
		{"720p", 5, .25, true}, {"hd", 6, .4, true}, {"480p", 6, .5, true}, {"720p", 11, 0, true}, {"480p", 11, 0, false}, {"unknown", 5, 0, false}, {"720p", 0, 0, false},
	} {
		s := SelectVideoCardPricing(&p, VideoPricingInput{Resolution: v.res, DurationSeconds: v.duration}, PricingSourceGroup)
		require.Equal(t, v.matched, s.Matched)
		require.Equal(t, v.price, s.UnitPrice)
	}
	for _, invalid := range []float64{math.NaN(), math.Inf(1)} {
		p.VideoRequestPriceTiers[0].PerRequestPrice = &invalid
		require.Error(t, validatePricingEntries([]ChannelModelPricing{p}))
	}
}

func TestVideoPricingPrecedence(t *testing.T) {
	request := VideoPricingInput{Model: "video", Resolution: "720p", DurationSeconds: 5, Count: 2, RateMultiplier: 1.5}
	groupCard := ChannelModelPricing{Models: []string{"video"}, BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: videoTierPtr(5), PerRequestPrice: videoTierPtr(.25)}}}
	channelCard := ChannelModelPricing{BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{PerRequestPrice: videoTierPtr(.4)}}, PerRequestPrice: videoTierPtr(.7)}
	group := &Group{ModelPricing: []ChannelModelPricing{groupCard}, VideoPrice720P: videoTierPtr(.5)}
	s := &BillingService{}
	selection, err := s.selectVideoPricing(t.Context(), request, group, &channelCard)
	require.NoError(t, err)
	require.Equal(t, PricingSourceGroup, selection.Source)
	require.Equal(t, VideoPricingUnitPerRequest, selection.Unit)
	cost, err := CalculateVideoPricing(request, selection)
	require.NoError(t, err)
	require.Equal(t, .5, cost.TotalCost)
	require.Equal(t, .75, cost.ActualCost)
	request.DurationSeconds = 6
	selection, err = s.selectVideoPricing(t.Context(), request, group, &channelCard)
	require.NoError(t, err)
	require.True(t, selection.HasRequestTiers)
	require.Equal(t, VideoPricingUnitPerSecond, selection.Unit)
	require.Equal(t, .5, selection.UnitPrice)
	group.ModelPricing[0].PerRequestPrice = videoTierPtr(.8)
	selection, err = s.selectVideoPricing(t.Context(), request, group, &channelCard)
	require.NoError(t, err)
	require.Equal(t, .8, selection.UnitPrice)
	group.ModelPricing[0].PerRequestPrice = nil
	group.VideoModelPrices = map[string]map[string]float64{"video": {"720p": 0}}
	selection, err = s.selectVideoPricing(t.Context(), request, group, &channelCard)
	require.NoError(t, err)
	require.True(t, selection.Matched)
	require.Equal(t, 0., selection.UnitPrice)
	require.Equal(t, VideoPricingUnitPerSecond, selection.Unit)
	group.VideoModelPrices = nil
	group.VideoPrice720P = nil
	selection, err = s.selectVideoPricing(t.Context(), request, group, &channelCard)
	require.NoError(t, err)
	require.Equal(t, .4, selection.UnitPrice)
	_, err = s.selectVideoPricing(t.Context(), request, group, nil)
	require.ErrorIs(t, err, ErrVideoPriceNotFound)
	for _, mode := range []BillingMode{BillingModePerRequest, BillingModeImage, BillingModeVideo} {
		channelCard.BillingMode = mode
		channelCard.VideoRequestPriceTiers = nil
		selection, err = s.selectVideoPricing(t.Context(), request, nil, &channelCard)
		require.NoError(t, err)
		cost, err = CalculateVideoPricing(request, selection)
		require.NoError(t, err)
		if mode == BillingModeVideo {
			require.InDelta(t, 8.4, cost.TotalCost, 1e-9)
		} else {
			require.InDelta(t, 1.4, cost.TotalCost, 1e-9)
		}
	}
	selection, err = s.selectVideoPricing(t.Context(), request, nil, nil)
	require.NoError(t, err)
	require.Equal(t, PricingSourceFallback, selection.Source)
	require.False(t, selection.HasRequestTiers)
}

func TestVideoRequestPriceTierClone(t *testing.T) {
	p := ChannelModelPricing{BillingMode: BillingModeVideo, Models: []string{"video"}, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: videoTierPtr(5), PerRequestPrice: videoTierPtr(0.)}}}
	duplicate := cloneGroupForDuplicate(&Group{ModelPricing: []ChannelModelPricing{p}}, "")
	require.Len(t, duplicate.ModelPricing, 1)
	*duplicate.ModelPricing[0].VideoRequestPriceTiers[0].PerRequestPrice = 1
	*duplicate.ModelPricing[0].VideoRequestPriceTiers[0].MaxDurationSeconds = 10
	require.Equal(t, 0., *p.VideoRequestPriceTiers[0].PerRequestPrice)
	require.Equal(t, 5, *p.VideoRequestPriceTiers[0].MaxDurationSeconds)
}
