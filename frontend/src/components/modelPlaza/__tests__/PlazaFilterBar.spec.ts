import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { groupDisplayPlatformKey } from '@/utils/groupDisplayPlatforms'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import PlazaFilterBar from '../PlazaFilterBar.vue'

const storageKey = 'model-plaza-expanded-platforms'

function mountFilterBar() {
  const groups = [
    { id: 1, name: 'Standard GPT', platform: 'openai', rate: 1 },
    { id: 2, name: 'Budget GPT', platform: 'openai', rate: 0.6 },
    { id: 3, name: 'Legacy DeepSeek', platform: 'composite', display_category: 'domestic', models: [{ platform: 'deepseek' }], rate: 0.3 },
    { id: 4, name: 'Kimi', platform: 'kimi', rate: 0.5 },
    { id: 5, name: 'Other GPT', platform: 'openai', display_category: 'other', rate: 0.4 },
    { id: 6, name: 'Ambiguous legacy', platform: 'composite', display_category: 'domestic', models: [{ platform: 'deepseek' }, { platform: 'kimi' }], rate: 1.2 },
    { id: 7, name: 'Cross-platform GPT', platform: 'composite', display_category: 'openai', rate: 5 }
  ].map(group => ({ ...group, platform: groupDisplayPlatformKey(group) }))
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en, zh } })
  const wrapper = mount(PlazaFilterBar, {
    props: { groups, rates: [0.3, 0.4, 0.5, 0.6, 1], platform: 'all', groupId: 'all', rate: 'all', search: '' },
    global: { plugins: [i18n], stubs: { Icon: true, PlatformIcon: true } }
  })
  return { wrapper, i18n }
}

