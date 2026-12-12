//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestGatewayAdaptiveClaudeCodeFallback(t *testing.T) {
	const model = "claude-sonnet-4-6"
	origin, fallback := int64(4101), int64(4102)
	primary := &Group{ID: origin, Hydrated: true, Platform: PlatformAnthropic, Status: StatusActive, ClaudeCodeOnly: true, FallbackGroupID: &fallback}
	target := &Group{ID: fallback, Hydrated: true, Platform: PlatformAnthropic, Status: StatusActive}
	accounts := []Account{adaptiveTestAccount(4103, PlatformAnthropic, 1), adaptiveTestAccount(4104, PlatformAnthropic, 2)}
	repo := &mockAccountRepoForPlatform{accounts: accounts, accountsByID: map[int64]*Account{}}
	for i := range accounts {
		accounts[i].GroupIDs = []int64{origin, fallback}
		repo.accountsByID[accounts[i].ID] = &accounts[i]
	}
	svc := &GatewayService{accountRepo: repo, cfg: testConfig(), groupRepo: &mockGroupRepoForGateway{groups: map[int64]*Group{fallback: target}}}
	telemetry := &adaptiveTelemetry{}
	settings := &SettingService{settingRepo: adaptiveTestSettings{}, adaptiveTelemetry: telemetry}
	ctx := context.WithValue(context.Background(), ctxkey.Group, primary)
	ctx = WithGatewayAdaptiveIngress(ctx, settings, "POST /v1/messages", "http")
	ctx = WithGatewayAdaptiveProbeGroup(ctx, &origin)
	ctx = WithAdaptiveChannelModel(ctx, "original-channel-model")
	route, _ := gatewayAdaptiveRoute(ctx)
	for i := range accounts {
		key := adaptiveKey(route, &accounts[i], model)
		for range adaptiveMinimum {
			key.groupID, key.model = fallback, model
			telemetry.observe(key, time.Now(), time.Second/time.Duration(1+3*i), true)
			key.groupID, key.model = origin, "original-channel-model"
			telemetry.observe(key, time.Now(), time.Second/time.Duration(4-3*i), true)
		}
	}
	t.Run("account only", func(t *testing.T) {
		selected, forwardCtx, err := svc.SelectAccountForModelWithContext(ctx, &origin, "", model, nil)
		require.NoError(t, err)
		require.Equal(t, accounts[1].ID, selected.ID)
		require.Equal(t, fallback, forwardCtx.Value(adaptiveProbeGroupKey{}))
		require.Equal(t, model, adaptiveMappedModel(forwardCtx, model)(selected))
	})
	t.Run("selection and observation", func(t *testing.T) {
		result, err := svc.SelectAccountWithLoadAwareness(ctx, &origin, "", model, nil, "", 0)
		require.NoError(t, err)
		if result.ReleaseFunc != nil {
			defer result.ReleaseFunc()
		}
		require.Equal(t, accounts[1].ID, result.Account.ID)
		require.Equal(t, fallback, result.SelectionCtx.Value(adaptiveProbeGroupKey{}))
		require.Equal(t, model, adaptiveMappedModel(result.SelectionCtx, model)(result.Account))
		require.NotEmpty(t, telemetry.recovery.pools)
		for scope := range telemetry.recovery.pools {
			require.Equal(t, fallback, scope.groupID)
		}
		observeAdaptiveCompletion(result.SelectionCtx, result.Account, model, time.Now().Add(-time.Second), 503, false)
		observeAdaptiveCompletion(result.SelectionCtx, result.Account, model, time.Now().Add(-time.Second), 200, true)
		samples := settings.AdaptiveAccountScores(fallback, accounts).Items[1].V1
		require.Len(t, samples, 1)
		require.Equal(t, adaptiveMinimum+2, samples[0].SampleCount)
		require.Len(t, settings.AdaptiveAccountScores(origin, accounts).Items[1].V1, 1)
		require.Equal(t, origin, ctx.Value(adaptiveProbeGroupKey{}))
	})
	t.Run("target channel", func(t *testing.T) {
		ch := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{fallback},
			ModelMapping: map[string]map[string]string{PlatformAnthropic: {model: "target-channel-model"}}}
		svc.channelService = newTestChannelService(makeStandardRepo(ch, map[int64]string{fallback: PlatformAnthropic}))
		result, err := svc.SelectAccountWithLoadAwareness(ctx, &origin, "", model, nil, "", 0)
		require.NoError(t, err)
		if result.ReleaseFunc != nil {
			defer result.ReleaseFunc()
		}
		require.Equal(t, "target-channel-model", adaptiveMappedModel(result.SelectionCtx, model)(result.Account))
	})
}

