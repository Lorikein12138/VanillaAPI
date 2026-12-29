//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchContextControls(t *testing.T) {
	s, base, catalog, _ := wbTestService()
	id := uuid.NewString()
	r := &wbConversationRepo{wbTestRepo: base, page: WorkbenchConversationPage{
		Conversation: WorkbenchConversation{ID: id, Revision: 2},
		Items: []WorkbenchJob{
			{Input: WorkbenchCreate{Prompt: "首轮问题"}, Text: strings.Repeat("早期回答", 1500)},
			{Input: WorkbenchCreate{Prompt: "recent"}, Text: "latest answer"},
		},
	}}
	s.repo = r
	ctx := context.Background()
	in := WorkbenchCreate{OptionID: catalog.items[0].ID, Prompt: "next", ConversationID: id, ConversationRevision: 2,
		Parameters: map[string]any{"context_window": 32768.0, "max_tokens": 16384.0, "compression_threshold": 55.0}}
	q, err := s.Quote(ctx, 17, in)
	require.NoError(t, err)
	data, err := json.Marshal(q)
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(data, "context_compressed").Bool())
	require.Equal(t, 1, q.ContextTurns)
	_, err = s.Submit(ctx, 17, uuid.NewString(), q.QuoteID, in)
	require.NoError(t, err)
	require.Empty(t, base.job.Input.Messages)
	offer, err := s.offer(ctx, 17, base.job.Input, base.job.QuoteID, base.job)
	require.NoError(t, err)
	require.Len(t, offer.input.Messages, 4)
	require.Contains(t, offer.input.Messages[0].Text, "首轮问题")
	require.Contains(t, offer.input.Messages[1].Text, "早期回答")
	require.Less(t, len(offer.input.Messages[1].Text), len(r.page.Items[0].Text))
	require.Equal(t, []WorkbenchMessage{{"user", "recent"}, {"assistant", "latest answer"}}, offer.input.Messages[2:])
	require.Equal(t, strings.Repeat("早期回答", 1500), r.page.Items[0].Text)
	base.job.Input = offer.input
	_, wire := wbWire(t, base.job)
	require.EqualValues(t, 16384, gjson.GetBytes(wire, "max_output_tokens").Int())
	require.NotContains(t, string(wire), "context_window")
	require.NotContains(t, string(wire), "compression_threshold")
	in.Parameters["compression_threshold"] = 99.0
	full, err := s.Quote(ctx, 17, in)
	require.NoError(t, err)
	require.Equal(t, 2, full.ContextTurns)
	_, err = s.Submit(ctx, 17, uuid.NewString(), q.QuoteID, in)
	require.ErrorIs(t, err, ErrWorkbenchPrice)
	in.Parameters["context_window"] = 16385.0
	_, err = s.Quote(ctx, 17, in)
	require.Error(t, err)
}

func TestWorkbenchCompressionKeepsShortTurnsBetweenExcerpts(t *testing.T) {
	c := workbenchContextInfo{items: []WorkbenchJob{
		{Input: WorkbenchCreate{Prompt: "old"}, Text: strings.Repeat("old text", 3000)},
		{Input: WorkbenchCreate{Prompt: "middle"}, Text: "short"},
		{Input: WorkbenchCreate{Prompt: "new"}, Text: "latest"},
	}}
	in := WorkbenchCreate{Prompt: "go", Parameters: map[string]any{"context_window": 4096.0, "max_tokens": 2048.0, "compression_threshold": 50.0}}
	require.NoError(t, c.fit(&in, 0))
	require.Equal(t, 2, c.turns)
	require.True(t, c.compressed)
	require.False(t, c.truncated)
	require.Len(t, in.Messages, 6)
	require.Contains(t, in.Messages[1].Text, "[…]")
	require.Equal(t, "middle", in.Messages[2].Text)
	require.Equal(t, "latest", in.Messages[5].Text)
	off := workbenchContextInfo{items: c.items}
	in.Messages = nil
	in.Parameters["compression_threshold"] = 0.0
	require.NoError(t, off.fit(&in, 0))
	require.False(t, off.compressed)
	require.True(t, off.truncated)
	require.Len(t, in.Messages, 4)
}

