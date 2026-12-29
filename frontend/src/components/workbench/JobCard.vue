<template>
  <article class="wb-card wb-stack wb-job" :class="{ 'wb-featured': featured, 'wb-exchange': turn || featured, 'wb-plain-turn': compact }">
    <p v-if="turn || featured" class="wb-prose wb-bubble" data-message="user">{{ job.input.prompt }}</p>
    <div class="wb-between wb-response-meta">
      <span v-if="turn || featured" class="wb-model-icon" aria-hidden="true"><ModelIcon :model="job.model" size="20px" /></span>
      <div class="wb-grow">
        <small v-if="!compact">{{ job.group_name }} · {{ t('workbench.operation.' + job.operation) }} · {{ date(job.created_at) }}</small>
        <h3 class="wb-break">{{ job.model }}</h3>
      </div>
      <span v-if="!compact || job.status !== 'succeeded'" class="wb-pill" :class="{
        'wb-good': job.status === 'succeeded',
        'wb-danger': ['failed','unknown'].includes(job.status)
      }" role="status">
        <span v-if="isActive(job) && job.progress_chars == null" class="wb-progress"></span>{{ t('workbench.status.' + job.status) }}
      </span>
    </div>
    <p v-if="!turn && !featured" class="wb-prose wb-bubble">{{ job.input.prompt }}</p>
    <div v-if="text">
      <ChatReply v-if="turn || featured" :text="text" />
      <p v-else class="wb-prose" data-message="assistant" :class="{ 'wb-preview': !expanded }">{{ text }}</p>
      <div v-if="!compact" class="wb-row">
        <button v-if="!featured && text.length > 140" class="wb-btn wb-link" @click="expanded = !expanded">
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
    <JobSettlement :job="job" :compact="compact" />
    <div v-if="compact" class="wb-turn-tools">
        <div class="wb-turn-buttons">
          <button v-if="text" class="wb-btn" :aria-label="t('workbench.copy')" :title="t('workbench.copy')" @click="copyToClipboard(text)">
            <Icon name="copy" size="sm" /><span class="sr-only">{{ t('workbench.copy') }}</span>
          </button>
          <button v-if="text" class="wb-btn" :aria-label="t('workbench.downloadReply')" :title="t('workbench.downloadReply')" @click="saveText">
            <Icon name="download" size="sm" /><span class="sr-only">{{ t('workbench.downloadReply') }}</span>
          </button>
          <button v-if="targets.length" class="wb-btn" data-action="reuse-reply" :aria-expanded="panel === 'reuse'"
            :aria-label="t('workbench.reuseReply')" :title="t('workbench.reuseReply')" @click="toggle('reuse')">
            <Icon name="sparkles" size="sm" />
          </button>
          <button class="wb-btn" data-action="turn-detail" :aria-expanded="panel === 'details'"
            :aria-label="t('workbench.details')" :title="t('workbench.details')" @click="toggle('details')">
            <Icon name="infoCircle" size="sm" />
          </button>
        </div>
    </div>
    <div v-if="compact && panel === 'reuse'" class="wb-row" role="group" :aria-label="t('workbench.reuseReply')">
      <button v-for="target in targets" :key="target.operation" class="wb-btn wb-choice" :data-reuse="target.operation"
        @click="s.stage({ kind: target.kind, prompt: text, optionId: target.id })">
        {{ t('workbench.operation.' + target.operation) }}<Icon name="arrowRight" size="sm" />
      </button>
    </div>
    <div v-if="!turn && (!compact || panel === 'details')" class="wb-row">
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
    <component :is="compact ? 'div' : 'details'" v-if="!compact || panel === 'details'" :class="{ 'wb-turn-detail': compact }">
      <summary v-if="!compact">{{ t('workbench.details') }}</summary>
      <div class="wb-summary">
        <div v-if="compact" class="wb-row">
          <small v-if="turn">{{ t('workbench.turnNumber', { n: job.conversation_turn }) }}</small>
          <small>{{ job.group_name }} · {{ t('workbench.operation.' + job.operation) }} · {{ date(job.created_at) }}</small>
        </div>
        <small class="wb-break">{{ t('workbench.jobId') }} · {{ job.id }}</small>
        <time v-if="compact || job.status !== 'succeeded'" :datetime="job.expires_at">{{ t('workbench.expires', { time: date(job.expires_at) }) }}</time>
        <div class="wb-row">
          <span v-for="(value, key) in job.input.parameters" :key="key" class="wb-pill">
            {{ t('workbench.field.' + key) }} {{ s.describe(key, value) }}
          </span>
          <span v-for="file in job.input.assets" :key="file.id + file.role" class="wb-pill">{{ t('workbench.slot.' + file.role) }} · {{ file.id }}</span>
        </div>
        <JobBilling v-if="compact" :job="job" compact />
      </div>
    </component>
  </article>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { settledText, type Job } from '@/api/workbench'
import { useClipboard } from '@/composables/useClipboard'
import { useWorkbench } from './useWorkbench'
import { date, download, isActive } from './creation'
import MediaCard from './MediaCard.vue'
import JobSettlement from './JobSettlement.vue'
import JobBilling from './JobBilling.vue'
import ChatReply from './ChatReply.vue'

const props = defineProps<{ job: Job; featured?: boolean; turn?: boolean }>()
const compact = computed(() => props.turn || (props.featured && props.job.kind === 'text'))
const conversationTurn = computed(() => props.job.status === 'succeeded' && !!props.job.conversation_id)
const { t } = useI18n()
const s = useWorkbench()
const lib = s.collection
const { copyToClipboard } = useClipboard()
const expanded = ref(false)
const panel = ref<'reuse' | 'details'>()
function toggle(name: 'reuse' | 'details') {
  panel.value = panel.value === name ? undefined : name
}
const busy = computed(() => lib.updating.has(props.job.id))
const text = computed(() => settledText(props.job) ?? '')
const targets = computed(() => !s.recordsOnly && props.job.kind === 'text' && text.value
  ? s.options.filter((opt, index, list) => opt.kind !== 'text' && opt.operation !== 'edit' &&
    list.findIndex(o => o.operation === opt.operation) === index) : [])
function saveText() {
  if (text.value) download(new Blob([text.value], { type: 'text/plain;charset=utf-8' }), props.job.id + '.txt')
}
</script>
