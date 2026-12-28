<template>
  <ul class="grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-3 p-4">
    <li
      v-for="{ model, prices } in cards"
      :key="modelKey(model)"
      class="flex min-w-0 flex-col rounded-xl border border-gray-200 bg-gray-50/65 p-3 dark:border-dark-600/70 dark:bg-dark-900/60"
    >
      <div class="flex items-start justify-between gap-2">
        <h3 class="min-w-0 text-sm font-semibold text-gray-900 [overflow-wrap:anywhere] dark:text-white">{{ model.name }}</h3>
        <button
          type="button"
          class="shrink-0 rounded p-0.5 text-gray-500 hover:text-primary-600 focus-visible:outline-primary-500 dark:text-dark-300 dark:hover:text-primary-400"
          :title="t('modelPlaza.table.copyModelId', { model: model.name })"
          :aria-label="t('modelPlaza.table.copyModelId', { model: model.name })"
          @click="copyToClipboard(model.name)"
        >
          <Icon name="copy" size="sm" aria-hidden="true" />
        </button>
      </div>
      <p v-if="platform && model.platform !== platform" class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
        {{ platformLabel(model.platform) }}
      </p>
      <div v-if="model.pricing && prices.length" class="mb-3 mt-3">
        <p class="mb-1 text-xs font-medium text-gray-500 dark:text-dark-300">
          {{ t('modelPlaza.detail.standardPrice') }}
          <span v-if="billingMode(model) === BILLING_MODE_TOKEN">{{ paidTokenUnit }}</span>
        </p>
        <PlazaPriceFields :prices="prices" />
      </div>
      <p v-else class="my-3 text-xs text-gray-500 dark:text-dark-400">{{ t(model.video_pricing_endpoint && model.video_price_depends_on_account ? 'modelPlaza.detail.videoPriceDependsOnAccount' : 'modelPlaza.detail.noPricing') }}</p>
      <p v-for="path in model.media_endpoints" :key="path" class="mb-2 break-all font-mono text-xs text-gray-500 dark:text-dark-300">
        {{ path }}
      </p>
      <p v-if="model.video_pricing_endpoint || model.compatible_video_pricing" class="mb-2 break-all text-xs text-gray-500 dark:text-dark-300">
        {{ model.video_pricing_endpoint || t('modelPlaza.detail.compatibleVideoDetails') }}
      </p>
      <button
        type="button"
        aria-haspopup="dialog"
        :aria-label="t('modelPlaza.detail.viewModelDetails', { model: model.name })"
        class="btn btn-secondary btn-sm mt-auto w-full hover:border-primary-500/40 hover:text-primary-700 dark:hover:text-primary-300"
        @click="selectedKey = modelKey(model)"
      >
        {{ t('modelPlaza.detail.viewDetails') }}
      </button>
    </li>
  </ul>

  <BaseDialog
    :show="!!selectedModel"
    :title="selectedModel?.name ?? ''"
    width="extra-wide"
    @close="selectedKey = null"
  >
    <div v-if="selectedModel" class="plaza-price-details space-y-6 text-sm text-gray-700 dark:text-gray-200">
      <section
        v-for="section in detailSections"
        :key="section.id"
        :data-price-section="section.id"
      >
        <header :title="section.hint || undefined" class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-1">
          <h4 class="text-[15px] font-semibold tracking-tight text-gray-900 dark:text-gray-50">{{ section.title }}</h4>
          <span v-if="section.unit" class="text-xs text-gray-500 dark:text-dark-300">{{ section.unit }}</span>
          <span v-if="section.id === 'paid'" data-price-rate class="ml-auto rounded-md bg-primary-50 px-2 py-1 text-xs text-primary-800 dark:bg-primary-950/40 dark:text-primary-200">
            {{ t('modelPlaza.table.rate') }}
            <span v-if="hasCustomRate && !usesIndependentMediaRate(selectedModel)" class="mr-1 line-through">{{ rateMultiplier }}x</span>
            <span class="font-mono font-semibold">{{ requestRate(selectedModel) }}x</span>
          </span>
        </header>
        <p v-if="section.accountDependent || (section.id === 'paid' && selectedModel.video_pricing_endpoint) || section.id === 'compatible-video'" class="mb-2 text-xs text-gray-500 dark:text-dark-300">
          {{ t(section.accountDependent ? 'modelPlaza.detail.videoPriceDependsOnAccount' : 'modelPlaza.detail.videoUnlistedUnavailable') }}
        </p>
        <p v-if="!section.groups.length && !section.accountDependent" class="text-xs text-gray-500 dark:text-dark-300">{{ t('modelPlaza.detail.noPricing') }}</p>
        <div
          v-else-if="section.groups.length"
          role="region"
          :aria-label="section.title"
          :aria-description="section.hint || undefined"
          tabindex="0"
          class="overflow-x-auto rounded-xl border border-gray-200 focus-visible:outline-primary-500 dark:border-dark-600"
        >
          <table :aria-label="section.title" class="w-full text-right text-xs tabular-nums sm:text-[13px]">
            <thead v-if="section.groups[0].label" class="bg-gray-50 text-gray-600 dark:bg-dark-800 dark:text-dark-200">
              <tr v-if="section.compareTiers">
                <td rowspan="2" class="text-left">{{ t('modelPlaza.detail.item') }}</td>
                <th v-for="(group, i) in section.groups" :key="i" scope="colgroup" colspan="2" class="border-l border-gray-200 text-center dark:border-dark-600">
                  {{ group.label }}
                </th>
              </tr>
              <tr>
                <td v-if="!section.compareTiers" class="text-left">{{ t('modelPlaza.detail.item') }}</td>
                <template v-for="(group, i) in section.groups" :key="i">
                  <th v-if="group.original" scope="col" :class="{ 'border-l border-gray-200 dark:border-dark-600': section.compareTiers }">
                    {{ section.originalLabel ?? t('modelPlaza.detail.originalPrice') }}
                    <span class="block text-xs font-normal">{{ section.originalUnit }}</span>
                  </th>
                  <th scope="col" :data-period="group.period" :class="{ 'text-primary-800 dark:text-primary-200': group.original }">
                    {{ group.original ? t('modelPlaza.detail.paidPrice') : group.label }}
                    <span v-if="group.original" class="block text-xs font-normal">{{ section.paidUnit }}</span>
                    <span v-if="group.rate != null" data-price-rate class="block font-mono text-primary-700 dark:text-primary-300" :title="group.rateHint">
                      {{ group.rate }}x
                    </span>
                  </th>
                </template>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr
                v-for="field in section.fields"
                :key="field.key"
                :class="{ 'text-gray-500 dark:text-dark-300': field.key.startsWith('cache_') }"
              >
                <th scope="row" class="text-left font-normal">{{ field.label }}</th>
                <template v-for="(group, i) in section.groups" :key="i">
                  <td
                    v-if="group.original"
                    :data-original-field="field.key"
                    class="font-mono text-gray-500 dark:text-dark-300"
                    :class="section.compareTiers ? 'border-l border-gray-200 dark:border-dark-600' : 'w-[31%]'"
                  >
                    {{ group.original.get(field.key) ?? '-' }}
                  </td>
                  <td
                    :data-period="group.period"
                    :data-price-field="field.key"
                    class="font-mono"
                    :class="group.original ? 'bg-primary-50/60 font-semibold text-primary-800 dark:bg-primary-950/25 dark:text-primary-200' : 'font-medium text-gray-900 dark:text-gray-50'"
                  >
                    {{ group.prices.get(field.key) ?? '–' }}
                  </td>
                </template>
              </tr>
            </tbody>
          </table>
        </div>
        <section v-if="section.id === 'paid' && reasoning.length" data-price-section="reasoning" class="mt-2 border-t border-gray-200 pt-2 dark:border-dark-700">
          <div>
            <h5 :title="t('modelPlaza.detail.reasoningHint')" class="text-xs font-semibold text-gray-900 dark:text-gray-50">{{ t('modelPlaza.detail.reasoning') }}</h5>
          </div>
          <ul class="mt-1.5 flex flex-wrap gap-1.5">
            <li
              v-for="[effort, multiplier] in reasoning"
              :key="effort"
              :data-reasoning-effort="effort"
              :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
              class="rounded-md bg-primary-100 px-2 py-1 font-mono text-xs text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
            >
              {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
            </li>
          </ul>
        </section>
      </section>
    </div>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlazaPriceFields from './PlazaPriceFields.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatScaled, resolveIntervalPrices } from '@/utils/pricing'
import { currencySymbol, getSiteCurrencySymbol, getSiteDisplayCurrency } from '@/utils/siteCurrency'
import { platformLabel } from '@/utils/platformColors'
import { VIDEO_RESOLUTIONS } from '@/utils/videoResolution'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_PER_REQUEST,
  BILLING_MODE_IMAGE,
  BILLING_MODE_VIDEO,
  BILLING_MODE_AUDIO,
  REASONING_EFFORT_LEVELS,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaTimePricingPeriod } from '@/api/modelPlaza'
