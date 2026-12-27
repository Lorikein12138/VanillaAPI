<template>
  <div class="wb-stack">
    <div class="wb-card wb-stack">
      <h3>{{ t('workbench.team') }}</h3>
      <p>{{ t('workbench.teamFlow') }}</p>
      <p v-if="unique.length < 2" class="wb-banner wb-warn">{{ t('workbench.needTeam') }}</p>
      <template v-else>
        <label for="team-question">{{ t('workbench.question') }}</label>
        <textarea id="team-question" class="wb-input" v-model="question" rows="4" :readonly="started" />
        <div class="wb-row">
          <button class="wb-btn wb-choice" data-action="add-contributor" :disabled="started || !free || members.length >= 8" @click="add">
            <Icon name="plus" size="sm" />{{ t('workbench.addModel') }}
          </button>
          <button v-if="started" class="wb-btn" @click="reset">{{ t('workbench.restartTeam') }}</button>
        </div>
      </template>
    </div>
    <template v-if="unique.length >= 2">
      <div class="wb-tool-special">
        <article v-for="(member, index) in members" :key="member.uid" class="wb-card wb-stack">
          <div class="wb-between">
            <b>{{ t('workbench.contributor') }} {{ index + 1 }}</b>
            <button v-if="!started && members.length > 2" class="wb-btn" @click="members.splice(index, 1)">{{ t('workbench.detachModel') }}</button>
          </div>
          <Select v-model="member.id" :options="choices(member)" :disabled="started" :aria-label="t('workbench.contributor')" searchable />
          <div v-if="result(member)" class="wb-stack">
            <div class="wb-between">
              <span class="wb-pill">{{ t('workbench.status.' + result(member)?.status) }}</span>
              <small>{{ t('workbench.billing.' + result(member)?.billing_status) }}</small>
              <RouterLink class="wb-btn wb-link" :to="{ path: '/usage', query: { source: 'workbench', workbench_job_id: member.job } }">
                {{ t('workbench.bill') }}<Icon name="arrowRight" size="sm" />
              </RouterLink>
            </div>
            <TextProgress :job="result(member)" />
            <p v-if="settledText(result(member))" class="wb-prose wb-preview">{{ settledText(result(member)) }}</p>
          </div>
          <button class="wb-btn wb-choice" :disabled="!question.trim() || !canPrepare(member)" data-action="ask" @click="ask(member)">
            {{ t(member.job && canPrepare(member) ? 'workbench.retry' : 'workbench.ask') }}<Icon name="arrowRight" size="sm" />
          </button>
        </article>
      </div>
      <div class="wb-card wb-stack">
        <h3>{{ t('workbench.synthesis') }}</h3>
        <Select v-model="summary.id" :options="choices()" :disabled="!!summary.job" :aria-label="t('workbench.synthesis')" searchable />
        <template v-if="complete && canPrepare(summary)">
          <div class="wb-between">
            <label for="team-synthesis">{{ t('workbench.reviewSummary') }}</label>
            <small id="team-size" aria-live="polite" :class="{ 'wb-danger': size > limit }">{{ size }} / {{ limit }}</small>
          </div>
          <textarea id="team-synthesis" class="wb-input" v-model="draft" rows="8"
            :aria-invalid="size > limit" aria-describedby="team-size" />
          <div v-if="size > limit" class="wb-banner wb-warn" role="alert">
            {{ t('workbench.reduceSummary', { n: size - limit }) }}
            <button class="wb-btn wb-choice" data-action="excerpt" @click="excerpt">
              {{ t('workbench.excerpt') }}
            </button>
          </div>
          <div v-if="edits !== undefined" class="wb-between">
            <small>{{ t('workbench.keepOriginal') }}</small>
            <button class="wb-btn wb-link" data-action="restore-synthesis" @click="edits = undefined">
              <Icon name="refresh" size="sm" />{{ t('workbench.restoreSummary') }}
            </button>
          </div>
        </template>
        <TextProgress :job="result(summary)" />
        <p v-if="result(summary)" class="wb-prose">{{ settledText(result(summary)) || t('workbench.status.' + result(summary)?.status) }}</p>
        <div class="wb-between">
          <small>{{ t('workbench.summaryHint') }}</small>
          <button class="wb-btn wb-primary" :disabled="!ready" data-action="synthesize" @click="synthesize">
            {{ t('workbench.synthesize') }}<Icon name="arrowRight" size="sm" />
          </button>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import { settledText } from '@/api/workbench'
