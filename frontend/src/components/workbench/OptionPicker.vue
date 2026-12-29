<template>
  <section class="wb-stack">
    <div class="wb-between">
      <h3>{{ t('workbench.settings') }}</h3>
      <button class="wb-btn wb-link" data-action="compare" @click="compare = true"><Icon name="arrowsUpDown" size="sm" />{{ t('workbench.compare') }}</button>
    </div>
    <div class="wb-field">
      <label for="studio-model">{{ t('workbench.model') }}</label>
      <Select id="studio-model" :model-value="s.option?.id" :options="models" searchable
        :aria-label="t('workbench.model')" :disabled="s.locked" @change="s.select(String($event))">
        <template #selected="{ option }">
          <span class="wb-break" :title="String(option?.label ?? '')">{{ option?.label || t('workbench.model') }}</span>
        </template>
        <template #option="{ option }">
          <div class="wb wb-option">
            <b class="wb-break" :title="option.label">{{ option.label }}</b>
            <small class="wb-break">{{ option.rate }}</small>
          </div>
        </template>
      </Select>
      <div v-if="s.option" class="wb-break wb-active-rate" data-active-rate aria-live="polite">
        <span v-if="active">{{ active.resolution }} · {{ t('workbench.seconds', { n: s.input.parameters.duration }) }}</span>
        <b>{{ optionRate(s.option, t, s.input) }}</b>
      </div>
      <details v-if="tiers.length > 1" class="wb-tiers">
        <summary>{{ t('workbench.videoTiers', { n: tiers.length }) }}</summary>
        <button v-for="(tier, i) in tiers" :key="i" data-video-tier :aria-pressed="active === tier"
          class="wb-btn wb-choice" :disabled="s.locked" @click="chooseTier([tier])">
          <span>{{ tier.resolution }} · {{ t('workbench.seconds', { n: tier.min_seconds === tier.max_seconds
            ? tier.min_seconds : tier.min_seconds + '–' + tier.max_seconds }) }}</span>
          <b>{{ tierRate(tier, t) }}</b>
        </button>
      </details>
    </div>
    <template v-if="s.option">
      <div v-for="field in fields" :key="field.key" class="wb-field" :data-field="field.key">
        <template v-if="field.key === 'duration' && tiers.length">
          <label for="studio-duration">{{ t('workbench.field.duration') }}</label>
          <Select id="studio-duration" :aria-label="t('workbench.field.duration')" :model-value="s.input.parameters.duration"
            :options="durations" :searchable="durations.length > 12" :disabled="s.locked" @change="chooseDuration" />
        </template>
        <template v-else-if="field.key === 'resolution' && tiers.length">
          <span>{{ t('workbench.field.resolution') }}</span>
          <div class="wb-row" role="group" :aria-label="t('workbench.field.resolution')">
            <button v-for="value in resolutions" :key="value" :data-resolution="value" class="wb-btn wb-choice"
              :aria-pressed="s.input.parameters.resolution === value" :disabled="s.locked"
              @click="chooseTier(tiers.filter(tier => tier.resolution === value))">{{ value }}</button>
          </div>
        </template>
        <template v-else-if="field.type === 'number'">
          <div class="wb-between">
            <label :for="'studio-' + field.key">{{ t('workbench.field.' + field.key) }}</label>
            <input v-model.number="s.input.parameters[field.key]" class="wb-input wb-number" :class="{ 'wb-token-value': tokenField(field.key) }"
              type="number" :inputmode="field.step === 1 ? 'numeric' : 'decimal'" :disabled="s.locked"
              :id="'studio-' + field.key" :min="field.min" :max="field.max" :step="field.step" />
          </div>
          <input v-if="field.min != null && field.max != null && !tokenField(field.key)" type="range" class="wb-range" :disabled="s.locked"
            :aria-label="t('workbench.field.' + field.key)" v-model.number="s.input.parameters[field.key]"
            :min="field.min" :max="field.max" :step="field.step" />
          <small v-if="field.key === 'compression_threshold'">{{ t('workbench.compressionHint') }}</small>
        </template>
        <template v-else-if="field.key === 'size' && field.custom_tiers?.length">
          <label for="studio-size">{{ t('workbench.field.size') }}</label>
          <Select id="studio-size" :aria-label="t('workbench.field.size')" :model-value="s.input.parameters.size"
            :options="sizeOptions(field)" :disabled="s.locked" @change="s.input.parameters.size = String($event)" />
          <div class="wb-dimensions">
            <label>{{ t('workbench.width') }}
              <input type="number" inputmode="numeric" class="wb-input" :disabled="s.locked" min="16" max="3840" step="16"
                :value="dimensions[0]" @input="setDimension(0, $event)" />
            </label>
            <label>{{ t('workbench.height') }}
              <input type="number" inputmode="numeric" class="wb-input" :disabled="s.locked" min="16" max="3840" step="16"
                :value="dimensions[1]" @input="setDimension(1, $event)" />
            </label>
          </div>
          <small :class="{ 'wb-danger': !validField(field, s.input.parameters.size) }">
            {{ t('workbench.sizeHint', { tiers: field.custom_tiers.join(' / ') }) }}
          </small>
        </template>
        <template v-else-if="['aspect_ratio', 'quality', 'resolution', 'background', 'output_format'].includes(field.key)">
          <span>{{ t('workbench.field.' + field.key) }}</span>
          <div class="wb-row" role="group" :aria-label="t('workbench.field.' + field.key)">
            <button v-for="value in field.options" :key="value" class="wb-btn wb-choice"
              :aria-pressed="s.input.parameters[field.key] === value" :disabled="s.locked || incompatible(field.key, value)"
              @click="chooseValue(field.key, value)">
              <span v-if="field.key === 'aspect_ratio'" class="wb-ratio" :style="ratio(value)"></span>
              {{ s.describe(field.key, value) }}
            </button>
          </div>
          <small v-if="field.key === 'output_format' && (s.input.parameters.background === 'transparent' || s.input.parameters.output_format === 'jpeg')">
            {{ t('workbench.transparencyHint') }}
          </small>
        </template>
        <template v-else>
          <label :for="'studio-' + field.key">{{ t('workbench.field.' + field.key) }}</label>
          <Select :id="'studio-' + field.key" v-model="s.input.parameters[field.key]" :disabled="s.locked" :searchable="(field.options?.length ?? 0) > 12"
            :aria-label="t('workbench.field.' + field.key)" :options="(field.options ?? []).map(value => ({ label: field.key === 'size' ? imageSizeLabel(value) : s.describe(field.key, value), value }))" />
        </template>
      </div>
    </template>
    <button class="wb-btn wb-muted" data-action="reload-catalog" :disabled="s.loading || s.locked" @click="s.refreshCatalog">
      <Icon name="refresh" size="sm" />{{ t('workbench.reload') }}
    </button>
    <BaseDialog :show="compare" width="wide" :title="t('workbench.compareTitle')" @close="compare = false">
      <div class="wb wb-stack">
        <div class="wb-row">
          <input v-model="search" type="search" class="wb-input wb-grow" :aria-label="t('workbench.findModel')" :placeholder="t('workbench.findModel')" />
          <button class="wb-btn wb-choice" :aria-pressed="pinsOnly" @click="pinsOnly = !pinsOnly">{{ t('workbench.pinned') }}</button>
        </div>
        <div v-if="!shown.length" class="wb-empty">{{ t('workbench.noMatches') }}</div>
        <div class="wb-compare">
          <div v-for="opt in shown" :key="opt.id" class="wb-compare-row">
            <button class="wb-btn" :aria-label="t('workbench.pin')" :aria-pressed="pins.includes(opt.id)"
              :disabled="s.collection.saving || !s.collection.loadedDrafts" @click="pin(opt.id)"><Icon name="badge" /></button>
            <button class="wb-model-row" :aria-pressed="s.option?.id === opt.id" @click="s.select(opt.id); compare = false">
              <span class="wb-break"><b :title="opt.model">{{ opt.model }}</b><small>{{ t('workbench.operation.' + opt.operation) }}</small></span>
              <span class="wb-break">{{ optionRate(opt, t) }}</span>
            </button>
          </div>
        </div>
      </div>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Field, Option } from '@/api/workbench'
