package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const detectionQualityReviewSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50">
<g transform="translate(25 0)"><path fill="#e32119" d="M0 0 H40 V50 H0 Z"/></g></svg>`

func detectionQualityTestLines(count int) string {
	var lines strings.Builder
	for i := 1; i <= count; i++ {
		_, _ = fmt.Fprintf(&lines, `<line x1="1" y1="%d" x2="3" y2="%d" stroke="#000"/>`, i, i)
	}
	return lines.String()
}

func TestChannelDetectionQualityStructureRequiresIndependentSignals(t *testing.T) {
	short := `<path d="M1 1 H2"/>`
	lines := detectionQualityTestLines(13)
	long := `<path d="M1 1 ` + strings.Repeat("C1 1 2 2 3 3 ", 100) + `"/>`
	repeated := `<path d="M1 1 ` + strings.Repeat("2 2 3 3 ", 100) + `"/>`
	for _, tt := range []struct {
		name, contents, want string
	}{
		{"short path alone", short, "suspected"},
		{"short path and standalone line construction", short + lines, "obvious"},
		{"unstroked lines", short + strings.ReplaceAll(lines, ` stroke="#000"`, ""), "suspected"},
		{"lines with stroke none", short + strings.ReplaceAll(lines, "#000", "none"), "suspected"},
		{"degenerate lines", short + strings.ReplaceAll(lines, `x2="3"`, `x2="1"`), "suspected"},
		{"overlaid reversed lines", short + detectionQualityTestLines(7) + `<line stroke="#f00" x1="3" y1="1" x2="1" y2="1"/>`, "suspected"},
		{"source coordinates become subpixel", short + `<g transform="scale(.1)">` + lines + `</g>`, "suspected"},
		{"transparent line group", short + `<g opacity="0">` + lines + `</g>`, "suspected"},
		{"lines under defs", short + `<defs>` + lines + `</defs>`, "suspected"},
		{"detailed path and standalone line construction", long + lines, "suspected"},
		{"implicit path segments and standalone lines", repeated + lines, "suspected"},
		{"detailed path with curves", long, "normal"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svg := sanitizeDetectionSVG(`<svg>` + tt.contents + `</svg>`)
			require.NotEmpty(t, svg)
			require.Equal(t, tt.want, string(classifyDetectionStructure(svg)))
		})
	}
	huge := sanitizeDetectionSVG(`<svg viewBox="0 0 4800 3600">` + short + lines + `</svg>`)
	require.Equal(t, detectionQualitySuspected, classifyDetectionStructure(huge))
}

func TestChannelDetectionQualityRasterRespectsPathTransformAndAspectRatio(t *testing.T) {
	imageBytes, err := renderDetectionPNG(context.Background(), detectionQualityReviewSVG)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	require.Equal(t, height*2, width)
	require.LessOrEqual(t, width, 480)
	r, g, b, a := img.At(width/2, height/2).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
	require.Equal(t, uint32(65535), a)
	r, g, b, _ = img.At(width/10, height/2).RGBA()
	require.Equal(t, r, g)
	require.Equal(t, g, b)
}

func TestChannelDetectionQualityRasterRejectsExternalResourcesAndExcessiveTransform(t *testing.T) {
	for _, svg := range []string{
		`<svg><image href="https://example.com/picture.png"/></svg>`,
		`<svg><g transform="scale(10000)"><g transform="scale(10000)"><path d="M1 1 A1 1 0 0 1 2 2"/></g></g></svg>`,
		`<svg><defs><linearGradient id="fill"><stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#fff"/></linearGradient></defs><rect width="100" height="100" fill="url(#fill)"/></svg>`,
		`<svg><g transform="scale(2)"><path stroke="#000" d="M1 1 L3 3"/></g></svg>`,
		`<svg><path stroke="#000" d="M1 1 ` + strings.Repeat("L2 3 ", 500) + `"/></svg>`,
		`<svg>` + strings.Repeat(`<g opacity=".5"><rect width="10" height="10"/></g>`, detectionRasterMaxLayers+1) + `</svg>`,
	} {
		_, err := renderDetectionPNG(context.Background(), svg)
		require.Error(t, err)
	}
}

