package service

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失。目录对照保留源数据明确配置的零价，旧官方参考价仍将零视为未配置。
type PlazaOfficialPricing struct {
	InputPrice         *float64
	OutputPrice        *float64
	CacheWritePrice    *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice  *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice *float64 // OpenAI 12h cache-write price
	CacheReadPrice     *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals        []PricingInterval
	LongContextBasis ContextPricingBasis
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价与选定来源的原价。
type PlazaModel struct {
	Name                     string
	Platform                 string
	Pricing                  *ChannelModelPricing
	OriginalPriceSource      string
	OriginalLongContextBasis ContextPricingBasis
	OriginalPricing          *ChannelModelPricing // Selected original price before group overrides or multipliers.
	OfficialPricing          *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing                   *TimePricingSchedule
	MediaEndpoints                []string
	VideoPricingEndpoint          string
	VideoPriceReasoning           map[string]map[string]float64
	CompatibleVideoPricing        *ChannelModelPricing
	CompatibleVideoPriceReasoning map[string]map[string]float64
	VideoPriceDependsOnAccount    bool
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID          int64
	Name        string
	Description string
	I18n        GroupI18n
	Platform    string
	// DisplayCategory 展示分类（二开），空字符串表示按平台自动归类。
	DisplayCategory    string
	ModelType          string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频和图片分别使用独立倍率；开启后对应计费模型实付倍率取各自配置，
	// 不再乘分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// ModelPlazaService 聚合模型广场数据。
//
// 模型枚举来自渠道配置；token 模型的展示单价与阶梯由 BillingService 的阶梯表
// 查询给出（与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo    ChannelRepository
	groupRepo      GroupRepository
	accountRepo    AccountRepository
	pricingService *PricingService
	billingService *BillingService
	resolver       *ModelPricingResolver
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		accountRepo:    accountRepo,
		pricingService: pricingService,
		billingService: billingService,
		resolver:       resolver,
	}
}

// ListDisplayPlatformIcons queries only platforms which survived the visibility filter.
func (s *ModelPlazaService) ListDisplayPlatformIcons(ctx context.Context, visible []PlazaGroup) (map[string]string, error) {
	// Keep every visible reference. One group may change while another
	// still makes the same platform visible.
	var refs []DisplayPlatformIconRef
	for _, g := range visible {
		if key := DisplayPlatformIconKey(g.DisplayCategory); key != "" {
			refs = append(refs, DisplayPlatformIconRef{
				GroupID: g.ID, DisplayCategory: g.DisplayCategory,
				IsExclusive: g.IsExclusive, PlatformKey: key,
			})
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}
	return s.groupRepo.ListDisplayPlatformIcons(ctx, refs)
}

// ListGroups 返回模型广场数据：每个活跃分组附带其可用模型与定价。
//
// 模型枚举口径与 ListAvailable 一致（Active 渠道、SupportedModels ∪ 全局定价回落、
// 平台隔离），仅把顶层从渠道换成分组。每个活跃分组只读取一次成员账号快照（启用与否都读取）：
//   - 候选必须被本组成员账号声明（来源过滤，见 plazaAccountModelPatterns），
//     账号暂停、异常或不可调度不影响声明；无成员的组不展示任何候选；
//   - 启用分组白名单时，候选原始名字还需与 ModelAllowlist 做大小写不敏感的词法通配匹配，
//     不使用网关 Allows 的请求等价归一化，因此 thinking 等变体不会借基础 ID 出现；
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 先执行普通/Composite 平台隔离、组来源与白名单过滤，之后才写入同名索引；
//   - 同分组同名模型「先见者胜」，仅当已存条目无定价而新条目有定价时升级替换；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 开启展示时附带官方参考价（查不到为 nil）；
//   - 白名单过滤后只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context, showOfficialPricing bool) ([]PlazaGroup, error) {
	return s.ListGroupsWithRates(ctx, showOfficialPricing, nil)
}

// ListGroupsWithRates uses the same effective group rates for admission and
// display. Anonymous requests use the group defaults.
func (s *ModelPlazaService) ListGroupsWithRates(ctx context.Context, showOfficialPricing bool, rates map[int64]float64) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}
	directories, err := s.loadPlazaDirectories(ctx, groups)
	if err != nil {
		return nil, err
	}

	for i := range groups {
		g := &groups[i]
		rate, ok := rates[g.ID]
		if !ok {
			rate = g.RateMultiplier
		}
		directories[g.ID].rate = rate
	}
	return s.listCatalogGroups(ctx, showOfficialPricing, channels, groups, directories)
}

