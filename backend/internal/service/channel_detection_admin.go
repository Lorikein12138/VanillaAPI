package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

// DetectionRecheckModel follows explicit Responses aliases only on the
// proven platform. An empty result means the route has changed platforms.
func DetectionRecheckModel(ctx context.Context, repo CompositeModelRouteRepository, groupID int64, model, targetPlatform string) (string, error) {
	decision, err := NewCompositeRouteResolver(repo).Resolve(ctx, groupID, model, CompositeRouteEndpointResponses)
	if err != nil {
		return "", err
	}
	if decision.Source != CompositeRouteSourceExplicit {
		return model, nil
	}
	if decision.TargetPlatform != targetPlatform {
		return "", nil
	}
	return decision.UpstreamModel, nil
}

// DetectionProfitPricing is the transaction snapshot for suspension only.
// Fallback routes keep the authenticated entry's rates and peak window.
type DetectionProfitPricing struct {
	FallbackSources map[int64][]*Group
	UserRates       map[int64][]float64
}

// DetectionAlternativeProfitLimit computes one ceiling for the whole candidate
// pool. A replacement must pass the default gate and every user price the
// target could serve during the suspension. Anonymous rechecks pass nil
// pricing and a zero deadline to evaluate only the current default.
func DetectionAlternativeProfitLimit(group *Group, targetRate float64, pricing *DetectionProfitPricing, now, until time.Time) (float64, bool) {
	if !group.ProfitControlEnabled {
		return 0, true
	}
	if !validDetectionRate(targetRate) || ValidateProfitControlConfig(group.Platform, true, group.ProfitMinMargin, group.ProfitSafetyBuffer) != nil {
		return 0, false
	}
	if pricing == nil {
		pricing = &DetectionProfitPricing{}
	}
	limit := math.Inf(1)
	for _, billing := range append([]*Group{group}, pricing.FallbackSources[group.ID]...) {
		ceiling, ok := detectionBillingLimit(group, billing, targetRate, pricing.UserRates[billing.ID], now, until)
		if !ok {
			return 0, false
		}
		limit = min(limit, ceiling)
	}
	return limit, true
}

func detectionBillingLimit(group, billing *Group, targetRate float64, overrides []float64, now, until time.Time) (float64, bool) {
	if !validDetectionRate(billing.RateMultiplier) ||
		ValidatePeakRateConfig(billing.SubscriptionType, billing.PeakRateEnabled, billing.PeakStart, billing.PeakEnd, billing.PeakRateMultiplier) != nil ||
		(billing.PeakRateEnabled && !validDetectionRate(billing.PeakRateMultiplier)) {
		return 0, false
	}

	// Peak windows change only on local minute boundaries. Stop as soon as
	// both possible factors are seen, including across midnight or DST.
	factors := []float64{billing.PeakMultiplierAt(now)}
	if billing.PeakRateEnabled && billing.PeakRateMultiplier != 1 {
		for tick := now.Truncate(time.Minute).Add(time.Minute); tick.Before(until); tick = tick.Add(time.Minute) {
			if factor := billing.PeakMultiplierAt(tick); factor != factors[0] {
				factors = append(factors, factor)
				break
			}
		}
	}
	limit := math.Inf(1)
	for _, factor := range factors {
		threshold := func(rate float64) float64 {
			downstream := rate * factor
			if billing.ID == group.ID && (group.Platform == PlatformOpenAI || group.Platform == PlatformGrok) {
				return openAIProfitThreshold(group, downstream)
			}
			return gatewayProfitThreshold(group, downstream)
		}
		if base := threshold(billing.RateMultiplier); billing.ID == group.ID || !profitControlOverThreshold(targetRate, base) {
			limit = min(limit, base)
		}
		for _, rate := range overrides {
			if !validDetectionRate(rate) {
				return 0, false
			}
			if userLimit := threshold(rate); !profitControlOverThreshold(targetRate, userLimit) {
				limit = min(limit, userLimit)
			}
		}
	}
	return limit, true
}

