//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const rankingModel = "gpt-5.1"
const rankingBody = `{"model":"gpt-5.1","reasoning":{"effort":"xhigh"},"stream":true,"input":"private question"}`

func rankingContext(tel *adaptiveTelemetry, group int64) context.Context {
	ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST /v1/responses", "")
	return SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(rankingBody))
}

func rankingKey(ctx context.Context, acc *Account) adaptiveSampleKey {
	route, _ := gatewayAdaptiveRoute(ctx)
	model := adaptiveOpenAIModel(ctx, rankingModel, false)(acc)
	route.tier = adaptiveCandidateTier(ctx, route, acc, model)
	return adaptiveContextKey(ctx, route, acc, model)
}

// Settle the same protected attempt twice, as nested adapters may do.
func settleRankingSuccess(ctx context.Context, acc *Account, latency time.Duration) {
	ctx = protectAdaptiveSelection(ctx)
	ctx, o := beginAdaptiveObservation(ctx)
	o.first, o.calls, o.status = time.Now().Add(-latency), 1, 200
	observer := &upstreamResponseModelObserver{scoreFirst: o.first.Add(latency), scoreTerminal: true}
	result := &OpenAIForwardResult{Model: rankingModel, Stream: true}
	for range 2 {
		observeAdaptiveOpenAIResultWithObserver(ctx, o, acc, result, nil, observer)
	}
}

