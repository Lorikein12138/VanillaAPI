//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

const fixtureRefusalJSON = `{"id":"msg_stop","type":"message","role":"assistant","model":"claude-3-7-sonnet-20250219","content":[],"stop_reason":"refusal","stop_details":{"type":"refusal","category":"general_harms"},"usage":{"input_tokens":9,"output_tokens":2}}`

const fixtureRefusalStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_stop","type":"message","role":"assistant","model":"claude-3-7-sonnet-20250219","content":[],"usage":{"input_tokens":9,"output_tokens":0}}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"general_harms"}},"usage":{"output_tokens":2}}

`

func newRefusalTestContext(t *testing.T) (context.Context, *upstreamrefusal.Service) {
	t.Helper()
	server := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	rules := upstreamrefusal.NewService(redisClient)
	t.Cleanup(func() { require.NoError(t, rules.Close()) })
	ctx := context.WithValue(upstreamrefusal.WithService(context.Background(), rules), ctxkey.UserID, int64(17))
	settings := upstreamrefusal.DefaultConfig()
	settings.Mode = upstreamrefusal.ModeEnforce
	_, err := rules.SaveConfig(ctx, settings)
	require.NoError(t, err)
	return ctx, rules
}

func TestUpstreamRefusalAcrossAnthropicOutgoingPaths(t *testing.T) {
	const model = "claude-3-7-sonnet-20250219"
	for _, branch := range []string{"gateway standard", "gateway passthrough", "gateway chat", "gateway responses", "native messages", "native chat", "native responses", "antigravity relay"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s stream=%t", branch, stream), func(t *testing.T) {
				ctx, rules := newRefusalTestContext(t)
				group := int64(31)
				ctx = WithRefusalDispatchGroup(ctx, &group)
				protocol := "messages"
				if strings.HasSuffix(branch, "chat") {
					protocol = "chat/completions"
				} else if strings.HasSuffix(branch, "responses") {
					protocol = "responses"
				}
				payload := fmt.Sprintf(`{"model":%q,"max_tokens":32,"stream":%t,"messages":[{"role":"user","content":"hello"}]}`, model, stream)
				if protocol == "responses" {
					payload = fmt.Sprintf(`{"model":%q,"stream":%t,"input":"hello"}`, model, stream)
				}
				wire, contentType := fixtureRefusalJSON, "application/json"
				if stream || protocol != "messages" {
					wire, contentType = fixtureRefusalStream, "text/event-stream"
				}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/"+protocol, strings.NewReader(payload)).WithContext(ctx)
				bodies := &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{contentType}},
					Body:       io.NopCloser(strings.NewReader(wire)),
				}}
				cfg := &config.Config{Security: config.SecurityConfig{
					URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true},
				}}
				account := newAnthropicAPIKeyAccountForTest()
				if branch != "gateway passthrough" {
					delete(account.Extra, "anthropic_passthrough")
				}
				if strings.HasPrefix(branch, "native") {
					account.Platform = PlatformKimi
					account.Credentials["api_protocol"] = APIProtocolAnthropic
					account.Credentials["api_base_urls"] = map[string]any{APIProtocolAnthropic: "http://provider.test/prefix"}
					svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: bodies}
					var result *OpenAIForwardResult
					var err error
					switch protocol {
					case "messages":
						result, err = svc.ForwardAsAnthropic(ctx, c, account, []byte(payload), "", "")
					case "chat/completions":
						result, err = svc.ForwardAsChatCompletions(ctx, c, account, []byte(payload), "", "")
					case "responses":
						result, err = svc.forwardResponsesViaNativeAnthropic(ctx, c, account, []byte(payload), model)
					}
					require.NoError(t, err)
					require.NotNil(t, result)
				} else if branch == "antigravity relay" {
					account.Platform = PlatformAntigravity
					account.Type = AccountTypeUpstream
					svc := newAntigravityCompatService(config.GatewayConfig{}, bodies)
					result, err := svc.Forward(ctx, c, account, []byte(payload), false)
					require.NoError(t, err)
					require.NotNil(t, result)
				} else {
					svc := &GatewayService{cfg: cfg, httpUpstream: bodies, rateLimitService: &RateLimitService{}, deferredService: &DeferredService{}}
					var result *ForwardResult
					var err error
					switch protocol {
					case "messages":
						parsed := &ParsedRequest{Body: NewRequestBodyRef([]byte(payload)), Model: model, Stream: stream}
						result, err = svc.Forward(ctx, c, account, parsed)
					case "chat/completions":
						result, err = svc.ForwardAsChatCompletions(ctx, c, account, []byte(payload), nil)
					case "responses":
						result, err = svc.ForwardAsResponses(ctx, c, account, []byte(payload), nil)
					}
					require.NoError(t, err)
					require.NotNil(t, result)
				}
				require.Len(t, bodies.requests, 1, "the refusal must terminate the original attempt")
				require.True(t, strings.HasSuffix(bodies.requests[0].URL.Path, "/v1/messages"))
				require.Equal(t, http.StatusOK, rec.Code)
				if protocol == "messages" {
					require.Contains(t, rec.Body.String(), `"stop_reason":"refusal"`)
					require.Contains(t, rec.Body.String(), `"category":"general_harms"`)
				} else if protocol == "responses" {
					require.Contains(t, rec.Body.String(), `"status":"incomplete"`)
					require.Contains(t, rec.Body.String(), `"incomplete_details":{"reason":"content_filter"}`)
					require.NotContains(t, rec.Body.String(), `"status":"completed"`)
					if stream {
						require.Equal(t, 1, strings.Count(rec.Body.String(), "event: response.incomplete\n"))
					}
				} else {
					require.Equal(t, 1, strings.Count(rec.Body.String(), `"finish_reason":"content_filter"`))
					require.NotContains(t, rec.Body.String(), `"finish_reason":"stop"`)
				}
				require.Eventually(t, func() bool {
					active, _, err := rules.List(ctx, 0, 5)
					return err == nil && len(active) == 1 && active[0].Count == 1 && active[0].GroupID == group
				}, time.Second, 5*time.Millisecond)
			})
		}
	}
}

func TestUpstreamRefusalGatewaySchedulerSkipsOnlyEligibleCooledAccounts(t *testing.T) {
	ctx, rules := newRefusalTestContext(t)
	model := "claude-3-7-sonnet-20250219"
	sent := httptest.NewRequest(http.MethodPost, "https://example.test/v1/messages", nil)
	meta := &http.Response{StatusCode: http.StatusOK}
	rules.Observe(ctx, meta, sent, 17, 1, 0).JSON([]byte(fixtureRefusalJSON))
	repo := &mockAccountRepoForPlatform{
		accounts: []Account{
			{ID: 1, Platform: PlatformAnthropic, Priority: 1, Status: StatusActive, Schedulable: true},
			{ID: 2, Platform: PlatformAnthropic, Priority: 2, Status: StatusActive, Schedulable: true},
		},
		accountsByID: map[int64]*Account{},
	}
	for i := range repo.accounts {
		repo.accountsByID[repo.accounts[i].ID] = &repo.accounts[i]
	}
	cache := &mockGatewayCacheForPlatform{sessionBindings: map[string]int64{"refusal-sticky": 1}}
	svc := &GatewayService{cfg: testConfig(), accountRepo: repo, cache: cache}
	selected, err := svc.SelectAccountWithLoadAwareness(ctx, nil, "refusal-sticky", model, nil, "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, selected.Account.ID)
	rules.Observe(ctx, meta, sent, 17, 2, 0).JSON([]byte(fixtureRefusalJSON))
	_, err = svc.SelectAccountWithLoadAwareness(ctx, nil, "refusal-sticky", model, nil, "", 0)
	var limited *upstreamrefusal.Limited
	require.ErrorAs(t, err, &limited)
	require.Equal(t, upstreamrefusal.ScopeAccount, limited.Scope)
	require.Positive(t, limited.Seconds)
	_, err = svc.SelectAccountWithLoadAwareness(ctx, nil, "", model, map[int64]struct{}{2: {}}, "", 0)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.NotErrorAs(t, err, &limited)
	other := context.WithValue(ctx, ctxkey.UserID, int64(18))
	selected, err = svc.SelectAccountWithLoadAwareness(other, nil, "", model, nil, "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, selected.Account.ID)
}

func TestUpstreamRefusalOpenAIAdvancedSchedulerRechecksStalePoolBeforeReportingCooldown(t *testing.T) {
	const group int64 = 31
	for _, test := range []struct {
		name        string
		cooledValid bool
		backupValid bool
	}{
		{"valid cooled account and disabled backup", true, false},
		{"disabled cooled account and disabled backup", false, false},
		{"valid backup remains selectable", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, rules := newRefusalTestContext(t)
			sent := httptest.NewRequest(http.MethodPost, "https://example.test/v1/messages", nil)
			rules.Observe(ctx, &http.Response{StatusCode: http.StatusOK}, sent, 17, 1, group).JSON([]byte(fixtureRefusalJSON))
			groupID := group
			snapshotCooled := Account{
				ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
				Schedulable: true, Concurrency: 1, GroupIDs: []int64{group},
			}
			snapshotBackup := snapshotCooled
			snapshotBackup.ID = 2
			cooled, backup := snapshotCooled, snapshotBackup
			if !test.cooledValid {
				cooled.Status = StatusDisabled
			}
			if !test.backupValid {
				backup.Status = StatusDisabled
			}
			accountRepo := schedulerTestOpenAIAccountRepo{accounts: []Account{cooled, backup}}
			snapshot := &openAISnapshotCacheStub{
				snapshotAccounts: []*Account{&snapshotCooled, &snapshotBackup},
				accountsByID:     map[int64]*Account{1: &snapshotCooled, 2: &snapshotBackup},
			}
			var acquired []int64
			svc := &OpenAIGatewayService{
				accountRepo: accountRepo, cfg: &config.Config{RunMode: config.RunModeStandard},
				schedulerSnapshot:  &SchedulerSnapshotService{cache: snapshot},
				concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquiredIDs: &acquired}),
			}
			scheduler := &defaultOpenAIAccountScheduler{service: svc}
			ctx = withRefusalCandidates(ctx, &groupID)
			selected, _, _, _, err := scheduler.selectByLoadBalance(ctx, OpenAIAccountScheduleRequest{
				GroupID: &groupID, Platform: PlatformOpenAI, RequestedModel: "gpt-5.1",
			})
			require.NotContains(t, acquired, int64(1), "the cooled account is never acquired")
			err = refusalSelectionFailure(ctx, err, nil)
			if test.backupValid {
				require.NoError(t, err)
				require.EqualValues(t, 2, selected.Account.ID)
			} else if test.cooledValid {
				var limited *upstreamrefusal.Limited
				require.ErrorAs(t, err, &limited)
				require.Equal(t, upstreamrefusal.ScopeAccount, limited.Scope)
			} else {
				require.ErrorIs(t, err, ErrNoAvailableAccounts)
			}
		})
	}
}
