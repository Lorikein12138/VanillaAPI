package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	VideoProtocolGrok     = "grok"
	VideoProtocolSeedance = "seedance"
)

var errVideoConflict = errors.New("video task identity or state conflict")

// VideoTask uses the existing media ledger, due leases, settlement and release
// transaction. Its immutable snapshot contains no request or response body.
type VideoTask = AudioTask

type VideoTaskSnapshot struct {
	Preparing, Unknown                    bool
	CandidateID                           string             `json:",omitempty"`
	CandidateSourceConflict               bool               `json:",omitempty"`
	Decision                              *VideoTaskDecision `json:",omitempty"`
	Protocol, AccountPlatform             string
	PrincipalHash                         string `json:",omitempty"`
	Quote                                 VideoQuote
	DailyLimit, WeeklyLimit, MonthlyLimit *float64
	Observation                           *VideoObservation `json:",omitempty"`
	Additional                            *VideoSupplement  `json:",omitempty"`
}

// Additional admission is durable even when the deployment disables Redis
// reservations. A retry after a committed debit must never recheck that
// debit against the now lower available balance or quota.
type VideoSupplement struct {
	Amount float64
	Hold   *TaskInflightReservation `json:",omitempty"`
}

type VideoObservation struct {
	MediaOutputTier string `json:",omitempty"`
	MediaDurationMS int64  `json:",omitempty"`
	Failed          bool
	Count           int
	Resolution      string
	DurationSeconds int
	InvalidSpec     bool
	Outputs         []VideoOutputSpec `json:",omitempty"`
	ObservedAt      time.Time
}

type VideoTaskDecision struct {
	CandidateID, Reason string
	Action              string
	ActorID             int64
	AdminKeyID          string
	At                  time.Time
}

type VideoTaskChange struct {
	ForceAlias, SourceConflict     bool
	Arm, AbortPreparation, Unknown bool
	CandidateID                    string
	Decision                       *VideoTaskDecision
	UpstreamID                     string
	Observation                    *VideoObservation
	// ReserveAdditional runs under the ready task's database row lock, only
	// when no supplement has been committed. The returned cleanup is called
	// on a known pre-commit failure while the lock is still held.
	ReserveAdditional func(context.Context, *AudioTask, MediaChargeAdmissionReader) (*VideoSupplement, func(), error)
}

func (t *AudioTask) VideoProtocol() string {
	if t == nil || t.Snapshot.Video == nil {
		return ""
	}
	return t.Snapshot.Video.Protocol
}

type videoTaskContextKey struct{}

func WithVideoTask(ctx context.Context, t *VideoTask) context.Context {
	return context.WithValue(ctx, videoTaskContextKey{}, t)
}

func videoTaskForRequest(ctx context.Context, account *Account, protocol, id string) (*VideoTask, error) {
	t, _ := ctx.Value(videoTaskContextKey{}).(*VideoTask)
	if t != nil && (t.VideoProtocol() != protocol || t.AccountID != account.ID || t.Snapshot.Video.AccountPlatform != account.Platform || t.Snapshot.OriginHash != audioTaskOrigin(account) || t.PublicID != id || !isSafeUpstreamPathSegment(t.UpstreamID) || !isSafeUpstreamPathSegment(id)) {
		return nil, errVideoConflict
	}
	return t, nil
}

func (s *AudioTaskService) LookupVideo(ctx context.Context, protocol, id string, userID, keyID int64, groupID *int64) (*VideoTask, error) {
	if s == nil {
		return nil, nil
	}
	if !isSafeUpstreamPathSegment(id) {
		return nil, errVideoConflict
	}
	t, err := s.repo.FindVideo(ctx, protocol, id, userID, keyID, derefGroupID(groupID))
	if err == nil && t == nil {
		occupied, e := s.repo.VideoIdentityOccupied(ctx, protocol, id, 0)
		if e != nil || !occupied {
			return nil, e
		}
		// Only independent legacy evidence allows the existing billing path.
		bound, e := s.legacyVideoOwner(ctx, protocol, id, userID, keyID, groupID)
		if e != nil || bound <= 0 {
			return nil, errVideoConflict
		}
		taken, e := s.repo.VideoIdentityOccupied(ctx, protocol, id, bound)
		if e != nil || taken {
			return nil, errVideoConflict
		}
		return nil, nil
	}
	if t != nil && (t.VideoProtocol() != protocol || t.PublicID != id || t.UserID != userID || t.APIKeyID != keyID || t.GroupID != derefGroupID(groupID) || t.AccountID != t.Snapshot.Video.Quote.AccountID) {
		return nil, errVideoConflict
	}
	return t, err
}

