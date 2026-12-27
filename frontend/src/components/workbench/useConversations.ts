import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import type { Conversation, Job, WorkbenchAPI } from '@/api/workbench'
import { download, failure, isActive, lengthOf } from './creation'
import type { useCollection } from './useCollection'

type Collection = ReturnType<typeof useCollection>
type Action = { type: 'rename' | 'delete'; item: Conversation }

export function useConversations(api: WorkbenchAPI, lib: Collection, report: (message: string) => void, recordsOnly: boolean) {
  const items = ref<Conversation[]>([])
  const loading = ref(false)
  const failed = ref(false)
  const busy = ref(false)
  const exporting = ref('')
  const action = ref<Action>()
  const title = ref('')
  // The previous reply can expire while a new one is still being billed.
  // Invalidate only the known revision, unless a delete was acknowledged.
  const deleted = new Set<string>()
  const expiredRevisions = new Map<string, number>()
  const expired = (item: Conversation) => Date.parse(item.expires_at) <= Date.now()
  const inactive = (item: Conversation) => deleted.has(item.id) || expired(item) ||
    item.revision <= (expiredRevisions.get(item.id) ?? 0)
  let request = 0
  let closed = false

  // A read-only history view must not replace the editor's current binding.
  function makeThread() {
    const summary = ref<Conversation>()
    const turns = ref<Job[]>([])
    const more = ref(false)
    const loading = ref(false)
    const failed = ref(false)
    let version = 0
    let requestedId = ''
    function conceal() {
      summary.value = undefined
      turns.value = []
      more.value = false
    }
    function clear() {
      ++version
      requestedId = ''
      conceal()
      loading.value = failed.value = false
    }
    async function load(target: Conversation | string, earlier = false): Promise<Job | undefined> {
      const item = typeof target === 'string' ? undefined : target
      const id = typeof target === 'string' ? target : target.id
      if (deleted.has(id) || (item && inactive(item))) {
        if (item && expired(item)) discard(id, false, item.revision)
        report('notFound')
        return
      }
      const before = earlier ? turns.value[0]?.conversation_turn : undefined
      if (earlier && (!before || !more.value || loading.value)) return
      if (summary.value?.id !== id) clear()
      requestedId = id
      if (item) summary.value = item
      const token = ++version
      loading.value = true
      failed.value = false
      try {
        const page = await api.conversation(id, before)
        if (closed || version !== token || deleted.has(id)) return
        const minimum = Math.max(item?.revision ?? 0, items.value.find(row => row.id === id)?.revision ?? 0)
        if (page.conversation.id !== id || page.conversation.revision < minimum ||
          !page.items.length || page.items.some(job =>
          job.conversation_id !== id || !job.conversation_turn || job.status !== 'succeeded' || job.billing_status !== 'settled')) {
          throw new Error('Invalid conversation page')
        }
        if (inactive(page.conversation)) {
          discard(id, false, page.conversation.revision)
          return
        }
        if (earlier && page.conversation.revision !== item?.revision) return load(page.conversation)
        summary.value = page.conversation
        turns.value = earlier ? [...page.items, ...turns.value] : page.items
        more.value = page.has_more && (turns.value[0]?.conversation_turn ?? 0) > 1
        updateSummary(page.conversation)
        return turns.value[turns.value.length - 1]
      } catch (err) {
        if (closed || version !== token) return
        if (failure(err) === 'notFound') discard(id)
        else failed.value = !earlier
        report(failure(err))
      } finally {
        if (version === token) loading.value = false
      }
    }
    function reload(earlier = false) {
      if (summary.value || requestedId) return load(summary.value ?? requestedId, earlier)
    }
    return reactive({ summary, turns, loading, more, failed, load, clear, conceal, reload })
  }
  const editor = makeThread()
  const history = makeThread()
  const threads = [editor, history]
  const retiring = computed(() => {
    const limit = lib.storage?.max_conversations ?? 10
    if (editor.summary || limit <= 0 || items.value.length < limit) return
    return items.value[items.value.length - 1]
  })

  function discard(id: string, deliberate = false, through?: number) {
    const revision = Math.max(items.value.find(item => item.id === id)?.revision ?? 0,
      ...threads.map(thread => thread.summary?.id === id ? thread.summary.revision : 0))
    if (deliberate) deleted.add(id)
    else {
      if (through != null && revision > through) return
      expiredRevisions.set(id, Math.max(expiredRevisions.get(id) ?? 0, revision, through ?? 0))
    }
    items.value = items.value.filter(item => item.id !== id)
    if (action.value?.item.id === id) action.value = undefined
    for (const thread of threads) {
      if (thread.summary?.id === id) {
        // An in-flight read may already carry the next settled revision. Hide
        // expired content now and validate its replacement when it arrives.
        if (!deliberate && thread.loading) thread.conceal()
        else thread.clear()
        if (!deliberate) report('notFound')
      }
    }
    for (const job of lib.tracked.values()) {
      if (job.conversation_id !== id || isActive(job) || job.billing_status === 'pending') continue
      if (!deliberate && revision && (job.conversation_turn ?? 0) > revision) continue
      lib.forgetJob(job.id, deliberate)
    }
  }

  function updateSummary(next: Conversation) {
    if (closed || inactive(next)) return
    const index = items.value.findIndex(row => row.id === next.id)
    if (index === -1) items.value.unshift(next)
    else if (items.value[index].revision <= next.revision) items.value[index] = next
    for (const thread of threads) {
      const previous = thread.summary
      if (previous?.id !== next.id) continue
      if (previous.revision === next.revision) thread.summary = next
      else if (previous.revision < next.revision && !thread.loading) void thread.load(next)
    }
  }
  async function refresh() {
    const token = ++request
    const previous = items.value.slice()
    loading.value = true
    try {
      const response = await api.conversations()
      if (closed || request !== token) return
      failed.value = false
      const rows = (response.items ?? []).filter(row => !inactive(row))
      for (const old of previous) {
        if (!rows.some(row => row.id === old.id)) discard(old.id, false, old.revision)
      }
      // A newly accepted turn may load before this older list request returns.
      const newer = items.value.filter(row => !rows.some(next => next.id === row.id && next.revision >= row.revision))
      items.value = [...newer, ...rows.filter(row => !newer.some(item => item.id === row.id))]
      items.value.forEach(updateSummary)
    } catch {
      if (!closed && request === token) failed.value = true
    } finally {
      if (request === token) loading.value = false
    }
  }
  function handleError(item: Conversation, err: unknown) {
    if (closed) return
    const reason = failure(err)
    if (reason === 'notFound') discard(item.id)
    report(reason)
  }
  async function saveFile(item: Conversation) {
    if (exporting.value || closed) return
    exporting.value = item.id
    try {
      const blob = await api.exportConversation(item.id)
      if (!closed && !inactive(item)) download(blob, 'conversation-' + item.id + '.txt')
    } catch (err) {
      handleError(item, err)
    } finally {
      exporting.value = ''
    }
  }
  function begin(type: Action['type'], item: Conversation) {
    if (busy.value || (type === 'rename' && recordsOnly)) return
    title.value = item.title
    action.value = { type, item }
  }
  const validTitle = computed(() => !!title.value.trim() && !title.value.includes('\0') && lengthOf(title.value.trim()) <= 80)
  async function change(item: Conversation, patch?: { title: string } | { favorite: boolean }) {
    if (closed || busy.value || (patch && recordsOnly)) return
    busy.value = true
    try {
      if (patch) {
        const updated = await api.updateConversation(item.id, patch)
        if (updated.id !== item.id) throw new Error('Unexpected conversation')
        updateSummary(updated)
      } else {
        await api.remove('conversations', item.id)
        if (closed) return
        discard(item.id, true)
        lib.refreshRetention()
      }
      action.value = undefined
    } catch (err) {
      action.value = undefined
      handleError(item, err)
    } finally {
      busy.value = false
    }
  }
  function confirm() {
    const current = action.value
    if (!current || (current.type === 'rename' && !validTitle.value)) return
    return change(current.item, current.type === 'rename' ? { title: title.value.trim() } : undefined)
  }
  function favorite(item: Conversation) {
    return change(item, { favorite: !item.favorite })
  }

  function prune(ids?: string[]) {
    for (const item of items.value) {
      if (expired(item) || (ids && !ids.includes(item.id))) discard(item.id, false, item.revision)
    }
    for (const thread of threads) {
      if (thread.summary && expired(thread.summary)) discard(thread.summary.id, false, thread.summary.revision)
    }
  }
  watch(() => lib.retainedConversations, ids => {
    if (!ids) return
    prune(ids)
    void refresh()
  })
  let interval = 0
  onMounted(() => {
    interval = window.setInterval(() => prune(), 4000)
  })
  onUnmounted(() => {
    closed = true
    window.clearInterval(interval)
  })
  return reactive({
    items, loading, failed, editor, history, retiring, refresh, discard, saveFile, exporting,
    action, title, validTitle, begin, confirm, favorite, busy
  })
}
