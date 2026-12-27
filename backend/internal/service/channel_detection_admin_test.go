package service

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionAlternativeWithinGroupBudget(t *testing.T) {
	group := &Group{ID: 1, Platform: PlatformOpenAI, ProfitControlEnabled: true, RateMultiplier: 0.20}
	candidate := &Account{Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Type: AccountTypeAPIKey, RateMultiplier: new(0.12)}
	available := func(overrides ...float64) bool {
		pricing := &DetectionProfitPricing{UserRates: map[int64][]float64{group.ID: overrides}}
		limit, ok := DetectionAlternativeProfitLimit(group, 0.09, pricing, at(10, 0), at(11, 0))
		return ok && DetectionAlternativeAccountAvailable(t.Context(), candidate, "fixture-model", group, PlatformOpenAI, limit, "")
	}
	require.True(t, available())
	require.True(t, available(0.05), "a price already unavailable to the target must not block suspension")
	require.False(t, available(0.05, 0.10), "the second price would lose its only eligible account")
	require.False(t, available(0.09))
	require.False(t, available(math.NaN()))
	require.True(t, available(0.12))
	candidate.Credentials = map[string]any{"model_mapping": map[string]any{"other-model": "fixture-model"}}
	require.False(t, available())
	candidate.Credentials = map[string]any{"model_mapping": map[string]any{"fixture-model": "other-model"}}
	group.ProfitMinMargin, group.ProfitSafetyBuffer = 0.30, 0.10
	require.True(t, available(), "exactly at the margin and buffer threshold")
	candidate.RateMultiplier = new(0.1201)
	require.False(t, available())
	for _, rate := range []*float64{nil, new(-1.0), new(math.Inf(1)), new(math.NaN())} {
		candidate.RateMultiplier = rate
		require.False(t, available())
	}
	candidate.RateMultiplier = new(0.0)
	require.True(t, available())
	group.ProfitMinMargin = 0.90
	require.False(t, available())
	group.ProfitMinMargin, group.ProfitSafetyBuffer = 0, 0
	group.RateMultiplier = 0
	require.True(t, available())
	candidate.RateMultiplier = new(0.0001)
	require.False(t, available())
	group.RateMultiplier = 0.20
	for _, platform := range []string{PlatformOpenAI, PlatformGrok, PlatformAnthropic, PlatformGemini, PlatformAntigravity} {
		group.Platform = platform
		pricing := &DetectionProfitPricing{UserRates: map[int64][]float64{group.ID: {0.05, 0.15}}}
		limit, ok := DetectionAlternativeProfitLimit(group, 0.09, pricing, at(10, 0), at(11, 0))
		require.True(t, ok, platform)
		require.Equal(t, 0.15, limit, platform)
	}
	group.Platform = PlatformComposite
	_, ok := DetectionAlternativeProfitLimit(group, 0.09, nil, at(10, 0), at(11, 0))
	require.False(t, ok)
}

func TestChannelDetectionAlternativePeakWindow(t *testing.T) {
	group := newPeakGroup(true, "10:00", "11:00", 2)
	group.Platform, group.ProfitControlEnabled, group.RateMultiplier = PlatformOpenAI, true, 0.10
	limit, ok := DetectionAlternativeProfitLimit(group, 0.09, nil, at(10, 15), at(11, 0))
	require.True(t, ok)
	require.Equal(t, 0.20, limit)
	limit, ok = DetectionAlternativeProfitLimit(group, 0.09, nil, at(10, 15), at(11, 1))
	require.True(t, ok)
	require.Equal(t, 0.10, limit)
	pricing := &DetectionProfitPricing{UserRates: map[int64][]float64{group.ID: {0.05}}}
	limit, ok = DetectionAlternativeProfitLimit(group, 0.09, pricing, at(9, 59), at(11, 1))
	require.True(t, ok)
	require.Equal(t, 0.10, limit)
	group.PeakRateMultiplier = 0.5
	limit, ok = DetectionAlternativeProfitLimit(group, 0.04, nil, at(9, 59), at(11, 1))
	require.True(t, ok)
	require.Equal(t, 0.05, limit, "the entire discounted interval is inside the suspension")
	limit, ok = DetectionAlternativeProfitLimit(group, 0.04, nil, at(9, 59), time.Time{})
	require.True(t, ok)
	require.Equal(t, 0.10, limit, "a recheck uses the current default only")
}

func TestChannelDetectionFallbackPricing(t *testing.T) {
	group := &Group{ID: 1, Platform: PlatformAnthropic, ProfitControlEnabled: true, RateMultiplier: 0.20, ProfitMinMargin: 0.20}
	entry := newPeakGroup(true, "10:00", "11:00", 0.5)
	entry.ID, entry.RateMultiplier = 2, 0.25
	pricing := &DetectionProfitPricing{FallbackSources: map[int64][]*Group{group.ID: {entry}}}
	limit, ok := DetectionAlternativeProfitLimit(group, 0.09, pricing, at(9, 59), at(10, 1))
	require.True(t, ok)
	require.InDelta(t, 0.10, limit, 1e-9, "entry peak factor and destination margin")
	entry.RateMultiplier = 0.05
	limit, ok = DetectionAlternativeProfitLimit(group, 0.09, pricing, at(9, 59), at(10, 1))
	require.True(t, ok)
	require.InDelta(t, 0.16, limit, 1e-9, "the target cannot serve the discounted entry at either price")
}

