import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import type { Option } from '@/api/workbench'
import zh from '@/i18n/locales/zh/workbench'
import en from '@/i18n/locales/en/workbench'
import StudioWelcome from '../StudioWelcome.vue'

const state = reactive({
  input: { prompt: '' },
  locked: false,
  option: { operation: 'text' } as Pick<Option, 'operation'> | undefined,
  quote: vi.fn()
})
vi.mock('../useWorkbench', () => ({ useWorkbench: () => state }))

enableAutoUnmount(afterEach)
afterEach(() => {
  document.getElementById('studio-prompt')?.remove()
  state.input.prompt = ''
  state.locked = false
  state.quote.mockClear()
})

function setup(operation: Option['operation'], locale: 'zh' | 'en' = 'zh') {
  state.option = { operation }
  const prompt = document.createElement('textarea')
  prompt.id = 'studio-prompt'
  document.body.append(prompt)
  const i18n = createI18n({ legacy: false, locale, messages: { zh: { workbench: zh }, en: { workbench: en } } })
  return mount(StudioWelcome, { global: { plugins: [i18n] } })
}

describe('Workbench inspiration', () => {
  it.each(['text', 'image', 'edit', 'tts', 'audio', 'video'] as const)('offers editable %s ideas without starting a request', async operation => {
    const view = setup(operation)
    const ideas = view.findAll('[data-scene]')
    expect(ideas.length).toBeGreaterThanOrEqual(2)
    expect(view.text()).not.toContain('workbench.')
    await ideas[0].trigger('click')
    expect(state.input.prompt).toBe(zh.sample[`${operation}1` as const])
    expect(document.activeElement?.id).toBe('studio-prompt')
    expect(state.quote).not.toHaveBeenCalled()
  })

  it('does not replace typed text on focus, click or mode change', async () => {
    state.input.prompt = 'unfinished work'
    const view = setup('text', 'en')
    expect(view.text()).not.toContain('workbench.')
    await view.get('[data-scene]').trigger('focus')
    expect(state.input.prompt).toBe('unfinished work')
    await view.get('[data-scene]').trigger('click')
    expect(state.input.prompt).toBe('unfinished work\n' + en.sample.text1)
    state.option = { operation: 'video' }
    await view.vm.$nextTick()
    expect(view.findAll('[data-scene]')).toHaveLength(3)
    expect(state.input.prompt).toBe('unfinished work\n' + en.sample.text1)
  })

  it('previews the next or previous idea without editing the draft and resets when the operation changes', async () => {
    const view = setup('text')
    state.input.prompt = 'first line'
    const current = () => view.get('[data-scene][aria-current="true"]').attributes('data-scene')
    expect(current()).toBe('sky')
    await view.get('[data-idea="previous"]').trigger('click')
    expect(current()).toBe('harbor')
    await view.get('[data-idea="next"]').trigger('click')
    expect(current()).toBe('sky')
    await view.get('[data-scene="cup"]').trigger('mouseenter')
    expect(current()).toBe('cup')
    state.option = { operation: 'audio' }
    await view.vm.$nextTick()
    expect(current()).toBe('station')
    expect(state.input.prompt).toBe('first line')
    expect(state.quote).not.toHaveBeenCalled()
  })

  it('protects a locked draft and handles the model disappearing', async () => {
    const view = setup('video')
    state.locked = true
    await view.vm.$nextTick()
    expect(view.get('[data-scene]').attributes('disabled')).toBeDefined()
    await view.get('[data-scene]').trigger('click')
    expect(state.input.prompt).toBe('')
    state.option = undefined
    await view.vm.$nextTick()
    expect(view.find('[data-scene]').exists()).toBe(false)
  })
})
