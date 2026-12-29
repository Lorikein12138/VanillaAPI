import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createHash, webcrypto } from 'node:crypto'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { reactive } from 'vue'
import WorkbenchView from '../WorkbenchView.vue'
import { workbenchAPI } from '@/api/workbench'
import { advanceStoredLogin, bindSessionSignal } from '@/api/sessionSignal'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import en from '@/i18n/locales/en'
import Select from '@/components/common/Select.vue'

const http = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), delete: vi.fn(), put: vi.fn(), patch: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient: http }))
const app = reactive({
  cachedPublicSettings: { creation_workbench_enabled: true },
  fetchPublicSettings: vi.fn(), showError: vi.fn(), showSuccess: vi.fn()
})
const auth = reactive({
  user: { id: 10 }, isAuthenticated: true, isSimpleMode: false, sessionIdentity: 'a',
  sessionSignal: () => bindSessionSignal(new AbortController().signal), refreshUser: vi.fn().mockResolvedValue(null)
})
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div data-dashboard-layout><slot /></div>' } }))

const storage = { used_bytes: 1, limit_bytes: 1000000, retention_days: 30 }
const option = {
  id: 'first', group_id: 7, group_name: 'Blue', kind: 'text', operation: 'text', model: 'same', platform: 'openai',
  fields: [{ key: 'max_tokens', type: 'number', min: 1, max: 512, step: 1, default: 300 }], inputs: []
}
const choices = [
  option,
  { ...option, id: 'second', group_id: 8, group_name: 'Red', fields: [] },
  { ...option, id: 'photo', kind: 'image', operation: 'edit', fields: [{ key: 'size', type: 'select', default: 'auto', options: ['auto','1024x1024'] }], inputs: [{ kind: 'image', role: 'image', required: true, max_count: 1 }] },
  { ...option, id: 'speech', kind: 'audio', operation: 'tts', fields: [
    { key: 'voice', type: 'select', default: 'one', options: ['one','two'] },
    { key: 'language', type: 'select', default: 'zh', options: ['zh','en'] }
  ] },
  { ...option, id: 'film', kind: 'video', operation: 'video', fields: [{ key: 'duration', type: 'number', min: 2, max: 6, step: 2, default: 4 }] }
]
const expires = '2099-01-03T00:00:00Z'
const quote = { quote_id: 'q', balance: 12, estimated_cost: 0.02, expires_at: expires, affordable: true }
const asset = { id: 'pic', kind: 'image', name: 'photo.png', mime: 'image/png', size: 7, expires_at: expires }
const job = {
  ...option, id: 'job-5', created_at: '2026-01-01T00:00:00Z', expires_at: expires, status: 'succeeded', text: 'a real answer',
  input: { prompt: 'brief', option_id: 'first', assets: [], parameters: { max_tokens: 300 } },
  assets: [], estimated_cost: 0.04, actual_cost: 0.03, billing_status: 'settled', favorite: false
}
let jobs: Array<typeof job & { error_code?: string; can_recover?: boolean; progress_chars?: number }>
const body = (data: unknown) => ({ data })
const get = async (url: string) => {
  switch (url) {
    case '/workbench/conversations': return body({ items: [] })
    case '/workbench/catalog': return body({ balance: 12, storage, options: choices })
    case '/workbench/jobs': return body({ items: jobs, total: jobs.length })
    case '/workbench/jobs/job-5': return body(job)
    case '/workbench/drafts': return body({ items: [] })
    case '/workbench/assets': return body({ items: [asset], total: 1, storage })
    case '/workbench/assets/pic/content': return body(new Blob(['picture'], { type: 'image/png' }))
    default: throw new Error('unexpected ' + url)
  }
}
async function open(recordsOnly = false, locale: 'zh' | 'en' = 'zh') {
  const wrapper = mount(WorkbenchView, {
    props: { recordsOnly },
    global: {
      plugins: [createI18n({ legacy: false, locale, messages: { [locale]: locale === 'zh' ? zh : en } })],
      stubs: { RouterLink: RouterLinkStub, teleport: true }
    }
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  // flushPromises drains Vue updates but cannot wait for Node's WebCrypto
  // worker pool. Keep normal quotes deterministic and test its timing below.
  vi.stubGlobal('crypto', {
    randomUUID: crypto.randomUUID.bind(crypto),
    getRandomValues: crypto.getRandomValues.bind(crypto),
    subtle: { digest: async (algorithm: string, data: Uint8Array) => createHash(algorithm).update(data).digest() }
  })
  localStorage.clear()
  sessionStorage.clear()
  auth.user.id = 10
  jobs = []
  app.cachedPublicSettings.creation_workbench_enabled = true
  app.fetchPublicSettings.mockResolvedValue(app.cachedPublicSettings)
  auth.sessionIdentity = 'a'
  auth.isSimpleMode = false
  http.get.mockReset().mockImplementation(get)
  http.post.mockReset().mockImplementation(async url => body(url === '/workbench/quote' ? quote : job))
  http.delete.mockReset().mockResolvedValue(body({}))
  http.put.mockReset()
  http.patch.mockReset()
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

describe('standalone chat workspace', () => {
  it('gives the editor its own navigation, message scroll area and persistent composer outside the dashboard', async () => {
    const view = await open()
    expect(view.find('[data-dashboard-layout]').exists()).toBe(false)
    const rail = view.get('.wb-rail')
    expect(rail.findAll('[data-kind]').map(button => button.attributes('data-kind')).sort()).toEqual(['audio', 'image', 'text', 'video'])
    for (const panel of ['create', 'tools', 'canvas', 'files', 'drafts']) expect(rail.get('[data-panel="' + panel + '"]').exists()).toBe(true)
    expect(view.get('.wb-toolbar [data-action="new-conversation"]').exists()).toBe(true)
    expect(view.get('.wb-toolbar [data-panel="history"]').exists()).toBe(true)
    expect(view.get('.wb-stream').find('#studio-prompt').exists()).toBe(false)
    expect(view.get('.wb-compose #studio-prompt').attributes('readonly')).toBeUndefined()
    expect(view.get('.wb-compose [data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(view.get('.wb-compose [data-action="quote"]').text()).toContain('发送')
    expect(view.get('#studio-review').text()).toContain(zh.workbench.sendHint)
    expect(view.find('.wb-toolbar .wb-selected, #studio-group').exists()).toBe(false)
    const records = await open(true)
    expect(records.find('[data-dashboard-layout]').exists()).toBe(true)
    expect(records.find('.wb-rail, .wb-compose').exists()).toBe(false)
  })
  it.each([
    ['image', 'image', ['size', 'quality'], []],
    ['image', 'edit', ['size', 'aspect_ratio'], ['image']],
    ['image', 'edit', ['aspect_ratio'], ['image']],
    ['audio', 'audio', ['duration'], ['reference_video']],
    ['audio', 'tts', ['voice', 'language'], []],
    ['video', 'video', ['duration', 'resolution', 'aspect_ratio'], ['first_frame']],
    ['video', 'video', ['duration', 'resolution', 'aspect_ratio'], ['first_frame', 'last_frame', 'reference_image']]
  ] as const)('renders exactly the declared fields and attachment slots for %s %s %j %j', async (kind, operation, keys, slots) => {
    const values = { size: ['1K', '2K'], quality: ['auto', 'high'], aspect_ratio: ['1:1', '16:9'],
      voice: ['Ara', 'Eve'], language: ['zh', 'en'], resolution: ['720p', '1080p'] }
    const fields = keys.map(key => key === 'duration'
      ? { key, type: 'number', min: 1, max: 15, step: 1, default: 5 }
      : { key, type: 'select', options: values[key], default: values[key][0] })
    const inputs = slots.map(role => ({ role, kind: role === 'reference_video' ? 'video' : 'image', required: false, max_count: 1 }))
    const options = [{ ...option, id: 'media', kind, operation, fields, inputs }]
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options }) : get(url))
    const view = await open()
    await view.get('.wb-compose-model').trigger('click')
    expect(view.findAll('#studio-controls [data-field]').map(row => row.attributes('data-field'))).toEqual(keys)
    expect(view.findAll('.wb-slot').map(row => row.attributes('data-slot'))).toEqual(slots)
    for (const key of keys) {
      const row = view.get('[data-field="' + key + '"]')
      if (key === 'duration') await row.get('input[type="number"]').setValue('7')
      else if (row.findComponent(Select).exists()) row.getComponent(Select).vm.$emit('update:modelValue', values[key][1])
      else await row.findAll('button')[1].trigger('click')
    }
    await view.get('#studio-prompt').setValue('media')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    const expected = Object.fromEntries(keys.map(key => [key, key === 'duration' ? 7 : values[key][1]]))
    expect(http.post.mock.calls[0][1].parameters).toEqual(expected)
    expect(http.post.mock.calls[1][1].parameters).toEqual(expected)
  })
  it('classifies domestic groups using all authorized platforms even if only one is usable here', async () => {
    const domestic = { ...option, platform: 'kimi', group_platform: 'composite', display_category: 'domestic' }
    const options = [
      { ...domestic, group_model_platforms: ['kimi', 'deepseek'] },
      { ...domestic, id: 'single', group_id: 8, group_model_platforms: ['kimi'] },
      { ...domestic, id: 'legacy', group_id: 9 }
    ]
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options }) : get(url))
    const view = await open()
    expect(view.get('[data-platform-key="composite"] [data-group-id]').attributes('data-group-id')).toBe('7')
    expect(view.findAll('[data-platform-key="kimi"] [data-group-id]').map(row => row.attributes('data-group-id'))).toEqual(['8', '9'])
  })
  it('groups by the plaza platform including composite and custom display categories', async () => {
    const icon = 'data:image/png;base64,AAA='
    const options = [
      { ...option, group_platform: 'composite' },
      { ...option, group_platform: 'composite', platform: 'gemini', id: 'mixed' },
      { ...option, id: 'custom', group_id: 9, group_name: 'Extra', display_category: 'custom:Atlas' },
      choices[1]
    ]
    http.get.mockImplementation(async url => url.endsWith('/catalog')
      ? body({ storage, options, display_platform_icons: { 'custom:atlas': icon } }) : get(url))
    const view = await open()
    const sections = view.findAll('[data-platform-key]')
    expect(sections.map(section => section.attributes('data-platform-key'))).toEqual(['openai', 'composite', 'custom:atlas'])
    expect(sections.map(section => section.get('button').attributes('aria-expanded'))).toEqual(['false', 'false', 'false'])
    expect(sections[0].get('[id^="studio-groups-"]').attributes('style')).toContain('display: none')
    await sections[0].get('.wb-platform').trigger('click')
    expect(sections[0].get('.wb-platform').attributes('aria-expanded')).toBe('true')
    expect(sections[0].get('[id^="studio-groups-"]').attributes('style')).not.toContain('display: none')
    expect(sections[1].findAll('[data-group-id]')).toHaveLength(1)
    expect(sections[2].text()).toContain('Atlas')
    expect(sections[2].get('img').attributes('src')).toBe(icon)
    await view.get('.wb-rail input[type="search"]').setValue('atl')
    expect(view.findAll('[data-group-id]').map(button => button.attributes('data-group-id'))).toEqual(['9'])
    await view.get('[data-group-id="9"]').trigger('click')
    expect(view.get('.wb-toolbar').text()).toContain('Extra')
    await view.get('.wb-rail input[type="search"]').setValue('')
    expect(sections[0].get('button').attributes('aria-expanded')).toBe('true')
    expect(sections[2].get('button').attributes('aria-expanded')).toBe('false')
  })
  it('deduplicates groups in catalog order and sorts only the active group’s models numerically', async () => {
    const options = [
      { ...choices[1], model: 'model-10' },
      { ...option, model: 'model-1' },
      { ...choices[1], id: 'third', model: 'model-2' },
      { ...option, id: 'fourth', model: 'model-10' },
      choices[2]
    ]
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options }) : get(url))
    const view = await open()
    expect(view.findAll('[data-group-id]').map(button => button.attributes('data-group-id'))).toEqual(['8', '7'])
    expect(view.get('.wb-catalog').text()).not.toContain('model-')
    const picker = view.findAllComponents(Select).find(c => c.props('id') === 'studio-model')!
    expect(picker.props('options').map(o => o.label)).toEqual(['model-2', 'model-10'])
    expect(picker.props('modelValue')).toBe('third')
    picker.vm.$emit('change', 'second')
    await view.get('[data-group-id="7"]').trigger('click')
    expect(picker.props('options').map(o => o.label)).toEqual(['model-1', 'model-10'])
    expect(picker.props('modelValue')).toBe('fourth')
    await view.get('[data-action="compare"]').trigger('click')
    expect(view.findAll('.wb-model-row b').map(el => el.text())).toEqual(['model-1', 'model-10'])
  })
  it('searches catalog groups and preserves the draft across history navigation', async () => {
    const view = await open()
    await view.get('#studio-prompt').setValue('My current idea')
    const rail = view.get('.wb-rail')
    const search = rail.get('input[type="search"]')
    expect(rail.findAll('[data-group-id]')).toHaveLength(2)
    await search.setValue(' rED ')
    expect(rail.findAll('[data-group-id]').map(button => button.attributes('data-group-id'))).toEqual(['8'])
    await rail.get('[data-group-id="8"]').trigger('click')
    expect(rail.get('[data-group-id="8"]').attributes('aria-pressed')).toBe('true')
    await view.get('[data-panel="history"]').trigger('click')
    await flushPromises()
    await view.get('[data-panel="create"]').trigger('click')
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('My current idea')
    expect(http.post).not.toHaveBeenCalled()
    await view.get('#studio-prompt').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(http.post.mock.calls[0].slice(0, 2)).toEqual(['/workbench/quote', { prompt: 'My current idea', option_id: 'second', assets: [], parameters: {} }])
  })
  it('respects IME and line breaks, then submits once on plain Enter', async () => {
    const view = await open()
    const input = view.get('#studio-prompt')
    await input.setValue('你好')
    await input.trigger('compositionstart')
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('compositionend')
    for (const event of [{ isComposing: true }, { keyCode: 229 }, { repeat: true }, { shiftKey: true }]) {
      await input.trigger('keydown', { key: 'Enter', ...event })
    }
    expect(http.post).not.toHaveBeenCalled()
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/workbench/quote', '/workbench/jobs'])
    expect(view.get('.wb-stream').text()).toContain(job.text)
    expect(view.get<HTMLTextAreaElement>('.wb-compose #studio-prompt').element.value).toBe('')
  })
  it('keeps an unavailable mode editable and draftable across catalog refreshes but blocks sending', async () => {
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options: [option] }) : get(url))
    const view = await open()
    await view.get('.wb-rail [data-kind="audio"]').trigger('click')
    expect(view.get('.wb-stream').text()).toContain(zh.workbench.noModels)
    const input = view.get<HTMLTextAreaElement>('#studio-prompt')
    await input.setValue('Save this narration')
    await input.trigger('keydown', { key: 'Enter' })
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    http.put.mockImplementation(async (url, payload) => body({ kind: 'audio', data: payload.data, revision: 1 }))
    await view.get('[data-action="save-draft"]').trigger('click')
    await flushPromises()
    expect(http.put.mock.calls[0][1].data).toEqual({ prompt: 'Save this narration', option_id: '', assets: [], parameters: {} })
    await view.get('[data-action="reload-catalog"]').trigger('click')
    await flushPromises()
    expect(view.get('.wb-rail [data-kind="audio"]').attributes('aria-pressed')).toBe('true')
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('Save this narration')
    await view.get('.wb-stream [data-switch-kind="text"]').trigger('click')
    expect(view.find('.wb-compose #studio-prompt').exists()).toBe(true)
    await view.get('[data-kind="audio"]').trigger('click')
    await view.get('#studio-prompt').setValue('')
    await view.get('[data-action="restore-current"]').trigger('click')
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('Save this narration')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(http.post).not.toHaveBeenCalled()
  })
  it('shows current parameters and price when restoring a draft with a retired image size', async () => {
    const model = {
      ...choices[2], operation: 'image', inputs: [],
      fields: [{ key: 'size', type: 'select', default: '3840x2160', options: ['3840x2160'] }],
      unit: 'image', unit_price: 0.8, image_unit_prices: { '4K': 0.8 }
    }
    const draft = { kind: 'image', revision: 1, data: {
      option_id: model.id, prompt: 'Mountain lake', parameters: { size: '1024x1024' }, assets: []
    } }
    http.get.mockImplementation(async url => {
      if (url.endsWith('/catalog')) return body({ storage, options: [option, model] })
      if (url.endsWith('/drafts')) return body({ items: [draft] })
      return get(url)
    })
    const view = await open()
    await view.get('.wb-rail [data-kind="image"]').trigger('click')
    await view.get('[data-action="restore-current"]').trigger('click')
    expect(view.text()).toContain(zh.workbench.updatedFields)
    expect(view.get('#studio-controls').text()).toContain('3840')
    expect(view.get('[data-active-rate]').text()).toContain('0.8')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('keeps keyboard height and mobile model selection independent of a pending draft', async () => {
    vi.stubGlobal('innerWidth', 350)
    const visual = Object.assign(new EventTarget(), { scale: 1, height: 510, offsetTop: 0 })
    vi.stubGlobal('visualViewport', visual)
    const view = await open(false, 'en')
    const prompt = view.get<HTMLTextAreaElement>('#studio-prompt')
    expect(view.get('#studio-review').text()).toContain(en.workbench.saveNow)
    expect(view.get('#studio-review').text()).not.toContain(en.workbench.downloadSoon)
    await prompt.setValue('Still writing')
    const menu = view.get('.wb-toolbar [aria-controls="studio-rail"]')
    await menu.trigger('click')
    expect(menu.attributes('aria-expanded')).toBe('true')
    expect(view.get('.wb-main').attributes('inert')).toBeDefined()
    const drawer = view.get('.wb-rail[role="dialog"]')
    await drawer.trigger('keydown', { key: 'Escape' })
    expect(menu.attributes('aria-expanded')).toBe('false')
    await menu.trigger('click')
    await drawer.get('[data-group-id="8"]').trigger('click')
    expect(view.find('.wb-rail[role="dialog"]').exists()).toBe(false)
    expect(view.get('.wb-main').attributes('inert')).toBeUndefined()
    visual.height = 298
    visual.offsetTop = 26
    visual.dispatchEvent(new Event('resize'))
    await flushPromises()
    const workspace = view.get<HTMLElement>('.wb-workspace').element
    expect(workspace.style.getPropertyValue('--wb-height')).toBe('298px')
    expect(workspace.style.getPropertyValue('--wb-top')).toBe('26px')
    expect(view.get('#studio-review').text()).not.toContain(en.workbench.saveNow)
    expect(view.get('#studio-review').text()).toContain(en.workbench.downloadSoon)
    expect(view.get('#studio-review').text()).toContain(en.workbench.sendHint)
    expect(prompt.element.value).toBe('Still writing')
    expect(http.post).not.toHaveBeenCalled()
  })
  it.each([['zh', '生图', '编辑'], ['en', 'Create', 'Edit']] as const)(
    'distinguishes same-model create and edit options independently of the group name in %s',
    async (locale, generate, edit) => {
      const original = { ...choices[2], group_name: 'A group name much wider than a typical model card' }
      const create = { ...original, operation: 'image', id: 'photo-create', inputs: [] }
      http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options: [create, original] }) : get(url))
      const view = await open(false, locale)
      const options = view.findAll('.wb-catalog-entry')
      expect(options).toHaveLength(1)
      expect(options[0].text()).toContain(original.group_name)
      expect(view.get('.wb-compose-model .wb-operation').text()).toBe(generate)
      const picker = view.findAllComponents(Select).find(c => c.props('id') === 'studio-model')!
      expect(picker.props('options').map(o => o.label)).toEqual(['same · ' + (locale === 'zh' ? zh : en).workbench.operation.image,
        'same · ' + (locale === 'zh' ? zh : en).workbench.operation.edit])
      picker.vm.$emit('change', 'photo')
      await flushPromises()
      expect(view.get('.wb-compose-model .wb-operation').text()).toBe(edit)
      expect(view.find('[aria-controls="studio-attachments"]').exists()).toBe(true)
      expect(http.post).not.toHaveBeenCalled()
    })
  it('exposes language switching in the drawer and keeps a single parameter control and readable rates', async () => {
    vi.stubGlobal('innerWidth', 360)
    const change = vi.spyOn(await import('@/i18n'), 'setLocale').mockResolvedValue()
    try {
      const priced = { ...option, unit: 'million_tokens', input_unit_price: 0.96, output_unit_price: 2.88 }
      http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, options: [priced] }) : get(url))
      const view = await open(false, 'en')
      expect(view.get('#studio-review').text()).toContain('finishes. Text')
      expect(view.get('.wb-entry + .wb-compose-actions > button:first-child').classes()).toContain('wb-compose-model')
      expect(view.get('.wb-compose-actions > button:last-child').classes()).toContain('wb-send')
      await view.get('.wb-menu').trigger('click')
      const price = view.get('[data-active-rate]')
      expect(price.text()).toContain('million tokens')
      expect(price.classes()).not.toContain('wb-ellipsis')
      await view.get('.wb-drawer [data-action="language"]').trigger('click')
      expect(change).toHaveBeenCalledWith('zh')
    } finally {
      change.mockRestore()
    }
  })
  it('retains the composer while refreshing an empty catalog and preserves edits to a retired draft', async () => {
    let finish!: (response: unknown) => void
    const draft = { kind: 'text', revision: 1, data: { ...job.input, option_id: 'retired' } }
    http.get.mockImplementation(async url => {
      if (url.endsWith('/catalog')) return body({ storage, options: [] })
      if (url.endsWith('/drafts')) return body({ items: [draft] })
      return get(url)
    })
    const view = await open()
    await view.get('[data-action="restore-current"]').trigger('click')
    const input = view.get<HTMLTextAreaElement>('#studio-prompt')
    expect(input.element.value).toBe('brief')
    http.get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await view.get('[data-action="reload-catalog"]').trigger('click')
    expect(view.get('#studio-prompt').element).toBe(input.element)
    await input.setValue('still editing')
    finish(body({ storage, options: [choices[1]] }))
    await flushPromises()
    expect(view.get('#studio-prompt').element).toBe(input.element)
    expect(input.element.value).toBe('still editing')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    await view.get('[data-group-id="8"]').trigger('click')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeUndefined()
    expect(http.post).not.toHaveBeenCalled()
  })
  it('keeps parameter and attachment pickers dismissible without losing text or quoting', async () => {
    const view = await open()
    await view.get('[data-kind="image"]').trigger('click')
    const prompt = view.get<HTMLTextAreaElement>('#studio-prompt')
    await prompt.setValue('A rainy evening')
    const settings = view.get('[aria-controls="studio-controls"]')
    const files = view.get('[aria-controls="studio-attachments"]')
    await settings.trigger('click')
    await files.trigger('click')
    expect(settings.attributes('aria-expanded')).toBe('false')
    expect(files.attributes('aria-expanded')).toBe('true')
    await files.trigger('keydown', { key: 'Escape' })
    expect(files.attributes('aria-expanded')).toBe('false')
    await prompt.trigger('keydown', { key: 'Enter' })
    expect(prompt.element.value).toBe('A rainy evening')
    expect(http.post).not.toHaveBeenCalled()
  })
})