func TestChannelDetectionAlternativeAccountEligibility(t *testing.T) {
	ctx := context.Background()
	group := &Group{Platform: PlatformOpenAI, RateMultiplier: 1}
	candidate := &Account{Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Type: AccountTypeAPIKey, RateMultiplier: new(0.5)}
	available := func(model, thresholds string) bool {
		limit, ok := DetectionAlternativeProfitLimit(group, 1, nil, time.Now(), time.Time{})
		return ok && DetectionAlternativeAccountAvailable(ctx, candidate, model, group, PlatformOpenAI, limit, thresholds)
	}
	require.True(t, available("fixture-model", ""))
	group.RequirePrivacySet = true
	require.False(t, available("fixture-model", ""), "a backup without privacy confirmation is not schedulable")
	candidate.Extra = map[string]any{"privacy_mode": PrivacyModeTrainingOff}
	require.True(t, available("fixture-model", ""))
	group.RequirePrivacySet = false
	reset := time.Now().Add(time.Hour).Format(time.RFC3339)
	candidate.Extra = map[string]any{"model_rate_limits": map[string]any{"fixture-model": map[string]any{"rate_limit_reset_at": reset}}}
	require.False(t, available("fixture-model", ""))
	require.True(t, available("another-model", ""))
	candidate.Extra = map[string]any{"codex_7d_used_percent": 90.0, "codex_7d_reset_at": reset}
	require.False(t, available("fixture-model", `{"openai":80}`))
	require.True(t, available("fixture-model", `{"openai":95}`))
	group.ProfitControlEnabled = true
	require.True(t, available("fixture-model", ""))
	candidate.RateMultiplier = new(2.0)
	require.False(t, available("fixture-model", ""))
	group.ProfitControlEnabled = false
	group.Platform = PlatformComposite
	candidate.Platform = PlatformGrok
	require.False(t, available("fixture-model", ""), "a different composite platform cannot guarantee route availability")
	group.Platform = PlatformAnthropic
	candidate = &Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{"mixed_scheduling": true}}
	require.False(t, available("claude-unknown-model", ""))
	require.True(t, available("claude-sonnet-4-5", ""))
	candidate = &Account{Platform: PlatformAnthropic, Type: AccountTypeBedrock, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"aws_region": "us-east-1"}}
	require.False(t, available("claude-3-5-sonnet-20241022", ""))
	require.True(t, available("claude-sonnet-4-5", ""))
}

func TestChannelDetectionRecheckCompositeAlias(t *testing.T) {
	ctx := t.Context()
	group := &Group{ID: 1, Platform: PlatformComposite, ModelAllowlist: GroupModelAllowlist{Models: []string{"fixture-alias"}}}
	route := CompositeModelRoute{GroupID: 1, Enabled: true, MatchType: CompositeRouteMatchExact, PublicModel: "fixture-alias", UpstreamModel: "deepseek-chat", TargetPlatform: PlatformDeepseek, Endpoint: CompositeRouteEndpointResponses}
	repo := compositeRouteRepoStub{routes: []CompositeModelRoute{route}}
	model, err := DetectionRecheckModel(ctx, repo, group.ID, route.PublicModel, PlatformDeepseek)
	require.NoError(t, err)
	require.Equal(t, route.UpstreamModel, model)
	for _, id := range []int64{1, 2} {
		candidate := &Account{ID: id, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"model_mapping": map[string]any{"deepseek-chat": "deepseek-chat"}}}
		require.False(t, DetectionAlternativeAccountAvailable(ctx, candidate, route.PublicModel, group, PlatformDeepseek, 1, ""))
		require.True(t, DetectionAlternativeAccountAvailable(ctx, candidate, model, group, PlatformDeepseek, 1, ""))
	}
	model, err = DetectionRecheckModel(ctx, repo, group.ID, route.PublicModel, PlatformOpenAI)
	require.NoError(t, err)
	require.Empty(t, model, "a route to a different platform is not interchangeable")
}

func TestChannelDetectionMarkObviousUsesCurrentSampleCAS(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	require.NoError(t, s.Save(ctx, s.cfg))
	_, config, latest, _, err := s.actionSelection(ctx, 1, true)
	require.NoError(t, err)
	const sampleID = "2cfb25be-f231-412a-a1d6-7aa1df2b2be1"
	if latest.Samples == nil {
		latest.Samples = make(map[int64]*ChannelDetectionSample)
	}
	latest.Proofs = make(map[int64]ChannelDetectionProof)
	const historicalSVG = `<svg><circle r="12"><animate attributeName="r" from="12" to="20" dur="1s"/></circle></svg>`
	latest.Samples[1] = &ChannelDetectionSample{CheckedAt: time.Now().UTC(), Pelican: "generated", Subject: detectionCrocodileSubject, SVG: historicalSVG,
		Review:         &ChannelDetectionReview{CheckedAt: time.Now().UTC(), Status: detectionReviewReviewing},
		VisionEvidence: &detectionVisionEvidence{}, VisionFailure: detectionVisionTimeout}
	latest.Proofs[1] = ChannelDetectionProof{SampleID: sampleID}
	latest.Images = map[int64]channelDetectionImage{1: {Model: "gpt-6.2-sol", ChannelDetectionSample: *latest.Samples[1]}}
	// Normal publication stores the drawing only in Images.
	latest.Samples[1].SVG = ""
	encoded, err := json.Marshal(latest)
	require.NoError(t, err)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(encoded)))

	groups, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].Sample)
	require.Equal(t, detectionCrocodileSubject, groups[0].Sample.Subject)
	require.True(t, detectionSVGHasAnimation(groups[0].Sample.SVG))

	review, err := s.MarkObvious(ctx, 1, "gpt-6.2-sol", sampleID)
	require.NoError(t, err)
	require.Equal(t, detectionReviewComplete, review.Status)
	require.Equal(t, detectionQualityObvious, review.Final)
	require.Equal(t, detectionReviewManual, review.Source)
	// A retry is idempotent and does not create another conclusion.
	retry, err := s.MarkObvious(ctx, 1, "gpt-6.2-sol", sampleID)
	require.NoError(t, err)
	require.Equal(t, review, retry)

	_, _, stored, err := s.state(ctx, true)
	require.NoError(t, err)
	require.Equal(t, detectionReviewManual, stored.Samples[1].Review.Source)
	require.NotNil(t, stored.Samples[1].VisionEvidence)
	require.Equal(t, detectionVisionTimeout, stored.Samples[1].VisionFailure)
	_ = config
}