import type { UserPricingInterval, UserSupportedModelPricing } from '@/api/channels'

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = defineProps<{
  models: PlazaModel[]
  /** 分组平台，用于识别跨平台模型。 */
  platform?: string
  /** 分组默认倍率。 */
  rateMultiplier: number
  /** 用户专属倍率;与默认不同,实付价按此计算并划线展示原倍率。 */
  userRateMultiplier?: number | null
  /** 生图独立倍率:true 时图片计费模型的实付倍率取 imageRateMultiplier,不取分组/专属倍率。 */
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  /** 视频独立倍率:true 时视频计费模型的实付倍率取 videoRateMultiplier,不取分组/专属倍率。 */
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
  /**
   * 高峰窗口描述(含倍率与服务器时区标注),空串/缺省 = 分组未启用高峰。
   * 展示价格均为不含高峰因子的口径，详情披露时段与高峰规则：
   * 与高峰重叠的部分实付还会再乘高峰倍率。
   */
  peakWindow?: string
  peakRateMultiplier?: number | null
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

const PER_MILLION = 1_000_000

/** Token 计费优先，同类模型按名称降序。 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    return b.name.localeCompare(a.name)
  })
})

const effectiveRate = computed(() => props.userRateMultiplier ?? props.rateMultiplier)
const hasCustomRate = computed(
  () => props.userRateMultiplier != null && props.userRateMultiplier !== props.rateMultiplier
)

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || (m.original_price_source === 'catalog' && m.original_pricing?.billing_mode) || BILLING_MODE_TOKEN) as BillingMode
}

function billingModeLabel(m: PlazaModel): string {
  switch (billingMode(m)) {
    case BILLING_MODE_IMAGE:
      return t('modelPlaza.table.perImage')
    case BILLING_MODE_VIDEO:
      return t('modelPlaza.table.perSecond')
    case BILLING_MODE_PER_REQUEST:
    default:
      return t('modelPlaza.table.perRequest')
  }
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2

/** 时段行的生效倍率 = 生效倍率 × 时段倍率(去掉浮点噪声)。 */
function periodRate(period: PlazaTimePricingPeriod): number {
  return Math.round(effectiveRate.value * period.multiplier * 1000) / 1000
}

/** 实付价 = 渠道单价 × 生效倍率(时段行再乘时段倍率),按每百万 token 展示。 */
function paidPerMillion(value: number | null | undefined, period: PlazaTimePricingPeriod | null = null): string {
  if (value == null) return '-'
  const rate = period ? periodRate(period) : effectiveRate.value
  return formatScaled(value * rate, PER_MILLION, MIN_DECIMALS)
}

/** 图片和视频分别使用对应的独立倍率开关。 */
function usesIndependentMediaRate(m: PlazaModel): boolean {
  return (billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true) ||
    (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true)
}

/** 非 token 行的生效倍率，图片和视频可分别覆盖通用倍率。 */
function requestRate(m: PlazaModel): number {
  if (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true) {
    return Math.max(0, props.videoRateMultiplier ?? 1)
  }
  return billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true
    ? (props.imageRateMultiplier ?? 1)
    : effectiveRate.value
}

/** 非 token 单价乘该行生效倍率，不换算为每百万 token。 */
function paidRequestPrice(m: PlazaModel, value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value * requestRate(m), 1, MIN_DECIMALS)
}