func TestWorkbenchMixedGeminiImage(t *testing.T) {
	g := wbGroup("image", PlatformGemini)
	a := wbAccount(PlatformAntigravity)
	a.Type, a.Extra["mixed_scheduling"] = AccountTypeOAuth, true
	a.Credentials["model_mapping"] = map[string]any{"alias": "gemini-3.1-flash-image-preview"}
	m := PlazaModel{Platform: g.Platform, Name: "alias", Pricing: &ChannelModelPricing{BillingMode: BillingModeImage, PerRequestPrice: wbPrice(.3)}}
	opts := workbenchOptions(context.Background(), g, m, "alias", []Account{a}, 1, time.Now())
	require.Len(t, opts, 2)
	in, err := opts[0].normalize(WorkbenchCreate{OptionID: opts[0].ID, Prompt: "hello", Parameters: map[string]any{"aspect_ratio": "1:8", "size": "2K"}})
	require.NoError(t, err)
	_, b := wbWire(t, &WorkbenchExecution{Protocol: opts[0].protocol, WorkbenchJob: WorkbenchJob{Operation: "image", Model: "alias", Input: in}})
	require.Equal(t, "1:8", gjson.GetBytes(b, "generationConfig.imageConfig.aspectRatio").String())
}

func TestWorkbenchGrokOptions(t *testing.T) {
	for _, tc := range []struct {
		protocol, op, field, want string
		params                    map[string]any
	}{
		{"grok_image", "image", "size", "2K", map[string]any{"aspect_ratio": "19.5:9", "size": "2K"}},
		{"grok_video", "video", "aspect_ratio", "21:9", map[string]any{"aspect_ratio": "21:9"}},
		{"tts", "tts", "output_format.sample_rate", "44100", map[string]any{"voice": "Orion", "language": "ja", "speed": 1.2, "output_format": "wav", "sample_rate": "44100"}},
		{"tts", "tts", "output_format.bit_rate", "192000", map[string]any{"voice": "Ara", "language": "auto", "output_format": "mp3", "bit_rate": "192000"}},
	} {
		p := &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: wbPrice(.3)}
		if tc.op == "video" {
			p.BillingMode = BillingModeVideo
		}
		o := wbOption(tc.protocol, tc.op, p)
		in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "hi", Parameters: tc.params})
		require.NoError(t, err)
		_, b := wbWire(t, &WorkbenchExecution{Protocol: o.protocol, WorkbenchJob: WorkbenchJob{Operation: tc.op, Input: in}})
		require.Equal(t, tc.want, gjson.GetBytes(b, tc.field).String())
		if tc.params["output_format"] == "wav" {
			require.False(t, gjson.GetBytes(b, "output_format.bit_rate").Exists())
			require.Equal(t, 1.2, gjson.GetBytes(b, "speed").Float())
			in.Parameters["bit_rate"] = "64000"
			_, err = o.normalize(in)
			require.ErrorIs(t, err, ErrWorkbenchInvalid)
		}
	}
}

type wbPagedContextRepo struct {
	*wbTestRepo
	count int64
}

func (r *wbPagedContextRepo) Conversation(_ context.Context, _ int64, id string, before int64, limit int) (WorkbenchConversationPage, error) {
	if before == 0 {
		before = r.count + 1
	}
	page := WorkbenchConversationPage{Conversation: WorkbenchConversation{ID: id, Revision: r.count}}
	start := before - int64(limit)
	if start < 1 {
		start = 1
	}
	page.HasMore = start > 1
	for i := start; i < before; i++ {
		page.Items = append(page.Items, WorkbenchJob{Input: WorkbenchCreate{Prompt: "Hi"}, Text: "reply", ConversationTurn: i})
	}
	return page, nil
}

func TestWorkbenchContextReconstructsLongConversations(t *testing.T) {
	s, base, catalog, _ := wbTestService()
	ctx := context.Background()
	repo := &wbPagedContextRepo{wbTestRepo: base, count: 65}
	s.repo = repo
	in := WorkbenchCreate{OptionID: catalog.items[0].ID, Prompt: "next", ConversationID: uuid.NewString(), ConversationRevision: repo.count}
	q, err := s.Quote(ctx, 17, in)
	require.NoError(t, err)
	require.Equal(t, 65, q.ContextTurns)
	require.False(t, q.ContextTruncated)
	_, err = s.Submit(ctx, 17, uuid.NewString(), q.QuoteID, in)
	require.NoError(t, err)
	offer, err := s.offer(ctx, 17, base.job.Input, base.job.QuoteID, base.job)
	require.NoError(t, err)
	require.Len(t, offer.input.Messages, 130)
	repo.count = 140
	in.ConversationRevision = repo.count
	q, err = s.Quote(ctx, 17, in)
	require.NoError(t, err)
	require.True(t, q.ContextTruncated)
	require.Equal(t, 128, q.ContextTurns)
}

