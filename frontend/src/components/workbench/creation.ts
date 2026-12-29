import type { Asset, Create, Field, Input, Job, Kind, Option } from '@/api/workbench'
import { getSiteCurrencySymbol } from '@/utils/siteCurrency'
import { getLocale } from '@/i18n'
import { activeTier, nearestTier, videoSpecs } from './videoSpecs'

export const maxBatchBytes = 50 * 1024 * 1024
export const fileTypes = { image: ['image/png', 'image/jpeg', 'image/webp'], video: ['video/mp4'] }
export const pageSize = 12
export const lengthOf = (s: string) => Array.from(s).length
export const maxPrompt = (option?: Option) => option?.operation === 'tts' ? 4000 : 16000
export const isActive = (job: Job) => ['queued', 'running', 'processing'].includes(job.status)
function formatAmount(value: number, precision: number) {
  const decimals = value === 0 ? precision : Math.max(precision, 3 - Math.floor(Math.log10(Math.abs(value))))
  return getSiteCurrencySymbol() + value.toLocaleString(getLocale(), {
    minimumFractionDigits: 2, maximumFractionDigits: Math.min(20, decimals)
  })
}
export const money = (value: number) => formatAmount(value, 10)
export const wallet = (value: number) => formatAmount(value, 4)
export const date = (s: string) => new Date(s).toLocaleString(getLocale(), {
  month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit'
})
export function validateFile(file: File, kind?: Input['kind']) {
  const image = fileTypes.image.includes(file.type)
  if (kind ? !fileTypes[kind].includes(file.type) : !image && !fileTypes.video.includes(file.type)) return false
  return file.size > 0 && file.size <= (image ? 10 * 1024 * 1024 : maxBatchBytes)
}

export function imageTier(size: string) {
  if (!/^[1-9]\d{0,3}x[1-9]\d{0,3}$/.test(size)) return size
  const edge = Math.max(...size.split('x').map(Number))
  return edge <= 1024 ? '1K' : edge <= 2048 ? '2K' : '4K'
}

export function imageSizeLabel(size: string) {
  if (!/^\d+x\d+$/.test(size)) return size
  const [w, h] = size.split('x').map(Number)
  let x = w, y = h
  while (y) [x, y] = [y, x % y]
  return w && h ? w + ' × ' + h + ' · ' + w / x + ':' + h / x : size
}

export function activeField(key: string, parameters: Create['parameters']) {
  if (key === 'bit_rate') return parameters.output_format === 'mp3'
  if (key === 'output_compression') return parameters.output_format === 'webp' || parameters.output_format === 'jpeg'
  return true
}

export function syncFormatFields(fields: Field[], parameters: Create['parameters']) {
  for (const field of fields) {
    if (field.key !== 'bit_rate' && field.key !== 'output_compression') continue
    if (activeField(field.key, parameters)) parameters[field.key] ??= field.default
    else delete parameters[field.key]
  }
}

export function validField(field: Field, value: unknown) {
  if (field.type === 'select') {
    if (typeof value !== 'string') return false
    if (field.options?.includes(value)) return true
    if (field.key !== 'size' || !field.custom_tiers?.includes(imageTier(value))) return false
    const [w, h] = value.split('x').map(Number)
    return w <= 3840 && h <= 3840 && w % 16 === 0 && h % 16 === 0 &&
      w <= 3 * h && h <= 3 * w && w * h >= 655360 && w * h <= 8294400
  }
  if (typeof value !== 'number' || !Number.isFinite(value)) return false
  if (field.min != null && value < field.min || field.max != null && value > field.max) return false
  if (field.step) {
    const steps = (value - (field.min ?? 0)) / field.step
    if (Math.abs(steps - Math.round(steps)) > 1e-7) return false
  }
  return true
}

export function newInput(option?: Option, data?: Partial<Create>): Create {
  const fields = option?.fields ?? []
  const slots = option?.inputs ?? []
  const assets: Create['assets'] = []
  if (Array.isArray(data?.assets)) {
    for (const asset of data.assets) {
      const slot = slots.find(item => item.role === asset?.role)
      if (slot && typeof asset.id === 'string' && assets.filter(a => a.role === slot.role).length < slot.max_count) {
        assets.push({ id: asset.id, role: slot.role })
      }
    }
  }
  const parameters = Object.fromEntries(fields.map(field => {
    const value = data?.parameters?.[field.key]
    return [field.key, validField(field, value) ? value! : field.default]
  }))
  if (parameters.background === 'transparent' && parameters.output_format === 'jpeg') parameters.output_format = 'png'
  syncFormatFields(fields, parameters)
  const tiers = videoSpecs(option)
  if (tiers?.length) Object.assign(parameters, nearestTier(tiers, parameters))
  return {
    option_id: option?.id ?? '',
    prompt: typeof data?.prompt === 'string' ? data.prompt : '',
    parameters,
    assets
  }
}