describe('PlazaFilterBar catalog', () => {
  beforeEach(() => window.localStorage.removeItem(storageKey))
  afterEach(() => {
    vi.restoreAllMocks()
    window.localStorage.removeItem(storageKey)
  })

  it('restores each platform after revisiting the plaza and remembers a later collapse', async () => {
    const first = mountFilterBar().wrapper
    await first.get('[aria-label="OpenAI"] button[aria-expanded]').trigger('click')
    await first.get('[aria-label="Kimi"] button[aria-expanded]').trigger('click')
    first.unmount()

    const second = mountFilterBar().wrapper
    const openAI = second.get('[aria-label="OpenAI"] button[aria-expanded]')
    expect(openAI.attributes('aria-expanded')).toBe('true')
    expect(second.get('[aria-label="Kimi"] button[aria-expanded]').attributes('aria-expanded')).toBe('true')
    expect(second.get('[aria-label="DeepSeek"] button[aria-expanded]').attributes('aria-expanded')).toBe('false')
    await openAI.trigger('click')
    second.unmount()

    const third = mountFilterBar().wrapper
    expect(third.get('[aria-label="OpenAI"] button[aria-expanded]').attributes('aria-expanded')).toBe('false')
    expect(third.get('[aria-label="Kimi"] button[aria-expanded]').attributes('aria-expanded')).toBe('true')
    third.unmount()
  })

  it('falls back to collapsed for invalid storage and still toggles if writes are blocked', async () => {
    window.localStorage.setItem(storageKey, '{"openai":')
    const { wrapper } = mountFilterBar()
    const openAI = wrapper.get('[aria-label="OpenAI"] button[aria-expanded]')
    expect(openAI.attributes('aria-expanded')).toBe('false')
    const storage = window.localStorage
    const storageMethods: Storage = Object.hasOwn(storage, 'setItem') ? storage : Object.getPrototypeOf(storage)
    const setItem = vi.spyOn(storageMethods, 'setItem').mockImplementation(() => {
      throw new DOMException('Storage disabled', 'SecurityError')
    })
    await openAI.trigger('click')
    expect(setItem).toHaveBeenCalledWith(storageKey, '["openai"]')
    expect(openAI.attributes('aria-expanded')).toBe('true')
    wrapper.unmount()
  })

  it('uses explicit display categories and groups automatic entries by their actual platform', async () => {
    const { wrapper, i18n } = mountFilterBar()
    const openAI = wrapper.get('[aria-label="OpenAI"]')
    const header = openAI.get('button[aria-expanded]')
    const panel = openAI.get<HTMLDivElement>('div[id]')
    expect(header.attributes('aria-expanded')).toBe('false')
    expect(header.attributes('aria-controls')).toBe(panel.attributes('id'))
    expect(panel.element.style.display).toBe('none')
    await header.trigger('click')
    expect(header.attributes('aria-expanded')).toBe('true')
    expect(panel.element.style.display).not.toBe('none')
    expect(openAI.findAll('button').map(button => button.text())).toEqual([
      'OpenAI', '', 'Other GPT0.4×', 'Budget GPT0.6×', 'Standard GPT1×', 'Cross-platform GPT5×'
    ])
    expect(wrapper.findAll('[role="group"]').map(section => section.attributes('aria-label'))).toEqual([
      'OpenAI', 'Kimi', 'DeepSeek', 'Composite'
    ])
    expect(wrapper.get('[aria-label="DeepSeek"]').text()).toContain('Legacy DeepSeek')
    expect(wrapper.get('[aria-label="Composite"]').text()).toContain('Ambiguous legacy')
    expect(wrapper.get('[aria-label="Kimi"]').text()).toContain('Kimi0.5×')
    const kimiHeader = wrapper.get('[aria-label="Kimi"] button[aria-expanded]')
    expect(kimiHeader.attributes('aria-expanded')).toBe('false')
    await kimiHeader.trigger('click')
    await header.trigger('click')
    expect(header.attributes('aria-expanded')).toBe('false')
    expect(kimiHeader.attributes('aria-expanded')).toBe('true')
    expect(wrapper.emitted('update:platform')).toBeUndefined()
    i18n.global.locale.value = 'zh'
    await wrapper.vm.$nextTick()
    expect(wrapper.get('[aria-label="DeepSeek"]').text()).toContain('Legacy DeepSeek')
    wrapper.unmount()
  })

  it('uses the custom platform label in the mobile catalog trigger', async () => {
    const { wrapper } = mountFilterBar()
    await wrapper.setProps({
      groups: [{ id: 21, name: 'Relay', platform: 'custom:xiaomi mimo', platformLabel: 'Xiaomi MiMo', rate: 1 }],
      platform: 'custom:xiaomi mimo'
    })
    expect(wrapper.get('aside > button').text()).toContain('Xiaomi MiMo')
    const custom = wrapper.get('[aria-label="Xiaomi MiMo"]')
    await custom.get('button[aria-pressed]').trigger('click')
    expect(wrapper.emitted('update:platform')).toEqual([['custom:xiaomi mimo']])
    wrapper.unmount()
  })

  it('emits platform, nested group, effective rate and search events and closes the narrow catalog after selection', async () => {
    const { wrapper } = mountFilterBar()
    const disclosure = wrapper.get('aside > button')
    vi.spyOn(disclosure.element, 'getClientRects').mockReturnValue([new DOMRect()] as unknown as DOMRectList)
    const focus = vi.spyOn(disclosure.element, 'focus')
    expect(disclosure.attributes('aria-expanded')).toBe('false')
    await disclosure.trigger('click')
    expect(disclosure.attributes('aria-expanded')).toBe('true')

    const deepseek = wrapper.get('[aria-label="DeepSeek"]')
    await deepseek.get('button[aria-expanded]').trigger('click')
    expect(wrapper.emitted('update:platform')).toBeUndefined()
    expect(disclosure.attributes('aria-expanded')).toBe('true')
    expect(focus).not.toHaveBeenCalled()
    await deepseek.get('button[aria-pressed]').trigger('click')
    expect(wrapper.emitted('update:platform')).toEqual([['deepseek']])
    expect(disclosure.attributes('aria-expanded')).toBe('false')
    expect(focus).toHaveBeenCalledTimes(1)
    await disclosure.trigger('click')
    await deepseek.findAll('button[aria-pressed]')[1].trigger('click')
    expect(wrapper.emitted('update:groupId')).toEqual([[3]])
    expect(disclosure.attributes('aria-expanded')).toBe('false')
    expect(focus).toHaveBeenCalledTimes(2)

    const rate = wrapper.findAll('button').find(button => button.text() === '0.3×')!
    await rate.trigger('click')
    expect(wrapper.emitted('update:rate')).toEqual([[0.3]])
    await wrapper.get('input').setValue('doubao')
    await wrapper.setProps({ search: 'doubao' })
    await wrapper.get('button[aria-label="Clear"]').trigger('click')
    expect(wrapper.emitted('update:search')).toEqual([['doubao'], ['']])
    wrapper.unmount()
  })
})
