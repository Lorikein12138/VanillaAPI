import { computed, inject, nextTick, onMounted, onUnmounted, reactive, ref, shallowRef, watch, type InjectionKey } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { kinds, settledText, workbenchAPI, type Asset, type Conversation, type Create, type DraftKind, type Input, type Job, type Kind, type Option, type Quote } from '@/api/workbench'
import { failure, isActive, newInput, validateInput, type Step } from './creation'
import { useCollection } from './useCollection'
import { useConversations } from './useConversations'
import { acknowledged, inputDigest, submissionJournal } from './submissions'
import { videoSpecs } from './videoSpecs'
import { plazaPlatformKey } from '@/components/modelPlaza/plazaPlatform'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import { customDisplayPlatform } from '@/utils/groupDisplayPlatforms'

const modelNames = new Intl.Collator('en', { numeric: true, sensitivity: 'base' })

function catalogPlatforms(options: Option[], kind: Kind) {
  const groups = new Map<number, Option[]>()
  for (const opt of options) {
    const group = groups.get(opt.group_id)
    if (group) group.push(opt)
    else groups.set(opt.group_id, [opt])
  }
  type Group = { id: number; name: string; models: Option[] }
  const platforms = new Map<string, { key: string; label: string; groups: Group[] }>()
  // Keep the plaza's platform order, then the catalog's configured group order.
  for (const { value, label } of GROUP_PLATFORM_OPTIONS) platforms.set(value, { key: value, label, groups: [] })
  const custom = new Map<string, { key: string; label: string; groups: Group[] }>()
  for (const [id, all] of groups) {
    const models = all.filter(opt => opt.kind === kind).sort((a, b) => modelNames.compare(a.model, b.model))
    if (!models.length) continue
    const first = all[0]
    const key = plazaPlatformKey({
      platform: first.group_platform || first.platform,
      display_category: first.display_category,
      models: first.group_model_platforms?.map(platform => ({ platform })) ?? all
    })
    let platform = platforms.get(key) ?? custom.get(key)
    if (!platform) {
      platform = { key, label: customDisplayPlatform(first.display_category)?.label || key, groups: [] }
      custom.set(key, platform)
    }
    platform.groups.push({ id, name: first.group_name, models })
  }
  return [...platforms.values()].filter(p => p.groups.length)
    .concat([...custom.values()].sort((a, b) => a.label.localeCompare(b.label)))
}

export type Panel = 'create' | 'tools' | 'canvas' | 'history' | 'files' | 'drafts'
type Intent = {
  input: Create; option: Option; offer: Quote; key: string; digest: string
  reuse: boolean; separate: boolean
}
type Prepared = {
  kind: Kind
  input: Create
  after?: (job: Job) => void
  origin?: 'tools' | 'canvas'
  fixed?: boolean
  conversation?: Conversation
  fieldsChanged?: boolean
}

function restoreChangedFields(saved: Partial<Create>, next: Create) {
  return Object.entries(saved.parameters ?? {}).some(([key, value]) => next.parameters[key] !== value) ||
    (saved.assets?.length ?? 0) !== next.assets.length
}

