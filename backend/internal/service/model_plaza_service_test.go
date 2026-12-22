//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type modelPlazaMembersRepoStub struct {
	AccountRepository
	accountsByGroup map[int64][]Account
	err             error
	calls           map[int64]int
}

func (s *modelPlazaMembersRepoStub) ListAllByGroup(_ context.Context, groupID int64) ([]Account, error) {
	if s.calls != nil {
		s.calls[groupID]++
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.accountsByGroup[groupID], nil
}

// plazaMembersFromGroups 为每个非复合活跃组构造成员快照：启用白名单的组由白名单模型声明，
// 其余组由挂载在该组上的渠道为本组平台提供的模型声明。复合组需要显式成员，不由此推导。
func plazaMembersFromGroups(groups []Group, channels []Channel) *modelPlazaMembersRepoStub {
	accountsByGroup := make(map[int64][]Account)
	for _, group := range groups {
		if group.Platform == PlatformComposite {
			continue
		}
		models := plazaChannelModels(channels, group.ID, group.Platform)
		if group.ModelAllowlist.Enabled {
			models = group.ModelAllowlist.Models
		}
		if len(models) == 0 {
			continue
		}
		accountsByGroup[group.ID] = []Account{plazaMemberAccount(group.Platform, models...)}
	}
	return &modelPlazaMembersRepoStub{accountsByGroup: accountsByGroup, calls: make(map[int64]int)}
}

// plazaMemberAccount 构造声明 models 的成员账号：model_mapping 的 key 即来源声明，value 与声明无关。
func plazaMemberAccount(platform string, models ...string) Account {
	mapping := make(map[string]any, len(models))
	for _, model := range models {
		mapping[model] = model
	}
	return Account{Platform: platform, Credentials: map[string]any{"model_mapping": mapping}}
}

// plazaChannelModels 汇总挂在该组上的活跃渠道为 platform 提供的模型名（定价模型与 mapping 左侧 key）。
func plazaChannelModels(channels []Channel, groupID int64, platform string) []string {
	var models []string
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive || !slices.Contains(ch.GroupIDs, groupID) {
			continue
		}
		for _, pricing := range ch.ModelPricing {
			if pricing.Platform == platform {
				models = append(models, pricing.Models...)
			}
		}
		for name := range ch.ModelMapping[platform] {
			models = append(models, name)
		}
	}
	return models
}

func plazaModelNames(models []PlazaModel) []string {
	names := make([]string, 0, len(models))
	for _, m := range models {
		names = append(names, m.Name)
	}
	return names
}

// newPlazaService 构造 ListGroups 测试用的 ModelPlazaService（不接计费服务：展示定价原样透传）。
func newPlazaService(channels []Channel, groups []Group, pricing *PricingService) *ModelPlazaService {
	return newPlazaServiceWithMembers(channels, groups, plazaMembersFromGroups(groups, channels), pricing)
}

// newPlazaServiceWithMembers 构造使用给定成员快照的广场服务，供需要显式声明来源的用例使用。
func newPlazaServiceWithMembers(channels []Channel, groups []Group, members AccountRepository, pricing *PricingService) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
	}
	return NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: groups}, members, pricing, nil, nil)
}

func plazaPricedChannel(id int64, name string, groupIDs []int64, platform string, models ...string) Channel {
	return Channel{
		ID:       id,
		Name:     name,
		Status:   StatusActive,
		GroupIDs: groupIDs,
		ModelPricing: []ChannelModelPricing{{
			Platform:    platform,
			Models:      models,
			BillingMode: BillingModeToken,
			InputPrice:  testPtrFloat64(3e-6),
			OutputPrice: testPtrFloat64(1.5e-5),
		}},
	}
}

func TestListPlazaGroups_GroupCentricAggregation(t *testing.T) {
	// 两个渠道挂同一分组:模型并入同一 PlazaGroup;无模型的分组不返回。
	channels := []Channel{
		plazaPricedChannel(1, "chA", []int64{10}, "anthropic", "claude-sonnet"),
		plazaPricedChannel(2, "chB", []int64{10}, "anthropic", "claude-opus"),
	}
	groups := []Group{
		{ID: 10, Name: "g-main", Description: "desc", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-empty", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1, "无模型的分组不应返回")
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, "desc", out[0].Description)
	require.Len(t, out[0].Models, 2)
	// 组内模型按名称排序
	require.Equal(t, "claude-opus", out[0].Models[0].Name)
	require.Equal(t, "claude-sonnet", out[0].Models[1].Name)
}

func TestListPlazaGroups_ModelAllowlistFiltersChannelPricingModels(t *testing.T) {
	channels := []Channel{
		{
			ID: 1, Name: "associated-active", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:   PlatformAnthropic,
				Models:     []string{"model-a", "model-b", "model-c"},
				InputPrice: testPtrFloat64(3e-6),
			}},
		},
		{
			ID: 2, Name: "associated-inactive", Status: "inactive", GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:   PlatformAnthropic,
				Models:     []string{"model-inactive"},
				InputPrice: testPtrFloat64(3e-6),
			}},
		},
		{
			ID: 3, Name: "unassociated-active", Status: StatusActive, GroupIDs: []int64{99},
			ModelPricing: []ChannelModelPricing{{
				Platform:   PlatformAnthropic,
				Models:     []string{"model-unassociated"},
				InputPrice: testPtrFloat64(3e-6),
			}},
		},
		{
			ID: 4, Name: "associated-wrong-platform", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:   PlatformOpenAI,
				Models:     []string{"model-wrong-platform"},
				InputPrice: testPtrFloat64(3e-6),
			}},
		},
	}
	groups := []Group{{
		ID:             10,
		Name:           "allowlisted-group",
		Platform:       PlatformAnthropic,
		RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"model-a"},
		},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.Equal(t, "model-a", out[0].Models[0].Name)
}

func TestListPlazaGroups_AutomaticAccountUnionFiltersExistingChannelCandidates(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "associated-active", []int64{10}, PlatformAnthropic,
			"model-a", "model-b", "model-c", "channel-only"),
	}
	groups := []Group{{
		ID:             10,
		Name:           "automatic-group",
		Platform:       PlatformAnthropic,
		RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"legacy-manual-model"}},
	}}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{
		10: {
			{Platform: PlatformAnthropic, Status: StatusDisabled, ErrorMessage: "expired", Schedulable: false, Credentials: map[string]any{
				"model_mapping": map[string]any{"model-a": "model-a", "model-c": "model-c", "renamed": "upstream-model"},
			}},
			{Platform: PlatformAnthropic, Status: StatusError, Schedulable: false, Credentials: map[string]any{
				"model_mapping": map[string]any{"model-c": "model-c", "model-x": "model-x"},
			}},
		},
	}}
	channelRepo := &mockChannelRepository{listAllFn: func(context.Context) ([]Channel, error) { return channels, nil }}
	svc := NewModelPlazaService(channelRepo, &stubGroupRepoForAvailable{activeGroups: groups}, members, nil, nil, nil)

	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"model-a", "model-c"}, []string{out[0].Models[0].Name, out[0].Models[1].Name})
	for _, model := range out[0].Models {
		require.NotEqual(t, "model-x", model.Name, "allowlist entries must not synthesize channel models")
	}
}

func TestListPlazaGroups_AudioMappedPricing(t *testing.T) {
	for _, tc := range []struct {
		name          string
		source        string
		aliasPrice    bool
		groupOverride bool
		want          float64
	}{
		{"mapped target only", BillingModelSourceChannelMapped, false, false, 0.0375},
		{"mapped target preferred", BillingModelSourceChannelMapped, true, false, 0.0375},
		{"requested alias preferred", BillingModelSourceRequested, true, false, 0.075},
		{"requested fallback target", BillingModelSourceRequested, false, false, 0.0375},
		{"group mapped override", BillingModelSourceChannelMapped, true, true, 0.025},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{10},
				BillingModelSource: tc.source,
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{"seed-audio-1.5"}, BillingMode: BillingModeAudio,
					AudioSecondPrice: testPtrFloat64(0.0375), AudioReferenceVideoSecondPrice: testPtrFloat64(0.1125),
				}},
				ModelMapping: map[string]map[string]string{PlatformOpenAI: {"public-audio": "seed-audio-1.5"}},
			}
			if tc.aliasPrice {
				ch.ModelPricing = append(ch.ModelPricing, ChannelModelPricing{
					Platform: PlatformOpenAI, Models: []string{"public-audio"}, BillingMode: BillingModeAudio,
					AudioSecondPrice: testPtrFloat64(0.075), AudioReferenceVideoSecondPrice: testPtrFloat64(0.225),
				})
			}
			g := Group{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 2}
			if tc.groupOverride {
				g.ModelPricing = []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{"seed-audio-1.5"}, BillingMode: BillingModeAudio,
					AudioSecondPrice: testPtrFloat64(0.025), AudioReferenceVideoSecondPrice: testPtrFloat64(0.075),
				}}
			}
			svc := newPlazaServiceWithBilling([]Channel{ch}, []Group{g}, map[int64]string{10: PlatformOpenAI}, nil)
			out, err := svc.ListGroups(context.Background(), false)
			require.NoError(t, err)
			require.Len(t, out, 1)
			require.Len(t, out[0].Models, 1)
			model := out[0].Models[0]
			require.Equal(t, "public-audio", model.Name)
			require.NotNil(t, model.Pricing)
			require.Equal(t, BillingModeAudio, model.Pricing.BillingMode)
			require.NotNil(t, model.OriginalPricing)
			wantOriginal := tc.want
			if tc.groupOverride {
				wantOriginal = 0.0375
			}
			require.Equal(t, wantOriginal, *model.OriginalPricing.AudioSecondPrice)
			require.Equal(t, tc.want, *model.Pricing.AudioSecondPrice)
			require.InDelta(t, tc.want*3, *model.Pricing.AudioReferenceVideoSecondPrice, 1e-12)
		})
	}
}

func TestListPlazaGroups_MappedKeyDisplayAndPricing(t *testing.T) {
	channels := []Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{{Platform: PlatformAnthropic, Models: []string{"client-name"}, InputPrice: testPtrFloat64(3e-6)}}, ModelMapping: map[string]map[string]string{PlatformAnthropic: {"client-name": "upstream-name"}}}}
	groups := []Group{{ID: 10, Platform: PlatformAnthropic, RateMultiplier: 1, ModelAllowlist: GroupModelAllowlist{Enabled: true}}}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {{Platform: PlatformAnthropic, Credentials: map[string]any{"model_mapping": map[string]any{"client-name": "upstream-name"}}}}}}
	svc := NewModelPlazaService(&mockChannelRepository{listAllFn: func(context.Context) ([]Channel, error) { return channels, nil }}, &stubGroupRepoForAvailable{activeGroups: groups}, members, nil, nil, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.Equal(t, "client-name", out[0].Models[0].Name)
	require.NotNil(t, out[0].Models[0].Pricing)
	require.Equal(t, 3e-6, *out[0].Models[0].Pricing.InputPrice)
	require.Equal(t, "upstream-name", members.accountsByGroup[10][0].GetModelMapping()["client-name"])
}

