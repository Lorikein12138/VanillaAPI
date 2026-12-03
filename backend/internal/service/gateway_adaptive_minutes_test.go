//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveMinuteFallback(t *testing.T) {
	group := int64(72)
	tel := &adaptiveTelemetry{}
	account := forceChatResponsesFallbackAccount()
	account.GroupIDs = []int64{group}
	body := `{"model":"gpt-5.4","input":"hello","prompt_cache_key":"same"}`
	ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST /v1/responses", "")
	ctx = SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(body))
	for i := range 41 {
		status := 200
		payload := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
		if i == 40 {
			status = 503
			payload = `{"error":{"message":"unavailable"}}`
		}
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(&firstReadDelay{Reader: strings.NewReader(payload)})}}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)).WithContext(ctx)
		_, err := svc.Forward(ctx, c, account, []byte(body))
		if i == 40 {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
	}
	row := tel.accountScores(group, []Account{*account}, time.Now()).Items[0]
	require.Equal(t, 41, row.OverallSampleCount)
	require.Equal(t, 1, row.OverallFailures)
	require.Zero(t, tel.accountScores(group, []Account{*account}, time.Now().Add(24*time.Hour)).Items[0].OverallSampleCount)
}

func TestAdaptiveProtectedMinuteSettlement(t *testing.T) {
	const group = int64(72)
	tel := &adaptiveTelemetry{}
	account, _, _ := streamHealthFixture(group)
	ctx := streamHealthContext(context.Background(), tel, group, `{"conversation":"same",`+streamHealthBody[1:])
	route, _ := gatewayAdaptiveRoute(ctx)
	require.True(t, route.protected)
	for _, mode := range []string{"ok", "empty", "retry", "503", "503-retry", "429", "mismatch"} {
		attempt, o := beginAdaptiveObservation(ctx)
		o.first = time.Now().Add(-time.Second)
		o.calls = 1
		o.status = 200
		if mode == "retry" || mode == "503-retry" {
			NotifyHTTPUpstreamRetry(attempt)
		}
		if mode == "503" || mode == "503-retry" || mode == "429" {
			o.status = 503
			if mode == "429" {
				o.status = 429
			}
			observeAdaptiveHTTPFailure(ctx, o, &account, "wire", o.status)
			for range 2 {
				observeAdaptiveOpenAIResult(ctx, o, &account, nil, &UpstreamFailoverError{StatusCode: o.status})
			}
			continue
		}
		observer := &upstreamResponseModelObserver{}
		if mode != "empty" {
			observer.ObserveOpenAI([]byte(`{"delta":"hello"}`), "response.output_text.delta")
		}
		observer.ObserveOpenAI([]byte(`{"type":"response.completed"}`), "response.completed")
		result := &OpenAIForwardResult{Model: "wire", Stream: true}
		if mode == "mismatch" {
			result.UpstreamResponseModel = "other"
		}
		for range 2 {
			observeAdaptiveOpenAIResultWithObserver(ctx, o, &account, result, nil, observer)
		}
	}
	row := tel.accountScores(group, []Account{account}, time.Now()).Items[0]
	require.Equal(t, 2, row.OverallSampleCount)
	require.Equal(t, 1, row.OverallFailures)
	require.Empty(t, tel.series)
	require.Empty(t, row.V2)
}