func TestChannelDetectionMarkObviousRejectsMissingFailedStaleAndBusySamples(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		pelican   string
		sampleID  string
		model     string
		busy      bool
		wantError error
	}{
		{name: "missing", wantError: ErrDetectionChanged},
		{name: "failed", pelican: "error", sampleID: "sample", wantError: ErrDetectionChanged},
		{name: "stale drawing", pelican: "generated", sampleID: "sample", wantError: ErrDetectionChanged},
		{name: "stale sample", pelican: "generated", sampleID: "new", wantError: ErrDetectionChanged},
		{name: "stale model", pelican: "generated", sampleID: "sample", model: "other", wantError: ErrDetectionChanged},
		{name: "busy", pelican: "generated", sampleID: "sample", busy: true, wantError: ErrDetectionBusy},
		{name: "vision review pending", pelican: "generated", sampleID: "sample", wantError: ErrDetectionBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetectionFixture(t)
			s.cfg.Groups = s.cfg.Groups[:1]
			require.NoError(t, s.Save(ctx, s.cfg))
			_, _, latest, _, err := s.actionSelection(ctx, 1, true)
			require.NoError(t, err)
			if latest.Samples == nil {
				latest.Samples = make(map[int64]*ChannelDetectionSample)
			}
			latest.Proofs = make(map[int64]ChannelDetectionProof)
			if tc.pelican != "" {
				latest.Samples[1] = &ChannelDetectionSample{CheckedAt: time.Now().UTC(), Pelican: tc.pelican, SVG: testDetectionSVG}
				latest.Proofs[1] = ChannelDetectionProof{SampleID: "sample"}
				if tc.name == "stale drawing" {
					latest.rememberImage(s.cfg.Groups[0], latest.Samples[1])
					latest.Samples[1].SVG = ""
					latest.Samples[1].CheckedAt = latest.Samples[1].CheckedAt.Add(time.Minute)
				}
			}
			encoded, err := json.Marshal(latest)
			require.NoError(t, err)
			require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(encoded)))
			if tc.busy {
				s.storage.owners = map[int64]string{1: "existing"}
			}
			if tc.name == "vision review pending" {
				latest.Samples[1].VisionJob = &detectionVisionJob{ID: "vision-job"}
				encoded, err = json.Marshal(latest)
				require.NoError(t, err)
				require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(encoded)))
			}
			_, err = s.MarkObvious(ctx, 1, func() string {
				if tc.model != "" {
					return tc.model
				}
				return "gpt-6.2-sol"
			}(), tc.sampleID)
			require.ErrorIs(t, err, tc.wantError)
		})
	}
}

func TestChannelDetectionManualRoundUsesLeaseAndWorkerContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newDetectionFixture(t)
		started := make(chan struct{})
		resume := make(chan struct{})
		var questionCalls int
		var checkedModel string
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if detectionBindingFromContext(req.Context()).selection.GroupID == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			questionCalls++
			checkedModel = detectionBindingFromContext(req.Context()).selection.Model
			if questionCalls == 1 {
				close(started)
				<-resume
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		synctest.Wait() // the first automatic tick saw the plan disabled
		require.NoError(t, s.Save(context.Background(), s.cfg))
		_, config, latest, err := s.state(context.Background(), true)
		require.NoError(t, err)
		for _, group := range config.Groups {
			latest.AttemptedAt[group.GroupID] = time.Now()
		}
		latest.Samples[1] = &ChannelDetectionSample{CheckedAt: time.Now(), Pelican: "generated", SVG: testDetectionSVG}
		oldSample := *latest.Samples[1]
		latest.Proofs = map[int64]ChannelDetectionProof{1: {SampleID: "previous-sample"}}
		data, err := json.Marshal(latest)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(context.Background(), SettingKeyChannelDetectionLatest, string(data)))

		request, disconnect := context.WithCancel(context.Background())
		sampleID, err := s.Trigger(request, 1)
		require.NoError(t, err)
		require.NotEmpty(t, sampleID)
		<-started
		disconnect()
		_, err = s.Trigger(context.Background(), 1)
		require.ErrorIs(t, err, ErrDetectionBusy)
		s.tick(context.Background())
		cards, err := s.AdminGroups(context.Background())
		require.NoError(t, err)
		require.Equal(t, "running", cards[0].TriggerState)
		require.Equal(t, "idle", cards[1].TriggerState)
		_, err = s.Trigger(context.Background(), 2)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, "previous-sample", cards[0].SampleID)

		public, err := s.PublicGroups(context.Background())
		require.NoError(t, err)
		publicJSON, err := json.Marshal(public)
		require.NoError(t, err)
		require.NotContains(t, string(publicJSON), "trigger_state")
		require.NotContains(t, string(publicJSON), "sample_id")
		require.NotContains(t, string(publicJSON), "scope_version")
		require.NotContains(t, string(publicJSON), "account_id")
		close(resume)
		synctest.Wait()
		require.Equal(t, 1, questionCalls)
		require.Equal(t, "gpt-6.2-sol", checkedModel)
		cards, err = s.AdminGroups(context.Background())
		require.NoError(t, err)
		require.Equal(t, "no_send", cards[0].TriggerState)
		require.True(t, oldSample.CheckedAt.Equal(cards[0].Sample.CheckedAt))
		require.Equal(t, sampleID, cards[0].SampleID)
		require.Equal(t, "untested", cards[0].Latest.Pelican)
		require.Nil(t, cards[0].Confirmation)
		require.NoError(t, s.Stop(context.Background()))
	})
}

