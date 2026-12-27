//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchVideoSpecsFollowActualTierBoundaries(t *testing.T) {
	end, last := 5, 9
	p := &ChannelModelPricing{BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{
		{Resolution: "720p", MaxDurationSeconds: &end, PerRequestPrice: wbPrice(3)},
		{Resolution: "720p", MinDurationSeconds: 6, MaxDurationSeconds: &last, PerRequestPrice: wbPrice(4)},
		{Resolution: "1080p", MinDurationSeconds: 8, MaxDurationSeconds: &last, PerRequestPrice: wbPrice(6)},
	}}
	o := wbOption("compatible_video", "video", p)
	require.True(t, o.setDisplayPrice())
	require.Equal(t, []WorkbenchVideoSpec{
		{Resolution: "720p", MinSeconds: 1, MaxSeconds: 5, Unit: "request", UnitPrice: 4.5},
		{Resolution: "720p", MinSeconds: 7, MaxSeconds: 9, Unit: "request", UnitPrice: 6},
		{Resolution: "1080p", MinSeconds: 9, MaxSeconds: 9, Unit: "request", UnitPrice: 9},
	}, o.VideoSpecs)
	for _, n := range []float64{6, 10} {
		_, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: map[string]any{"duration": n}})
		require.ErrorIs(t, err, ErrWorkbenchInvalid)
	}
	p.PerRequestPrice = wbPrice(.25)
	o = wbOption("compatible_video", "video", p)
	require.Equal(t, WorkbenchVideoSpec{Resolution: "720p", MinSeconds: 6, MaxSeconds: 6, Unit: "second", UnitPrice: .375}, o.VideoSpecs[1])
	for _, spec := range o.VideoSpecs {
		for n := spec.MinSeconds; n <= spec.MaxSeconds; n++ {
			in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: map[string]any{"duration": float64(n), "resolution": spec.Resolution}})
			require.NoError(t, err)
			quote, err := o.quote([]byte("fixture"), 19, 100, in, time.Now())
			require.NoError(t, err)
			want := spec.UnitPrice
			if spec.Unit == "second" {
				want *= float64(n)
			}
			require.InDelta(t, want, quote.EstimatedCost, 1e-9)
		}
	}
}

func TestWorkbenchArkSecondsAndNativeSizeAdmission(t *testing.T) {
	p := &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(.1), VideoRequestPriceTiers: []VideoRequestPriceTier{
		{Resolution: "2160p", PerRequestPrice: wbPrice(1)},
	}}
	o := wbOption("ark_video", "video", p)
	require.True(t, o.setDisplayPrice())
	require.Equal(t, []string{"720p"}, o.Fields[1].Options)
	req, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test"})
	require.NoError(t, err)
	q, err := o.quote([]byte("fixture"), 19, 100, req, time.Now())
	require.NoError(t, err)
	require.InDelta(t, .75, q.EstimatedCost, 1e-8)
	require.InDelta(t, 2.25, q.ReservationCost, 1e-8)
	// Do not change admission for ordinary API calls.
	require.Empty(t, videoOutputBounds(SeedanceEndpointCreate))
}

func TestWorkbenchCatalogShowsDistinctUserRates(t *testing.T) {
	o := wbOption("responses", "text", &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: wbPrice(0), OutputPrice: wbPrice(.000003)})
	require.True(t, o.setDisplayPrice())
	require.NotNil(t, o.InputUnitPrice)
	require.Zero(t, *o.InputUnitPrice)
	require.InDelta(t, 4.5, *o.OutputUnitPrice, 1e-8)
	o = wbOption("ark_audio", "audio", &ChannelModelPricing{BillingMode: BillingModeAudio, AudioSecondPrice: wbPrice(.05), AudioReferenceVideoSecondPrice: wbPrice(.15)})
	require.True(t, o.setDisplayPrice())
	require.InDelta(t, .075, *o.UnitPrice, 1e-8)
	require.InDelta(t, .225, *o.ReferenceVideoUnitPrice, 1e-8)
}
