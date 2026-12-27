//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func wbAccount(platform string) Account {
	return Account{ID: 1, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": "https://example.invalid", "api_key": "must-not-leak", "model_mapping": map[string]any{"alias": "vendor-model"}},
		Extra:       map[string]any{}}
}

func wbGroup(kind, platform string) *Group {
	return &Group{ID: 13, Name: "Group", Status: StatusActive, SubscriptionType: SubscriptionTypeStandard, Platform: platform, RateMultiplier: 1, ModelType: kind, AllowImageGeneration: true}
}

func wbPrice(v float64) *float64 { return &v }

func TestWorkbenchRoutesUseConfiguredAccountCapabilities(t *testing.T) {
	ctx := context.Background()
	g := wbGroup("video", PlatformOpenAI)
	a := wbAccount(g.Platform)
	card := &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(0.15)}
	m := PlazaModel{Platform: g.Platform, Name: "alias", Pricing: card}
	check := func(want string) {
		t.Helper()
		route := workbenchProtocol(ctx, g, m, "alias", []Account{a})
		require.Equal(t, want, route)
	}
	check("")
	a.Credentials["openai_capabilities"] = []any{"seedance"}
	check("ark_video")
	a.Extra[OpenAIVideoGenerationsEnabledKey] = true
	check("compatible_video")
	a.Schedulable = false
	check("")
	a.Schedulable = true
	a.Platform = PlatformGrok
	check("")
	g.Platform = PlatformGrok
	m.Platform = PlatformGrok
	check("compatible_video")
	a.Extra[OpenAIVideoGenerationsEnabledKey] = false
	check("grok_video")
	g.AllowImageGeneration = false
	check("")
	g.AllowImageGeneration = true
	a.Credentials["model_mapping"] = map[string]any{"other": "alias"}
	check("")
}

func TestWorkbenchOptionsRestrictedAndNoAccountData(t *testing.T) {
	ctx := context.Background()
	g := wbGroup("image", PlatformOpenAI)
	a := wbAccount(g.Platform)
	m := PlazaModel{Platform: g.Platform, Name: "alias", Pricing: &ChannelModelPricing{BillingMode: BillingModeImage, PerRequestPrice: wbPrice(.3)}}
	get := func() []WorkbenchOption { return workbenchOptions(ctx, g, m, "alias", []Account{a}, 2, time.Now()) }
	opts := get()
	require.Len(t, opts, 2)
	require.Equal(t, "image", opts[0].Operation)
	require.Equal(t, "edit", opts[1].Operation)
	require.NotEqual(t, opts[0].ID, opts[1].ID)
	require.Equal(t, .6, *opts[0].UnitPrice)
	data, err := json.Marshal(opts)
	require.NoError(t, err)
	for _, private := range []string{"must-not-leak", "example.invalid", "vendor-model", "credentials", "account_id", "protocol", "pricing"} {
		require.NotContains(t, strings.ToLower(string(data)), private)
	}
	g.AllowImageGeneration = false
	require.Empty(t, get())
	g.AllowImageGeneration = true
	g.SubscriptionType = SubscriptionTypeSubscription
	require.Empty(t, get())
	g.SubscriptionType = "unknown"
	require.Empty(t, get())
	g.SubscriptionType = SubscriptionTypeStandard
	g.Status = "disabled"
	require.Empty(t, get())
	g.Status = StatusActive
	m.Name = "*"
	require.Empty(t, get())
}

func TestWorkbenchGroupDrivesCreationType(t *testing.T) {
	ctx := context.Background()
	g := wbGroup("text", PlatformOpenAI)
	a := wbAccount(g.Platform)
	a.Credentials["model_mapping"] = map[string]any{"looks-like-video": "foo"}
	m := PlazaModel{Platform: g.Platform, Name: "looks-like-video", Pricing: &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(1)}}
	opts := workbenchOptions(ctx, g, m, m.Name, []Account{a}, 1, time.Now())
	require.Len(t, opts, 1)
	require.Equal(t, "text", opts[0].Kind)
	g.ModelType = "audio"
	require.Empty(t, workbenchOptions(ctx, g, m, m.Name, []Account{a}, 1, time.Now()))
	a.Credentials["openai_capabilities"] = []any{"seedance"}
	m.Pricing = &ChannelModelPricing{BillingMode: BillingModeAudio, AudioSecondPrice: wbPrice(.1)}
	opts = workbenchOptions(ctx, g, m, m.Name, []Account{a}, 1, time.Now())
	require.Len(t, opts, 1)
	require.Empty(t, opts[0].Inputs)
	m.Pricing.AudioReferenceVideoSecondPrice = wbPrice(.3)
	opts = workbenchOptions(ctx, g, m, m.Name, []Account{a}, 1, time.Now())
	require.Len(t, opts[0].Inputs, 1)
	require.Equal(t, "reference_video", opts[0].Inputs[0].Role)
}