func TestAdaptiveMinuteFallbackStream(t *testing.T) {
	group := int64(72)
	tel := &adaptiveTelemetry{}
	account := forceChatResponsesFallbackAccount()
	account.GroupIDs = []int64{group}
	body := `{"model":"gpt-5.4","input":"hello","stream":true}`
	ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST /v1/responses", "")
	ctx = SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(body))
	for _, delta := range []string{`{"role":"assistant"}`, `{"content":"ok"}`} {
		payload := `data: {"choices":[{"index":0,"delta":` + delta + `,"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(&firstReadDelay{Reader: strings.NewReader(payload)})}}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)).WithContext(ctx)
		_, err := svc.Forward(ctx, c, account, []byte(body))
		require.NoError(t, err)
	}
	row := tel.accountScores(group, []Account{*account}, time.Now()).Items[0]
	require.Equal(t, 1, row.OverallSampleCount)
	require.Empty(t, row.V2)
}

func TestAdaptiveMinuteAnthropicConversions(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, protected := range []bool{false, true} {
			group := int64(72)
			tel := &adaptiveTelemetry{}
			body := `{"model":"claude-sonnet-4-5","input":"hello"}`
			if strings.Contains(path, "chat") {
				body = `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`
			}
			ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST "+path, "")
			ctx = SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(body))
			if protected {
				ctx = protectAdaptiveSelection(ctx)
			}
			for i, status := range []int{503, 200, 429, 401} {
				account := Account{ID: int64(i + 1), GroupIDs: []int64{group}, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-key"}}
				payload := `{"type":"error","error":{"message":"unavailable"}}`
				if status == 200 {
					payload = strings.ReplaceAll(namespaceToolAnthropicStream(), "claude-fable-5", "claude-sonnet-4-5")
				}
				upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(&firstReadDelay{Reader: strings.NewReader(payload)})}}
				svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
				var err error
				if strings.Contains(path, "chat") {
					_, err = svc.ForwardAsChatCompletions(ctx, c, &account, []byte(body), nil)
				} else {
					_, err = svc.ForwardAsResponses(ctx, c, &account, []byte(body), nil)
				}
				row := tel.accountScores(group, []Account{account}, time.Now()).Items[0]
				switch status {
				case 503:
					var fail *UpstreamFailoverError
					require.ErrorAs(t, err, &fail)
					require.Equal(t, 1, row.OverallFailures)
					require.Equal(t, 1, row.OverallSampleCount)
					require.Empty(t, row.V1)
				case 200:
					require.NoError(t, err)
					require.Equal(t, 1, row.OverallSampleCount)
					require.Zero(t, row.OverallFailures)
					if protected {
						require.Empty(t, row.V1)
					}
				default:
					require.Error(t, err)
					require.Zero(t, row.OverallSampleCount)
				}
			}
		}
	}
}

type minuteLifecycleStore struct {
	adaptiveHistoryTestStore
	writes, closes int
}

func (s *minuteLifecycleStore) ReadMinutes(context.Context, []string, func(AdaptiveMinute)) error {
	return nil
}
func (s *minuteLifecycleStore) MergeMinutes(_ context.Context, _ string, _ uint64, batch []AdaptiveMinute) error {
	if s.closes == 0 {
		s.writes += len(batch)
	}
	return nil
}
func (s *minuteLifecycleStore) CloseMinutes() error { s.closes++; return nil }
func TestAdaptiveMinuteDrainBeforeClose(t *testing.T) {
	store := &minuteLifecycleStore{}
	store.read = func(context.Context, time.Time, time.Time) ([]AdaptiveHistoryRecord, error) { return nil, nil }
	tel := newAdaptiveTelemetry(store)
	svc := &SettingService{adaptiveTelemetry: tel}
	tel.recordMinute(adaptiveSampleKey{groupID: 1, accountID: 1, model: "fixture"}, adaptiveSample{at: time.Now()})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for range 2 {
		require.NoError(t, svc.StopGatewayAdaptiveHistory(ctx))
	}
	require.Equal(t, 1, store.writes)
	require.Equal(t, 1, store.closes)
}

func TestAdaptiveWSUsesOutboundPolicyOnce(t *testing.T) {
	settings := &OpenAIFastPolicySettings{Rules: []OpenAIFastPolicyRule{
		{ServiceTier: OpenAIFastTierMissing, Action: OpenAIFastPolicyActionForcePriority, Scope: BetaPolicyScopeAll},
		{ServiceTier: OpenAIFastTierPriority, Action: BetaPolicyActionFilter, Scope: BetaPolicyScopeAll},
	}}
	svc := newOpenAIGatewayServiceWithSettings(t, settings)
	group := int64(72)
	tel := &adaptiveTelemetry{}
	account := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{group}}
	ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "GET /v1/responses", "ws")
	ctx = withOpenAIFastPolicyContext(WithGatewayAdaptiveProbeGroup(ctx, &group), settings)
	for _, requested := range []string{"gpt-5.1", "gpt-5.5"} {
		model := normalizeOpenAIModelForUpstream(&account, requested)
		payload, err := svc.applyOpenAIFastPolicyToBody(ctx, &account, model, []byte(`{"model":"`+model+`"}`))
		require.NoError(t, err)
		require.Equal(t, "priority", optionalStringValue(extractOpenAIServiceTierFromBody(payload)))
		result := &OpenAIForwardResult{scoreWSLatency: time.Second, UpstreamTerminalEvent: "response.completed", UpstreamResponseModel: model, UpstreamResponseServiceTier: "priority"}
		observeAdminWSTurn(ctx, &account, payload, result, nil)
		result.UpstreamResponseServiceTier = "flex"
		observeAdminWSTurn(ctx, &account, payload, result, nil)
		result.UpstreamResponseServiceTier = "priority"
		result.UpstreamResponseModel = "mismatch"
		observeAdminWSTurn(ctx, &account, payload, result, nil)
	}
	require.Equal(t, 2, tel.accountScores(group, []Account{account}, time.Now()).Items[0].OverallSampleCount)
}