import TextProgress from './TextProgress.vue'
import { useWorkbench } from './useWorkbench'
import { lengthOf, maxPrompt } from './creation'
import { optionRate } from './rates'

interface Member { uid: string; id: string; job?: string }
const s = useWorkbench()
const { t } = useI18n()
const question = ref('')
const edits = ref<string>()
const options = computed(() => s.options.filter(item => item.kind === 'text'))
const unique = computed(() => options.value.filter((item, i, all) => all.findIndex(o => o.model === item.model) === i))
const members = ref<Member[]>([])
const summary = reactive<Member>({ uid: 'summary', id: '' })
const started = computed(() => members.value.some(member => member.job))
const model = (id: string) => options.value.find(o => o.id === id)?.model
const free = computed(() => unique.value.find(o => members.value.every(member => model(member.id) !== o.model)))
function add() {
  if (!started.value && free.value && members.value.length < 8) members.value.push({ id: free.value.id, uid: crypto.randomUUID() })
}
function reset() {
  members.value = []
  question.value = ''
  edits.value = undefined
  summary.job = undefined
  summary.id = unique.value[0]?.id ?? ''
  add()
  add()
}
watch(unique, () => { if (!started.value) reset() }, { immediate: true })
function choices(current?: Member) {
  return options.value.map(option => ({
    value: option.id,
    label: [option.model, option.group_name, optionRate(option, t)].join(' · '),
    disabled: !!current && members.value.some(member => member.uid !== current.uid && model(member.id) === option.model)
  }))
}
function result(member: Member) {
  return member.job ? s.collection.tracked.get(member.job) : undefined
}
function canPrepare(member: Member) {
  if (!member.job) return true
  const job = result(member)
  return job?.billing_status === 'not_charged' && (job.status === 'failed' || job.status === 'cancelled')
}
const complete = computed(() => members.value.length >= 2 &&
  members.value.every(member => settledText(result(member))))
const sources = computed(() => [
  question.value.trim(),
  ...members.value.map((member, index) => t('workbench.contributor') + ' ' + (index + 1) + '\n' + (settledText(result(member)) ?? ''))
])
const instruction = computed(() => t('workbench.summaryTask'))
const draft = computed({
  get: () => edits.value ?? [instruction.value, ...sources.value].join('\n\n'),
  set: value => { edits.value = value }
})
const size = computed(() => lengthOf(draft.value.trim()))
const limit = maxPrompt()
const ready = computed(() => complete.value && canPrepare(summary) && size.value > 0 && size.value <= limit)

// Local, opt-in excerpts. Short replies leave their unused space for long
// replies. Preserve the opening and the conclusion of every answer.
function excerpt() {
  const original = edits.value == null ? sources.value : [edits.value.trim()]
  const header = edits.value == null ? instruction.value + '\n\n' : ''
  const parts = original.map(text => Array.from(text))
  let room = limit - lengthOf(header) - (parts.length - 1) * 2
  const ordered = [...parts].sort((a, b) => a.length - b.length)
  const shortened = new Map<string[], string>()
  ordered.forEach((part, i) => {
    const amount = Math.floor(room / (ordered.length - i))
    room -= Math.min(amount, part.length)
    if (part.length <= amount) return
    const head = Math.floor((amount - 3) / 2)
    shortened.set(part, part.slice(0, head).join('') + '\n…\n' + part.slice(-(amount - head - 3)).join(''))
  })
  edits.value = header + parts.map(part => shortened.get(part) ?? part.join('')).join('\n\n')
}
function ask(member: Member) {
  if (!canPrepare(member)) return
  s.stage({ kind: 'text', optionId: member.id, prompt: question.value.trim() }, job => { member.job = job.id })
}
function synthesize() {
  if (!ready.value) return
  s.stage({ kind: 'text', optionId: summary.id, prompt: draft.value.trim() }, job => { summary.job = job.id })
}
</script>