func validDetectionRate(rate float64) bool {
	return rate >= 0 && !math.IsInf(rate, 0)
}

// DetectionAlternativeAccountAvailable checks the durable scheduling conditions
// needed before treating another account as a safe alternative to suspension.
func DetectionAlternativeAccountAvailable(ctx context.Context, candidate *Account, model string, group *Group, targetPlatform string, profitLimit float64, rawThresholds string) bool {
	if candidate.IsShadow() || !candidate.IsSchedulableForModelWithContext(ctx, model) {
		return false
	}
	if group.RequirePrivacySet && !candidate.IsPrivacySet() {
		return false
	}
	platform := group.Platform
	if platform == PlatformComposite {
		// Composite routing is model-dependent. Only use alternatives in the
		// same concrete platform as the proven upstream.
		platform = targetPlatform
	}
	allowMixed := group.Platform != PlatformComposite && (platform == PlatformAnthropic || platform == PlatformGemini)
	if isPlatformFilteredForSelection(candidate, platform, allowMixed) || (model != "" && !gatewayAccountSupportsModel(candidate, model)) {
		return false
	}
	thresholds, err := parseAccountSchedulingThresholdsSetting(rawThresholds)
	if err != nil {
		return false
	}
	now := time.Now()
	if EvaluateAccountSchedulingThreshold(candidate, thresholds, now).ShouldPause ||
		(isAnthropicFableModel(candidate.GetMappedModel(model)) && evaluateAnthropicFableSchedulingThreshold(candidate, thresholds, now).ShouldPause) {
		return false
	}
	if candidate.IsAnthropicOAuthOrSetupToken() && (candidate.GetBaseRPM() > 0 || candidate.GetWindowCostLimit() > 0) {
		// The detection transaction does not own live RPM/window counters.
		return false
	}
	if group.ProfitControlEnabled {
		rate := candidate.RateMultiplier
		if rate == nil || !validDetectionRate(*rate) || !validDetectionRate(profitLimit) || profitControlOverThreshold(*rate, profitLimit) {
			return false
		}
	}
	return true
}

var (
	ErrDetectionBusy         = infraerrors.Conflict("CHANNEL_DETECTION_BUSY", "A detection is running. Refresh and try again.")
	ErrDetectionChanged      = infraerrors.Conflict("CHANNEL_DETECTION_CHANGED", "The group, sample, or account has changed. Refresh and try again.")
	ErrDetectionScopeChanged = infraerrors.Conflict("CHANNEL_DETECTION_SCOPE_CHANGED", "Account group membership has changed. Refresh and review the scope.")
	ErrDetectionProtected    = infraerrors.Conflict("CHANNEL_DETECTION_ALREADY_PROTECTED", "This account already has an active detection suspension.")
	ErrDetectionLastAccount  = infraerrors.Conflict("CHANNEL_DETECTION_LAST_ACCOUNT", "Suspension would leave a group without an available account.")
)

type channelDetectionRun struct {
	ExcludedAccountID   int64      `json:"excluded_account_id,omitempty"`
	GroupID             int64      `json:"group_id"`
	SampleID            string     `json:"sample_id"`
	Owner               string     `json:"owner"`
	Source              string     `json:"source"`
	PreviousAttemptedAt *time.Time `json:"previous_attempted_at,omitempty"`
	PublicStartedAt     *time.Time `json:"public_started_at,omitempty"`
	ReviewStartedAt     *time.Time `json:"review_started_at,omitempty"`
	SuspensionRevision  string     `json:"suspension_revision,omitempty"`
	GroupPlatform       string     `json:"group_platform,omitempty"`
}

const (
	channelDetectionProofVersion = 2
	// Existing version 2 proofs could cover all 14 attempts of the old round.
	channelDetectionProofMaxSends = 14
)

