<template>
  <section v-if="item || thread.failed || chats.failed || (history && rows.length) || (!history && chats.retiring)" class="wb-stack wb-conversations">
    <div v-if="history || chats.failed" class="wb-between">
      <h3 class="wb-row"><Icon name="chat" />{{ t(history ? 'workbench.conversations' : 'workbench.recentChats') }}</h3>
      <div class="wb-row">
        <button v-if="chats.failed" type="button" class="wb-btn" :disabled="chats.loading"
          :aria-label="t('workbench.refreshChats')" :title="t('workbench.refreshChats')" @click="chats.refresh">
          <Icon name="refresh" size="sm" />
        </button>
        <button v-if="history && item" type="button" class="wb-btn wb-link" @click="thread.clear">
          <Icon name="arrowLeft" size="sm" />{{ t('workbench.backToChats') }}
        </button>
      </div>
    </div>
    <small v-if="chats.failed" class="wb-danger" role="alert">{{ t('workbench.error.loadConversation') }}</small>
    <div v-if="history && rows.length && !item" class="wb-chat-grid">
      <button v-for="row in rows" :key="row.id" type="button" class="wb-chat-tile"
        :data-conversation="row.id" :title="row.title" :disabled="s.locked"
        @click="thread.load(row)">
        <span class="wb-row">
          <Icon v-if="row.favorite" name="badge" size="sm" />
          <b class="wb-ellipsis">{{ row.title }}</b>
          <span v-if="row.active_job_id" class="wb-progress" :aria-label="t('workbench.status.processing')"></span>
        </span>
        <span class="wb-chat-preview wb-ellipsis">{{ row.preview }}</span>
        <small class="wb-row">{{ t('workbench.totalTurns', { n: row.revision }) }} · {{ date(row.last_active_at) }}</small>
        <small class="wb-chat-meta wb-break">{{ row.group_name }} · {{ row.model }}</small>
        <small>{{ t('workbench.latestExpiry', { time: date(row.expires_at) }) }}</small>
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
      <ConversationActions v-if="history" :item="item" />
      <small v-else>{{ t('workbench.chatContext') }}</small>
      <button v-if="thread.more" class="wb-btn wb-link" data-action="earlier" :disabled="thread.loading" @click="thread.reload(true)">
        <span v-if="thread.loading" class="wb-progress"></span><Icon v-else name="chevronUp" size="sm" />
        {{ t(thread.loading ? 'common.loading' : 'workbench.earlier') }}
      </button>
      <div v-else-if="thread.loading" class="wb-row" role="status"><span class="wb-progress"></span>{{ t('common.loading') }}</div>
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
import ConversationActions from './ConversationActions.vue'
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
  if (props.history && feed.value) feed.value.scrollTop = feed.value.scrollHeight
}, { immediate: true })
// Snapshot the scroll position only when a page actually prepends the
// current turns. Readers may scroll or switch chats while the GET is pending.
watch(() => thread.turns, async (next, previous) => {
  const added = next.length - previous.length
  const id = item.value?.id
  if (!id || !previous.length || added <= 0 || previous[0].conversation_id !== id ||
    previous[0].id !== next[added]?.id || previous.at(-1)?.id !== next.at(-1)?.id) return
  const container = feed.value
  const node = props.history ? container : container?.closest<HTMLElement>('.wb-stream')
  if (!node || !container) return
  const offset = node.scrollHeight - node.scrollTop
  await nextTick()
  if (item.value?.id !== id || thread.turns !== next || feed.value !== container || !node.contains(container)) return
  node.scrollTop = node.scrollHeight - offset
}, { flush: 'pre' })
</script>