func TestListPlazaGroups_AutomaticAccountReadFailureFailsClosed(t *testing.T) {
	sentinel := errors.New("member read failed")
	groups := []Group{{ID: 10, Platform: PlatformAnthropic, ModelAllowlist: GroupModelAllowlist{Enabled: true}}}
	svc := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(context.Context) ([]Channel, error) { return nil, nil }},
		&stubGroupRepoForAvailable{activeGroups: groups},
		&modelPlazaMembersRepoStub{err: sentinel}, nil, nil, nil,
	)
	out, err := svc.ListGroups(context.Background(), true)
	require.Nil(t, out)
	require.ErrorIs(t, err, sentinel)
}

func TestListPlazaGroups_DisabledModelAllowlistKeepsChannelPricingModels(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "associated-active", []int64{10}, PlatformAnthropic,
			"model-a", "model-b", "model-c"),
	}
	groups := []Group{{
		ID:             10,
		Name:           "allowlist-disabled",
		Platform:       PlatformAnthropic,
		RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{
			Enabled: false,
			Models:  []string{"model-a"},
		},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"model-a", "model-b", "model-c"}, []string{
		out[0].Models[0].Name,
		out[0].Models[1].Name,
		out[0].Models[2].Name,
	})
}

// 白名单词法匹配：`*` 锚定任意位置、大小写不敏感，不做 -thinking / models/ 归一化，
// 基础 ID 不代表 thinking 变体（与网关 Allows 的请求等价规则不同）。
func TestListPlazaGroups_ModelAllowlistWildcardUsesLexicalMatching(t *testing.T) {
	channels := []Channel{
		{
			ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{
				{Platform: PlatformOpenAI, Models: []string{
					"gpt-image-2", "gpt-image-2.5-flare", "gpt-5.6-sol",
				}},
				{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4", "claude-sonnet-4-thinking"}},
			},
		},
	}
	allowlist := GroupModelAllowlist{
		Enabled: true,
		Models:  []string{"GPT-IMAGE-*", "claude-sonnet-4"},
	}
	groups := []Group{{
		ID:             10,
		Name:           "gateway-matching",
		Platform:       PlatformComposite,
		RateMultiplier: 1,
		ModelAllowlist: allowlist,
	}}
	// 成员声明来源：OpenAI 通配 key 与 anthropic 基础 ID；生效白名单为成员 key 的并集。
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {
		plazaMemberAccount(PlatformOpenAI, "GPT-IMAGE-*"),
		plazaMemberAccount(PlatformAnthropic, "claude-sonnet-4"),
	}}}

	out, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.ElementsMatch(t, []string{"claude-sonnet-4", "gpt-image-2", "gpt-image-2.5-flare"}, plazaModelNames(out[0].Models))
}

func TestListPlazaGroups_ModelAllowlistKeepsAllowedUnpricedModel(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "mapping-only", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{
			PlatformAnthropic: {"model-unpriced": "model-unpriced"},
		},
	}}
	groups := []Group{{
		ID:             10,
		Name:           "allowlisted-unpriced",
		Platform:       PlatformAnthropic,
		RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"model-unpriced", "model-not-declared"}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.Equal(t, "model-unpriced", out[0].Models[0].Name)
	require.Nil(t, out[0].Models[0].Pricing)
}

func TestListPlazaGroups_ModelAllowlistOmitsGroupWhenNoModelsMatch(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "associated-active", []int64{10}, PlatformAnthropic, "model-a", "model-b"),
	}
	groups := []Group{{
		ID:             10,
		Name:           "no-allowlist-match",
		Platform:       PlatformAnthropic,
		RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"model-x"}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Empty(t, out)
}

func TestListPlazaGroups_ExposesIndependentVideoRate(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformOpenAI, "grok-imagine-video"),
	}
	groups := []Group{
		{
			ID:                   10,
			Name:                 "video-independent",
			Platform:             PlatformOpenAI,
			RateMultiplier:       0.15,
			ImageRateIndependent: true,
			ImageRateMultiplier:  1.25,
			VideoRateIndependent: true,
			VideoRateMultiplier:  0.25,
		},
		{
			ID:                   20,
			Name:                 "video-group-rate",
			Platform:             PlatformOpenAI,
			RateMultiplier:       0.2,
			ImageRateIndependent: false,
			ImageRateMultiplier:  0.75,
			VideoRateIndependent: false,
			VideoRateMultiplier:  0,
		},
	}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 2)
	byID := make(map[int64]PlazaGroup, len(out))
	for _, group := range out {
		byID[group.ID] = group
	}

	independent := byID[10]
	require.True(t, independent.VideoRateIndependent)
	require.Equal(t, 0.25, independent.VideoRateMultiplier)
	require.True(t, independent.ImageRateIndependent)
	require.Equal(t, 1.25, independent.ImageRateMultiplier)

	groupRate := byID[20]
	require.False(t, groupRate.VideoRateIndependent)
	require.Equal(t, 0.0, groupRate.VideoRateMultiplier)
	require.False(t, groupRate.ImageRateIndependent)
	require.Equal(t, 0.75, groupRate.ImageRateMultiplier)
}

func TestListPlazaGroups_Fable51HasNoImplicitReasoningMultiplier(t *testing.T) {
	ch := plazaPricedChannel(1, "ch", []int64{10}, "anthropic", "claude-fable-5-1")
	svc := newPlazaService([]Channel{ch}, []Group{{ID: 10, Platform: "anthropic"}}, nil)
	groups, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Models, 1)
	require.Empty(t, groups[0].Models[0].Pricing.ReasoningEffortMultipliers)
}

func TestListPlazaGroups_DedupFirstWinsWithPricingUpgrade(t *testing.T) {
	// 同名模型:先见者胜;仅当已存条目无定价而新条目有定价时升级替换。
	unpriced := Channel{
		ID: 1, Name: "alpha", Status: StatusActive, GroupIDs: []int64{10},
		// mapping-only → SupportedModels 产出无定价条目
		ModelMapping: map[string]map[string]string{
			"anthropic": {"claude-sonnet": "claude-sonnet"},
		},
	}
	priced := plazaPricedChannel(2, "beta", []int64{10}, "anthropic", "claude-sonnet")
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}

	// alpha(无价)按名称序先于 beta(有价):先见者无价,应被有价条目升级。
	svc := newPlazaService([]Channel{priced, unpriced}, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.NotNil(t, out[0].Models[0].Pricing, "无价条目应被有价条目升级")
	require.NotNil(t, out[0].Models[0].Pricing.InputPrice)
}

func TestListPlazaGroups_PlatformIsolation(t *testing.T) {
	// 渠道同时有 anthropic/openai 定价,anthropic 分组只应看到 anthropic 模型。
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: "anthropic", Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: "openai", Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "g-claude", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-gpt", Platform: "openai", RateMultiplier: 1},
	}
	svc := newPlazaService([]Channel{ch}, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string][]PlazaModel{}
	for _, g := range out {
		byName[g.Name] = g.Models
	}
	require.Len(t, byName["g-claude"], 1)
	require.Equal(t, "claude-sonnet", byName["g-claude"][0].Name)
	require.Len(t, byName["g-gpt"], 1)
	require.Equal(t, "gpt-5", byName["g-gpt"][0].Name)
}

func TestListPlazaGroups_CompositeIncludesConfiguredConcretePlatforms(t *testing.T) {
	anthropicPrice := 3e-6
	openAIPrice := 2e-6
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"shared-model"}, InputPrice: &anthropicPrice},
			{Platform: PlatformOpenAI, Models: []string{"shared-model"}, InputPrice: &openAIPrice},
			{Platform: "", Models: []string{"empty-platform"}},
			{Platform: PlatformComposite, Models: []string{"nested-composite"}},
			{Platform: "unknown-platform", Models: []string{"unknown-platform"}},
		},
	}
	groups := []Group{{ID: 10, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1}}
	// 复合组不由渠道推导来源，显式给出两个具体平台各自声明的 shared-model。
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {
		plazaMemberAccount(PlatformAnthropic, "shared-model"),
		plazaMemberAccount(PlatformOpenAI, "shared-model"),
	}}}

	out, err := newPlazaServiceWithMembers([]Channel{ch}, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 2, "only concrete platforms are included and same-named models remain distinct")
	require.Equal(t, PlatformAnthropic, out[0].Models[0].Platform)
	require.Equal(t, PlatformOpenAI, out[0].Models[1].Platform)
	require.InDelta(t, anthropicPrice, *out[0].Models[0].Pricing.InputPrice, 1e-12)
	require.InDelta(t, openAIPrice, *out[0].Models[1].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CommandCodeAndClineUseGroupModelKeysAndPlatformPricing(t *testing.T) {
	commandPrice := 0.000011
	clinePrice := 0.000022
	channel := Channel{
		ID:       1,
		Name:     "new-platform-pricing",
		Status:   StatusActive,
		GroupIDs: []int64{10, 15, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformCommandCode, Models: []string{"command-only", "command-target", "command-shared-target", "cross-platform-only", "shared-model", "command-outsider"}, InputPrice: &commandPrice},
			{Platform: PlatformCline, Models: []string{"cline-only", "cline-target", "cline-shared-target", "cross-platform-only", "cross-platform-target", "shared-model", "cline-outsider"}, InputPrice: &clinePrice},
		},
	}
	groups := []Group{
		{ID: 10, Name: "command-code", Platform: PlatformCommandCode, RateMultiplier: 1},
		{ID: 15, Name: "cline", Platform: PlatformCline, RateMultiplier: 1},
		{ID: 20, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1},
	}
	memberWithRenamedMappings := func(platform string, mappings map[string]string) Account {
		raw := make(map[string]any, len(mappings))
		for key, value := range mappings {
			raw[key] = value
		}
		return Account{Platform: platform, Credentials: map[string]any{"model_mapping": raw}}
	}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{
		10: {memberWithRenamedMappings(PlatformCommandCode, map[string]string{
			"shared-model": "command-shared-target",
			"command-only": "command-target",
		})},
		15: {memberWithRenamedMappings(PlatformCline, map[string]string{
			"shared-model": "cline-shared-target",
			"cline-only":   "cline-target",
		})},
		20: {
			memberWithRenamedMappings(PlatformCommandCode, map[string]string{
				"shared-model": "command-shared-target",
				"command-only": "command-target",
			}),
			memberWithRenamedMappings(PlatformCline, map[string]string{
				"shared-model":        "cline-shared-target",
				"cline-only":          "cline-target",
				"cross-platform-only": "cross-platform-target",
			}),
		},
	}}

	out, err := newPlazaServiceWithMembers([]Channel{channel}, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 3)
	byName := map[string]PlazaGroup{}
	for _, group := range out {
		byName[group.Name] = group
	}

	commandModels := byName["command-code"].Models
	require.Equal(t, []string{"command-only", "shared-model"}, plazaModelNames(commandModels))
	for _, model := range commandModels {
		require.Equal(t, PlatformCommandCode, model.Platform)
		require.NotContains(t, []string{"command-target", "command-shared-target", "command-outsider", "cross-platform-only"}, model.Name)
	}

	clineModels := byName["cline"].Models
	require.Equal(t, []string{"cline-only", "shared-model"}, plazaModelNames(clineModels))
	for _, model := range clineModels {
		require.Equal(t, PlatformCline, model.Platform)
		require.NotContains(t, []string{"cline-target", "cline-shared-target", "cline-outsider"}, model.Name)
	}

	compositeModels := byName["composite"].Models
	var sharedByPlatform = make(map[string]PlazaModel)
	var clineCrossPlatformOnly bool
	var compositeNames []string
	for _, model := range compositeModels {
		compositeNames = append(compositeNames, model.Platform+"/"+model.Name)
		if model.Name == "shared-model" {
			sharedByPlatform[model.Platform] = model
		}
		if model.Platform == PlatformCline && model.Name == "cross-platform-only" {
			clineCrossPlatformOnly = true
		}
		require.NotContains(t, []string{"command-target", "command-shared-target", "cline-target", "cline-shared-target", "cross-platform-target", "command-outsider", "cline-outsider"}, model.Name)
	}
	require.ElementsMatch(t, []string{
		PlatformCommandCode + "/command-only",
		PlatformCommandCode + "/shared-model",
		PlatformCline + "/cline-only",
		PlatformCline + "/cross-platform-only",
		PlatformCline + "/shared-model",
	}, compositeNames)
	require.True(t, clineCrossPlatformOnly, "the Cline source key must survive an earlier unsupported Command Code candidate")
	require.Contains(t, sharedByPlatform, PlatformCommandCode)
	require.Contains(t, sharedByPlatform, PlatformCline)
	require.InDelta(t, commandPrice, *sharedByPlatform[PlatformCommandCode].Pricing.InputPrice, 1e-12)
	require.InDelta(t, clinePrice, *sharedByPlatform[PlatformCline].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CompositeAndOrdinaryGroupsDoNotLeakPlatforms(t *testing.T) {
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformOpenAI, Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "anthropic-only", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1},
	}
	// 普通组由渠道推导来源；复合组显式给出两个具体平台各自的成员。
	members := plazaMembersFromGroups(groups, []Channel{ch})
	members.accountsByGroup[20] = []Account{
		plazaMemberAccount(PlatformAnthropic, "claude-sonnet"),
		plazaMemberAccount(PlatformOpenAI, "gpt-5"),
	}

	out, err := newPlazaServiceWithMembers([]Channel{ch}, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, group := range out {
		byName[group.Name] = group
	}
	require.Len(t, byName["anthropic-only"].Models, 1)
	require.Equal(t, []PlazaModel{{
		Name: "claude-sonnet", Platform: PlatformAnthropic, Pricing: byName["anthropic-only"].Models[0].Pricing,
		OriginalPriceSource: "channel", OriginalPricing: byName["anthropic-only"].Models[0].Pricing,
	}}, byName["anthropic-only"].Models)
	require.Len(t, byName["composite"].Models, 2)
	require.Equal(t, []string{"claude-sonnet", "gpt-5"}, []string{
		byName["composite"].Models[0].Name,
		byName["composite"].Models[1].Name,
	})
	require.Equal(t, []string{PlatformAnthropic, PlatformOpenAI}, []string{
		byName["composite"].Models[0].Platform,
		byName["composite"].Models[1].Platform,
	})
}