export function createWorkbench(recordsOnly: boolean, disable: () => void) {
  const { t, te } = useI18n()
  function describe(key: string, value: string | number) {
    if (key === 'output_format') return String(value).toUpperCase()
    if (['language', 'quality', 'complexity', 'background', 'moderation', 'input_fidelity'].includes(key)) {
      const label = 'workbench.' + (['complexity', 'input_fidelity'].includes(key) ? 'quality' : key) + '.' + value
      if (te(label)) return t(label)
    }
    return String(value)
  }
  const auth = useAuthStore()
  const app = useAppStore()
  const signal = auth.sessionSignal()
  const api = workbenchAPI(signal)
  const journal = submissionJournal(auth.user!.id)
  let quotingReceipts: Map<string, string> | undefined
  const unresolved = ref(journal.read().size)
  const recovering = ref(false)
  const limitedStorage = ref(journal.volatile())
  const error = ref('')
  const notice = ref('')
  const balance = ref<number>()
  const options = shallowRef<Option[]>([])
  const loading = ref(!recordsOnly)
  const panel = ref<Panel>(recordsOnly ? 'history' : 'create')
  const kind = ref<Kind>('text')
  const forms = reactive<Record<Kind, Create>>({ text: newInput(), image: newInput(), audio: newInput(), video: newInput() })
  const input = computed(() => forms[kind.value])
  const platformIcons = shallowRef<Record<string, string>>({})
  const platforms = computed(() => catalogPlatforms(options.value, kind.value))
  const choices = computed(() => platforms.value.flatMap(p => p.groups.flatMap(g => g.models)))
  const option = computed(() => choices.value.find(opt => opt.id === input.value.option_id))
  const groupModels = computed(() => choices.value.filter(opt => opt.group_id === option.value?.group_id))
  const insufficientLimit = ref<number>()
  const chosenSlot = ref<Input>()
  const intent = ref<Intent>()
  const quoting = ref(false)
  const sending = ref(false)
  const uncertain = ref(false)
  const now = ref(Date.now())
  const expires = computed(() => Date.parse(intent.value?.offer.expires_at ?? ''))
  const expired = computed(() => !(expires.value > now.value))
  const currentJobId = ref('')
  const replacement = ref<Prepared>()
  const onCreated = shallowRef<Prepared['after']>()
  const origin = ref<Prepared['origin']>()
  const fixed = ref(false)
  let closed = false
  let catalogRequest = 0
  let change = 0

  function report(code: string) {
    if (closed) return
    error.value = code
    notice.value = ''
    if (code === 'disabled') disable()
  }
  const collection = useCollection(api, report, refreshBalance, id => {
    for (const form of Object.values(forms)) {
      if (form.assets.some(asset => asset.id === id)) form.assets = form.assets.filter(asset => asset.id !== id)
    }
  })
  const conversations = useConversations(api, collection, report, recordsOnly)
  const thread = conversations.editor
  const currentJob = computed(() => collection.tracked.get(currentJobId.value))
  const detached = ref(false)
  const issue = computed(() => {
    if (kind.value === 'text') {
      if (thread.failed) return 'loadConversation'
      if (thread.loading || detached.value) return 'empty'
      if (thread.summary?.active_job_id || (currentJob.value && !origin.value &&
        (isActive(currentJob.value) || currentJob.value.billing_status === 'pending'))) return 'conversationBusy'
      if (thread.summary && !option.value) return 'conversationModel'
    }
    return validateInput(input.value, option.value, collection.known)
  })
  const locked = computed(() => sending.value || quoting.value || uncertain.value || collection.uploading)

  function refreshBalance() {
    if (closed || signal.aborted) return
    void auth.refreshUser().then(() => {
      if (!closed && typeof auth.user?.balance === 'number') balance.value = auth.user.balance
    }).catch(() => {})
  }

  function navigate(next: Panel) {
    if (panel.value !== next) ++change
    if (next !== 'history') conversations.history.clear()
    error.value = ''
    notice.value = ''
    panel.value = next
    if (next === 'history') void collection.history()
    if (next === 'files') void collection.listFiles()
    if (next === 'drafts') void collection.loadDrafts()
  }

  async function refreshCatalog() {
    if (recordsOnly || closed) return
    const request = ++catalogRequest
    loading.value = true
    error.value = ''
    notice.value = ''
    try {
      const result = await api.catalog()
      if (closed || request !== catalogRequest) return
      balance.value = result.balance
      platformIcons.value = result.display_platform_icons ?? {}
      collection.setStorage(result.storage)
      options.value = (result.options ?? []).map(opt => ({ ...opt, fields: opt.fields ?? [], inputs: opt.inputs ?? [] }))
        .filter(opt => videoSpecs(opt)?.length !== 0)
      for (const type of kinds) {
        const previous = forms[type]
        const match = options.value.find(item => item.kind === type && item.id === previous.option_id)
        const initial = catalogPlatforms(options.value, type)[0]?.groups[0]?.models[0]
        if (!match && (previous.option_id || previous.prompt || previous.assets.length || type === 'text' && thread.summary)) {
          // Keep the user's text. A replacement model must be chosen explicitly.
          if (kind.value === type && (previous.option_id || initial)) report('unavailable')
          continue
        }
        const next = newInput(match ?? initial, previous)
        if (kind.value === type && match && (
          previous.assets.length !== next.assets.length ||
          Object.keys(next.parameters).length !== Object.keys(previous.parameters).length ||
          Object.entries(next.parameters).some(([key, value]) => previous.parameters[key] !== value)
        )) notice.value = 'updatedFields'
        forms[type] = next
      }
      if (!input.value.option_id && !input.value.prompt && !input.value.assets.length &&
        !thread.summary && options.value[0]) kind.value = options.value[0].kind
    } catch (err) {
      if (request === catalogRequest) {
        options.value = []
        report(failure(err))
      }
    } finally {
      if (request === catalogRequest) loading.value = false
    }
  }

  function switchKind(type: Kind) {
    if (locked.value) return
    if (kind.value !== type) {
      kind.value = type
      currentJobId.value = ''
      onCreated.value = undefined
      origin.value = undefined
    }
    navigate('create')
  }

  function select(id: string) {
    if (locked.value || input.value.option_id === id) return
    if (onCreated.value && fixed.value) return report('bound')
    const next = choices.value.find(item => item.id === id)
    if (!next) return
    const previous = input.value
    forms[kind.value] = newInput(next, { ...previous, parameters: {} })
    if (previous.assets.length !== input.value.assets.length) notice.value = 'removedAssets'
    else notice.value = 'resetFields'
    error.value = ''
  }

  function selectGroup(id: number) {
    const candidates = choices.value.filter(item => item.group_id === id)
    const selected = candidates.find(item => item.model === option.value?.model && item.operation === option.value.operation)
      ?? candidates[0]
    if (selected) select(selected.id)
  }

  function prepare(item: Prepared) {
    if (recordsOnly || locked.value) return
    const previous = forms[item.kind]
    if ((previous.prompt.trim() || previous.assets.length) &&
      JSON.stringify(previous) !== JSON.stringify(item.input)) {
      replacement.value = item
      return
    }
    replace(item)
  }

  function replace(item: Prepared) {
    replacement.value = undefined
    switchKind(item.kind)
    forms[item.kind] = item.input
    if (item.kind === 'text') {
      thread.clear()
      detached.value = false
      if (item.conversation) void loadConversation(item.conversation)
    }
    onCreated.value = item.after
    origin.value = item.origin
    fixed.value = !!item.fixed
    currentJobId.value = ''
    if (item.fieldsChanged) notice.value = 'updatedFields'
    void nextTick(() => document.getElementById('studio-prompt')?.focus())
  }

  function stage(step: Step, after?: Prepared['after']) {
    const target = options.value.find(item => item.kind === step.kind &&
      (!step.optionId || step.optionId === item.id) &&
      step.attachments?.every(a => item.inputs.some(slot => slot.role === a.role)) !== false)
    if (!target) return report('unavailable')
    const from = panel.value
    prepare({
      kind: step.kind,
      input: newInput(target, { prompt: step.prompt, assets: step.attachments }),
      after,
      fixed: !!step.optionId,
      origin: after && (from === 'tools' || from === 'canvas') ? from : undefined
    })
  }

  function restore(type: Kind, data: Partial<Create>, draft = false) {
    const target = options.value.find(item => item.kind === type && item.id === data.option_id)
    // An offline model must not make its draft inaccessible. Carry only the
    // editable prompt until the user explicitly selects a usable option.
    if (!target) {
      if (!draft || typeof data.prompt !== 'string') return report('unavailable')
      return prepare({ kind: type, input: newInput(undefined, { prompt: data.prompt }) })
    }
    const next = newInput(target, data)
    prepare({ kind: type, input: next, fieldsChanged: restoreChangedFields(data, next) })
  }

  function openConversation(item: Conversation) {
    if (recordsOnly) return
    prepare({ kind: 'text', input: newInput(), conversation: item })
  }

  async function loadConversation(item: Conversation) {
    const last = await thread.load(item)
    if (!last || closed || thread.summary?.id !== item.id) return
    const selected = options.value.find(opt => opt.kind === 'text' && opt.id === last.input.option_id)
    const next = newInput(selected, { parameters: last.input.parameters, prompt: forms.text.prompt })
    forms.text = next
    if (selected && kind.value === 'text' && restoreChangedFields(last.input, next)) notice.value = 'updatedFields'
  }

  // Only bind at quote time. Restoring drafts and staging a new tool or
  // canvas prompt never carries a hidden thread or prior message contents.
  async function conversationError(reason: string, id?: string) {
    if (reason === 'notFound' && id) conversations.discard(id)
    if (reason === 'conversationChanged' || (reason === 'inUse' && id)) {
      await conversations.refresh()
      if (id && thread.summary?.id === id && !thread.loading) await thread.reload()
    }
  }

  watch(() => [thread.summary?.id, thread.summary?.revision, thread.summary?.active_job_id] as const, (next, previous) => {
    if (previous[0] && !next[0] && forms.text.prompt.trim()) detached.value = true
    if (next[0] && !previous[0]) {
      detached.value = false
      if (error.value === 'notFound') error.value = ''
    }
    if (next.every((v, i) => v === previous[i]) || kind.value !== 'text') return
    ++change
    if (!sending.value && !uncertain.value) intent.value = undefined
  }, { flush: 'sync' })

  watch(() => thread.summary?.active_job_id, async id => {
    if (!id || collection.tracked.has(id) || recordsOnly) return
    try {
      const active = await api.job(id)
      if (closed || active.id !== id || collection.tracked.has(id)) return
      // Expiry or switching threads can detach the header before the first
      // status arrives. Track the independent job without changing the editor.
      if (isActive(active) || active.billing_status === 'pending') collection.track(active)
      else void conversations.refresh()
    } catch (err) {
      if (thread.summary?.active_job_id === id) report(failure(err))
    }
  })
  watch(() => collection.tracked.get(thread.summary?.active_job_id ?? ''), next => {
    if (next && !isActive(next) && next.billing_status !== 'pending') void conversations.refresh()
  })
  watch(currentJob, async job => {
    if (!job?.conversation_id || job.kind !== 'text' || !settledText(job) || recordsOnly || origin.value) return
    const id = job.conversation_id
    // The receipt is authoritative even if the summary list has not arrived.
    // Keep tool results in the shared cache, but release ordinary chat turns
    // once the active page owns them instead of caching the entire history.
    const latest = await thread.load(id)
    if (latest && !closed && thread.summary?.id === id && currentJobId.value === job.id) {
      currentJobId.value = ''
      collection.tracked.delete(job.id)
    }
  })

  function continueJob(job: Job) {
    const row = conversations.items.find(item => item.id === job.conversation_id)
    if (row) openConversation(row)
    else report('notFound')
  }

  function clear() {
    prepare({ kind: kind.value, input: newInput(option.value ?? choices.value[0]) })
  }

  function keepChatInput() {
    if (detached.value && kind.value === 'text' && !locked.value) replace({ kind: 'text', input: forms.text })
  }

  function attach(asset: Asset, slot: Input) {
    if (!option.value?.inputs.some(s => s.role === slot.role && s.kind === slot.kind)) return
    const entries = input.value.assets
    if (entries.length >= 4 || entries.filter(a => a.role === slot.role).length >= slot.max_count ||
      entries.some(a => a.id === asset.id) || slot.kind !== asset.kind) return report('invalidField')
    collection.known[asset.id] = asset
    entries.push({ id: asset.id, role: slot.role })
    chosenSlot.value = undefined
    error.value = ''
  }

  async function save(kind: DraftKind, data: object) {
    if (recordsOnly || closed) return false
    error.value = ''
    const ok = await collection.save(kind, data)
    if (!closed && ok) app.showSuccess(t('workbench.saved'))
    return ok
  }

  async function quote() {
    const selected = option.value
    if (!selected || recordsOnly || locked.value || intent.value || issue.value || closed || conversations.exporting) return
    const retiring = conversations.retiring
    insufficientLimit.value = undefined
    const payload = newInput(selected, { ...input.value, prompt: input.value.prompt.trim() })
    if (selected.kind === 'text' && thread.summary) {
      if (Date.parse(thread.summary.expires_at) <= Date.now()) return conversations.discard(thread.summary.id)
      payload.conversation_id = thread.summary.id
      payload.conversation_revision = thread.summary.revision
    }
    const revision = change
    quoting.value = true
    quotingReceipts = journal.read()
    error.value = ''
    notice.value = ''
    try {
      const [offer, digest] = await Promise.all([api.quote(payload), inputDigest(payload)])
      if (closed || signal.aborted || revision !== change || conversations.exporting || issue.value) return
      now.value = Date.now()
      balance.value = offer.balance
      if (!(Date.parse(offer.expires_at) > now.value)) return report('quoteChanged')
      if (!offer.affordable) {
        insufficientLimit.value = offer.reservation_cost ?? offer.estimated_cost
        return report('insufficient')
      }
      const replaced = offer.retiring_conversation
      if (replaced && (retiring?.id !== replaced.id || retiring.revision !== replaced.revision || retiring.title !== replaced.title)) {
        await conversations.refresh()
        return report('retiringChanged')
      }
      const previous = journal.match(digest) ?? journal.match(digest, quotingReceipts)
      intent.value = { offer, option: selected, input: payload, key: previous ?? crypto.randomUUID(),
        digest, reuse: !!previous, separate: false }
      if (!previous) await confirm()
    } catch (err) {
      const reason = failure(err)
      if (reason === 'unavailable') await refreshCatalog()
      await conversationError(reason, payload.conversation_id)
      report(reason)
    } finally {
      quotingReceipts = undefined
      quoting.value = false
    }
  }

  function separate() {
    if (!intent.value?.reuse || sending.value || uncertain.value) return
    intent.value.key = crypto.randomUUID()
    intent.value.reuse = false
    intent.value.separate = true
  }

  function accepted(pending: Intent, job: Job) {
    uncertain.value = false
    intent.value = undefined
    currentJobId.value = job.id
    collection.prepend(job)
    forms[kind.value] = newInput(option.value, { parameters: pending.input.parameters })
    const callback = onCreated.value
    onCreated.value = undefined
    if (pending.offer.context_truncated) notice.value = 'contextTrimmed'
    else if (pending.offer.context_compressed) notice.value = 'contextCompressed'
    callback?.(job)
    refreshBalance()
  }

  function release(key: string) {
    journal.forget(key)
    unresolved.value = journal.read().size
  }

  // A missing record can mean the original request is still in flight.
  // An explicit expiry confirms that the server recognized the original key.
  async function recover() {
    if (recovering.value || sending.value || closed || signal.aborted) return
    recovering.value = true
    try {
      for (const key of journal.read().keys()) {
        if (closed || signal.aborted || sending.value) return
        try {
          const receipt = await api.submission(key)
          if (closed || signal.aborted || sending.value) continue
          const { job } = receipt
          if (job === null && receipt.expired === true) {
            if (intent.value?.key === key) {
              uncertain.value = false
              intent.value = undefined
            }
            quotingReceipts?.delete(key)
            release(key)
            report('notFound')
            continue
          }
          if (!acknowledged(job)) continue
          if (uncertain.value && intent.value?.key === key) accepted(intent.value, job)
          else {
            collection.track(job)
            const legacyReply = !job.conversation_id && !!settledText(job)
            const editing = thread.summary || thread.loading || (!legacyReply && forms.text.prompt.trim()) || origin.value || intent.value
            if (!currentJobId.value && kind.value === job.kind && !(job.kind === 'text' && editing)) currentJobId.value = job.id
          }
          release(key)
          notice.value = 'recovered'
        } catch { /* Leave the receipt for a later lookup or same-key retry. */ }
      }
    } finally {
      unresolved.value = journal.read().size
      recovering.value = false
    }
  }

  function syncReceipts(event: StorageEvent) {
    if (!event.key?.startsWith(journal.prefix)) return
    unresolved.value = journal.read().size
    const receipt = journal.parse(event.key, event.newValue)
    if (receipt) quotingReceipts?.set(receipt.key, receipt.digest)
    const active = intent.value
    if (receipt && active && !active.reuse && !active.separate && !sending.value && !uncertain.value &&
      (receipt.digest === active.digest || receipt.digest === 'unknown' || active.digest === 'unknown')) {
      active.key = receipt.key
      active.reuse = true
    }
    if (!event.newValue && panel.value === 'history') void collection.history()
  }

  function guardExit(event: BeforeUnloadEvent) {
    if (!journal.volatile()) return
    event.preventDefault()
    event.returnValue = true
  }

  async function confirm() {
    const pending = intent.value
    now.value = Date.now()
    if (closed || recordsOnly || !pending || sending.value || conversations.exporting || !pending.offer.affordable || expired.value && !uncertain.value) return
    const revision = change
    sending.value = true
    error.value = ''
    try {
      const ready = await journal.exclusive(() => {
        if (closed || signal.aborted || intent.value !== pending) return false
        if (!uncertain.value && (revision !== change || conversations.exporting || issue.value ||
          !(Date.parse(pending.offer.expires_at) > Date.now()))) {
          intent.value = undefined
          report('quoteChanged')
          return false
        }
        // A different tab may have submitted while we waited for the lock.
        const previous = journal.match(pending.digest) ?? journal.match(pending.digest, quotingReceipts)
        if (!pending.separate && !pending.reuse && !uncertain.value && previous) {
          pending.key = previous
          pending.reuse = true
          return false
        }
        limitedStorage.value = journal.remember(pending.key, pending.digest) !== 'shared'
        unresolved.value = journal.read().size
        return true
      })
      if (!ready || closed || signal.aborted) return
      const job = await api.submit(pending.input, pending.offer.quote_id, pending.key)
      if (closed || signal.aborted) return
      if (!acknowledged(job)) {
        uncertain.value = true
        return
      }
      release(pending.key)
      accepted(pending, job)
    } catch (err) {
      if (closed || signal.aborted) return
      const status = (err as { status?: number })?.status
      if (!status || status >= 500 || status === 408) {
        uncertain.value = true
      } else {
        const reason = failure(err)
        if (!pending.reuse && !uncertain.value && reason !== 'idempotency') release(pending.key)
        uncertain.value = false
        intent.value = undefined
        if (reason === 'unavailable' || reason === 'quoteChanged') await refreshCatalog()
        await conversationError(reason, pending.input.conversation_id)
        report(reason === 'inUse' && pending.option.kind === 'text' ? 'conversationInUse' : reason)
      }
    } finally {
      sending.value = false
    }
  }

  function dismiss() {
    if (sending.value) return
    intent.value = undefined
    if (uncertain.value) {
      uncertain.value = false
      navigate('history')
      notice.value = 'checkHistory'
    }
  }

  watch(input, () => {
    ++change
    if (!sending.value && !uncertain.value) intent.value = undefined
  }, { deep: true, flush: 'sync' })
  let interval = 0
  onMounted(() => {
    if (!recordsOnly) void refreshCatalog()
    void collection.history().then(() => {
      if (!closed && !collection.retainedConversations) void conversations.refresh()
    })
    void collection.loadDrafts()
    void recover()
    window.addEventListener('storage', syncReceipts)
    window.addEventListener('online', recover)
    window.addEventListener('beforeunload', guardExit)
    interval = window.setInterval(() => { if (intent.value) now.value = Date.now() }, 1000)
  })
  onUnmounted(() => {
    closed = true
    window.removeEventListener('storage', syncReceipts)
    window.removeEventListener('online', recover)
    window.removeEventListener('beforeunload', guardExit)
    window.clearInterval(interval)
  })

  return reactive({
    api, collection, conversations, openConversation, loadConversation, continueJob, panel, kind, balance, options, loading, error, notice, input, option, choices, chosenSlot,
    platforms, platformIcons, groupModels, selectGroup, insufficientLimit,
    intent, sending, quoting, expired, uncertain, locked, currentJob, issue, replacement, recordsOnly, origin,
    unresolved, recovering, limitedStorage, recover, separate, detached, keepChatInput,
    refreshCatalog, navigate, switchKind, select, stage, restore, replace, clear, attach, quote, confirm, dismiss, save, report, describe
  })
}

export const studioKey: InjectionKey<ReturnType<typeof createWorkbench>> = Symbol('workbench')
export function useWorkbench() {
  return inject(studioKey)!
}