import { activeField, imageSizeLabel, syncFormatFields, validField } from './creation'
import { optionRate, tierRate } from './rates'
import { activeTier, nearestTier, pricedDurations, videoSpecs, type Tier } from './videoSpecs'
import { useWorkbench } from './useWorkbench'

const { t } = useI18n()
const s = useWorkbench()
const tokenField = (key: string) => key === 'context_window' || key === 'max_tokens'
const fields = computed(() => s.option?.fields.filter(f => activeField(f.key, s.input.parameters)))
const dimensions = computed(() => String(s.input.parameters.size).split('x'))
function sizeOptions(field: Field) {
  const sizes = [...(field.options ?? [])]
  const size = String(s.input.parameters.size)
  if (!sizes.includes(size)) sizes.unshift(size)
  return sizes.map(value => ({ label: imageSizeLabel(value), value }))
}
function setDimension(index: number, event: Event) {
  const size = [...dimensions.value]
  size[index] = (event.target as HTMLInputElement).value
  s.input.parameters.size = size.join('x')
}
function incompatible(key: string, value: string) {
  return (key === 'background' && value === 'transparent' && s.input.parameters.output_format === 'jpeg') ||
    (key === 'output_format' && value === 'jpeg' && s.input.parameters.background === 'transparent')
}
function chooseValue(key: string, value: string) {
  const params = s.input.parameters
  params[key] = value
  if (key === 'output_format') syncFormatFields(s.option?.fields ?? [], params)
}
const compare = ref(false)
const search = ref('')
const pinsOnly = ref(false)
const pins = computed<string[]>(() => {
  const ids = s.collection.drafts.preferences?.data.pins
  return Array.isArray(ids) ? ids.filter(id => typeof id === 'string') : []
})
function pin(id: string) {
  const next = pins.value.includes(id) ? pins.value.filter(p => p !== id) : [id, ...pins.value]
  void s.save('preferences', { ...s.collection.drafts.preferences?.data, pins: next })
}
const tiers = computed(() => videoSpecs(s.option) ?? [])
const active = computed(() => activeTier(tiers.value, s.input.parameters))
const resolutions = computed(() => [...new Set(tiers.value.map(tier => tier.resolution))])
const durations = computed(() => pricedDurations(tiers.value, s.input.parameters.resolution).map(value => ({
  value, label: t('workbench.seconds', { n: value })
})))
function chooseTier(choices: Tier[]) {
  if (s.locked) return
  const params = nearestTier(choices, s.input.parameters)
  if (params) Object.assign(s.input.parameters, params)
}
function chooseDuration(value: unknown) {
  const selected = durations.value.find(item => item.value === value)
  if (selected && !s.locked) s.input.parameters.duration = selected.value
}
const models = computed(() => {
  const options = s.groupModels
  const count = new Map<string, number>()
  for (const opt of options) count.set(opt.model, (count.get(opt.model) ?? 0) + 1)
  return options.map(opt => ({
    label: count.get(opt.model) === 1 ? opt.model : opt.model + ' · ' + t('workbench.operation.' + opt.operation),
    value: opt.id, rate: optionRate(opt, t)
  }))
})
const shown = computed(() => {
  const q = search.value.toLocaleLowerCase().trim()
  const pinned = (o: Option) => pins.value.includes(o.id)
  return s.groupModels
    .filter(o => (!pinsOnly.value || pinned(o)) && [o.model, t('workbench.operation.' + o.operation)]
      .some(text => text.toLocaleLowerCase().includes(q)))
    .sort((a, b) => Number(pinned(b)) - Number(pinned(a)))
})
function ratio(value: string) {
  const [x, y] = value.split(':').map(Number)
  return x > 0 && y > 0 ? { width: 15 * x / Math.max(x, y) + 'px', height: 15 * y / Math.max(x, y) + 'px' } : {}
}
</script>

<style scoped>
.wb-number.wb-token-value { width: 122px; }
.wb-dimensions { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.wb-dimensions input { width: 100%; display: block; margin-top: 4px; }
</style>