func TestListPlazaGroups_InactiveChannelSkipped(t *testing.T) {
	inactive := plazaPricedChannel(1, "off", []int64{10}, "anthropic", "claude-sonnet")
	inactive.Status = "inactive"
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService([]Channel{inactive}, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Empty(t, out)
}

func TestListPlazaGroups_SortedByRateMultiplierAsc(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20, 30}, "anthropic", "claude-sonnet"),
	}
	groups := []Group{
		{ID: 10, Name: "b-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "a-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 30, Name: "cheap", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 3)
	require.Equal(t, "cheap", out[0].Name, "倍率低者在前")
	require.Equal(t, "a-standard", out[1].Name, "同倍率按名称")
	require.Equal(t, "b-standard", out[2].Name)
}

func TestListPlazaGroups_GlobalFallbackIsNotOriginalPricing(t *testing.T) {
	pricing := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"catalog-only": {Mode: "chat", InputCostPerToken: 3e-6, OutputCostPerToken: 15e-6},
	})
	channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{PlatformAnthropic: {"catalog-only": "catalog-only"}},
	}
	svc := newPlazaService([]Channel{channel}, []Group{{ID: 10, Platform: PlatformAnthropic}}, pricing)
	out, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	model := out[0].Models[0]
	require.NotNil(t, model.Pricing)
	require.Nil(t, model.OriginalPricing)
	require.Nil(t, model.OfficialPricing)
}

func TestListPlazaGroups_OfficialPricingFill(t *testing.T) {
	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"claude-sonnet": {
			Mode:                                "chat",
			InputCostPerToken:                   3e-6,
			OutputCostPerToken:                  1.5e-5,
			CacheCreationInputTokenCost:         3.75e-6,
			CacheCreationInputTokenCostAbove1hr: 6e-6,
			CacheReadInputTokenCost:             3e-7,
		},
		"token-absent": {Mode: "image_generation", TokenPricingAbsent: true, OutputCostPerImage: 0.04},
	})
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10}, "anthropic", "claude-sonnet", "unknown-model", "token-absent"),
	}
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService(channels, groups, pricingSvc)
	// 官方价与计费同源：需要计费服务与解析器（官方参考不查渠道，解析器无需渠道服务）。
	svc.billingService = NewBillingService(&config.Config{}, pricingSvc)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 3)

	byName := map[string]PlazaModel{}
	for _, m := range out[0].Models {
		byName[m.Name] = m
	}
	// 命中:填充完整官方价(含 1h 缓存写入)
	official := byName["claude-sonnet"].OfficialPricing
	require.NotNil(t, official)
	require.InDelta(t, 3e-6, *official.InputPrice, 1e-12)
	require.InDelta(t, 6e-6, *official.CacheWrite1hPrice, 1e-12)
	require.InDelta(t, 3e-7, *official.CacheReadPrice, 1e-12)
	// 未命中:nil(GetModelPricing 的 claude 系列模糊匹配对非 claude 名不生效)
	require.Nil(t, byName["unknown-model"].OfficialPricing)
	// TokenPricingAbsent 条目不作为官方 token 价展示
	require.Nil(t, byName["token-absent"].OfficialPricing)
}

func TestListPlazaGroups_GroupImagePriceOverridesChannelPricing(t *testing.T) {
	// 图片计费模型:档位价按实收口径合成(分组图片价 > 渠道档位价 > 渠道默认按次价),
	// 分组独立倍率字段透传;未配图片价的分组保持渠道定价原样。
	perReq := 0.2
	tier4K := 0.3
	imgPrice := 0.02
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"gpt-image-2"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: &perReq,
			Intervals:       []PricingInterval{{TierLabel: "4K", PerRequestPrice: &tier4K}},
		}},
	}}
	groups := []Group{
		{ID: 10, Name: "g-media", Platform: "openai", RateMultiplier: 1,
			ImagePrice1K: &imgPrice, ImageRateIndependent: true, ImageRateMultiplier: 1,
			VideoRateIndependent: true, VideoRateMultiplier: 0.7},
		{ID: 20, Name: "g-plain", Platform: "openai", RateMultiplier: 0.1},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, g := range out {
		byName[g.Name] = g
	}

	media := byName["g-media"]
	require.True(t, media.ImageRateIndependent)
	require.True(t, media.VideoRateIndependent)
	require.InDelta(t, 0.7, media.VideoRateMultiplier, 1e-9)
	require.InDelta(t, 1.0, media.ImageRateMultiplier, 1e-9)
	require.Len(t, media.Models, 1)
	p := media.Models[0].Pricing
	require.NotNil(t, p)
	require.Len(t, p.Intervals, 3)
	tierPrices := map[string]float64{}
	for _, iv := range p.Intervals {
		require.NotNil(t, iv.PerRequestPrice)
		tierPrices[iv.TierLabel] = *iv.PerRequestPrice
	}
	require.InDelta(t, 0.02, tierPrices["1K"], 1e-9, "1K 用分组图片价")
	require.InDelta(t, 0.2, tierPrices["2K"], 1e-9, "2K 分组未配,回落渠道默认按次价")
	require.InDelta(t, 0.3, tierPrices["4K"], 1e-9, "4K 分组未配,回落渠道档位价")

	plain := byName["g-plain"]
	require.False(t, plain.ImageRateIndependent)
	require.False(t, plain.VideoRateIndependent)
	require.Len(t, plain.Models, 1)
	pp := plain.Models[0].Pricing
	require.NotNil(t, pp)
	require.Len(t, pp.Intervals, 1, "未配分组图片价:渠道定价原样")
	require.InDelta(t, 0.2, *pp.PerRequestPrice, 1e-9)

	// 合成为克隆,渠道原始定价不被修改
	require.Len(t, channels[0].ModelPricing[0].Intervals, 1)
}

func TestListPlazaGroups_GroupModelImagePricingWinsOverGroupImageTiers(t *testing.T) {
	groupImage1K, groupImage2K, groupImage4K := 0.05, 0.055, 0.06
	model1K, model2K, model4K := 0.05, 0.075, 0.1
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"yeahzi-image"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.2),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1,
		ImagePrice1K: &groupImage1K, ImagePrice2K: &groupImage2K, ImagePrice4K: &groupImage4K,
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"yeahzi-image"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.1),
			Intervals: []PricingInterval{
				{TierLabel: "1K", PerRequestPrice: &model1K},
				{TierLabel: "2K", PerRequestPrice: &model2K},
				{TierLabel: "4K", PerRequestPrice: &model4K},
			},
		}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	p := out[0].Models[0].Pricing
	require.Equal(t, BillingModeImage, p.BillingMode)
	require.Len(t, p.Intervals, 3)
	tierPrices := map[string]float64{}
	for _, iv := range p.Intervals {
		require.NotNil(t, iv.PerRequestPrice)
		tierPrices[iv.TierLabel] = *iv.PerRequestPrice
	}
	require.InDelta(t, 0.05, tierPrices["1K"], 1e-9)
	require.InDelta(t, 0.075, tierPrices["2K"], 1e-9)
	require.InDelta(t, 0.1, tierPrices["4K"], 1e-9)
}