func TestChannelDetectionQualityRasterCompositesGroupOpacity(t *testing.T) {
	const svg = `<svg viewBox="0 0 100 100" opacity="0.5">
<g opacity="0.7"><rect width="50" height="100"/><rect x="30" width="45" height="100"/></g>
<rect x="60" width="20" height="100"/></svg>`
	imageBytes, err := renderDetectionPNG(context.Background(), svg)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	for _, pixel := range []struct{ x, gray int }{{15, 166}, {40, 166}, {65, 127}, {90, 255}} {
		r, g, b, a := img.At(img.Bounds().Dx()*pixel.x/100, img.Bounds().Dy()/2).RGBA()
		require.InDelta(t, pixel.gray, r>>8, 2, "x=%d", pixel.x)
		require.Equal(t, r, g)
		require.Equal(t, g, b)
		require.Equal(t, uint32(65535), a)
	}
}

func TestChannelDetectionQualityRejectsReviewerWithSchedulingRestrictions(t *testing.T) {
	selected := ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	for name, restrict := range map[string]func(*Account){
		"paused": func(a *Account) { a.Schedulable = false },
		"model cooldown": func(a *Account) {
			a.Extra[modelRateLimitsKey] = map[string]any{
				"review-model": map[string]any{"rate_limit_reset_at": time.Now().Add(time.Minute).Format(time.RFC3339)},
			}
		},
		"rate limited":    func(a *Account) { a.RateLimitResetAt = new(time.Now().Add(time.Minute)) },
		"overloaded":      func(a *Account) { a.OverloadUntil = new(time.Now().Add(time.Minute)) },
		"temporary block": func(a *Account) { a.TempUnschedulableUntil = new(time.Now().Add(time.Minute)) },
		"expired":         func(a *Account) { a.ExpiresAt, a.AutoPauseOnExpired = new(time.Now().Add(-time.Minute)), true },
		"quota":           func(a *Account) { a.Extra["quota_daily_limit"] = 10 },
		"RPM":             func(a *Account) { a.Extra["base_rpm"] = 10 },
		"window cost":     func(a *Account) { a.Extra["window_cost_limit"] = 10 },
	} {
		t.Run(name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
				Extra: map[string]any{}, Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			restrict(account)
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: account},
				upstream: detectionRoundTripFunc(nil),
			}
			_, err := reviewer.target(context.Background(), selected, []ChannelDetectionSelection{{GroupID: 1}})
			require.ErrorIs(t, err, errDetectionVisionConfig)
		})
	}
}

func TestChannelDetectionQualityRasterAppliesSingleArgumentScaleToBothAxes(t *testing.T) {
	svg := `<svg viewBox="0 0 100 100"><g transform="translate(10 10), scale(2)"><path fill="#e32119" d="M0 0 H20 V20 H0 Z"/></g></svg>`
	imageBytes, err := renderDetectionPNG(context.Background(), svg)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(imageBytes))
	require.NoError(t, err)
	x, y := img.Bounds().Dx()*35/100, img.Bounds().Dy()*35/100
	r, g, b, _ := img.At(x, y).RGBA()
	require.Greater(t, r, g)
	require.Greater(t, r, b)
}

func TestChannelDetectionQualityReviewerSendsOneBoundedImageAndAcceptsOnlyEnums(t *testing.T) {
	pngBytes, err := renderDetectionPNG(context.Background(), detectionQualityReviewSVG)
	require.NoError(t, err)
	for _, tt := range []struct {
		name, reply, want string
	}{
		{"valid", `{"choices":[{"finish_reason":"stop","message":{"content":"suspected"}}]}`, "suspected"},
		{"markup", `{"choices":[{"finish_reason":"stop","message":{"content":"**normal**"}}]}`, ""},
		{"too large", strings.Repeat(" ", 65537), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assertReviewRequest(t, r, pngBytes)
				_, _ = io.WriteString(w, tt.reply)
			}))
			defer upstream.Close()
			reviewer := channelDetectionVisionReviewer{upstream: detectionQualityTestUpstream{client: upstream.Client()}}
			result, err := reviewer.request(context.Background(), detectionVisionTarget{
				url: upstream.URL + "/v1/chat/completions", apiKey: "private-vision-key", model: "vision-only",
			}, pngBytes)
			require.Equal(t, int32(1), requests.Load())
			if tt.want == "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, string(result))
			}
		})
	}
}