/** 非 token 计费的单位后缀:按次 → “/ 次”,按图片 → “/ 张”,按视频 → “/ 秒”。 */
function perUnitSuffix(m: PlazaModel): string {
  switch (billingMode(m)) {
    case BILLING_MODE_IMAGE:
      return t('modelPlaza.table.perUnitImage')
    case BILLING_MODE_VIDEO:
    case BILLING_MODE_AUDIO:
      return t('modelPlaza.table.perUnitSecond')
    case BILLING_MODE_PER_REQUEST:
    default:
      return t('modelPlaza.table.perUnitRequest')
  }
}

/** 分时倍率时段(后端只给出倍率 ≠ 1 的时段,已升序)。 */
function timePeriods(m: PlazaModel): PlazaTimePricingPeriod[] {
  return m.time_pricing?.periods ?? []
}

/**
 * 时段计价说明：仅工作日生效的配置换用带周末回落说明的文案;
 * 分组启用高峰倍率时追加披露——本行价格不含高峰因子,与高峰窗口重叠的部分实付再乘高峰倍率。
 */
function timePricingRowHint(m: PlazaModel): string {
  const key = m.time_pricing?.weekdays_only
    ? 'modelPlaza.table.timePricingRowHintWeekdays'
    : 'modelPlaza.table.timePricingRowHint'
  let hint = t(key, { timezone: m.time_pricing?.timezone })
  if (props.peakWindow) {
    hint += t('modelPlaza.table.timePricingRowHintPeak', {
      window: props.peakWindow,
      multiplier: props.peakRateMultiplier ?? 1
    })
  }
  return hint
}

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}

/** 上下文档位按下限升序展示(后端已升序,此处兜底)。 */
function sortByContext(intervals: UserPricingInterval[]): UserPricingInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)
}

/** token 模式的阶梯定价。 */
function tokenIntervals(m: PlazaModel): UserPricingInterval[] {
  if (!m.pricing) return []
  const pricing = m.pricing
  return sortByContext(pricing.intervals ?? []).map(iv => resolveIntervalPrices(iv, pricing))
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}

/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext((m.pricing?.intervals ?? []).filter(iv => iv.per_request_price != null))
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: UserPricingInterval): string {
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}

