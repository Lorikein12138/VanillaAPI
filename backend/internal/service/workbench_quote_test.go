//go:build unit

package service

import (
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func wbOption(protocol, op string, p *ChannelModelPricing) WorkbenchOption {
	o := WorkbenchOption{ID: "oid", GroupID: 5, Model: "public-alias", Operation: op, Kind: op, group: wbGroup(op, PlatformOpenAI), protocol: protocol, pricing: p, multiplier: 1.5, billingModel: "public-alias"}
	o.configureFields()
	return o
}

func TestWorkbenchQuoteUsesVideoRequestTiersAndSeconds(t *testing.T) {
	maxSeconds := 5
	p := &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(.25), VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: &maxSeconds, PerRequestPrice: wbPrice(3)}}}
	o := wbOption("compatible_video", "video", p)
	for _, tc := range []struct{ seconds, want float64 }{{5, 4.5}, {6, 2.25}} {
		in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: map[string]any{"duration": tc.seconds, "resolution": "720p"}})
		require.NoError(t, err)
		amount, err := o.estimate(in)
		require.NoError(t, err)
		require.Equal(t, tc.want, amount)
	}
}

func TestWorkbenchQuoteAudioAndReferenceImagePricing(t *testing.T) {
	p := &ChannelModelPricing{BillingMode: BillingModeAudio, AudioSecondPrice: wbPrice(.05), AudioReferenceVideoSecondPrice: wbPrice(.15)}
	o := wbOption("ark_audio", "audio", p)
	in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "music"})
	require.NoError(t, err)
	amount, err := o.estimate(in)
	require.NoError(t, err)
	require.InDelta(t, .75, amount, 1e-8)
	in.Assets = []WorkbenchReference{{ID: uuid.NewString(), Role: "reference_video"}}
	amount, err = o.estimate(in)
	require.NoError(t, err)
	require.InDelta(t, 2.25, amount, 1e-8)
	o = wbOption("images", "edit", &ChannelModelPricing{BillingMode: BillingModeImage, PerRequestPrice: wbPrice(2), ExcessImagePrice: wbPrice(.5)})
	in, err = o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "landscape", Assets: []WorkbenchReference{{ID: uuid.NewString(), Role: "image"}}})
	require.NoError(t, err)
	amount, err = o.estimate(in)
	require.NoError(t, err)
	require.InDelta(t, 3.75, amount, 1e-8)
}

func TestWorkbenchServerOwnsParameters(t *testing.T) {
	p := &ChannelModelPricing{BillingMode: BillingModeVideo, PerRequestPrice: wbPrice(1)}
	o := wbOption("compatible_video", "video", p)
	for _, params := range []map[string]any{{"model": "other"}, {"size": "4k"}, {"duration": 1.5}, {"duration": 0.0}, {"duration": "12"}, {"duration": 1000.0}, {"resolution": "bad"}, {"url": "https://example.invalid"}, {"tools": []any{}}, {"billing_mode": "token"}} {
		_, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: params})
		require.Error(t, err, "accepted %v", params)
	}
	id := uuid.NewString()
	for _, assets := range [][]WorkbenchReference{
		{{id, "last_frame"}}, {{id, "other"}}, {{"https://example.invalid", "first_frame"}},
		{{id, "first_frame"}, {id, "last_frame"}}, {{id, "first_frame"}, {uuid.NewString(), "reference_image"}},
	} {
		_, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Assets: assets})
		require.Error(t, err)
	}
	o = wbOption("responses", "text", &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: wbPrice(.0001), OutputPrice: wbPrice(.0002)})
	for _, in := range []WorkbenchCreate{
		{Prompt: " "}, {Prompt: strings.Repeat("文", 16001)}, {Prompt: "test", Messages: []WorkbenchMessage{{"assistant", "bad"}}},
		{Prompt: "test", Messages: []WorkbenchMessage{{"user", "hi"}, {"system", "no"}}},
	} {
		in.OptionID = o.ID
		_, err := o.normalize(in)
		require.Error(t, err)
	}
	in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "  你好  ", Messages: []WorkbenchMessage{{"user", "hello"}, {"assistant", "hi"}}})
	require.NoError(t, err)
	require.Equal(t, "你好", in.Prompt)
	price, err := o.estimate(in)
	require.NoError(t, err)
	require.Positive(t, price)
}

func TestWorkbenchSignedQuoteBindsTermsIdentityAndContent(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	secret := []byte("local deterministic key for workbench tests")
	o := wbOption("responses", "text", &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(3)})
	in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test"})
	require.NoError(t, err)
	q, err := o.quote(secret, 7, 4.5, in, now)
	require.NoError(t, err)
	require.True(t, q.Affordable)
	require.Equal(t, 4.5, q.EstimatedCost)
	require.True(t, o.verifyQuote(secret, 7, in, q.QuoteID, now))
	require.False(t, o.verifyQuote(secret, 8, in, q.QuoteID, now))
	require.False(t, o.verifyQuote(secret, 7, in, q.QuoteID, q.ExpiresAt))
	in.Prompt = "changed"
	require.False(t, o.verifyQuote(secret, 7, in, q.QuoteID, now))
	in.Prompt = "test"
	o.pricing.PerRequestPrice = wbPrice(4)
	require.False(t, o.verifyQuote(secret, 7, in, q.QuoteID, now))
	q, err = o.quote(secret, 7, 4.5, in, now)
	require.NoError(t, err)
	require.False(t, q.Affordable)
}
