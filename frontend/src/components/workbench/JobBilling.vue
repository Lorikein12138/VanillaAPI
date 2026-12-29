<template>
  <div class="wb-between wb-footer">
    <span class="wb-row">
      <small>{{ t('workbench.estimate') }} {{ money(job.estimated_cost) }}</small>
      <b>{{ t('workbench.billing.' + job.billing_status) }} {{ job.actual_cost != null && job.billing_status === 'settled' ? money(job.actual_cost) : '' }}</b>
    </span>
    <RouterLink class="wb-btn wb-link" :to="{ path: '/usage', query: { source: 'workbench', workbench_job_id: job.id } }">
      {{ t(compact ? 'workbench.turnBill' : 'workbench.bill') }}<Icon name="arrowRight" size="sm" />
    </RouterLink>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { Job } from '@/api/workbench'
import { money } from './creation'

defineProps<{ job: Job; compact?: boolean }>()
const { t } = useI18n()
</script>