func TestSelectAccountForModelWithExclusions_UsesFallbackGroupForChannelRestriction(t *testing.T) {
	t.Parallel()

	groupID := int64(10)
	fallbackID := int64(11)
	ch := Channel{
		ID:             1,
		Status:         StatusActive,
		GroupIDs:       []int64{fallbackID},
		RestrictModels: true,
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6"}},
		},
	}
	channelSvc := newTestChannelService(makeStandardRepo(ch, map[int64]string{
		fallbackID: PlatformAnthropic,
	}))
	accountRepo := &mockAccountRepoForPlatform{
		accounts: []Account{
			{ID: 1, Platform: PlatformAnthropic, Priority: 1, Status: StatusActive, Schedulable: true},
		},
		accountsByID: map[int64]*Account{},
	}
	for i := range accountRepo.accounts {
		accountRepo.accountsByID[accountRepo.accounts[i].ID] = &accountRepo.accounts[i]
	}
	groupRepo := &mockGroupRepoForGateway{
		groups: map[int64]*Group{
			groupID: {
				ID:              groupID,
				Platform:        PlatformAnthropic,
				Status:          StatusActive,
				ClaudeCodeOnly:  true,
				FallbackGroupID: &fallbackID,
				Hydrated:        true,
			},
			fallbackID: {
				ID:       fallbackID,
				Platform: PlatformAnthropic,
				Status:   StatusActive,
				Hydrated: true,
			},
		},
	}

	svc := &GatewayService{
		accountRepo:    accountRepo,
		groupRepo:      groupRepo,
		channelService: channelSvc,
		cfg:            testConfig(),
	}

	ctx := context.WithValue(context.Background(), ctxkey.Group, groupRepo.groups[groupID])
	account, err := svc.SelectAccountForModelWithExclusions(ctx, &groupID, "", "claude-sonnet-4-6", nil)
	require.NoError(t, err)
	require.NotNil(t, account)
	require.Equal(t, int64(1), account.ID)
}

func TestSelectAccountWithLoadAwareness_UsesFallbackGroupForChannelRestriction(t *testing.T) {
	t.Parallel()

	groupID := int64(10)
	fallbackID := int64(11)
	ch := Channel{
		ID:             1,
		Status:         StatusActive,
		GroupIDs:       []int64{fallbackID},
		RestrictModels: true,
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6"}},
		},
	}
	channelSvc := newTestChannelService(makeStandardRepo(ch, map[int64]string{
		fallbackID: PlatformAnthropic,
	}))
	accountRepo := &mockAccountRepoForPlatform{
		accounts: []Account{
			{ID: 1, Platform: PlatformAnthropic, Priority: 1, Status: StatusActive, Schedulable: true},
		},
		accountsByID: map[int64]*Account{},
	}
	for i := range accountRepo.accounts {
		accountRepo.accountsByID[accountRepo.accounts[i].ID] = &accountRepo.accounts[i]
	}
	groupRepo := &mockGroupRepoForGateway{
		groups: map[int64]*Group{
			groupID: {
				ID:              groupID,
				Platform:        PlatformAnthropic,
				Status:          StatusActive,
				ClaudeCodeOnly:  true,
				FallbackGroupID: &fallbackID,
				Hydrated:        true,
			},
			fallbackID: {
				ID:       fallbackID,
				Platform: PlatformAnthropic,
				Status:   StatusActive,
				Hydrated: true,
			},
		},
	}

	svc := &GatewayService{
		accountRepo:    accountRepo,
		groupRepo:      groupRepo,
		channelService: channelSvc,
		cfg:            testConfig(),
	}

	ctx := context.WithValue(context.Background(), ctxkey.Group, groupRepo.groups[groupID])
	result, err := svc.SelectAccountWithLoadAwareness(ctx, &groupID, "", "claude-sonnet-4-6", nil, "", 0)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.Account)
	require.Equal(t, int64(1), result.Account.ID)
}
