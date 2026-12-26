package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"bytes"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"io"
	"net/http/httptest"
)

type detectionMemorySettings struct {
	suspensions          map[int64]time.Time
	recoverAtReservation bool
	mu                   sync.Mutex
	values               map[string]string
	owners               map[int64]string
	sends                int
	lastLeaseTTL         time.Duration
}

func (m *detectionMemorySettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = m.values[key]
	}
	return values, nil
}

func (m *detectionMemorySettings) Set(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = value
	return nil
}

func (m *detectionMemorySettings) TryAcquire(_ context.Context, id int64, owner string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owners[id] != "" {
		return false, nil
	}
	if m.owners == nil {
		m.owners = make(map[int64]string)
	}
	m.owners[id] = owner
	m.lastLeaseTTL = ttl
	return true, nil
}

func (m *detectionMemorySettings) ActiveSuspensions(context.Context, []int64) (map[int64]time.Time, error) {
	return m.suspensions, nil
}

func (m *detectionMemorySettings) ActiveLeases(_ context.Context) (ChannelDetectionActiveLeases, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ChannelDetectionActiveLeases{Groups: maps.Clone(m.owners), Now: time.Now()}, nil
}

func (m *detectionMemorySettings) Holds(_ context.Context, id int64, owner string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owners[id] == owner, nil
}

func (m *detectionMemorySettings) Release(_ context.Context, id int64, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owners[id] == owner {
		delete(m.owners, id)
	}
	return nil
}

func (m *detectionMemorySettings) ReserveSend(_ context.Context, owner string, expected ChannelDetectionSnapshotGuard, id int64, _, limit int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owners[id] != owner || m.values[SettingKeyChannelDetectionFeature] != expected.Feature ||
		m.values[SettingKeyChannelDetectionConfig] != expected.Config || m.sends >= limit {
		return false, nil
	}
	m.sends++
	return true, nil
}

func (m *detectionMemorySettings) CompareAndSetSnapshot(_ context.Context, id int64, owner string, expected ChannelDetectionSnapshotGuard, next string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owners[id] != owner || m.values[SettingKeyChannelDetectionFeature] != expected.Feature ||
		m.values[SettingKeyChannelDetectionConfig] != expected.Config || m.values[SettingKeyChannelDetectionLatest] != expected.Snapshot {
		return false, nil
	}
	if expected.Recheck != nil && m.recoverAtReservation {
		delete(m.suspensions, expected.Recheck.AccountID)
	}
	if proof := expected.Recheck; proof != nil && !m.suspensions[proof.AccountID].Equal(*proof.RecheckUntil) {
		return false, ErrDetectionRecheckExpired
	}
	m.values[SettingKeyChannelDetectionLatest] = next
	return true, nil
}

func (m *detectionMemorySettings) SavePlan(_ context.Context, expected ChannelDetectionSnapshotGuard, nextConfig, nextSnapshot string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values[SettingKeyChannelDetectionFeature] != expected.Feature ||
		m.values[SettingKeyChannelDetectionConfig] != expected.Config ||
		m.values[SettingKeyChannelDetectionLatest] != expected.Snapshot {
		return false, nil
	}
	var snapshot channelDetectionSnapshot
	if err := json.Unmarshal([]byte(nextSnapshot), &snapshot); err != nil {
		return false, err
	}
	for id, since := range snapshot.ScheduleSince {
		if since.IsZero() {
			snapshot.ScheduleSince[id] = time.Now().UTC()
		}
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return false, err
	}
	m.values[SettingKeyChannelDetectionConfig] = nextConfig
	m.values[SettingKeyChannelDetectionLatest] = string(encoded)
	return true, nil
}

func (m *detectionMemorySettings) PublishSnapshot(ctx context.Context, owner string, expected ChannelDetectionSnapshotGuard, next string, groupID int64) (bool, error) {
	var snapshot channelDetectionSnapshot
	if err := json.Unmarshal([]byte(next), &snapshot); err != nil {
		return false, err
	}
	proof := snapshot.Proofs[groupID]
	now := time.Now().UTC()
	proof.CompletedAt = &now
	snapshot.Proofs[groupID] = proof
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return false, err
	}
	return m.CompareAndSetSnapshot(ctx, groupID, owner, expected, string(encoded))
}

type detectionTestGroups map[int64]*Group

func (g detectionTestGroups) GetGroup(_ context.Context, id int64) (*Group, error) {
	if group := g[id]; group != nil {
		return group, nil
	}
	return nil, ErrGroupNotFound
}

func (g detectionTestGroups) List(_ context.Context, _ pagination.PaginationParams) ([]Group, *pagination.PaginationResult, error) {
	groups := make([]Group, 0, len(g))
	for _, group := range g {
		groups = append(groups, *group)
	}
	return groups, &pagination.PaginationResult{Total: int64(len(groups))}, nil
}

