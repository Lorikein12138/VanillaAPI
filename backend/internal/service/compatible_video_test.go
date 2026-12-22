//go:build unit

package service

import (
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompatibleVideoProtocol(t *testing.T) {
	spec, err := parseVideoQuoteSpec(CompatibleVideoCreate, "application/json", []byte(`{"model":"kling-v9","duration":"20","duration_seconds":20,"size":"768p","resolution":"768p","n":2,"count":2,"reference_videos":["https://example.com/reference"]}`))
	require.NoError(t, err)
	require.Equal(t, "kling-v9", spec.Model)
	require.Equal(t, 20, spec.DurationSeconds)
	require.Equal(t, "768p", spec.Resolution)
	require.Equal(t, 2, spec.Count)
	for _, body := range []string{`{"model":"a","duration":3,"duration_seconds":4}`, `{"model":"a","n":0}`, `{"model":"a","resolution":"720p","size":"768p"}`, `{"model":"a","duration":3.5}`, `{"model":"a","n":1,"n":2}`} {
		_, err = parseVideoQuoteSpec(CompatibleVideoCreate, "application/json", []byte(body))
		require.Error(t, err, body)
	}
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test"}}
	require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	a.Extra = map[string]any{"openai_video_generations_enabled": true}
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions))
}

func TestCompatibleVideoResponseEvidence(t *testing.T) {
	for _, raw := range []string{
		`{"task_no":"job","task_no":"other","status":"succeeded","output":{"video_url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"running","extra":{"url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"running","output":{"video_url":"https://example.test/out"}}`,
		`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://example.test/out"},{"url":"https://example.test/out"}]}}`,
	} {
		body, err := canonicalCompatibleVideoJSON([]byte(raw))
		if err == nil {
			_, err = compatibleVideoObservation(body, "job", false)
		}
		require.Error(t, err, raw)
	}
	observation, err := compatibleVideoObservation([]byte(`{"task_no":"job","status":"succeeded","output":{"videos":[{"url":"https://example.test/1","duration":"5","resolution":"720p"},{"url":"https://example.test/2","duration_seconds":10,"resolution":"768p"}]}}`), "job", false)
	require.NoError(t, err)
	require.Equal(t, 2, observation.Count)
	require.Zero(t, observation.DurationSeconds)
	require.Empty(t, observation.Resolution)
	q := VideoQuote{Endpoint: CompatibleVideoCreate, Input: VideoPricingInput{DurationSeconds: 10, Resolution: "768p", Count: 2, RateMultiplier: 1.5}, Customer: VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .2}, CustomerSecondPrices: map[string]float64{"720p": .1, "768p": .2}, CompletedOutputs: observation.Outputs, AccountSelection: &VideoPriceSelection{Matched: true, Unit: VideoPricingUnitPerSecond, UnitPrice: .05}, AccountSecondPrices: map[string]float64{"720p": .04}}
	cost, err := q.CustomerCost(2, "", 0)
	require.NoError(t, err)
	require.InDelta(t, 3.75, cost.ActualCost, 1e-8)
	require.InDelta(t, .7, *q.AccountCost(2, "", 0), 1e-8)
	q.CompletedOutputs[0].DurationSeconds = 0
	require.Nil(t, q.AccountCost(2, "", 0))
	pending, err := compatibleVideoObservation([]byte(`{"task_no":"job","status":"running"}`), "job", false)
	require.NoError(t, err)
	require.NoError(t, validateCompatibleVideoEvents([]byte(`{"items":null}`), []byte(`{"task_no":"job","status":"running"}`), pending))
	require.Error(t, validateCompatibleVideoEvents([]byte(`{"items":[{"event_type":"completed","payload":{"video_url":"https://example.test/out"}}]}`), []byte(`{"task_no":"job","status":"running"}`), pending))
}

func TestCompatibleVideoConnectionGETOnly(t *testing.T) {
	account := newCodexModelsAPIKeyTestAccount("https://models.example/v1")
	account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
	calls := 0
	gateway := newCodexModelsAPIKeyTestService(&codexModelsHTTPUpstreamStub{do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v1/models", req.URL.Path)
		return ordinaryModelsUpstreamResponse(`{"data":[{"id":"model-video"}]}`), nil
	}})
	repo := &stubOpenAIAccountRepo{accounts: []Account{*account}}
	svc := &AccountTestService{accountRepo: repo, openaiGatewayService: gateway}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/account/test", nil)
	require.NoError(t, svc.TestAccountConnection(c, account.ID, "model-video", "", ""))
	require.Contains(t, recorder.Body.String(), "Video generation endpoint was not probed")
	require.Equal(t, 1, calls)
	svc.ProbeOpenAIAPIKeyResponsesSupport(t.Context(), account.ID)
	require.Equal(t, 1, calls)
}
func TestCompatibleVideoBulkSetting(t *testing.T) {
	input := &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: map[string]any{OpenAIVideoGenerationsEnabledKey: true}}
	settings, err := normalizeBulkOpenAISettings(input)
	require.NoError(t, err)
	require.True(t, settings.compatibleVideo)
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.test/v1", "openai_capabilities": []string{"chat_completions", "seedance"}}}
	_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: a})
	require.NoError(t, err)
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedance))
	require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideoGenerations))
	a.Platform = PlatformGrok
	_, err = validateBulkOpenAISettingsTargets(input, settings, map[int64]*Account{1: a})
	require.Error(t, err)
	input.Extra[OpenAIVideoGenerationsEnabledKey] = "true"
	_, err = normalizeBulkOpenAISettings(input)
	require.Error(t, err)
	require.ErrorIs(t, validateAPIMode(MonitorProviderOpenAI, string(OpenAIEndpointCapabilityVideoGenerations)), ErrChannelMonitorVideoProbeUnsupported)
}
