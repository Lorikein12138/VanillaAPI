<template>
  <div v-if="job?.kind === 'text' && job.status === 'running' && job.progress_chars != null"
    data-text-progress class="wb-writing" role="status">
    <span aria-hidden="true"><i></i><i></i><i></i></span>
    {{ t('workbench.writing', { n: job.progress_chars }) }}
  </div>
  <small v-else-if="job?.kind === 'text' && job.status === 'succeeded' && job.billing_status === 'pending'"
    role="status">{{ t('workbench.settlingText') }}</small>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Job } from '@/api/workbench'

defineProps<{ job?: Job }>()
const { t } = useI18n()
</script>