const tokenFields = [
  { key: 'input_price', label: 'table.input' },
  { key: 'output_price', label: 'table.output' },
  { key: 'cache_write_price', label: 'detail.cacheWrite' },
  { key: 'cache_read_price', label: 'detail.cacheRead' }
] as const
const cacheDurationFields = [
  { key: 'cache_write_1h_price', label: 'detail.cacheWrite1h' },
  { key: 'cache_write_12h_price', label: 'detail.cacheWrite12h' }
] as const

type TokenPrices = Pick<UserPricingInterval, (typeof tokenFields | typeof cacheDurationFields)[number]['key']>
type PriceFormatter = (value: number | null | undefined) => string

interface PriceField { key: string; label: string; value: string }
interface PriceGroup {
  label?: string
  prices: PriceField[]
  original?: PriceField[]
  period?: string
  rate?: number
  rateHint?: string
}
interface PriceSection {
  id: string
  title: string
  originalLabel?: string
  originalUnit?: string
  paidUnit?: string
  unit?: string
  hint?: string
  accountDependent?: boolean
  groups: PriceGroup[]
}

function priceTable(section: PriceSection) {
  const fields = new Map<string, PriceField>()
  const values = (prices: PriceField[]) => new Map(prices.map(field => {
    if (!field.key.startsWith('cache_') || field.value !== '-') fields.set(field.key, field)
    return [field.key, field.value] as const
  }))
  const groups = section.groups.map(group => ({
    ...group,
    prices: values(group.prices),
    original: group.original && values(group.original)
  }))
  const compareTiers = section.id === 'context' && !!groups[0]?.original
  const order: string[] = [...tokenFields, ...cacheDurationFields].map(field => field.key)
  const rows = [...fields.values()].sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key))
  return { ...section, compareTiers, groups, fields: rows }
}

function tokenPriceFields(source: TokenPrices | null, format: PriceFormatter, includeDurations: boolean): PriceField[] {
  const durations = includeDurations ? cacheDurationFields.filter(({ key }) => source?.[key] != null) : []
  return [...tokenFields, ...durations].map(({ key, label }) => ({
    key,
    label: t('modelPlaza.' + label),
    value: format(source?.[key])
  }))
}

function hasVideoRequestTiers(model: PlazaModel): boolean {
  return billingMode(model) === BILLING_MODE_VIDEO && Boolean(model.video_pricing_endpoint || model.video_price_reasoning || model.pricing?.video_request_price_tiers?.length || model.original_pricing?.video_request_price_tiers?.length)
}

type VideoRequestTier = NonNullable<UserSupportedModelPricing['video_request_price_tiers']>[number]

function fixedVideoTiers(pricing: UserSupportedModelPricing | null | undefined): VideoRequestTier[] {
  return pricing?.billing_mode === BILLING_MODE_VIDEO
    ? (pricing.video_request_price_tiers ?? []).filter(tier => tier.per_request_price != null)
    : []
}

function videoTierKey(resolution: string, min: number, max: number | null | undefined): string {
  return ['video', resolution, min, max].join('-')
}

function videoTierLabel(resolution: string, min: number, max: number | null | undefined): string {
  const label = resolution || t('admin.channels.form.videoAnyResolution')
  if (min === 0 && max == null) return label
  const duration = max == null ? `>${min} s` : min === 0 ? `≤${max} s` : `>${min} s · ≤${max} s`
  return `${label} · ${duration}`
}

function videoPriceFields(model: PlazaModel, original = false, includeCommonReasoning = false): PriceField[] {
  const pricing = original ? model.original_pricing : model.pricing
  if (!pricing || pricing.billing_mode !== BILLING_MODE_VIDEO) return []
  const format = (value: number | null | undefined, unit: string) =>
    value == null ? '-' : (original
      ? formatScaled(value, 1, currencySymbol(model.original_currency), MIN_DECIMALS)
      : paidRequestPrice(model, value)) + ' ' + unit
  const tiers = fixedVideoTiers(pricing).map(tier => ({
    key: videoTierKey(tier.resolution, tier.min_duration_seconds, tier.max_duration_seconds),
    label: videoTierLabel(tier.resolution, tier.min_duration_seconds, tier.max_duration_seconds),
    value: format(tier.per_request_price, t('modelPlaza.table.perUnitRequest'))
  }))
  const seconds = pricing.intervals.filter(tier => tier.per_request_price != null).map(tier => ({
    key: 'second-' + tierLabel(tier),
    label: tierLabel(tier),
    value: format(tier.per_request_price, t('modelPlaza.table.perUnitSecond'))
  }))
  if (pricing.per_request_price != null) seconds.push({
    key: 'second-default',
    label: t('admin.channels.form.defaultVideoPrice'),
    value: format(pricing.per_request_price, t('modelPlaza.table.perUnitSecond'))
  })
  const prices = [...tiers, ...seconds]
  if (original) return prices
  return prices.map(field => {
    const multipliers = model.video_price_reasoning?.[field.key] ?? (includeCommonReasoning ? pricing.reasoning_effort_multipliers : undefined)
    const labels = REASONING_EFFORT_LEVELS.flatMap(effort => {
      const multiplier = multipliers?.[effort]
      return multiplier != null && multiplier !== 1 ? [`${effort} ${multiplier}×`] : []
    })
    return labels.length ? { ...field, value: field.value + ' (' + labels.join(', ') + ')' } : field
  })
}

