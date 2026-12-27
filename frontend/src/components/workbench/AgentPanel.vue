<template>
  <div class="wb-stack">
    <div class="wb-card wb-stack">
      <div class="wb-between">
        <h3>{{ t('workbench.agent') }}</h3>
        <button class="wb-btn" v-if="jobId" @click="jobId = ''; brief = ''; plan = ''"><Icon name="plus" />{{ t('workbench.new') }}</button>
      </div>
      <div class="wb-row">
        <button v-for="kind in kinds" :key="kind" class="wb-btn wb-choice" :data-target="kind"
          :disabled="!!jobId || !s.options.some(opt => opt.kind === kind)" :aria-pressed="target === kind" @click="setKind(kind)">
          {{ t('workbench.kind.' + kind) }}
        </button>
      </div>
      <div class="wb-tool-special">
        <div class="wb-stack">
          <label for="agent-planner">{{ t('workbench.planner') }}</label>
          <Select id="agent-planner" v-model="planner" :disabled="!!jobId" :aria-label="t('workbench.planner')" :options="choices('text')" searchable />
        </div>
        <div class="wb-stack">
          <label for="agent-target">{{ t('workbench.target') }}</label>
          <Select id="agent-target" v-model="optionId" :disabled="!!jobId" :aria-label="t('workbench.target')" :options="choices(target)" searchable />
        </div>
      </div>
      <label for="agent-brief">{{ t('workbench.brief') }}</label>
      <textarea id="agent-brief" v-model="brief" :readonly="!!jobId" rows="6" class="wb-input" :placeholder="t('workbench.briefHint')" />
      <div v-if="roles.length" class="wb-stack">
        <label for="agent-role">{{ t('workbench.roles') }}</label>
        <Select id="agent-role" v-model="role" :disabled="!!jobId" :aria-label="t('workbench.roles')" :options="roles" searchable clearable />
      </div>
      <div class="wb-between">
        <small class="wb-grow">{{ t('workbench.planHint') }}</small>
        <button class="wb-btn wb-primary" :disabled="!brief.trim() || !planner || !optionId || !!jobId" data-action="plan" @click="prepare">
          {{ t('workbench.plan') }} <Icon name="arrowRight" />
        </button>
      </div>
    </div>
    <div v-if="jobId" class="wb-card wb-stack">
      <div class="wb-between">
        <h3>{{ t('workbench.reviewPlan') }}</h3>
        <span v-if="result" class="wb-pill">{{ t('workbench.status.' + result.status) }}</span>
      </div>
      <small class="wb-break">{{ t('workbench.jobId') }} · {{ jobId }}</small>
      <TextProgress :job="result" />
      <textarea v-if="text" class="wb-input" v-model="plan"
        :aria-label="t('workbench.reviewPlan')" rows="7" />
      <div class="wb-between">
        <button class="wb-btn" @click="s.navigate('history')">{{ t('workbench.history') }}</button>
        <button class="wb-btn wb-primary" data-action="apply-plan" :disabled="!plan.trim() || !text"
          @click="s.stage({ kind: target, prompt: plan.trim(), optionId })">
          {{ t('workbench.stage') }}<Icon name="arrowRight" />
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import { kinds, settledText, type Kind } from '@/api/workbench'
import TextProgress from './TextProgress.vue'
import { useWorkbench } from './useWorkbench'
import { optionRate } from './rates'

const s = useWorkbench()
const { t } = useI18n()
const target = ref<Kind>(s.kind)
const brief = ref('')
const plan = ref('')
const role = ref('')
const planner = ref('')
const optionId = ref('')
const jobId = ref('')
const result = computed(() => s.collection.tracked.get(jobId.value))
const text = computed(() => settledText(result.value))
const roles = computed(() => {
  const data = s.collection.drafts.roles?.data.items
  return Array.isArray(data) ? data.filter(r => typeof r?.name === 'string' && typeof r.direction === 'string')
    .map(r => ({ label: r.name, value: r.direction })) : []
})
function choices(kind: Kind) {
  return s.options.filter(opt => opt.kind === kind).map(opt => ({
    value: opt.id,
    label: [opt.model, opt.group_name, t('workbench.operation.' + opt.operation), optionRate(opt, t)].join(' · ')
  }))
}
function setKind(kind: Kind) {
  target.value = kind
  optionId.value = choices(kind)[0]?.value ?? ''
}
watch(() => s.options, () => {
  if (jobId.value) return
  planner.value = choices('text')[0]?.value ?? ''
  setKind(target.value)
}, { immediate: true })
watch(text, value => { plan.value = value ?? '' })
function prepare() {
  const selected = s.options.find(opt => opt.id === optionId.value)
  if (!selected) return s.report('unavailable')
  const instruction = t('workbench.planTask', { output: t('workbench.operation.' + selected.operation) })
  const prompt = [role.value, instruction, brief.value].filter(Boolean).join('\n\n')
  s.stage({ kind: 'text', prompt, optionId: planner.value }, job => { jobId.value = job.id })
}
</script>
