package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIAdaptiveSchedulerKeepsWeightedAndStickyOverflowOrder(t *testing.T) {
	settings := &SettingService{settingRepo: adaptiveTestSettings{}}
	ctx := WithGatewayAdaptiveIngress(context.Background(), settings, "test_weighted_overflow", "http")
	_, enabled := gatewayAdaptiveRoute(ctx)
	require.True(t, enabled)
	scheduler := &defaultOpenAIAccountScheduler{service: &OpenAIGatewayService{}}
	var pool []openAIAccountCandidateScore
	for _, id := range []int64{3, 1, 4, 2} {
		pool = append(pool, openAIAccountCandidateScore{
			account: &Account{ID: id}, loadInfo: &AccountLoadInfo{}, score: float64(id),
		})
	}
	plan := openAIAccountLoadPlan{candidates: pool, topK: 2, includeOverflowFallback: true}
	req := OpenAIAccountScheduleRequest{PreviousResponseID: "resp_owner", StickyWeighted: true}
	ranked := selectTopKOpenAICandidates(pool, plan.topK)
	want := buildOpenAIWeightedSelectionOrder(ranked, req)
	want = append(want, pool[3], pool[1])
	require.Equal(t, want, scheduler.buildOpenAISelectionOrder(ctx, req, plan))

	req.PreviousResponseID = ""
	req.StickyAccountID = 3
	want = []openAIAccountCandidateScore{pool[0], pool[2], pool[3], pool[1]}
	require.Equal(t, want, scheduler.buildOpenAISelectionOrder(ctx, req, plan))
	plan.includeOverflowFallback = false
	require.Equal(t, want[:2], scheduler.buildOpenAISelectionOrder(ctx, req, plan))
}

func TestAdaptiveSchedulerSkipsUnusedCostWeights(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	repo := &schedulerCacheTestSettingsRepo{}
	settings := &SettingService{settingRepo: adaptiveTestSettings{}}
	ctx := WithGatewayAdaptiveIngress(t.Context(), settings, "test_cost_weights", "http")
	_, enabled := gatewayAdaptiveRoute(ctx)
	require.True(t, enabled)
	scheduler := &defaultOpenAIAccountScheduler{service: &OpenAIGatewayService{
		rateLimitService: &RateLimitService{settingService: &SettingService{settingRepo: repo}},
	}}
	pool := []openAIAccountCandidateScore{{account: &Account{ID: 1}, loadInfo: &AccountLoadInfo{}}}
	scheduler.adaptiveOpenAIPrimary(ctx, OpenAIAccountScheduleRequest{}, pool, 1, false)
	require.Zero(t, repo.getMultipleCalls)
	scheduler.adaptiveOpenAIPrimary(ctx, OpenAIAccountScheduleRequest{UseUpstreamTokenCost: true}, pool, 1, false)
	require.Equal(t, 1, repo.getMultipleCalls)
}
