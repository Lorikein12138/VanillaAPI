import { computed, reactive, ref } from 'vue'
import type { TicketApi, TicketCounts, TicketCreate, TicketDetail, TicketFilters, TicketStatus, TicketSummary, TicketUpdate, TicketVisibility } from '@/api/tickets'

function fallbackRequestId() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

export function useTicketWorkspace(api: TicketApi, admin: boolean) {
  const items = ref<TicketSummary[]>([])
  const detail = ref<TicketDetail | null>(null)
  // Preserve the read boundary from the fetched snapshot for its new-message badges.
  const newMessageAfterSequence = ref<number | null>(null)
  const counts = ref<Partial<TicketCounts>>({})
  const total = ref(0)
  const filters = reactive<TicketFilters>({ page: 1, page_size: 20, queue: 'all', sort: 'updated_at_desc' })
  const listLoading = ref(false)
  const detailLoading = ref(false)
  const loading = computed(() => listLoading.value || detailLoading.value)
  const busy = ref(false)
  const error = ref('')
  const enabled = ref(true)
  let listGeneration = 0
  let historyExpanded = false
  const pendingRequests = new Map<string, string>()

  function requestId(fingerprint: string) {
    const existing = pendingRequests.get(fingerprint)
    if (existing) return existing
    const id = crypto.randomUUID?.() ?? fallbackRequestId()
    pendingRequests.set(fingerprint, id)
    return id
  }

  function setError(err: unknown) {
    error.value = String((err as { message?: string })?.message || '')
  }

  async function loadList() {
    const generation = ++listGeneration
    listLoading.value = true
    error.value = ''
    try {
      const data = await api.list({ ...filters })
      if (generation !== listGeneration) return
      items.value = data.items
      total.value = data.total
      counts.value = data.counts
    } catch (err) {
      if (generation === listGeneration) setError(err)
    } finally {
      if (generation === listGeneration) listLoading.value = false
    }
  }

  async function open(id: number) {
    if (detailLoading.value || busy.value) return
    error.value = ''
    detailLoading.value = true
    try {
      const data = await api.get(id)
      if (detail.value?.id === id && historyExpanded) {
        await restoreLoadedHistory(data, detail.value.messages[0]?.sequence)
      } else {
        historyExpanded = false
      }
      detail.value = data
      const sequence = data.messages.at(-1)?.sequence || 0
      newMessageAfterSequence.value = data.unread && sequence > data.last_read_sequence ? data.last_read_sequence : null
      if (sequence > data.last_read_sequence) {
        await api.markRead(id, sequence)
        detail.value.last_read_sequence = sequence
        detail.value.unread = false
        window.dispatchEvent(new Event('ticket-read-changed'))
        const item = items.value.find(row => row.id === id)
        if (item) item.unread = false
      }
    } catch (err) {
      setError(err)
    } finally {
      detailLoading.value = false
    }
  }

  function closeDetail() {
    if (detailLoading.value || busy.value) return false
    detail.value = null
    historyExpanded = false
    newMessageAfterSequence.value = null
    return true
  }

  async function restoreLoadedHistory(data: TicketDetail, firstLoaded: number | undefined) {
    if (firstLoaded === undefined) return
    // Edit responses contain the newest page. Re-fetch the previously loaded
    // range so older edited messages use the server's body and edit timestamp.
    while (data.has_older_messages && data.messages[0]?.sequence > firstLoaded) {
      const before = data.messages[0].sequence
      const page = await api.get(data.id, before)
      const preceding = page.messages.filter(message => message.sequence < before)
      const retained = preceding.filter(message => message.sequence >= firstLoaded)
      data.messages = [...retained, ...data.messages]
      data.has_older_messages = page.has_older_messages || preceding.length > retained.length
      if (!retained.length) break
    }
  }

  async function mutate(operation: () => Promise<TicketDetail>, fingerprint?: string, preserveHistory = false) {
    if (busy.value || detailLoading.value) return false
    busy.value = true
    error.value = ''
    const previousID = detail.value?.id
    const firstLoaded = detail.value?.messages[0]?.sequence
    try {
      const data = await operation()
      const restoreHistory = previousID === data.id && (preserveHistory || historyExpanded)
      if (previousID !== data.id) historyExpanded = false
      if (preserveHistory) {
        if (data.unread && (data.messages.at(-1)?.sequence ?? 0) > data.last_read_sequence) {
          newMessageAfterSequence.value = Math.min(newMessageAfterSequence.value ?? data.last_read_sequence, data.last_read_sequence)
        }
      } else {
        newMessageAfterSequence.value = null
      }
      detail.value = data
      if (fingerprint) pendingRequests.delete(fingerprint)
      // The write is committed. A later read failure must not reopen the
      // editor or cause a second mutation with an obsolete version.
      if (restoreHistory) {
        try {
          await restoreLoadedHistory(detail.value, firstLoaded)
        } catch (err) {
          setError(err)
        }
      }
      return true
    } catch (err) {
      setError(err)
      return false
    } finally {
      busy.value = false
    }
  }

  function fileFingerprint(files: File[] = []) {
    return files.map(file => [file.name, file.size, file.lastModified, file.type])
  }

  async function create(payload: TicketCreate) {
    if (!admin && !enabled.value) return false
    const fingerprint = JSON.stringify(['create', payload.category_id, payload.priority, payload.subject, payload.body, payload.user_id, payload.references, fileFingerprint(payload.files)])
    return mutate(() => api.create({ ...payload, request_id: requestId(fingerprint) }), fingerprint)
  }

  async function reply(body: string, files: File[], visibility: TicketVisibility, status?: TicketStatus) {
    if (!detail.value || detail.value.status === 'closed' || (!admin && (!enabled.value || visibility === 'internal' || status)) || !body.trim()) return false
    const { id, version } = detail.value
    // The same reply must retain its request ID after an uncertain write and a detail refresh.
    const fingerprint = JSON.stringify(['reply', id, body, visibility, status, fileFingerprint(files)])
    return mutate(() => api.reply(id, { body, files, visibility, version, status, request_id: requestId(fingerprint) }), fingerprint)
  }

  async function update(change: Omit<TicketUpdate, 'version'>) {
    if (!detail.value) return false
    if (!admin && (!enabled.value || change.priority !== undefined || change.assignee_id !== undefined || change.category_id !== undefined ||
      (change.status !== 'closed' && !(change.status === 'pending' && ['closed', 'resolved'].includes(detail.value.status))))) return false
    const { id, version } = detail.value
    return mutate(() => api.update(id, { ...change, version }))
  }

  async function editSubject(text: string) {
    if (admin || !enabled.value || !detail.value || !text.trim()) return false
    const { id, version } = detail.value
    const fingerprint = JSON.stringify(['subject', id, text])
    return mutate(() => api.editSubject(id, { text, version, request_id: requestId(fingerprint) }), fingerprint, true)
  }

  async function editMessage(messageId: number, text: string) {
    if (admin || !enabled.value || !detail.value || !text.trim()) return false
    const { id, version, messages } = detail.value
    const message = messages.find(item => item.id === messageId)
    if (!message || message.author_role !== 'user' || !message.authored_by_viewer || message.visibility !== 'public') return false
    const fingerprint = JSON.stringify(['edit', id, messageId, text])
    return mutate(() => api.editMessage(id, messageId, { text, version, request_id: requestId(fingerprint) }), fingerprint, true)
  }

  async function loadOlder() {
    if (!detail.value?.has_older_messages || detailLoading.value || busy.value) return
    error.value = ''
    detailLoading.value = true
    try {
      const data = await api.get(detail.value.id, detail.value.messages[0]?.sequence)
      if (data.messages.length) historyExpanded = true
      detail.value.messages = [...data.messages, ...detail.value.messages]
      detail.value.has_older_messages = data.has_older_messages
    } catch (err) {
      setError(err)
    } finally {
      detailLoading.value = false
    }
  }

  return { items, detail, newMessageAfterSequence, counts, total, filters, loading, busy, error, enabled, loadList, open, closeDetail, create, reply, update, editSubject, editMessage, loadOlder }
}
