package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAccountTestImageCapability_BlankMappedTargetUsesRequestedModel(t *testing.T) {
	const model = "gpt-image-2"
	account := &Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key": "test", "base_url": "https://image-upstream.example/v1",
			"model_mapping": map[string]any{model: " "},
		},
	}
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"data":[{"b64_json":"aGVsbG8="}]}`)),
	}}
	svc := &AccountTestService{cfg: &config.Config{}, httpUpstream: upstream}
	require.True(t, svc.AccountTestImageCapability(context.Background(), account, model))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	require.NoError(t, svc.testOpenAIAccountConnection(c, account, model, "draw a cat", AccountTestModeDefault))
	require.NotNil(t, upstream.lastReq)
	require.Equal(t, "/v1/images/generations", upstream.lastReq.URL.Path)
	require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
}

func TestAccountTestImageCapability_ChannelPricingAndMapping(t *testing.T) {
	const groupID int64 = 42
	const alias = "gemini-nano-banana-3-svg"
	const target = "custom-upstream-image"
	account := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, GroupIDs: []int64{groupID}, Credentials: map[string]any{"model_mapping": map[string]any{alias: target}}}
	channels := &ChannelService{}
	channels.cache.Store(populateChannelCache([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{groupID}, ModelPricing: []ChannelModelPricing{{Platform: PlatformGemini, Models: []string{alias}, BillingMode: BillingModeImage}}}}, map[int64]string{groupID: PlatformGemini}))
	svc := &AccountTestService{openaiGatewayService: &OpenAIGatewayService{channelService: channels}}
	require.True(t, svc.AccountTestImageCapability(context.Background(), account, alias))
	require.False(t, svc.AccountTestImageCapability(context.Background(), account, "gemini-text-only"))
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{target: {OutputModalities: []string{"text"}}}})
	require.False(t, svc.AccountTestImageCapability(context.Background(), account, alias))
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{target: {OutputModalities: []string{"image"}}}})
	require.True(t, svc.AccountTestImageCapability(context.Background(), account, alias))
}

func TestAccountTestImageCapability_GeminiForwardsImagePayload(t *testing.T) {
	const groupID int64 = 42
	const alias = "gemini-nano-banana-3-svg"
	const target = "custom-upstream-image"
	account := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, GroupIDs: []int64{groupID}, Credentials: map[string]any{"api_key": "test", "base_url": "https://example.com", "model_mapping": map[string]any{"gemini-nano-*": target}}}
	channels := &ChannelService{}
	channels.cache.Store(populateChannelCache([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{groupID}, ModelPricing: []ChannelModelPricing{{Platform: PlatformGemini, Models: []string{alias}, BillingMode: BillingModeImage}}}}, map[int64]string{groupID: PlatformGemini}))
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("data: {\"candidates\":[{\"content\":{\"parts\":[{\"inlineData\":{\"mimeType\":\"image/png\",\"data\":\"QUJD\"}}]}}]}\n\ndata: [DONE]\n\n"))}}
	svc := &AccountTestService{cfg: &config.Config{}, httpUpstream: upstream, openaiGatewayService: &OpenAIGatewayService{channelService: channels}}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	require.NoError(t, svc.testGeminiAccountConnection(c, account, alias, "draw a cat"))
	require.Contains(t, upstream.lastReq.URL.Path, target+":streamGenerateContent")
	require.Equal(t, "IMAGE", gjson.GetBytes(upstream.lastBody, "generationConfig.responseModalities.1").String())
	require.Equal(t, "draw a cat", gjson.GetBytes(upstream.lastBody, "contents.0.parts.0.text").String())
	require.Contains(t, rec.Body.String(), "data:image/png;base64,QUJD")
}

func TestAccountTestImageCapability_ResponsesRoutedProviderFallback(t *testing.T) {
	account := &Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_protocol": APIProtocolResponses}}
	require.True(t, account.RoutesProtocolByInbound())
	require.Equal(t, APIProtocolResponses, account.GetAPIProtocol())
	require.True(t, (&AccountTestService{}).AccountTestImageCapability(context.Background(), account, "gpt-image-2"))
}

func TestAccountTestImageCapability_GeminiOAuthPreservesUnmappedRequest(t *testing.T) {
	account := &Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{"model_mapping": map[string]any{"gemini-3.1-flash-image": "text-model"}}}
	require.True(t, (&AccountTestService{}).AccountTestImageCapability(context.Background(), account, "gemini-3.1-flash-image"))
}

func TestAccountTestImageCapability_OpenAIPassthroughUsesRequestedModel(t *testing.T) {
	const model = "gpt-image-test"
	const target = "text-target"
	account := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Extra:       map[string]any{"openai_passthrough": true, "openai_passthrough_model_filter": true},
		Credentials: map[string]any{"model_mapping": map[string]any{model: target}},
	}
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		model:  {OutputModalities: []string{"image"}},
		target: {OutputModalities: []string{"text"}},
	}})
	require.True(t, (&AccountTestService{}).AccountTestImageCapability(context.Background(), account, model))
}