func assertReviewRequest(t *testing.T, r *http.Request, pngBytes []byte) {
	t.Helper()
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer private-vision-key" {
		t.Error("review request has incorrect destination or authentication")
	}
	var request map[string]any
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
		return
	}
	messages, ok := request["messages"].([]any)
	if !ok || len(messages) != 1 || len(request) != 3 || request["model"] != "vision-only" {
		t.Errorf("unexpected review request envelope: %v", request)
		return
	}
	data, err := json.Marshal(messages)
	if err != nil || !bytes.Contains(data, []byte("data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngBytes))) ||
		!bytes.Contains(data, []byte("pelican")) || bytes.Contains(data, []byte("<svg")) {
		t.Error("review message must contain scoring instructions and rasterized PNG")
	}
}

type detectionQualityTestUpstream struct{ client *http.Client }

func (u detectionQualityTestUpstream) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if !HTTPUpstreamRedirectsDisabled(r.Context()) || r.GetBody != nil || IsChannelDetectionProbe(r.Context()) {
		return nil, errDetectionVisionRequest
	}
	return u.client.Do(r)
}

func TestChannelDetectionQualityWorkerPublishesReviewAndPreservesPreview(t *testing.T) {
	for _, tt := range []struct {
		name, svg, reply, status, final, source string
		requests                                int32
	}{
		{"structure short circuit", `<svg><path d="M0 0 L1 1"/>` + detectionQualityTestLines(13) + `</svg>`,
			"", "complete", "obvious", "structure", 0},
		{"vision overrides structure", detectionQualityReviewSVG,
			`{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`, "complete", "normal", "vision", 1},
		{"invalid vision", detectionQualityReviewSVG, `{"choices":[]}`, "review_failed", "", "", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			s := newDetectionFixture(t)
			s.cfg.Groups = s.cfg.Groups[:1]
			s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
			seedDetectionLegacyVision(t, s)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requests.Add(1)
				groups, err := s.PublicGroups(req.Context())
				if err != nil || len(groups) != 1 || groups[0].LatestReview == nil || groups[0].LatestReview.Status != "reviewing" {
					t.Errorf("review was not publicly reviewing during the upstream call: %v, %v", groups, err)
				}
				_, _ = io.WriteString(w, tt.reply)
			}))
			defer server.Close()
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
				Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			s.vision = channelDetectionVisionReviewer{customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }), accounts: detectionQualityTestAccounts{account: account}, slots: allowDetectionQualityTestSlot, upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				req.URL.Scheme = "http"
				req.URL.Host = strings.TrimPrefix(server.URL, "http://")
				return server.Client().Do(req)
			})}
			require.NoError(t, s.Save(ctx, s.cfg))
			s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(gin.H{"status": "completed", "output": []gin.H{{
					"type": "message", "role": "assistant", "content": []gin.H{{"type": "output_text", "text": tt.svg}},
				}}})
			}))
			require.Equal(t, tt.requests, requests.Load())
			groups, err := s.PublicGroups(ctx)
			require.NoError(t, err)
			require.Len(t, groups, 1)
			require.NotNil(t, groups[0].Sample)
			require.NotNil(t, groups[0].LatestReview)
			require.Equal(t, tt.status, string(groups[0].LatestReview.Status))
			require.Equal(t, tt.final, string(groups[0].LatestReview.Final))
			require.Equal(t, tt.source, string(groups[0].LatestReview.Source))
			require.Equal(t, groups[0].Sample.CheckedAt, groups[0].LatestReview.CheckedAt)
			public, err := json.Marshal(groups)
			require.NoError(t, err)
			for _, private := range []string{"review-model", "review-only-secret", "vision_failure", "invalid_response", "account_id"} {
				require.NotContains(t, string(public), private)
			}
		})
	}
}

type detectionQualityTestAccounts struct {
	account *Account
	groups  map[int64][]Account
}

func (a detectionQualityTestAccounts) GetByID(_ context.Context, id int64) (*Account, error) {
	if a.account.ID == id {
		return a.account, nil
	}
	return nil, ErrAccountNotFound
}

func (a detectionQualityTestAccounts) ListByGroup(_ context.Context, groupID int64) ([]Account, error) {
	return a.groups[groupID], nil
}

type detectionRoundTripFunc func(*http.Request) (*http.Response, error)

func (d detectionRoundTripFunc) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return d(req)
}

type detectionQualitySlotFunc func(context.Context, int64, int) (*AcquireResult, error)

func (f detectionQualitySlotFunc) AcquireAccountSlot(ctx context.Context, id int64, limit int) (*AcquireResult, error) {
	return f(ctx, id, limit)
}

var allowDetectionQualityTestSlot = detectionQualitySlotFunc(func(context.Context, int64, int) (*AcquireResult, error) {
	return &AcquireResult{Acquired: true, ReleaseFunc: func() {}}, nil
})

type detectionVisionTestRateRepo struct {
	AccountRepository
	accounts            detectionQualityTestAccounts
	cooldown, threshold time.Time
}