function videoComparisonFields(model: PlazaModel, includeCommonReasoning = false) {
  const paidTiers = fixedVideoTiers(model.pricing)
  const originalTiers = fixedVideoTiers(model.original_pricing)
  const allTiers = [...paidTiers, ...originalTiers]
  const prices = videoPriceFields(model, false, includeCommonReasoning)
  const original = videoPriceFields(model, true)
  const value = (fields: PriceField[], tier?: VideoRequestTier) => tier &&
    fields.find(field => field.key === videoTierKey(tier.resolution, tier.min_duration_seconds, tier.max_duration_seconds))?.value
  const resolutions = [...new Set(allTiers.map(tier => tier.resolution).filter(Boolean))]
  const edges = [...new Set(allTiers.flatMap(tier => [tier.min_duration_seconds, tier.max_duration_seconds ?? Infinity]))]
    .sort((a, b) => a - b)

  type ComparisonRow = {
    resolutions: string[]
    min: number
    max: number
    paidValue: string
    originalValue: string
  }
  const rows: ComparisonRow[] = []
  const latest = new Map<string, ComparisonRow>()
  for (const [i, max] of edges.slice(1).entries()) {
    const min = edges[i]
    const covers = (tier: VideoRequestTier) => tier.min_duration_seconds <= min && (tier.max_duration_seconds ?? Infinity) >= max
    const payable = paidTiers.filter(covers)
    const official = originalTiers.filter(covers)
    const paidDefault = payable.find(tier => !tier.resolution)
    const originalDefault = official.find(tier => !tier.resolution)
    const groups = new Map<string, ComparisonRow>()
    const add = (resolution: string, paid?: VideoRequestTier, base?: VideoRequestTier) => {
      if (!paid && !base) return
      const paidValue = value(prices, paid) ?? '-'
      const originalValue = value(original, base) ?? '-'
      const key = JSON.stringify([!resolution, paid?.per_request_price, base?.per_request_price, paidValue, originalValue])
      const existing = groups.get(key)
      if (existing) existing.resolutions.push(resolution)
      else groups.set(key, { resolutions: [resolution], min, max, paidValue, originalValue })
    }

    let usedOfficialDefault = false
    for (const resolution of resolutions) {
      const paidSpecific = payable.find(tier => tier.resolution === resolution)
      const originalSpecific = official.find(tier => tier.resolution === resolution)
      if (!paidSpecific && !originalSpecific) continue
      const allowDefault = VIDEO_RESOLUTIONS.some(legacy => legacy === resolution)
      const paid = paidSpecific ?? (allowDefault ? paidDefault : undefined)
      const base = originalSpecific ?? (allowDefault ? originalDefault : undefined)
      if (paid && !originalSpecific && base) usedOfficialDefault = true
      add(resolution, paid, base)
    }
    if (paidDefault || !usedOfficialDefault) add('', paidDefault, originalDefault)

    for (const [key, row] of groups) {
      const signature = JSON.stringify([key, row.resolutions])
      const previous = latest.get(signature)
      if (previous?.max === min) previous.max = max
      else {
        rows.push(row)
        latest.set(signature, row)
      }
    }
  }

  const groups = { prices: [] as PriceField[], original: [] as PriceField[] }
  for (const row of rows) {
    const resolution = row.resolutions.join(' / ')
    const max = row.max === Infinity ? null : row.max
    const key = videoTierKey(resolution, row.min, max)
    const label = videoTierLabel(resolution, row.min, max)
    groups.prices.push({ key, label, value: row.paidValue })
    groups.original.push({ key, label, value: row.originalValue })
  }
  groups.prices.push(...prices.filter(field => field.key.startsWith('second-')))
  groups.original.push(...original.filter(field => field.key.startsWith('second-')))
  return groups
}

function mediaPriceField(model: PlazaModel, value: number | null | undefined): PriceField {
  return {
    key: 'per_request_price',
    label: billingModeLabel(model),
    value: value == null ? '-' : paidRequestPrice(model, value) + ' ' + perUnitSuffix(model)
  }
}

function audioPriceFields(model: PlazaModel, original = false): PriceField[] {
  return ([
    { key: 'audio_second_price', label: 'audioSecondPrice' },
    { key: 'audio_reference_video_second_price', label: 'audioReferenceVideoSecondPrice' }
  ] as const).filter(({ key }) => key === 'audio_second_price' || model.pricing?.[key] != null).map(({ key, label }) => {
    const value = (original ? model.original_pricing : model.pricing)?.[key]
    return {
      key,
      label: t('modelPlaza.detail.' + label),
      value: value == null ? '-' : (original ? formatScaled(value, 1, currencySymbol(model.original_currency), MIN_DECIMALS) : paidRequestPrice(model, value)) + ' ' + perUnitSuffix(model)
    }
  })
}