type detectionShutdownCAS struct {
	*detectionMemorySettings
	committed  chan struct{}
	resume     chan struct{}
	beforeUndo func(ChannelDetectionSnapshotGuard) error
	calls      int
}

func (m *detectionShutdownCAS) CompareAndSetSnapshot(ctx context.Context, id int64, owner string, guard ChannelDetectionSnapshotGuard, next string) (bool, error) {
	m.calls++
	switch m.calls {
	case 1:
		applied, err := m.detectionMemorySettings.CompareAndSetSnapshot(ctx, id, owner, guard, next)
		if applied {
			close(m.committed)
			<-m.resume
		}
		return applied, err
	case 2:
		if err := m.beforeUndo(guard); err != nil {
			return false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return m.detectionMemorySettings.CompareAndSetSnapshot(ctx, id, owner, guard, next)
}

func TestChannelDetectionShutdownRetractsCommittedAdmission(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		automatic, previouslyAttempted bool
	}{
		{name: "first_manual_attempt"},
		{name: "first_automatic_attempt", automatic: true},
		{name: "prior_automatic_attempt", automatic: true, previouslyAttempted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				s := newDetectionFixture(t)
				if tc.automatic {
					s.cfg.DailyAnchorTime = new("08:00")
					s.cfg.IntervalMinutes = 1440
				}
				coord := &detectionShutdownCAS{
					detectionMemorySettings: s.storage, committed: make(chan struct{}), resume: make(chan struct{}),
				}
				s.coordinator = coord
				gatewayCalls := 0
				s.Start(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { gatewayCalls++ }))
				synctest.Wait() // Let startup tick see the disabled plan.
				require.NoError(t, s.Save(ctx, s.cfg))
				_, plan, latest, err := s.state(ctx, true)
				require.NoError(t, err)
				prior := time.Now().UTC().Add(-time.Hour)
				if tc.previouslyAttempted {
					latest.AttemptedAt[1] = prior
					latest.LastSlot = map[int64]time.Time{1: time.Now().UTC().Add(-48 * time.Hour)}
				}
				if tc.automatic {
					delete(latest.ScheduleSince, 1)
				}
				latest.Samples[1] = &ChannelDetectionSample{CheckedAt: prior, Pelican: "generated", SVG: testDetectionSVG}
				latest.Proofs = map[int64]ChannelDetectionProof{1: {SampleID: "existing"}}
				latest.NoSend = map[int64]bool{1: true}
				latest.RunningByGroup[2] = channelDetectionRun{GroupID: 2, Owner: "other-owner", SampleID: "other-run"}
				raw, err := json.Marshal(latest)
				require.NoError(t, err)
				require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))

				coord.beforeUndo = func(guard ChannelDetectionSnapshotGuard) error {
					// An independent publication wins the snapshot CAS while
					// the retracting worker still holds only its own lease.
					var other channelDetectionSnapshot
					if err := json.Unmarshal([]byte(guard.Snapshot), &other); err != nil {
						return err
					}
					delete(other.RunningByGroup, 2)
					other.Proofs[2] = ChannelDetectionProof{SampleID: "other-completed"}
					other.Samples[2] = &ChannelDetectionSample{CheckedAt: time.Now().UTC(), Pelican: "generated", SVG: testDetectionSVG}
					other.AttemptedAt[2] = time.Now().UTC()
					data, err := json.Marshal(other)
					if err != nil {
						return err
					}
					return s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(data))
				}
				type triggerResult struct {
					id  string
					err error
				}
				triggered := make(chan triggerResult, 1)
				go func() {
					if tc.automatic {
						_, config, snapshot, err := s.state(ctx, true)
						if err != nil {
							triggered <- triggerResult{err: err}
							return
						}
						id, err := s.admit(ctx, s.cfg.Groups[0], snapshot.guard(config), "automatic")
						triggered <- triggerResult{id, err}
						return
					}
					id, err := s.Trigger(ctx, 1)
					triggered <- triggerResult{id, err}
				}()
				select {
				case <-coord.committed:
				case result := <-triggered:
					t.Fatalf("trigger returned before startup CAS: %+v", result)
				}
				stopped := make(chan error, 1)
				go func() { stopped <- s.Stop(ctx) }()
				synctest.Wait()
				require.ErrorIs(t, s.worker.Err(), context.Canceled)
				close(coord.resume)

				result := <-triggered
				require.ErrorIs(t, result.err, ErrDetectionBusy)
				require.Empty(t, result.id)
				require.NoError(t, <-stopped)
				require.Zero(t, gatewayCalls)
				require.Equal(t, 3, coord.calls, "startup CAS plus conflicting and retried undo")
				active, err := coord.ActiveLeases(ctx)
				require.NoError(t, err)
				require.Empty(t, active.Groups)
				_, _, after, err := s.state(ctx, true)
				require.NoError(t, err)
				require.Empty(t, after.RunningByGroup)
				if tc.previouslyAttempted {
					require.Equal(t, prior, after.AttemptedAt[1])
					require.True(t, after.LastSlot[1].Equal(latest.LastSlot[1]))
				} else {
					require.NotContains(t, after.AttemptedAt, int64(1))
					require.NotContains(t, after.LastSlot, int64(1))
				}
				if tc.automatic {
					require.True(t, detectionGroupDue(plan, after, 1, active.Now, active.FeatureSince))
				}
				require.True(t, after.NoSend[1])
				require.Equal(t, latest.Samples[1], after.Samples[1])
				require.Equal(t, latest.Proofs[1], after.Proofs[1])
				require.Equal(t, "other-completed", after.Proofs[2].SampleID)
				require.NotNil(t, after.Samples[2])
				require.Contains(t, after.AttemptedAt, int64(2))
			})
		})
	}
}

