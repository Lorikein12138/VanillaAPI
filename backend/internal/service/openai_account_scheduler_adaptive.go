package service

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Keep continuity and probe decisions outside the standard scheduler's score
// and overflow paths. A failed trial must leave the sticky owner in place.
func (s *defaultOpenAIAccountScheduler) tryAdaptiveStickyAlternative(
	ctx context.Context, req OpenAIAccountScheduleRequest, account *Account, sessionHash string,
) *AccountSelectionResult {
	if req.DisableStickyEscape || req.PreserveStickyBinding || req.GuardianParentAccountID != 0 {
		return nil
	}
	preferLowRate := req.UseUpstreamTokenCost && s.service.openAIWSSchedulerWeightsForRequest(ctx).UpstreamCost > 0
	trial := s.service.adaptiveOpenAIStickyTrial(ctx, account, req.RequestedModel, req.RequireCompact, preferLowRate)
	if trial == nil {
		return nil
	}
	req.SessionHash, req.StickyAccountID, req.StickyWeighted = "", 0, false
	selection, _, _, _, err := s.selectByLoadBalance(trial, req)
	if !acquiredAdaptiveStickyAlternative(trial, selection, err) {
		return nil
	}
	_ = s.service.bindOpenAIStickySessionDuringSelection(ctx, req.GroupID, sessionHash, selection.Account.ID)
	return selection
}

func (s *OpenAIGatewayService) adaptivePreviousResponseRequiresOwner(ctx context.Context, groupID *int64, responseID string, canRebuild bool) bool {
	route, enabled := gatewayAdaptiveRoute(ctx)
	if !enabled || strings.TrimSpace(responseID) == "" {
		return false
	}
	if route.transport != "ws" || !canRebuild {
		return true
	}
	store := s.getOpenAIWSStateStore()
	if store == nil {
		return false
	}
	// Snapshot the binding before eligibility checks can reject or clear it.
	owner, _ := store.GetResponseAccount(ctx, derefGroupID(groupID), responseID)
	return owner > 0
}

// adaptiveOpenAIPrimary returns a nil primary when the caller should use its
// ordinary top-K and weighted selection. A probe can still precede that order
// but must never displace a fallback or become a waiting candidate.
func (s *defaultOpenAIAccountScheduler) adaptiveOpenAIPrimary(
	ctx context.Context, req OpenAIAccountScheduleRequest, pool []openAIAccountCandidateScore, topK int, explore bool,
) (primary, immediateProbe []openAIAccountCandidateScore) {
	route, enabled := gatewayAdaptiveRoute(ctx)
	if !enabled || route.protected || req.StickyAccountID != 0 || req.StickyPreviousAccountID != 0 ||
		req.GuardianParentAccountID != 0 || req.PreserveStickyBinding || req.PreviousResponseID != "" {
		return nil, nil
	}

	ordered := append([]openAIAccountCandidateScore(nil), pool...)
	sort.SliceStable(ordered, func(i, j int) bool { return isOpenAIAccountCandidateBetter(ordered[i], ordered[j]) })
	rateOrder := openAILegacyUpstreamRateOrder{}
	if req.UseUpstreamTokenCost && s.service.openAIWSSchedulerWeightsForRequest(ctx).UpstreamCost > 0 {
		accounts := make([]*Account, 0, len(ordered))
		for _, item := range ordered {
			accounts = append(accounts, item.account)
		}
		rateOrder = newOpenAILegacyUpstreamRateOrder(accounts, time.Now(), s.service.openAIOAuthSchedulingRateMultiplier(ctx))
	}
	loads := make(map[int64]openAIAccountCandidateScore, len(ordered))
	for _, item := range ordered {
		loads[item.account.ID] = item
	}
	compactPeers := adaptiveOpenAIHealthPeers(req.RequireCompact)
	healthPeers := func(a, b *Account) bool {
		return loads[a.ID].loadInfo.LoadRate < 100 && loads[b.ID].loadInfo.LoadRate < 100 && compactPeers(a, b)
	}
	originalFirst := ordered[0].account.ID
	var normalOrder []openAIAccountCandidateScore
	var streamChoice adaptiveStreamChoice
	options := adaptiveProbeOptions[openAIAccountCandidateScore]{
		waitOrder:    &normalOrder,
		healthPeers:  healthPeers,
		streamChoice: &streamChoice,
		streamModel:  req.RequestedModel,
		canProbe: func(a *Account) bool {
			item := loads[a.ID]
			return !item.loadKnown || a.Concurrency <= 0 || item.loadInfo.CurrentConcurrency < a.Concurrency
		},
	}
	adaptiveFirst, probeBaseline := rankAdaptivePoolWithProbe(ctx, ordered,
		func(item openAIAccountCandidateScore) *Account { return item.account },
		adaptiveOpenAIModel(ctx, req.RequestedModel, req.RequireCompact),
		func(a, b *Account) bool { return healthPeers(a, b) && rateOrder.compare(a, b) == 0 },
		explore && len(req.ExcludedIDs) == 0, options,
	)
	if streamChoice.accountID > 0 {
		for _, item := range ordered {
			if item.account.ID == streamChoice.accountID {
				item.adaptiveProbeOnly = true
				item.streamChoice = &streamChoice
				immediateProbe = []openAIAccountCandidateScore{item}
				break
			}
		}
	}
	if probeBaseline > 0 {
		probe := ordered[0]
		probe.adaptiveProbeOnly = true
		immediateProbe = []openAIAccountCandidateScore{probe}
		ordered = normalOrder
		adaptiveFirst = ordered[0].account.ID != originalFirst
	}
	if adaptiveFirst || adaptiveTextStream(route) {
		return ordered[:topK], immediateProbe
	}
	return nil, immediateProbe
}