func (s *AudioTaskService) legacyVideoOwner(ctx context.Context, protocol, id string, userID, keyID int64, groupID *int64) (int64, error) {
	if s.gateway == nil || s.gateway.cache == nil || groupID == nil || *groupID <= 0 {
		return 0, nil
	}
	switch protocol {
	case VideoProtocolGrok:
	case VideoProtocolSeedance:
		id = SeedanceTaskKey(id)
	default:
		return 0, nil
	}
	accountID, err := s.gateway.ResolveGrokMediaVideoRequestAccount(ctx, groupID, id, userID, keyID)
	if errors.Is(err, ErrStickySessionNotFound) {
		return 0, nil
	}
	if err != nil || accountID <= 0 {
		return 0, err
	}
	pending, err := s.gateway.LoadGrokVideoPendingBilling(ctx, id, userID, keyID)
	if err != nil || pending == nil || pending.AudioGeneration || strings.TrimSpace(pending.Model) == "" {
		return 0, err
	}
	return accountID, nil
}

// ValidateLegacyVideoBinding preserves the old pending snapshot even after
// a pricing edit. A sticky account alone cannot establish which contract to
// use when the group or its upstream rules now contain video tiers.
func (s *OpenAIGatewayService) ValidateLegacyVideoBinding(ctx context.Context, key *APIKey, accountID int64, id string) error {
	// Recheck the actual selected account immediately before the legacy
	// route. The sticky binding can change after the initial owner lookup.
	if s.audioTasks != nil {
		protocol, raw := VideoProtocolGrok, id
		if strings.HasPrefix(id, "seedance:") {
			protocol, raw = VideoProtocolSeedance, strings.TrimPrefix(id, "seedance:")
		}
		taken, err := s.audioTasks.repo.VideoIdentityOccupied(ctx, protocol, raw, accountID)
		if err != nil || taken {
			return errVideoConflict
		}
	}
	if key.GroupID == nil || key.Group == nil {
		return nil
	}
	hasTiers := func(cards []ChannelModelPricing) bool {
		for _, c := range cards {
			if len(c.VideoRequestPriceTiers) > 0 {
				return true
			}
		}
		return false
	}
	required := hasTiers(key.Group.ModelPricing)
	if !required && s.channelService != nil {
		channel, err := s.channelService.GetChannelForGroupStrict(ctx, *key.GroupID)
		if err != nil {
			return err
		}
		if channel != nil {
			required = hasTiers(channel.ModelPricing)
			for _, rule := range channel.AccountStatsPricingRules {
				if matchAccountStatsRule(&rule, accountID, *key.GroupID) && hasTiers(rule.Pricing) {
					required = true
					break
				}
			}
		}
	}
	if !required {
		return nil
	}
	pending, err := s.LoadGrokVideoPendingBilling(ctx, id, key.UserID, key.ID)
	if err != nil || pending == nil {
		return errVideoConflict
	}
	return nil
}