func TestChannelDetectionEvidenceActualHTTPResponseAndWrite(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/close-after-write" {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("fixture response writer cannot hijack")
				return
			}
			conn, _, err := hijacker.Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 2 * time.Second
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
	budget := &detectionRoundBudget{}
	for _, path := range []string{"/non-2xx", "/close-after-write"} {
		req, err := http.NewRequest(http.MethodPost, server.URL+path, nil)
		require.NoError(t, err)
		req.Close = true
		req.Header.Set("Authorization", "Bearer fixture")
		observed, settle := observeDetectionAttempt(req, budget, account)
		resp, err := client.Do(observed)
		settle(resp)
		if path == "/non-2xx" {
			require.NoError(t, err)
			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			require.NoError(t, resp.Body.Close())
		} else {
			require.Error(t, err)
			require.Nil(t, resp)
		}
	}
	proof, entered := budget.proof(channelDetectionRun{SampleID: "test", Source: "manual"})
	require.True(t, entered)
	require.Equal(t, 2, proof.Sends)
	require.True(t, DetectionAccountMatchesProof(account, proof))
	proof.Version = 1
	require.False(t, DetectionAccountMatchesProof(account, proof))
}

func TestChannelDetectionEvidenceRejectsAmbiguity(t *testing.T) {
	newRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "http://fixture.test/v1/responses", nil)
		setHeaderRaw(req.Header, "authorization", "Bearer fixture")
		return req
	}
	credentials := map[string]any{"access_token": "fixture"}
	account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: credentials}
	for _, tc := range []struct {
		name      string
		second    *Account
		uncertain bool
		valid     bool
	}{
		{name: "consistent", second: account, valid: true},
		{name: "different account", second: &Account{ID: 2, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: credentials}},
		{name: "identity changed", second: &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture", "refresh_token": "updated"}}},
		{name: "shadow", second: &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: credentials, ParentAccountID: new(int64)}},
		{name: "unknown and late callback", second: account, uncertain: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := &detectionRoundBudget{}
			_, settle := observeDetectionAttempt(newRequest(), budget, account)
			settle(&http.Response{StatusCode: http.StatusBadGateway})
			settle(&http.Response{StatusCode: http.StatusOK}) // a physical call settles once
			observed, settle := observeDetectionAttempt(newRequest(), budget, tc.second)
			trace := httptrace.ContextClientTrace(observed.Context())
			if tc.uncertain {
				trace.WroteRequest(httptrace.WroteRequestInfo{Err: context.Canceled})
				settle(nil)
				trace.WroteRequest(httptrace.WroteRequestInfo{})
			} else {
				trace.WroteRequest(httptrace.WroteRequestInfo{})
				settle(nil)
			}
			proof, entered := budget.proof(channelDetectionRun{})
			require.True(t, entered)
			if tc.valid {
				require.Equal(t, 2, proof.Sends)
				require.Equal(t, account.ID, proof.AccountID)
			} else {
				require.Zero(t, proof.Sends)
				require.Zero(t, proof.AccountID)
			}
		})
	}
	proof, entered := (&detectionRoundBudget{sends: 1}).proof(channelDetectionRun{})
	require.False(t, entered, "a debit alone is not a transport attempt")
	require.Zero(t, proof.AccountID)
}

func TestChannelDetectionEvidenceRequiresActualWireCredentials(t *testing.T) {
	account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture-db"}}
	for _, tc := range []struct {
		name      string
		tokens    []string
		wantSends int
	}{
		{name: "database token", tokens: []string{"fixture-db"}, wantSends: 1},
		{name: "cached token", tokens: []string{"fixture-cache"}},
		{name: "rotation during sample", tokens: []string{"fixture-cache", "fixture-db"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := &detectionRoundBudget{}
			for _, token := range tc.tokens {
				req := httptest.NewRequest(http.MethodPost, "http://fixture.test/v1/messages", nil)
				setHeaderRaw(req.Header, "authorization", "Bearer "+token)
				_, settle := observeDetectionAttempt(req, budget, account)
				settle(&http.Response{StatusCode: http.StatusOK})
			}
			proof, entered := budget.proof(channelDetectionRun{})
			require.True(t, entered)
			require.Equal(t, tc.wantSends, proof.Sends)
			encoded, err := json.Marshal(proof)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "fixture-db")
			require.NotContains(t, string(encoded), "fixture-cache")
		})
	}
	req := httptest.NewRequest(http.MethodPost, "http://fixture.test/v1/messages", nil)
	req.Header.Set("Authorization", "Bearer fixture-db")
	addHeaderRaw(req.Header, "authorization", "Bearer fixture-cache")
	require.False(t, detectionWireCredentialMatches(req, account), "two differently cased auth headers remain ambiguous")
}

