//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraMediaCatalog(t *testing.T) {
	const model = "gpt-6.3-astra"
	a := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://relay.example/v1"}, Extra: map[string]any{"openai_astra_audio_mode": "enabled"}}
	require.True(t, accountCodexModelSupportsAudioInput(&a, model, nil))
	require.False(t, accountCodexModelSupportsAudioInput(&a, "gpt-6.2-sol", nil))
	b := a
	b.ID = 2
	b.Extra = map[string]any{"openai_astra_audio_mode": "disabled"}
	require.False(t, accountCodexModelSupportsAudioInput(&b, model, []string{"audio"}))
	for _, tc := range []struct {
		accounts []Account
		want     bool
	}{{[]Account{a}, true}, {[]Account{a, b}, false}} {
		svc := &GatewayService{accountRepo: codexModelsVisibilityAccountRepo{byGroup: map[int64][]Account{1: tc.accounts}}}
		body, err := svc.BuildCodexModelsManifestForGroup(t.Context(), &Group{ID: 1, Platform: PlatformOpenAI}, "", []string{model})
		require.NoError(t, err)
		require.Equal(t, tc.want, gjson.GetBytes(body, `models.#(slug=="gpt-6.3-astra").input_modalities.#(=="audio")`).Exists())
	}
	a.Extra["openai_responses_mode"] = "force_chat_completions"
	require.False(t, accountCodexModelSupportsAudioInput(&a, model, nil))
}

func TestAstraAudioOverridePrecedence(t *testing.T) {
	const model = "gpt-6.3-astra"
	const relay = "https://relay.example/v1"
	const official = "https://api.openai.com/v1"
	for _, tc := range []struct {
		name, accountType, baseURL, mode string
		modalities                       []string
		want                             bool
	}{
		{"official fallback", AccountTypeAPIKey, official, "auto", nil, true},
		{"relay fallback", AccountTypeAPIKey, relay, "auto", nil, false},
		{"relay declares audio", AccountTypeAPIKey, relay, "auto", []string{"audio"}, true},
		{"official excludes audio", AccountTypeAPIKey, official, "auto", []string{"text"}, false},
		{"explicit enable", AccountTypeAPIKey, relay, "enabled", []string{"text"}, true},
		{"explicit disable", AccountTypeAPIKey, official, "disabled", []string{"audio"}, false},
		{"ignore stale setting on OAuth", AccountTypeOAuth, official, "disabled", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{
				Platform:    PlatformOpenAI,
				Type:        tc.accountType,
				Credentials: map[string]any{"base_url": tc.baseURL},
				Extra:       map[string]any{astraAudioModeKey: tc.mode},
			}
			require.Equal(t, tc.want, accountCodexModelSupportsAudioInput(account, model, tc.modalities))
		})
	}
}

func TestAstraMediaAudioBridge(t *testing.T) {
	body := `{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/mpeg;base64,YWJj"}]}]}`
	c, rec := newSolToolsFallbackContext(body)
	upstream := &httpUpstreamRecorder{}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	_, err := svc.forwardResponsesViaRawChatCompletions(t.Context(), c, forceChatResponsesFallbackAccount(), []byte(body), time.Now())
	require.ErrorContains(t, err, "requires Responses for audio input")
	require.Equal(t, 400, rec.Code)
	require.Empty(t, upstream.requests)
}