func TestListPlazaGroups_GroupModelFlatImagePriceWinsOverGroupImageTiers(t *testing.T) {
	groupPrice := 0.2
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: "openai", Models: []string{"gemini-3.1-flash-lite-image"},
			BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(0.2),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1,
		ImagePrice1K: &groupPrice,
		ModelPricing: []ChannelModelPricing{{
			Platform: "openai", Models: []string{"gemini-3.1-flash-lite-image"},
			BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(0.1),
		}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	p := out[0].Models[0].Pricing
	require.Equal(t, BillingModeImage, p.BillingMode)
	require.NotNil(t, p.PerRequestPrice)
	require.InDelta(t, 0.1, *p.PerRequestPrice, 1e-9)
	require.Empty(t, p.Intervals, "模型级固定价不应被分组图片档位覆盖")
}

func TestListPlazaGroups_GroupImagePriceIgnoredForNonImageModes(t *testing.T) {
	// token 模式定价不受分组图片价影响。
	imgPrice := 0.02
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, "openai", "gpt-5")}
	groups := []Group{{ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1, ImagePrice1K: &imgPrice}}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	p := out[0].Models[0].Pricing
	require.NotNil(t, p)
	require.Empty(t, p.Intervals)
	require.NotNil(t, p.InputPrice)
	require.Nil(t, p.PerRequestPrice)
}

func TestListPlazaGroups_Image8KTierShownOnlyWhenExplicitlyPriced(t *testing.T) {
	p1K, p2K, p4K, p8K := 0.03, 0.05, 0.11, 0.34
	ch8K := 0.35

	t.Run("hides 8K when neither group nor channel configures 8K", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-3-pro-image"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.134),
			}},
		}}
		groups := []Group{{
			ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1,
			ImagePrice1K: &p1K, ImagePrice2K: &p2K, ImagePrice4K: &p4K,
		}}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), false)
		require.NoError(t, err)
		require.Len(t, out, 1)
		p := out[0].Models[0].Pricing
		require.Len(t, p.Intervals, 3)
		labels := []string{p.Intervals[0].TierLabel, p.Intervals[1].TierLabel, p.Intervals[2].TierLabel}
		require.Equal(t, []string{"1K", "2K", "4K"}, labels)
	})

	t.Run("shows 8K when group configures ImagePrice8K", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-nano-banana-3"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.05),
			}},
		}}
		groups := []Group{{
			ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1,
			ImagePrice1K: &p1K, ImagePrice2K: &p2K, ImagePrice4K: &p4K, ImagePrice8K: &p8K,
		}}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), false)
		require.NoError(t, err)
		p := out[0].Models[0].Pricing
		require.Len(t, p.Intervals, 4)
		require.Equal(t, "8K", p.Intervals[3].TierLabel)
		require.InDelta(t, 0.34, *p.Intervals[3].PerRequestPrice, 1e-9)
	})

	t.Run("shows channel 8K when channel interval configures 8K and group overrides it when set", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10, 11},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-nano-banana-3"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.05),
				Intervals: []PricingInterval{
					{TierLabel: "8K", PerRequestPrice: &ch8K},
				},
			}},
		}}
		groups := []Group{
			{ID: 10, Name: "g-channel-8k", Platform: PlatformGemini, RateMultiplier: 1, ImagePrice1K: &p1K},
			{ID: 11, Name: "g-group-8k", Platform: PlatformGemini, RateMultiplier: 1, ImagePrice1K: &p1K, ImagePrice8K: &p8K},
		}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), false)
		require.NoError(t, err)
		require.Len(t, out, 2)
		byName := map[string]*ChannelModelPricing{}
		for _, g := range out {
			byName[g.Name] = g.Models[0].Pricing
		}
		require.Len(t, byName["g-channel-8k"].Intervals, 4)
		require.Equal(t, "8K", byName["g-channel-8k"].Intervals[3].TierLabel)
		require.InDelta(t, 0.35, *byName["g-channel-8k"].Intervals[3].PerRequestPrice, 1e-9)

		require.Len(t, byName["g-group-8k"].Intervals, 4)
		require.Equal(t, "8K", byName["g-group-8k"].Intervals[3].TierLabel)
		require.InDelta(t, 0.34, *byName["g-group-8k"].Intervals[3].PerRequestPrice, 1e-9)
	})
}

func TestListPlazaGroups_RepoErrorsPropagate(t *testing.T) {
	sentinel := errors.New("boom")
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, sentinel },
	}
	svc := NewModelPlazaService(repo, &stubGroupRepoForAvailable{}, nil, nil, nil, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.Nil(t, out)
	require.ErrorIs(t, err, sentinel)

	svc2 := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, nil }},
		&stubGroupRepoForAvailable{listActiveErr: sentinel},
		nil, nil, nil, nil,
	)
	out2, err2 := svc2.ListGroups(context.Background(), true)
	require.Nil(t, out2)
	require.ErrorIs(t, err2, sentinel)
}

// newPlazaServiceWithBilling 构造接入计费服务与解析器的广场服务：解析器的渠道服务与广场共用同一份渠道数据。
func newPlazaServiceWithBilling(channels []Channel, groups []Group, groupPlatforms map[int64]string, catalog *PricingService) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, _ []int64) (map[int64]string, error) {
			return groupPlatforms, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := NewBillingService(&config.Config{}, catalog)
	return NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: groups}, plazaMembersFromGroups(groups, channels), catalog, bs, NewModelPricingResolver(cs, bs))
}

func plazaModelsByName(models []PlazaModel) map[string]PlazaModel {
	out := make(map[string]PlazaModel, len(models))
	for _, m := range models {
		out[m.Name] = m
	}
	return out
}

func TestListGroups_TokenLadderFollowsGroupToggle(t *testing.T) {
	// 同一渠道挂开启/关闭阶梯的两个分组：实付档位随分组开关，官方阶梯不受影响。
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"gpt-5.4"}, BillingMode: BillingModeToken}},
	}}
	groups := []Group{
		{ID: 10, Name: "on", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true},
		{ID: 20, Name: "off", Platform: PlatformOpenAI, RateMultiplier: 2, LongContextPricingEnabled: false},
	}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI, 20: PlatformOpenAI},
		newStubPricingServiceFromJSON(t, openAILadderCatalogJSON))
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 2)

	on, off := out[0], out[1]
	require.True(t, on.LongContextPricingEnabled)
	require.False(t, off.LongContextPricingEnabled)

	onModel := on.Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, onModel.LongContextBasis)
	require.Len(t, onModel.Pricing.Intervals, 2)
	require.Equal(t, "≤272K", onModel.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">272K", onModel.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 2.5e-6, *onModel.Pricing.InputPrice, 1e-15)
	require.InDelta(t, 5e-6, *onModel.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 22.5e-6, *onModel.Pricing.Intervals[1].OutputPrice, 1e-15)
	require.InDelta(t, 5e-6, *onModel.Pricing.Intervals[1].CacheWritePrice, 1e-15)
	require.InDelta(t, 0.5e-6, *onModel.Pricing.Intervals[1].CacheReadPrice, 1e-15)

	offModel := off.Models[0]
	require.Empty(t, offModel.LongContextBasis)
	require.Empty(t, offModel.Pricing.Intervals)
	require.InDelta(t, 2.5e-6, *offModel.Pricing.InputPrice, 1e-15)

	for _, m := range []PlazaModel{onModel, offModel} {
		require.NotNil(t, m.OfficialPricing)
		require.Len(t, m.OfficialPricing.Intervals, 2, "官方阶梯不受分组开关影响")
		require.InDelta(t, 5e-6, *m.OfficialPricing.Intervals[1].InputPrice, 1e-15)
		require.InDelta(t, 2.5e-6, *m.OfficialPricing.InputPrice, 1e-15)
	}
}

func TestListGroups_GeminiCatalogLadderShownWholeRequest(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{PlatformGemini: {"gemini-2.5-pro": "gemini-2.5-pro"}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformGemini},
		newStubPricingServiceFromJSON(t, geminiLadderCatalogJSON))
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 1)
	m := out[0].Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 2)
	require.Equal(t, "≤200K", m.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">200K", m.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 2.5e-6, *m.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 15e-6, *m.Pricing.Intervals[1].OutputPrice, 1e-15)
	// 官方参考价与实付同源：都来自目录数据的阶梯字段
	require.NotNil(t, m.OfficialPricing)
	require.Len(t, m.OfficialPricing.Intervals, 2)
}

func TestListGroups_GroupTokenCardOverridesChannelPricing(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet-4")}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true,
		ModelPricing: []ChannelModelPricing{{Models: []string{"claude-sonnet-*"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(1e-6)}},
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.OriginalPricing)
	require.Equal(t, 3e-6, *m.OriginalPricing.InputPrice)
	require.InDelta(t, 1e-6, *m.Pricing.InputPrice, 1e-15, "分组价卡优先于渠道平价")
	require.InDelta(t, 15e-6, *m.Pricing.OutputPrice, 1e-15, "卡未配置的项回落目录价")
	require.Empty(t, m.Pricing.Intervals)
}

func TestListGroups_ImageModelKeepsTierSynthesisWithBilling(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.04),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true,
		ImagePrice1K: testPtrFloat64(0.02),
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI}, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.Equal(t, BillingModeImage, m.Pricing.BillingMode)
	require.Empty(t, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 3)
	require.InDelta(t, 0.02, *m.Pricing.Intervals[0].PerRequestPrice, 1e-12)
	require.InDelta(t, 0.04, *m.Pricing.Intervals[1].PerRequestPrice, 1e-12)
}

func TestListGroups_CatalogMissingStillShowsChannelFlatPricing(t *testing.T) {
	// 目录查不到的模型：计费按渠道平价（未配置项 $0），广场单档展示渠道平价，官方价为空。
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "unknown-model-xyz")}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.Pricing)
	require.InDelta(t, 3e-6, *m.Pricing.InputPrice, 1e-15)
	require.Empty(t, m.Pricing.Intervals)
	require.Nil(t, m.Pricing.CacheWritePrice, "目录无价且渠道未配置 → 无价")
	require.Nil(t, m.OfficialPricing)
}