func TestChannelDetectionAutomaticCandidateNeedsCompletedSettledEgress(t *testing.T) {
	completed := `{"status":"completed","output":[]}`
	invalidDrawing := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"no drawing"}]}]}`
	validOutput := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + string(mustDetectionJSON(t, testDetectionSVG)) + `}]}]}`
	unsupportedDrawing := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg><foreignObject/></svg>"}]}]}`
	normalStream := "data: {\"type\":\"response.completed\",\"response\":" + completed + "}\n\n"
	messagesStream := "event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n"
	chatStream := "data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	cases := []struct {
		name, raw, rendered, path                                          string
		transport, settleUsage, secondAccount, priorTransportError, expect bool
		closeBeforeEOF                                                     bool
	}{
		{name: "empty completed", raw: completed, rendered: completed, transport: true, settleUsage: true, expect: true},
		{name: "completed stream", raw: normalStream, rendered: completed, transport: true, settleUsage: true, expect: true},
		{name: "completed before EOF", raw: normalStream, rendered: completed, transport: true, settleUsage: true, closeBeforeEOF: true, expect: true},
		{name: "terminal with trailing comment", raw: normalStream + ": keepalive", rendered: completed, transport: true, settleUsage: true, expect: true},
		{name: "completed responses event header", raw: "event: response.completed\r\ndata: {\"response\":" + completed + "}\r\n\r\n", rendered: completed, transport: true, settleUsage: true, expect: true},
		{name: "completed messages event headers", raw: messagesStream, rendered: completed, path: "/v1/messages", transport: true, settleUsage: true, expect: true},
		{name: "completed then incomplete", raw: normalStream + "data: {\"type\":\"response.incomplete\"}\n\n", rendered: completed, transport: true, settleUsage: true},
		{name: "completed then cancelled", raw: normalStream + "event: response.cancelled\ndata: {}\n\n", rendered: completed, transport: true, settleUsage: true, closeBeforeEOF: true},
		{name: "completed then canceled", raw: normalStream + "data: {\"type\":\"response.canceled\"}\n\n", rendered: completed, transport: true, settleUsage: true},
		{name: "completed then failed", raw: normalStream + "event: response.failed\ndata: {}\n\n", rendered: completed, transport: true, settleUsage: true},
		{name: "conflicting event header", raw: "event: response.failed\n" + normalStream, rendered: completed, transport: true, settleUsage: true},
		{name: "completed then partial frame", raw: normalStream + "data: {\"type\":\"response.in", rendered: completed, transport: true, settleUsage: true},
		{name: "completed then missing blank line", raw: normalStream + "event: response.cancelled\ndata: {}\n", rendered: completed, transport: true, settleUsage: true, closeBeforeEOF: true},
		{name: "messages stop then error", raw: messagesStream + "event: error\ndata: {}\n\n", rendered: completed, path: "/v1/messages", transport: true, settleUsage: true},
		{name: "chat stop with error object", raw: `{"error":{"message":"upstream failed"},"choices":[{"finish_reason":"stop"}]}`, rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true},
		{name: "chat stop with false error", raw: `{"error":false,"choices":[{"finish_reason":"stop"}]}`, rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true},
		{name: "chat stop with null error", raw: `{"error":null,"choices":[{"finish_reason":"stop"}]}`, rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true, expect: true},
		{name: "chat stop with no error", raw: `{"choices":[{"finish_reason":"stop"}]}`, rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true, expect: true},
		{name: "chat done then error", raw: chatStream + "data: {\"error\":{\"message\":\"upstream failed\"}}\n\n", rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true},
		{name: "chat token limit then normal stop", raw: "data: {\"choices\":[{\"finish_reason\":\"length\"}]}\n\n" + chatStream, rendered: completed, path: "/v1/chat/completions", transport: true, settleUsage: true},
		{name: "genuinely missing drawing", raw: invalidDrawing, rendered: invalidDrawing, transport: true, settleUsage: true, expect: true},
		{name: "unsupported drawing", raw: unsupportedDrawing, rendered: unsupportedDrawing, transport: true, settleUsage: true},
		{name: "generated", raw: completed, rendered: validOutput, transport: true, settleUsage: true},
		{name: "truncated json", raw: `{"status":"completed"`, rendered: completed, transport: true, settleUsage: true},
		{name: "truncated stream", raw: strings.TrimSuffix(normalStream, "\n"), rendered: completed, transport: true, settleUsage: true},
		{name: "incomplete item", raw: `{"status":"completed","output":[{"status":"incomplete"}]}`, rendered: completed, transport: true, settleUsage: true},
		{name: "token limit", raw: `{"status":"incomplete"}`, rendered: completed, transport: true, settleUsage: true},
		{name: "not sent", rendered: completed, settleUsage: true},
		{name: "account usage unsettled", raw: completed, rendered: completed, transport: true},
		{name: "different accounts", raw: completed, rendered: completed, transport: true, settleUsage: true, secondAccount: true},
		{name: "transport failure on prior attempt", raw: completed, rendered: completed, transport: true, settleUsage: true, priorTransportError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetectionFixture(t)
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
			budget := &detectionRoundBudget{trackCompletion: true}
			gateway := http.HandlerFunc(func(w http.ResponseWriter, incoming *http.Request) {
				send := func(outboundAccount *Account, transportError bool) {
					budget.sends++
					path := tc.path
					if path == "" {
						path = "/v1/responses"
					}
					req, err := http.NewRequestWithContext(incoming.Context(), http.MethodPost, "http://fixture.test"+path, nil)
					require.NoError(t, err)
					req.Header.Set("Authorization", "Bearer fixture")
					observed, settle := observeDetectionAttempt(req, budget, outboundAccount)
					if transportError {
						httptrace.ContextClientTrace(observed.Context()).WroteRequest(httptrace.WroteRequestInfo{})
						settle(nil)
						return
					}
					resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.raw))}
					settle(resp)
					ObserveChannelDetectionResponse(req, resp)
					if tc.closeBeforeEOF {
						_, err = io.ReadFull(resp.Body, make([]byte, len(tc.raw)))
					} else {
						_, err = io.ReadAll(resp.Body)
					}
					require.NoError(t, err)
					require.NoError(t, resp.Body.Close())
					if tc.settleUsage {
						settleDetectionUsage(incoming.Context())
					}
				}
				if tc.priorTransportError {
					send(account, true)
				}
				if tc.transport {
					send(account, false)
				}
				if tc.secondAccount {
					other := *account
					other.ID = 2
					send(&other, false)
				}
				_, _ = io.WriteString(w, tc.rendered)
			})
			sample := s.runSample(context.Background(), gateway, s.cfg.Groups[0], detectionTestCurrent, budget)
			if tc.rendered == completed {
				require.True(t, sample.completedMissingSVG, "wire evidence does not change gateway sample classification")
			}
			require.Equal(t, tc.expect, sample.completedMissingSVG && budget.autoConfirmable(false))
		})
	}
}

