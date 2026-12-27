package service

import (
	"context"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// This selector is deliberately NOT an API key. It has no external meaning.
// The billing principal exists only on an in-process request with this package's
// unexported context key. The database FK row is permanently non-authenticating.
const workbenchCredential = "!workbench:"

type workbenchPrincipalKey struct{}

func bindWorkbenchRequest(r *http.Request, job *WorkbenchExecution, user *User, group *Group) (*http.Request, error) {
	if r == nil || job == nil || user == nil || !user.IsActive() || !workbenchGroupEligible(group) ||
		job.ID == "" || job.APIKeyID <= 0 || job.UserID <= 0 || job.UserID != user.ID || job.GroupID != group.ID {
		return nil, ErrWorkbenchOption
	}
	g := *group
	g.FallbackGroupID = nil
	g.FallbackGroupIDOnInvalidRequest = nil
	key := &APIKey{ID: job.APIKeyID, UserID: user.ID, User: user, Group: &g, GroupID: &g.ID, Status: StatusActive, Name: WorkbenchKeyName, WorkbenchJobID: job.ID}
	if r.Method == http.MethodPost {
		key.workbenchHold = job.ReservationCost
		if job.Protocol == "tts" {
			key.workbenchVoiceModel = job.SelectionModel
		}
	}
	ctx := context.WithValue(r.Context(), workbenchPrincipalKey{}, key)
	ctx = context.WithValue(ctx, ctxkey.ClientRequestID, "wb-"+job.ID)
	bound := r.Clone(ctx)
	bound.Header.Set("Authorization", "Bearer "+workbenchCredential)
	return bound, nil
}

// WorkbenchVoiceModel is the server-resolved scheduler alias, never a client header.
func (k *APIKey) WorkbenchVoiceModel() string {
	if k == nil || k.WorkbenchJobID == "" {
		return ""
	}
	return k.workbenchVoiceModel
}

// Filter before ranking, including sticky and load-aware candidate rechecks.
// A public alias may resolve to a different endpoint on a different account.
func workbenchVoiceMismatch(ctx context.Context, account *Account) bool {
	if ctx == nil || account == nil || !account.IsGrok() {
		return false
	}
	k, _ := ctx.Value(workbenchPrincipalKey{}).(*APIKey)
	selected := k.WorkbenchVoiceModel()
	return selected != "" && !WorkbenchVoiceAccount(account, selected)
}

// ReserveWorkbench uses the shared wallet, not a second workbench balance.
// It is deliberately uncapped and rechecks the committed balance after Redis
// admission. Renew until the regular gateway writer releases the last reference.
func (s *BillingCacheService) ReserveWorkbench(ctx context.Context, k *APIKey) (*InflightReservation, error) {
	if k == nil || k.WorkbenchJobID == "" || k.User == nil || k.Group == nil || k.Group.IsSubscriptionType() {
		return nil, ErrBillingServiceUnavailable
	}
	if k.workbenchHold == 0 {
		return nil, nil
	}
	if s == nil || !s.InflightReservationEnabled() {
		return nil, ErrBillingServiceUnavailable
	}
	r, err := s.ReserveMediaCharge(ctx, k.User, k, k.Group, nil, k.workbenchHold)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrBillingServiceUnavailable
	}
	if renewer, ok := s.cache.(InflightBalanceReservationRenewer); ok && renewer != nil {
		r.startRenewal(renewer)
	}
	return r, nil
}

func workbenchBoundIdentity(ctx context.Context, credential string) (*APIKey, error) {
	k, ok := ctx.Value(workbenchPrincipalKey{}).(*APIKey)
	if !ok || k == nil || credential != workbenchCredential || k.WorkbenchJobID == "" {
		return nil, ErrAPIKeyNotFound
	}
	return k, nil
}