func (detectionTestGroups) resolveGroupModelPolicies(context.Context, []*Group) error { return nil }
func (detectionTestGroups) validateSimpleModeGroupAccess(*Group) error                { return nil }

type detectionFixture struct {
	*ChannelDetection
	cfg       ChannelDetectionConfig
	storage   *detectionMemorySettings
	groupRows detectionTestGroups
}

func newDetectionFixture(t *testing.T) *detectionFixture {
	t.Helper()
	settings := &detectionMemorySettings{values: map[string]string{SettingKeyChannelDetectionFeature: "enable-one"}}
	groups := detectionTestGroups{
		1: {ID: 1, Name: "First", Status: StatusActive, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"gpt-6.2-sol"}}},
		2: {ID: 2, Name: "Second", Status: StatusActive, ModelAllowlist: GroupModelAllowlist{Models: []string{"claude-sonnet-5", "*"}}},
	}
	cfg := ChannelDetectionConfig{VisionConcurrency: new(1), Enabled: true, IntervalMinutes: 60, SuspendMinutes: new(1440), SuspensionEnabled: new(false), AutoConfirmMissingSVG: new(false), ProtectLastAccount: new(false), DailyAnchorTime: new(""), VisionReviewer: new(ChannelDetectionVisionConfig), PublicManualEnabled: new(false), PublicManualCooldownEnabled: new(false), PublicManualCooldownMinutes: new(60), Groups: []ChannelDetectionSelection{
		{GroupID: 1, Model: "gpt-6.2-sol"},
		{GroupID: 2, Model: "claude-sonnet-5"},
	}}
	svc := &ChannelDetection{
		settings: settings, groups: groups, directory: groups, coordinator: settings,
	}
	return &detectionFixture{ChannelDetection: svc, cfg: cfg, storage: settings, groupRows: groups}
}

func TestChannelDetectionValidationAndPause(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	config := s.cfg
	current, err := s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, ChannelDetectionConfig{VisionConcurrency: new(1), IntervalMinutes: 60, SuspendMinutes: new(1440), SuspensionEnabled: new(false), AutoConfirmMissingSVG: new(false), ProtectLastAccount: new(false), DailyAnchorTime: new(""), Groups: []ChannelDetectionSelection{}, VisionReviewer: new(ChannelDetectionVisionConfig), PublicManualEnabled: new(false), PublicManualCooldownEnabled: new(false), PublicManualCooldownMinutes: new(60)}, current)
	_, err = s.PublicGroups(ctx)
	require.ErrorIs(t, err, errDetectionDisabled)

	models, err := s.ModelOptions(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, []string{"claude-sonnet-5"}, models)
	for _, invalid := range []ChannelDetectionSelection{
		{GroupID: 2, Model: "*"},
		{GroupID: 1, Model: "claude-sonnet-5"},
	} {
		require.ErrorIs(t, s.Save(ctx, ChannelDetectionConfig{Enabled: true, IntervalMinutes: 60, Groups: []ChannelDetectionSelection{invalid}}), errDetectionModel)
	}
	require.NoError(t, s.Save(ctx, config))

	s.groupRows[1].ModelAllowlist.Models = nil
	config.Enabled = false
	require.NoError(t, s.Save(ctx, config))
	saved, err := s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, config, saved)
	config.Enabled = true
	require.NoError(t, s.Save(ctx, config))
	config.Groups = nil
	config.Enabled = false
	require.NoError(t, s.Save(ctx, config))
}

const testDetectionSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 480 360"><circle cx="50" cy="70" r="12" fill="#123456"/></svg>`

func TestChannelDetectionPelicanDeadline(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s := newDetectionFixture(t)
			s.cfg.Groups = s.cfg.Groups[:1]
			require.NoError(t, s.Save(ctx, s.cfg))
			calls := 0
			gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				deadline, ok := r.Context().Deadline()
				require.True(t, ok)
				require.Equal(t, 5*time.Minute, time.Until(deadline))
				if timeout {
					<-r.Context().Done()
					return
				}
				time.Sleep(299 * time.Second)
				require.NoError(t, r.Context().Err())
				writeDetectionSVG(t, w)
			})
			started := time.Now()
			s.tickAndWait(ctx, gateway)
			require.Equal(t, 1, calls)
			require.Equal(t, 320*time.Second, channelDetectionRoundTimeout)
			require.Equal(t, 380*time.Second, s.storage.lastLeaseTTL)
			groups, err := s.PublicGroups(ctx)
			require.NoError(t, err)
			require.Len(t, groups, 1)
			if timeout {
				require.Equal(t, 5*time.Minute, time.Since(started))
				require.Nil(t, groups[0].Sample)
				require.NotNil(t, groups[0].LatestReview)
				require.Equal(t, detectionReviewDetectionFailed, groups[0].LatestReview.Status)
			} else {
				require.NotNil(t, groups[0].Sample)
				require.Equal(t, "generated", groups[0].Sample.Pelican)
				require.Contains(t, groups[0].Sample.SVG, "<circle")
			}
		})
	}
}