// listCatalogGroups accepts a caller-owned directory and preserves workbench eligibility rules.
func (s *ModelPlazaService) listCatalogGroups(ctx context.Context, showOfficialPricing bool, channels []Channel, groups []Group, directories map[int64]*plazaGroupDirectory) ([]PlazaGroup, error) {
	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			DisplayCategory:           g.DisplayCategory,
			ModelType:                 EffectiveGroupModelType(g.ModelType),
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      g.VideoRateIndependent,
			VideoRateMultiplier:       g.VideoRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// modelIdx[groupID][platform+modelName] = index into byGroup[groupID].Models
	modelIdx := make(map[int64]map[modelKey]int, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		// A pricing key can be directly callable even when it is also a
		// channel mapping target. Resolve the effective mode after group
		// overrides, then require a live member and a concrete media endpoint.
		legacyCount := len(supported)
		for i := range ch.ModelPricing {
			p := &ch.ModelPricing[i]
			if p.Platform != PlatformOpenAI {
				continue
			}
			for _, name := range p.Models {
				if strings.Contains(name, "*") {
					continue
				}
				for _, target := range ch.ModelMapping[p.Platform] {
					if strings.EqualFold(name, target) {
						supported = append(supported, SupportedModel{Platform: p.Platform, Name: name, Pricing: p})
						break
					}
				}
			}
		}
		// 全局回落会替换 Pricing 指针，保留原始渠道条目用于价格对照。
		configured := slices.Clone(supported)
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			idx := modelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				modelIdx[gid] = idx
			}
			for j := range supported {
				m := supported[j]
				if pg.Platform == PlatformComposite {
					if !isConcreteRequestPlatform(m.Platform) {
						continue
					}
				} else if m.Platform != pg.Platform {
					continue
				}
				// 组来源过滤先于同名索引：未获声明的候选不能占据索引或借价影响合法候选。
				var endpoints []string
				dir := directories[gid]
				if dir.live {
					var eligible bool
					m.Pricing, endpoints, eligible = s.availablePlazaPricing(ctx, dir, groupEnt[gid], ch, m)
					if !eligible || j >= legacyCount && len(endpoints) == 0 {
						continue
					}
				} else if j >= legacyCount || !dir.allows(m.Platform, m.Name) {
					continue
				}
				key := modelKey{platform: m.Platform, name: m.Name}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if pg.Models[at].Pricing == nil && m.Pricing != nil {
						pg.Models[at].Pricing = m.Pricing
						pg.Models[at].OriginalPricing = configured[j].Pricing
					}
					continue
				}
				idx[key] = len(pg.Models)
				pg.Models = append(pg.Models, PlazaModel{
					Name:            m.Name,
					MediaEndpoints:  endpoints,
					Platform:        m.Platform,
					Pricing:         m.Pricing,
					OriginalPricing: configured[j].Pricing,
				})
			}
		}
	}

	catalogMemo := make(map[string]*PlazaOfficialPricing)
	var officialMemo map[string]*PlazaOfficialPricing
	if showOfficialPricing {
		officialMemo = make(map[string]*PlazaOfficialPricing)
	}
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			if pg.Models[i].Name != pg.Models[j].Name {
				return pg.Models[i].Name < pg.Models[j].Name
			}
			return pg.Models[i].Platform < pg.Models[j].Platform
		})
		g := groupEnt[gid]
		for j := range pg.Models {
			// The paid price can use catalog prices as its billing base.
			s.fillDisplayPricing(ctx, &pg.Models[j], g, directories[gid])
			m := &pg.Models[j]
			m.OriginalPriceSource = EffectiveModelPlazaPriceSource(g.ModelPlazaOriginalPriceSource)
			if m.OriginalPriceSource == ModelPlazaPriceSourceCatalog {
				m.OriginalPricing = s.catalogOriginalPricing(ctx, m, g, catalogMemo)
			}
			if showOfficialPricing {
				pg.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, pg.Models[j].Name, officialMemo)
			}
		}
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group, directory *plazaGroupDirectory) {
	if len(m.MediaEndpoints) > 0 {
		if m.OriginalPricing == nil {
			m.OriginalPricing = m.Pricing
		}
		return
	}
	referencePricing := m.Pricing
	if s.fillVideoDisplayPricing(ctx, m, g, directory) {
		return
	}
	if s.resolver != nil && s.resolver.channelService != nil {
		channel := s.resolver.channelService
		mapping := channel.ResolveChannelMapping(ctx, g.ID, m.Name)
		model := m.Name
		if mapping.BillingModelSource != BillingModelSourceRequested && mapping.MappedModel != "" {
			model = mapping.MappedModel
		}
		referencePricing = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, model)
		// 音频固定秒价沿用实际扣费的配置价优先级，而不是客户端别名的 token 价。
		targetCtx := ctx
		if g.Platform == PlatformComposite {
			targetCtx = WithResolvedTargetPlatform(ctx, m.Platform)
		}
		audioMapping := channel.ResolveChannelMapping(targetCtx, g.ID, m.Name)
		primary := m.Name
		if audioMapping.BillingModelSource != BillingModelSourceRequested && audioMapping.MappedModel != "" {
			primary = audioMapping.MappedModel
		}
		for _, candidate := range usageBillingModelCandidates(primary, audioMapping.MappedModel, m.Name) {
			channelPricing := s.resolver.lookupChannelPricingNormalized(targetCtx, g.ID, candidate)
			if channelPricing != nil {
				m.OriginalPricing = channelPricing
			}
			pricing := matchGroupModelPricing(g, candidate)
			if pricing == nil {
				pricing = channelPricing
			}
			if pricing == nil {
				continue
			}
			if isAudioModelPricing(pricing) || isAudioModelPricing(m.Pricing) {
				m.Pricing = pricing
				return
			}
			break
		}
	}
	defer func() {
		var freeImages *int
		var excessPrice *float64
		if referencePricing != nil {
			freeImages = referencePricing.FreeReferenceImages
			excessPrice = referencePricing.ExcessImagePrice
		}
		display := ChannelModelPricing{}
		if m.Pricing != nil {
			display = *m.Pricing
		} else if referencePricing != nil {
			display.BillingMode = referencePricing.BillingMode
		}
		if display.FreeReferenceImages == freeImages && display.ExcessImagePrice == excessPrice {
			return
		}
		display.FreeReferenceImages = freeImages
		display.ExcessImagePrice = excessPrice
		m.Pricing = &display
	}()
	if groupPricing := matchGroupModelPricing(g, m.Name); groupPricing != nil {
		m.Pricing = groupPricing
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest || groupPricing.BillingMode == BillingModeAudio {
			return
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:          t.MinTokens,
			MaxTokens:          t.MaxTokens,
			TierLabel:          t.Label,
			InputPrice:         t.Input,
			OutputPrice:        t.Output,
			CacheWritePrice:    t.CacheWrite,
			CacheWrite1hPrice:  t.CacheWrite1h,
			CacheWrite12hPrice: t.CacheWrite12h,
			CacheReadPrice:     t.CacheRead,
			SortOrder:          i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
//   - 1K/2K/4K 单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价；
//   - 8K 仅在分组图片价或渠道 8K 档位价显式配置时展示（不回落到渠道默认按次价）；
//   - 无价的档不展示；分组未配任何图片价或定价非图片模式时原样返回。
//
// 返回克隆，不修改入参（渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil && g.ImagePrice8K == nil {
		return p
	}
	channelExplicitTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return nil
	}
	channelTierPrice := func(label string) *float64 {
		if explicit := channelExplicitTierPrice(label); explicit != nil {
			return explicit
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label            string
		groupPrice       *float64
		fallbackToPerReq bool
	}{
		{"1K", g.ImagePrice1K, true},
		{"2K", g.ImagePrice2K, true},
		{"4K", g.ImagePrice4K, true},
		{"8K", g.ImagePrice8K, false},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			if t.fallbackToPerReq {
				price = channelTierPrice(t.label)
			} else {
				price = channelExplicitTierPrice(t.label)
			}
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	if cached, ok := memo[modelName]; ok {
		return cached
	}
	pricingAt := standardContextPricingAt()
	mp, _, err := s.billingService.lookupBaseModelPricingAt(modelName, pricingAt)
	var result *PlazaOfficialPricing
	if err == nil {
		result = s.officialPricingFromBase(ctx, modelName, mp, false)
	}
	memo[modelName] = result
	return result
}

func plazaCatalogPricePtr(value float64, explicitZero bool) *float64 {
	if explicitZero && value == 0 {
		return &value
	}
	return nonZeroPtr(value)
}

func (s *ModelPlazaService) officialPricingFromBase(ctx context.Context, modelName string, mp *ModelPricing, includeExplicitZero bool) *PlazaOfficialPricing {
	var result *PlazaOfficialPricing
	pricingAt := standardContextPricingAt()
	if mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:      plazaCatalogPricePtr(mp.InputPricePerToken, includeExplicitZero && mp.catalogZeros.input),
			OutputPrice:     plazaCatalogPricePtr(mp.OutputPricePerToken, includeExplicitZero && mp.catalogZeros.output),
			CacheWritePrice: plazaCatalogPricePtr(mp.CacheCreationPricePerToken, includeExplicitZero && mp.catalogZeros.cacheWrite),
			CacheReadPrice:  plazaCatalogPricePtr(mp.CacheReadPricePerToken, includeExplicitZero && mp.catalogZeros.cacheRead),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			resolved := &ResolvedPricing{
				Mode:                   BillingModeToken,
				BasePricing:            mp,
				Source:                 PricingSourceLiteLLM,
				SupportsCacheBreakdown: mp.SupportsCacheBreakdown,
			}
			resolved.longContextPricingEnabled = true
			sched, schedErr := s.billingService.resolveContextPricingScheduleFromResolved(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName}, resolved, pricingAt)
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
				result.LongContextBasis = sched.Basis
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	return result
}

