import { onMounted, onUnmounted, reactive, ref } from 'vue'
import type { Asset, Draft, DraftKind, Input, Job, Kind, Media, Storage, WorkbenchAPI } from '@/api/workbench'
import { failure, isActive, pageSize, validateFile } from './creation'

type Deletion = { type: 'assets' | 'jobs' | 'drafts'; id: string; name: string }

export function useCollection(api: WorkbenchAPI, report: (message: string) => void, settled: () => void, detach: (id: string) => void) {
  const jobs = ref<Job[]>([])
  const jobPage = reactive({ page: 1, total: 0, kind: undefined as Kind | undefined, favorite: false, busy: false })
  const files = ref<Asset[]>([])
  const filePage = reactive({ page: 1, total: 0, kind: undefined as Media | undefined, busy: false })
  const storage = ref<Storage>()
  const retainedConversations = ref<string[]>()
  const drafts = reactive<Partial<Record<DraftKind, Draft>>>({})
  const known = reactive<Record<string, Asset>>(Object.create(null))
  const tracked = reactive(new Map<string, Job>())
  const retiredJobs = new Set<string>()
  const retiredFiles = reactive(new Set<string>())
  const updating = reactive(new Set<string>())
  const retrievalFailures = reactive(new Set<string>())
  const deleting = ref<Deletion>()
  const pending = ref(false)
  const uploading = ref(false)
  const saving = ref(false)
  const loadedDrafts = ref(false)
  let fileRequest = 0
  let historyRequest = 0
  let draftRequest = 0
  let closed = false

  const cached = () => new Map([...jobs.value, ...tracked.values()].map(job => [job.id, job]))
  const expired = (item: Job | Asset) => Date.parse(item.expires_at) <= Date.now()
  // A text job can finish before its billing confirmation arrives. It is
  // still being polled and may not have entered the retained set yet.
  const completed = (job: Job) => job.status === 'succeeded' && (job.kind !== 'text' || job.billing_status === 'settled')
  function setStorage(next?: Storage) {
    if (!next) return
    // Legacy catalog and asset responses only describe upload retention.
    // Keep the current generation policy if they arrive after a new jobs page.
    const policy = storage.value
    if (policy?.max_generations != null && next.max_generations == null) {
      storage.value = { ...policy, used_bytes: next.used_bytes, limit_bytes: next.limit_bytes }
    } else storage.value = next
  }
  function forgetFile(id: string) {
    if (retiredFiles.has(id)) return
    retiredFiles.add(id)
    delete known[id]
    if (files.value.some(file => file.id === id)) {
      files.value = files.value.filter(file => file.id !== id)
      filePage.total = Math.max(0, filePage.total - 1)
    }
    for (const job of cached().values()) {
      if (job.assets?.some(a => a.id === id)) job.assets = job.assets.filter(a => a.id !== id)
    }
    detach(id)
  }

  function forgetJob(id: string, permanent = true) {
    const job = tracked.get(id) ?? jobs.value.find(item => item.id === id)
    if (permanent) retiredJobs.add(id)
    tracked.delete(id)
    retrievalFailures.delete(id)
    if (jobs.value.some(item => item.id === id)) {
      jobs.value = jobs.value.filter(item => item.id !== id)
      jobPage.total = Math.max(0, jobPage.total - 1)
    }
    for (const file of job?.assets ?? []) forgetFile(file.id)
  }

  function expireCached(retained?: string[], conversations?: string[]) {
    const keep = retained ? new Set(retained) : undefined
    let removed = false
    for (const job of cached().values()) {
      const removedByPolicy = job.conversation_id
        ? conversations && !conversations.includes(job.conversation_id)
        : keep && (job.kind !== 'text' || !conversations) && !keep.has(job.id)
      if (expired(job) || (completed(job) && removedByPolicy)) {
        // A settled turn can become readable again under a newer conversation
        // expiry. In-flight jobs use their own deadline, never the old header.
        forgetJob(job.id, !job.conversation_id || !completed(job))
        removed = true
      }
    }
    for (const file of Object.values(known)) {
      if (expired(file)) {
        forgetFile(file.id)
        removed = true
      }
    }
    if (removed) report('notFound')
  }

  function remember(job: Job) {
    if (retiredJobs.has(job.id)) return
    if (job.assets?.length) job.assets = job.assets.filter(file => !retiredFiles.has(file.id))
    for (const file of job.assets ?? []) known[file.id] = file
    if (tracked.has(job.id) || isActive(job) || job.billing_status === 'pending' ||
      (completed(job) && storage.value?.max_generations != null)) tracked.set(job.id, job)
    const index = jobs.value.findIndex(j => j.id === job.id)
    if (index !== -1) jobs.value[index] = job
  }

  async function history(page = 1, kind?: Kind, favorite = false, background = false) {
    const request = ++historyRequest
    Object.assign(jobPage, { page, kind, favorite, busy: !background })
    try {
      const result = await api.jobs({ view: 'history', page, page_size: pageSize, kind, favorite: favorite || undefined })
      if (closed || request !== historyRequest) return
      setStorage(result.storage)
      // The retained IDs are global, even on a filtered or paged request.
      // The absence of a row in this page alone never invalidates a job.
      retainedConversations.value = result.retained_conversation_ids
      expireCached(result.retained_generation_ids, result.retained_conversation_ids)
      const items = result.items ?? []
      jobs.value = items.filter(job => !retiredJobs.has(job.id))
      jobPage.total = Math.max(0, result.total - (items.length - jobs.value.length))
      jobs.value.forEach(remember)
      expireCached(result.retained_generation_ids, result.retained_conversation_ids)
      if (page > 1 && !jobs.value.length && jobPage.total <= (page - 1) * pageSize) {
        await history(Math.max(1, Math.ceil(jobPage.total / pageSize)), kind, favorite, background)
      }
    } catch (err) {
      if (!background && request === historyRequest) {
        jobs.value = []
        report(failure(err))
      }
    } finally {
      if (request === historyRequest) jobPage.busy = false
    }
  }

  function prepend(job: Job) {
    ++historyRequest
    const reset = jobPage.kind || jobPage.favorite || jobPage.page !== 1
    Object.assign(jobPage, { page: 1, kind: undefined, favorite: false, busy: false })
    jobs.value = [job, ...(reset ? [] : jobs.value.filter(j => j.id !== job.id))].slice(0, pageSize)
    jobPage.total = reset ? 1 : jobPage.total + 1
    track(job)
  }

  function track(job: Job) {
    if (retiredJobs.has(job.id)) return
    tracked.set(job.id, job)
    remember(job)
    if (completed(job)) refreshRetention()
  }

  function refreshRetention() {
    if (closed || !storage.value?.max_generations) return
    void history(jobPage.page, jobPage.kind, jobPage.favorite, true)
    if (fileRequest) void listFiles(filePage.page, filePage.kind, true)
  }

  async function listFiles(page = 1, kind?: Media, background = false) {
    const request = ++fileRequest
    Object.assign(filePage, { page, kind, busy: !background })
    if (!background) files.value = []
    try {
      const result = await api.assets({ page, kind, page_size: pageSize })
      if (closed || request !== fileRequest) return
      setStorage(result.storage)
      const items = result.items ?? []
      files.value = items.filter(file => !retiredFiles.has(file.id))
      filePage.total = Math.max(0, result.total - (items.length - files.value.length))
      files.value.forEach(file => { known[file.id] = file })
      expireCached()
      if (page > 1 && !files.value.length && filePage.total <= (page - 1) * pageSize) {
        await listFiles(Math.max(1, Math.ceil(filePage.total / pageSize)), kind, background)
      }
    } catch (err) {
      if (!background && request === fileRequest) report(failure(err))
    } finally {
      if (request === fileRequest) filePage.busy = false
    }
  }

  async function upload(file: File, slot?: Input) {
    if (uploading.value) return
    if (!validateFile(file, slot?.kind)) return report('invalidFile')
    if (storage.value && file.size + storage.value.used_bytes > storage.value.limit_bytes) return report('storageFull')
    uploading.value = true
    try {
      const uploaded = await api.upload(file)
      known[uploaded.id] = uploaded
      void listFiles(1, slot?.kind ?? filePage.kind)
      return uploaded
    } catch (err) {
      report(failure(err))
    } finally {
      uploading.value = false
    }
  }

  async function loadDrafts() {
    const request = ++draftRequest
    try {
      const result = await api.drafts()
      if (request !== draftRequest) return
      Object.keys(drafts).forEach(key => { delete drafts[key as DraftKind] })
      for (const draft of result.items ?? []) drafts[draft.kind] = draft
      loadedDrafts.value = true
    } catch (err) {
      report(failure(err))
    }
  }

  async function save(kind: DraftKind, data: object) {
    if (saving.value || !loadedDrafts.value) return false
    const json = JSON.stringify(data)
    if (new TextEncoder().encode(json).length > 256 * 1024) {
      report('draftSize')
      return false
    }
    ++draftRequest
    saving.value = true
    try {
      drafts[kind] = await api.save(kind, drafts[kind]?.revision ?? 0, JSON.parse(json))
      return true
    } catch (err) {
      report(failure(err))
      return false
    } finally {
      saving.value = false
    }
  }

  async function update(job: Job, action: 'cancel' | 'favorite' | 'refresh' | 'retrieve', quiet = false) {
    if (retiredJobs.has(job.id) || updating.has(job.id) || (action === 'retrieve' && job.can_recover !== true)) return
    updating.add(job.id)
    try {
      const actions = {
        cancel: () => api.cancel(job.id),
        favorite: () => api.favorite(job.id, !job.favorite),
        refresh: () => api.job(job.id),
        retrieve: () => api.retrieve(job.id)
      }
      const current = await actions[action]()
      if (closed || retiredJobs.has(job.id)) return
      if (current?.id !== job.id) {
        if (action === 'retrieve') retrievalFailures.add(job.id)
        else if (!quiet) report('failed')
        return
      }
      if (action === 'retrieve' || action === 'refresh') retrievalFailures.delete(job.id)
      if (action === 'retrieve' || tracked.has(job.id) || jobs.value.some(item => item.id === job.id)) remember(current)
      if (completed(current) && !completed(job)) refreshRetention()
      if (action === 'favorite' && jobPage.favorite && !current.favorite) await history(1, jobPage.kind, true)
      if (job.billing_status === 'pending' && current.billing_status !== 'pending' || isActive(job) && !isActive(current)) settled()
    } catch (err) {
      if (action === 'retrieve') {
        // A missing file does not imply that the billed job was deleted.
        retrievalFailures.add(job.id)
        return
      }
      const reason = failure(err)
      if (reason === 'notFound') forgetJob(job.id)
      if (!quiet || reason === 'notFound') report(reason)
    } finally {
      updating.delete(job.id)
    }
  }

  async function remove() {
    const target = deleting.value
    if (!target || pending.value) return
    pending.value = true
    try {
      await api.remove(target.type, target.id)
      deleting.value = undefined
      if (target.type === 'jobs') {
        forgetJob(target.id)
        await history(jobPage.page, jobPage.kind, jobPage.favorite)
      } else if (target.type === 'assets') {
        forgetFile(target.id)
        await listFiles(filePage.page, filePage.kind)
      } else {
        ++draftRequest
        delete drafts[target.id as DraftKind]
      }
      return target
    } catch (err) {
      deleting.value = undefined
      report(failure(err))
    } finally {
      pending.value = false
    }
  }

  // Poll existing IDs only. Never resubmit when a status request fails.
  let interval = 0
  let cursor = 0
  function poll() {
    expireCached()
    if (document.hidden || !navigator.onLine) return
    const items = Array.from(tracked.values()).filter(job => isActive(job) || job.billing_status === 'pending')
    for (let i = 0; i < Math.min(4, items.length); i++) {
      void update(items[cursor++ % items.length], 'refresh', true)
    }
  }
  function resume() {
    poll()
    if (!document.hidden && navigator.onLine) refreshRetention()
  }
  onMounted(() => {
    interval = window.setInterval(poll, 4000)
    window.addEventListener('online', resume)
    document.addEventListener('visibilitychange', resume)
  })
  onUnmounted(() => {
    closed = true
    window.clearInterval(interval)
    window.removeEventListener('online', resume)
    document.removeEventListener('visibilitychange', resume)
  })

  return reactive({
    jobs, jobPage, history, update, updating, retrievalFailures, prepend, tracked, files, filePage, listFiles, known, storage,
    retiredFiles, retiredJobs, forgetFile, forgetJob, track, refreshRetention, setStorage, retainedConversations,
    upload, uploading, save, saving, drafts, loadedDrafts, loadDrafts, deleting, pending, remove
  })
}