type detectionDeadlineReader struct{ ctx context.Context }

func (r detectionDeadlineReader) Read([]byte) (int, error) {
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestChannelDetectionGenerationTimeoutSuspension(t *testing.T) {
	for _, tc := range []struct {
		name            string
		suspension      bool
		auto            bool
		accounts        []int64
		wrote           bool
		wantSuspend     bool
		endedEarly      bool
		headersReceived bool
		validCaptured   bool
	}{
		{name: "attributed timeout", suspension: true, auto: true, accounts: []int64{1}, wrote: true, wantSuspend: true},
		{name: "timeout reading body", suspension: true, auto: true, accounts: []int64{1}, wrote: true, headersReceived: true, wantSuspend: true},
		{name: "complete SVG before upstream closes", suspension: true, auto: true, accounts: []int64{1}, wrote: true, headersReceived: true, validCaptured: true},
		{name: "transport ended before deadline", suspension: true, auto: true, accounts: []int64{1}, wrote: true, endedEarly: true},
		{name: "multiple accounts", suspension: true, auto: true, accounts: []int64{1, 2}, wrote: true},
		{name: "write not confirmed", suspension: true, auto: true, accounts: []int64{1}},
		{name: "no upstream attempt", suspension: true, auto: true},
		{name: "suspension disabled", auto: true, accounts: []int64{1}, wrote: true},
		{name: "automatic suspension disabled", suspension: true, accounts: []int64{1}, wrote: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				s := newDetectionFixture(t)
				s.cfg.Groups = s.cfg.Groups[:1]
				s.cfg.SuspensionEnabled = &tc.suspension
				s.cfg.AutoConfirmMissingSVG = &tc.auto
				require.NoError(t, s.Save(ctx, s.cfg))
				s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, incoming *http.Request) {
					budget := detectionBindingFromContext(incoming.Context()).budget
					for i, id := range tc.accounts {
						account := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
						req, err := http.NewRequestWithContext(incoming.Context(), http.MethodPost, "https://fixture.test/v1/responses", nil)
						require.NoError(t, err)
						req.Header.Set("Authorization", "Bearer fixture")
						budget.sends++
						observed, settle := observeDetectionAttempt(req, budget, account)
						if tc.wrote {
							httptrace.ContextClientTrace(observed.Context()).WroteRequest(httptrace.WroteRequestInfo{})
						}
						if tc.headersReceived {
							resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(detectionDeadlineReader{incoming.Context()})}
							settle(resp)
							ObserveChannelDetectionResponse(observed, resp)
							_, err := io.ReadAll(resp.Body)
							require.ErrorIs(t, err, context.DeadlineExceeded)
							require.NoError(t, resp.Body.Close())
						} else {
							if i == len(tc.accounts)-1 && !tc.endedEarly {
								<-incoming.Context().Done()
							}
							settle(nil)
						}
					}
					<-incoming.Context().Done()
					if tc.validCaptured {
						writeDetectionSVG(t, w)
					}
				}))

				_, plan, latest, err := s.state(ctx, true)
				require.NoError(t, err)
				if tc.validCaptured {
					require.Equal(t, "generated", latest.Samples[1].Pelican)
					require.Contains(t, latest.Images[1].SVG, "<circle")
				} else {
					require.Equal(t, detectionReviewDetectionFailed, latest.Samples[1].Review.Status)
				}
				proof := latest.Proofs[1]
				if tc.wantSuspend {
					require.True(t, proof.Attributable())
					require.Equal(t, int64(1), proof.AccountID)
					require.NotEmpty(t, plan.SuspensionRevision)
					require.Equal(t, plan.SuspensionRevision, proof.SuspensionRevision)
				} else {
					require.Empty(t, proof.SuspensionRevision)
				}
			})
		})
	}
}