// catalogOriginalPricing uses the upstream catalog independently of the payable price.
// A fixed per-unit price is only comparable when its catalog unit agrees with the billing mode.
func (s *ModelPlazaService) catalogOriginalPricing(ctx context.Context, m *PlazaModel, g *Group, memo map[string]*PlazaOfficialPricing) *ChannelModelPricing {
	model := m.Name
	if s.resolver != nil && s.resolver.channelService != nil {
		if g.Platform == PlatformComposite {
			ctx = WithResolvedTargetPlatform(ctx, m.Platform)
		}
		mapping := s.resolver.channelService.ResolveChannelMapping(ctx, g.ID, model)
		if mapping.Mapped && mapping.MappedModel != "" {
			model = mapping.MappedModel
		}
	}
	mode := BillingModeToken
	if m.Pricing != nil && m.Pricing.BillingMode != "" {
		mode = m.Pricing.BillingMode
	}
	if mode == BillingModeVideo {
		out := &ChannelModelPricing{BillingMode: BillingModeVideo, OriginalCurrency: "USD"}
		for _, resolution := range nativeVideoBillingResolutions {
			if price, ok := getDefaultGrokImagineVideoPrice(model, resolution); ok {
				out.Intervals = append(out.Intervals, PricingInterval{TierLabel: resolution, PerRequestPrice: &price})
			}
		}
		if len(out.Intervals) > 0 {
			return out
		}
		return nil
	}
	if mode == BillingModeImage && s.pricingService != nil {
		if lp := s.pricingService.GetIdentifiedModelPricing(model); lp != nil && lp.OutputCostPerImage >= 0 {
			if price := plazaCatalogPricePtr(lp.OutputCostPerImage, lp.catalogZeros.image); price != nil {
				return &ChannelModelPricing{BillingMode: BillingModeImage, OriginalCurrency: "USD", PerRequestPrice: price}
			}
		}
	}
	if mode != BillingModeToken || s.billingService == nil {
		return nil
	}
	original, ok := memo[model]
	if !ok {
		// Avoid guessing a series price for an unidentified model.
		base, _, err := s.billingService.lookupBaseModelPricingOnce(model, standardContextPricingAt(), true)
		if err != nil {
			if stripped, ok := normalizePricingModelNameForLookup(model); ok {
				base, _, err = s.billingService.lookupBaseModelPricingOnce(stripped, standardContextPricingAt(), true)
			}
		}
		if err == nil {
			original = s.officialPricingFromBase(ctx, model, base, true)
		}
		memo[model] = original
	}
	if original == nil {
		return nil
	}
	m.OriginalLongContextBasis = original.LongContextBasis
	return &ChannelModelPricing{
		BillingMode: BillingModeToken, OriginalCurrency: "USD",
		InputPrice: original.InputPrice, OutputPrice: original.OutputPrice,
		CacheWritePrice: original.CacheWritePrice, CacheWrite1hPrice: original.CacheWrite1hPrice,
		CacheWrite12hPrice: original.CacheWrite12hPrice, CacheReadPrice: original.CacheReadPrice,
		Intervals: original.Intervals,
	}
}
