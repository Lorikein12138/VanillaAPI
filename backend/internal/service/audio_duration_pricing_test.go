//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAudioDurationPricing(t *testing.T) {
	p := ChannelModelPricing{BillingMode: BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}
	require.NoError(t, validatePricingBillingMode([]ChannelModelPricing{p}))
	require.Error(t, validatePricingBillingMode([]ChannelModelPricing{{BillingMode: BillingModeAudio}}))
	resolver := &ModelPricingResolver{}
	for _, tc := range []struct {
		ref   bool
		total float64
	}{{false, 0.39375}, {true, 1.18125}} {
		resolved := resolver.resolveConfiguredPricing(&p, "audio-alias", PricingSourceChannel, time.Time{})
		cost, err := (&BillingService{}).CalculateCostUnified(CostInput{Ctx: context.Background(), Resolver: resolver, Resolved: resolved, AudioDurationMS: 10500, AudioReferenceVideo: tc.ref, RateMultiplier: 1.2})
		require.NoError(t, err)
		require.InDelta(t, tc.total, cost.TotalCost, 1e-10)
		require.InDelta(t, tc.total*1.2, cost.ActualCost, 1e-10)
	}
}

func TestAudioDurationPricingNativeProtocol(t *testing.T) {
	groupID := int64(123)
	p := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"ep-seedance"}, BillingMode: BillingModeAudio, AudioSecondPrice: new(0.0375), AudioReferenceVideoSecondPrice: new(0.1125)}
	cs := newChannelServiceWithPricings(groupID, []ChannelModelPricing{p})
	bs := newTestBillingServiceForResolver()
	for _, tc := range []struct {
		reference string
		want      float64
	}{
		{"", 0.0375},
		{",{\"type\":\"video_url\",\"role\":\"reference_video\",\"video_url\":{\"url\":\"https://example.com/ref.mp4\"}}", 0.1125},
	} {
		body := []byte(`{"model":"video","content":[{"type":"text","text":"music"}` + tc.reference + `]}`)
		upstream := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"id":"audio-1","content":{"audios":[{"url":"https://example.com/generated.wav"}]},"usage":{"duration_ms":10500,"final_duration_ms":90000}}`)}
		svc := &OpenAIGatewayService{httpUpstream: upstream, channelService: cs, resolver: NewModelPricingResolver(cs, bs)}
		c, w := grokMediaContentTestContext(http.MethodPost, "/api/v3/contents/generations", nil)
		c.Set("api_key", &APIKey{GroupID: &groupID, Group: pricingPreflightGroup(groupID)})
		result, err := svc.ForwardSeedance(context.Background(), c, seedanceTestAccount(), SeedanceEndpointAudio, "", body)
		require.NoError(t, err)
		require.Empty(t, w.Body.String(), "the handler must settle before writing")
		svc.WriteSeedanceResponse(c, result)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "/api/v3/contents/generations", upstream.request.URL.Path)
		require.Equal(t, int64(10500), result.AudioDurationMS)
		require.Equal(t, tc.reference != "", result.AudioReferenceVideo)
		require.InDelta(t, tc.want, *result.AudioQuotedUnitPrice, 1e-12)
	}
}

func TestAudioDurationPricingRejectsInvalidOutputDuration(t *testing.T) {
	for _, body := range []string{
		`{"usage":{"final_duration_ms":1000}}`,
		`{"usage":{"duration_ms":"1000"}}`,
		`{"usage":{"duration_ms":0}}`,
		`{"usage":{"duration_ms":1.5}}`,
		`{"usage":{"duration_ms":2160001}}`,
		`{"usage":{"duration_ms":1000},"error":{"code":"failed"}}`,
	} {
		require.Zero(t, seedanceAudioDuration([]byte(body)), body)
	}
}

func TestAudioDurationPricingTaskHoldRelease(t *testing.T) {
	cache := newMemInflightCache(10)
	svc := newInflightSvc(t, cache, 60)
	ctx := context.Background()
	reservation, err := svc.ReserveInflight(ctx, &User{ID: 1}, nil, nil, 2)
	require.NoError(t, err)
	snapshot := reservation.SnapshotForTask()
	require.NotNil(t, snapshot)
	reservation.DetachForTask()
	reservation.HandlerDone()
	require.Equal(t, 1, cache.count(), "accepted async task holds funds after handler exits")
	svc.ReleaseTaskInflightReservation(ctx, snapshot)
	svc.ReleaseTaskInflightReservation(ctx, snapshot)
	require.Zero(t, cache.count())
	require.InDelta(t, 10, cache.balance, 1e-12, "failed task has no deduction")
	second, err := svc.ReserveInflight(ctx, &User{ID: 1}, nil, nil, 2)
	require.NoError(t, err)
	require.NotNil(t, second.SnapshotForTask())
	second.HandlerDone()
	require.Zero(t, cache.count(), "failed pending snapshot persistence releases handler hold")
}

func TestAudioDurationPricingFixedHoldRenewal(t *testing.T) {
	cache := newMemInflightCache(10)
	svc := newInflightSvc(t, cache, 1)
	reservation, err := svc.ReserveFixedCharge(context.Background(), &User{ID: 1}, nil, nil, nil, 2)
	require.NoError(t, err)
	require.NotNil(t, reservation)
	reservation.StartAudioFixedRenewal()
	defer reservation.HandlerDone()
	require.Eventually(t, func() bool { return cache.renews.Load() > 0 }, time.Second, 10*time.Millisecond)
	require.Equal(t, 1, cache.count())
	reservation.HandlerDone()
	require.Zero(t, cache.count())
}