func TestAdaptiveRankingSelection(t *testing.T) {
	for _, mode := range []struct {
		name, advanced string
		batch          bool
	}{{"advanced", "true", true}, {"batch", "false", true}, {"simple", "false", false}} {
		t.Run(mode.name, func(t *testing.T) {
			for _, scenario := range []string{"verified", "five-protected", "six-protected", "probe", "probe-busy", "probe-wait", "cost", "model", "profit", "compact", "unknown", "sticky", "retry", "continuity", "guardian", "native", "disabled", "no-hash", "image", "media", "probe-failure", "probe-verified"} {
				t.Run(scenario, func(t *testing.T) {
					resetOpenAIAdvancedSchedulerSettingCacheForTest()
					t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
					group := int64(72)
					b, c := adaptiveTestAccount(12, PlatformOpenAI, 2), adaptiveTestAccount(13, PlatformOpenAI, 3)
					b.GroupIDs, c.GroupIDs = []int64{group}, []int64{group}
					cheap, paid := 0.18, 0.20
					b.RateMultiplier, c.RateMultiplier = &cheap, &paid
					if scenario == "model" {
						c.Credentials = map[string]any{"model_mapping": map[string]any{rankingModel: "gpt-5.2"}}
					}
					if scenario == "compact" {
						b.Extra = map[string]any{"openai_compact_supported": true}
					}
					cfg := &config.Config{}
					cfg.Gateway.OpenAIWS.LBTopK = 1
					cfg.Gateway.Scheduling.LoadBatchEnabled = mode.batch
					values := map[string]string{openAIAdvancedSchedulerSettingKey: mode.advanced}
					if scenario == "cost" {
						values[SettingKeyOpenAILowUpstreamRatePriorityEnabled] = "true"
						cfg.Gateway.OpenAIWS.SchedulerScoreWeights.UpstreamCost = 1
					}
					cache := &streamHealthBindingCache{schedulerTestGatewayCache: schedulerTestGatewayCache{sessionBindings: map[string]int64{}}}
					slots := &streamHealthConcurrency{}
					svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{b, c}}, cache: cache, cfg: cfg, concurrencyService: NewConcurrencyService(slots), rateLimitService: &RateLimitService{settingService: NewSettingService(&openAIAdvancedSchedulerSettingRepoStub{values: values}, cfg)}}
					tel := &adaptiveTelemetry{}
					ctx := rankingContext(tel, group)
					now := time.Now().Add(-time.Minute)
					n := 7
					probing := strings.HasPrefix(scenario, "probe")
					if probing {
						// Five moderate responses would reserve the existing V1 retest first.
						n = 4
					}
					for range n {
						tel.observe(rankingKey(ctx, &b), now, 16*time.Second, true)
					}
					tel.observe(rankingKey(ctx, &c), now, 3*time.Second, true)
					switch scenario {
					case "five-protected", "six-protected":
						for range 5 {
							settleRankingSuccess(ctx, &c, 3*time.Second)
						}
						if scenario == "six-protected" {
							settleRankingSuccess(ctx, &c, 4*time.Second)
						}
					case "probe", "probe-busy", "probe-wait":
					case "probe-failure":
						tel.observe(rankingKey(ctx, &c), now, 0, false)
					case "probe-verified":
						for range 8 {
							settleRankingSuccess(ctx, &c, 19*time.Second)
						}
					default:
						for range 3 {
							tel.observe(rankingKey(ctx, &c), now, 3*time.Second, true)
						}
					}
					if !probing {
						ctx = withoutAdaptiveExploration(ctx)
					}
					var excluded map[int64]struct{}
					hash := "private-session"
					want := b.ID
					switch scenario {
					case "verified", "six-protected", "probe":
						want = c.ID
					case "no-hash":
						hash, want = "", c.ID
					case "probe-busy":
						slots.deny = c.ID
					case "probe-wait":
						slots.rejectAcquire = true
					case "image":
						ctx = SetGatewayAdaptiveInput(ctx, []byte(strings.Replace(rankingBody, `"private question"`, `[{"role":"user","content":[{"type":"input_image","image_url":"x"}]}]`, 1)))
					case "media":
						ctx = SetGatewayAdaptiveInput(ctx, []byte(`{"modalities":["image"],`+rankingBody[1:]))
					case "unknown":
						cache.failKey = "openai:" + hash
					case "sticky":
						cache.sessionBindings["openai:"+hash] = b.ID
					case "retry":
						excluded = map[int64]struct{}{999: {}}
					case "continuity":
						ctx = protectAdaptiveSelection(ctx)
					case "guardian":
						ctx = context.WithValue(ctx, openAIGuardianParentAffinityContextKey{}, openAIGuardianParentAffinity{currentSessionHash: "parent"})
					case "native":
						ctx = WithGatewayAdaptiveUpstreamSession(ctx, http.Header{openCodeSessionHeader: {"opaque"}})
					case "profit":
						ctx = context.WithValue(ctx, openAIProfitControlGateCtxKey{}, &openAIProfitControlGate{groupID: group, platform: PlatformOpenAI, threshold: 0.19})
					case "disabled":
						ctx = context.Background()
					}
					var logs bytes.Buffer
					previous := slog.Default()
					slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
					defer slog.SetDefault(previous)
					selection, decision, err := svc.SelectAccountWithSchedulerForCapability(ctx, &group, "", hash, rankingModel, excluded, OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityResponses, scenario == "compact", false, scenario == "cost")
					require.NoError(t, err)
					if scenario == "probe-wait" {
						require.False(t, selection.Acquired)
						require.NotNil(t, selection.WaitPlan)
						require.Equal(t, b.ID, selection.WaitPlan.AccountID)
						require.Equal(t, c.ID, slots.attempts[0])
						require.Contains(t, logs.String(), `"waiting":true`)
						return
					}
					require.True(t, selection.Acquired)
					defer selection.ReleaseFunc()
					require.Equal(t, want, selection.Account.ID)
					require.Equal(t, want, decision.SelectedAccountID)
					if scenario == "probe-busy" {
						require.Equal(t, []int64{c.ID, b.ID}, slots.attempts)
						require.Contains(t, logs.String(), `"reason":"slot_or_eligibility_fallback"`)
						require.Contains(t, logs.String(), `"probe_id":13`)
						require.Contains(t, logs.String(), `"selected_id":12`)
					}
					if scenario == "verified" {
						require.Contains(t, logs.String(), `"reason":"first_output"`)
						require.Contains(t, logs.String(), `"preferred_id":13`)
						require.Contains(t, logs.String(), `"selected_id":13`)
					}
					require.NotContains(t, logs.String(), "private")
				})
			}
		})
	}
}