describe('settlement before text delivery', () => {
  it('keeps unconfirmed text out of the shared collection on every job response', async () => {
    const api = workbenchAPI(new AbortController().signal)
    const running = { ...job, status: 'running', billing_status: 'pending', progress_chars: 123 }
    http.get.mockResolvedValueOnce(body({ items: [running], total: 1 }))
      .mockResolvedValueOnce(body({ job: running })).mockResolvedValueOnce(body(running))
    http.post.mockResolvedValue(body(running))
    http.patch.mockResolvedValue(body(running))
    const results = [
      (await api.jobs({ page: 1, page_size: 1 })).items[0],
      (await api.submission('key')).job,
      await api.job(job.id),
      await api.submit(job.input, 'quote', 'key'),
      await api.favorite(job.id, true),
      await api.cancel(job.id),
      await api.retrieve(job.id)
    ]
    for (const result of results) {
      expect(result?.progress_chars).toBe(123)
      expect(result?.text).toBeUndefined()
    }
    expect(running.text).toBe(job.text)
  })
  it.each([
    ['succeeded', 'pending'], ['succeeded', 'not_charged'], ['succeeded', 'unknown'],
    ['processing', 'settled'], ['failed', 'settled'], ['unknown', 'settled'], ['cancelled', 'settled']
  ])('hides output, progress and reuse for %s / %s', async (status, billing_status) => {
    jobs = [{ ...job, status, billing_status, progress_chars: 123 }]
    const view = await open()
    expect(view.html()).not.toContain(job.text)
    expect(view.text()).not.toContain('已生成 123 字')
    expect(view.find('[data-action="continue"], [data-reuse]').exists()).toBe(false)
    expect(view.text()).not.toContain(zh.workbench.copy)
    expect(view.text()).toContain(job.input.prompt)
  })
  it.each([undefined, -4, 8.5, NaN])('does not invent or expose invalid progress (%s)', async progress_chars => {
    jobs = [{ ...job, status: 'running', progress_chars }]
    const view = await open(true)
    expect(view.html()).not.toContain(job.text)
    expect(view.find('[data-text-progress]').exists()).toBe(false)
  })
  it('keeps tracking a finished text job missing from the retention list until it settles', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    let settled = false
    const awaiting = { ...job, billing_status: 'pending' }
    http.get.mockImplementation(async url => {
      if (url.endsWith('/jobs')) return body({
        storage: { ...storage, max_generations: 10, retention_days: 7, upload_retention_days: 30 },
        items: [settled ? job : awaiting], total: 1, retained_generation_ids: settled ? [job.id] : []
      })
      if (url.endsWith('/jobs/job-5')) settled = true
      return get(url)
    })
    const view = await open()
    expect(view.text()).toContain('正在结算')
    expect(view.text()).not.toContain(job.text)
    expect(view.text()).not.toContain('已过期')
    await vi.advanceTimersByTimeAsync(4300)
    await flushPromises()
    expect(view.text()).toContain(job.text)
    expect(view.text()).toContain(zh.workbench.downloadReply)
    expect(view.find('[data-action="continue"]').exists()).toBe(false)
    expect(http.get.mock.calls.filter(([url]) => url === '/workbench/jobs')).toHaveLength(2)
    expect(http.post).not.toHaveBeenCalled()
  })
})