func writeDetectionSVG(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	require.NoError(t, json.NewEncoder(w).Encode(gin.H{
		"status": "completed",
		"output": []gin.H{{"type": "message", "role": "assistant",
			"content": []gin.H{{"type": "output_text", "text": testDetectionSVG}}}},
	}))
}

func (s *detectionFixture) tickAndWait(ctx context.Context, gateway http.Handler) {
	s.worker, s.gateway = ctx, gateway
	s.tick(ctx)
	s.runs.Wait()
}

func TestChannelDetectionPublicGroupsSortByBaseRateStably(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.groupRows[1].RateMultiplier = 2
	s.groupRows[2].RateMultiplier = 0.5
	s.groupRows[3] = &Group{ID: 3, Name: "Third", Status: StatusActive, RateMultiplier: 0.5,
		ModelAllowlist: GroupModelAllowlist{Models: []string{"claude-sonnet-5"}}}
	s.cfg.Groups = append(s.cfg.Groups, ChannelDetectionSelection{GroupID: 3, Model: "claude-sonnet-5"})
	require.NoError(t, s.Save(ctx, s.cfg))

	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Equal(t, []ChannelDetectionPublicGroup{
		{Name: "Second", Model: "claude-sonnet-5"},
		{Name: "Third", Model: "claude-sonnet-5"},
		{Name: "First", Model: "gpt-6.2-sol"},
	}, groups)
	config, err := s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, s.cfg.Groups, config.Groups)
}

func TestChannelDetectionTickPersistsOnlyPublicEvidence(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	require.NoError(t, s.Save(ctx, s.cfg))

	sessions := make(map[string]bool)
	r := gin.New()
	r.POST("/v1/responses", func(c *gin.Context) {
		require.Empty(t, c.GetHeader("Authorization"))
		routing, ok := ChannelDetectionIngress(c.Request)
		require.True(t, ok)
		require.Zero(t, routing.ID)
		require.Zero(t, routing.UserID)
		require.Equal(t, int64(1), *routing.GroupID)
		session := c.GetHeader("Session_Id")
		require.NotEmpty(t, session)
		require.Equal(t, session, ChannelDetectionSessionID(c.Request.Context()))
		require.False(t, sessions[session])
		sessions[session] = true
		var body struct {
			Model string `json:"model"`
			Input string `json:"input"`
			Limit int    `json:"max_output_tokens"`
		}
		require.NoError(t, c.ShouldBindJSON(&body))
		require.Equal(t, "gpt-6.2-sol", body.Model)
		require.Equal(t, 4096, body.Limit)
		require.Equal(t, "Draw a recognizable pelican riding a bicycle. Return only one complete SVG with root <svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 480 360'>. Use under 40 shapes, only g/path/rect/circle/ellipse/line/polyline/polygon. Use numeric coordinates, d, points, solid hex/none fill and stroke, stroke-width, stroke-linecap, stroke-linejoin, opacity. Close every tag. No prose, Markdown, style/class, text, filters, references, embedded assets or animation.", body.Input)
		// The static drawing remains usable even if the model emits unsupported motion.
		_, err := fmt.Fprint(c.Writer, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg><circle r='12'><animate attributeName='r' begin='unsupported.click' from='12' to='20' dur='1s'/></circle></svg>"}]}]}`)
		require.NoError(t, err)
	})

	s.tickAndWait(ctx, r)
	require.Len(t, sessions, 1)
	require.Empty(t, s.storage.owners)
	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].Sample)
	require.Equal(t, "generated", groups[0].Sample.Pelican)
	require.Empty(t, groups[0].Sample.Subject)
	require.False(t, detectionSVGHasAnimation(groups[0].Sample.SVG))
	require.NotContains(t, groups[0].Sample.SVG, "<animate")
	require.Contains(t, groups[0].Sample.SVG, "<circle")
	public, err := json.Marshal(groups)
	require.NoError(t, err)
	for _, hidden := range []string{"api_key", "test-only", "raw-internal-error", "claimed-name", "attempted_at", "enable-one", "reasoning", "fingerprint"} {
		require.NotContains(t, string(public), hidden)
	}

	s.groupRows[1].ModelAllowlist.Models = nil
	s.groupRows[2].Status = StatusDisabled
	groups, err = s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Empty(t, groups)
	s.groupRows[1].ModelAllowlist.Models = []string{"gpt-6.2-sol"}
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, ""))
	_, err = s.PublicGroups(ctx)
	require.ErrorIs(t, err, errDetectionDisabled)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, "enable-two"))
	groups, err = s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].Sample)
	require.Equal(t, "generated", groups[0].Sample.Pelican)
}