func TestAdaptiveRankingProtectedForward(t *testing.T) {
	group := int64(72)
	for _, op := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(op, func(t *testing.T) {
			tel := &adaptiveTelemetry{}
			account := adaptiveTestAccount(12, PlatformOpenAI, 1)
			account.GroupIDs = []int64{group}
			account.Credentials = map[string]any{"api_key": "test-key", "base_url": "https://upstream.example"}
			body := `{"conversation":"session",` + rankingBody[1:]
			payload := "data: " + `{"type":"response.output_text.delta","delta":"hello"}` + "\n\ndata: " + `{"type":"response.completed","response":{"model":"gpt-5.1","status":"completed"}}` + "\n\n"
			if op == "/v1/chat/completions" {
				account, _, _ = streamHealthFixture(group)
				body = `{"conversation":"session",` + streamHealthBody[1:]
				payload = "data: " + `{"model":"deepseek-v4-1-flash-economy","choices":[{"index":0,"delta":{"content":"hello"}}]}` + "\n\ndata: [DONE]\n\n"
			}
			ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST "+op, "")
			ctx = SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(body))
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, op, strings.NewReader(body)).WithContext(ctx)
			upstream := &adaptiveStreamTestUpstream{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(&firstReadDelay{Reader: strings.NewReader(payload)})}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			if op == "/v1/responses" {
				_, err := svc.Forward(ctx, c, &account, []byte(body))
				require.NoError(t, err)
			} else {
				_, err := svc.ForwardAsChatCompletions(ctx, c, &account, []byte(body), "", "")
				require.NoError(t, err)
				require.Len(t, tel.streamHealth.series, 1)
			}
			require.Empty(t, tel.series)
			require.Len(t, tel.protectedSeries, 1)
			for key := range tel.protectedSeries {
				require.Equal(t, 0.5, tel.rankingEvidence(key, time.Now()).success)
				if op == "/v1/responses" {
					require.Equal(t, rankingKey(ctx, &account), key)
				} else {
					require.Equal(t, streamHealthEconomyModel, key.model)
				}
			}
			require.Equal(t, 1, tel.accountScores(group, []Account{account}, time.Now()).Items[0].OverallSampleCount)
		})
	}
}

func TestAdaptiveRankingProtectedFailures(t *testing.T) {
	for _, mode := range []string{"503", "401", "429", "503-retry", "canceled", "reset", "disconnect", "truncated", "empty", "mismatch", "tier", "retry", "timeout", "oversize", "nonstream", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			tel := &adaptiveTelemetry{}
			ctx := protectAdaptiveSelection(rankingContext(tel, 72))
			ctx, o := beginAdaptiveObservation(ctx)
			a := adaptiveTestAccount(12, PlatformOpenAI, 1)
			a.GroupIDs = []int64{72}
			o.first, o.calls, o.status = time.Now().Add(-time.Second), 1, 200
			observer := &upstreamResponseModelObserver{scoreFirst: time.Now(), scoreTerminal: true}
			result := &OpenAIForwardResult{Model: rankingModel, Stream: true}
			var err error
			switch mode {
			case "503", "401", "429", "503-retry", "reset", "canceled", "timeout":
				o.status = 503
				if mode == "401" {
					o.status = 401
				}
				if mode == "429" {
					o.status = 429
				}
				observeAdaptiveHTTPFailure(ctx, o, &a, rankingModel, o.status)
				require.Empty(t, tel.protectedSeries)
				err = &UpstreamFailoverError{StatusCode: o.status, ConnectionResetBeforeOutput: mode == "reset"}
				result = nil
				if mode == "503-retry" {
					NotifyHTTPUpstreamRetry(ctx)
				}
				if mode == "canceled" {
					err = context.Canceled
				}
				if mode == "timeout" {
					err = context.DeadlineExceeded
				}
			case "disconnect":
				result.ClientDisconnect = true
			case "truncated":
				observer.scoreTerminal = false
			case "empty":
				observer.scoreFirst = time.Time{}
			case "mismatch":
				result.UpstreamResponseModel = "other"
			case "tier":
				result.UpstreamResponseServiceTier = "priority"
			case "retry":
				NotifyHTTPUpstreamRetry(ctx)
			case "oversize":
				observer.scoreFirst = o.first.Add(16 * time.Minute)
			case "nonstream":
				result.Stream = false
			case "duplicate":
				o.calls = 2
			}
			for range 2 {
				observeAdaptiveOpenAIResultWithObserver(ctx, o, &a, result, err, observer)
			}
			require.Empty(t, tel.series)
			if mode == "503" {
				e := tel.rankingEvidence(rankingKey(ctx, &a), time.Now())
				require.Equal(t, 0.5, e.weight)
				require.True(t, e.recentFailure)
				require.Equal(t, 1, tel.accountScores(72, []Account{a}, time.Now()).Items[0].OverallFailures)
			} else {
				require.Empty(t, tel.protectedSeries)
			}
		})
	}
}

