<template>
  <article class="wb-card wb-stack wb-job" :class="{ 'wb-featured': featured }">
    <div class="wb-between">
      <div class="wb-grow">
        <small>{{ job.group_name }} · {{ t('workbench.operation.' + job.operation) }} · {{ date(job.created_at) }}</small>
        <h3 class="wb-break">{{ job.model }}</h3>
      </div>
      <span v-if="turn" class="wb-pill">{{ t('workbench.turnNumber', { n: job.conversation_turn }) }}</span>
      <span v-else class="wb-pill" :class="{
        'wb-good': job.status === 'succeeded',
        'wb-danger': ['failed','unknown'].includes(job.status)
      }" role="status">
        <span v-if="isActive(job) && job.progress_chars == null" class="wb-progress"></span>{{ t('workbench.status.' + job.status) }}
      </span>
    </div>
    <p class="wb-prose wb-bubble">{{ job.input.prompt }}</p>
    <div v-if="text">
      <p class="wb-prose" :class="{ 'wb-preview': !expanded && !featured && !turn }">{{ text }}</p>
      <div class="wb-row">
        <button v-if="!turn && !featured && text.length > 140" class="wb-btn wb-link" @click="expanded = !expanded">
          {{ t(expanded ? 'workbench.less' : 'workbench.expand') }}
        </button>
        <button class="wb-btn" @click="copyToClipboard(text)"><Icon name="copy" size="sm" />{{ t('workbench.copy') }}</button>
        <button class="wb-btn" @click="saveText"><Icon name="download" size="sm" />{{ t(job.kind === 'text' ? 'workbench.downloadReply' : 'workbench.download') }}</button>
        <button v-for="target in targets" :key="target.operation" class="wb-btn wb-choice" :data-reuse="target.operation"
          @click="s.stage({ kind: target.kind, prompt: text, optionId: target.id })">
          {{ t('workbench.operation.' + target.operation) }}<Icon name="arrowRight" size="sm" />
        </button>
      </div>
    </div>
    <div v-if="job.assets?.length" class="wb-gallery">
      <MediaCard v-for="asset in job.assets" :key="asset.id" :asset="asset" :auto="featured" hide-expiry />
    </div>
    <JobSettlement :job="job" :turn="turn" />
    <div v-if="!turn" class="wb-row">
      <button v-if="!s.recordsOnly && job.kind === 'text' && job.conversation_id && text"
        class="wb-btn wb-choice" data-action="continue" @click="s.continueJob(job)">
        <Icon name="chat" size="sm" />{{ t('workbench.continue') }}
      </button>
      <button v-if="!s.recordsOnly && !isActive(job) && job.status !== 'unknown' && job.can_recover !== true" class="wb-btn wb-choice"
        @click="s.restore(job.kind, job.input)"><Icon name="edit" size="sm" />{{ t('workbench.reopen') }}</button>
      <button v-if="!s.recordsOnly && !conversationTurn" :aria-pressed="job.favorite" class="wb-btn" :disabled="busy" data-action="favorite"
        :title="t('workbench.favoriteHint')" :aria-label="t(job.favorite ? 'workbench.unfavorite' : 'workbench.favorite') + ' · ' + t('workbench.favoriteHint')"
        @click="lib.update(job, 'favorite')">
        <Icon name="badge" size="sm" />{{ t(job.favorite ? 'workbench.unfavorite' : 'workbench.favorite') }}
      </button>
      <button class="wb-btn" :disabled="busy" @click="lib.update(job, 'refresh')"><Icon name="refresh" size="sm" />{{ t('workbench.refresh') }}</button>
      <button v-if="job.status === 'queued'" class="wb-btn wb-danger" :disabled="busy" @click="lib.update(job, 'cancel')">{{ t('workbench.cancelJob') }}</button>
      <button v-if="!conversationTurn && !isActive(job) && job.status !== 'unknown'" class="wb-btn wb-danger" data-action="delete-job"
        :disabled="busy" @click="lib.deleting = { type: 'jobs', id: job.id, name: job.model + ' · ' + job.id }">
        <Icon name="trash" size="sm" />{{ t('workbench.remove') }}
      </button>
    </div>
    <details>
      <summary>{{ t('workbench.details') }}</summary>
      <div class="wb-summary">
        <small class="wb-break">{{ t('workbench.jobId') }} · {{ job.id }}</small>
        <small v-if="job.status !== 'succeeded'">{{ t('workbench.expires', { time: date(job.expires_at) }) }}</small>
        <div class="wb-row">
          <span v-for="(value, key) in job.input.parameters" :key="key" class="wb-pill">
            {{ t('workbench.field.' + key) }} {{ s.describe(key, value) }}
          </span>
          <span v-for="file in job.input.assets" :key="file.id + file.role" class="wb-pill">{{ t('workbench.slot.' + file.role) }} · {{ file.id }}</span>
        </div>
      </div>
    </details>
  </article>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { settledText, type Job } from '@/api/workbench'
import { useClipboard } from '@/composables/useClipboard'
import { useWorkbench } from './useWorkbench'
import { date, download, isActive } from './creation'
import MediaCard from './MediaCard.vue'
import JobSettlement from './JobSettlement.vue'

const props = defineProps<{ job: Job; featured?: boolean; turn?: boolean }>()
const conversationTurn = computed(() => props.job.status === 'succeeded' && !!props.job.conversation_id)
const { t } = useI18n()
const s = useWorkbench()
const lib = s.collection
const { copyToClipboard } = useClipboard()
const expanded = ref(false)
const busy = computed(() => lib.updating.has(props.job.id))
const text = computed(() => settledText(props.job) ?? '')
const targets = computed(() => !s.recordsOnly && props.job.kind === 'text' && text.value
  ? s.options.filter((opt, index, list) => opt.kind !== 'text' && opt.operation !== 'edit' &&
    list.findIndex(o => o.operation === opt.operation) === index) : [])
function saveText() {
  if (text.value) download(new Blob([text.value], { type: 'text/plain;charset=utf-8' }), props.job.id + '.txt')
}
</script>
