<template>
  <section v-if="!history || rows.length || item || chats.failed" class="wb-stack wb-conversations">
    <div class="wb-between">
      <h3 class="wb-row"><Icon name="chat" />{{ t(history ? 'workbench.conversations' : 'workbench.recentChats') }}</h3>
      <div class="wb-row">
        <button v-if="!history || chats.failed" type="button" class="wb-btn" :disabled="chats.loading"
          :aria-label="t('workbench.refreshChats')" :title="t('workbench.refreshChats')" @click="chats.refresh">
          <Icon name="refresh" size="sm" />
        </button>
        <button v-if="!history" type="button" class="wb-btn wb-choice" :disabled="s.locked"
          data-action="new-conversation" @click="s.clear"><Icon name="plus" size="sm" />{{ t('workbench.newChat') }}</button>
        <button v-else-if="item" type="button" class="wb-btn wb-link" @click="thread.clear">
          <Icon name="arrowLeft" size="sm" />{{ t('workbench.backToChats') }}
        </button>
      </div>
    </div>
    <small v-if="chats.failed" class="wb-danger" role="alert">{{ t('workbench.error.loadConversation') }}</small>
    <small v-else-if="!history && !rows.length && !item && !thread.failed">
      {{ t(chats.loading ? 'common.loading' : 'workbench.firstReply') }}
    </small>
    <div v-if="rows.length && !(history && item)" :class="history ? 'wb-chat-grid' : 'wb-chat-strip'">
      <button v-for="row in rows" :key="row.id" type="button" class="wb-chat-tile"
        :data-conversation="row.id" :aria-pressed="item?.id === row.id" :title="row.title" :disabled="s.locked"
        @click="history ? thread.load(row) : s.openConversation(row)">
        <span class="wb-row">
          <Icon v-if="row.favorite" name="badge" size="sm" />
          <b class="wb-ellipsis">{{ row.title }}</b>
          <span v-if="row.active_job_id" class="wb-progress" :aria-label="t('workbench.status.processing')"></span>
        </span>
        <span v-if="history" class="wb-chat-preview wb-ellipsis">{{ row.preview }}</span>
        <small class="wb-row">{{ t('workbench.totalTurns', { n: row.revision }) }} · {{ date(row.last_active_at) }}</small>
        <small v-if="history" class="wb-chat-meta wb-break">{{ row.group_name }} · {{ row.model }}</small>
        <small v-if="history">{{ t('workbench.latestExpiry', { time: date(row.expires_at) }) }}</small>
      </button>
    </div>
    <button v-if="thread.failed" class="wb-btn wb-link" data-action="reload-thread" @click="retry">
      <Icon name="refresh" size="sm" />{{ t('workbench.refreshChats') }}
    </button>
    <section v-if="item" class="wb-stack wb-chat-detail" data-thread>
      <div class="wb-between">
        <div class="wb-grow">
          <h3 class="wb-break">{{ item.title }}</h3>
          <small>{{ t('workbench.totalTurns', { n: item.revision }) }} ·
            <time :datetime="item.expires_at">{{ t('workbench.latestExpiry', { time: date(item.expires_at) }) }}</time>
          </small>
        </div>
        <button v-if="history && !s.recordsOnly" class="wb-btn wb-primary" data-action="continue"
          @click="s.openConversation(item)">{{ t('workbench.continue') }}<Icon name="arrowRight" size="sm" /></button>
      </div>
      <div class="wb-row wb-chat-actions">
        <button class="wb-btn wb-choice" data-action="export-conversation" :disabled="!!chats.exporting"
          @click="chats.saveFile(item)"><Icon name="download" size="sm" />
          {{ t(chats.exporting === item.id ? 'common.loading' : 'workbench.exportChat') }}
        </button>
        <button v-if="!s.recordsOnly" class="wb-btn" data-action="rename-conversation" :disabled="chats.busy"
          @click="chats.begin('rename', item)"><Icon name="edit" size="sm" />{{ t('workbench.renameChat') }}</button>
        <button v-if="!s.recordsOnly" class="wb-btn" data-action="favorite-conversation" :aria-pressed="item.favorite"
          :title="t('workbench.favoriteHint')" :disabled="chats.busy" @click="chats.favorite(item)">
          <Icon name="badge" size="sm" />{{ t(item.favorite ? 'workbench.unfavorite' : 'workbench.favorite') }}
        </button>
        <button class="wb-btn wb-danger" data-action="delete-conversation" :disabled="chats.busy || !!item.active_job_id"
          @click="chats.begin('delete', item)"><Icon name="trash" size="sm" />{{ t('workbench.removeChat') }}</button>
      </div>
      <div v-if="thread.loading" class="wb-row" role="status"><span class="wb-progress"></span>{{ t('common.loading') }}</div>
      <button v-else-if="thread.more" class="wb-btn wb-link" data-action="earlier" @click="earlier">
        <Icon name="chevronUp" size="sm" />{{ t('workbench.earlier') }}
      </button>
      <div v-if="thread.turns.length" ref="feed" class="wb-thread" tabindex="0" role="region" :aria-label="item.title">
        <JobCard v-for="turn in thread.turns" :key="turn.id" :job="turn" turn :data-turn="turn.conversation_turn" />
      </div>
      <small v-if="item.active_job_id" role="status">{{ t('workbench.error.conversationBusy') }}</small>
    </section>
    <RetiringNotice v-if="!history && chats.retiring" :item="chats.retiring" />
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { date } from './creation'
import { useWorkbench } from './useWorkbench'
import JobCard from './JobCard.vue'
import RetiringNotice from './RetiringNotice.vue'

const props = defineProps<{ history?: boolean }>()
const { t } = useI18n()
const s = useWorkbench()
const chats = s.conversations
const thread = props.history ? chats.history : chats.editor
const rows = computed(() => chats.items.filter(row => !props.history || !s.collection.jobPage.favorite || row.favorite))
const item = computed(() => thread.summary)
const feed = ref<HTMLElement>()
watch(() => item.value?.favorite, favorite => {
  if (props.history && s.collection.jobPage.favorite && favorite === false) thread.clear()
})
function retry() {
  s.error = ''
  if (!props.history && item.value && !s.option) void s.loadConversation(item.value)
  else void thread.reload()
}
watch(() => thread.turns.at(-1)?.id, async () => {
  await nextTick()
  if (feed.value) feed.value.scrollTop = feed.value.scrollHeight
}, { immediate: true })
async function earlier() {
  const node = feed.value
  if (!node) return
  const offset = node.scrollHeight - node.scrollTop
  await thread.reload(true)
  await nextTick()
  node.scrollTop = node.scrollHeight - offset
}
</script>