// ChannelDetectionProof is only persisted with the private worker state.
type ChannelDetectionProof struct {
	RecheckUntil         *time.Time `json:"recheck_until,omitempty"`
	Version              int        `json:"version"`
	SampleID             string     `json:"sample_id"`
	Source               string     `json:"source"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	AccountID            int64      `json:"account_id,omitempty"`
	RouteFingerprint     string     `json:"route_fingerprint,omitempty"`
	Sends                int        `json:"sends,omitempty"`
	LocalDrawingRejected bool       `json:"local_drawing_rejected,omitempty"`
	SuspensionRevision   string     `json:"suspension_revision,omitempty"`
}

func (sample *ChannelDetectionSample) ManuallyDowngraded() bool {
	return sample != nil && sample.Pelican == "generated" && sample.VisionJob == nil &&
		sample.Review != nil && sample.Review.Status == detectionReviewComplete && sample.Review.Final == detectionQualityObvious && sample.Review.Source == detectionReviewManual
}

func (p ChannelDetectionProof) Attributable() bool {
	return !p.LocalDrawingRejected && p.Version == channelDetectionProofVersion && p.Sends > 0 && p.Sends <= channelDetectionProofMaxSends &&
		p.AccountID > 0 && len(p.RouteFingerprint) == 64 && p.CompletedAt != nil
}

type ChannelDetectionImpactGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ChannelDetectionScope struct {
	AccountName    string                        `json:"account_name"`
	Groups         []ChannelDetectionImpactGroup `json:"groups"`
	Version        string                        `json:"scope_version"`
	SuspendMinutes int                           `json:"suspend_minutes"`
}

type ChannelDetectionAdminGroup struct {
	ChannelDetectionPublicGroup
	Latest            *ChannelDetectionLatestResult `json:"latest,omitempty"`
	GroupID           int64                         `json:"group_id"`
	TriggerState      string                        `json:"trigger_state"`
	SampleID          string                        `json:"sample_id,omitempty"`
	Confirmation      *ChannelDetectionScope        `json:"confirmation,omitempty"`
	VisionFailure     channelDetectionVisionFailure `json:"vision_failure,omitempty"`
	GenerationFailure string                        `json:"generation_failure,omitempty"`
}

func detectionGenerationFailure(reason string) string {
	switch reason {
	case "timeout", "svg_rejected", "upstream", "interrupted", "invalid_response":
		return reason
	default:
		return ""
	}
}

type ChannelDetectionLatestResult struct {
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Pelican   string    `json:"pelican_status"`
}

type ChannelDetectionConfirmation struct {
	Until       time.Time `json:"until"`
	SyncPending bool      `json:"sync_pending"`
}

type ChannelDetectionConfirmationRequest struct {
	Guard         ChannelDetectionSnapshotGuard
	Selection     ChannelDetectionSelection
	Proof         ChannelDetectionProof
	ActorID       int64
	ScopeVersion  string
	GroupPlatform string
}

type channelDetectionActions interface {
	ConfirmationScope(context.Context, ChannelDetectionSelection, ChannelDetectionProof, string) (*ChannelDetectionScope, error)
	Confirm(context.Context, ChannelDetectionConfirmationRequest) (ChannelDetectionConfirmation, error)
}

func (s *ChannelDetection) AdminGroups(ctx context.Context) ([]ChannelDetectionAdminGroup, error) {
	feature, config, latest, err := s.state(ctx, true)
	if err != nil {
		return nil, err
	}
	ranked, err := s.resultGroups(ctx, feature, config, latest)
	if err != nil {
		return nil, err
	}
	active, err := s.coordinator.ActiveLeases(ctx)
	if err != nil {
		return nil, err
	}
	actions, _ := s.coordinator.(channelDetectionActions)
	results := make([]ChannelDetectionAdminGroup, 0, len(ranked))
	for _, group := range ranked {
		result := ChannelDetectionAdminGroup{
			ChannelDetectionPublicGroup: group.result, GroupID: group.id, TriggerState: "idle", VisionFailure: group.visionFailure,
		}
		switch {
		case active.Groups[group.id] != "" || (active.LegacyOwner != "" && latest.RunningByGroup[group.id].Owner == active.LegacyOwner):
			result.TriggerState = "running"
		case active.GloballyBlocked():
			result.TriggerState = "busy"
		case latest.NoSend[group.id] && latest.RunningByGroup[group.id].Owner == "":
			result.TriggerState = "no_send"
		}
		// A lost generation lease cannot tell us whether the upstream billed
		// the request. Keep the claimed schedule slot and let normal admission
		// replace the marker on retry; never offer the previous proof here.
		run := latest.RunningByGroup[group.id]
		if run.Owner != "" && result.LatestReview != nil && result.LatestReview.Status == detectionReviewDetectionFailed {
			result.GenerationFailure = "interrupted"
			result.Latest = &ChannelDetectionLatestResult{CheckedAt: result.LatestReview.CheckedAt, Pelican: "error"}
			results = append(results, result)
			continue
		}
		proof := latest.Proofs[group.id]
		sample := latest.Samples[group.id]
		if latest.NoSend[group.id] && (sample == nil || sample.Pelican != "untested") {
			// Old no-send rounds left the sample and proof untouched.
			attemptedAt := latest.AttemptedAt[group.id]
			if run := latest.RunningByGroup[group.id]; run.Owner != "" && !isDetectionCardRun(run.Source) {
				attemptedAt = time.Time{}
				if run.PreviousAttemptedAt != nil {
					attemptedAt = *run.PreviousAttemptedAt
				}
			}
			result.Latest = &ChannelDetectionLatestResult{CheckedAt: attemptedAt, Pelican: "untested"}
		} else if sample != nil {
			if run.Owner == "" && sample.Pelican != "generated" {
				result.GenerationFailure = detectionGenerationFailure(sample.GenerationFailure)
			}
			result.Latest = &ChannelDetectionLatestResult{CheckedAt: sample.CheckedAt, Pelican: sample.Pelican}
			if proof.CompletedAt != nil {
				result.Latest.CheckedAt = *proof.CompletedAt
			}
			result.SampleID = proof.SampleID
			if config.AllowsAccountSuspension() && actions != nil && !latest.NoSend[group.id] && proof.Attributable() {
				result.Confirmation, err = actions.ConfirmationScope(ctx, ChannelDetectionSelection{GroupID: group.id, Model: group.result.Model}, proof, config.stored)
				if err != nil {
					return nil, err
				}
			}
		}
		results = append(results, result)
	}
	return results, nil
}

func (s *ChannelDetection) Trigger(ctx context.Context, groupID int64) (string, error) {
	if s.coordinator == nil {
		return "", ErrDetectionBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	selection, config, latest, _, err := s.actionSelection(ctx, groupID, false)
	if err != nil {
		return "", err
	}
	return s.admit(ctx, selection, latest.guard(config), "manual")
}

// MarkObvious records an administrator's manual downgrade decision for the
// current generated sample. It only updates the detection snapshot, guarded by
// the current configuration, sample identity, and group lease.
func (s *ChannelDetection) MarkObvious(ctx context.Context, groupID int64, model, sampleID string) (*ChannelDetectionReview, error) {
	if s.coordinator == nil {
		return nil, ErrDetectionBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	selection, _, latest, _, err := s.actionSelection(ctx, groupID, true)
	if err != nil {
		return nil, err
	}
	if model == "" || model != selection.Model || sampleID == "" {
		return nil, ErrDetectionChanged
	}
	owner := uuid.NewString()
	acquired, err := s.coordinator.TryAcquire(ctx, groupID, owner, channelDetectionLeaseTimeout)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, ErrDetectionBusy
	}
	defer func() { _ = s.coordinator.Release(context.Background(), groupID, owner) }()

	// Re-read after acquiring the lease so a page that races a new detection
	// cannot overwrite the newer sample.
	selection, config, latest, _, err := s.actionSelection(ctx, groupID, true)
	if err != nil || model != selection.Model {
		if err != nil {
			return nil, err
		}
		return nil, ErrDetectionChanged
	}
	if run := latest.RunningByGroup[groupID]; run.Owner != "" {
		return nil, ErrDetectionBusy
	}
	sample := latest.Samples[groupID]
	proof := latest.Proofs[groupID]
	if sample == nil || sample.Pelican != "generated" || latest.NoSend[groupID] || proof.SampleID != sampleID {
		return nil, ErrDetectionChanged
	}
	// Current publications store the SVG separately. Never mark a retained
	// preview from an earlier round. Legacy samples can still carry their SVG.
	if sample.SVG == "" {
		image := latest.Images[groupID]
		if image.Model != model || image.Pelican != "generated" || image.Subject != sample.Subject || !image.CheckedAt.Equal(sample.CheckedAt) || image.SVG == "" {
			return nil, ErrDetectionChanged
		}
	}
	// A queued or active vision job may still publish a conclusion. Refuse the
	// manual write until that review settles so an async result cannot overwrite
	// the administrator's decision.
	if sample.VisionJob != nil {
		return nil, ErrDetectionBusy
	}
	// Even an idempotent mark must persist the normalized feature token and
	// discard grants issued before a disable/re-enable cycle.
	if !sample.ManuallyDowngraded() {
		sample.Review = &ChannelDetectionReview{
			CheckedAt: time.Now().UTC(),
			Status:    detectionReviewComplete,
			Final:     detectionQualityObvious,
			Source:    detectionReviewManual,
		}
	}
	encoded, err := json.Marshal(latest)
	if err != nil {
		return nil, err
	}
	applied, err := s.coordinator.CompareAndSetSnapshot(ctx, groupID, owner, latest.guard(config), string(encoded))
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, ErrDetectionChanged
	}
	return sample.Review, nil
}

func (s *ChannelDetection) Confirm(ctx context.Context, groupID int64, sampleID, scopeVersion string, actorID int64) (ChannelDetectionConfirmation, error) {
	actions, ok := s.coordinator.(channelDetectionActions)
	if !ok {
		return ChannelDetectionConfirmation{}, errors.New("detection confirmation store unavailable")
	}
	selection, config, latest, group, err := s.actionSelection(ctx, groupID, true)
	if err != nil {
		return ChannelDetectionConfirmation{}, err
	}
	if !config.AllowsAccountSuspension() {
		return ChannelDetectionConfirmation{}, ErrDetectionChanged
	}
	proof := latest.Proofs[groupID]
	if latest.NoSend[groupID] || latest.Samples[groupID] == nil || sampleID != proof.SampleID || !proof.Attributable() {
		return ChannelDetectionConfirmation{}, ErrDetectionChanged
	}
	return actions.Confirm(ctx, ChannelDetectionConfirmationRequest{
		Guard: latest.guard(config), Selection: selection, Proof: proof, ActorID: actorID, ScopeVersion: scopeVersion, GroupPlatform: group.Platform,
	})
}

func (s *ChannelDetection) actionSelection(ctx context.Context, groupID int64, withSamples bool) (ChannelDetectionSelection, channelDetectionConfigRecord, channelDetectionSnapshot, *Group, error) {
	feature, config, latest, err := s.state(ctx, withSamples)
	if err != nil {
		return ChannelDetectionSelection{}, config, latest, nil, err
	}
	if feature == "" || !config.Enabled {
		return ChannelDetectionSelection{}, config, latest, nil, errDetectionDisabled
	}
	index := slices.IndexFunc(config.Groups, func(selection ChannelDetectionSelection) bool { return selection.GroupID == groupID })
	if index < 0 {
		return ChannelDetectionSelection{}, config, latest, nil, ErrDetectionChanged
	}
	selection := config.Groups[index]
	group, err := s.probeGroup(ctx, selection)
	if err != nil {
		if errors.Is(err, errDetectionModel) {
			err = ErrDetectionChanged
		}
		return ChannelDetectionSelection{}, config, latest, nil, err
	}
	return selection, config, latest, group, nil
}