func TestOfficialPricingStableSnapshot(t *testing.T) {
	const catalogAJSON = `{"gpt-5.4":{"litellm_provider":"openai","mode":"chat",
		"input_cost_per_token":2.5e-6,"output_cost_per_token":15e-6,
		"cache_read_input_token_cost":0.25e-6,"cache_creation_input_token_cost":3.75e-6,
		"cache_creation_input_token_cost_above_1hr":8e-6,
		"input_cost_per_token_above_200k_tokens":5e-6,"output_cost_per_token_above_200k_tokens":30e-6,
		"cache_read_input_token_cost_above_200k_tokens":0.5e-6,"cache_creation_input_token_cost_above_200k_tokens":6e-6,
		"cache_creation_input_token_cost_above_1hr_above_200k_tokens":10e-6}}`
	const catalogBJSON = `{"gpt-5.4":{"litellm_provider":"openai","mode":"chat",
		"input_cost_per_token":7.5e-6,"output_cost_per_token":45e-6,
		"cache_read_input_token_cost":0.75e-6,"cache_creation_input_token_cost":11.25e-6,
		"cache_creation_input_token_cost_above_1hr":24e-6,
		"input_cost_per_token_above_100k_tokens":15e-6,"output_cost_per_token_above_100k_tokens":90e-6,
		"cache_read_input_token_cost_above_100k_tokens":1.5e-6,"cache_creation_input_token_cost_above_100k_tokens":18e-6,
		"cache_creation_input_token_cost_above_1hr_above_100k_tokens":36e-6}}`
	catalogA := newStubPricingServiceFromJSON(t, catalogAJSON)
	catalogB := newStubPricingServiceFromJSON(t, catalogBJSON)
	catalog := newStubPricingServiceFromJSON(t, catalogAJSON)
	bs := NewBillingService(&config.Config{}, catalog)
	resolver := NewModelPricingResolver(nil, bs)
	svc := &ModelPlazaService{billingService: bs, resolver: resolver}

	validateSnapshot := func(got *PlazaOfficialPricing) error {
		if got == nil || len(got.Intervals) != 2 {
			return errors.New("official pricing summary or context tiers missing")
		}
		if got.InputPrice == nil || got.OutputPrice == nil || got.CacheWritePrice == nil || got.CacheWrite1hPrice == nil || got.CacheReadPrice == nil {
			return errors.New("one of the five official summary prices is missing")
		}
		for _, value := range []float64{*got.InputPrice, *got.OutputPrice, *got.CacheWritePrice, *got.CacheWrite1hPrice, *got.CacheReadPrice} {
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return errors.New("official summary contains an invalid price")
			}
		}
		topInput := got.Intervals[1].InputPrice
		if topInput == nil {
			return errors.New("top context tier input price missing")
		}
		switch {
		case math.Abs(*got.InputPrice-2.5e-6) < 1e-15:
			if math.Abs(*got.OutputPrice-15e-6) > 1e-15 || math.Abs(*got.CacheWritePrice-3.75e-6) > 1e-15 ||
				math.Abs(*got.CacheWrite1hPrice-8e-6) > 1e-15 || math.Abs(*got.CacheReadPrice-0.25e-6) > 1e-15 || math.Abs(*topInput-5e-6) > 1e-15 {
				return errors.New("catalog A summary and tiers came from different generations")
			}
		case math.Abs(*got.InputPrice-7.5e-6) < 1e-15:
			if math.Abs(*got.OutputPrice-45e-6) > 1e-15 || math.Abs(*got.CacheWritePrice-11.25e-6) > 1e-15 ||
				math.Abs(*got.CacheWrite1hPrice-24e-6) > 1e-15 || math.Abs(*got.CacheReadPrice-0.75e-6) > 1e-15 || math.Abs(*topInput-15e-6) > 1e-15 {
				return errors.New("catalog B summary and tiers came from different generations")
			}
		default:
			return errors.New("summary does not match either controlled catalog")
		}
		return nil
	}

	// Check each generation explicitly before racing reloads.
	for _, source := range []*PricingService{catalogA, catalogB} {
		catalog.mu.Lock()
		catalog.pricingData = source.pricingData
		catalog.mu.Unlock()
		if err := validateSnapshot(svc.lookupOfficialPricing(context.Background(), "gpt-5.4", make(map[string]*PlazaOfficialPricing))); err != nil {
			t.Fatal(err)
		}
	}

	stop := make(chan struct{})
	var swapper sync.WaitGroup
	swapper.Add(1)
	go func() {
		defer swapper.Done()
		useB := false
		for {
			select {
			case <-stop:
				return
			default:
			}
			source := catalogA
			if useB {
				source = catalogB
			}
			catalog.mu.Lock()
			catalog.pricingData = source.pricingData
			catalog.mu.Unlock()
			useB = !useB
		}
	}()

	const requests = 100
	results := make([]*PlazaOfficialPricing, requests)
	requestErrors := make([]error, requests)
	var workers sync.WaitGroup
	for i := range results {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			results[index] = svc.lookupOfficialPricing(context.Background(), "gpt-5.4", make(map[string]*PlazaOfficialPricing))
			requestErrors[index] = validateSnapshot(results[index])
		}(i)
	}
	workers.Wait()
	close(stop)
	swapper.Wait()
	for _, err := range requestErrors {
		require.NoError(t, err)
	}

	// Nil dependencies and missing official prices keep their existing degradation.
	require.Nil(t, (&ModelPlazaService{}).lookupOfficialPricing(context.Background(), "gpt-5.4", nil))
	missingBilling := NewBillingService(&config.Config{}, &PricingService{pricingData: map[string]*LiteLLMModelPricing{}})
	missingResolver := NewModelPricingResolver(nil, missingBilling)
	missing := (&ModelPlazaService{billingService: missingBilling, resolver: missingResolver}).lookupOfficialPricing(context.Background(), "unknown-official-model", make(map[string]*PlazaOfficialPricing))
	require.Nil(t, missing)

	invalidCatalog := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"gpt-5.4": {
			Mode: "chat", InputCostPerToken: math.NaN(), OutputCostPerToken: 1e-5,
			LongContextInputTokenThreshold: 10, LongContextInputCostMultiplier: 2,
		},
	}}
	invalidBilling := NewBillingService(&config.Config{}, invalidCatalog)
	invalidResolver := NewModelPricingResolver(nil, invalidBilling)
	degraded := (&ModelPlazaService{billingService: invalidBilling, resolver: invalidResolver}).lookupOfficialPricing(
		context.Background(), "gpt-5.4", make(map[string]*PlazaOfficialPricing),
	)
	require.NotNil(t, degraded, "a schedule probe error retains the official summary")
	require.Empty(t, degraded.Intervals)

	channels := []Channel{plazaPricedChannel(1, "shared", []int64{10, 20}, PlatformAnthropic,
		"claude-opus-4-6", "claude-opus-4-6-thinking")}
	groups := []Group{
		{ID: 10, Name: "native", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "antigravity", Platform: PlatformAnthropic, RateMultiplier: 1},
	}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{
		10: {plazaMemberAccount(PlatformAnthropic, "claude-opus-4-6")},
		20: {plazaMemberAccount(PlatformAntigravity, "claude-opus-4-6-thinking")},
	}}
	isolated, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, isolated, 2)
	byName := make(map[string][]string, len(isolated))
	for _, group := range isolated {
		byName[group.Name] = plazaModelNames(group.Models)
	}
	require.Equal(t, []string{"claude-opus-4-6"}, byName["native"])
	require.Equal(t, []string{"claude-opus-4-6-thinking"}, byName["antigravity"])
}

func TestListGroups_TimePricingPassthrough(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformDeepseek, Models: []string{"deepseek-chat"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(0.28e-6), OutputPrice: testPtrFloat64(0.42e-6),
			TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
		}},
	}}
	groups := []Group{{ID: 10, Name: "cn", Platform: PlatformDeepseek, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformDeepseek}, nil)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.TimePricing)
	require.Equal(t, "Asia/Shanghai", m.TimePricing.Timezone)
	require.Len(t, m.TimePricing.Periods, 1)
	require.InDelta(t, 0.5, m.TimePricing.Periods[0].Multiplier, 1e-12)
	// 展示单价为标准时段价
	require.InDelta(t, 0.28e-6, *m.Pricing.InputPrice, 1e-15)
}

// 原生 Anthropic 的基础 ID 与 Antigravity 显式声明的 thinking 变体互不借用：
// 组内谁声明谁展示，基础 ID 不代表 thinking 变体，thinking 变体也不代表基础 ID。
func TestListPlazaGroups_ThinkingCatalogIsolation(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10, 20, 30}, PlatformAnthropic,
		"claude-opus-4-6", "claude-opus-4-6-thinking", "claude-sonnet-4-6")}
	groups := []Group{
		{ID: 10, Name: "native-only", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "antigravity-only", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 30, Name: "both", Platform: PlatformAnthropic, RateMultiplier: 1},
	}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{
		10: {plazaMemberAccount(PlatformAnthropic, "claude-opus-4-6")},
		20: {plazaMemberAccount(PlatformAntigravity, "claude-opus-4-6-thinking")},
		30: {
			plazaMemberAccount(PlatformAnthropic, "claude-opus-4-6"),
			plazaMemberAccount(PlatformAntigravity, "claude-opus-4-6-thinking"),
		},
	}}

	out, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 3)
	byName := map[string][]string{}
	for _, group := range out {
		byName[group.Name] = plazaModelNames(group.Models)
	}
	require.Equal(t, []string{"claude-opus-4-6"}, byName["native-only"])
	require.Equal(t, []string{"claude-opus-4-6-thinking"}, byName["antigravity-only"])
	require.Equal(t, []string{"claude-opus-4-6", "claude-opus-4-6-thinking"}, byName["both"])
}

// 成员账号仓储不可用时整体失败关闭，不退化为按渠道推导来源。
func TestListPlazaGroups_MissingMemberRepositoryFailsClosed(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet")}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1}}

	out, err := newPlazaServiceWithMembers(channels, groups, nil, nil).ListGroups(context.Background(), true)

	require.Nil(t, out)
	require.ErrorContains(t, err, "account group member repository is unavailable")
}

// 未启用白名单的组同样读取成员，成员读取失败不得被忽略。
func TestListPlazaGroups_DisabledMemberReadFailureFailsClosed(t *testing.T) {
	sentinel := errors.New("disabled group member read failed")
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet")}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1,
		ModelAllowlist: GroupModelAllowlist{Enabled: false},
	}}

	out, err := newPlazaServiceWithMembers(channels, groups, &modelPlazaMembersRepoStub{err: sentinel}, nil).ListGroups(context.Background(), true)

	require.Nil(t, out)
	require.ErrorIs(t, err, sentinel)
}

// 无成员的组不展示任何候选，即使挂载的渠道提供了模型。
func TestListPlazaGroups_GroupWithoutMembersOmitted(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformAnthropic, "claude-sonnet")}
	groups := []Group{
		{ID: 10, Name: "no-members", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "with-member", Platform: PlatformAnthropic, RateMultiplier: 1},
	}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{
		20: {plazaMemberAccount(PlatformAnthropic, "claude-sonnet")},
	}}

	out, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, "with-member", out[0].Name)
	require.Equal(t, []string{"claude-sonnet"}, plazaModelNames(out[0].Models))
}

// 账号暂停（不可调度）或异常不影响来源声明：目录只表达组已声明的模型。
func TestListPlazaGroups_PausedMembersStillDeclare(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet", "claude-opus")}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1}}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {
		{Platform: PlatformAnthropic, Status: StatusActive, Schedulable: false, Credentials: map[string]any{
			"model_mapping": map[string]any{"claude-sonnet": "claude-sonnet"},
		}},
		{Platform: PlatformAnthropic, Status: StatusError, ErrorMessage: "expired", Schedulable: false, Credentials: map[string]any{
			"model_mapping": map[string]any{"claude-opus": "claude-opus"},
		}},
	}}}

	out, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.ElementsMatch(t, []string{"claude-opus", "claude-sonnet"}, plazaModelNames(out[0].Models))
}

