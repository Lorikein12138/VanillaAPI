<template>
  <div class="wb-stack">
    <div class="wb-between">
      <h2>{{ t('workbench.' + s.panel) }}</h2>
      <button class="wb-btn wb-choice" @click="refresh"><Icon name="refresh" size="sm" />{{ t('workbench.refresh') }}</button>
    </div>
    <template v-if="s.panel === 'history'">
      <RetentionNotice place="history" />
      <div class="wb-row">
        <button class="wb-btn wb-choice" :aria-pressed="!jobs.kind" @click="lib.history(1, undefined, jobs.favorite)">{{ t('workbench.all') }}</button>
        <button v-for="kind in kinds" :key="kind" class="wb-btn wb-choice" :aria-pressed="jobs.kind === kind"
          @click="lib.history(1, kind, jobs.favorite)">{{ t('workbench.kind.' + kind) }}</button>
        <button class="wb-btn wb-choice" :aria-pressed="jobs.favorite" @click="lib.history(1, jobs.kind, !jobs.favorite)">
          <Icon name="badge" size="sm" />{{ t('workbench.favorites') }}
        </button>
        <RouterLink class="wb-btn wb-link" to="/usage?source=workbench">{{ t('workbench.bill') }}<Icon name="arrowRight" size="sm" /></RouterLink>
      </div>
      <ConversationPanel v-if="showChats" history />
      <div v-if="jobs.busy" class="wb-empty" role="status">{{ t('common.loading') }}</div>
      <div v-else-if="!lib.jobs.length && !hasChats" class="wb-card wb-empty"><Icon name="clock" size="xl" />{{ t('workbench.noJobs') }}</div>
      <div v-else class="wb-history">
        <JobCard v-for="job in lib.jobs" :key="job.id" :job="job" />
      </div>
      <PageControls :page="jobs.page" :total="jobs.total" @go="lib.history($event, jobs.kind, jobs.favorite)" />
    </template>
    <template v-if="s.panel === 'files'">
      <RetentionNotice place="files" />
      <div class="wb-card wb-stack">
        <div v-if="lib.storage" class="wb-between">
          <span>{{ formatBytes(lib.storage.used_bytes) }} / {{ formatBytes(lib.storage.limit_bytes) }}</span>
          <small>{{ t('workbench.storage') }}</small>
        </div>
        <progress v-if="lib.storage" :value="lib.storage.used_bytes" :max="lib.storage.limit_bytes" :aria-label="t('workbench.storage')"></progress>
        <div class="wb-between" v-if="!s.recordsOnly">
          <small>{{ t('workbench.fileHint') }}</small>
          <FileUpload />
        </div>
      </div>
      <div class="wb-row">
        <button class="wb-btn wb-choice" :aria-pressed="!files.kind" @click="lib.listFiles()">{{ t('workbench.all') }}</button>
        <button v-for="kind in media" :key="kind" class="wb-btn wb-choice" :aria-pressed="files.kind === kind"
          @click="lib.listFiles(1, kind)">{{ t('workbench.kind.' + kind) }}</button>
      </div>
      <FileShelf />
    </template>
    <template v-if="s.panel === 'drafts'">
      <div v-if="!lib.loadedDrafts && !s.error" class="wb-empty" role="status">{{ t('common.loading') }}</div>
      <div v-else-if="!drafts.length" class="wb-card wb-empty"><Icon name="cloud" size="xl" />{{ t('workbench.noDrafts') }}</div>
      <div v-for="draft in drafts" :key="draft.kind" class="wb-card wb-stack">
        <div class="wb-between">
          <h3>{{ t('workbench.kind.' + draft.kind) }}</h3><small>{{ date(draft.updated_at) }} · v{{ draft.revision }}</small>
        </div>
        <p v-if="typeof draft.data.prompt === 'string'" class="wb-prose wb-preview">{{ draft.data.prompt }}</p>
        <div class="wb-row">
          <button v-if="!s.recordsOnly && isKind(draft.kind)" class="wb-btn wb-choice" @click="s.restore(draft.kind, draft.data, true)">{{ t('workbench.restore') }}</button>
          <button class="wb-btn" @click="exportDraft(draft)"><Icon name="download" size="sm" />{{ t('workbench.export') }}</button>
          <button class="wb-btn wb-danger" @click="lib.deleting = { type: 'drafts', id: draft.kind, name: t('workbench.kind.' + draft.kind) }">
            <Icon name="trash" size="sm" />{{ t('workbench.remove') }}
          </button>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { kinds, type Kind, type Draft, type Media } from '@/api/workbench'
import { formatBytes } from '@/utils/format'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'
import { date, download } from './creation'
import FileUpload from './FileUpload.vue'
import FileShelf from './FileShelf.vue'
import JobCard from './JobCard.vue'
import ConversationPanel from './ConversationPanel.vue'
import RetentionNotice from './RetentionNotice.vue'
import PageControls from './PageControls.vue'

const { t } = useI18n()
const s = useWorkbench()
const lib = s.collection
const jobs = lib.jobPage
const showChats = computed(() => !jobs.kind || jobs.kind === 'text')
const hasChats = computed(() => showChats.value && s.conversations.items.some(row => !jobs.favorite || row.favorite))
watch(() => [jobs.kind, jobs.favorite], () => s.conversations.history.clear())
const files = lib.filePage
const media: Media[] = ['image', 'audio', 'video']
const drafts = computed(() => Object.values(lib.drafts).filter((d): d is Draft => !!d))
const isKind = (key: string): key is Kind => kinds.some(kind => key === kind)
function exportDraft(draft: Draft) {
  download(new Blob([JSON.stringify(draft.data, null, 2)], { type: 'application/json' }), draft.kind + '.json')
}
function refresh() {
  if (s.panel === 'history') void lib.history(jobs.page, jobs.kind, jobs.favorite)
  if (s.panel === 'files') void lib.listFiles(files.page, files.kind)
  if (s.panel === 'drafts') void lib.loadDrafts()
}
</script>
