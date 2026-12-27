//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchReceiptIsNotASampledUsageTask(t *testing.T) {
	e := &WorkbenchExecution{WorkbenchJob: WorkbenchJob{ID: "job", Kind: "text", Status: "running"}, Protocol: "responses", LeaseID: "lease"}
	ctx, collector := workbenchCapture(context.Background(), e)
	called, abandoned := 0, 0
	f := func(ctx context.Context) {
		called++
		delivery := workbenchDeliveryFrom(ctx, "job")
		require.NotNil(t, delivery)
		require.Equal(t, "answer", delivery.Outcome.Text)
		require.Equal(t, "lease", delivery.LeaseID)
		require.Nil(t, workbenchDeliveryFrom(ctx, "another"))
		delivery.confirmed = true
	}
	abandon := func() { abandoned++ }
	require.False(t, CaptureWorkbenchUsage(context.Background(), f, abandon))
	require.True(t, CaptureWorkbenchUsage(ctx, f, abandon))
	require.Zero(t, called)
	out := collector.settle(ctx, WorkbenchOutcome{Status: "succeeded", Text: "answer"})
	collector.release()
	require.True(t, out.saved)
	require.Equal(t, 1, called)
	require.Zero(t, abandoned)
	ctx, collector = workbenchCapture(context.Background(), e)
	require.True(t, CaptureWorkbenchUsage(ctx, f, abandon))
	collector.release()
	require.Equal(t, 1, abandoned)
	e.Protocol = "ark_video"
	_, collector = workbenchCapture(context.Background(), e)
	require.Nil(t, collector)
}

func TestWorkbenchTTSChannelUnitOverridesGroupPrice(t *testing.T) {
	g := wbGroup("audio", PlatformGrok)
	g.AudioTTSPricePerMillionChars = wbPrice(45)
	resolver := newInflightEstimateGateway(t, nil).resolver
	resolved := &ResolvedPricing{Mode: BillingModePerRequest, Source: PricingSourceChannel, DefaultPerRequestPrice: 4}
	unit := workbenchTTSUnit(resolver, resolved, g)
	require.NotNil(t, unit)
	require.Equal(t, 4., *unit)
	require.Equal(t, 45., *workbenchTTSUnit(resolver, nil, g))
}