describe('recovering unacknowledged submissions', () => {
  const secret = 'private input only for this request'
  async function prepare(view: Awaited<ReturnType<typeof open>>, prompt = secret) {
    await view.get('#studio-prompt').setValue(prompt)
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
  }
  async function confirm(view: Awaited<ReturnType<typeof open>>) {
    await view.get('[data-action="confirm"]').trigger('click')
    await flushPromises()
  }
  const submitted = () => http.post.mock.calls.filter(([url]) => url === '/workbench/jobs')
    .map(([, , config]) => config.headers['Idempotency-Key'] as string)
  function records(store = localStorage) {
    return Array.from({ length: store.length }, (_, i) => {
      const key = store.key(i)!
      return [key, store.getItem(key)]
    })
  }
  const lookup = (result: unknown) => http.get.mockImplementation(async url =>
    url.startsWith('/workbench/submissions/') ? body({ job: result }) : get(url))

  it('waits for a late WebCrypto digest before submitting exactly once', async () => {
    let release!: (hash: ArrayBuffer) => void
    const pending = new Promise<ArrayBuffer>(resolve => { release = resolve })
    let result!: Promise<ArrayBuffer>
    const digest = vi.fn((algorithm: string, data: Parameters<typeof webcrypto.subtle.digest>[1]) => {
      result = webcrypto.subtle.digest(algorithm, data)
      return pending
    })
    vi.stubGlobal('crypto', { ...crypto, subtle: { digest } })
    const view = await open()
    await prepare(view)
    expect(digest).toHaveBeenCalledTimes(1)
    expect(digest.mock.calls[0][0]).toBe('SHA-256')
    const hash = await result
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(view.get('#studio-prompt').attributes('readonly')).toBeDefined()
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/workbench/quote'])
    let finish!: (response: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    release(hash)
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(submitted()).toHaveLength(1)
    expect(records()[0][1]).toBe(Buffer.from(hash).toString('hex'))
    finish(body(job))
    await flushPromises()
    expect(view.text()).toContain(job.text)
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/workbench/quote', '/workbench/jobs'])
    expect(records()).toHaveLength(0)
  })

  it('protects an unresolved receipt when WebCrypto digests are unavailable', async () => {
    vi.stubGlobal('crypto', { ...crypto, subtle: undefined })
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    const [key] = submitted()
    expect(records()).toEqual([['workbench:submission:v1:10:' + key, 'unknown']])
    await view.get('[data-action="dismiss-quote"]').trigger('click')
    await view.get('[data-panel="create"]').trigger('click')
    await prepare(view, 'a different draft')
    expect(view.find('[data-action="separate"]').exists()).toBe(true)
    expect(submitted()).toEqual([key])
    await confirm(view)
    expect(submitted()).toEqual([key, key])
    expect(records()).toHaveLength(0)
  })

  it('records only an account-scoped key and digest before delivery and recovers on reload without resending', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockImplementationOnce(() => new Promise(() => {}))
    await prepare(view)
    const [key] = submitted()
    expect(JSON.stringify(records())).toContain(key)
    expect(JSON.stringify(records())).toMatch(/[0-9a-f]{64}/)
    expect(JSON.stringify(records())).not.toContain(secret)
    expect(JSON.stringify(records())).not.toContain('max_tokens')
    view.unmount()
    lookup(job)
    auth.user.id = 11
    const other = await open()
    expect(http.get.mock.calls.some(([url]) => url.includes(key))).toBe(false)
    other.unmount()
    auth.user.id = 10
    const restored = await open()
    expect(http.get.mock.calls.some(([url]) => url === '/workbench/submissions/' + key)).toBe(true)
    expect(restored.text()).toContain(job.text)
    expect(JSON.stringify(records())).not.toContain(key)
    expect(submitted()).toEqual([key])
  })
  it('uses the original UUID after dismissing an uncertain dialog, reloading and getting no result', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    const [key] = submitted()
    await view.get('[data-action="dismiss-quote"]').trigger('click')
    expect(JSON.stringify(records())).toContain(key)
    view.unmount()
    lookup(null)
    const next = await open()
    expect(next.find('[data-action="recover"]').exists()).toBe(true)
    await prepare(next)
    expect(next.find('[data-action="separate"]').exists()).toBe(true)
    await confirm(next)
    expect(submitted()).toEqual([key, key])
    expect(JSON.stringify(records())).not.toContain(key)
  })
  it('requires a separate explicit decision to start another copy and leaves the unresolved one recoverable', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 504 })
    await prepare(view)
    view.unmount()
    const second = await open()
    await prepare(second)
    await second.get('[data-action="separate"]').trigger('click')
    expect(submitted()).toHaveLength(1)
    await confirm(second)
    const [original, separate] = submitted()
    expect(original).not.toBe(separate)
    expect(JSON.stringify(records())).toContain(original)
    expect(JSON.stringify(records())).not.toContain(separate)
    lookup(job)
    await second.get('[data-action="recover"]').trigger('click')
    await flushPromises()
    expect(JSON.stringify(records())).not.toContain(original)
    expect(submitted()).toHaveLength(2)
  })
  it('rechecks the receipt inside the lock when two tabs send concurrently', async () => {
    const first = await open()
    const second = await open()
    const locks: (() => void)[] = []
    vi.stubGlobal('navigator', { locks: { request: (_: string, fn: () => unknown) =>
      new Promise(resolve => locks.push(() => resolve(fn()))) } })
    await prepare(first)
    await prepare(second)
    expect(submitted()).toHaveLength(0)
    http.post.mockRejectedValueOnce({ status: 0 })
    for (const acquire of locks) acquire()
    await flushPromises()
    expect(submitted()).toHaveLength(1)
    expect(second.find('[data-action="separate"]').exists()).toBe(true)
    await confirm(second)
    locks[2]()
    await flushPromises()
    expect(submitted()[0]).toBe(submitted()[1])
  })
  it('allows a different prompt and a confirmed repeat without losing a pending UUID', async () => {
    const first = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 408 })
    await prepare(first)
    first.unmount()
    lookup(null)
    const view = await open()
    for (let i = 0; i < 2; i++) {
      await prepare(view, 'unrelated')
      expect(view.find('[data-action="separate"]').exists()).toBe(false)
      expect(submitted()).toHaveLength(i + 2)
    }
    expect(new Set(submitted()).size).toBe(3)
    expect(JSON.stringify(records())).toContain(submitted()[0])
  })
  it('uses tab storage when local storage rejects writes', async () => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => { throw new Error('quota') }, length: 0 })
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    expect(JSON.stringify(records(sessionStorage))).toContain(submitted()[0])
    view.unmount()
    lookup(job)
    await open()
    expect(JSON.stringify(records(sessionStorage))).not.toContain(submitted()[0])
    expect(submitted()).toHaveLength(1)
  })
  it('retires a receipt only after an explicit expired response for the same account', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 504 })
    await prepare(view)
    const [key] = submitted()
    lookup(null)
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(JSON.stringify(records())).toContain(key)
    http.get.mockImplementation(async url => url.endsWith('/submissions/' + key)
      ? body({ job: null, expired: true }) : get(url))
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(records()).toHaveLength(0)
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect(view.text()).toContain('已过期')
    expect(submitted()).toHaveLength(1)
    const calls = http.get.mock.calls.length
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(http.get.mock.calls).toHaveLength(calls)
  })
  it('requires a usable job before removing receipts after an empty success response', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(null))
    await prepare(view)
    const [key] = submitted()
    expect(JSON.stringify(records())).toContain(key)
    view.unmount()
    lookup({})
    const restored = await open()
    expect(JSON.stringify(records())).toContain(key)
    lookup(job)
    await restored.get('[data-action="recover"]').trigger('click')
    await flushPromises()
    expect(restored.text()).toContain(job.text)
    expect(records()).toHaveLength(0)
  })
  it('keeps the original key if the lookup resolves while the new quote is in flight', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    view.unmount()
    lookup(null)
    const reopened = await open()
    let finish!: (result: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await prepare(reopened)
    lookup(job)
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    finish(body(quote))
    await flushPromises()
    expect(reopened.find('[data-action="separate"]').exists()).toBe(true)
    await confirm(reopened)
    expect(submitted()[0]).toBe(submitted()[1])
  })
  it('keeps an already-open quote associated with the other tab even after acknowledgement', async () => {
    const first = await open()
    const second = await open()
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await prepare(second)
    let delivery!: (value: unknown) => void
    http.post.mockResolvedValueOnce(body(quote)).mockImplementationOnce(() => new Promise(resolve => { delivery = resolve }))
    await prepare(first)
    const [[key, newValue]] = records()
    window.dispatchEvent(new StorageEvent('storage', { key, newValue }))
    delivery(body(job))
    await flushPromises()
    expect(records()).toHaveLength(0)
    finish(body(quote))
    await flushPromises()
    expect(second.find('[data-action="separate"]').exists()).toBe(true)
    await confirm(second)
    expect(submitted()[0]).toBe(submitted()[1])
  })
  it('keeps a previous receipt across a rejection of a later retry and recovers when back online', async () => {
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    http.post.mockRejectedValueOnce({ status: 409, reason: 'WORKBENCH_QUOTE_CHANGED' })
    await confirm(view)
    expect(JSON.stringify(records())).toContain(submitted()[0])
    expect(view.text()).toContain(zh.workbench.error.quoteChanged)
    lookup(job)
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(view.text()).toContain(job.text)
    expect(records()).toHaveLength(0)
    expect(submitted()).toHaveLength(2)
  })
  it('retains receipts in memory and protects page exit if neither storage is writable', async () => {
    const restricted = { getItem: () => null, setItem: () => { throw new Error('quota') }, length: 0 }
    vi.stubGlobal('localStorage', restricted)
    vi.stubGlobal('sessionStorage', restricted)
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    await prepare(view)
    expect(view.text()).toContain(zh.workbench.limitedStorage)
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false)
    await view.get('[data-action="dismiss-quote"]').trigger('click')
    expect(view.text()).toContain(zh.workbench.limitedStorage)
    view.unmount()
    lookup(job)
    const next = await open()
    expect(next.text()).toContain(job.text)
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(true)
    expect(submitted()).toHaveLength(1)
  })
})