// 复合组中同名模型只由其所属平台的成员声明：另一平台的同名候选不得借来源显示。
func TestListPlazaGroups_CompositeSameNameDeclaredOnlyByOwningPlatform(t *testing.T) {
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"shared"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformOpenAI, Models: []string{"shared", "other"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{{ID: 10, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1}}
	members := &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {
		plazaMemberAccount(PlatformAnthropic, "shared"),
		plazaMemberAccount(PlatformOpenAI, "other"),
	}}}

	out, err := newPlazaServiceWithMembers([]Channel{ch}, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 1)
	got := make([]string, 0, len(out[0].Models))
	for _, m := range out[0].Models {
		got = append(got, m.Platform+"/"+m.Name)
	}
	require.ElementsMatch(t, []string{PlatformAnthropic + "/shared", PlatformOpenAI + "/other"}, got)
}

// 每个活跃分组恰好读取一次成员快照，启用白名单与否都读取。
func TestListPlazaGroups_ReadsMembersOncePerActiveGroup(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformAnthropic, "claude-sonnet", "claude-opus")}
	groups := []Group{
		{ID: 10, Name: "enabled", Platform: PlatformAnthropic, RateMultiplier: 1,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"claude-sonnet"}}},
		{ID: 20, Name: "disabled", Platform: PlatformAnthropic, RateMultiplier: 1},
	}
	members := plazaMembersFromGroups(groups, channels)

	out, err := newPlazaServiceWithMembers(channels, groups, members, nil).ListGroups(context.Background(), true)

	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Equal(t, map[int64]int{10: 1, 20: 1}, members.calls)
}

func TestListGroupsOfficialPricingSwitchKeepsCatalogBackedPayablePrices(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{PlatformGemini: {"gemini-2.5-pro": "gemini-2.5-pro"}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1.5, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformGemini},
		newStubPricingServiceFromJSON(t, geminiLadderCatalogJSON))

	ctx := context.Background()
	on, err := svc.ListGroups(ctx, true)
	require.NoError(t, err)
	require.Len(t, on, 1)
	require.Len(t, on[0].Models, 1)
	model := &on[0].Models[0]
	require.NotNil(t, model.OfficialPricing)
	require.Len(t, model.OfficialPricing.Intervals, 2)
	require.Len(t, model.Pricing.Intervals, 2)
	require.InDelta(t, 2.5e-6, *model.Pricing.Intervals[1].InputPrice, 1e-15)

	off, err := svc.ListGroups(ctx, false)
	require.NoError(t, err)
	model.OfficialPricing = nil
	require.Equal(t, on, off)
}

func TestBuiltinFallbackWarnOnlyForUnconfiguredBilling(t *testing.T) {
	const model = "gpt-5.6-luna"
	const warning = "Using fallback pricing for model: " + model
	const groupID = int64(10)
	ctx := context.Background()
	group := Group{ID: groupID, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1}
	plaza := newPlazaServiceWithBilling([]Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{groupID},
		ModelMapping: map[string]map[string]string{PlatformOpenAI: {model: model}},
	}}, []Group{group}, map[int64]string{groupID: PlatformOpenAI}, nil)
	billing := plaza.billingService
	logs := captureStdLog(t)

	partial := ChannelModelPricing{
		Platform: PlatformOpenAI, Models: []string{model},
		InputPrice: float64Ptr(0.4e-6), OutputPrice: float64Ptr(0),
	}
	direct, err := billing.GetModelPricingWithChannel(model, &partial)
	require.NoError(t, err)
	require.Equal(t, 0.4e-6, direct.InputPricePerToken)
	require.Zero(t, direct.OutputPricePerToken)
	require.Equal(t, 0.02e-6, direct.CacheReadPricePerToken)

	channelResolver := NewModelPricingResolver(newChannelServiceWithPricings(groupID, []ChannelModelPricing{partial}), billing)
	input := CostInput{
		Ctx: ctx, Model: model, GroupID: &group.ID, Group: &group, Resolver: channelResolver,
		Tokens:         UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000},
		RateMultiplier: 1,
	}
	resolved := channelResolver.Resolve(ctx, PricingInput{Model: model, GroupID: &group.ID, Group: &group})
	require.Equal(t, PricingSourceChannel, resolved.Source)
	channelCost, err := billing.CalculateCostUnified(input)
	require.NoError(t, err)
	require.InDelta(t, 0.4, channelCost.InputCost, 1e-12)
	require.Zero(t, channelCost.OutputCost)
	require.InDelta(t, 0.02, channelCost.CacheReadCost, 1e-12)

	groupWithPricing := group
	groupWithPricing.ModelPricing = []ChannelModelPricing{partial}
	input.Group = &groupWithPricing
	resolved = channelResolver.Resolve(ctx, PricingInput{Model: model, GroupID: &group.ID, Group: input.Group})
	require.Equal(t, PricingSourceGroup, resolved.Source)
	groupCost, err := billing.CalculateCostUnified(input)
	require.NoError(t, err)
	require.Equal(t, channelCost, groupCost)

	for _, showOfficial := range []bool{false, true} {
		groups, err := plaza.ListGroups(ctx, showOfficial)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		require.Len(t, groups[0].Models, 1)
		displayed := groups[0].Models[0]
		require.NotNil(t, displayed.Pricing)
		require.NotNil(t, displayed.Pricing.InputPrice)
		require.InDelta(t, 0.2e-6, *displayed.Pricing.InputPrice, 1e-15)
		if showOfficial {
			require.NotNil(t, displayed.OfficialPricing)
			require.Equal(t, float64Ptr(0.2e-6), displayed.OfficialPricing.InputPrice)
		} else {
			require.Nil(t, displayed.OfficialPricing)
		}
	}

	apiKey := &APIKey{Group: &group}
	gateway := &GatewayService{billingService: billing, resolver: plaza.resolver}
	openaiGateway := &OpenAIGatewayService{resolver: plaza.resolver}
	require.True(t, gateway.hasResolvableTokenPricing(ctx, model, apiKey))
	require.Nil(t, openaiGateway.resolveOpenAIChannelPricing(ctx, model, apiKey))
	require.NotContains(t, logs.String(), warning)

	input.Group = &group
	input.Resolver = plaza.resolver
	cost, err := billing.CalculateCostUnified(input)
	require.NoError(t, err)
	require.InDelta(t, 0.2, cost.InputCost, 1e-12)
	require.InDelta(t, 1.2, cost.OutputCost, 1e-12)
	require.Equal(t, 1, strings.Count(logs.String(), warning))

	input.Model = strings.ToUpper(model)
	_, err = billing.CalculateCostUnified(input)
	require.NoError(t, err)
	_, err = billing.GetModelPricing(model)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(logs.String(), "Using fallback pricing for model: "))
}

func TestListPlazaGroups_OriginalCurrencyByChannel(t *testing.T) {
	var channels []Channel
	var groups []Group
	currencies := []string{"", "CNY", "USD"}
	for i, currency := range currencies {
		id := int64(i + 1)
		ch := plazaPricedChannel(id, "channel", []int64{id}, "openai", "same")
		ch.ModelPricing[0].OriginalCurrency = currency
		channels = append(channels, ch)
		groups = append(groups, Group{ID: id, Platform: "openai", RateMultiplier: 2})
	}
	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, out, 3)
	for _, g := range out {
		require.Equal(t, currencies[g.ID-1], g.Models[0].OriginalPricing.OriginalCurrency)
		require.Equal(t, 3e-6, *g.Models[0].Pricing.InputPrice)
	}
	channels[0].ModelPricing[0].OriginalCurrency = "EUR"
	require.Error(t, validateChannelConfig(channels[0].ModelPricing, nil))
}

func TestListGroups_CatalogOriginalPricingByGroup(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformOpenAI, "gpt-5.4", "unknown-gpt-5.4-xyz")}
	channels[0].ModelPricing[0].OriginalCurrency = "CNY"
	groups := []Group{
		{ID: 10, Name: "channel", Platform: PlatformOpenAI, RateMultiplier: 1},
		{ID: 20, Name: "catalog", Platform: PlatformOpenAI, RateMultiplier: 2, ModelPlazaOriginalPriceSource: "catalog"},
	}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI, 20: PlatformOpenAI}, newStubPricingServiceFromJSON(t, openAILadderCatalogJSON))
	out, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	require.Len(t, out, 2)
	channel := plazaModelsByName(out[0].Models)
	catalog := plazaModelsByName(out[1].Models)
	require.Equal(t, "CNY", channel["gpt-5.4"].OriginalPricing.OriginalCurrency)
	require.Equal(t, "USD", catalog["gpt-5.4"].OriginalPricing.OriginalCurrency)
	require.Equal(t, ContextPricingBasisWholeRequest, catalog["gpt-5.4"].OriginalLongContextBasis)
	require.Len(t, catalog["gpt-5.4"].OriginalPricing.Intervals, 2)
	require.InDelta(t, 5e-6, *catalog["gpt-5.4"].OriginalPricing.Intervals[1].InputPrice, 1e-15)
	require.Equal(t, channel["gpt-5.4"].Pricing, catalog["gpt-5.4"].Pricing)
	require.Nil(t, catalog["unknown-gpt-5.4-xyz"].OriginalPricing)
	require.NotNil(t, catalog["unknown-gpt-5.4-xyz"].Pricing)
}

func TestListGroups_CatalogOriginalUsesMappedModel(t *testing.T) {
	ch := plazaPricedChannel(1, "ch", []int64{10}, PlatformOpenAI, "client-alias")
	ch.BillingModelSource = BillingModelSourceRequested
	ch.ModelMapping = map[string]map[string]string{PlatformOpenAI: {"client-alias": "gpt-5.4"}}
	groups := []Group{{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPlazaOriginalPriceSource: "catalog"}}
	svc := newPlazaServiceWithBilling([]Channel{ch}, groups, map[int64]string{10: PlatformOpenAI}, newStubPricingServiceFromJSON(t, openAILadderCatalogJSON))
	out, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.Equal(t, "client-alias", m.Name)
	require.NotNil(t, m.OriginalPricing)
	require.InDelta(t, 2.5e-6, *m.OriginalPricing.InputPrice, 1e-15)
	require.InDelta(t, 3e-6, *m.Pricing.InputPrice, 1e-15)
}

func TestListGroups_CatalogImagePriceAndReferenceFees(t *testing.T) {
	ch := Channel{ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{{
		Platform: PlatformOpenAI, Models: []string{"image-model"}, BillingMode: BillingModeImage, OriginalCurrency: "CNY", PerRequestPrice: testPtrFloat64(0.1), FreeReferenceImages: intPtr(1), ExcessImagePrice: testPtrFloat64(0.05),
	}}}
	groups := []Group{{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPlazaOriginalPriceSource: "catalog", ImagePrice1K: testPtrFloat64(0.02)}}
	catalog := newStubPricingServiceFromJSON(t, `{"image-model":{"mode":"image_generation","output_cost_per_image":0.04}}`)
	svc := newPlazaServiceWithBilling([]Channel{ch}, groups, map[int64]string{10: PlatformOpenAI}, catalog)
	out, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.OriginalPricing)
	require.Equal(t, "USD", m.OriginalPricing.OriginalCurrency)
	require.Equal(t, 0.04, *m.OriginalPricing.PerRequestPrice)
	require.Nil(t, m.OriginalPricing.ExcessImagePrice)
	require.Equal(t, 0.02, *m.Pricing.Intervals[0].PerRequestPrice)
	require.Equal(t, 1, *m.Pricing.FreeReferenceImages)
	require.Equal(t, 0.05, *m.Pricing.ExcessImagePrice)
}

