<template><span class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium" :class="tones[status]"><span class="h-1.5 w-1.5 rounded-full bg-current" />{{ t('tickets.statuses.' + status) }}</span></template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { TicketStatus } from '@/api/tickets'
defineProps<{status: TicketStatus}>()
const { t } = useI18n()
const tones: Record<TicketStatus,string> = {
  pending: 'bg-amber-50 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300',
  in_progress: 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300',
  waiting_user: 'bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300',
  resolved: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300',
  closed: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
}
</script>
