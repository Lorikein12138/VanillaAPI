<template>
  <div class="grid min-w-0 gap-5 bg-gray-50 p-4 text-xs leading-5 text-gray-600 [overflow-wrap:anywhere] dark:bg-dark-900 dark:text-gray-300 lg:grid-cols-2">
    <section v-for="kind in (['v1', 'v2'] as const)" :key="kind" class="min-w-0">
      <h4 class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">
        {{ label(kind === 'v1' ? 'requestHistory' : 'streamHistory') }}
      </h4>
      <p v-if="kind === 'v2' && !ready">{{ label('notReady') }}</p>
      <template v-else>
        <p v-if="!member[kind]?.length">{{ label('noHistory') }}</p>
        <article
          v-for="(item, index) in member[kind]"
          :key="index"
          class="border-t border-gray-200 py-2 dark:border-dark-700"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <strong class="text-gray-900 dark:text-white">{{ item.model }}</strong>
            <span class="badge" :class="badge(item)">{{ label(state(item)) }}</span>
          </div>
          <p>{{ [item.operation, item.transport, item.tier, 'wire' in item ? item.wire : item.workload].filter(Boolean).join(' · ') }}</p>
          <p v-if="'wire' in item">{{ item.workloads?.join(' · ') }}</p>
          <p>{{ t('admin.accountScores.dimensions', {
            size: item.input_size, effort: item.effort || '—', duration: item.duration || '—',
            thinking: item.thinking_level || label(item.thinking_enabled ? 'on' : 'off'),
          }) }}</p>
          <template v-if="!('wire' in item)">
            <p class="mt-1 font-medium text-gray-900 dark:text-white">{{ metrics(item) }}</p>
            <p>{{ t('admin.accountScores.coverage', { count: item.sample_count, minutes: item.score_window_minutes }) }}</p>
            <p v-if="item.health?.next_retest_at">{{ t('admin.accountScores.retest', { time: format(item.health.next_retest_at) }) }}</p>
          </template>
          <p v-else class="mt-1 font-medium text-gray-900 dark:text-white">
            {{ t('admin.accountScores.streamCounts', {
              count: item.sample_count, state: item.state_count,
              value: item.latest_first_output_ms == null ? '—' : item.latest_first_output_ms + ' ms',
            }) }}
          </p>
          <p>{{ t('admin.accountScores.latest', { time: format(item.latest_sample_at) }) }}</p>
        </article>
        <p v-if="kind === 'v1' ? member.v1_truncated : member.v2_truncated">{{ label('truncated') }}</p>
      </template>
    </section>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AdaptiveScoreMember, AdaptiveScoreV1, AdaptiveScoreV2 } from '@/api/admin/groups'

const props = defineProps<{ member: AdaptiveScoreMember; ready: boolean; formatter: Intl.DateTimeFormat }>()
const { t } = useI18n()
const label = (key: string) => t(`admin.accountScores.${key}`)
const format = (value: string | null) => value ? props.formatter.format(new Date(value)) : '—'
const state = (item: AdaptiveScoreV1 | AdaptiveScoreV2) =>
  'state' in item ? item.state : item.health?.state ?? 'unknownHealth'

function badge(item: AdaptiveScoreV1 | AdaptiveScoreV2) {
  switch (state(item)) {
    case 'normal':
    case 'recovered':
    case 'healthy':
      return 'badge-success'
    case 'unknownHealth':
    case 'insufficient':
      return 'badge-gray'
    default:
      return 'badge-warning'
  }
}

function metrics(item: AdaptiveScoreV1) {
  if (!item.known) return label('insufficient')
  const stream = item.score_kind === 'text_stream'
  return t(stream ? 'admin.accountScores.streamMetrics' : 'admin.accountScores.generalMetrics', {
    rate: item.reliability == null ? '—' : item.reliability + (stream ? '%' : ''),
    value: item.latency ?? '—',
  })
}
</script>