func TestAdaptiveRankingEvidence(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for _, scenario := range []string{"fast", "slow", "none", "one", "two", "outlier", "close", "unreliable", "recovered", "group", "config", "size", "effort", "tier", "platform", "expired", "future", "score-only", "failed", "history"} {
		t.Run(scenario, func(t *testing.T) {
			tel := &adaptiveTelemetry{}
			ctx := rankingContext(tel, 72)
			route, _ := gatewayAdaptiveRoute(ctx)
			a, b, c := adaptiveTestAccount(11, PlatformOpenAI, 1), adaptiveTestAccount(12, PlatformOpenAI, 2), adaptiveTestAccount(13, PlatformOpenAI, 3)
			keyA, keyB, keyC := rankingKey(ctx, &a), rankingKey(ctx, &b), rankingKey(ctx, &c)
			count, latency := 4, 16*time.Second
			want := a.ID
			switch scenario {
			case "none":
				count = 0
			case "one":
				count = 1
			case "fast":
				latency = 2 * time.Second
			case "two":
				count, want = 2, c.ID
			case "slow":
				want = c.ID
			case "close":
				latency = 5 * time.Second
			case "outlier":
				count = 1
				tel.observe(keyA, now, 2*time.Second, true)
			case "unreliable":
				count, latency, want = 3, 2*time.Second, c.ID
				tel.observe(keyA, now, 0, false)
			case "group":
				keyC.groupID++
			case "config":
				c.Credentials = map[string]any{"base_url": "https://changed.example"}
			case "size":
				keyC.route.inputSize++
			case "tier":
				keyC.route.tier = "priority"
			case "effort":
				keyC.route.effort = "low"
			case "platform":
				c.Platform = PlatformDeepseek
				keyC.platform = PlatformDeepseek
			case "failed":
				tel.observe(keyC, now, 0, false)
			case "history":
				want = c.ID
			}
			for range count {
				tel.observe(keyA, now, latency, true)
			}
			for range 7 {
				tel.observe(keyB, now, 16*time.Second, true)
			}
			tel.observe(keyC, now, 3*time.Second, true)
			if scenario == "recovered" {
				tel.series[keyC].health.RecoveredAt = now.Add(-time.Second)
			}
			route.protected = true
			for i := range 6 {
				sample := adaptiveSample{at: now.Add(-time.Minute), success: true, latency: time.Duration(2+i%3) * time.Second}
				switch scenario {
				case "expired":
					sample.at = now.Add(-15 * time.Minute)
				case "future":
					sample.at = now.Add(time.Second)
				case "score-only":
					scoreKey := keyC
					scoreKey.scoreOnly = true
					tel.observe(scoreKey, now, sample.latency, true)
					continue
				case "history":
					tel.observe(keyC, now.Add(-6*time.Hour), sample.latency, true)
					continue
				}
				tel.observeProtected(ctx, route, keyC, sample)
			}
			route.protected = false
			pool := []*Account{&c, &b, &a}
			rankAdaptiveWithTelemetry(tel, route, pool, adaptiveAccount, adaptiveOpenAIModel(ctx, rankingModel, false), adaptiveAnyPeer, adaptiveProbeOptions[*Account]{ranking: true, scope: adaptiveProbeScope{groupID: 72}}, now, nil)
			require.Equal(t, want, pool[0].ID)
			if scenario == "slow" {
				require.Equal(t, []*Account{&c, &a, &b}, pool)
			}
		})
	}
}

