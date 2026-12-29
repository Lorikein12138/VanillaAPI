import { apiClient } from './client'

export const kinds = ['text', 'image', 'audio', 'video'] as const
export type Kind = typeof kinds[number]
export type Media = Exclude<Kind, 'text'>
export type DraftKind = Kind | 'roles' | 'canvas' | 'preferences'
export interface Storage {
  used_bytes: number
  limit_bytes: number
  retention_days: number
  max_generations?: number
  max_conversations?: number
  conversation_retention_days?: number
  upload_retention_days?: number
}
export interface Field {
  key: string
  type: 'select' | 'number'
  options?: string[]
  custom_tiers?: string[]
  min?: number
  max?: number
  step?: number
  default: string | number
}
export interface Input {
  role: 'image' | 'first_frame' | 'last_frame' | 'reference_image' | 'reference_video'
  kind: 'image' | 'video'
  required: boolean
  max_count: number
}
export interface VideoSpec {
  resolution: string
  min_seconds: number
  max_seconds: number
  unit: 'second' | 'request'
  unit_price: number
}
export interface Option {
  id: string
  kind: Kind
  group_id: number
  group_platform?: string
  group_model_platforms?: string[]
  display_category?: string
  group_name: string
  model: string
  platform: string
  operation: 'text' | 'image' | 'edit' | 'tts' | 'audio' | 'video'
  unit_price?: number
  image_unit_prices?: Record<string, number>
  input_unit_price?: number
  output_unit_price?: number
  reference_video_unit_price?: number
  video_specs?: VideoSpec[]
  unit?: 'request' | 'image' | 'second' | 'million_tokens' | 'million_chars'
  fields: Field[]
  inputs: Input[]
}
export interface Catalog {
  balance: number
  options: Option[]
  storage: Storage
  display_platform_icons?: Record<string, string>
}
export interface Asset {
  id: string
  kind: Media
  name: string
  mime: string
  size: number
  created_at: string
  expires_at: string
}
export interface Attachment { id: string; role: Input['role'] }
export interface Conversation {
  id: string
  title: string
  revision: number
  preview: string
  latest_job_id: string
  model: string
  group_name: string
  last_active_at: string
  expires_at: string
  active_job_id?: string
  favorite: boolean
}
interface ConversationPage { conversation: Conversation; items: Job[]; has_more: boolean }
export interface Create {
  option_id: string
  prompt: string
  parameters: Record<string, string | number>
  assets: Attachment[]
  conversation_id?: string
  conversation_revision?: number
}
export interface Quote {
  quote_id: string
  estimated_cost: number
  reservation_cost?: number
  balance: number
  expires_at: string
  affordable: boolean
  context_turns?: number
  context_truncated?: boolean
  context_compressed?: boolean
  retiring_conversation?: Conversation
}
export interface Job extends Pick<Option, 'kind' | 'model' | 'operation' | 'group_id' | 'group_name'> {
  id: string
  input: Create
  status: 'queued' | 'running' | 'processing' | 'succeeded' | 'failed' | 'cancelled' | 'unknown'
  text?: string
  progress_chars?: number
  conversation_id?: string
  conversation_turn?: number
  assets: Asset[]
  favorite: boolean
  estimated_cost: number
  actual_cost?: number
  billing_status: 'pending' | 'settled' | 'not_charged' | 'unknown'
  usage_id?: number
  error_code?: string
  can_recover?: boolean
  created_at: string
  expires_at: string
}
export interface Draft {
  kind: DraftKind
  revision: number
  data: Record<string, unknown>
  updated_at: string
}
export interface Page<T> { items: T[]; total: number }
interface HistoryPage extends Page<Job> { storage?: Storage; retained_generation_ids?: string[]; retained_conversation_ids?: string[] }
interface Filter { page: number; page_size: number; kind?: Kind; favorite?: boolean }

export function settledText(job?: Job) {
  return job?.status === 'succeeded' && job.billing_status === 'settled' ? job.text : undefined
}

// Apply the same rule to poll, reconnect and mutation responses before any
// shared cache or workflow can hold a partial or unsettled response.
function normalizeJob(job: Job): Job {
  const count = job?.progress_chars
  const running = job?.kind === 'text' && job.status === 'running'
  const input = job?.input && { ...job.input }
  if (input && 'messages' in input) delete input.messages
  return {
    ...job, input, text: settledText(job),
    progress_chars: running && count != null && Number.isSafeInteger(count) && count >= 0 ? count : undefined
  }
}

