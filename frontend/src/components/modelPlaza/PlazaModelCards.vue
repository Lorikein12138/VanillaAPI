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
      <div v-if="model.pricing" class="mb-3 mt-3">
        <p class="mb-1 text-xs font-medium text-gray-500 dark:text-dark-300">
          {{ t('modelPlaza.detail.standardPrice') }}
          <span v-if="billingMode(model) === BILLING_MODE_TOKEN">{{ paidTokenUnit }}</span>
        </p>
        <PlazaPriceFields :prices="prices" />
      </div>
      <p v-else class="my-3 text-xs text-gray-500 dark:text-dark-400">{{ t('modelPlaza.detail.noPricing') }}</p>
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
    :width="detailSections.length > 1 ? 'extra-wide' : 'wide'"
    @close="selectedKey = null"
  >
    <div v-if="selectedModel" class="plaza-price-details grid gap-3 text-sm text-gray-700 dark:text-gray-200 md:grid-cols-2">
      <section
        v-for="(section, index) in detailSections"
        :key="section.id"
        :data-price-section="section.id"
        class="min-w-0 rounded-xl border px-3.5 py-3"
        :class="[
          section.id === 'paid'
            ? 'border-primary-500/30 bg-primary-50 dark:border-primary-500/30 dark:bg-primary-950/20'
            : 'border-gray-200 bg-gray-50/70 dark:border-dark-700 dark:bg-dark-900/60',
          { 'md:col-span-2': index === detailSections.length - 1 && index % 2 === 0 }
        ]"
      >
        <header class="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1">
          <h4 class="font-semibold text-gray-900 dark:text-gray-50">{{ section.title }}</h4>
          <div class="flex flex-wrap items-baseline gap-x-2 text-xs text-gray-600 dark:text-dark-300">
            <span v-if="section.unit">{{ section.unit }}</span>
            <span v-if="section.id === 'paid'" data-price-rate>
              {{ t('modelPlaza.table.rate') }}
              <span v-if="hasCustomRate && !usesIndependentMediaRate(selectedModel)" class="mr-1 line-through">{{ rateMultiplier }}x</span>
              <span class="font-mono font-semibold text-primary-700 dark:text-primary-300">{{ requestRate(selectedModel) }}x</span>
            </span>
            <span v-if="section.periodRate != null" data-price-rate :title="section.periodHint">
              {{ t('modelPlaza.table.rate') }}
              <span class="font-mono font-semibold">{{ section.periodRate }}x</span>
            </span>
          </div>
        </header>

        <p v-if="!section.groups.length" class="mt-2 border-t border-gray-200 pt-2 text-xs text-gray-600 dark:border-dark-700 dark:text-dark-300">
          {{ t('modelPlaza.detail.noPricing') }}
        </p>
        <div v-else class="mt-2 divide-y divide-gray-200 border-t border-gray-200 dark:divide-dark-700 dark:border-dark-700">
          <template v-for="(block, blockIndex) in priceBlocks(section.groups)" :key="blockIndex">
            <table v-if="block.groups.length > 1" class="w-full table-fixed text-xs">
              <thead>
                <tr>
                  <td class="w-[42%]"></td>
                  <th
                    v-for="(group, groupIndex) in block.groups"
                    :key="groupIndex"
                    scope="col"
                    class="py-1.5 pl-2 text-right font-semibold text-primary-700 [overflow-wrap:anywhere] dark:text-primary-300"
                  >
                    {{ group.label }}
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-200/70 dark:divide-dark-700/75">
                <tr v-for="field in block.fields" :key="field.key">
                  <th scope="row" class="py-0.5 text-left font-normal text-gray-600 [overflow-wrap:anywhere] dark:text-dark-300">
                    {{ field.label }}
                  </th>
                  <td
                    v-for="(group, groupIndex) in block.groups"
                    :key="groupIndex"
                    :data-price-field="field.key"
                    class="py-0.5 pl-2 text-right font-mono font-semibold tabular-nums text-gray-900 [overflow-wrap:anywhere] dark:text-gray-50"
                  >
                    {{ group.prices.find(price => price.key === field.key)?.value ?? '–' }}
                  </td>
                </tr>
              </tbody>
            </table>
            <div v-else class="py-1" data-price-group>
              <h5 v-if="block.groups[0].label" class="mb-1 text-xs font-semibold text-primary-700 [overflow-wrap:anywhere] dark:text-primary-300">
                {{ block.groups[0].label }}
              </h5>
              <PlazaPriceFields :prices="block.groups[0].prices" aligned />
            </div>
          </template>
        </div>
        <p v-if="section.hint" class="mt-2 border-t border-gray-200 pt-2 text-xs leading-snug text-gray-600 [overflow-wrap:anywhere] dark:border-dark-700 dark:text-dark-300">{{ section.hint }}</p>
        <section v-if="section.id === 'paid' && reasoning.length" data-price-section="reasoning" class="mt-2 border-t border-gray-200 pt-2 dark:border-dark-700">
          <div>
            <h5 class="text-xs font-semibold text-gray-900 dark:text-gray-50">{{ t('modelPlaza.detail.reasoning') }}</h5>
            <p class="mt-1 text-xs leading-snug text-gray-600 dark:text-dark-300">{{ t('modelPlaza.detail.reasoningHint') }}</p>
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
import { getSiteCurrencySymbol } from '@/utils/siteCurrency'
import { platformLabel } from '@/utils/platformColors'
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
import type { UserPricingInterval } from '@/api/channels'

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = withDefaults(defineProps<{
  models: PlazaModel[]
  showOfficialPricing?: boolean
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
}>(), { showOfficialPricing: true })

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的官方 token 价与实付的按张/按次价不同量纲,混排无意义;
 * 2. 展示官方价时,组内按官方输出价从高到低,无官方价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    if (props.showOfficialPricing) {
      const pa = a.official_pricing?.output_price ?? -Infinity
      const pb = b.official_pricing?.output_price ?? -Infinity
      if (pa !== pb) return pb - pa
    }
    return b.name.localeCompare(a.name)
  })
})

