//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchCoversInjectedSystemInstructions(t *testing.T) {
	ctx := context.Background()
	in := WorkbenchCreate{OptionID: "oid", Prompt: "你好", Parameters: map[string]any{"max_tokens": float64(256)}}
	p := &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: wbPrice(.00001), OutputPrice: wbPrice(0), Intervals: []PricingInterval{{MinTokens: 1024, InputPrice: wbPrice(.00004)}}}
	normal := wbAccount(PlatformAnthropic)
	oauth := wbAccount(PlatformAnthropic)
	oauth.Type = AccountTypeOAuth
	o := wbOption("messages", "text", p)
	o.Platform = PlatformAnthropic
	o.billingModel = "alias"
	o.configureTextEnvelope(ctx, []Account{normal, oauth})
	require.True(t, o.claudePrefix)
	custom := strings.Repeat("x", 7000)
	o.bindClaudeEnvelope(in, true, custom, "")
	require.Greater(t, o.prefixBytes, len(custom))
	now := time.Now()
	q, err := o.quote([]byte("test"), 1, 10, in, now)
	require.NoError(t, err)
	require.GreaterOrEqual(t, q.ReservationCost, .00004*7000*1.5)
	original := o
	original.bindClaudeEnvelope(in, false, custom, "")
	require.False(t, original.verifyQuote([]byte("test"), 1, in, q.QuoteID, now))
	plain := wbOption("messages", "text", p)
	plain.Platform = PlatformAnthropic
	plain.billingModel = "alias"
	plain.configureTextEnvelope(ctx, []Account{normal})
	require.False(t, plain.claudePrefix)
	require.Zero(t, plain.prefixBytes)
	codex := wbAccount(PlatformOpenAI)
	codex.Type = AccountTypeOAuth
	response := wbOption("responses", "text", p)
	response.Platform = PlatformOpenAI
	response.billingModel = "alias"
	response.configureTextEnvelope(ctx, []Account{codex})
	require.Positive(t, response.prefixBytes)
}

func TestWorkbenchAntigravityEnvelopeMatchesTheForwardedRequest(t *testing.T) {
	ctx := context.Background()
	in := WorkbenchCreate{OptionID: "oid", Prompt: "hi", Parameters: map[string]any{"max_tokens": float64(64)}}
	pricing := &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: wbPrice(.00001), OutputPrice: wbPrice(0)}
	ag := wbAccount(PlatformAntigravity)
	ag.Type, ag.Extra["mixed_scheduling"] = AccountTypeOAuth, true
	native := wbAccount(PlatformAnthropic)
	native.Type = AccountTypeOAuth
	body, err := json.Marshal(workbenchTextBody("messages", "alias", in))
	require.NoError(t, err)
	var request antigravity.ClaudeRequest
	require.NoError(t, json.Unmarshal(body, &request))
	custom := strings.Repeat("长指令\n", 700)
	for _, patch := range []string{"", custom} {
		opts := antigravity.DefaultTransformOptions()
		opts.EnableIdentityPatch, opts.IdentityPatch = true, patch
		wire, err := antigravity.TransformClaudeToGeminiWithOptions(&request, "test", "vendor-model", opts)
		require.NoError(t, err)
		expected := len(gjson.GetBytes(wire, "request.systemInstruction").Raw)
		require.Greater(t, expected, len(patch))
		for _, platform := range []string{PlatformAntigravity, PlatformAnthropic} {
			o := wbOption("messages", "text", pricing)
			o.Platform, o.billingModel = platform, "alias"
			o.configureTextEnvelope(ctx, []Account{native, ag})
			if o.claudePrefix {
				o.bindClaudeEnvelope(in, false, "", "")
			}
			o.bindAntigravityEnvelope(patch)
			require.Equal(t, expected, o.prefixBytes)
			q, err := o.quote([]byte("key"), 1, 10, in, time.Now())
			require.NoError(t, err)
			require.GreaterOrEqual(t, q.ReservationCost, float64(expected)*.00001*1.5)
			public, err := json.Marshal(o)
			require.NoError(t, err)
			require.NotContains(t, string(public), "长指令")
			require.NotContains(t, string(public), "vendor-model")
			if platform == PlatformAnthropic {
				o.bindClaudeEnvelope(in, true, strings.Repeat("x", expected+1024), "")
				larger := o.prefixBytes
				require.Greater(t, larger, expected)
				o.bindAntigravityEnvelope(patch)
				require.Equal(t, larger, o.prefixBytes)
			}
		}
	}

	gemini := wbOption("gemini", "text", pricing)
	gemini.Platform, gemini.billingModel = PlatformGemini, "alias"
	gemini.configureTextEnvelope(ctx, []Account{ag})
	injected, err := injectIdentityPatchToGeminiRequest([]byte("{}"))
	require.NoError(t, err)
	require.Equal(t, len(injected)-2, gemini.prefixBytes)
	ag.Extra["mixed_scheduling"] = false
	plain := wbOption("gemini", "text", pricing)
	plain.Platform, plain.billingModel = PlatformGemini, "alias"
	plain.configureTextEnvelope(ctx, []Account{ag})
	require.Zero(t, plain.prefixBytes)
}

func TestWorkbenchNeverRetriesWithoutApprovedOutputLimit(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	original := []byte(`{"input":"hello","max_output_tokens":256,"truncation":"auto"}`)
	without := []byte(`{"input":"hello","truncation":"auto"}`)
	ordinary := openAIResponsesRejectedFieldRetryStateForRequest(c, original)
	require.True(t, ordinary.Allow(without))
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), workbenchPrincipalKey{}, &APIKey{WorkbenchJobID: "job"}))
	paid := openAIResponsesRejectedFieldRetryStateForRequest(c, original)
	require.False(t, paid.Allow(without))
	require.False(t, paid.Allow([]byte(`{"input":"hello","max_output_tokens":4096}`)))
	require.True(t, paid.Allow([]byte(`{"input":"hello","max_output_tokens":256}`)))
}