func TestChannelDetectionPrivateScopeAndWireBudget(t *testing.T) {
	s := newDetectionFixture(t)
	ctx := context.Background()
	budget := &detectionRoundBudget{reserve: func(context.Context, *Group) (bool, error) { return true, nil }}
	forged := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6.2-sol"}`))
	forged.Header.Set("Authorization", "Bearer forged")
	forged.Header.Set("X-Expected-Group-ID", "1")
	_, ok := ChannelDetectionIngress(forged)
	require.False(t, ok)

	current := true
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		invalid := r.Clone(r.Context())
		invalid.URL.RawQuery = "internal=1"
		_, ok := ChannelDetectionIngress(invalid)
		require.False(t, ok)
		routing, ok := ChannelDetectionIngress(r)
		require.True(t, ok)
		require.Empty(t, routing.Key)
		_, ok = ChannelDetectionIngress(r)
		require.False(t, ok)

		account := detectionTestAccount(PlatformAnthropic)
		ctx := withDetectionAccountScope(r.Context(), &detectionAccountRepo{fresh: account}, account)
		out := func(path, body string) *http.Request {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://test.invalid"+path, bytes.NewBufferString(body))
			require.NoError(t, err)
			return req
		}
		require.ErrorIs(t, ReserveChannelDetectionSend(out("/v1/responses", `{ "input": "no cap" }`), account.ID), errDetectionOutputLimit)
		require.ErrorIs(t, ReserveChannelDetectionSend(out("/v1/messages", `{ "max_tokens":129 }`), account.ID), errDetectionOutputLimit)
		require.Zero(t, budget.sends)
		require.NoError(t, ReserveChannelDetectionSend(out("/v1/messages", `{ "max_tokens":128 }`), account.ID))
		require.NoError(t, ReserveChannelDetectionSend(out("/v1/responses", `{ "max_output_tokens":128, "store":false }`), account.ID))
		require.ErrorIs(t, ReserveChannelDetectionSend(out("/v1/responses", `{ "max_output_tokens":128 }`), account.ID), errDetectionBudget)
		require.Equal(t, 2, budget.sends)
		current = false
		require.False(t, ChannelDetectionDispatchAllowed(r.Context()))
		require.ErrorIs(t, ReserveChannelDetectionSend(out("/v1/responses", `{ "max_output_tokens":128 }`), account.ID), errDetectionDispatch)
		w.WriteHeader(http.StatusForbidden)
	})
	_, err := s.probe(ctx, handler, s.cfg.Groups[0], "scope test", 128, func(context.Context) bool { return current }, budget)
	require.ErrorIs(t, err, errDetectionDispatch)
	require.True(t, ChannelDetectionDispatchAllowed(ctx))
}

func TestChannelDetectionReadsLegacyConfigurationWithoutPublishingLegacySample(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	const oldConfig = `{"enabled":true,"interval_minutes":60,"revision":"legacy","groups":[{"group_id":1,"model":"gpt-6.2-sol","api_key_id":999}]}`
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionConfig, oldConfig))
	legacy := channelDetectionSnapshot{
		Feature: "enable-one", Revision: "legacy",
		Samples:     map[int64]*ChannelDetectionSample{1: {Pelican: "generated", SVG: testDetectionSVG}},
		AttemptedAt: map[int64]time.Time{1: time.Now().UTC()},
	}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))

	_, config, snapshot, err := s.state(ctx, true)
	require.NoError(t, err)
	require.Equal(t, oldConfig, config.stored)
	require.Contains(t, snapshot.AttemptedAt, int64(1))
	require.Equal(t, s.cfg.Groups[:1], config.Groups)
	public, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, public, 1)
	require.Nil(t, public[0].Sample)

	input := config.ChannelDetectionConfig
	input.IntervalMinutes++
	require.NoError(t, s.Save(ctx, input))
	require.NotContains(t, s.storage.values[SettingKeyChannelDetectionConfig], "api_key_id")
}