describe('private text conversations', () => {
  const base = '/workbench/conversations'
  const path = base + '/chat-1'
  const limits = { ...storage, retention_days: 7, max_generations: 10, max_conversations: 10, conversation_retention_days: 7 }
  const first = {
    id: 'chat-1', title: 'Mountain notes', revision: 21, preview: 'Latest preview', latest_job_id: 'turn-21',
    model: 'same', group_name: 'Red', last_active_at: '2026-12-27T08:00:00Z', expires_at: expires, favorite: false
  }
  const turn = (n: number, option_id = 'second') => ({
    ...job, id: 'turn-' + n, conversation_id: first.id, conversation_turn: n, text: 'Answer ' + n,
    input: { ...job.input, option_id, prompt: 'Question ' + n }
  })
  let list: Array<typeof first & { active_job_id?: string }>
  let lastOption = 'second'
  let retired = false
  beforeEach(() => {
    list = [{ ...first }]
    lastOption = 'second'
    retired = false
    http.get.mockImplementation(async (url, config) => {
      if (url.endsWith('/catalog')) return body({ storage: limits, options: choices, balance: 12 })
      if (url === base) return body({ items: retired ? [] : list })
      if (url.endsWith('/jobs')) return body({
        items: jobs, total: jobs.length, storage: limits, retained_generation_ids: [],
        retained_conversation_ids: retired ? [] : list.map(item => item.id)
      })
      if (url === path + '/export') return body(new Blob(['complete history'], { type: 'text/plain' }))
      if (url === path) {
        const revision = list[0].revision
        const end = config.params.before ? config.params.before - 1 : revision
        const items = Array.from({ length: Math.min(end, 20) }, (_, i) => turn(end - i, lastOption)).reverse()
        return body({ conversation: list[0], items, has_more: end > 20 })
      }
      return get(url)
    })
  })
  async function enter() {
    const view = await open()
    await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    return view
  }
  async function ask(view: Awaited<ReturnType<typeof open>>, text = 'Next question') {
    await view.get('#studio-prompt').setValue(text)
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
  }
  it.each([false, true])('preserves reading during a delayed earlier page, including a thread change (%s)', async switchChat => {
    const other = { ...first, id: 'chat-2', title: 'New thread', latest_job_id: 'other-21' }
    list.push(other)
    const original = http.get.getMockImplementation()!
    let finish!: () => void
    const pending = new Promise<void>(resolve => { finish = resolve })
    http.get.mockImplementation(async (url, config) => {
      if (url === path && config.params.before) await pending
      if (url === base + '/' + other.id) {
        const items = Array.from({ length: 20 }, (_, i) => ({
          ...turn(i + 2), conversation_id: other.id, id: 'other-' + (i + 2)
        }))
        return body({ conversation: other, items, has_more: true })
      }
      return original(url, config)
    })
    const view = await enter()
    const stream = view.get<HTMLElement>('.wb-stream')
    const node = stream.element
    Object.defineProperties(node, {
      clientHeight: { value: 500 },
      scrollHeight: { get: () => node.querySelectorAll('[data-turn]').length * 100 }
    })
    node.scrollTop = 12
    await stream.trigger('scroll')
    const older = view.get('[data-action="earlier"]')
    await older.trigger('click')
    expect(view.get('[data-action="earlier"]').element).toBe(older.element)
    expect(older.attributes('disabled')).toBeDefined()
    if (switchChat) {
      await view.get('[aria-controls="studio-recent"]').trigger('click')
      await view.get('[data-conversation="chat-2"]').trigger('click')
      await flushPromises()
      expect(view.get('[data-thread]').text()).toContain(other.title)
    }
    node.scrollTop = 420
    await stream.trigger('scroll')
    finish()
    await flushPromises()
    expect(node.querySelectorAll('[data-turn]')).toHaveLength(switchChat ? 20 : 21)
    expect(node.scrollTop).toBe(switchChat ? 420 : 520)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('preserves the reader position when earlier turns arrive and when the conversation metadata changes', async () => {
    const view = await open()
    const recent = view.get('[aria-controls="studio-recent"]')
    await recent.trigger('click')
    expect(recent.attributes('aria-expanded')).toBe('true')
    await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    expect(recent.attributes('aria-expanded')).toBe('false')
    const stream = view.get<HTMLElement>('.wb-stream')
    const node = stream.element
    Object.defineProperties(node, {
      clientHeight: { value: 500 },
      scrollHeight: { get: () => node.querySelectorAll('[data-turn]').length * 100 }
    })
    node.scrollTop = 12
    await stream.trigger('scroll')
    await view.get('[data-action="earlier"]').trigger('click')
    await flushPromises()
    expect(node.scrollTop).toBe(112)
    await view.get('[aria-controls="studio-actions"]').trigger('click')
    http.patch.mockResolvedValueOnce(body({ ...first, favorite: true }))
    await view.get('[data-action="favorite-conversation"]').trigger('click')
    await flushPromises()
    expect(node.scrollTop).toBe(112)
    await view.get('.wb-jump button').trigger('click')
    expect(node.scrollTop).toBe(node.scrollHeight)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('keeps completed chats in history and provides compact but traceable per-turn actions', async () => {
    jobs = [turn(21)]
    const view = await open()
    expect(view.find('[data-welcome]').exists()).toBe(true)
    expect(view.find('.wb-previous').exists()).toBe(false)
    await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    const answer = view.get('[data-turn="21"]')
    const actions = answer.get('.wb-turn-tools')
    expect(actions.find('[aria-label="' + zh.workbench.copy + '"]').exists()).toBe(true)
    expect(actions.find('[aria-label="' + zh.workbench.downloadReply + '"]').exists()).toBe(true)
    expect(actions.text()).not.toContain('实扣')
    expect(actions.text()).not.toContain(zh.workbench.estimate)
    expect(answer.find('time').exists()).toBe(false)
    expect(actions.findComponent(RouterLinkStub).exists()).toBe(false)
    const reuse = actions.get('[data-action="reuse-reply"]')
    expect(reuse.attributes('aria-expanded')).toBe('false')
    await reuse.trigger('click')
    expect(reuse.attributes('aria-expanded')).toBe('true')
    expect(answer.get('[data-reuse="video"]').isVisible()).toBe(true)
    await actions.get('[data-action="turn-detail"]').trigger('click')
    expect(reuse.attributes('aria-expanded')).toBe('false')
    expect(answer.get('.wb-turn-detail').text()).toContain(zh.workbench.estimate)
    expect(answer.get('.wb-turn-detail').text()).toContain('实扣')
    expect(answer.get('.wb-turn-detail time').attributes('datetime')).toBe(expires)
    expect(answer.get('.wb-turn-detail').getComponent(RouterLinkStub).props('to')).toEqual({ path: '/usage', query: { source: 'workbench', workbench_job_id: 'turn-21' } })
    expect(answer.get('.wb-turn-detail').text()).toContain('turn-21')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('opens the latest page without generating, then prepends older turns and only sends an ID and revision', async () => {
    const view = await enter()
    expect(view.get('.wb-stream [data-turn="21"] [data-message="user"]').text()).toBe('Question 21')
    expect(view.get('.wb-stream [data-turn="21"] [data-message="assistant"]').text()).toBe('Answer 21')
    expect(view.findAll('[data-turn="21"]')).toHaveLength(1)
    expect(view.get('.wb-compose #studio-prompt').attributes('readonly')).toBeUndefined()
    expect(http.get.mock.calls.find(([url]) => url.endsWith('/jobs'))?.[1].params.view).toBe('history')
    const thread = view.get('[data-thread]')
    expect(thread.text()).toContain('Answer 21')
    expect(thread.findAll('[data-turn]')).toHaveLength(20)
    expect(thread.find('[data-action="delete-job"], [data-action="favorite"]').exists()).toBe(false)
    expect(thread.text()).toContain('下载本轮回答')
    await thread.get('[data-action="earlier"]').trigger('click')
    await flushPromises()
    expect(thread.findAll('[data-turn]').map(node => node.attributes('data-turn'))).toEqual(Array.from({ length: 21 }, (_, i) => String(i + 1)))
    expect(http.get.mock.calls.filter(([url]) => url === path)[1][1].params).toEqual({ page_size: 20, before: 2 })
    expect(http.post).not.toHaveBeenCalled()
    expect(view.get('[data-group-id="8"]').attributes('aria-pressed')).toBe('true')
    list = [{ ...first, revision: 22, latest_job_id: 'turn-22' }]
    http.post.mockResolvedValueOnce(body({ ...quote, context_turns: 9, context_truncated: true })).mockResolvedValueOnce(body(turn(22)))
    await ask(view)
    const payload = { option_id: 'second', assets: [], parameters: {}, prompt: 'Next question', conversation_id: first.id, conversation_revision: 21 }
    expect(http.post.mock.calls[0][1]).toEqual(payload)
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.text()).toContain(zh.workbench.contextTrimmed)
    expect(http.post.mock.calls[1][1]).toEqual({ ...payload, quote_id: quote.quote_id })
    expect(view.get('[data-thread]').text()).toContain('Answer 22')
    await ask(view, 'One more')
    expect(http.post.mock.calls[2][1]).toMatchObject({ conversation_id: first.id, conversation_revision: 22 })
  })
  it('automatically follows a successful first turn after polling and detaches when starting a new conversation', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    list = []
    const view = await open()
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body({ ...job, status: 'running', billing_status: 'pending', text: undefined }))
    await ask(view)
    expect(http.post.mock.calls[0][1]).not.toHaveProperty('conversation_id')
    list = [{ ...first, revision: 1, latest_job_id: job.id }]
    http.get.mockResolvedValueOnce(body({ ...turn(1, 'first'), id: job.id }))
    await vi.advanceTimersByTimeAsync(4100)
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Answer 1')
    expect(view.text()).not.toContain('已过期')
    await view.get('[data-action="new-conversation"]').trigger('click')
    expect(view.find('[data-thread]').exists()).toBe(false)
    await ask(view)
    expect(http.post.mock.calls[2][1]).not.toHaveProperty('conversation_id')
    expect(http.post.mock.calls[2][1]).not.toHaveProperty('messages')
  })
  it('follows an accepted turn while the list is slow and never posts another first turn inadvertently', async () => {
    list = []
    const view = await open()
    list = [{ ...first, revision: 1, latest_job_id: 'turn-1' }]
    const original = http.get.getMockImplementation()!
    http.get.mockImplementation((url, config) => url === base ? new Promise(() => {}) : original(url, config))
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(turn(1, 'first')))
    await ask(view)
    expect(view.get('[data-thread]').text()).toContain('Answer 1')
    await ask(view, 'Next')
    expect(http.post.mock.calls[2][1]).toMatchObject({ conversation_id: first.id, conversation_revision: 1 })
  })
  it('retains the settled answer and offers read-only reload if the new conversation page fails', async () => {
    list = []
    const view = await open()
    list = [{ ...first, revision: 1, latest_job_id: 'turn-1' }]
    const original = http.get.getMockImplementation()!
    let offline = true
    http.get.mockImplementation(async (url, config) => {
      if (url === path && offline) throw { status: 503 }
      return original(url, config)
    })
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(turn(1, 'first')))
    await ask(view)
    expect(view.text()).toContain('Answer 1')
    offline = false
    await view.get('[data-action="reload-thread"]').trigger('click')
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Answer 1')
    expect(view.find('.wb-featured').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(2)
  })
  it('prevents stale pages from resetting an already newer revision or exposing stale answers', async () => {
    const original = http.get.getMockImplementation()!
    http.get.mockImplementation(async (url, config) => {
      if (url === path) return body({ conversation: { ...first, revision: 1 }, items: [turn(1)] })
      return original(url, config)
    })
    const view = await enter()
    expect(view.text()).not.toContain('Answer 1')
    expect(view.get('[data-action="reload-thread"]').exists()).toBe(true)
    await ask(view)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('removes a rotated conversation when the global snapshot changes, retaining only the draft', async () => {
    const view = await enter()
    await view.get('#studio-prompt').setValue('Still mine')
    retired = true
    await view.get('[data-panel="history"]').trigger('click')
    await flushPromises()
    await view.get('[data-panel="create"]').trigger('click')
    expect(view.text()).not.toContain('Answer 21')
    expect(view.text()).not.toContain('Mountain notes')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('Still mine')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(http.post).not.toHaveBeenCalled()
  })
  it('removes a conversation from the active favorites filter when unfavorited', async () => {
    list = [{ ...first, favorite: true }]
    const view = await open()
    await view.get('[data-panel="history"]').trigger('click')
    await flushPromises()
    await view.findAll('button').find(button => button.text() === zh.workbench.favorites)!.trigger('click')
    await flushPromises()
    await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    http.patch.mockResolvedValueOnce(body(first))
    await view.get('[data-action="favorite-conversation"]').trigger('click')
    await flushPromises()
    expect(view.text()).not.toContain('Mountain notes')
    expect(view.text()).not.toContain('Answer 21')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('keeps the selected thread intact when a late receipt belongs to a different conversation', async () => {
    const key = '5912e70c-31a2-4412-b91a-93bba3d12aab'
    localStorage.setItem('workbench:submission:v1:10:' + key, 'unknown')
    list.push({ ...first, id: 'chat-2', title: 'Late result' })
    const original = http.get.getMockImplementation()!
    let receipt!: (value: unknown) => void
    http.get.mockImplementation(async (url, config) => {
      if (url.endsWith('/submissions/' + key)) return new Promise(resolve => { receipt = resolve })
      if (url === base + '/chat-2') return body({ conversation: list[1], items: [{ ...turn(21), conversation_id: 'chat-2', text: 'Older chat' }] })
      return original(url, config)
    })
    const view = await enter()
    await view.get('#studio-prompt').setValue('Private draft')
    receipt(body({ job: { ...turn(21), conversation_id: 'chat-2', text: 'Older chat' } }))
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Answer 21')
    expect(view.text()).not.toContain('Older chat')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('Private draft')
    expect(localStorage.getItem('workbench:submission:v1:10:' + key)).toBeNull()
    expect(http.post).not.toHaveBeenCalled()
  })
  it('does not submit new messages into a conversation with an active reply from another tab', async () => {
    list[0].active_job_id = job.id
    const original = http.get.getMockImplementation()!
    http.get.mockImplementation(async (url, config) => url.endsWith('/jobs/' + job.id)
      ? body({ ...job, status: 'running', billing_status: 'pending' }) : original(url, config))
    const view = await enter()
    await ask(view)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(view.get('[data-action="delete-conversation"]').attributes('disabled')).toBeDefined()
    expect(view.text()).toContain('回答正在处理')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('filters favorites as whole conversations and excludes per-turn cards from history', async () => {
    list.push({ ...first, id: 'chat-2', title: 'Pinned', favorite: true })
    const view = await open(true)
    expect(view.findAll('[data-conversation]')).toHaveLength(2)
    await view.findAll('button').find(button => button.text() === zh.workbench.favorites)!.trigger('click')
    await flushPromises()
    expect(view.findAll('[data-conversation]')).toHaveLength(1)
    expect(view.text()).toContain('Pinned')
    expect(view.text()).not.toContain('Mountain notes')
    expect(view.find('.wb-job').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('never attaches a conversation to tool prompts, saved drafts or other media', async () => {
    const view = await enter()
    await view.get('#studio-prompt').setValue('Draft only')
    http.put.mockResolvedValueOnce(body({ kind: 'text', revision: 1, data: { prompt: 'Draft only' } }))
    await view.get('[data-action="save-draft"]').trigger('click')
    await flushPromises()
    expect(http.put.mock.calls[0][1].data).toEqual({ option_id: 'second', prompt: 'Draft only', parameters: {}, assets: [] })
    await view.get('#studio-prompt').setValue('')
    await view.get('[data-kind="video"]').trigger('click')
    await ask(view)
    expect(http.post.mock.calls[0][1]).not.toHaveProperty('conversation_id')
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="agent"]').trigger('click')
    await view.get('#agent-brief').setValue('Tool job')
    await view.get('[data-action="plan"]').trigger('click')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[2][1]).not.toHaveProperty('conversation_id')
    expect(view.find('[data-thread]').exists()).toBe(false)
  })
  it('requires a replacement model for a retired option and preserves the selected conversation', async () => {
    lastOption = 'retired'
    const view = await enter()
    await view.get('#studio-prompt').setValue('My note')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    await view.get('[data-group-id="7"]').trigger('click')
    await flushPromises()
    await ask(view)
    expect(http.post.mock.calls[0][1]).toMatchObject({ option_id: 'first', conversation_id: first.id })
  })
  it('offers export before quoting the eleventh conversation, then displays the authoritative quote warning', async () => {
    list = Array.from({ length: 10 }, (_, i) => ({ ...first, id: 'chat-' + (10 - i), title: 'Title ' + i }))
    const view = await open()
    expect(view.get('[data-retiring]').text()).toContain('Title 9')
    expect(view.get('[data-retiring] [data-action="export-conversation"]').exists()).toBe(true)
    list[9] = { ...first, title: 'Changed online' }
    http.post.mockResolvedValueOnce(body({ ...quote, retiring_conversation: list[9] }))
    await ask(view)
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('[data-retiring]').text()).toContain('Changed online')
    expect(view.get('[data-retiring] [data-action="export-conversation"]').exists()).toBe(true)
    expect(view.get('[role="alert"]').text()).toContain(zh.workbench.error.retiringChanged)
    expect(http.post).toHaveBeenCalledTimes(1)
  })
  it('does not submit a pending quote when export starts before delivery', async () => {
    list = Array.from({ length: 10 }, (_, i) => ({ ...first, id: 'chat-' + (10 - i), title: 'Title ' + i }))
    const view = await open()
    let finish!: (result: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await ask(view)
    http.get.mockImplementationOnce(() => new Promise(() => {}))
    await view.get('[data-retiring] [data-action="export-conversation"]').trigger('click')
    finish(body({ ...quote, retiring_conversation: list[9] }))
    await flushPromises()
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('Next question')
  })
  it('offers the retiring chat export after an in-flight reply blocks creation at capacity', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:retiring', revokeObjectURL: vi.fn() }))
    list = Array.from({ length: 10 }, (_, i) => ({ ...first, id: 'chat-' + (10 - i), title: 'Title ' + i }))
    list[0].active_job_id = 'busy'
    const view = await open()
    http.post.mockResolvedValueOnce(body({ ...quote, retiring_conversation: list.at(-1) }))
      .mockRejectedValueOnce({ status: 409, reason: 'WORKBENCH_IN_USE' })
    await ask(view)
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect(view.text()).toContain('结束后重试')
    expect(view.get('[data-retiring]').text()).toContain('Title 9')
    await view.get('[data-retiring] [data-action="export-conversation"]').trigger('click')
    await flushPromises()
    expect(http.get.mock.calls.some(([url, config]) => url === path + '/export' && config.responseType === 'blob')).toBe(true)
    expect(click).toHaveBeenCalledTimes(1)
    click.mockRestore()
    await vi.advanceTimersByTimeAsync(1100)
    expect(http.post).toHaveBeenCalledTimes(2)
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('Next question')
  })
  it('allows complete authenticated export and confirmed deletion without opening creation in records-only mode', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const make = vi.fn(() => 'blob:conversation')
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: make, revokeObjectURL: vi.fn() }))
    app.cachedPublicSettings.creation_workbench_enabled = false
    const view = await open(true)
    await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Question 21')
    expect(view.find('[data-action="rename-conversation"], [data-action="continue"], [data-action="favorite-conversation"], #studio-prompt').exists()).toBe(false)
    await view.get('[data-action="export-conversation"]').trigger('click')
    await flushPromises()
    expect(http.get.mock.calls.some(([url, config]) => url === path + '/export' && config.responseType === 'blob')).toBe(true)
    expect(make).toHaveBeenCalledWith(expect.any(Blob))
    expect(click).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1100)
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:conversation')
    click.mockRestore()
    await view.get('[data-action="delete-conversation"]').trigger('click')
    expect(view.get('[role="dialog"]').text()).toContain('Mountain notes')
    expect(http.delete).not.toHaveBeenCalled()
    retired = true
    await view.get('[data-action="confirm-delete-conversation"]').trigger('click')
    await flushPromises()
    expect(http.delete.mock.calls[0][0]).toBe(path)
    expect(view.text()).not.toContain('Mountain notes')
    expect(view.text()).not.toContain('Answer 21')
    expect(http.get.mock.calls.some(([url]) => url.endsWith('/catalog'))).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('renames with a trimmed Unicode title and favorites the entire conversation without changing its revision', async () => {
    const view = await enter()
    await view.get('[data-action="rename-conversation"]').trigger('click')
    await view.get('#conversation-title').setValue(' 🌄'.repeat(81))
    expect(view.get('[data-action="confirm-rename"]').attributes('disabled')).toBeDefined()
    await view.get('#conversation-title').setValue('  New 🌄  ')
    http.patch.mockResolvedValueOnce(body({ ...first, title: 'New 🌄' }))
    await view.get('[data-action="confirm-rename"]').trigger('click')
    await flushPromises()
    expect(http.patch.mock.calls[0].slice(0, 2)).toEqual([path, { title: 'New 🌄' }])
    expect(view.get('[data-thread]').text()).toContain('New 🌄')
    http.patch.mockResolvedValueOnce(body({ ...first, title: 'New 🌄', favorite: true }))
    await view.get('[data-action="favorite-conversation"]').trigger('click')
    await flushPromises()
    expect(http.patch.mock.calls[1].slice(0, 2)).toEqual([path, { favorite: true }])
    await ask(view)
    expect(http.post.mock.calls[0][1].conversation_revision).toBe(21)
  })
  it('reloads the conversation and preserves unsent input on a concurrent change without resubmitting', async () => {
    const view = await enter()
    list = [{ ...first, revision: 22 }]
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 409, reason: 'WORKBENCH_CONVERSATION_CHANGED' })
    await ask(view)
    expect(view.get('[role="alert"]').text()).toContain(zh.workbench.error.conversationChanged)
    expect(view.get('[data-thread]').text()).toContain('Answer 22')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('Next question')
    expect(http.post).toHaveBeenCalledTimes(2)
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[2][1].conversation_revision).toBe(22)
  })
  it.each(['running', 'succeeded'])('keeps a %s unbilled reply alive across the previous expiry and a missing retained ID', async status => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1800).toISOString()
    const view = await enter()
    const pending = { ...turn(22), status, billing_status: 'pending', expires_at: expires }
    let ready = false
    const original = http.get.getMockImplementation()!
    http.get.mockImplementation(async (url, config) => url === '/workbench/jobs/turn-22'
      ? body(ready ? turn(22) : pending) : original(url, config))
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(pending))
    await ask(view)
    await view.get('#studio-prompt').setValue('unsent follow up')
    retired = true
    await vi.advanceTimersByTimeAsync(4200)
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(view.text()).not.toContain('Answer 21')
    expect(view.text()).not.toContain('Answer 22')
    expect(view.text()).not.toContain(first.title)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    list = [{ ...first, revision: 22, latest_job_id: 'turn-22', expires_at: new Date(Date.now() + 604800000).toISOString() }]
    ready = true
    retired = false
    await vi.advanceTimersByTimeAsync(4200)
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Answer 22')
    expect(view.get('[data-conversation="chat-1"]').text()).toContain(first.title)
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('unsent follow up')
    expect(view.find('[data-action="keep-chat-input"]').exists()).toBe(false)
    expect(view.text()).not.toContain('内容已过期')
    expect(http.post).toHaveBeenCalledTimes(2)
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[2][1]).toMatchObject({ conversation_id: first.id, conversation_revision: 22 })
  })
  it('does not reattach a delayed turn to a draft explicitly moved to a new conversation', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1000).toISOString()
    const view = await enter()
    const pending = { ...turn(22), status: 'running', billing_status: 'pending' }
    let ready = false
    const original = http.get.getMockImplementation()!
    http.get.mockImplementation(async (url, config) => url.endsWith('/jobs/turn-22')
      ? body(ready ? turn(22) : pending) : original(url, config))
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(pending))
    await ask(view)
    await view.get('#studio-prompt').setValue('unrelated new question')
    await vi.advanceTimersByTimeAsync(4200)
    await view.get('[data-action="keep-chat-input"]').trigger('click')
    list = [{ ...first, revision: 22, latest_job_id: 'turn-22' }]
    ready = true
    await vi.advanceTimersByTimeAsync(4200)
    await flushPromises()
    expect(view.find('[data-thread]').exists()).toBe(false)
    expect(view.get('[data-conversation="chat-1"]').text()).toContain(first.title)
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[2][1].prompt).toBe('unrelated new question')
    expect(http.post.mock.calls[2][1]).not.toHaveProperty('conversation_id')
  })
  it('accepts a newer detail response already in flight while a timer conceals the expired body', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1000).toISOString()
    const view = await enter()
    const original = http.get.getMockImplementation()!
    let finish!: (page: unknown) => void
    http.get.mockImplementation(async (url, config) => {
      if (url === path) return new Promise(resolve => { finish = resolve })
      if (url === base) return new Promise(() => {})
      return original(url, config)
    })
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(turn(22)))
    await ask(view)
    await vi.advanceTimersByTimeAsync(4100)
    expect(view.text()).not.toContain('Answer 21')
    finish(body({ conversation: { ...first, revision: 22, latest_job_id: 'turn-22' }, items: [turn(22)] }))
    await flushPromises()
    expect(view.get('[data-thread]').text()).toContain('Answer 22')
    expect(http.post).toHaveBeenCalledTimes(2)
  })
  it('continues a remote in-flight reply even when its initial status arrives after the header expires', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1000).toISOString()
    list[0].active_job_id = 'turn-22'
    const original = http.get.getMockImplementation()!
    let release!: (job: unknown) => void
    let reads = 0
    http.get.mockImplementation(async (url, config) => {
      if (url.endsWith('/jobs/turn-22')) {
        if (++reads === 1) return new Promise(resolve => { release = resolve })
        return body(turn(22))
      }
      return original(url, config)
    })
    const view = await enter()
    await vi.advanceTimersByTimeAsync(4100)
    expect(view.text()).not.toContain('Answer 21')
    release(body({ ...turn(22), status: 'running', billing_status: 'pending' }))
    await flushPromises()
    list = [{ ...first, revision: 22, latest_job_id: 'turn-22' }]
    await vi.advanceTimersByTimeAsync(4100)
    await flushPromises()
    expect(reads).toBe(2)
    expect(view.get('[data-conversation="chat-1"]').text()).toContain(first.title)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('rejects stale list snapshots after expiry and never revives an explicitly deleted conversation', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1000).toISOString()
    const view = await enter()
    await vi.advanceTimersByTimeAsync(4100)
    list = [{ ...first }]
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(view.text()).not.toContain(first.title)
    list = [{ ...first, revision: 22, latest_job_id: 'turn-22' }]
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(view.get('[data-conversation="chat-1"]').text()).toContain(first.title)
    if (!view.find('[data-thread]').exists()) await view.get('[data-conversation="chat-1"]').trigger('click')
    await flushPromises()
    await view.get('[data-action="delete-conversation"]').trigger('click')
    await view.get('[data-action="confirm-delete-conversation"]').trigger('click')
    await flushPromises()
    list = [{ ...first, revision: 23, latest_job_id: 'turn-23' }]
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(view.text()).not.toContain(first.title)
    expect(view.find('[data-thread]').exists()).toBe(false)
    expect(http.delete).toHaveBeenCalledTimes(1)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('forgets an expired conversation while leaving the unsent input available', async () => {
    vi.useFakeTimers({ toFake: ['Date','setInterval','clearInterval'] })
    list[0].expires_at = new Date(Date.now() + 1200).toISOString()
    const view = await enter()
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await ask(view)
    await vi.advanceTimersByTimeAsync(4100)
    finish(body(quote))
    await flushPromises()
    expect(view.text()).not.toContain('Answer 21')
    expect(view.text()).not.toContain('Mountain notes')
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('Next question')
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    await view.get('[data-action="keep-chat-input"]').trigger('click')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[1][1].prompt).toBe('Next question')
    expect(http.post.mock.calls[1][1]).not.toHaveProperty('conversation_id')
  })
  it('drops old messages from loaded text drafts and raw job input', async () => {
    const api = workbenchAPI(new AbortController().signal)
    const legacy = { ...job.input, messages: [{ role: 'assistant', text: 'Old reply' }], conversation_id: 'old', conversation_revision: 3 }
    http.get.mockResolvedValueOnce(body({ items: [{ kind: 'text', revision: 1, data: legacy }] }))
      .mockResolvedValueOnce(body({ ...job, input: legacy }))
    expect((await api.drafts()).items[0].data).toEqual(job.input)
    expect((await api.job(job.id)).input).not.toHaveProperty('messages')
  })
})

