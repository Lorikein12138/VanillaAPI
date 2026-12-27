<template>
  <TextProgress :job="job" />
  <div v-if="!turn && job.status === 'succeeded' && (job.kind !== 'text' || job.billing_status === 'settled')" class="wb-expiry">
    <Icon name="clock" size="sm" />
    <time :datetime="job.expires_at">{{ t('workbench.latestExpiry', { time: date(job.expires_at) }) }}</time>
    <span>{{ t('workbench.downloadSoon') }}</span>
  </div>
  <div v-if="explanation || paidFailure || job.can_recover === true" class="wb-summary">
    <p v-if="explanation" class="wb-danger" role="status">{{ explanation }}</p>
    <b v-if="paidFailure">{{ t('workbench.paidFailure') }}</b>
    <template v-if="job.can_recover === true">
      <div class="wb-between">
        <span class="wb-grow">{{ t('workbench.retrieveHint') }}
          <strong v-if="job.billing_status === 'pending' || job.billing_status === 'unknown'">{{ t('workbench.retrieveSoon') }}</strong>
        </span>
        <button class="wb-btn wb-primary" data-action="retrieve" :disabled="lib.updating.has(job.id)"
          @click="lib.update(job, 'retrieve')">
          <Icon name="download" size="sm" />{{ t('workbench.retrieve') }}
        </button>
      </div>
      <p v-if="lib.retrievalFailures.has(job.id)" class="wb-danger" role="alert">{{ t('workbench.retrieveFailed') }}</p>
    </template>
  </div>
  <div class="wb-between wb-footer" :class="{ 'wb-turn-tools': turn }">
    <slot v-if="turn" name="actions" />
    <span class="wb-row">
      <small v-if="!turn">{{ t('workbench.estimate') }} {{ money(job.estimated_cost) }}</small>
      <b>{{ t('workbench.billing.' + job.billing_status) }} {{ job.actual_cost != null && job.billing_status === 'settled' ? money(job.actual_cost) : '' }}</b>
    </span>
    <RouterLink class="wb-btn wb-link" :to="{ path: '/usage', query: { source: 'workbench', workbench_job_id: job.id } }">
      {{ t(turn ? 'workbench.turnBill' : 'workbench.bill') }}<Icon name="arrowRight" size="sm" />
    </RouterLink>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { Job } from '@/api/workbench'
import { useWorkbench } from './useWorkbench'
import TextProgress from './TextProgress.vue'
import { date, failure, money } from './creation'

const props = defineProps<{ job: Job; turn?: boolean }>()
const { t } = useI18n()
const lib = useWorkbench().collection
const paidFailure = computed(() => props.job.status === 'failed' && props.job.billing_status === 'settled')
const explanation = computed(() => {
  if (props.job.error_code === 'WORKBENCH_GROUP_UNAVAILABLE') {
    if (props.job.status === 'processing') return t('workbench.error.groupWaiting')
    if (props.job.status === 'unknown') return t('workbench.error.groupTimeout')
  }
  const code = failure({ reason: props.job.error_code })
  if (code !== 'failed') return t('workbench.error.' + code)
  if (props.job.status === 'unknown') return t('workbench.unknown')
  if (props.job.status === 'failed') return t('workbench.jobFailed')
  return ''
})
</script>