func TestChannelDetectionLegacyNoSendWithoutSample(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	require.NoError(t, s.Save(ctx, s.cfg))
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	attempted := time.Now().UTC()
	latest.AttemptedAt[1] = attempted
	latest.NoSend = map[int64]bool{1: true, 2: true}
	latest.Proofs = map[int64]ChannelDetectionProof{1: {SampleID: "old"}}
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(mustDetectionJSON(t, latest))))

	admin, err := s.AdminGroups(ctx)
	require.NoError(t, err)
	require.Len(t, admin, 2)
	for _, card := range admin {
		require.Equal(t, "no_send", card.TriggerState)
		require.NotNil(t, card.Latest)
		require.Equal(t, "untested", card.Latest.Pelican)
		require.Nil(t, card.Sample)
		require.Nil(t, card.Confirmation)
		require.Empty(t, card.SampleID)
	}
	require.Equal(t, attempted, admin[0].Latest.CheckedAt)
	require.NotContains(t, string(mustDetectionJSON(t, admin[1].Latest)), "checked_at")
	public, err := s.PublicGroups(ctx)
	require.NoError(t, err)
	require.Len(t, public, 2)
	for _, card := range public {
		require.Nil(t, card.Sample)
	}
	require.Equal(t, &ChannelDetectionReview{CheckedAt: attempted, Status: detectionReviewDetectionFailed}, public[0].LatestReview)
	require.Nil(t, public[1].LatestReview)
}

func mustDetectionJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func TestChannelDetectionKeepsPublicImageAcrossFailedRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		s := newDetectionFixture(t)
		replacementSVG := "<svg><circle r='7'/></svg>"
		replacement := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + string(mustDetectionJSON(t, replacementSVG)) + `}]}]}`
		response := `{"status":"completed","output":[]}`
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			binding := detectionBindingFromContext(req.Context())
			account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
			req.Header.Set("Authorization", "Bearer fixture")
			_, settle := observeDetectionAttempt(req, binding.budget, account)
			settle(&http.Response{StatusCode: http.StatusOK})
			_, _ = io.WriteString(w, response)
		}))
		defer func() { require.NoError(t, s.Stop(ctx)) }()
		synctest.Wait()
		plan := s.cfg
		plan.Groups = plan.Groups[:1]
		require.NoError(t, s.Save(ctx, plan))
		_, _, latest, err := s.state(ctx, true)
		require.NoError(t, err)
		originalTime := time.Now().UTC().Add(-time.Hour)
		latest.Samples[1] = &ChannelDetectionSample{CheckedAt: originalTime, Pelican: "generated", SVG: testDetectionSVG}
		latest.Proofs = map[int64]ChannelDetectionProof{1: {SampleID: "original"}}
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(mustDetectionJSON(t, latest))))

		failedID, err := s.Trigger(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		public, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.Equal(t, originalTime, public[0].Sample.CheckedAt)
		require.Equal(t, sanitizeDetectionSVG(testDetectionSVG), public[0].Sample.SVG)
		admin, err := s.AdminGroups(ctx)
		require.NoError(t, err)
		require.Equal(t, failedID, admin[0].SampleID)
		require.Equal(t, "error", admin[0].Latest.Pelican)
		require.True(t, admin[0].Latest.CheckedAt.After(originalTime))
		require.Equal(t, public[0].Sample, admin[0].Sample)
		_, _, latest, err = s.state(ctx, true)
		require.NoError(t, err)
		require.EqualValues(t, 2, latest.Proofs[1].AccountID)
		require.Empty(t, latest.Samples[1].SVG)

		response = replacement
		nextID, err := s.Trigger(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		admin, err = s.AdminGroups(ctx)
		require.NoError(t, err)
		require.Equal(t, nextID, admin[0].SampleID)
		require.Equal(t, "generated", admin[0].Latest.Pelican)
		require.Contains(t, admin[0].Sample.SVG, `<circle r="7"`)
		require.True(t, admin[0].Sample.CheckedAt.After(originalTime))
	})
}

func TestChannelDetectionRejectedDrawingCannotSuspendAttributedAccount(t *testing.T) {
	ctx := t.Context()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.AutoConfirmMissingSVG = new(true)
	s.cfg.SuspensionEnabled = new(true)
	require.NoError(t, s.Save(ctx, s.cfg))
	s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, incoming *http.Request) {
		budget := detectionBindingFromContext(incoming.Context()).budget
		budget.sends++
		account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
		req, err := http.NewRequestWithContext(incoming.Context(), http.MethodPost, "http://fixture.test/v1/responses", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer fixture")
		_, settle := observeDetectionAttempt(req, budget, account)
		raw := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg><foreignObject/></svg>"}]}]}`
		resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}
		settle(resp)
		ObserveChannelDetectionResponse(req, resp)
		_, err = io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		settleDetectionUsage(incoming.Context())
		_, _ = io.WriteString(w, raw)
	}))
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	require.Equal(t, "error", latest.Samples[1].Pelican)
	proof := latest.Proofs[1]
	require.EqualValues(t, 1, proof.AccountID)
	require.Equal(t, 1, proof.Sends)
	require.True(t, proof.LocalDrawingRejected)
	require.False(t, proof.Attributable())
	require.Empty(t, proof.SuspensionRevision)
}
