import { describe, expect, it } from 'vitest'
import type { Create, Input, Option } from '@/api/workbench'
import { failure, newInput, validateFile, validateInput } from '../creation'
import { canConnect, parseGraph, type Graph } from '../graph'

const slots: Input['role'][] = ['first_frame', 'last_frame', 'reference_image']
const option: Option = {
  id: 'v', kind: 'video', group_id: 3, group_name: 'g', model: 'same', operation: 'video', platform: 'video',
  fields: [{ key: 'duration', type: 'number', min: 1, max: 9, step: 1, default: 4 }],
  inputs: slots.map(role => ({ role, kind: 'image', required: false, max_count: 1 }))
}
const input: Create = { option_id: 'v', prompt: 'move', parameters: { duration: 4 }, assets: [] }

describe('workbench field boundaries', () => {
  it('reserves output and the current prompt in the user context window', () => {
    const text: Option = { ...option, kind: 'text', operation: 'text', inputs: [], fields: [
      { key: 'context_window', type: 'number', default: 65536, min: 1, max: 2000000, step: 1 },
      { key: 'max_tokens', type: 'number', default: 16384, min: 1, max: 1000000, step: 1 },
      { key: 'compression_threshold', type: 'number', default: 80, min: 1, max: 100, step: 1 }
    ] }
    const message = newInput(text, { prompt: '下一轮' })
    expect(validateInput(message, text, {})).toBe('')
    message.parameters.context_window = 16385
    expect(validateInput(message, text, {})).toBe('contextBudget')
  })
  it('keeps only active image settings and rejects unavailable tiers and incompatible formats', () => {
    const model: Option = { ...option, kind: 'image', operation: 'image', inputs: [], fields: [
      { key: 'size', type: 'select', default: '1536x1024', options: ['1536x1024'], custom_tiers: ['2K'] },
      { key: 'background', type: 'select', default: 'auto', options: ['auto', 'transparent'] },
      { key: 'output_format', type: 'select', default: 'png', options: ['png','webp','jpeg'] },
      { key: 'output_compression', type: 'number', default: 100, min: 0, max: 100, step: 1 }
    ] }
    const photo = newInput(model, { prompt: 'image', parameters: { size: '1920x1088', background: 'transparent' } })
    expect(photo.parameters).toEqual({ size: '1920x1088', background: 'transparent', output_format: 'png' })
    expect(validateInput(photo, model, {})).toBe('')
    for (const size of ['3840x2160', '1535x1024', '2048x128', '800x800', '2048x512']) {
      expect(validateInput({ ...photo, parameters: { ...photo.parameters, size } }, model, {})).toBe('invalidField')
    }
    photo.parameters.output_format = 'jpeg'
    photo.parameters.output_compression = 70
    expect(validateInput(photo, model, {})).toBe('invalidField')
    photo.parameters.output_format = 'webp'
    expect(validateInput(photo, model, {})).toBe('')
  })
  it('sends a bit rate only for MP3 voice output', () => {
    const voice: Option = { ...option, kind: 'audio', operation: 'tts', inputs: [], fields: [
      { key: 'output_format', type: 'select', options: ['mp3', 'wav'], default: 'mp3' },
      { key: 'bit_rate', type: 'select', options: ['128000', '192000'], default: '128000' }
    ] }
    const wav = newInput(voice, { prompt: 'hello', parameters: { output_format: 'wav', bit_rate: '192000' } })
    expect(wav.parameters).toEqual({ output_format: 'wav' })
    expect(validateInput(wav, voice, {})).toBe('')
    wav.parameters.bit_rate = '192000'
    expect(validateInput(wav, voice, {})).toBe('invalidField')
    wav.parameters.output_format = 'mp3'
    expect(validateInput(wav, voice, {})).toBe('')
  })
  const tiered: Option = {
    ...option,
    fields: [...option.fields, { key: 'resolution', type: 'select', options: ['720p', '1080p'], default: '720p' }],
    video_specs: [
      { resolution: '720p', min_seconds: 1, max_seconds: 5, unit: 'request', unit_price: 4.5 },
      { resolution: '720p', min_seconds: 7, max_seconds: 9, unit: 'request', unit_price: 6 },
      { resolution: '1080p', min_seconds: 9, max_seconds: 9, unit: 'request', unit_price: 0 }
    ]
  }
  it.each([
    ['720p', 5, 5], ['720p', 6, 5], ['720p', 7, 7], ['1080p', 5, 9], ['1080p', 9, 9]
  ] as const)('restores %s %s s from a draft to a priced tier at %s s', (resolution, duration, expected) => {
    const original = { ...input, parameters: { duration, resolution } }
    const restored = newInput(tiered, original)
    expect(restored.parameters).toEqual({ duration: expected, resolution })
    expect(validateInput(restored, tiered, {})).toBe('')
    expect(validateInput(original, tiered, {})).toBe(duration === expected ? '' : 'invalidField')
    expect(original.parameters.duration).toBe(duration)
  })
  it('preserves the legacy number field only when the catalog omits video tiers', () => {
    expect(newInput(option, input)).toEqual(input)
    expect(validateInput(input, option, {})).toBe('')
    expect(validateInput(input, { ...option, video_specs: [] }, {})).toBe('invalidField')
  })
  it.each([
    [[{ role: 'last_frame', id: 'a' }], 'firstRequired'],
    [[{ role: 'first_frame', id: 'a' }, { role: 'reference_image', id: 'b' }], 'frameConflict'],
    [[{ role: 'first_frame', id: 'a' }, { role: 'last_frame', id: 'a' }], 'duplicateFile'],
    [[{ role: 'first_frame', id: 'a' }, { role: 'last_frame', id: 'b' }], '']
  ] as const)('validates frame combinations %j', (entries, expected) => {
    expect(validateInput({ ...input, assets: [...entries] }, option, {})).toBe(expected)
  })
  it('drops undeclared fields, incompatible assets and conversation turns from media drafts', () => {
    const legacy = {
      ...input, parameters: { duration: 23, secret: 'private' }, assets: [{ id: 'a', role: 'image' as const }],
      messages: [{ role: 'user', text: 'private' }]
    }
    const normalized = newInput(option, legacy)
    expect(normalized).toEqual(input)
    expect(newInput({ ...option, kind: 'text' }, {
      ...legacy, conversation_id: 'expired', conversation_revision: 4
    })).toEqual(input)
  })
  it('rejects empty and null-containing input', () => {
    expect(validateInput({ ...input, prompt: '  ' }, option, {})).toBe('empty')
    expect(validateInput({ ...input, prompt: 'a\0b' }, option, {})).toBe('invalid')
  })
  it('limits each upload by type and byte count', () => {
    const valid = (type: string, size: number) => validateFile({ type, size } as File)
    expect(valid('image/svg+xml', 1)).toBe(false)
    expect(valid('image/webp', 0)).toBe(false)
    expect(valid('image/jpeg', 10485760)).toBe(true)
    expect(valid('image/png', 10485761)).toBe(false)
    expect(valid('video/mp4', 52428800)).toBe(true)
    expect(valid('video/mp4', 52428801)).toBe(false)
  })
  it.each([
    ['WORKBENCH_INVALID_INPUT', 'invalid'],
    ['WORKBENCH_IN_USE', 'inUse'],
    ['WORKBENCH_IDEMPOTENCY_CONFLICT', 'idempotency'],
    ['WORKBENCH_BUSY', 'busy'],
    ['WORKBENCH_CONVERSATION_CHANGED', 'conversationChanged'],
    ['WORKBENCH_NOT_FOUND', 'notFound'],
    ['WORKBENCH_UNAVAILABLE', 'outage'],
    ['constructor', 'failed']
  ])('maps reason %s without using upstream error text', (reason, code) => {
    expect(failure({ reason, message: 'never show' })).toBe(code)
  })
})

describe('private canvas import', () => {
  const graph: Graph = {
    name: 'project',
    nodes: [
      { id: 'a', kind: 'text', prompt: 'x', x: 0, y: 0 },
      { id: 'b', kind: 'text', prompt: 'y', x: 100, y: 0 }
    ],
    edges: [{ from: 'a', to: 'b' }]
  }
  it('loads a bounded graph but refuses untrusted job paths and cycles', () => {
    expect(parseGraph(graph)?.edges).toEqual(graph.edges)
    expect(canConnect(graph, 'b', 'a')).toBe(false)
    expect(parseGraph({ ...graph, edges: [...graph.edges, { from: 'b', to: 'a' }] })).toBeNull()
    expect(parseGraph({ ...graph, nodes: graph.nodes.map(n => ({ ...n, jobId: '../assets' })) })).toBeNull()
    expect(parseGraph({ ...graph, nodes: graph.nodes.map(n => ({ ...n, jobId: false })) })).toBeNull()
    expect(parseGraph({ ...graph, edges: [{ from: 'unknown', to: 'a' }] })).toBeNull()
  })
})