describe('limited retention of completed generations', () => {
  const limits = { ...storage, max_generations: 10, retention_days: 7, upload_retention_days: 30 }

  it('reminds the user to download before submitting and shows expiry and favorite limits on results', async () => {
    jobs = [job]
    http.get.mockImplementation(async url => {
      if (url.endsWith('/catalog')) return body({ storage: limits, options: choices, balance: 12 })
      if (url.endsWith('/jobs')) return body({ storage: limits, retained_generation_ids: [job.id], items: jobs, total: 1 })
      return get(url)
    })
    const view = await open()
    const notice = view.get('[data-retention="editor"]').text()
    expect(notice).toContain('务必下载保存')
    expect(notice).toContain('10 个会话')
    expect(notice).toContain('7 天')
    expect(view.get('.wb-job time').attributes('datetime')).toBe(job.expires_at)
    expect(view.get('[data-action="favorite"]').attributes('title')).toContain('收藏不会')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('[data-retention="editor"]').text()).toBe(notice)
    expect(http.post).toHaveBeenCalledTimes(2)
  })

  it('uses the server limits even in a disabled workspace and distinguishes uploaded files from results', async () => {
    app.cachedPublicSettings.creation_workbench_enabled = false
    const policy = { ...limits, max_generations: 6, retention_days: 4, upload_retention_days: 22 }
    http.get.mockImplementation(async url => {
      if (url.endsWith('/assets') || url.endsWith('/jobs')) return body({ storage: policy, items: [], total: 0, retained_generation_ids: [] })
      return get(url)
    })
    const view = await open(true)
    const history = view.get('[data-retention="history"]').text()
    for (const label of ['6 次', '4 天', '10 个会话', '完成时间', '多个文件', '失败', '取消', '收藏', '消费记录']) {
      expect(history).toContain(label)
    }
    await view.get('[data-panel="files"]').trigger('click')
    await flushPromises()
    const files = view.get('[data-retention="files"]').text()
    expect(files).toContain('22 天')
    expect(files).toContain('4 天')
    expect(files).toContain('6 次')
    expect(files).toContain('个人上传')
    expect(files).toContain('草稿')
    expect(http.get.mock.calls.some(([url]) => url === '/workbench/catalog')).toBe(false)
  })

  it('refreshes history and the asset shelf after completion and drops rotated images, including a favorite', async () => {
    vi.useFakeTimers({ toFake: ['setInterval','clearInterval'] })
    const old = { ...job, id: 'old', favorite: true, status: 'succeeded', text: 'rotated text', assets: [asset] }
    const latest = { ...job, id: 'new', text: 'available' }
    const uploaded = { ...asset, id: 'upload', name: 'user.webp', size: 2000000 }
    const retained = Array.from({ length: 9 }, (_, i) => 'still-' + i)
    const revoke = vi.fn()
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:old', revokeObjectURL: revoke }))
    let complete = false
    http.get.mockImplementation(async url => {
      if (url.endsWith('/catalog')) return body({ storage: limits, options: choices, balance: 12 })
      if (url.endsWith('/jobs')) return body({
        storage: limits, items: complete ? [latest] : [old, { ...latest, text: '', status: 'running' }], total: 11,
        retained_generation_ids: [...retained, complete ? latest.id : old.id]
      })
      if (url.endsWith('/assets')) return body({
        storage: limits, items: complete ? [uploaded] : [asset, uploaded], total: complete ? 1 : 2
      })
      if (url.endsWith('/jobs/new')) { complete = true; return body(latest) }
      return get(url)
    })
    const view = await open()
    expect(view.text()).toContain(old.text)
    const card = view.get('.wb-job')
    expect(card.get('.wb-caption small').text()).toBe('7 Bytes')
    expect(card.text().match(/到期/g)).toHaveLength(1)
    expect(card.get('.wb-expiry').text()).toContain('请及时下载')
    await view.get('[data-panel="files"]').trigger('click')
    await flushPromises()
    expect(view.get('.wb-caption small').text()).toMatch(/^7 Bytes · .+ 到期$/)
    expect(view.get('.wb-media img').attributes('src')).toBe('blob:old')
    await vi.advanceTimersByTimeAsync(4100)
    await flushPromises()
    const files = view.text()
    const released = revoke.mock.calls.map(([url]) => url)
    await view.get('[data-panel="create"]').trigger('click')
    expect(files).not.toContain(asset.name)
    expect(files).toContain(uploaded.name)
    expect(released).toContain('blob:old')
    expect(http.get.mock.calls.filter(([url]) => url === '/workbench/jobs')).toHaveLength(2)
    expect(http.get.mock.calls.filter(([url]) => url === '/workbench/assets')).toHaveLength(2)
    expect(view.text()).not.toContain(old.text)
    expect(view.text()).toContain(latest.text)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('invalidates an already-open result when an unfiltered server retention snapshot no longer contains it', async () => {
    let live = true
    http.get.mockImplementation(async url => {
      if (url.endsWith('/jobs')) return body({ storage: limits, retained_generation_ids: live ? [job.id] : [], items: [], total: 0 })
      return get(url)
    })
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.get('.wb-featured').text()).toContain(job.text)
    await view.get('[data-panel="history"]').trigger('click')
    await flushPromises()
    await view.get('[data-panel="create"]').trigger('click')
    expect(view.get('.wb-featured').text()).toContain(job.text)
    live = false
    await view.get('[data-panel="history"]').trigger('click')
    await flushPromises()
    await view.get('[data-panel="create"]').trigger('click')
    expect(view.find('.wb-featured').exists()).toBe(false)
  })

  it('removes expired text on an idle page without submitting any requests', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval','clearInterval'] })
    jobs = [{ ...job, expires_at: new Date(Date.now() + 3500).toISOString() }]
    const view = await open(true)
    expect(view.text()).toContain(job.text)
    await vi.advanceTimersByTimeAsync(4500)
    await flushPromises()
    expect(view.text()).not.toContain(job.text)
    expect(view.text()).toContain('已过期')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('explains a missing job and stops subsequent background queries', async () => {
    vi.useFakeTimers({ toFake: ['setInterval','clearInterval'] })
    jobs = [{ ...job, status: 'processing' }]
    http.get.mockImplementation(async url => {
      if (url.endsWith('/jobs/job-5')) throw { status: 404, message: 'private' }
      return get(url)
    })
    const view = await open(true)
    await vi.advanceTimersByTimeAsync(16000)
    await flushPromises()
    expect(http.get.mock.calls.filter(([url]) => url.endsWith('/jobs/job-5'))).toHaveLength(1)
    expect(view.get('[role="alert"]').text()).toContain('已过期')
    expect(view.text()).not.toContain('private')
    expect(view.text()).not.toContain(job.text)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('stops polling an active job once its retention deadline has passed', async () => {
    vi.useFakeTimers({ toFake: ['Date','setInterval','clearInterval'] })
    jobs = [{ ...job, status: 'processing', billing_status: 'pending', expires_at: new Date(Date.now() + 3000).toISOString() }]
    const view = await open(true)
    await vi.advanceTimersByTimeAsync(13000)
    expect(view.find('.wb-job').exists()).toBe(false)
    expect(http.get.mock.calls.some(([url]) => url.endsWith('/jobs/job-5'))).toBe(false)
  })
  it('drops an expired attachment and its open quote before charging', async () => {
    vi.useFakeTimers({ toFake: ['Date','setInterval','clearInterval'] })
    const file = { ...asset, size: 2000000, expires_at: new Date(Date.now() + 3000).toISOString() }
    http.get.mockImplementation(async url => url.endsWith('/assets')
      ? body({ items: [file], total: 1, storage: limits }) : get(url))
    const view = await open()
    await view.get('[data-kind="image"]').trigger('click')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="choose-asset"]').trigger('click')
    await flushPromises()
    await view.get('[data-asset="pic"]').trigger('click')
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(4100)
    finish(body(quote))
    await flushPromises()
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect(view.text()).not.toContain(file.name)
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/workbench/quote'])
  })
  it('evicts a missing preview instead of retrying it on every visit', async () => {
    http.get.mockImplementation(async url => {
      if (url.endsWith('/content')) throw { status: 404, message: 'private' }
      return get(url)
    })
    const view = await open(true)
    await view.get('[data-panel="files"]').trigger('click')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('已过期')
    expect(view.text()).not.toContain(asset.name)
    await view.get('[data-panel="history"]').trigger('click')
    await view.get('[data-panel="files"]').trigger('click')
    await flushPromises()
    expect(http.get.mock.calls.filter(([url]) => url.endsWith('/content'))).toHaveLength(1)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('shows expiry for a retired canvas node and never retries a missing ID', async () => {
    http.get.mockImplementation(async url => {
      if (url.endsWith('/drafts')) return body({ items: [{ kind: 'canvas', revision: 2, data: {
        name: 'Expired', edges: [], nodes: [{ id: 'node', x: 0, y: 0, kind: 'video', prompt: 'clip', jobId: job.id }]
      } }] })
      if (url.endsWith('/jobs/' + job.id)) throw { status: 404 }
      return get(url)
    })
    const view = await open()
    await view.get('[data-panel="canvas"]').trigger('click')
    for (let i = 0; i < 2; i++) {
      await view.get('[data-action="run-node"]').trigger('click')
      await flushPromises()
      expect(view.get('[role="alert"]').text()).toContain('已过期')
    }
    expect(http.get.mock.calls.filter(([url]) => url.endsWith('/jobs/' + job.id))).toHaveLength(1)
    expect(http.post).not.toHaveBeenCalled()
  })
})

describe('retrieval when the original group becomes unavailable', () => {
  it.each([
    ['video', 'zh', '原分组暂不可用', '恢复后会继续取回', '不会重新生成', '未能确认结果', '请勿重复提交', '联系支持'],
    ['audio', 'en', 'original group is temporarily unavailable', 'resume retrieval', 'without generating again',
      'could not confirm the result', 'Do not resubmit', 'contact support']
  ] as const)('changes the %s card from waiting to unconfirmed in %s without resubmitting',
    async (kind, locale, unavailable, resume, noRepeat, unconfirmed, stop, support) => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
      const error_code = 'WORKBENCH_GROUP_UNAVAILABLE'
      const waiting = { ...job, kind, operation: kind, status: 'processing', error_code, text: '' }
      jobs = [waiting]
      const view = await open(false, locale)
      await view.get('[data-kind="' + kind + '"]').trigger('click')
      const card = view.get('.wb-job')
      for (const text of [unavailable, resume, noRepeat]) expect(card.text()).toContain(text)
      expect(card.text()).not.toContain(error_code)
      expect(card.find('[data-action="retrieve"]').exists()).toBe(false)
      http.get.mockResolvedValueOnce(body({ ...waiting, status: 'unknown' }))
      await vi.advanceTimersByTimeAsync(4100)
      await flushPromises()
      for (const text of [unconfirmed, stop, support]) expect(card.text()).toContain(text)
      expect(card.text()).not.toContain(resume)
      expect(card.text()).not.toContain(error_code)
      expect(card.getComponent(RouterLinkStub).props('to')).toEqual({
        path: '/usage', query: { source: 'workbench', workbench_job_id: job.id }
      })
      expect(http.post).not.toHaveBeenCalled()
    })
  it('keeps ordinary processing and unknown messages unchanged without a group error', async () => {
    jobs = [{ ...job, status: 'processing' }, { ...job, id: 'another', status: 'unknown' }]
    const view = await open(true)
    expect(view.text()).toContain(zh.workbench.status.processing)
    expect(view.text()).toContain(zh.workbench.unknown)
    expect(view.text()).not.toContain('原分组')
  })
})

describe('retrieving a previously charged video', () => {
  const missing = {
    ...job, kind: 'video', operation: 'video', text: '', status: 'failed', error_code: 'WORKBENCH_MEDIA_UNAVAILABLE',
    input: { ...job.input, option_id: 'film' }, can_recover: true, actual_cost: 1.26
  }
  const processing = { ...missing, status: 'processing', error_code: undefined, can_recover: false }
  it.each(['pending', 'unknown'])('reminds the user about the short availability of %s retrieval', async billing_status => {
    jobs = [{ ...missing, billing_status }]
    const view = await open(true)
    expect(view.get('.wb-job').text()).toContain('15 分钟')
    expect(view.get('.wb-job').text()).not.toContain('24 小时')
  })

  it.each([true, false])('queries the original job without submitting a new generation (history only=%s)', async records => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    app.cachedPublicSettings.creation_workbench_enabled = !records
    jobs = [missing]
    const view = await open(records)
    if (!records) await view.get('[data-kind="video"]').trigger('click')
    const card = view.get('.wb-job')
    expect(card.text()).toContain('1.26')
    expect(card.text()).toContain('已结算')
    expect(card.text()).toContain('不再次生成')
    expect(card.text()).not.toContain(zh.workbench.reopen)
    expect(card.getComponent(RouterLinkStub).props('to')).toEqual({
      path: '/usage', query: { source: 'workbench', workbench_job_id: missing.id }
    })
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const retrieve = card.get('[data-action="retrieve"]')
    await Promise.all([retrieve.trigger('click'), retrieve.trigger('click')])
    expect(retrieve.attributes('disabled')).toBeDefined()
    expect(http.post.mock.calls).toEqual([['/workbench/jobs/job-5/recover', undefined, { signal: expect.any(AbortSignal) }]])
    finish(body(processing))
    await flushPromises()
    expect(card.text()).toContain(zh.workbench.status.processing)
    expect(card.find('[data-action="retrieve"]').exists()).toBe(false)
    http.get.mockResolvedValueOnce(body({
      ...processing, status: 'succeeded', assets: [{ ...asset, kind: 'video', name: 'original.mp4', mime: 'video/mp4' }]
    }))
    await vi.advanceTimersByTimeAsync(4100)
    await flushPromises()
    expect(http.get.mock.calls.some(([url]) => url === '/workbench/jobs/job-5')).toBe(true)
    expect(card.text()).toContain('original.mp4')
    expect(http.post).toHaveBeenCalledTimes(1)
  })
  it.each([false, undefined])('does not infer retrieval availability from the status or error code (flag=%s)', async flag => {
    jobs = [{ ...missing, can_recover: flag }]
    const view = await open()
    await view.get('[data-kind="video"]').trigger('click')
    const card = view.get('.wb-job')
    expect(card.find('[data-action="retrieve"]').exists()).toBe(false)
    expect(card.text()).toContain('重新生成将另行计费')
    expect(card.text()).toContain('1.26')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('keeps the bill and original task when retrieval fails or returns an unrelated ID', async () => {
    jobs = [missing]
    const view = await open(true)
    http.post.mockRejectedValueOnce({ status: 404, message: 'private' })
      .mockResolvedValueOnce(body({ ...processing, id: 'different' }))
    for (let n = 0; n < 2; n++) {
      await view.get('[data-action="retrieve"]').trigger('click')
      await flushPromises()
      expect(view.get('.wb-job').text()).toContain('取回未确认')
      expect(view.get('.wb-job').text()).toContain('1.26')
      expect(view.text()).not.toContain('private')
      expect(view.text()).not.toContain('different')
    }
  })
  it('shows the original result and receipt when opening a recoverable canvas node', async () => {
    http.get.mockImplementation(async url => {
      if (url === '/workbench/drafts') return body({ items: [{ kind: 'canvas', revision: 1, data: {
        name: 'Clip', edges: [], nodes: [{ id: 'node', x: 0, y: 0, kind: 'video', prompt: 'video', jobId: missing.id }]
      } }] })
      if (url === '/workbench/jobs/' + missing.id) return body(missing)
      return get(url)
    })
    const view = await open()
    await view.get('[data-panel="canvas"]').trigger('click')
    await view.get('[data-action="run-node"]').trigger('click')
    await flushPromises()
    const dialog = view.get('[role="dialog"]')
    expect(dialog.text()).toContain('1.26')
    expect(http.post).not.toHaveBeenCalled()
    http.post.mockResolvedValueOnce(body(processing))
    await dialog.get('[data-action="retrieve"]').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain(zh.workbench.status.processing)
    expect(http.post.mock.calls[0][0]).toBe('/workbench/jobs/job-5/recover')
  })
})

describe('workbench access and private history', () => {
  it.each([
    ['WORKBENCH_OUTCOME_UNKNOWN', 'outcome', 'unknown'],
    ['WORKBENCH_MEDIA_UNAVAILABLE', 'media', 'failed'],
    ['WORKBENCH_NO_OUTPUT', 'noOutput', 'failed'],
    ['WORKBENCH_GENERATION_FAILED', 'generation', 'failed'],
    ['WORKBENCH_TRUNCATED', 'truncated', 'succeeded'],
    ['WORKBENCH_BUSY', 'busy', 'failed'],
    ['WORKBENCH_UNAVAILABLE', 'outage', 'failed'],
    ['WORKBENCH_OPTION_UNAVAILABLE', 'unavailable', 'failed'],
    ['WORKBENCH_INVALID_INPUT', 'invalid', 'failed'],
    ['WORKBENCH_QUOTE_CHANGED', 'quoteChanged', 'failed']
  ] as const)('explains %s, shows only settled successes and links only the matching bill', async (code, message, status) => {
    jobs = [{ ...job, error_code: code, status, text: 'partial' }]
    const view = await open(true)
    expect(view.text()).toContain(zh.workbench.error[message])
    expect(view.text().includes('partial')).toBe(status === 'succeeded')
    expect(view.text()).not.toContain(code)
    expect(view.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toContainEqual({
      path: '/usage', query: { source: 'workbench', workbench_job_id: 'job-5' }
    })
    expect(http.post).not.toHaveBeenCalled()
  })
  it('does not display unknown error codes received with a job', async () => {
    jobs = [{ ...job, status: 'failed', error_code: 'internal.message' }]
    const view = await open(true)
    expect(view.text()).not.toContain('internal.message')
    expect(view.text()).toContain(zh.workbench.jobFailed)
  })
  it.each([true, false])('blocks disabled and simple-mode creation (simple=%s)', async simple => {
    auth.isSimpleMode = simple
    app.cachedPublicSettings.creation_workbench_enabled = simple
    const view = await open()
    expect(view.find('#studio-prompt').exists()).toBe(false)
    expect(http.get).not.toHaveBeenCalled()
    expect(view.findComponent(RouterLinkStub).props('to')).toBe('/profile/creations')
  })
  it('keeps disabled records readable and requires explicit deletion', async () => {
    app.cachedPublicSettings.creation_workbench_enabled = false
    jobs = [{ ...job, text: '<img src=x onerror=alert(1)>' }]
    const view = await open(true)
    expect(http.get.mock.calls.some(([url]) => url === '/workbench/catalog')).toBe(false)
    expect(view.text()).toContain('<img src=x')
    expect(view.find('img').exists()).toBe(false)
    expect(view.find('#studio-prompt').exists()).toBe(false)
    await view.get('[data-action="delete-job"]').trigger('click')
    expect(http.delete).not.toHaveBeenCalled()
    await view.get('[data-action="confirm-delete"]').trigger('click')
    expect(http.delete.mock.calls[0][0]).toBe('/workbench/jobs/job-5')
  })
  it('drops old results, prompts and quotes when the login changes', async () => {
    jobs = [job]
    const view = await open()
    await view.get('#studio-prompt').setValue('private')
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.get('#studio-prompt').attributes('readonly')).toBeDefined()
    jobs = []
    auth.sessionIdentity = 'b'
    await flushPromises()
    finish(body(quote))
    await flushPromises()
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('')
    expect(view.text()).not.toContain('a real answer')
  })

  it.each([false, true])('hides all private data after a cross-tab login (records=%s)', async records => {
    jobs = [job]
    const view = await open(records)
    expect(view.text()).toContain('a real answer')
    advanceStoredLogin()
    window.dispatchEvent(new Event('storage'))
    await flushPromises()
    expect(view.text()).not.toContain('a real answer')
    expect(view.find('#studio-prompt').exists()).toBe(false)
  })

  it('offers a copy of unsent text only to the same account after shutdown', async () => {
    const view = await open()
    await view.get('#studio-prompt').setValue('private notes')
    app.cachedPublicSettings.creation_workbench_enabled = false
    await flushPromises()
    expect(view.find('[data-action="quote"]').exists()).toBe(false)
    expect((view.get('textarea[readonly]').element as HTMLTextAreaElement).value).toContain('private notes')
    auth.sessionIdentity = 'b'
    await flushPromises()
    expect(view.find('textarea').exists()).toBe(false)
  })

  it('safely handles disabled errors and never prints server-provided messages', async () => {
    http.post.mockRejectedValueOnce({ status: 403, reason: 'WORKBENCH_DISABLED', message: 'sensitive upstream' })
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.find('[data-action="quote"]').exists()).toBe(false)
    expect(view.text()).not.toContain('sensitive upstream')
  })
})

describe('catalog pricing and linked specifications', () => {
  const name = 'Long-model-variant-with-a-really-long-version-number-in-its-name'
  const film = {
    ...option, id: 'v', kind: 'video', operation: 'video', model: name, unit: 'second', unit_price: 99,
    fields: [
      { key: 'duration', type: 'number', min: 1, max: 12, step: 1, default: 4 },
      { key: 'resolution', type: 'select', options: ['720p', '1080p', '4K'], default: '720p' }
    ],
    video_specs: [
      { resolution: '720p', min_seconds: 2, max_seconds: 3, unit: 'second', unit_price: 0.13 },
      { resolution: '720p', min_seconds: 6, max_seconds: 7, unit: 'second', unit_price: 0.31 },
      { resolution: '1080p', min_seconds: 7, max_seconds: 9, unit: 'request', unit_price: 1.21 }
    ]
  }
  function catalog(options: unknown[], balance = 12) {
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({ storage, balance, options }) : get(url))
  }
  it.each([
    ['zh', 'token chat', { ...option, unit: 'million_tokens', input_unit_price: 0.96, output_unit_price: 2.88 }, ''],
    ['en', 'chat without a unit', option, ''],
    ['en', 'per-request chat', { ...option, unit: 'request' }, ''],
    ['zh', 'speech', { ...choices[3], unit: 'million_chars' }, ''],
    ['en', 'audio', { ...choices[3], operation: 'audio', unit: 'second' }, ''],
    ['zh', 'image', { ...choices[2], operation: 'image', unit: 'image', inputs: [] }, ''],
    ['zh', 'per-second video', film, '720p'],
    ['en', 'per-request video', film, '1080p']
  ] as const)('shows the quoted hold when recovering a lost receipt for %s %s', async (locale, _case, entry, resolution) => {
    catalog([entry])
    // The quote is priced against a fresh catalog but carries no billing unit.
    http.post.mockResolvedValueOnce(body({ ...quote, reservation_cost: 1.25 })).mockRejectedValueOnce({ status: 0 })
    const view = await open(false, locale)
    if (resolution) await view.get('[data-resolution="' + resolution + '"]').trigger('click')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    const dialog = view.get('[role="dialog"]')
    const hint = dialog.get('[data-charge-limit] + small').text()
    expect(hint).not.toMatch(/时长|duration/i)
    expect(hint).toBe((locale === 'zh' ? zh : en).workbench.holdHint)
    expect(dialog.get('[data-charge-limit]').text()).toContain('1.25')
    if (resolution) expect(dialog.text()).toContain(resolution)
    expect(dialog.get<HTMLButtonElement>('[data-action="confirm"]').element.disabled).toBe(false)
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/workbench/quote', '/workbench/jobs'])
  })
  it.each([undefined, 0.02])('combines an identical estimate and ceiling once with reservation %s', async reservation_cost => {
    http.post.mockResolvedValueOnce(body({ ...quote, reservation_cost, balance: 129.123456789 })).mockRejectedValueOnce({ status: 0 })
    catalog([option], 129.123456789)
    const view = await open()
    expect(view.get('.wb-wallet').text()).toContain('129.1235')
    expect(view.get('.wb-wallet').text()).not.toContain('129.123456789')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    const dialog = view.get('[role="dialog"]')
    expect(dialog.text().match(/0\.02/g)).toHaveLength(1)
    expect(dialog.text()).toContain('暂估费用 · 本次扣费上限')
    expect(dialog.text()).toContain('余额需覆盖')
    expect(dialog.text()).toContain('重新报价')
    expect(dialog.text()).toContain('129.1235')
    expect(dialog.text()).not.toContain('129.123456789')
  })
  it('shows significant small balances and never rounds the quote cap to the wallet precision', async () => {
    catalog([option], 0.00000007262)
    const view = await open()
    expect(view.get('.wb-wallet').text()).toContain('0.00000007262')
    http.post.mockResolvedValueOnce(body({ ...quote, estimated_cost: 0.0000123456, reservation_cost: 0.0012345678 })).mockRejectedValueOnce({ status: 0 })
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    const dialog = view.get('[role="dialog"]')
    expect(dialog.text()).toContain('0.0000123456')
    expect(dialog.get('[data-charge-limit]').text()).toContain('本次扣费上限')
    expect(dialog.get('[data-charge-limit]').text()).toContain('0.0012345678')
  })
  it('distinguishes directional text prices including zero, preserves model names and labels group counts', async () => {
    catalog([{ ...option, model: name, input_unit_price: 0, output_unit_price: 1.36, unit: 'million_tokens', unit_price: 88 },
      { ...option, id: 'r', model: 'two' }, { ...option, id: 'g', group_id: 8, group_name: 'Solo' }])
    const view = await open()
    expect(view.get('[data-group-id="7"]').text()).toContain('2 种可用配置')
    expect(view.get('[data-group-id="8"]').text()).toContain('Solo')
    const model = view.get('#studio-model')
    expect(model.text()).toBe(name)
    expect(model.get('[title]').attributes('title')).toBe(name)
    const rate = view.get('[data-active-rate]').text()
    expect(rate).toContain('输入')
    expect(rate).toContain('输出')
    expect(rate).toContain('1.36')
    expect(rate).toContain('0.00')
    expect(rate).not.toContain('88.00')
  })
  it('tracks reference-video audio pricing including a zero reference rate', async () => {
    const video = { ...asset, id: 'video', kind: 'video', name: 'v.mp4', mime: 'video/mp4' }
    http.get.mockImplementation(async url => {
      if (url.endsWith('/assets')) return body({ items: [video], total: 1, storage })
      if (url.endsWith('/catalog')) return body({ storage, balance: 1, options: [{
        ...option, kind: 'audio', operation: 'audio', fields: [], unit: 'second', unit_price: 0.56,
        reference_video_unit_price: 0, inputs: [{ kind: 'video', role: 'reference_video', required: false, max_count: 1 }]
      }] })
      return get(url)
    })
    const view = await open()
    expect(view.get('[data-active-rate]').text()).toContain('0.56')
    await view.get('[data-action="choose-asset"]').trigger('click')
    await flushPromises()
    await view.get('[data-asset="video"]').trigger('click')
    expect(view.get('[data-active-rate]').text()).toContain('参考视频')
    expect(view.get('[data-active-rate]').text()).toContain('0.00')
    expect(view.get('[data-active-rate]').text()).not.toContain('0.56')
    await view.get('.wb-slot [aria-label="' + zh.workbench.detach + '"]').trigger('click')
    expect(view.get('[data-active-rate]').text()).toContain('0.56')
  })
  it('offers only priced seconds for the selected resolution and never changes it when choosing duration', async () => {
    catalog([film])
    const view = await open()
    const duration = view.findAllComponents(Select).find(s => s.props('id') === 'studio-duration')!
    expect(duration.props('options').map(item => item.value)).toEqual([2,3,6,7])
    expect(duration.props('modelValue')).toBe(3)
    expect(view.find('[data-resolution="4K"]').exists()).toBe(false)
    expect(view.get('[data-active-rate]').text()).toContain('0.13')
    await view.get('[data-resolution="1080p"]').trigger('click')
    expect(duration.props('modelValue')).toBe(7)
    expect(duration.props('options').map(item => item.value)).toEqual([7,8,9])
    expect(view.get('[data-active-rate]').text()).toContain('1.21')
    expect(view.get('[data-active-rate]').text()).toContain('/ 次')
    expect(view.get('[data-active-rate]').text()).toContain('1080p')
    duration.vm.$emit('change', 6)
    await flushPromises()
    expect(duration.props('modelValue')).toBe(7)
    expect(view.get('[data-resolution="1080p"]').attributes('aria-pressed')).toBe('true')
    await view.get('[data-resolution="720p"]').trigger('click')
    expect(duration.props('options').map(item => item.value)).toEqual([2,3,6,7])
    duration.vm.$emit('change', 6)
    await flushPromises()
    expect(view.get('[data-resolution="720p"]').attributes('aria-pressed')).toBe('true')
    expect(view.get('[data-active-rate]').text()).toContain('0.31')
    expect(view.get('[data-active-rate]').text()).toContain('/ 秒')
    expect(view.get('[data-active-rate]').text()).toContain('6 秒')
    expect(view.findAll('[data-video-tier]')).toHaveLength(3)
    await view.get('#studio-prompt').setValue('video')
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[0][1].parameters).toEqual({ resolution: '720p', duration: 6 })
  })
  it('compares mixed video units independently and keeps a single tier compact', async () => {
    catalog([{ ...film, video_specs: [film.video_specs[0]] }, { ...film, id: 'v2', model: 'Video B' }])
    const view = await open()
    expect(view.find('[data-video-tier]').exists()).toBe(false)
    expect(view.get('[data-active-rate]').text()).toContain('0.13')
    await view.get('[data-action="compare"]').trigger('click')
    const rates = view.get('.wb-compare').text()
    expect(rates).toContain('0.13')
    expect(rates).toContain('0.31')
    expect(rates).toContain('1.21')
    expect(rates).toContain('/ 秒')
    expect(rates).toContain('/ 次')
    expect(rates).not.toContain('99.00')
  })
})

describe('workbench creation', () => {
  it('keeps current settings visible in the compact toggle and preserves each prompt on mode changes', async () => {
    const view = await open()
    const button = view.get('[aria-controls="studio-controls"]')
    expect(button.text()).not.toContain('Blue')
    expect(view.get('.wb-toolbar').text()).toContain('Blue')
    expect(view.get('.wb-toolbar').text()).not.toContain('same')
    expect(button.text()).toContain('same')
    expect(button.attributes('aria-expanded')).toBe('false')
    await button.trigger('click')
    expect(button.attributes('aria-expanded')).toBe('true')
    await view.get('#studio-prompt').setValue('draft')
    await view.get('[data-kind="video"]').trigger('click')
    expect(button.attributes('aria-expanded')).toBe('false')
    await view.get('[data-kind="text"]').trigger('click')
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('draft')
    expect(view.find('select').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })
  it('keeps revoked input copyable and requires an explicit new option before quoting', async () => {
    const view = await open()
    await view.get('#studio-prompt').setValue('private draft')
    http.get.mockResolvedValueOnce(body({ storage, balance: 12, options: [] }))
    await view.get('[data-action="reload-catalog"]').trigger('click')
    await flushPromises()
    const copy = view.get<HTMLTextAreaElement>('#studio-prompt')
    expect(copy.element.value).toBe('private draft')
    expect(copy.element.readOnly).toBe(false)
    expect(view.get<HTMLButtonElement>('[data-action="quote"]').element.disabled).toBe(true)
    await copy.trigger('keydown', { key: 'Enter' })
    expect(http.post).not.toHaveBeenCalled()
    http.get.mockResolvedValueOnce(body({ storage, balance: 12, options: [choices[1]] }))
    await view.get('[data-action="reload-catalog"]').trigger('click')
    await flushPromises()
    expect(view.get<HTMLButtonElement>('[data-action="quote"]').element.disabled).toBe(true)
    expect(view.get('[role="alert"]').text()).toContain(zh.workbench.error.unavailable)
    await view.get('[data-group-id="8"]').trigger('click')
    await flushPromises()
    expect(view.get<HTMLButtonElement>('[data-action="quote"]').element.disabled).toBe(false)
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('private draft')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('warns about changed field choices and resets values that are no longer permitted', async () => {
    const view = await open()
    await view.get('#studio-prompt').setValue('draft')
    await view.get('#studio-max_tokens').setValue('400')
    http.get.mockResolvedValueOnce(body({ storage, balance: 12, options: [
      { ...option, fields: [{ ...option.fields[0], max: 100, default: 50 }] }
    ] }))
    await view.get('[data-action="reload-catalog"]').trigger('click')
    await flushPromises()
    expect(view.get<HTMLInputElement>('#studio-max_tokens').element.value).toBe('50')
    expect(view.text()).toContain('可用参数已更新')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('separates the estimate from the amount charged after settlement', async () => {
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('.wb-job').text()).not.toContain('0.02')
    expect(view.get('.wb-job').text()).not.toContain('实扣')
    await view.get('[data-action="turn-detail"]').trigger('click')
    expect(view.get('.wb-turn-detail').text()).toContain('实扣')
    expect(view.get('.wb-turn-detail').text()).toContain('0.03')
  })
  it.each(['audio', 'video'])('distinguishes a temporary %s hold from cost when funds are insufficient', async kind => {
    http.post.mockResolvedValueOnce(body({ ...quote, estimated_cost: 0.02, reservation_cost: 1.25, affordable: false }))
    const view = await open()
    await view.get('[data-kind="' + kind + '"]').trigger('click')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    const warning = view.get('[role="alert"]')
    expect(warning.text()).toContain(zh.workbench.error.insufficient)
    expect(warning.text()).toContain('1.25')
    expect(warning.text()).toContain(zh.workbench.ceiling)
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(1)
  })
  it('shows readable speech languages while preserving the upstream code', async () => {
    const view = await open()
    await view.get('[data-kind="audio"]').trigger('click')
    const language = view.findAllComponents(Select).find(s => s.props('id') === 'studio-language')!
    expect(language.props('options')).toEqual([{ label: '中文', value: 'zh' }, { label: 'English', value: 'en' }])
    language.vm.$emit('update:modelValue', 'en')
    await view.get('#studio-prompt').setValue('Brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[0][1].parameters.language).toBe('en')
    expect(http.post.mock.calls[1][1].parameters.language).toBe('en')
    expect(view.get('#studio-language').text()).toContain('English')
  })
  it('keeps illustrated scene prompts editable, without pretending examples are generated assets', async () => {
    const view = await open()
    await view.get('[data-kind="video"]').trigger('click')
    const shots = view.findAll('[data-scene]')
    expect(shots).toHaveLength(3)
    await shots[2].trigger('click')
    const input = view.get('#studio-prompt')
    expect((input.element as HTMLTextAreaElement).value).toBe(zh.workbench.sample.video3)
    await input.setValue('custom scene')
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[0][1]).toMatchObject({ prompt: 'custom scene', assets: [] })
    await flushPromises()
    expect(http.post).toHaveBeenCalledTimes(2)
  })

  it('carries a real text result into a speech request with a separate quote', async () => {
    jobs = [job]
    const view = await open()
    await view.get('[data-reuse="tts"]').trigger('click')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe(job.text)
    expect(view.get('[data-kind="audio"]').attributes('aria-pressed')).toBe('true')
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[0][1].option_id).toBe('speech')
    await flushPromises()
    expect(http.post).toHaveBeenCalledTimes(2)
  })

  it('preserves the identity of a request when the quote is no longer valid', async () => {
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 409, reason: 'WORKBENCH_QUOTE_CHANGED' })
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('brief')
    expect(view.get('[role="alert"]').text()).toContain(zh.workbench.error.quoteChanged)
    expect(localStorage.length).toBe(0)
    expect(http.post).toHaveBeenCalledTimes(2)
  })
  it('switches same-name options across groups without leaking old fields', async () => {
    const view = await open()
    await view.get('[data-group-id="8"]').trigger('click')
    await flushPromises()
    await view.get('#studio-prompt').setValue('  brief  ')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[0][1]).toEqual({ option_id: 'second', prompt: 'brief', parameters: {}, assets: [] })
    expect(view.find('select').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(2)
  })

  it('does not reopen a quote when its editor was left during a slow request', async () => {
    let finish!: (value: unknown) => void
    http.post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await view.get('[data-panel="history"]').trigger('click')
    finish(body(quote))
    await flushPromises()
    expect(view.find('[data-action="confirm"]').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(1)
  })

  it('validates numeric steps and Unicode lengths before requesting a quote', async () => {
    const view = await open()
    await view.get('[data-kind="video"]').trigger('click')
    await view.get('#studio-prompt').setValue('brief')
    await view.get('#studio-duration').setValue('3')
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    await view.get('[data-kind="audio"]').trigger('click')
    await view.get('#studio-prompt').setValue('🌿'.repeat(4000))
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeUndefined()
    await view.get('#studio-prompt').setValue('🌿'.repeat(4001))
    expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('uploads real multipart data, previews authenticated images and releases object URLs', async () => {
    const original = { create: URL.createObjectURL, revoke: URL.revokeObjectURL }
    URL.createObjectURL = vi.fn().mockReturnValue('blob:owned')
    URL.revokeObjectURL = vi.fn()
    try {
      const view = await open()
      await view.get('[data-panel="files"]').trigger('click')
      await flushPromises()
      expect(view.get('.wb-media img').attributes('src')).toBe('blob:owned')
      const call = http.get.mock.calls.find(([url]) => url.endsWith('/content'))
      expect(call?.[1]).toMatchObject({ responseType: 'blob', signal: expect.any(AbortSignal) })
      const input = view.get('input[type="file"]')
      const file = new File(['image'], 'file.png', { type: 'image/png' })
      http.post.mockResolvedValueOnce(body(asset))
      Object.defineProperty(input.element, 'files', { value: [file] })
      await input.trigger('change')
      await flushPromises()
      expect(http.post.mock.calls[0][0]).toBe('/workbench/assets')
      expect(http.post.mock.calls[0][1].get('file')).toBe(file)
      await view.get('[data-panel="create"]').trigger('click')
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:owned')
    } finally {
      URL.createObjectURL = original.create
      URL.revokeObjectURL = original.revoke
    }
  })
  it.each([
    ['text','first', { max_tokens: 300 }],
    ['image','photo', { size: 'auto' }],
    ['audio','speech', { voice: 'one', language: 'zh' }],
    ['video','film', { duration: 4 }]
  ] as const)('submits one %s intent with the server capability', async (kind, id, parameters) => {
    const view = await open()
    await view.get('[data-kind="' + kind + '"]').trigger('click')
    await view.get('#studio-prompt').setValue('brief')
    if (kind === 'image') {
      expect(view.get('[data-action="quote"]').attributes('disabled')).toBeDefined()
      await view.get('[data-action="choose-asset"]').trigger('click')
      await flushPromises()
      await view.get('[data-asset="pic"]').trigger('click')
    }
    const payload = { option_id: id, prompt: 'brief', parameters, assets: kind === 'image' ? [{ id: 'pic', role: 'image' }] : [] }
    const send = view.get('[data-action="quote"]')
    await Promise.all([send.trigger('click'), send.trigger('click')])
    await flushPromises()
    expect(http.post.mock.calls[0].slice(0,2)).toEqual(['/workbench/quote', payload])
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(2)
    expect(http.post.mock.calls[1].slice(0,2)).toEqual(['/workbench/jobs', { ...payload, quote_id: 'q' }])
    expect(http.post.mock.calls[1][2].headers['Idempotency-Key']).toBeTruthy()
    expect(view.text()).toContain('a real answer')
  })
  it('retries uncertain delivery with the identical request and key', async () => {
    http.post.mockResolvedValueOnce(body(quote)).mockRejectedValueOnce({ status: 0 })
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    await view.get('[data-action="confirm"]').trigger('click')
    await flushPromises()
    expect(http.post.mock.calls[2]).toEqual(http.post.mock.calls[1])
  })
  it.each([{ affordable: false }, { expires_at: '2020-01-01T00:00:00Z' }])('blocks stale or unaffordable quotes %j', async delta => {
    http.post.mockResolvedValueOnce(body({ ...quote, ...delta }))
    const view = await open()
    await view.get('#studio-prompt').setValue('brief')
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('[role="alert"]').text()).toContain(delta.affordable === false
      ? zh.workbench.error.insufficient : zh.workbench.error.quoteChanged)
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('brief')
    expect(http.post).toHaveBeenCalledTimes(1)
  })
  it('polls an existing job without exposing a partial answer or resending prior messages', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    jobs = [{ ...job, text: 'partial', status: 'running', progress_chars: 123 }]
    const view = await open()
    expect(view.get('[data-text-progress]').text()).toContain('已生成 123 字，结算后可查看')
    expect(view.html()).not.toContain('partial')
    expect(view.find('[data-action="continue"], [data-reuse]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(view.find('[data-text-progress]').exists()).toBe(false)
    expect(view.text()).toContain('a real answer')
    expect(http.post).not.toHaveBeenCalled()
    await view.get('#studio-prompt').setValue('next')
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[0][1]).not.toHaveProperty('messages')
  })
  it('keeps unsaved work after a draft conflict', async () => {
    http.put.mockRejectedValueOnce({ status: 409, reason: 'WORKBENCH_DRAFT_CONFLICT' })
    const view = await open()
    await view.get('#studio-prompt').setValue('my copy')
    await view.get('[data-action="save-draft"]').trigger('click')
    await flushPromises()
    expect(http.put.mock.calls[0][1]).toMatchObject({ revision: 0, data: { prompt: 'my copy' } })
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toBe('my copy')
    expect(view.find('[role="alert"]').exists()).toBe(true)
  })
})

describe('studio tools and canvas', () => {
  it('keeps only a private file reference in custom role avatars', async () => {
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="roles"]').trigger('click')
    await view.get('#role-name').setValue('R')
    await view.get('#role-direction').setValue('Simple.')
    const picker = view.get('#role-avatar')
    const image = new File(['image'], 'my.png', { type: 'image/png' })
    Object.defineProperty(picker.element, 'files', { value: [image] })
    http.post.mockResolvedValueOnce(body(asset))
    http.put.mockImplementation(async (_url, { data }) => body({ kind: 'roles', revision: 1, data }))
    await picker.trigger('change')
    await flushPromises()
    await view.get('[data-action="save-role"]').trigger('click')
    expect(http.put.mock.calls[0][1].data.items[0]).toMatchObject({ avatar: 'pic', name: 'R' })
    expect(http.post).toHaveBeenCalledTimes(1)
  })
  it('waits for settlement before enabling the plan in the media editor without auto-submitting', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="agent"]').trigger('click')
    await view.get('#agent-brief').setValue('At the seaside')
    await view.get('[data-target="video"]').trigger('click')
    await view.get('[data-action="plan"]').trigger('click')
    expect(http.post).not.toHaveBeenCalled()
    http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body({ ...job, text: 'unpaid', billing_status: 'pending' }))
    await view.get('[data-action="quote"]').trigger('click')
    await flushPromises()
    expect(view.html()).not.toContain('unpaid')
    await view.get('[data-panel="tools"]').trigger('click')
    expect(view.get('[data-action="apply-plan"]').attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    await view.get('[data-action="apply-plan"]').trigger('click')
    expect(view.get('[data-kind="video"]').attributes('aria-pressed')).toBe('true')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toContain('a real answer')
    expect(http.post).toHaveBeenCalledTimes(2)
  })

  it('applies template-specific constraints and a custom workflow step', async () => {
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="poster"]').trigger('click')
    await view.get('#tool-brief').setValue('Zoo')
    await view.get('[data-step="0"]').setValue('Keep a blank corner')
    await view.get('[data-action="stage-tool"]').trigger('click')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toContain('Keep a blank corner')
  })

  it('allows model selection in template prompts that are not bound to a contributor', async () => {
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="deck"]').trigger('click')
    await view.get('#tool-brief').setValue('Markets')
    await view.get('[data-action="stage-tool"]').trigger('click')
    await view.get('[data-group-id="8"]').trigger('click')
    await flushPromises()
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[0][1].option_id).toBe('second')
  })

  it('offers setup links without reading keys or sending a generation', async () => {
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="connections"]').trigger('click')
    await view.get('#studio-app-search').setValue('Codex')
    expect(view.findAll('[data-connection]')).toHaveLength(1)
    expect(view.text()).toContain('Responses')
    expect(view.findAllComponents(RouterLinkStub).some(link => link.props('to') === '/keys')).toBe(true)
    expect(http.get.mock.calls.every(([url]) => url.startsWith('/workbench/'))).toBe(true)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('filters loaded files by name without requesting any external resource', async () => {
    const view = await open()
    await view.get('[data-panel="files"]').trigger('click')
    await flushPromises()
    expect(view.text()).toContain(asset.name)
    await view.get('#studio-file-search').setValue('never')
    expect(view.text()).not.toContain(asset.name)
  })

  it('prepares a chosen template without submitting it', async () => {
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="poster"]').trigger('click')
    await view.get('#tool-brief').setValue('Spring market')
    await view.get('[data-action="stage-tool"]').trigger('click')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toContain('Spring market')
    expect(http.post).not.toHaveBeenCalled()
  })
  it('saves a private role and sends only the reviewed prompt', async () => {
    http.put.mockImplementation(async (_url, { data }) => body({ kind: 'roles', revision: 1, data }))
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="roles"]').trigger('click')
    await view.get('#role-name').setValue('My editor')
    await view.get('#role-direction').setValue('Check dates and units.')
    await view.get('[data-action="save-role"]').trigger('click')
    await flushPromises()
    expect(http.put.mock.calls[0][0]).toBe('/workbench/drafts/roles')
    await view.get('#role-search').setValue('My editor')
    expect(view.findAll('[data-role]')).toHaveLength(1)
    await view.get('[data-action="stage-role"]').trigger('click')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toContain('Check dates and units.')
    expect(http.post).not.toHaveBeenCalled()
  })
  it.each([
    ['failed', 'not_charged', true],
    ['cancelled', 'not_charged', true],
    ['failed', 'pending', false],
    ['unknown', 'unknown', false]
  ] as const)('keeps completed contributors while handling a %s, %s task', async (status, billing_status, retryable) => {
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({
      storage, balance: 12, options: [option, { ...option, id: 'other', model: 'other-text' }, { ...option, id: 'third', model: 'third-text' }]
    }) : get(url))
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="team"]').trigger('click')
    await view.get('#team-question').setValue('Compare')
    for (let i = 0; i < 2; i++) {
      http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body(i
        ? { ...job, id: 'second-result', text: '', status, billing_status } : job))
      await view.findAll('[data-action="ask"]')[i].trigger('click')
      await view.get('[data-action="quote"]').trigger('click')
      await flushPromises()
      await view.get('[data-panel="tools"]').trigger('click')
    }
    const buttons = view.findAll<HTMLButtonElement>('[data-action="ask"]')
    expect(buttons[0].element.disabled).toBe(true)
    expect(buttons[1].element.disabled).toBe(!retryable)
    expect(view.get<HTMLButtonElement>('[data-action="add-contributor"]').element.disabled).toBe(true)
    expect(view.text()).toContain(job.text)
    expect(view.text()).toContain(zh.workbench.billing[billing_status])
    if (retryable) {
      await buttons[1].trigger('click')
      expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('Compare')
      await view.get('[data-action="quote"]').trigger('click')
      await flushPromises()
      expect(http.post.mock.calls[4][0]).toBe('/workbench/quote')
      expect(http.post.mock.calls[4][1].option_id).toBe('other')
    }
    expect(http.post).toHaveBeenCalledTimes(retryable ? 6 : 4)
  })
  async function answerTeam(answers: string[]) {
    http.get.mockImplementation(async url => url.endsWith('/catalog') ? body({
      storage, balance: 12, options: [option, { ...option, id: 'other', model: 'other-text' }]
    }) : get(url))
    const view = await open()
    await view.get('[data-panel="tools"]').trigger('click')
    await view.get('[data-tool="team"]').trigger('click')
    await view.get('#team-question').setValue('Compare')
    for (let i = 0; i < 2; i++) {
      http.post.mockResolvedValueOnce(body(quote)).mockResolvedValueOnce(body({
        ...job, id: 'answer-' + i, text: answers[i]
      }))
      await view.findAll('[data-action="ask"]')[i].trigger('click')
      expect(http.post).toHaveBeenCalledTimes(i * 2)
      await view.get('[data-action="quote"]').trigger('click')
      await flushPromises()
      await view.get('[data-panel="tools"]').trigger('click')
    }
    return view
  }
  it('lets users shorten long responses locally, restore or edit them and send only the reviewed text', async () => {
    const view = await answerTeam(['A-start ' + '🍂'.repeat(12000) + ' A-end', 'B-start ' + '染'.repeat(11200) + ' B-end'])
    const editor = view.get<HTMLTextAreaElement>('#team-synthesis')
    const full = editor.element.value
    expect(view.get('#team-size').text()).toContain(Array.from(full).length + ' / 16000')
    expect(view.get<HTMLButtonElement>('[data-action="synthesize"]').element.disabled).toBe(true)
    await view.get('[data-action="excerpt"]').trigger('click')
    const trimmed = editor.element.value
    expect(Array.from(trimmed).length).toBeLessThanOrEqual(16000)
    for (const part of ['Compare', 'A-start', 'A-end', 'B-start', 'B-end']) expect(trimmed).toContain(part)
    expect(trimmed).not.toContain('�')
    expect(view.get<HTMLButtonElement>('[data-action="synthesize"]').element.disabled).toBe(false)
    await view.get('[data-action="restore-synthesis"]').trigger('click')
    expect(editor.element.value).toBe(full)
    await editor.setValue('  Keep only my edits  ')
    await view.get('[data-action="synthesize"]').trigger('click')
    expect(http.post).toHaveBeenCalledTimes(4)
    expect(view.get<HTMLTextAreaElement>('#studio-prompt').element.value).toBe('Keep only my edits')
    await view.get('[data-action="quote"]').trigger('click')
    expect(http.post.mock.calls[4][1].prompt).toBe('Keep only my edits')
  })
  it('requires separate send actions of both contributors and the synthesis', async () => {
    const view = await answerTeam(['response-0', 'response-1'])
    await view.get('[data-action="synthesize"]').trigger('click')
    const summary = (view.get('#studio-prompt').element as HTMLTextAreaElement).value
    expect(summary).toContain('response-0')
    expect(summary).toContain('response-1')
    expect(http.post).toHaveBeenCalledTimes(4)
  })
  it('links canvas inputs to a generation and saves the graph as a revisioned draft', async () => {
    http.put.mockImplementation(async (_url, { data }) => body({ kind: 'canvas', revision: 1, data }))
    const view = await open()
    await view.get('[data-panel="canvas"]').trigger('click')
    await view.get('[data-action="add-input"]').trigger('click')
    await view.get('[data-node-prompt]').setValue('Lighthouse')
    await view.get('[data-action="add-text"]').trigger('click')
    await view.findAll('[data-action="connect"]')[0].trigger('click')
    await view.findAll('[data-action="connect"]')[1].trigger('click')
    await view.get('[data-action="save-canvas"]').trigger('click')
    await flushPromises()
    expect(http.put.mock.calls[0][0]).toBe('/workbench/drafts/canvas')
    expect(http.put.mock.calls[0][1].data.edges).toHaveLength(1)
    expect(view.get('[data-action="order"]').text()).toContain('1 → 2')
    await view.get('[data-action="run-node"]').trigger('click')
    expect((view.get('#studio-prompt').element as HTMLTextAreaElement).value).toContain('Lighthouse')
    expect(http.post).not.toHaveBeenCalled()
  })
})