func TestAdaptiveRankingConcurrentCapacity(t *testing.T) {
	tel := &adaptiveTelemetry{}
	ctx := rankingContext(tel, 72)
	a := adaptiveTestAccount(11, PlatformOpenAI, 1)
	b := adaptiveTestAccount(12, PlatformOpenAI, 2)
	key := rankingKey(ctx, &a)
	route := key.route
	route.protected = true
	now := time.Now()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				tel.observeProtected(ctx, route, key, adaptiveSample{at: now, latency: time.Second, success: true})
				rankAdaptivePool(withAdaptiveRanking(ctx, adaptiveBindingMiss, true), []*Account{&a, &b}, adaptiveAccount, adaptiveOpenAIModel(ctx, rankingModel, false), adaptiveAnyPeer, false)
			}
		})
	}
	wg.Wait()
	require.Equal(t, 4.0, tel.rankingEvidence(key, now).weight)
	for i := range adaptiveCapacity {
		other := key
		other.accountID = int64(i + 100)
		tel.observeProtected(ctx, route, other, adaptiveSample{at: now.Add(time.Second)})
	}
	require.Len(t, tel.protectedSeries, adaptiveCapacity)
	require.NotContains(t, tel.protectedSeries, key)
}

func TestAdaptiveRankingMinuteStore(t *testing.T) {
	store := &minuteLifecycleStore{}
	store.read = func(context.Context, time.Time, time.Time) ([]AdaptiveHistoryRecord, error) { return nil, nil }
	tel := newAdaptiveTelemetry(store)
	svc := &SettingService{adaptiveTelemetry: tel}
	a := adaptiveTestAccount(11, PlatformOpenAI, 1)
	ctx := rankingContext(tel, 72)
	settleRankingSuccess(ctx, &a, 3*time.Second)
	require.NoError(t, svc.StopGatewayAdaptiveHistory(context.Background()))
	require.Equal(t, 1, store.writes)
	require.Equal(t, 0.5, tel.rankingEvidence(rankingKey(ctx, &a), time.Now()).weight)
	require.Empty(t, tel.series)
	require.Empty(t, tel.scoreSeries)
}

func TestAdaptiveRankingProtectedToolMedia(t *testing.T) {
	for _, tc := range []struct {
		name, op, input string
		text            bool
	}{
		{"plain", "responses", `"input":[{"type":"function_call_output","output":[{"type":"input_text","text":"ok"}]}]`, true},
		{"image", "responses", `"input":[{"type":"function_call_output","output":[{"type":"input_image","image_url":"x"}]}]`, false},
		{"file", "responses", `"input":[{"type":"function_call_output","output":{"content":[{"type":"input_file","file_id":"x"}]}}]`, false},
		{"json", "responses", `"input":[{"type":"function_call_output","output":"[{\"type\":\"input_image\"}]"}]`, false},
		{"data", "responses", `"input":[{"type":"function_call_output","output":"data:image/png;base64,AQID"}]`, false},
		{"tool-result", "messages", `"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"image","source":{"type":"base64"}}]}]}]`, false},
		{"tool-text", "messages", `"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":"ok"}]}]}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := int64(72)
			tel := &adaptiveTelemetry{}
			a := adaptiveTestAccount(12, PlatformOpenAI, 1)
			ctx := WithGatewayAdaptiveIngress(context.Background(), &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: tel}, "POST /v1/"+tc.op, "")
			ctx = SetGatewayAdaptiveInput(WithGatewayAdaptiveProbeGroup(ctx, &group), []byte(`{"model":"gpt-5.1","stream":true,`+tc.input+`}`))
			route, _ := gatewayAdaptiveRoute(ctx)
			require.True(t, route.protected)
			settleRankingSuccess(ctx, &a, time.Second)
			require.Equal(t, tc.text, len(tel.protectedSeries) == 1)
			require.Empty(t, tel.series)
		})
	}
}