func TestListGroups_CatalogExplicitZeroDoesNotInventAbsentPrice(t *testing.T) {
	ch := plazaPricedChannel(1, "ch", []int64{10}, PlatformOpenAI, "free-token-test", "partial-token-test")
	ch.ModelPricing = append(ch.ModelPricing, ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"free-image-test", "missing-image-test"}, BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(0.1)})
	groups := []Group{{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPlazaOriginalPriceSource: "catalog"}}
	catalog := newStubPricingServiceFromJSON(t, `{
		"free-token-test":{"mode":"chat","input_cost_per_token":0,"output_cost_per_token":0,"cache_creation_input_token_cost":0},
		"partial-token-test":{"mode":"chat","output_cost_per_token":0,"cache_read_input_token_cost":0},
		"free-image-test":{"mode":"image_generation","output_cost_per_image":0},
		"missing-image-test":{"mode":"image_generation","output_cost_per_image_token":0.01}
	}`)
	svc := newPlazaServiceWithBilling([]Channel{ch}, groups, map[int64]string{10: PlatformOpenAI}, catalog)
	out, err := svc.ListGroups(context.Background(), true)
	require.NoError(t, err)
	models := plazaModelsByName(out[0].Models)
	free := models["free-token-test"].OriginalPricing
	require.NotNil(t, free)
	require.Equal(t, testPtrFloat64(0), free.InputPrice)
	require.Equal(t, testPtrFloat64(0), free.OutputPrice)
	require.Equal(t, testPtrFloat64(0), free.CacheWritePrice)
	require.Nil(t, free.CacheReadPrice)
	require.Nil(t, models["free-token-test"].OfficialPricing, "legacy optional reference retains existing zero semantics")
	partial := models["partial-token-test"].OriginalPricing
	require.NotNil(t, partial)
	require.Nil(t, partial.InputPrice)
	require.Equal(t, testPtrFloat64(0), partial.OutputPrice)
	require.Equal(t, testPtrFloat64(0), partial.CacheReadPrice)
	require.Equal(t, testPtrFloat64(0), models["free-image-test"].OriginalPricing.PerRequestPrice)
	require.Nil(t, models["missing-image-test"].OriginalPricing)
}

func TestListPlazaGroups_VideoDurationTiersUseSettlementPrecedence(t *testing.T) {
	model := "video-model"
	groupCard := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo,
		VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: new(5), PerRequestPrice: new(0.0)}}}
	channelCard := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo, OriginalCurrency: "CNY",
		VideoRequestPriceTiers: []VideoRequestPriceTier{{MaxDurationSeconds: new(10), PerRequestPrice: new(0.5)}}}
	channels := []Channel{{ID: 1, Name: "video", Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{channelCard}}}
	group := Group{ID: 10, Name: "video", Platform: PlatformOpenAI, RateMultiplier: 2,
		VideoRateIndependent: true, VideoRateMultiplier: 1.5, VideoPrice720P: new(0.1), ModelPricing: []ChannelModelPricing{groupCard}}
	svc := newPlazaServiceWithBilling(channels, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
	result, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Len(t, result[0].Models, 1)
	displayed := result[0].Models[0]
	require.Equal(t, BillingModeVideo, displayed.Pricing.BillingMode)
	require.Equal(t, "CNY", displayed.OriginalPricing.OriginalCurrency)
	require.Equal(t, channelCard.VideoRequestPriceTiers, displayed.OriginalPricing.VideoRequestPriceTiers)
	require.Equal(t, 1.5, result[0].VideoRateMultiplier)
	for _, test := range []struct {
		resolution string
		duration   int
		price      float64
		unit       string
		matched    bool
	}{
		{"720p", 5, 0, VideoPricingUnitPerRequest, true},
		{"720p", 6, 0.1, VideoPricingUnitPerSecond, true},
		{"480p", 6, 0.5, VideoPricingUnitPerRequest, true},
		{"480p", 11, 0, VideoPricingUnitPerSecond, false},
	} {
		selection := SelectVideoCardPricing(displayed.Pricing, VideoPricingInput{Model: model, Resolution: test.resolution, DurationSeconds: test.duration}, "display")
		require.Equal(t, test.matched, selection.Matched, "%+v", test)
		if test.matched {
			require.Equal(t, test.unit, selection.Unit)
			require.Equal(t, test.price, selection.UnitPrice)
		}
	}
}

func TestListPlazaGroups_CompatibleVideoFixedOverrideAndLegacyEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name, platform, modelType string
		compatible                bool
		want                      float64
	}{
		{"composite", PlatformComposite, "video", true, 0.25},
		{"unclassified", PlatformOpenAI, "", true, 0.25},
		{"native", PlatformOpenAI, "video", false, 0.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := "video-model"
			channel := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo,
				VideoRequestPriceTiers: []VideoRequestPriceTier{{PerRequestPrice: new(0.5)}}}
			group := Group{ID: 10, Platform: tc.platform, ModelType: tc.modelType, ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModePerRequest, PerRequestPrice: new(0.25)}}}
			service := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{channel}}}, []Group{group}, map[int64]string{10: tc.platform}, nil)
			account := plazaMemberAccount(PlatformOpenAI, model)
			account.Type = AccountTypeAPIKey
			account.Credentials["base_url"] = "https://video.example.com"
			account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: tc.compatible}
			service.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {account}}}
			result, err := service.ListGroups(context.Background(), false)
			require.NoError(t, err)
			require.Len(t, result, 1)
			selection := SelectVideoCardPricing(result[0].Models[0].Pricing, VideoPricingInput{Model: model, Resolution: "720p", DurationSeconds: 5}, "display")
			require.True(t, selection.Matched)
			require.Equal(t, tc.want, selection.UnitPrice)
			if tc.compatible {
				require.Equal(t, "/v1/video/generations", result[0].Models[0].VideoPricingEndpoint)
			} else {
				require.Empty(t, result[0].Models[0].VideoPricingEndpoint)
			}
		})
	}
}

func TestListPlazaGroups_CompatibleVideoRejectsImplicitPrices(t *testing.T) {
	model := "video-model"
	for _, tc := range []struct {
		name        string
		groupCard   *ChannelModelPricing
		compatible  bool
		wantMissing bool
	}{
		{"compatible-partial", nil, true, true},
		{"native-partial", nil, false, false},
		{"compatible-shadowed", &ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeImage}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo, Intervals: []PricingInterval{{TierLabel: "720p", PerRequestPrice: new(0.0)}}}
			group := Group{ID: 10, Platform: PlatformOpenAI}
			if tc.groupCard != nil {
				group.ModelPricing = []ChannelModelPricing{*tc.groupCard}
			}
			service := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{channel}}}, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
			account := plazaMemberAccount(PlatformOpenAI, model)
			account.Type = AccountTypeAPIKey
			account.Credentials["base_url"] = "https://video.example.com"
			account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: tc.compatible}
			service.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {account}}}
			result, err := service.ListGroups(context.Background(), false)
			require.NoError(t, err)
			pricing := result[0].Models[0].Pricing
			missing := SelectVideoCardPricing(pricing, VideoPricingInput{Model: model, Resolution: "480p", DurationSeconds: 5}, "display")
			require.Equal(t, !tc.wantMissing, missing.Matched)
			if tc.groupCard == nil {
				zero := SelectVideoCardPricing(pricing, VideoPricingInput{Model: model, Resolution: "720p", DurationSeconds: 5}, "display")
				require.True(t, zero.Matched)
				require.Zero(t, zero.UnitPrice)
			}
		})
	}
}

func TestListPlazaGroups_VideoReasoningEffortFollowsPriceSource(t *testing.T) {
	model := "mixed-video"
	groupCard := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo,
		ReasoningEffortMultipliers: map[string]float64{"high": 2}, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: new(5), PerRequestPrice: new(0.25)}}}
	channel := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo,
		ReasoningEffortMultipliers: map[string]float64{"high": 3}, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MinDurationSeconds: 5, MaxDurationSeconds: new(10), PerRequestPrice: new(0.25)}}}
	group := Group{ID: 10, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{groupCard}}
	service := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{channel}}}, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
	result, err := service.ListGroups(context.Background(), false)
	require.NoError(t, err)
	pricing := result[0].Models[0].Pricing
	require.Empty(t, pricing.ReasoningEffortMultipliers)
	require.Len(t, pricing.VideoRequestPriceTiers, 2)
	require.Equal(t, map[string]map[string]float64{"video-720p-0-5": {"high": 2}, "video-720p-5-10": {"high": 3}}, result[0].Models[0].VideoPriceReasoning)
}

func TestListPlazaGroups_CompatibleVideoSeparatesOtherRequestPricing(t *testing.T) {
	model := "shared-request"
	channel := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model, "ordinary-request"}, BillingMode: BillingModePerRequest, PerRequestPrice: new(0.5)}
	group := Group{ID: 10, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModePerRequest, PerRequestPrice: new(0.25)}}}
	service := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{channel}}}, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
	account := plazaMemberAccount(PlatformOpenAI, model)
	account.Type = AccountTypeAPIKey
	account.Credentials["base_url"] = "https://video.example.com"
	account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
	service.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {account, plazaMemberAccount(PlatformOpenAI, "ordinary-request")}}}
	result, err := service.ListGroups(context.Background(), false)
	require.NoError(t, err)
	models := plazaModelsByName(result[0].Models)
	ordinary := models["ordinary-request"]
	require.Equal(t, BillingModePerRequest, ordinary.Pricing.BillingMode)
	require.Nil(t, ordinary.CompatibleVideoPricing)
	shared := models[model]
	require.Equal(t, BillingModePerRequest, shared.Pricing.BillingMode)
	require.NotNil(t, shared.CompatibleVideoPricing)
	selection := SelectVideoCardPricing(shared.CompatibleVideoPricing, VideoPricingInput{Model: model, Resolution: "720p", DurationSeconds: 5}, "display")
	require.Equal(t, 0.25, selection.UnitPrice)
}

