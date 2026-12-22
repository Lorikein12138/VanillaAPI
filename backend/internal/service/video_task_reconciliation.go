package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// MarkVideoUnknown is best effort. Even without this write the armed, unbound
// intent remains recoverable after the in-flight request grace period.
func (s *AudioTaskService) MarkVideoUnknown(ctx context.Context, t *VideoTask, id string) {
	s.MarkVideoUnknownAfterError(ctx, t, id, nil)
}

// Preserve known source conflicts on every persistence attempt, including a
// second attempt by the original request handler after binding fails.
func (s *AudioTaskService) MarkVideoUnknownAfterError(ctx context.Context, t *VideoTask, id string, cause error) {
	if !isSafeUpstreamPathSegment(id) {
		id = ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = s.saveVideo(ctx, t, VideoTaskChange{Unknown: true, CandidateID: id, SourceConflict: errors.Is(cause, errVideoSourceConflict)})
}

type VideoTaskIdentity struct {
	Protocol  string `json:"protocol"`
	AccountID int64  `json:"account_id"`
	UserID    int64  `json:"user_id"`
	APIKeyID  int64  `json:"api_key_id"`
	GroupID   int64  `json:"group_id"`
}

type VideoTaskRecovery struct {
	CandidateID string `json:"candidate_id,omitempty"`
	Reason      string `json:"reason,omitempty"`
	VideoTaskIdentity
	Action     string `json:"action"`
	Confirmed  bool   `json:"confirmed"`
	UpstreamID string `json:"upstream_id"`
}

type VideoTaskStatus struct {
	VideoTaskIdentity
	Reference               string `json:"task_ref"`
	State                   string `json:"state"`
	CreatedAt               string `json:"created_at"`
	Model                   string `json:"model"`
	UpstreamID              string `json:"upstream_id,omitempty"`
	CandidateID             string `json:"candidate_id,omitempty"`
	CandidateSourceConflict bool   `json:"candidate_source_conflict,omitempty"`
	PublicID                string `json:"public_id,omitempty"`
	Unknown                 bool   `json:"unknown"`
}

func videoTaskStatus(t *VideoTask) *VideoTaskStatus {
	v := t.Snapshot.Video
	return &VideoTaskStatus{VideoTaskIdentity: VideoTaskIdentity{v.Protocol, t.AccountID, t.UserID, t.APIKeyID, t.GroupID},
		Reference: t.Snapshot.ReconciliationID, State: t.State, CreatedAt: t.Snapshot.Quote.CreatedAt, Model: v.Quote.OriginalModel, UpstreamID: t.UpstreamID, PublicID: t.PublicID, CandidateID: v.CandidateID, CandidateSourceConflict: v.CandidateSourceConflict,
		Unknown: t.State == audioPending && t.UpstreamID == "" && !v.Preparing && (v.Unknown || GrokVideoE2EDuration(t.Snapshot.Quote.CreatedAt, time.Now()) >= time.Hour)}
}

// ReconcileVideo only links an operator-confirmed ID or confirms non-acceptance.
// The worker uses the original account and the ordinary GET-only delivery gate.
func (s *AudioTaskService) ReconcileVideo(ctx context.Context, ref string, in *VideoTaskRecovery, actorID int64, adminKeyID string) (*VideoTaskStatus, error) {
	if s == nil || actorID <= 0 || uuid.Validate(ref) != nil {
		return nil, errVideoConflict
	}
	t, err := s.repo.FindVideoReference(ctx, ref)
	if err != nil {
		return nil, err
	}
	if t.VideoProtocol() == "" || t.Snapshot.ReconciliationID != ref || t.Snapshot.Video.Quote.AccountID != t.AccountID {
		return nil, errVideoConflict
	}
	status := videoTaskStatus(t)
	if in == nil {
		return status, nil
	}
	if !in.Confirmed || !status.Unknown || in.VideoTaskIdentity != status.VideoTaskIdentity || in.CandidateID != "" && in.CandidateID != status.CandidateID {
		return nil, errVideoConflict
	}
	// Changing or rejecting a provider candidate requires explicit evidence.
	// Compare the observed value again in SQL before replacing the binding.
	reason := strings.TrimSpace(in.Reason)
	if len(reason) > 512 || strings.ContainsFunc(reason, unicode.IsControl) || status.CandidateID != "" && (status.CandidateID != in.UpstreamID || status.CandidateSourceConflict) && (in.CandidateID != status.CandidateID || reason == "") {
		return nil, errVideoConflict
	}
	d := &VideoTaskDecision{CandidateID: status.CandidateID, Reason: reason, Action: in.Action, ActorID: actorID, AdminKeyID: adminKeyID, At: time.Now().UTC()}
	change := VideoTaskChange{Decision: d}
	switch {
	case in.Action == "bind" && isSafeUpstreamPathSegment(in.UpstreamID):
		change.UpstreamID = in.UpstreamID
	case in.Action == "reject" && in.UpstreamID == "":
		change.Observation = &VideoObservation{Failed: true, ObservedAt: d.At}
	default:
		return nil, errVideoConflict
	}
	current, err := s.saveVideo(ctx, t, change)
	if err != nil {
		return nil, err
	}
	if winner := current.Snapshot.Video.Decision; winner == nil || *winner != *d {
		return nil, errVideoConflict
	}
	if err := s.syncReservation(ctx, current); err != nil {
		return nil, err
	}
	return videoTaskStatus(current), nil
}