const effectiveRate = computed(() => props.userRateMultiplier ?? props.rateMultiplier)
const hasCustomRate = computed(
  () => props.userRateMultiplier != null && props.userRateMultiplier !== props.rateMultiplier
)

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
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

/** 官方参考价不乘倍率。 */
function official(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, PER_MILLION, '$', MIN_DECIMALS)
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

function hasOfficialCache(o: NonNullable<PlazaModel['official_pricing']>): boolean {
  return o.cache_write_price != null || o.cache_read_price != null || o.cache_write_1h_price != null || o.cache_write_12h_price != null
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

/** 官方阶梯(后端按目录规则合成,不受分组开关影响)。 */
function officialIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.official_pricing?.intervals ?? [])
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取两行。 */
function hasTierCachePricing(intervals: UserPricingInterval[]): boolean {
  return intervals.some((iv) =>
    iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null ||
    iv.cache_write_multiplier != null || iv.cache_read_multiplier != null
  )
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
interface PriceGroup { label?: string; prices: PriceField[]; shared?: boolean }
interface PriceBlock { groups: PriceGroup[]; fields: PriceField[] }

const priceFieldOrder = [...tokenFields, ...cacheDurationFields].map(({ key }) => key)

function priceBlocks(groups: PriceGroup[]): PriceBlock[] {
  const tiers = groups.filter(group => !group.shared)
  const blocks: PriceBlock[] = []
  for (let index = 0; index < tiers.length; index += 2) {
    const pair = tiers.slice(index, index + 2)
    const fields = new Map(pair.flatMap(group => group.prices.map(field => [field.key, field] as const)))
    blocks.push({
      groups: pair,
      fields: priceFieldOrder.flatMap(key => {
        const field = fields.get(key)
        return field ? [field] : []
      })
    })
  }
  for (const group of groups.filter(group => group.shared)) {
    blocks.push({ groups: [group], fields: [] })
  }
  return blocks
}
interface PriceSection {
  id: string
  title: string
  unit?: string
  hint?: string
  periodRate?: number
  periodHint?: string
  groups: PriceGroup[]
}

function tokenPriceFields(source: TokenPrices | null, format: PriceFormatter, includeDurations: boolean): PriceField[] {
  const durations = includeDurations ? cacheDurationFields.filter(({ key }) => source?.[key] != null) : []
  return [...tokenFields, ...durations].map(({ key, label }) => ({
    key,
    label: t('modelPlaza.' + label),
    value: format(source?.[key])
  }))
}

function mediaPriceField(model: PlazaModel, value: number | null | undefined): PriceField {
  return {
    key: 'per_request_price',
    label: billingModeLabel(model),
    value: value == null ? '-' : paidRequestPrice(model, value) + ' ' + perUnitSuffix(model)
  }
}

function audioPriceFields(model: PlazaModel): PriceField[] {
  return ([
    { key: 'audio_second_price', label: 'audioSecondPrice' },
    { key: 'audio_reference_video_second_price', label: 'audioReferenceVideoSecondPrice' }
  ] as const).map(({ key, label }) => {
    const value = model.pricing?.[key]
    return {
      key,
      label: t('modelPlaza.detail.' + label),
      value: value == null ? '-' : paidRequestPrice(model, value) + ' ' + perUnitSuffix(model)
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
      : [mediaPriceField(model, requestIntervals(model)[0]?.per_request_price ?? model.pricing?.per_request_price)]
})))

function tokenPriceGroups(model: PlazaModel, format: PriceFormatter): PriceGroup[] {
  const tiers = tokenIntervals(model)
  return tiers.length
    ? tiers.map(tier => ({ label: tierLabel(tier), prices: tokenPriceFields(tier, format, true) }))
    : [{ prices: tokenPriceFields(model.pricing, format, true) }]
}

function officialPriceGroups(model: PlazaModel): PriceGroup[] {
  const pricing = model.official_pricing
  if (!pricing) return []
  const tiers = officialIntervals(model)
  if (!tiers.length) return [{ prices: tokenPriceFields(pricing, official, true) }]

  // Older catalogs can return tiered input/output with only top-level cache prices.
  const tieredCache = hasTierCachePricing(tiers)
  const groups: PriceGroup[] = tiers.map(tier => ({
    label: tierLabel(tier),
    prices: tokenPriceFields(tier, official, true).filter(({ key }) => tieredCache || !key.startsWith('cache_'))
  }))
  if (!tieredCache && hasOfficialCache(pricing)) {
    groups.push({
      label: t('modelPlaza.table.cache'),
      shared: true,
      prices: tokenPriceFields(pricing, official, true).filter(({ key }) => key.startsWith('cache_'))
    })
  }
  return groups
}

const detailSections = computed<PriceSection[]>(() => {
  const model = selectedModel.value
  if (!model) return []

  const token = billingMode(model) === BILLING_MODE_TOKEN
  const tiers = token ? tokenIntervals(model) : requestIntervals(model)
  const sections: PriceSection[] = [{
    id: 'paid',
    title: t('modelPlaza.table.paidPrice'),
    unit: token ? paidTokenUnit.value : undefined,
    groups: !model.pricing ? [] : [{
      prices: token
        ? tokenPriceFields(firstStandardTier(tiers) ?? model.pricing, paidPerMillion, !tiers.length)
        : billingMode(model) === BILLING_MODE_AUDIO
          ? audioPriceFields(model)
          : [mediaPriceField(model, tiers[0]?.per_request_price ?? model.pricing.per_request_price)]
    }]
  }]

  if (props.showOfficialPricing) {
    sections.push({
      id: 'official',
      title: t('modelPlaza.detail.officialReference'),
      unit: model.official_pricing ? t('modelPlaza.table.unitPerMillion', { currency: '$' }) : undefined,
      hint: officialIntervals(model).length ? t('modelPlaza.table.tierHint') : undefined,
      groups: officialPriceGroups(model)
    })
  }

  if (tiers.length) {
    sections.push({
      id: token ? 'context' : 'resolution',
      title: t(token ? 'modelPlaza.detail.contextTiers' : billingMode(model) === BILLING_MODE_PER_REQUEST ? 'modelPlaza.detail.priceTiers' : 'modelPlaza.detail.resolutionTiers'),
      unit: token ? paidTokenUnit.value : undefined,
      hint: token ? tierHint(model) : undefined,
      groups: token
        ? tokenPriceGroups(model, paidPerMillion)
        : [{ prices: tiers.map(tier => ({ ...mediaPriceField(model, tier.per_request_price), label: tierLabel(tier) })) }]
    })
  }

  const pricing = model.pricing
  if (pricing && (pricing.free_reference_images != null || pricing.excess_image_price != null)) {
    sections.push({
      id: 'reference-images',
      title: t('modelPlaza.detail.referenceImagePricing'),
      groups: [{
        prices: [
          {
            key: 'free_reference_images',
            label: t('modelPlaza.detail.freeReferenceImages'),
            value: String(pricing.free_reference_images ?? 0)
          },
          {
            key: 'excess_image_price',
            label: t('modelPlaza.detail.excessImagePrice'),
            value: formatScaled(pricing.excess_image_price ?? 0, 1, MIN_DECIMALS) + ' ' + t('modelPlaza.table.perUnitImage')
          }
        ]
      }]
    })
  }

  // Time pricing in the plaza adjusts token rates; media uses its own billing rate.
  if (token && model.pricing) {
    for (const period of timePeriods(model)) {
      sections.push({
        id: 'period-' + formatTimeWindow(period),
        title: t('modelPlaza.detail.timePeriod', { period: formatTimeWindow(period) }),
        unit: paidTokenUnit.value,
        hint: timePricingRowHint(model),
        groups: tokenPriceGroups(model, value => paidPerMillion(value, period)),
        periodRate: periodRate(period),
        periodHint: t('modelPlaza.table.timePricingRateHint', { rate: effectiveRate.value, multiplier: period.multiplier })
      })
    }
  }

  return sections
})
</script>

<style scoped>
@media (min-width: 1280px) {
  :global(.modal-content:has(.plaza-price-details > section:nth-child(2))) {
    max-width: 64rem;
  }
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