func TestListPlazaGroups_CompatibleVideoMappedAccountCapability(t *testing.T) {
	for _, tc := range []struct {
		name, declared    string
		passthrough, want bool
	}{
		{"mapped-target", "target-video", false, true},
		{"alias-only", "public-video", false, false},
		{"filtered-passthrough", "public-video", true, false},
		{"filtered-passthrough-target", "target-video", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const public, target = "public-video", "target-video"
			card := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{target}, BillingMode: BillingModeVideo,
				Intervals: []PricingInterval{{TierLabel: "720p", PerRequestPrice: new(0.1)}}}
			channels := []Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, BillingModelSource: BillingModelSourceChannelMapped,
				ModelMapping: map[string]map[string]string{PlatformOpenAI: {public: target}}, ModelPricing: []ChannelModelPricing{card}}}
			group := Group{ID: 10, Platform: PlatformOpenAI}
			svc := newPlazaServiceWithBilling(channels, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
			account := plazaMemberAccount(PlatformOpenAI, tc.declared)
			account.Type = AccountTypeAPIKey
			account.Credentials["base_url"] = "https://video.example.com"
			account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
			if tc.passthrough {
				account.Extra["openai_passthrough"] = true
				account.Extra["openai_passthrough_model_filter"] = true
			}
			svc.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {plazaMemberAccount(PlatformOpenAI, public), account}}}
			result, err := svc.ListGroups(context.Background(), false)
			require.NoError(t, err)
			model := plazaModelsByName(result[0].Models)[public]
			require.Equal(t, tc.want, model.VideoPricingEndpoint != "")
			missing := SelectVideoCardPricing(model.Pricing, VideoPricingInput{Resolution: "480p", DurationSeconds: 5}, "display")
			require.Equal(t, !tc.want, missing.Matched)
		})
	}
}

func TestListPlazaGroups_CompatibleVideoQuoteModelPrecedence(t *testing.T) {
	const public, target, upstream = "public-video", "target-video", "wire-video"
	for _, tc := range []struct {
		name, source                                  string
		includeUpstream, includeTarget, secondAccount bool
		want                                          float64
		longer                                        bool
	}{
		{"requested", BillingModelSourceRequested, true, true, false, 0.7, true},
		{"mapped", BillingModelSourceChannelMapped, true, true, false, 0.5, true},
		{"upstream", BillingModelSourceUpstream, true, true, false, 0.25, false},
		{"upstream-fallback", BillingModelSourceUpstream, false, true, false, 0.5, true},
		{"mapped-fallback-upstream", BillingModelSourceChannelMapped, true, false, false, 0.25, false},
		{"different-accounts", BillingModelSourceUpstream, true, true, true, -1, false},
		{"shared-accounts", BillingModelSourceRequested, true, true, true, 0.7, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := func(model string, price float64) ChannelModelPricing {
				maximum := 5
				if model == public || model == target {
					maximum = 10
				}
				return ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeVideo,
					VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: &maximum, PerRequestPrice: &price}}}
			}
			cards := []ChannelModelPricing{card(public, 0.7), card("wire-other", 0.4)}
			if tc.includeTarget {
				cards = append(cards, card(target, 0.5))
			}
			if tc.includeUpstream {
				cards = append(cards, card(upstream, 0.25))
			}
			channels := []Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, BillingModelSource: tc.source,
				ModelMapping: map[string]map[string]string{PlatformOpenAI: {public: target}}, ModelPricing: cards}}
			group := Group{ID: 10, Platform: PlatformOpenAI, RateMultiplier: 1}
			svc := newPlazaServiceWithBilling(channels, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
			account := plazaMemberAccount(PlatformOpenAI, target)
			account.Type = AccountTypeAPIKey
			account.Credentials["model_mapping"] = map[string]any{target: upstream}
			account.Credentials["base_url"] = "https://video.example.com"
			account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
			accounts := []Account{plazaMemberAccount(PlatformOpenAI, public), account}
			if tc.secondAccount {
				second := account
				second.Credentials = map[string]any{"base_url": "https://second.example.com", "model_mapping": map[string]any{target: "wire-other"}}
				accounts = append(accounts, second)
			}
			svc.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: accounts}}
			result, err := svc.ListGroups(context.Background(), false)
			require.NoError(t, err)
			model := plazaModelsByName(result[0].Models)[public]
			selection := SelectVideoCardPricing(model.Pricing, VideoPricingInput{Resolution: "720p", DurationSeconds: 5}, "display")
			if tc.want < 0 {
				require.True(t, model.VideoPriceDependsOnAccount)
				require.False(t, selection.Matched)
			} else {
				require.False(t, model.VideoPriceDependsOnAccount)
				require.True(t, selection.Matched)
				require.Equal(t, tc.want, selection.UnitPrice)
			}
			require.Equal(t, tc.longer, SelectVideoCardPricing(model.Pricing, VideoPricingInput{Resolution: "720p", DurationSeconds: 6}, "display").Matched)
			// Compare against real quote resolution; no upstream transport is needed.
			gateway := &OpenAIGatewayService{billingService: svc.billingService, resolver: svc.resolver, channelService: svc.resolver.channelService}
			key := &APIKey{GroupID: &group.ID, Group: &group}
			var actualPrices []float64
			for _, routeAccount := range accounts[1:] {
				wire := routeAccount.GetMappedModel(target)
				quote, err := gateway.resolveVideoQuote(t.Context(), key, &routeAccount, CompatibleVideoCreate, public, target, wire, "application/json", []byte(`{"model":"`+wire+`","duration":5,"resolution":"720p"}`))
				require.NoError(t, err)
				require.NotNil(t, quote)
				actualPrices = append(actualPrices, quote.Customer.UnitPrice)
				if tc.want >= 0 {
					require.Equal(t, selection.UnitPrice, quote.Customer.UnitPrice)
				}
				longerQuote, err := gateway.resolveVideoQuote(t.Context(), key, &routeAccount, CompatibleVideoCreate, public, target, wire, "application/json", []byte(`{"model":"`+wire+`","duration":6,"resolution":"720p"}`))
				if tc.longer {
					require.NoError(t, err)
					require.Equal(t, tc.want, longerQuote.Customer.UnitPrice)
				} else {
					require.ErrorIs(t, err, ErrVideoPriceNotFound)
				}
			}
			if tc.want < 0 {
				require.Equal(t, []float64{0.25, 0.4}, actualPrices)
			}
		})
	}
}

func TestListPlazaGroups_CompatibleVideoMappedFixedPriceAndUnavailableSpec(t *testing.T) {
	const public, target = "public-video", "target-video"
	channel := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{target}, BillingMode: BillingModeVideo,
		VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: new(5), PerRequestPrice: new(0.5)}}}
	group := Group{ID: 10, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{target}, BillingMode: BillingModePerRequest, PerRequestPrice: new(0.0)}}}
	svc := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelMapping: map[string]map[string]string{PlatformOpenAI: {public: target}}, ModelPricing: []ChannelModelPricing{channel}}}, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
	account := plazaMemberAccount(PlatformOpenAI, target)
	account.Type = AccountTypeAPIKey
	account.Credentials["base_url"] = "https://video.example.com"
	account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
	svc.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {plazaMemberAccount(PlatformOpenAI, public), account}}}
	result, err := svc.ListGroups(context.Background(), false)
	require.NoError(t, err)
	model := plazaModelsByName(result[0].Models)[public]
	require.Equal(t, "/v1/video/generations", model.VideoPricingEndpoint)
	selection := SelectVideoCardPricing(model.Pricing, VideoPricingInput{Resolution: "480p", DurationSeconds: 99}, "display")
	require.True(t, selection.Matched)
	require.Zero(t, selection.UnitPrice)
	require.Equal(t, VideoPricingUnitPerRequest, selection.Unit)
}

func TestListPlazaGroups_CompatibleVideoAccountAvailabilityConditions(t *testing.T) {
	const public, target, wireA, wireB = "public-video", "target-video", "wire-a", "wire-b"
	for _, tc := range []struct {
		name  string
		bCard ChannelModelPricing
	}{
		{"different-omitted-spec", ChannelModelPricing{BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{PerRequestPrice: new(0.25)}}}},
		{"different-available-spec", ChannelModelPricing{BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{Resolution: "720p", MaxDurationSeconds: new(5), PerRequestPrice: new(0.25)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.bCard.Platform = PlatformOpenAI
			tc.bCard.Models = []string{wireB}
			cards := []ChannelModelPricing{{Platform: PlatformOpenAI, BillingMode: BillingModePerRequest, Models: []string{wireA}, PerRequestPrice: new(0.25)}, tc.bCard}
			channels := []Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, BillingModelSource: BillingModelSourceUpstream, ModelMapping: map[string]map[string]string{PlatformOpenAI: {public: target}}, ModelPricing: cards}}
			group := Group{ID: 10, Platform: PlatformOpenAI}
			svc := newPlazaServiceWithBilling(channels, []Group{group}, map[int64]string{10: PlatformOpenAI}, nil)
			accounts := []Account{plazaMemberAccount(PlatformOpenAI, public)}
			for _, wire := range []string{wireA, wireB} {
				account := plazaMemberAccount(PlatformOpenAI, target)
				account.Type = AccountTypeAPIKey
				account.Credentials["model_mapping"] = map[string]any{target: wire}
				account.Credentials["base_url"] = "https://video.example.com"
				account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
				accounts = append(accounts, account)
			}
			svc.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: accounts}}
			result, err := svc.ListGroups(context.Background(), false)
			require.NoError(t, err)
			model := plazaModelsByName(result[0].Models)[public]
			require.True(t, model.VideoPriceDependsOnAccount)
			require.Empty(t, model.Pricing.VideoRequestPriceTiers)
			require.Empty(t, model.Pricing.Intervals)
		})
	}
}

func TestListPlazaGroups_CompatibleVideoGrokLongDurationTier(t *testing.T) {
	const model = "muse-video"
	card := ChannelModelPricing{Platform: PlatformGrok, Models: []string{model}, BillingMode: BillingModeVideo, VideoRequestPriceTiers: []VideoRequestPriceTier{{MinDurationSeconds: 59, MaxDurationSeconds: new(60), PerRequestPrice: new(.25)}}}
	group := Group{ID: 10, Platform: PlatformGrok, ModelType: "video"}
	svc := newPlazaServiceWithBilling([]Channel{{ID: 1, Status: StatusActive, GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{card}}}, []Group{group}, map[int64]string{10: PlatformGrok}, nil)
	account := plazaMemberAccount(PlatformGrok, model)
	account.Type = AccountTypeAPIKey
	account.Credentials["base_url"] = "https://video.example.test"
	account.Extra = map[string]any{OpenAIVideoGenerationsEnabledKey: true}
	svc.accountRepo = &modelPlazaMembersRepoStub{accountsByGroup: map[int64][]Account{10: {account}}}
	result, err := svc.ListGroups(t.Context(), false)
	require.NoError(t, err)
	video := plazaModelsByName(result[0].Models)[model]
	require.Equal(t, "/v1/video/generations", video.VideoPricingEndpoint)
	require.Len(t, video.Pricing.VideoRequestPriceTiers, 1)
	require.Empty(t, video.Pricing.VideoRequestPriceTiers[0].Resolution)
	require.Equal(t, 60, *video.Pricing.VideoRequestPriceTiers[0].MaxDurationSeconds)
	require.Equal(t, .25, *video.Pricing.VideoRequestPriceTiers[0].PerRequestPrice)
}