func TestChannelDetectionLeaseAndConfigurationChange(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	config := s.cfg
	config.Groups = config.Groups[:1]
	require.NoError(t, s.Save(ctx, config))
	started := make(chan struct{})
	canceled := make(chan struct{})
	done := make(chan struct{})
	gateway := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		upstream, release := detachUpstreamContext(r.Context())
		defer release()
		<-upstream.Done()
		close(canceled)
	})
	go func() {
		defer close(done)
		s.tickAndWait(ctx, gateway)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("probe did not start")
	}
	s.tick(ctx)
	_, _, snapshot, err := s.state(ctx, true)
	require.NoError(t, err)
	require.Contains(t, snapshot.AttemptedAt, int64(1))
	require.Empty(t, snapshot.Samples)
	config.Enabled = false
	require.NoError(t, s.Save(ctx, config))
	select {
	case <-canceled:
	case <-time.After(6 * time.Second):
		t.Fatal("configuration change did not cancel upstream")
	}
	<-done
	config.Enabled = true
	require.NoError(t, s.Save(ctx, config))
	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Nil(t, groups[0].Sample)
}

func TestChannelDetectionCaptureAndSVG(t *testing.T) {
	s := newDetectionFixture(t)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte(strings.Repeat("x", detectionCaptureLimit+1)))
		require.ErrorIs(t, err, errDetectionResponse)
		require.ErrorIs(t, r.Context().Err(), context.Canceled)
	})
	_, err := s.probe(context.Background(), h, s.cfg.Groups[0], "capture test", 128, detectionTestCurrent, &detectionRoundBudget{})
	require.ErrorIs(t, err, errDetectionResponse)
	require.Contains(t, sanitizeDetectionSVG("```svg\n"+testDetectionSVG+"\n```"), "<circle")
	require.Contains(t, sanitizeDetectionSVG(`<svg><circle cx="25%" cy="7e1" r=".5"/><polyline points="0,0 10,10 0,20"/></svg>`), "<polyline")
	for _, value := range []string{
		`<svg><script>alert(1)</script></svg>`,
		`<svg><image href="https://example.invalid"/></svg>`,
		`<svg><path d="M 0 0" onclick="alert(1)"/></svg>`,
		`<svg><circle r="1" fill="url(https://example.invalid)"/></svg>`,
		`<svg><rect width="1" style="fill:url(//example.invalid)"/></svg>`,
		`<svg><foreignObject><p>bad</p></foreignObject></svg>`,
		`<svg><circle xmlns="https://example.invalid" r="1"/></svg>`,
		`<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///secret">]><svg><g/></svg>`,
		`<svg><circle r="9999999"/></svg>`,
		`<svg><circle r="1,2"/></svg>`,
		`<svg><circle r="1 2"/></svg>`,
		`<svg><circle r="1..2"/></svg>`,
		`<svg><circle r="-1"/></svg>`,
		`<svg><rect width="50%%"/></svg>`,
		testDetectionSVG + testDetectionSVG,
	} {
		require.Empty(t, sanitizeDetectionSVG(value), value)
	}
}

func detectionTestCurrent(context.Context) bool { return true }

func TestChannelDetectionRevalidatesBeforeEveryDispatch(t *testing.T) {
	for _, kind := range []string{"manual allowlist", "automatic allowlist", "disabled group", "lease"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s := newDetectionFixture(t)
			s.cfg.Groups = s.cfg.Groups[:1]
			s.groupRows[1].ModelAllowlist.Enabled = kind == "automatic allowlist"
			require.NoError(t, s.Save(ctx, s.cfg))
			attempts := 0
			gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts++
				require.Equal(t, 1, attempts, "a second billable dispatch was made")
				_, ok := ChannelDetectionIngress(r)
				require.True(t, ok)
				w.WriteHeader(http.StatusBadGateway)
				switch kind {
				case "manual allowlist", "automatic allowlist":
					s.groupRows[1].ModelAllowlist.Models = nil
				case "disabled group":
					s.groupRows[1].Status = StatusDisabled
				case "lease":
					s.storage.mu.Lock()
					s.storage.owners[1] = "successor"
					s.storage.mu.Unlock()
				}
				require.False(t, ChannelDetectionDispatchAllowed(r.Context()), "retry rechecks the target")
			})
			s.tickAndWait(ctx, gateway)
			require.Equal(t, 1, attempts)
			_, _, latest, err := s.state(ctx, true)
			require.NoError(t, err)
			require.Empty(t, latest.Samples)
			require.Contains(t, latest.AttemptedAt, int64(1))
		})
	}
}

func TestChannelDetectionRevalidatesAfterGatewayAuth(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	require.NoError(t, s.Save(ctx, s.cfg))
	s.groupRows[1].ModelAllowlist.Enabled = false
	gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.groupRows[1].ModelAllowlist.Models = nil
		require.False(t, ChannelDetectionDispatchAllowed(r.Context()))
		require.ErrorIs(t, r.Context().Err(), context.Canceled)
		w.WriteHeader(http.StatusForbidden)
	})
	_, err := s.probe(ctx, gateway, s.cfg.Groups[0], "queued", 128, func(ctx context.Context) bool {
		_, err := s.probeGroup(ctx, s.cfg.Groups[0])
		return err == nil
	}, &detectionRoundBudget{})
	require.ErrorIs(t, err, errDetectionDispatch)
	require.True(t, ChannelDetectionDispatchAllowed(ctx), "ordinary requests have no internal marker")
}