func (r *detectionVisionTestRateRepo) GetByID(ctx context.Context, id int64) (*Account, error) {
	return r.accounts.GetByID(ctx, id)
}

func (r *detectionVisionTestRateRepo) ListByGroup(ctx context.Context, id int64) ([]Account, error) {
	return r.accounts.ListByGroup(ctx, id)
}

func (r *detectionVisionTestRateRepo) SetRateLimitedIfUnchanged(_ context.Context, _ int64, _ time.Time, _, _ *time.Time, reset time.Time) (bool, error) {
	r.cooldown = reset
	return true, nil
}

func (r *detectionVisionTestRateRepo) SetTempUnschedulable(_ context.Context, _ int64, reset time.Time, _ string) error {
	r.threshold = reset
	return nil
}

func TestChannelDetectionQualityRateLimitAndUtilizationPolicy(t *testing.T) {
	for _, tt := range []struct {
		name, response          string
		threshold, wantCooldown bool
	}{
		{name: "retry after", response: `{"error":{"message":"rate limit exceeded"}}`, wantCooldown: true},
		{name: "request-scoped capacity shedding", response: `{"error":{"code":"server_is_overloaded","message":"server is overloaded"}}`},
		{name: "utilization threshold", threshold: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
				Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			if tt.threshold {
				account.Credentials[accountSchedulingThresholdCredentialKey] = 80
				account.Extra = map[string]any{
					"codex_7d_used_percent": 91.0,
					"codex_7d_reset_at":     time.Now().Add(time.Hour).Format(time.RFC3339),
				}
			}
			repo := &detectionVisionTestRateRepo{accounts: detectionQualityTestAccounts{account: account}}
			rateLimits := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			rateLimits.SetSettingService(NewSettingService(&panelRateLimitSettingRepo{}, &config.Config{}))
			var sends int
			reviewer := channelDetectionVisionReviewer{
				accounts: repo, rateLimits: rateLimits, slots: allowDetectionQualityTestSlot,
				upstream: detectionRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
					sends++
					return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": []string{"45"}},
						Body: io.NopCloser(strings.NewReader(tt.response))}, nil
				}),
			}
			now := time.Now()
			result, failure := reviewer.review(context.Background(), ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"},
				[]ChannelDetectionSelection{{GroupID: 1}}, detectionQualityReviewSVG, detectionTestCurrent)
			require.Empty(t, result)
			if tt.threshold {
				require.Zero(t, sends)
				require.False(t, repo.threshold.IsZero())
				require.Equal(t, detectionVisionAccount, failure)
			} else {
				require.Equal(t, 1, sends)
				require.Equal(t, detectionVisionRequest, failure)
			}
			if tt.wantCooldown {
				require.WithinDuration(t, now.Add(45*time.Second), repo.cooldown, time.Second)
			} else {
				require.True(t, repo.cooldown.IsZero())
			}
		})
	}
}

func TestChannelDetectionQualityRejectsDetectionAccountAndCopies(t *testing.T) {
	selected := ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	baseAccount := Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
	for _, tt := range []struct {
		name        string
		memberships []int64
		copyKey     string
		wantError   bool
	}{
		{"member", []int64{1}, "", true},
		{"same key on other account", nil, "review-only-secret", true},
		{"different key", nil, "generation-only-secret", false},
		{"belongs to other group", []int64{2}, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := baseAccount
			account.GroupIDs = tt.memberships
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: &account, groups: map[int64][]Account{
					1: {{ID: 22, Credentials: map[string]any{"api_key": tt.copyKey}}},
				}},
				upstream: detectionRoundTripFunc(nil),
			}
			target, err := reviewer.target(context.Background(), selected, []ChannelDetectionSelection{{GroupID: 1}})
			if tt.wantError {
				require.ErrorIs(t, err, errDetectionVisionConfig)
				require.Empty(t, target)
			} else {
				require.NoError(t, err)
				require.Equal(t, int64(99), target.accountID)
			}
		})
	}
}