function modelKey(model: PlazaModel): string {
  return JSON.stringify([model.platform, model.name])
}

const selectedKey = ref<string | null>(null)
const selectedModel = computed(() => props.models.find(model => modelKey(model) === selectedKey.value))
watch(selectedModel, model => { if (!model) selectedKey.value = null })
const reasoning = computed(() => selectedModel.value ? reasoningEffortMultipliers(selectedModel.value) : [])
const paidTokenUnit = computed(() => t('modelPlaza.table.unitPerMillion', { currency: getSiteCurrencySymbol() }))

function firstStandardTier(tiers: UserPricingInterval[]): UserPricingInterval | undefined {
  return tiers.find(tier => tokenFields.some(({ key }) => tier[key] != null))
}

const cards = computed(() => sortedModels.value.map(model => ({
  model,
  prices: billingMode(model) === BILLING_MODE_TOKEN
    ? tokenPriceFields(firstStandardTier(tokenIntervals(model)) ?? model.pricing, paidPerMillion, false)
    : billingMode(model) === BILLING_MODE_AUDIO
      ? audioPriceFields(model)
      : hasVideoRequestTiers(model)
        ? videoPriceFields(model).slice(0, 1)
        : [mediaPriceField(model, requestIntervals(model)[0]?.per_request_price ?? model.pricing?.per_request_price)]
})))

function tokenPriceGroups(model: PlazaModel, format: PriceFormatter): PriceGroup[] {
  const tiers = tokenIntervals(model)
  return tiers.length
    ? tiers.map(tier => ({ label: tierLabel(tier), prices: tokenPriceFields(tier, format, true) }))
    : [{ prices: tokenPriceFields(model.pricing, format, true) }]
}

function originalRequestField(model: PlazaModel, standard?: UserPricingInterval): PriceField {
  const pricing = model.original_pricing
  const matching = pricing?.billing_mode === billingMode(model) ? pricing : null
  const tier = matching?.intervals.find(item => standard && tierLabel(item) === tierLabel(standard))
  const explicitOnly = matching?.billing_mode === BILLING_MODE_IMAGE && standard?.tier_label === '8K'
  const value = tier?.per_request_price ?? (explicitOnly || (model.original_price_source === 'catalog' && standard) ? null : matching?.per_request_price)
  return {
    key: 'per_request_price',
    label: billingModeLabel(model),
    value: value == null ? '-' : formatScaled(value, 1, currencySymbol(model.original_currency), MIN_DECIMALS) + ' ' + perUnitSuffix(model)
  }
}

function originalTokenFields(model: PlazaModel, source: TokenPrices) {
  return tokenPriceFields(source, value => value == null ? '-' : formatScaled(value, PER_MILLION, currencySymbol(model.original_currency), MIN_DECIMALS), true)
}

function contextGroups(model: PlazaModel, tiers: UserPricingInterval[]): PriceGroup[] {
  const configured = model.original_pricing
  if (configured?.billing_mode !== BILLING_MODE_TOKEN) {
    const groups = tiers.length ? tokenPriceGroups(model, paidPerMillion) : []
    return model.original_price_source === 'catalog' ? groups.map(group => ({ ...group, original: [] })) : groups
  }
  const originals = tokenIntervals({ ...model, pricing: configured })
  if (!tiers.length && !originals.length) return []

  // Split at both sets of boundaries so one group's flat or coarser pricing never hides a channel tier.
  const limits = new Set([0, Infinity])
  for (const tier of [...tiers, ...originals]) {
    limits.add(tier.min_tokens)
    limits.add(tier.max_tokens ?? Infinity)
  }
  const edges = [...limits].sort((a, b) => a - b)
  return edges.slice(1).map((max, i) => {
    const min = edges[i]
    const covers = (tier: UserPricingInterval) => tier.min_tokens <= min && (tier.max_tokens ?? Infinity) >= max
    const paid = tiers.find(covers)
    const original = originals.find(covers)
    const exact = [paid, original].find(tier => tier?.min_tokens === min && (tier.max_tokens ?? Infinity) === max)
    const label = max === Infinity ? '>' + formatTokenCount(min)
      : min === 0 ? '≤' + formatTokenCount(max) : formatTokenCount(min) + '–' + formatTokenCount(max)
    return {
      label: exact?.tier_label || label,
      prices: tokenPriceFields(paid ?? model.pricing, paidPerMillion, true),
      original: originalTokenFields(model, original ?? configured)
    }
  })
}