// detectionLoopbackUpstream runs the real request builder and converter, and
// verifies the wire cap at the same interface used by the production transport.
type detectionLoopbackUpstream struct {
	client *http.Client
	url    string
}

func (u *detectionLoopbackUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	req = req.Clone(req.Context())
	parsed, err := http.NewRequest(req.Method, u.url+req.URL.Path, nil)
	if err != nil {
		return nil, err
	}
	req.URL = parsed.URL
	req, settle, err := PrepareChannelDetectionSend(req, accountID)
	if err != nil {
		return nil, err
	}
	response, err := u.client.Do(req)
	if settle != nil {
		settle(response)
	}
	return response, err
}

func (u *detectionLoopbackUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func TestChannelDetectionOpenAIAndAnthropicWireForwarding(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic, PlatformGemini} {
		t.Run(platform, func(t *testing.T) {
			s := newDetectionFixture(t)
			group := s.groupRows[1]
			group.Platform = platform
			model := s.cfg.Groups[0].Model
			var calls int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				if got := gjson.GetBytes(body, "model").String(); got != "upstream-model" {
					t.Errorf("mapped model = %q", got)
				}
				prompt := gjson.GetBytes(body, "input").String()
				if platform == PlatformAnthropic {
					content := gjson.GetBytes(body, "messages.0.content")
					prompt = content.String()
					if content.IsArray() {
						prompt = content.Get("0.text").String()
					}
				}
				if gjson.GetBytes(body, "instructions").Exists() || prompt != detectionPelicanPrompt {
					t.Error("expected only the drawing question without additional instructions")
				}
				if platform == PlatformOpenAI {
					if r.URL.Path != "/v1/responses" || gjson.GetBytes(body, "max_output_tokens").Int() != 4096 {
						t.Errorf("unexpected native wire request: %s %s", r.URL.Path, body)
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"id":"resp_probe","status":"completed","model":"upstream-model","usage":{"input_tokens":10,"output_tokens":5},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)
					return
				}
				if r.URL.Path != "/v1/messages" || gjson.GetBytes(body, "max_tokens").Int() != 4096 {
					t.Errorf("unexpected Anthropic wire request: %s %s", r.URL.Path, body)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				events := []string{
					`{"type":"message_start","message":{"id":"msg_probe","model":"upstream-model","content":[],"usage":{"input_tokens":10}}}`,
					`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
					`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
					`{"type":"content_block_stop","index":0}`,
					`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
					`{"type":"message_stop"}`,
				}
				for _, event := range events {
					_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", gjson.Get(event, "type").String(), event)
				}
			}))
			defer server.Close()

			upstream := &detectionLoopbackUpstream{client: server.Client(), url: server.URL}
			account := detectionTestAccount(platform)
			account.Credentials = map[string]any{
				"api_key": "fixture-upstream-key", "model_mapping": map[string]any{model: "upstream-model"},
			}
			repo := &detectionAccountRepo{fresh: account}
			if platform == PlatformOpenAI {
				account.Extra = map[string]any{
					openai_compat.ExtraKeyResponsesMode:      string(openai_compat.ResponsesSupportModeAuto),
					openai_compat.ExtraKeyResponsesSupported: true,
				}
			}
			gateway := gin.New()
			gateway.POST("/v1/responses", func(c *gin.Context) {
				key, ok := ChannelDetectionIngress(c.Request)
				require.True(t, ok)
				require.Empty(t, key.Key)
				require.Zero(t, key.ID)
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				requestmodel.ResetRequestBody(c.Request, body)
				ctx := c.Request.Context()
				if platform == PlatformOpenAI {
					svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, accountRepo: repo}
					_, err = svc.Forward(ctx, c, account, body)
				} else {
					svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream, accountRepo: repo}
					_, err = svc.ForwardAsResponses(ctx, c, account, body, nil)
				}
				if err != nil {
					c.Status(http.StatusBadGateway)
					if platform != PlatformGemini {
						t.Errorf("forwarding error: %v", err)
					}
				}
			})
			budget := &detectionRoundBudget{reserve: func(context.Context, *Group) (bool, error) { return true, nil }}
			answer, err := s.probe(context.Background(), gateway, s.cfg.Groups[0], detectionPelicanPrompt, detectionPelicanOutputLimit, detectionTestCurrent, budget)
			if platform == PlatformGemini {
				require.ErrorIs(t, err, errDetectionOutputLimit)
				require.Zero(t, calls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "ok", answer)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, budget.sends)
		})
	}
}

func TestChannelDetectionNativeResponsesTransient400Failover(t *testing.T) {
	const transient = `{"error":{"message":"Upstream service temporarily unavailable, please retry. Other lines were tried automatically and also failed; not related to your account.","type":"upstream_error"}}`
	for _, tc := range []struct {
		name, response string
		ordinary       bool
		failover       bool
		secondSucceeds bool
		safetyMark     bool
	}{
		{name: "switch and complete", response: transient, failover: true, secondSucceeds: true},
		{name: "two failures exhaust budget", response: transient, failover: true},
		{name: "ordinary request", response: transient, ordinary: true},
		{name: "wrong error type", response: `{"error":{"type":"invalid_request_error","message":"Upstream service temporarily unavailable, please retry"}}`},
		{name: "invalid parameter", response: `{"error":{"type":"upstream_error","message":"Invalid parameter max_output_tokens"}}`},
		{name: "echoed phrase", response: `{"error":{"type":"upstream_error","message":"Invalid input: Upstream service temporarily unavailable, please retry"}}`},
		{name: "cyber policy takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry","code":"cyber_policy"}}`},
		{name: "moderation rejection takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry","code":"moderation_blocked"}}`, safetyMark: true},
		{name: "nested safety refusal takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry"},"response":{"incomplete_details":{"reason":"content_filter"}}}`, safetyMark: true},
		{name: "context overflow takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry","code":"context_length_exceeded"}}`},
		{name: "nested context overflow takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry"},"response":{"error":{"code":"context_length_exceeded"}}}`},
		{name: "parameter error takes precedence", response: `{"error":{"type":"upstream_error","message":"Upstream service temporarily unavailable, please retry","param":"max_output_tokens"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetectionFixture(t)
			s.groupRows[1].Platform = PlatformOpenAI
			var physical atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				attempt := physical.Add(1)
				if attempt == 2 && req.Header.Get("Authorization") != "Bearer second-fixture-key" {
					t.Error("fallback must use the second account")
				}
				w.Header().Set("Content-Type", "application/json")
				if attempt == 2 && tc.secondSucceeds {
					_, _ = io.WriteString(w, `{"id":"resp_probe","status":"completed","model":"gpt-6.2-sol","usage":{"input_tokens":10,"output_tokens":5},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)
					return
				}
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()

			upstream := &detectionLoopbackUpstream{client: server.Client(), url: server.URL}
			repo := &detectionAccountRepo{}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, accountRepo: repo}
			gateway := gin.New()
			gateway.POST("/v1/responses", func(c *gin.Context) {
				if !tc.ordinary {
					_, ok := ChannelDetectionIngress(c.Request)
					require.True(t, ok)
				}
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				requestmodel.ResetRequestBody(c.Request, body)
				keys := []string{"first-fixture-key", "second-fixture-key", "third-fixture-key"}
				for i, key := range keys {
					account := detectionTestAccount(PlatformOpenAI)
					account.ID += int64(i)
					account.Credentials = map[string]any{
						"api_key": key, "pool_mode": true,
						"pool_mode_retry_status_codes": []any{float64(http.StatusBadRequest)},
					}
					account.Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: true}
					repo.fresh = account
					result, err := svc.Forward(c.Request.Context(), c, account, body)
					if tc.secondSucceeds && i == 1 {
						require.NoError(t, err)
						require.NotNil(t, result)
						return
					}
					require.Nil(t, result)
					if i == 2 {
						require.ErrorIs(t, err, errDetectionBudget)
						c.Status(http.StatusBadGateway)
						return
					}
					var failover *UpstreamFailoverError
					if !tc.failover {
						require.Error(t, err)
						require.False(t, errors.As(err, &failover))
						require.True(t, c.Writer.Written())
						if tc.name == "cyber policy takes precedence" {
							require.NotNil(t, GetOpsCyberPolicy(c))
						}
						if tc.safetyMark {
							require.NotNil(t, GetOpsOpenAISafety(c))
						}
						return
					}
					require.ErrorAs(t, err, &failover)
					require.Equal(t, http.StatusBadRequest, failover.StatusCode)
					require.True(t, failover.ShouldRetryNextAccount())
					require.False(t, failover.RetryableOnSameAccount)
					require.False(t, failover.ShouldReportAccountScheduleFailure())
					require.False(t, c.Writer.Written())
				}
			})
			if tc.ordinary {
				rec := httptest.NewRecorder()
				gateway.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/responses",
					strings.NewReader(`{"model":"gpt-6.2-sol","input":"hi","max_output_tokens":4096,"stream":false}`)))
				require.EqualValues(t, 1, physical.Load())
				return
			}
			budget := &detectionRoundBudget{reserve: func(context.Context, *Group) (bool, error) { return true, nil }}
			answer, err := s.probe(t.Context(), gateway, s.cfg.Groups[0], detectionPelicanPrompt, detectionPelicanOutputLimit, detectionTestCurrent, budget)
			if tc.secondSucceeds {
				require.NoError(t, err)
				require.Equal(t, "ok", answer)
			} else {
				require.ErrorIs(t, err, errDetectionHTTP)
			}
			wantSends := 1
			if tc.failover {
				wantSends = 2
			}
			require.Equal(t, wantSends, budget.sends)
			require.EqualValues(t, wantSends, physical.Load())
		})
	}
}