func TestChannelDetectionQualityRequiresSlotAndRechecksAccount(t *testing.T) {
	for _, tt := range []struct {
		name    string
		slot    bool
		change  func(*Account)
		success bool
	}{
		{"busy", false, nil, false},
		{"credential changed", true, func(a *Account) { a.Credentials["api_key"] = "new-key" }, false},
		{"joined detection group", true, func(a *Account) { a.GroupIDs = []int64{1} }, false},
		{"unchanged", true, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Concurrency: 2,
				Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
			acquired, released, sent := 0, 0, 0
			reviewer := channelDetectionVisionReviewer{
				accounts: detectionQualityTestAccounts{account: account},
				slots: detectionQualitySlotFunc(func(_ context.Context, id int64, limit int) (*AcquireResult, error) {
					acquired++
					require.Equal(t, int64(99), id)
					require.Equal(t, 2, limit)
					if !tt.slot {
						return &AcquireResult{}, nil
					}
					return &AcquireResult{Acquired: true, ReleaseFunc: func() { released++ }}, nil
				}),
				upstream: detectionRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
					sent++
					if tt.change != nil {
						tt.change(account)
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`)),
					}, nil
				}),
			}
			result, failure := reviewer.review(context.Background(), ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"},
				[]ChannelDetectionSelection{{GroupID: 1}}, detectionQualityReviewSVG, detectionTestCurrent)
			if tt.slot {
				require.Equal(t, 1, sent)
				require.Equal(t, 1, released)
			} else {
				require.Zero(t, sent)
				require.Zero(t, released)
			}
			require.Equal(t, 1, acquired)
			if tt.success {
				require.Equal(t, detectionQualityNormal, result)
				require.Empty(t, failure)
			} else {
				require.Empty(t, result)
				require.Equal(t, detectionVisionAccount, failure)
			}
		})
	}
}

func TestChannelDetectionQualityDoesNotPublishSupersededReview(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{AccountID: 99, Model: "review-model"}
	seedDetectionLegacyVision(t, s)
	account := &Account{ID: 99, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": "https://example.com", "api_key": "review-only-secret"}}
	entered, release := make(chan struct{}), make(chan struct{})
	s.vision = channelDetectionVisionReviewer{customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }), accounts: detectionQualityTestAccounts{account: account}, slots: allowDetectionQualityTestSlot, upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		body := `{"choices":[{"finish_reason":"stop","message":{"content":"obvious"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	require.NoError(t, s.Save(ctx, s.cfg))
	s.worker, s.gateway = ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeDetectionSVG(t, w) })
	_, err := s.Trigger(ctx, 1)
	require.NoError(t, err)
	t.Cleanup(s.runs.Wait)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("visual review did not start")
	}
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{}
	require.NoError(t, s.Save(ctx, s.cfg))
	close(release)
	released = true
	s.runs.Wait()
	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].LatestReview)
	require.Equal(t, detectionReviewFailed, groups[0].LatestReview.Status)
	require.Empty(t, groups[0].LatestReview.Final)
	require.NotNil(t, groups[0].Sample)
}

func TestChannelDetectionQualityConfigChangeKeepsGeneratingRoundAndScheduleSlot(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.DailyAnchorTime = new("00:00")
	require.NoError(t, s.Save(ctx, s.cfg))
	_, _, snapshot, err := s.state(ctx, true)
	require.NoError(t, err)
	snapshot.ScheduleSince[1] = time.Now().Add(-48 * time.Hour)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(mustDetectionJSON(t, snapshot))))

	s.vision = channelDetectionVisionReviewer{accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
		customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }),
		upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			var request struct{ Model string }
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil || request.Model != "new-review-model" {
				t.Errorf("invalid model in review request, got %q, error %v", request.Model, err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`)),
			}, nil
		})}
	entered, release := make(chan struct{}), make(chan struct{})
	s.worker, s.gateway = ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		writeDetectionSVG(t, w)
	})
	s.tick(ctx)
	t.Cleanup(s.runs.Wait)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("scheduled generation did not start")
	}
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	slot := latest.LastSlot[1]
	require.False(t, slot.IsZero())
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Model: "new-review-model"}
	s.cfg.VisionAPIKey = "review-only-secret"
	require.NoError(t, s.Save(ctx, s.cfg))
	close(release)
	released = true
	s.runs.Wait()

	_, _, latest, err = s.state(ctx, true)
	require.NoError(t, err)
	require.Equal(t, slot, latest.LastSlot[1])
	require.NotNil(t, latest.Samples[1])
	require.NotNil(t, latest.Samples[1].Review)
	require.Equal(t, detectionQualityNormal, latest.Samples[1].Review.Final)
	require.Equal(t, detectionReviewVision, latest.Samples[1].Review.Source)
}

func seedDetectionLegacyVision(t *testing.T, s *detectionFixture) {
	t.Helper()
	stored := ChannelDetectionConfig{IntervalMinutes: 60, VisionReviewer: s.cfg.VisionReviewer}
	require.NoError(t, s.storage.Set(t.Context(), SettingKeyChannelDetectionConfig, string(mustDetectionJSON(t, stored))))
}
