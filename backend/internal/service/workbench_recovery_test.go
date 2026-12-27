//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchNativeVideoUsesDurableTaskEvenWithoutTiers(t *testing.T) {
	gid := int64(17)
	g := wbGroup("video", PlatformGrok)
	g.ID = gid
	g.ModelPricing = []ChannelModelPricing{{Platform: PlatformGrok, Models: []string{"v"}, BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(.25)}}
	key := &APIKey{Group: g, GroupID: &gid, UserID: 1, User: &User{ID: 1}}
	a := wbAccount(PlatformGrok)
	svc := &OpenAIGatewayService{billingService: &BillingService{}}
	quote := func() *VideoQuote {
		q, err := svc.resolveVideoQuote(t.Context(), key, &a, GrokMediaEndpointVideosGenerations, "v", "v", "v", "application/json", []byte(`{"duration":5,"resolution":"720p","model":"v"}`))
		require.NoError(t, err)
		return q
	}
	require.Nil(t, quote(), "regular gateway remains unchanged")
	key.WorkbenchJobID = "job"
	require.NotNil(t, quote())
}

func TestWorkbenchPollCompletedEnvelopeAndRetryArtifact(t *testing.T) {
	e := &WorkbenchExecution{Protocol: "compatible_video", WorkbenchJob: WorkbenchJob{Kind: "video", Status: "running"}}
	get := func(raw string, f *workbenchMediaFetcher) WorkbenchOutcome {
		return workbenchResult(context.Background(), f, e, http.StatusOK, "application/json", []byte(raw))
	}
	out := get(`{"task_no":"public-task","status":"succeeded"}`, nil)
	require.Equal(t, "processing", out.Status)
	require.Equal(t, "public-task", out.UpstreamID)
	e.Status, e.UpstreamID, e.PollCount, e.Protocol = "processing", "public-task", 45, "grok_video"
	fetch := &workbenchMediaFetcher{content: func(context.Context, string) ([]byte, error) { return nil, ErrWorkbenchUnavailable }}
	const raw = `{"status":"done","video":{"url":"/v1/videos/public-task/content"}}`
	out = get(raw, fetch)
	require.Equal(t, "processing", out.Status, "a long render has its own transfer retry budget")
	require.Equal(t, e.UpstreamID, out.UpstreamID)
	require.Equal(t, "failed", get(`{"status":"failed"}`, fetch).Status)
}

func TestWorkbenchVoiceRequiresConfiguredSpeechEndpoint(t *testing.T) {
	g := wbGroup("audio", PlatformGrok)
	g.AudioTTSPricePerMillionChars = wbPrice(25)
	a := wbAccount(PlatformGrok)
	a.Credentials["model_mapping"] = map[string]any{"alias": "other", "voice": "tts"}
	m := PlazaModel{Platform: g.Platform, Name: "alias", Pricing: &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(3)}}
	require.Empty(t, workbenchOptions(context.Background(), g, m, "alias", []Account{a}, 1, time.Now()))
	m.Name = "voice"
	ops := workbenchOptions(context.Background(), g, m, "voice", []Account{a}, 1, time.Now())
	require.Len(t, ops, 1)
	require.Equal(t, "tts", ops[0].Operation)
	require.Equal(t, "voice", ops[0].Model)
}