func TestChannelDetectionSingleRequestBoundsPhysicalRetries(t *testing.T) {
	for _, retries := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("%d_upstream_failures", retries), func(t *testing.T) {
			s := newDetectionFixture(t)
			account := detectionTestAccount(PlatformOpenAI)
			account.Credentials = map[string]any{"api_key": "fixture-wire-key"}
			repo := &detectionAccountRepo{fresh: account}
			var physical atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || !detectionWireLimits(r.URL.Path, body, 4096) || gjson.GetBytes(body, "max_output_tokens").Int() != 4096 {
					t.Errorf("incorrect output bound on physical request")
				}
				if int(physical.Add(1)) <= retries {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				writeDetectionSVG(t, w)
			}))
			defer server.Close()

			logical, reserved := 0, 0
			budget := &detectionRoundBudget{reserve: func(context.Context, *Group) (bool, error) {
				reserved++
				return true, nil
			}}
			wire := &detectionLoopbackUpstream{client: server.Client(), url: server.URL}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				logical++
				_, ok := ChannelDetectionIngress(r)
				require.True(t, ok)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				ctx := withDetectionAccountScope(r.Context(), repo, account)
				// Model a gateway retry on a transient failure at the real
				// transport boundary. A third call must be denied before HTTP.
				for range 3 {
					upstream, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+r.URL.Path, bytes.NewReader(body))
					require.NoError(t, err)
					upstream.Header.Set("Authorization", "Bearer fixture-wire-key")
					resp, err := wire.Do(upstream, "", account.ID, 1)
					if errors.Is(err, errDetectionBudget) {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					require.NoError(t, err)
					if resp.StatusCode == http.StatusServiceUnavailable {
						require.NoError(t, resp.Body.Close())
						continue
					}
					w.WriteHeader(resp.StatusCode)
					_, err = io.Copy(w, resp.Body)
					require.NoError(t, err)
					require.NoError(t, resp.Body.Close())
					return
				}
			})
			sample := s.runSample(context.Background(), handler, s.cfg.Groups[0], detectionTestCurrent, budget)
			want := min(retries+1, 2)
			require.Equal(t, 1, logical)
			require.Equal(t, want, reserved)
			require.EqualValues(t, want, physical.Load())
			proof, entered := budget.proof(channelDetectionRun{})
			require.True(t, entered)
			require.Equal(t, want, proof.Sends)
			if retries == 2 {
				require.Equal(t, "error", sample.Pelican)
			} else {
				require.Equal(t, "generated", sample.Pelican)
			}
		})
	}
}