func TestWorkbenchImageControls(t *testing.T) {
	g := wbGroup("image", PlatformOpenAI)
	a := wbAccount(g.Platform)
	m := PlazaModel{Platform: g.Platform, Name: "alias", Pricing: &ChannelModelPricing{BillingMode: BillingModeImage, PerRequestPrice: wbPrice(.3)}}
	options := func(mapped string) []WorkbenchOption {
		a.Credentials["model_mapping"] = map[string]any{"alias": mapped}
		return workbenchOptions(context.Background(), g, m, "alias", []Account{a}, 1, time.Now())
	}
	opts := options("gpt-image-2.6-flare")
	require.Len(t, opts, 2)
	for _, o := range opts {
		raw := WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: map[string]any{"size": "1536x864", "background": "transparent", "output_format": "webp", "output_compression": 87.0, "quality": "xhigh", "complexity": "high"}}
		var files []WorkbenchFile
		if o.Operation == "edit" {
			id := uuid.NewString()
			raw.Assets = []WorkbenchReference{{id, "image"}}
			files = []WorkbenchFile{{WorkbenchAsset: WorkbenchAsset{ID: id, Kind: "image", MIME: "image/png"}, Content: []byte("png")}}
		}
		in, err := o.normalize(raw)
		require.NoError(t, err)
		r, b := wbWire(t, &WorkbenchExecution{Protocol: o.protocol, WorkbenchJob: WorkbenchJob{Operation: o.Operation, Model: o.Model, Input: in}}, files...)
		if o.Operation == "edit" {
			require.NoError(t, r.ParseMultipartForm(1<<20))
			require.Equal(t, "transparent", r.FormValue("background"))
			require.Equal(t, "webp", r.FormValue("output_format"))
			require.Equal(t, "87", r.FormValue("output_compression"))
		} else {
			require.Equal(t, "transparent", gjson.GetBytes(b, "background").String())
			require.Equal(t, "webp", gjson.GetBytes(b, "output_format").String())
			require.EqualValues(t, 87, gjson.GetBytes(b, "output_compression").Int())
		}
		for key, bad := range map[string]any{"output_format": "jpeg", "size": "1535x864", "output_compression": 101.0, "input_fidelity": "high"} {
			original := raw.Parameters[key]
			raw.Parameters[key] = bad
			_, err = o.normalize(raw)
			require.ErrorIs(t, err, ErrWorkbenchInvalid)
			if original == nil {
				delete(raw.Parameters, key)
			} else {
				raw.Parameters[key] = original
			}
		}
	}
	for _, model := range []string{"unknown", "gpt-image-2"} {
		o := options(model)[0]
		_, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "test", Parameters: map[string]any{"background": "transparent"}})
		require.ErrorIs(t, err, ErrWorkbenchInvalid)
	}
	a.Extra[AccountExtraOpenAIImageSizeTiers] = []string{"4K"}
	m.Pricing.Intervals = []PricingInterval{{TierLabel: "4K", PerRequestPrice: wbPrice(1.25)}}
	o := options("gpt-image-2.6-flare")[0]
	require.Equal(t, []string{"4K"}, o.Fields[0].CustomTiers)
	require.Equal(t, 1.25, *o.UnitPrice)
	require.Equal(t, map[string]float64{"4K": 1.25}, o.ImageUnitPrices)
	for _, size := range []string{"1024x1024", "2048x1152", "1232x1024", "3840x3840", "3840x320", "4000x2000"} {
		_, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "landscape", Parameters: map[string]any{"size": size}})
		require.ErrorIs(t, err, ErrWorkbenchInvalid)
	}
	in, err := o.normalize(WorkbenchCreate{OptionID: o.ID, Prompt: "landscape", Parameters: map[string]any{"size": "3200x1600"}})
	require.NoError(t, err)
	estimate, err := o.estimate(in)
	require.NoError(t, err)
	require.Equal(t, 1.25, estimate)
}