// BeginVideo is called after final pricing and reservation, immediately before
// POST. From the acknowledged insert onwards the worker owns the holds. Missing
// upstream ID means unknown acceptance, including a crash mid-request.
func (s *AudioTaskService) BeginVideo(ctx context.Context, protocol string, in *OpenAIRecordUsageInput, q *VideoQuote, hold *InflightReservation) (*VideoTask, error) {
	if s == nil || s.repo == nil || in == nil || in.APIKey == nil || in.User == nil || in.Account == nil || q == nil {
		return nil, ErrBillingServiceUnavailable
	}
	key, a := in.APIKey, in.Account
	if key.Group == nil || key.GroupID == nil || *key.GroupID <= 0 || key.UserID != in.User.ID || key.ID <= 0 || a.ID <= 0 || q.AccountID != a.ID || protocol == "" || q.Input.Count <= 0 || q.Input.DurationSeconds < 0 || (q.Input.DurationSeconds == 0 && (protocol != VideoProtocolCompatible || q.Media == nil && q.Customer.Unit != VideoPricingUnitPerRequest)) || q.Input.DurationSeconds > math.MaxInt32 || q.Input.PricingAt.IsZero() {
		return nil, errVideoConflict
	}
	for _, model := range []string{q.OriginalModel, q.UpstreamModel, q.ChannelMappedModel, q.Input.Model} {
		if model == "" || audioTaskLogField(model, 100, key, a) != model || strings.Contains(model, "://") {
			return nil, errVideoConflict
		}
	}
	if q.Media != nil {
		cost, err := q.mediaCost(q.Input.Count, q.Media.EstimatedMS)
		if err != nil || protocol != VideoProtocolCompatible || cost.ActualCost != q.ReservedAmount {
			return nil, errVideoConflict
		}
	} else if _, err := q.CustomerCost(q.Input.Count, "", 0); err != nil {
		return nil, err
	}
	t := newMediaTask(in, "video:"+uuid.NewString(), GrokVideoPendingBilling{CreatedAt: q.Input.PricingAt.UTC().Format(time.RFC3339Nano), AudioReservation: hold.SnapshotForTask()})
	t.Snapshot.UserAgent, t.Snapshot.SessionID = "", ""
	t.Snapshot.Video = &VideoTaskSnapshot{Preparing: true, Protocol: protocol, AccountPlatform: a.Platform, Quote: *q, DailyLimit: key.Group.DailyLimitUSD, WeeklyLimit: key.Group.WeeklyLimitUSD, MonthlyLimit: key.Group.MonthlyLimitUSD}
	if protocol == VideoProtocolCompatible {
		t.Snapshot.Video.PrincipalHash = compatibleVideoPrincipal(a)
		if t.Snapshot.Video.PrincipalHash == "" {
			return nil, errVideoConflict
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	inserted, err := s.repo.Insert(ctx, t)
	if err != nil {
		retry, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		inserted, err = s.repo.Insert(retry, t)
		done()
	}
	if err != nil || !inserted {
		check, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		existing, readErr := s.repo.Get(check, t.ID)
		stop()
		if readErr != nil || existing == nil || existing.Snapshot.ReconciliationID != t.Snapshot.ReconciliationID {
			// A possibly committed preparation cannot be dispatched by the worker.
			// If no decision can be read, it will be aborted by CAS on its due lease.
			return nil, errors.Join(err, readErr, errVideoConflict)
		}
		t = existing
	}
	hold.DetachForTask()
	ctx, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	if err = s.syncReservation(ctx, t); err != nil {
		return nil, errors.Join(err, s.RejectVideo(ctx, t))
	}
	armed, err := s.saveVideo(ctx, t, VideoTaskChange{Arm: true})
	if err != nil || armed.State != audioPending || armed.Snapshot.Video.Preparing {
		return nil, errors.Join(err, errVideoConflict, s.RejectVideo(ctx, t))
	}
	return armed, nil
}

func (s *AudioTaskService) saveVideo(ctx context.Context, t *VideoTask, change VideoTaskChange) (*VideoTask, error) {
	if change.UpstreamID != "" {
		// Acquire before checking legacy state. The same intent can retry after
		// lost SQL acknowledgements or a concurrent reconciliation. Leave this
		// short lease to expire on uncertainty; SQL remains authoritative once
		// binding succeeds, and a later retry can always reclaim an expired lease.
		if err := s.claimVideoSource(ctx, t.VideoProtocol(), change.UpstreamID, t.AccountID, "durable:"+t.ID, time.Minute); err != nil {
			return nil, err
		}
		accountID, err := s.legacyVideoOwner(ctx, t.VideoProtocol(), change.UpstreamID, t.UserID, t.APIKeyID, &t.GroupID)
		if err != nil {
			return nil, err
		}
		if accountID > 0 && accountID == t.AccountID {
			return nil, errVideoSourceConflict
		}
		change.ForceAlias = accountID > 0 || t.Snapshot.Video.Quote.Media != nil
		if !change.ForceAlias && (t.VideoProtocol() == VideoProtocolGrok || t.VideoProtocol() == VideoProtocolSeedance) {
			claimed, e := s.claimVideoPublicID(ctx, t.VideoProtocol(), change.UpstreamID, t.UserID, t.APIKeyID, t.GroupID, t.AccountID)
			if e != nil {
				return nil, e
			}
			change.ForceAlias = !claimed
		}
	}
	current, err := s.repo.SaveVideo(ctx, t.ID, change)
	if err != nil {
		recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		current, err = s.repo.SaveVideo(recoverCtx, t.ID, change)
		if err != nil {
			check, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			previousErr := err
			current, err = s.repo.Get(check, t.ID)
			if err != nil || current == nil || (change.UpstreamID != "" && current.UpstreamID == "") {
				return nil, errors.Join(err, previousErr)
			}
		}
	}
	if current == nil || current.ID != t.ID || current.VideoProtocol() != t.VideoProtocol() || current.Snapshot.ReconciliationID != t.Snapshot.ReconciliationID {
		return nil, errVideoConflict
	}
	return current, nil
}

// AcceptVideo is safe after ambiguous transport errors only when the provider
// supplied an unambiguous task ID. Never retry the original POST.
func (s *AudioTaskService) AcceptVideo(ctx context.Context, t *VideoTask, id string) (*VideoTask, error) {
	if t.VideoProtocol() == "" || !isSafeUpstreamPathSegment(id) {
		return nil, errVideoConflict
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if t.Snapshot.Video.CandidateSourceConflict && t.UpstreamID == "" {
		return nil, errVideoSourceConflict
	}
	current, err := s.saveVideo(ctx, t, VideoTaskChange{UpstreamID: id})
	if err != nil {
		if t.IsProtocolMedia() && !errors.Is(err, errVideoSourceConflict) {
			// The SQL uniqueness guarantee survives an expired or lost Redis claim.
			if occupied, checkErr := s.repo.VideoIdentityOccupied(ctx, t.VideoProtocol(), id, t.AccountID); checkErr == nil && occupied {
				if current, readErr := s.repo.Get(ctx, t.ID); readErr == nil && current != nil && current.UpstreamID == "" {
					err = errVideoSourceConflict
				}
			}
		}
		if errors.Is(err, errVideoSourceConflict) {
			// A known source collision requires operator verification. Otherwise
			// the worker could bind and charge this duplicate when a legacy claim
			// expires, even though that earlier task was delivered and billed.
			s.MarkVideoUnknownAfterError(ctx, t, id, err)
		}
		return nil, err
	}
	if current.UpstreamID != id {
		return nil, errVideoConflict
	}
	return current, nil
}

func (s *AudioTaskService) RejectVideo(ctx context.Context, t *VideoTask) error {
	return s.ObserveVideo(ctx, t, VideoObservation{Failed: true})
}

// ObserveVideo persists the first trustworthy terminal evidence. Concurrent
// readers use that same frozen amount and the same billing deduplication key.
func (s *AudioTaskService) ObserveVideo(ctx context.Context, t *VideoTask, o VideoObservation) error {
	if t.VideoProtocol() == "" || o.Count < 0 || o.Count > math.MaxInt32 || o.Failed && o.Count != 0 {
		return errVideoConflict
	}
	if o.DurationSeconds < 0 || o.DurationSeconds > math.MaxInt32 {
		return errVideoConflict
	}
	if o.Resolution != "" {
		resolution, ok := LookupVideoBillingResolution(o.Resolution)
		if t.VideoProtocol() != VideoProtocolCompatible {
			resolution, ok = lookupNativeVideoBillingResolution(o.Resolution)
		}
		if !ok {
			return errVideoConflict
		}
		o.Resolution = resolution
	}
	if len(o.Outputs) > 0 {
		if len(o.Outputs) != o.Count || t.VideoProtocol() != VideoProtocolCompatible {
			return errVideoConflict
		}
		for _, spec := range o.Outputs {
			if spec.DurationSeconds < 0 || spec.DurationSeconds > math.MaxInt32 {
				return errVideoConflict
			}
			if spec.Resolution != "" {
				normalized, ok := LookupVideoBillingResolution(spec.Resolution)
				if !ok || normalized != spec.Resolution {
					return errVideoConflict
				}
			}
		}
	}
	if !o.Failed && o.Count == 0 {
		return nil
	}
	// Once stored, a successful observation is immutable. Keep inconsistent
	// evidence pending so a later authoritative GET can correct or fail it.
	if q := t.Snapshot.Video.Quote; q.StrictResolution && !o.Failed {
		q.CompletedOutputs = o.Outputs
		if _, err := q.CustomerCost(o.Count, o.Resolution, o.DurationSeconds); err != nil || o.InvalidSpec {
			slog.Warn("video output does not match frozen pricing", "task_ref", t.Snapshot.ReconciliationID,
				"requested_resolution", q.Input.Resolution, "actual_resolution", o.Resolution, "invalid_spec", o.InvalidSpec)
			return errVideoSpecPending
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	o.ObservedAt = time.Now().UTC()
	current, err := s.saveVideo(ctx, t, VideoTaskChange{Observation: &o})
	if err != nil {
		return err
	}
	winner := current.Snapshot.Video.Observation
	if winner == nil || winner.Failed != o.Failed || winner.Count != o.Count || winner.MediaOutputTier != o.MediaOutputTier || winner.MediaDurationMS != o.MediaDurationMS || winner.DurationSeconds != o.DurationSeconds || winner.Resolution != o.Resolution || winner.InvalidSpec != o.InvalidSpec || !reflect.DeepEqual(winner.Outputs, o.Outputs) {
		return errVideoConflict
	}
	return s.settle(ctx, current)
}

// ExceedsWorkbenchVideoLimit uses the same frozen output evidence and
// prices as settlement. The workbench must not extend an approved wallet hold.
func (t *AudioTask) ExceedsWorkbenchVideoLimit(authorized float64) bool {
	v := t.Snapshot.Video
	if t.Snapshot.WorkbenchJobID == "" || v == nil || v.Observation == nil {
		return false
	}
	q, o := v.Quote, v.Observation
	q.CompletedOutputs = o.Outputs
	cost, err := q.CustomerCost(o.Count, o.Resolution, o.DurationSeconds)
	return err != nil || QuantizeUsageBillingAmount(cost.ActualCost) > min(authorized, QuantizeUsageBillingAmount(q.ReservedAmount))
}

func (s *AudioTaskService) recordVideo(ctx context.Context, t *VideoTask, in *OpenAIRecordUsageInput) error {
	v := t.Snapshot.Video
	quote := v.Quote.withMediaOutput(v.Observation.MediaOutputTier)
	q, o := &quote, v.Observation
	q.CompletedOutputs = o.Outputs
	var cost *CostBreakdown
	var err error
	if q.Media != nil {
		cost, err = q.mediaCost(o.Count, o.MediaDurationMS)
	} else {
		cost, err = q.CustomerCost(o.Count, o.Resolution, o.DurationSeconds)
	}
	if err != nil {
		return err
	}
	t, err = s.reserveTaskSupplement(ctx, t, in, cost.ActualCost)
	if err != nil || t.State == audioSettled {
		return err
	}
	// Under the row lock, restore the original and any committed supplement
	// before each billing attempt, including retries by another process.
	if err = s.syncReservation(ctx, t); err != nil {
		return err
	}
	in.Result = &OpenAIForwardResult{RequestID: t.ID, Model: q.OriginalModel, BillingModel: q.Input.Model, UpstreamModel: q.UpstreamModel,
		VideoQuote: q, VideoResolution: o.Resolution, VideoDurationSeconds: o.DurationSeconds, VideoCount: o.Count, VideoInvalidSpec: o.InvalidSpec,
		Duration: min(GrokVideoE2EDuration(t.Snapshot.Quote.CreatedAt, o.ObservedAt), math.MaxInt32*time.Millisecond)}
	if p := q.Media; p != nil {
		mapping := ChannelMappingResult{ChannelID: p.ChannelID, BillingModelSource: p.BillingSource, MappedModel: q.ChannelMappedModel, Mapped: q.ChannelMappedModel != q.OriginalModel}
		in.ChannelUsageFields = mapping.ToUsageFields(q.OriginalModel, q.UpstreamModel)
		in.Result.VideoCount = 0
		if p.Mode == BillingModeImage {
			in.Result.ImageEndpoint = true
			in.Result.ImageCount = o.Count
			in.Result.ReferenceImageCount = new(p.ReferenceCount)
			in.Result.ImageSize = p.Tier
			in.Result.ImageInputSize = p.Tier
			if o.MediaOutputTier != "" {
				in.Result.ImageOutputSize = o.MediaOutputTier
			}
		} else {
			in.Result.AudioGeneration = true
			in.Result.AudioDurationMS = o.MediaDurationMS
		}
	}
	return s.gateway.RecordUsage(ctx, in)
}

func (s *AudioTaskService) pollVideo(ctx context.Context, t *VideoTask, a *Account) error {
	if t.IsProtocolMedia() {
		_, err := s.pollMedia(ctx, t, a, false)
		return err
	}
	ctx = WithVideoTask(ctx, t)
	switch t.VideoProtocol() {
	case VideoProtocolGrok:
		_, err := s.gateway.ForwardGrokMedia(ctx, nil, a, GrokMediaEndpointVideoStatus, t.PublicID, nil, "")
		return err
	case VideoProtocolCompatible:
		_, err := s.gateway.ForwardCompatibleVideo(ctx, nil, a, CompatibleVideoStatus, t.PublicID, nil, "")
		return err
	case VideoProtocolSeedance:
		_, err := s.gateway.ForwardSeedance(ctx, nil, a, SeedanceEndpointStatus, SeedanceTaskKey(t.PublicID), nil)
		return err
	default:
		return errVideoConflict
	}
}

// Native status and content requests share this delivery gate. An unknown
// status is safe to return only if it contains no consumable output.
func (s *AudioTaskService) observeNativeVideo(ctx context.Context, t *VideoTask, account *Account, body []byte, content bool) error {
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return errVideoConflict
	}
	urlPath, resPath, durationPath, done := "video.url", "video.resolution", "video.duration", "done"
	if t.VideoProtocol() == VideoProtocolSeedance {
		urlPath, resPath, durationPath, done = "content.video_url", "resolution", "duration", "succeeded"
	}
	for _, path := range nativeVideoIdentityPaths(t.VideoProtocol()) {
		if id := gjson.GetBytes(body, path); (id.Exists() || t.VideoProtocol() == VideoProtocolSeedance) && (id.Type != gjson.String || id.String() != t.UpstreamID) {
			return errVideoConflict
		}
	}
	status := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "status").String()))
	artifact := gjson.GetBytes(body, urlPath)
	var o VideoObservation
	switch status {
	case done:
		if !artifact.Exists() || artifact.Type == gjson.Null || artifact.Type == gjson.String && strings.TrimSpace(artifact.String()) == "" {
			o.Failed = true
			break
		}
		if artifact.Type != gjson.String || !s.validNativeVideoURL(t, account, artifact.String()) || seedanceAudioErrorPresent(body) {
			return errVideoConflict
		}
		o.Count = 1
		if d := gjson.GetBytes(body, durationPath); d.Exists() && d.Type != gjson.Null {
			if d.Type == gjson.Number && d.Float() == float64(d.Int()) && d.Int() > 0 && d.Int() <= math.MaxInt32 {
				o.DurationSeconds = int(d.Int())
			} else {
				o.InvalidSpec = true
			}
		}
		if r := gjson.GetBytes(body, resPath); r.Exists() && r.Type != gjson.Null {
			var ok bool
			o.Resolution, ok = lookupNativeVideoBillingResolution(r.String())
			o.InvalidSpec = o.InvalidSpec || !ok
		}
	case "failed", "cancelled", "canceled", "expired":
		o.Failed = true
	}
	if o.Count == 0 && (artifact.Exists() && artifact.Type != gjson.Null && artifact.String() != "" || hasVideoURL(gjson.ParseBytes(body))) {
		return errVideoConflict
	}
	if err := s.ObserveVideo(ctx, t, o); err != nil {
		return err
	}
	if content && o.Count == 0 {
		return errVideoConflict
	}
	return nil
}

func (s *AudioTaskService) validNativeVideoURL(t *VideoTask, account *Account, raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil {
		return false
	}
	if t.VideoProtocol() == VideoProtocolSeedance {
		return parsed.Hostname() != "" && (parsed.Scheme == "https" || parsed.Scheme == "http")
	}
	path := "/videos/" + t.UpstreamID + "/content"
	if raw == path || raw == "/v1"+path {
		return true
	}
	if parsed.Hostname() == "" {
		return false
	}
	if isGrokMediaVideoContentURL(raw, t.UpstreamID) {
		// Match the same validated destination that content forwarding rebuilds.
		target, err := buildGrokMediaURL(account, s.gateway.cfg, GrokMediaEndpointVideoContent, t.UpstreamID)
		if err != nil {
			return false
		}
		expected, err := url.Parse(target)
		return err == nil && parsed.Scheme == expected.Scheme && strings.EqualFold(parsed.Hostname(), expected.Hostname()) &&
			effectiveVideoPort(parsed) == effectiveVideoPort(expected) && parsed.EscapedPath() == expected.EscapedPath() &&
			parsed.RawQuery == "" && parsed.Fragment == ""
	}
	return parsed.Scheme == "https" && (parsed.Port() == "" || parsed.Port() == "443") && strings.EqualFold(parsed.Hostname(), "vidgen.x.ai") && !strings.HasSuffix(parsed.Path, "/content")
}

func effectiveVideoPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func rewriteVideoTaskIdentity(t *VideoTask, body []byte) ([]byte, error) {
	return rewriteNativeVideoIdentity(t.VideoProtocol(), t.UpstreamID, t.PublicID, body)
}

func rewriteNativeVideoIdentity(protocol, raw, public string, body []byte) ([]byte, error) {
	if public == raw {
		return body, nil
	}
	for _, path := range nativeVideoIdentityPaths(protocol) {
		id := gjson.GetBytes(body, path)
		if !id.Exists() {
			continue
		}
		if id.Type != gjson.String || id.String() != raw {
			return nil, errVideoConflict
		}
		var err error
		body, err = sjson.SetBytes(body, path, public)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}

func hasVideoURL(v gjson.Result) bool {
	if v.Type == gjson.String {
		return strings.Contains(v.String(), "://")
	}
	found := false
	if v.IsArray() || v.IsObject() {
		v.ForEach(func(_, x gjson.Result) bool { found = hasVideoURL(x); return !found })
	}
	return found
}

// DeliverVideoCreate binds the provider identity before exposing any bytes.
func (s *AudioTaskService) DeliverVideoCreate(ctx context.Context, c *gin.Context, intent *VideoTask, account *Account, result *OpenAIForwardResult) error {
	id := videoCreateTaskID(result.VideoQuote.Endpoint, result.VideoResponseBody)
	task, err := s.AcceptVideo(ctx, intent, id)
	if err != nil {
		if intent != nil {
			s.MarkVideoUnknownAfterError(ctx, intent, id, err)
			slog.Warn("video acceptance pending reconciliation", "task_ref", intent.Snapshot.ReconciliationID, "upstream_task_id", id)
		}
		return err
	}
	if err = s.observeNativeVideo(ctx, task, account, result.VideoResponseBody, false); err != nil {
		return err
	}
	body, err := rewriteVideoTaskIdentity(task, result.VideoResponseBody)
	if err != nil {
		return err
	}
	if task.VideoProtocol() == VideoProtocolGrok {
		body = rewriteGrokMediaVideoContentURLs(body, id, grokMediaContentProxyURL(c, task.PublicID))
	}
	writeGrokMediaResponse(c, &http.Response{Header: result.ResponseHeaders, StatusCode: result.VideoResponseStatus}, body, s.gateway.responseHeaderFilter)
	return nil
}

func (s *AudioTaskService) reserveTaskSupplement(ctx context.Context, t *VideoTask, in *OpenAIRecordUsageInput, actualCost float64) (*VideoTask, error) {
	v := t.Snapshot.Video
	q := &v.Quote
	// Reserve the excess only under the durable row lock. Competing observers
	// must reuse the winning supplement without competing for the same funds.
	if t.Snapshot.WorkbenchJobID != "" && QuantizeUsageBillingAmount(actualCost) > QuantizeUsageBillingAmount(q.ReservedAmount) {
		return nil, ErrWorkbenchPrice
	}
	if delta := q.AdditionalReservationAmount(actualCost); t.Snapshot.WorkbenchJobID == "" && delta > 0 && v.Additional == nil {
		cache := s.gateway.billingCacheService
		if cache == nil {
			return nil, ErrBillingServiceUnavailable
		}
		var hold *InflightReservation
		var candidate *VideoSupplement
		defer func() { hold.HandlerDone() }()
		rollback := func() {
			hold.Release()
			hold, candidate = nil, nil
		}
		change := VideoTaskChange{ReserveAdditional: func(reserveCtx context.Context, locked *AudioTask, reader MediaChargeAdmissionReader) (*VideoSupplement, func(), error) {
			if candidate == nil {
				// Redis may have restarted after creation. Restore the original
				// admitted hold before checking whether the excess fits.
				if err := cache.syncAudioReservation(reserveCtx, locked.Snapshot.Quote.AudioReservation, false); err != nil {
					return nil, nil, err
				}
				var err error
				key := *in.APIKey
				if locked.IsProtocolMedia() {
					if err := reader.RefreshMediaLimits(reserveCtx, &key); err != nil {
						return nil, nil, ErrBillingServiceUnavailable.WithCause(err)
					}
				}
				hold, err = cache.reserveMediaCharge(reserveCtx, in.User, &key, in.APIKey.Group, in.Subscription, delta, reader)
				if err != nil {
					return nil, nil, err
				}
				candidate = &VideoSupplement{Amount: delta, Hold: hold.SnapshotForTask()}
			}
			return candidate, rollback, nil
		}}
		current, err := s.repo.SaveVideo(ctx, t.ID, change)
		if err != nil && candidate != nil {
			// Retry uncertain commits with the same admitted hold. If the
			// transaction did commit, the row already contains its supplement.
			recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			current, err = s.saveVideo(recoverCtx, t, change)
			cancel()
		}
		if err != nil {
			// The writer may have committed while every acknowledgement and read
			// failed. Do not delete a hold that a peer may already be refreshing.
			// A genuinely unclaimed candidate has a bounded Redis TTL.
			hold.DetachForTask()
			return nil, err
		}
		if current == nil || current.ID != t.ID || current.VideoProtocol() != t.VideoProtocol() || current.Snapshot.ReconciliationID != t.Snapshot.ReconciliationID {
			hold.DetachForTask()
			return nil, errVideoConflict
		}
		if current.State == audioSettled {
			return current, nil
		}
		extra := current.Snapshot.Video.Additional
		if extra == nil || extra.Amount != delta {
			hold.DetachForTask()
			return nil, errVideoConflict
		}
		if extra.Hold != nil && hold != nil && extra.Hold.RequestID == hold.requestID {
			hold.DetachForTask()
		}
		t = current
	}

	return t, nil
}