func TestChannelDetectionReadsLegacySVGWithoutChangingStoredSnapshot(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	require.NoError(t, s.Save(ctx, s.cfg))
	feature, config, _, err := s.state(ctx, false)
	require.NoError(t, err)
	raw := fmt.Sprintf(`{"identity_version":1,"feature":%q,"revision":%q,"samples":{
		"1":{"reasoning":{"passed":3},"fingerprint":{"passed":2},"pelican_status":"generated","svg":%q},
		"2":{"pelican_status":"generated","svg":"<svg><circle r='1'/></svg><svg/>"}}
	}`, feature, config.Revision, testDetectionSVG)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, raw))
	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Equal(t, "generated", groups[0].Sample.Pelican)
	require.Contains(t, groups[0].Sample.SVG, "<circle")
	require.Nil(t, groups[1].Sample)
	values, err := s.storage.GetMultiple(ctx, []string{SettingKeyChannelDetectionLatest})
	require.NoError(t, err)
	require.Equal(t, raw, values[SettingKeyChannelDetectionLatest])
}

func TestChannelDetectionRejectsTruncatedOutput(t *testing.T) {
	s := newDetectionFixture(t)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"incomplete","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg><circle r='1'/>"}]}]}`)
	})
	sample := s.runSample(context.Background(), handler, s.cfg.Groups[0], detectionTestCurrent, &detectionRoundBudget{})
	require.Equal(t, "error", sample.Pelican)
	require.Empty(t, sample.SVG)
}