function normalizeDraft(draft: Draft): Draft {
  if (draft.kind !== 'text') return draft
  const data = { ...draft.data }
  delete data.messages
  delete data.conversation_id
  delete data.conversation_revision
  return { ...draft, data }
}

// Bind once for the lifetime of this workspace. A login in another tab must
// invalidate both pending requests and any later retry of a previous intent.
export function workbenchAPI(signal: AbortSignal) {
  const unwrap = <T>({ data }: { data: T }) => data
  const unwrapJob = ({ data }: { data: Job }) => normalizeJob(data)
  const path = (type: string, id: string) => '/workbench/' + type + '/' + encodeURIComponent(id)
  return {
    status: () => apiClient.get<{ has_content: boolean }>('/workbench/status', { signal }).then(unwrap),
    catalog: () => apiClient.get<Catalog>('/workbench/catalog', { signal }).then(unwrap),
    quote: (input: Create) => apiClient.post<Quote>('/workbench/quote', input, { signal }).then(unwrap),
    submission: (key: string) =>
      apiClient.get<{ job: Job | null; expired?: boolean }>(path('submissions', key), { signal })
        .then(({ data }) => ({ ...data, job: data.job && normalizeJob(data.job) })),
    submit: (input: Create, quote_id: string, key: string) =>
      apiClient.post<Job>('/workbench/jobs', { ...input, quote_id }, {
        signal, headers: { 'Idempotency-Key': key }
      }).then(unwrapJob),
    conversations: () => apiClient.get<{ items: Conversation[] }>('/workbench/conversations', { signal }).then(unwrap),
    conversation: (id: string, before?: number) =>
      apiClient.get<ConversationPage>(path('conversations', id), { params: { page_size: 20, before }, signal })
        .then(({ data }) => ({ ...data, items: (data.items ?? []).map(normalizeJob) })),
    exportConversation: (id: string) => apiClient.get<Blob>(path('conversations', id) + '/export',
      { responseType: 'blob', signal, timeout: 120000 }).then(unwrap),
    updateConversation: (id: string, change: { title: string } | { favorite: boolean }) =>
      apiClient.patch<Conversation>(path('conversations', id), change, { signal }).then(unwrap),
    jobs: (params: Filter & { view?: 'history' }) => apiClient.get<HistoryPage>('/workbench/jobs', { params, signal })
      .then(({ data }) => ({ ...data, items: (data.items ?? []).map(normalizeJob) })),
    job: (id: string) => apiClient.get<Job>(path('jobs', id), { signal }).then(unwrapJob),
    favorite: (id: string, favorite: boolean) =>
      apiClient.patch<Job>(path('jobs', id), { favorite }, { signal }).then(unwrapJob),
    cancel: (id: string) => apiClient.post<Job>(path('jobs', id) + '/cancel', {}, { signal }).then(unwrapJob),
    retrieve: (id: string) => apiClient.post<Job>(path('jobs', id) + '/recover', undefined, { signal }).then(unwrapJob),
    assets: (params: Filter) =>
      apiClient.get<Page<Asset> & { storage: Storage }>('/workbench/assets', { params, signal }).then(unwrap),
    upload(file: File) {
      const form = new FormData()
      form.append('file', file)
      return apiClient.post<Asset>('/workbench/assets', form, {
        signal, timeout: 120000, headers: { 'Content-Type': 'multipart/form-data' }
      }).then(unwrap)
    },
    content: (id: string) =>
      apiClient.get<Blob>(path('assets', id) + '/content', { responseType: 'blob', signal, timeout: 120000 }).then(unwrap),
    drafts: () => apiClient.get<{ items: Draft[] }>('/workbench/drafts', { signal })
      .then(({ data }) => ({ items: (data.items ?? []).map(normalizeDraft) })),
    save: (kind: DraftKind, revision: number, data: object) =>
      apiClient.put<Draft>(path('drafts', kind), { revision, data }, { signal }).then(unwrap).then(normalizeDraft),
    remove: (type: 'jobs' | 'assets' | 'drafts' | 'conversations', id: string) => apiClient.delete(path(type, id), { signal })
  }
}

export type WorkbenchAPI = ReturnType<typeof workbenchAPI>