function originalFields(model: PlazaModel): PriceField[] {
  const pricing = model.original_pricing
  if (!pricing || pricing.billing_mode !== billingMode(model)) return []
  if (pricing.billing_mode === BILLING_MODE_AUDIO) return audioPriceFields(model, true)
  if (pricing.billing_mode === BILLING_MODE_TOKEN) return originalTokenFields(model, pricing)
  return [originalRequestField(model, model.original_price_source === 'catalog' ? undefined : requestIntervals(model)[0])]
}

function requestTierFields(model: PlazaModel, tiers: UserPricingInterval[], original: boolean) {
  return tiers.map((tier, i) => ({
    ...(original ? originalRequestField(model, tier) : mediaPriceField(model, tier.per_request_price)),
    key: String(i),
    label: tierLabel(tier)
  }))
}

function hasConfiguredBasePrice(model: PlazaModel): boolean {
  const pricing = model.original_pricing
  if (!pricing || pricing.billing_mode !== billingMode(model)) return false
  if (pricing.billing_mode === BILLING_MODE_TOKEN) {
    const fields = [...tokenFields, ...cacheDurationFields]
    return [pricing, ...tokenIntervals({ ...model, pricing })]
      .some(tier => fields.some(({ key }) => tier[key] != null))
  }
  if (pricing.billing_mode === BILLING_MODE_AUDIO) {
    return pricing.audio_second_price != null || pricing.audio_reference_video_second_price != null
  }
  return (pricing.video_request_price_tiers?.some(tier => tier.per_request_price != null) ?? false) || pricing.per_request_price != null || pricing.intervals.some(tier => tier.per_request_price != null)
}

