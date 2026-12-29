<template>
  <section class="wb-editor">
    <div class="wb-stream" role="region" :aria-label="t('workbench.chatStream')" tabindex="0"
      ref="stream" @scroll.passive="onScroll">
      <div class="wb-stream-inner" ref="inner">
        <div v-if="s.origin" class="wb-banner">
          <Icon name="link" />{{ t('workbench.linked') }}
          <button class="wb-btn wb-link" @click="s.navigate(s.origin)">{{ t('workbench.' + s.origin) }}<Icon name="arrowRight" /></button>
        </div>
        <ConversationPanel v-if="s.kind === 'text'" />
        <JobCard v-if="current && !inThread(current)" :key="current.id" :job="current" featured />
        <div v-if="s.loading && !s.options.length" class="wb-empty" role="status">
          <span class="wb-progress"></span>{{ t('common.loading') }}
        </div>
        <div v-else-if="s.choices.length === 0" class="wb-empty wb-no-models">
          <KindArt :kind="s.kind" />
          <h3>{{ t('workbench.noModels') }}</h3>
          <p>{{ t('workbench.noModelsHint') }}</p>
          <div v-if="alternatives.length" class="wb-row">
            <button v-for="kind in alternatives" :key="kind" class="wb-btn wb-choice" :disabled="s.locked"
              :data-switch-kind="kind" @click="s.switchKind(kind)">
              {{ t('workbench.kind.' + kind) }} <Icon name="arrowRight" size="sm" />
            </button>
          </div>
          <button class="wb-btn wb-choice" data-action="reload-catalog" :disabled="s.loading" @click="s.refreshCatalog">
            <Icon name="refresh" />{{ t('workbench.reload') }}
          </button>
        </div>
        <div v-else-if="welcome && !s.option" class="wb-empty wb-no-models">
          <KindArt :kind="s.kind" />
          <button class="wb-btn wb-primary" @click="emit('models')">{{ t('workbench.chooseGroup') }}</button>
        </div>
        <StudioWelcome v-else-if="welcome" />
        <div v-else-if="thread.loading && !thread.summary && !current && s.kind === 'text'" class="wb-empty" role="status">
          <span class="wb-progress"></span>{{ t('common.loading') }}
        </div>
        <details v-if="recent.length" :open="attention" class="wb-previous">
          <summary>{{ t('workbench.recent') }}</summary>
          <div class="wb-stack">
            <JobCard v-for="job in recent" :key="job.id" :job="job" />
            <button class="wb-btn wb-link" @click="s.navigate('history')">{{ t('workbench.history') }}<Icon name="chevronRight" size="sm" /></button>
          </div>
        </details>
      </div>
    </div>
    <div v-if="away && (chatting || current)" class="wb-jump">
      <button class="wb-btn wb-choice" :aria-label="t('workbench.latestReply')" :title="t('workbench.latestReply')" @click="latest">
        <Icon name="arrowDown" />
      </button>
    </div>
    <StudioComposer :short="short" @models="emit('models')" />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { kinds, type Job } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import { isActive } from './creation'
import { useWorkbench } from './useWorkbench'
import KindArt from './KindArt.vue'
import JobCard from './JobCard.vue'
import ConversationPanel from './ConversationPanel.vue'
import StudioWelcome from './StudioWelcome.vue'
import StudioComposer from './StudioComposer.vue'

defineProps<{ short: boolean }>()
const emit = defineEmits<{ models: [] }>()
const { t } = useI18n()
const s = useWorkbench()
const thread = s.conversations.editor
const alternatives = computed(() => kinds.filter(kind => s.options.some(option => option.kind === kind)))
const chatting = computed(() => s.kind === 'text' && !!thread.summary)
const current = computed(() => s.currentJob ?? (chatting.value ? s.collection.tracked.get(thread.summary?.active_job_id ?? '') : undefined))
const inThread = (job: Job) => job.conversation_id && job.status === 'succeeded' &&
  job.conversation_id === thread.summary?.id && !thread.failed
const recent = computed(() => chatting.value || current.value ? [] : s.collection.jobs
  .filter(job => job.kind === s.kind && !(job.conversation_id && job.status === 'succeeded' && job.billing_status === 'settled')).slice(0, 3))
const attention = computed(() => recent.value.some(job => isActive(job) || job.can_recover || job.billing_status === 'pending'))
const welcome = computed(() => !current.value && !chatting.value && !attention.value &&
  (s.kind !== 'text' || !thread.loading && !thread.failed))
const stream = ref<HTMLElement>()
const inner = ref<HTMLElement>()
const away = ref(false)
function onScroll() {
  const node = stream.value
  if (node) away.value = node.scrollHeight - node.scrollTop - node.clientHeight > 64
}
function latest() {
  if (stream.value) stream.value.scrollTop = stream.value.scrollHeight
  away.value = false
}
function follow() {
  if (!away.value && (chatting.value || current.value)) latest()
}
watch([() => s.kind, () => thread.summary?.id], () => {
  if (chatting.value) latest()
  else if (stream.value) { stream.value.scrollTop = 0; away.value = false }
}, { flush: 'post' })
watch(() => current.value?.id, id => { if (id) latest() }, { flush: 'post' })
watch(() => thread.turns.at(-1)?.id, follow, { flush: 'post' })
let observer: ResizeObserver | undefined
onMounted(() => {
  follow()
  if (typeof ResizeObserver !== 'undefined' && stream.value && inner.value) {
    observer = new ResizeObserver(follow)
    observer.observe(stream.value)
    observer.observe(inner.value)
  }
})
onUnmounted(() => observer?.disconnect())
</script>
