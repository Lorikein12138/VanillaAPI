<template>
  <section class="wb-stack">
    <div class="wb-between">
      <h3>{{ t('workbench.settings') }}</h3>
      <button class="wb-btn wb-link" data-action="compare" @click="compare = true"><Icon name="arrowsUpDown" size="sm" />{{ t('workbench.compare') }}</button>
    </div>
    <div class="wb-field">
      <label for="studio-group">{{ t('workbench.group') }}</label>
      <Select id="studio-group" :model-value="s.option?.group_id" :options="groups" searchable
        :aria-label="t('workbench.group')" :disabled="s.locked" @change="changeGroup">
        <template #selected="{ option }">
          <span :title="String(option?.label ?? '')">{{ option?.label || t('workbench.group') }}</span>
        </template>
      </Select>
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
      <div v-for="field in s.option.fields" :key="field.key" class="wb-field">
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
            <input v-model.number="s.input.parameters[field.key]" class="wb-input wb-number" type="number"
              :id="'studio-' + field.key" :min="field.min" :max="field.max" :step="field.step" />
          </div>
          <input v-if="field.min != null && field.max != null" type="range" class="wb-range"
            :aria-label="t('workbench.field.' + field.key)" v-model.number="s.input.parameters[field.key]"
            :min="field.min" :max="field.max" :step="field.step" />
        </template>
        <template v-else-if="field.key === 'aspect_ratio' || field.key === 'quality' || field.key === 'resolution'">
          <span>{{ t('workbench.field.' + field.key) }}</span>
          <div class="wb-row" role="group" :aria-label="t('workbench.field.' + field.key)">
            <button v-for="value in field.options" :key="value" class="wb-btn wb-choice"
              :aria-pressed="s.input.parameters[field.key] === value" @click="s.input.parameters[field.key] = value">
              <span v-if="field.key === 'aspect_ratio'" class="wb-ratio" :style="ratio(value)"></span>
              {{ s.describe(field.key, value) }}
            </button>
          </div>
        </template>
        <template v-else>
          <label :for="'studio-' + field.key">{{ t('workbench.field.' + field.key) }}</label>
          <Select :id="'studio-' + field.key" v-model="s.input.parameters[field.key]"
            :aria-label="t('workbench.field.' + field.key)" :options="(field.options ?? []).map(value => ({ label: s.describe(field.key, value), value }))" />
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
              <span class="wb-break"><b :title="opt.model">{{ opt.model }}</b><small>{{ opt.group_name }} · {{ t('workbench.operation.' + opt.operation) }}</small></span>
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
import type { Option } from '@/api/workbench'
import { optionRate, tierRate } from './rates'
import { activeTier, nearestTier, pricedDurations, videoSpecs, type Tier } from './videoSpecs'
import { useWorkbench } from './useWorkbench'

const { t } = useI18n()
const s = useWorkbench()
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
const groups = computed(() => {
  const map = new Map<number, { name: string; count: number }>()
  for (const item of s.choices) {
    const group = map.get(item.group_id) ?? { name: item.group_name, count: 0 }
    group.count++
    map.set(item.group_id, group)
  }
  return Array.from(map, ([value, group]) => ({
    value, label: group.count === 1 ? group.name : group.name + ' · ' + t('workbench.optionCount', { n: group.count })
  }))
})
const tiers = computed(() => videoSpecs(s.option) ?? [])
const active = computed(() => activeTier(tiers.value, s.input.parameters))
const resolutions = computed(() => [...new Set(tiers.value.map(tier => tier.resolution))])
const durations = computed(() => pricedDurations(tiers.value, s.input.parameters.resolution).map(([value, resolution]) => ({
  value, resolution, label: t('workbench.seconds', { n: value }) +
    (resolution === s.input.parameters.resolution ? '' : ' · ' + resolution)
})))
function chooseTier(choices: Tier[]) {
  if (s.locked) return
  const params = nearestTier(choices, s.input.parameters)
  if (params) Object.assign(s.input.parameters, params)
}
function chooseDuration(value: unknown) {
  const selected = durations.value.find(item => item.value === value)
  if (selected && !s.locked) Object.assign(s.input.parameters, { resolution: selected.resolution, duration: value })
}
const models = computed(() => {
  const options = s.choices.filter(o => o.group_id === s.option?.group_id)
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
  return s.choices
    .filter(o => (!pinsOnly.value || pinned(o)) && [o.model, o.group_name, t('workbench.operation.' + o.operation)]
      .some(text => text.toLocaleLowerCase().includes(q)))
    .sort((a, b) => Number(pinned(b)) - Number(pinned(a)) || a.model.localeCompare(b.model) ||
      a.group_name.localeCompare(b.group_name))
})
function changeGroup(id: unknown) {
  const candidates = s.choices.filter(c => c.group_id === id)
  const selected = candidates.find(c => s.option?.model === c.model && s.option?.operation === c.operation) ?? candidates[0]
  if (selected) s.select(selected.id)
}
function ratio(value: string) {
  const [x, y] = value.split(':').map(Number)
  return x > 0 && y > 0 ? { width: 15 * x / Math.max(x, y) + 'px', height: 15 * y / Math.max(x, y) + 'px' } : {}
}
</script>