const detailSections = computed(() => {
  const selected = selectedModel.value
  if (!selected) return []

  const catalog = selected.original_price_source === 'catalog'
  const missingCatalog = catalog && !hasConfiguredBasePrice(selected)
  const inherited = !catalog && !!selected.pricing && !hasConfiguredBasePrice(selected)
  // The effective schedule already contains the undiscounted billing rates,
  // including inherited pricing and context tiers. Its currency is the site currency.
  const model = inherited
    ? { ...selected, original_pricing: selected.pricing, original_currency: getSiteDisplayCurrency() }
    : selected

  const token = billingMode(model) === BILLING_MODE_TOKEN
  const video = hasVideoRequestTiers(model)
  const videoComparison = video ? videoComparisonFields(model) : null
  const tiers = token ? tokenIntervals(model) : requestIntervals(model)
  const context = token ? contextGroups(model, tiers) : []
  const paidCurrency = getSiteDisplayCurrency()
  const originalCurrency = catalog ? 'USD' : model.original_currency || paidCurrency
  const comparisonUnits = {
    originalLabel: catalog ? t('modelPlaza.detail.catalogOriginalPrice') : inherited ? t('modelPlaza.detail.inheritedBasePrice') : undefined,
    originalUnit: token ? originalCurrency + ' · ' + t('modelPlaza.table.unitPerMillion', { currency: currencySymbol(originalCurrency) }) : originalCurrency,
    paidUnit: token ? paidCurrency + ' · ' + paidTokenUnit.value : paidCurrency
  }
  // The catalog image price only specifies a per-image unit. If the payable
  // summary uses a resolution tier, label its actual scope independently.
  const catalogImageWithPaidTier = catalog && billingMode(model) === BILLING_MODE_IMAGE &&
    model.original_pricing?.per_request_price != null && tiers.length > 0
  const sections: PriceSection[] = [{
    id: 'paid',
    title: t('modelPlaza.detail.priceComparison'),
    accountDependent: Boolean(model.video_pricing_endpoint && model.video_price_depends_on_account),
    ...comparisonUnits,
    originalUnit: catalogImageWithPaidTier ? originalCurrency + ' · ' + t('modelPlaza.detail.unspecifiedImageResolution') : comparisonUnits.originalUnit,
    paidUnit: catalogImageWithPaidTier ? paidCurrency + ' · ' + tierLabel(tiers[0]) : comparisonUnits.paidUnit,
    unit: model.video_pricing_endpoint || context[0]?.label,
    hint: [missingCatalog ? t('modelPlaza.detail.catalogPriceUnavailable') : '', video && model.pricing?.video_request_price_tiers?.length ? t('admin.channels.form.videoRequestTierHint') : '', originalCurrency !== paidCurrency ? t('modelPlaza.detail.currencyHint') : ''].filter(Boolean).join(' '),
    groups: (!model.pricing && !model.original_pricing) || (videoComparison && !videoComparison.prices.length && !videoComparison.original.length) ? [] : [{
      label: t('modelPlaza.detail.paidPrice'),
      original: videoComparison?.original ?? context[0]?.original ?? originalFields(model),
      prices: token
        ? context[0]?.prices ?? tokenPriceFields(model.pricing, paidPerMillion, true)
        : billingMode(model) === BILLING_MODE_AUDIO
          ? audioPriceFields(model)
          : videoComparison?.prices ?? [mediaPriceField(model, tiers[0]?.per_request_price ?? model.pricing?.per_request_price)]
    }]
  }]

  if (model.compatible_video_pricing) {
    const scopedModel = { ...model, pricing: model.compatible_video_pricing, original_pricing: null, video_price_reasoning: model.compatible_video_price_reasoning }
    const { prices } = videoComparisonFields(scopedModel, true)
    sections.push({
      id: 'compatible-video',
      title: t('modelPlaza.detail.compatibleVideoPrice'),
      accountDependent: model.video_price_depends_on_account,
      unit: '/v1/video/generations',
      hint: t('modelPlaza.detail.reasoningHint'),
      paidUnit: paidCurrency,
      groups: prices.length ? [{ label: t('modelPlaza.detail.paidPrice'), prices }] : []
    })
  }

  if (!video && (token ? context.length : tiers.length)) {
    sections.push({
      id: token ? 'context' : 'resolution',
      title: t(token ? 'modelPlaza.detail.contextTiers' : billingMode(model) === BILLING_MODE_PER_REQUEST ? 'modelPlaza.detail.priceTiers' : 'modelPlaza.detail.resolutionTiers'),
      ...comparisonUnits,
      unit: token && !context[0]?.original ? paidTokenUnit.value : undefined,
      hint: token ? [
        tiers.length ? (catalog ? t('modelPlaza.detail.paidPrice') + ' · ' : '') + tierHint(model) : '',
        catalog && model.original_long_context_basis ? t('modelPlaza.detail.catalogOriginalPrice') + ' · ' + tierHint({ ...model, long_context_basis: model.original_long_context_basis }) : ''
      ].filter(Boolean).join(' ') : undefined,
      groups: token
        ? context
        : [{
            label: t('modelPlaza.detail.paidPrice'),
            original: requestTierFields(model, tiers, true),
            prices: requestTierFields(model, tiers, false)
          }]
    })
  }

  const pricing = model.pricing
  const original = selected.original_pricing
  if ([pricing, original].some(p => p?.free_reference_images != null || p?.excess_image_price != null)) {
    const referenceFields = (source: typeof original, symbol: string) => {
      if (source?.free_reference_images == null && source?.excess_image_price == null) return []
      return [
        {
          key: 'free_reference_images',
          label: t('modelPlaza.detail.freeReferenceImages'),
          value: String(source.free_reference_images ?? 0)
        },
        {
          key: 'excess_image_price',
          label: t('modelPlaza.detail.excessImagePrice'),
          value: formatScaled(source.excess_image_price ?? 0, 1, symbol, MIN_DECIMALS) + ' ' + t('modelPlaza.table.perUnitImage')
        }
      ]
    }
    sections.push({
      id: 'reference-images',
      title: t('modelPlaza.detail.referenceImagePricing'),
      originalUnit: catalog ? undefined : selected.original_currency || paidCurrency,
      paidUnit: paidCurrency,
      unit: catalog ? paidCurrency : undefined,
      groups: [{
        label: t('modelPlaza.detail.paidPrice'),
        original: catalog ? undefined : referenceFields(original, currencySymbol(selected.original_currency)),
        prices: referenceFields(pricing, getSiteCurrencySymbol())
      }]
    })
  }

  if (token && model.pricing && timePeriods(model).length) {
    sections.push({
      id: 'time',
      title: t('modelPlaza.detail.timePricing'),
      unit: t('modelPlaza.detail.paidPrice') + ' · ' + paidTokenUnit.value,
      hint: timePricingRowHint(model),
      groups: timePeriods(model).flatMap(period => {
        const window = formatTimeWindow(period)
        return tokenPriceGroups(model, value => paidPerMillion(value, period)).map(group => ({
          ...group,
          label: [window, group.label].filter(Boolean).join(' · '),
          period: window,
          rate: periodRate(period),
          rateHint: t('modelPlaza.table.timePricingRateHint', { rate: effectiveRate.value, multiplier: period.multiplier })
        }))
      })
    })
  }

  return sections.map(priceTable)
})
</script>

<style scoped>
.plaza-price-details :is(td, th) {
  padding: 0.5rem 1rem;
  white-space: nowrap;
}

.plaza-price-details tr > td:first-child:not([data-original-field]),
.plaza-price-details th[scope="row"] {
  width: 38%;
  white-space: normal;
  min-width: 6.5rem;
  overflow-wrap: anywhere;
}

@media (max-width: 639px) {
  .plaza-price-details :is(td, th) {
    padding: 0.5rem;
  }
}

:global(.modal-content:has(.plaza-price-details)) {
  max-width: 52rem;
}

:global(.modal-body:has(> .plaza-price-details)) {
  overscroll-behavior: contain;
  scrollbar-width: thin;
  scrollbar-color: theme('colors.gray.500') transparent;
}

:global(.dark .modal-body:has(> .plaza-price-details)) {
  scrollbar-color: theme('colors.dark.400') transparent;
}
</style>