export function validateInput(input: Create, option: Option | undefined, known: Record<string, Asset>) {
  if (!option || option.id !== input.option_id) return 'unavailable'
  const prompt = input.prompt.trim()
  if (!prompt) return 'empty'
  if (prompt.includes('\0')) return 'invalid'
  if (lengthOf(prompt) > maxPrompt(option)) return 'length'
  const params = input.parameters
  if (option.fields.some(field => activeField(field.key, params)
    ? !validField(field, params[field.key]) : params[field.key] != null)) return 'invalidField'
  if (params.background === 'transparent' && params.output_format === 'jpeg') return 'invalidField'
  if (option.kind === 'text' && typeof params.context_window === 'number' && typeof params.max_tokens === 'number' &&
    (params.context_window - params.max_tokens) * 4 < new TextEncoder().encode(prompt).length + 148) return 'contextBudget'
  const tiers = videoSpecs(option)
  if (tiers && !activeTier(tiers, input.parameters)) return 'invalidField'
  const attachments = input.assets.map(a => known[a.id])
  if (new Set(input.assets.map(asset => asset.id)).size !== attachments.length) return 'duplicateFile'
  const roles = new Set(input.assets.map(asset => asset.role))
  if (roles.has('last_frame') && !roles.has('first_frame')) return 'firstRequired'
  if (roles.has('reference_image') && roles.has('first_frame')) return 'frameConflict'
  if (input.assets.length > 4 || attachments.reduce((sum, a) => sum + (a?.size ?? 0), 0) > maxBatchBytes) return 'batchLimit'
  if (attachments.some(a => a && Date.parse(a.expires_at) <= Date.now())) return 'expiredAsset'
  for (const slot of option.inputs) {
    const items = input.assets.filter(a => a.role === slot.role)
    if (slot.required && !items.length) return 'missingAsset'
    if (items.length > slot.max_count || items.some(a => known[a.id] && known[a.id].kind !== slot.kind)) return 'invalidField'
  }
  return ''
}

export type Step = { kind: Kind; prompt: string; optionId?: string; attachments?: Create['assets'] }

export function failure(error: unknown) {
  const { reason, status } = (error ?? {}) as { reason?: string; status?: number }
  const messages: Record<string, string> = {
    WORKBENCH_OUTCOME_UNKNOWN: 'outcome',
    WORKBENCH_MEDIA_UNAVAILABLE: 'media',
    WORKBENCH_NO_OUTPUT: 'noOutput',
    WORKBENCH_GENERATION_FAILED: 'generation',
    WORKBENCH_TRUNCATED: 'truncated',
    WORKBENCH_DISABLED: 'disabled',
    WORKBENCH_INVALID_INPUT: 'invalid',
    WORKBENCH_CONTEXT_BUDGET: 'contextBudget',
    WORKBENCH_IN_USE: 'inUse',
    WORKBENCH_CONVERSATION_CHANGED: 'conversationChanged',
    WORKBENCH_IDEMPOTENCY_CONFLICT: 'idempotency',
    WORKBENCH_BUSY: 'busy',
    WORKBENCH_NOT_FOUND: 'notFound',
    WORKBENCH_UNAVAILABLE: 'outage',
    WORKBENCH_INSUFFICIENT_BALANCE: 'insufficient',
    WORKBENCH_QUOTE_CHANGED: 'quoteChanged',
    WORKBENCH_OPTION_UNAVAILABLE: 'unavailable',
    WORKBENCH_DRAFT_CONFLICT: 'conflict',
    WORKBENCH_STORAGE_FULL: 'storageFull'
  }
  if (reason && Object.prototype.hasOwnProperty.call(messages, reason)) return messages[reason]
  if (status === 429) return 'rateLimit'
  if (status === 403) return 'permission'
  if (status === 413 || status === 415) return 'invalidFile'
  if (status === 404) return 'notFound'
  if (status === 422 || status === 400) return 'invalid'
  return 'failed'
}

export function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.download = name
  link.href = url
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
