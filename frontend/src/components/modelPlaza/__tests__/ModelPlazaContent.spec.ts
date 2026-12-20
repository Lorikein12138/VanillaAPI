import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { defineComponent, h, nextTick, type PropType } from 'vue'
import type { ModelPlazaGroup, ModelPlazaResponse, PlazaModel } from '@/api/modelPlaza'
import { modelPlazaAPI } from '@/api/modelPlaza'
import enMessages from '@/i18n/locales/en'
import zhMessages from '@/i18n/locales/zh'
import ModelPlazaContent from '../ModelPlazaContent.vue'

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ isAuthenticated: false })
}))

const messages = { en: enMessages, zh: zhMessages }

const PlazaGroupSectionStub = defineComponent({
  name: 'PlazaGroupSection',
  props: {
    group: { type: Object as PropType<ModelPlazaGroup>, required: true }
  },
  setup(props) {
    return () => h('article', { 'data-group-id': String(props.group.id) }, [
      h('h2', props.group.name),
      h('output', `rate:${props.group.user_rate_multiplier ?? props.group.rate_multiplier}`),
      h('ul', props.group.models.map((model) => h('li', { key: model.name }, model.name)))
    ])
  }
})

function model(name: string, platform = 'openai'): PlazaModel {
  return { name, platform, pricing: null }
}

function plazaGroup(
  id: number,
  name: string,
  platform: string,
  rateMultiplier: number,
  modelNames: string[],
  userRateMultiplier?: number
): ModelPlazaGroup {
  return {
    id,
    name,
    description: '',
    platform,
    subscription_type: 'standard',
    rate_multiplier: rateMultiplier,
    ...(userRateMultiplier === undefined ? {} : { user_rate_multiplier: userRateMultiplier }),
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: modelNames.map((name) => model(name, platform))
  }
}

function response(groups: ModelPlazaGroup[]): ModelPlazaResponse {
  return { description: '', groups }
}

function mountContent(
  data: ModelPlazaResponse,
  options: { embedded?: boolean; locale?: 'zh' | 'en' } = {}
) {
  const i18n = createI18n({
    legacy: false,
    locale: options.locale ?? 'en',
    fallbackLocale: 'en',
    messages
  })
  const wrapper = mount(ModelPlazaContent, {
    props: { response: data, loading: false, embedded: options.embedded ?? false },
    global: {
      plugins: [i18n],
      stubs: { Icon: true, PlazaGroupSection: PlazaGroupSectionStub }
    }
  })
  return { wrapper, i18n }
}

function button(wrapper: VueWrapper, buttonLabel: string): HTMLButtonElement {
  const found = Array.from(wrapper.element.querySelectorAll('button')).find(
    (element) => element.textContent?.trim() === buttonLabel
  )
  if (!found) throw new Error(`Button not found: ${buttonLabel}`)
  return found
}

async function clickButton(wrapper: VueWrapper, buttonLabel: string): Promise<void> {
  button(wrapper, buttonLabel).click()
  await nextTick()
}

async function selectPlatform(wrapper: VueWrapper, label: string) {
  const platform = wrapper.get(`nav [role="group"][aria-label="${label}"]`)
  const select = platform.get('button[aria-pressed]')
  expect(select.get('span:not([aria-hidden])').text()).toBe(label)
  await select.trigger('click')
  return select
}

function visibleGroupIds(wrapper: VueWrapper): string[] {
  return Array.from(wrapper.element.querySelectorAll('[data-group-id]')).map(
    (element) => element.getAttribute('data-group-id') ?? ''
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ModelPlazaContent filter integration', () => {
  it('places the configured announcement beside the standalone heading and omits an empty announcement', async () => {
    const { wrapper } = mountContent({ ...response([]), description: '**Announcement**' })
    const announcement = wrapper.get('.plaza-description')
    const header = wrapper.get('h1').element.closest('header')
    expect(header?.contains(announcement.element)).toBe(true)
    expect(announcement.get('strong').text()).toBe('Announcement')
    await wrapper.setProps({ response: response([]) })
    expect(wrapper.find('.plaza-description').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps all model types inside the sticky filter sidebar', () => {
    const { wrapper } = mountContent(response([]))
    const sidebar = wrapper.get('aside')
    expect(sidebar.classes()).toContain('sticky')
    expect(sidebar.findAll('[data-model-type]').map(button => button.attributes('data-model-type'))).toEqual(['text', 'image', 'audio', 'video'])
    wrapper.unmount()
  })
  it('uses one preset-sized custom icon across model types and falls back to the initial', async () => {
    const data = response([
      { ...plazaGroup(1, 'Chat', 'openai', 1, ['chat']), display_category: 'custom:Qwen' },
      { ...plazaGroup(2, 'Relay', 'composite', 2, ['relay']), display_category: 'custom:QWEN' },
      { ...plazaGroup(3, 'Images', 'openai', 1, ['img']), display_category: 'custom:QWEN', model_type: 'image' },
      plazaGroup(4, 'General', 'openai', 1, ['gpt'])
    ])
    const icon = 'data:image/png;base64,iVBORw0KGgo='
    const { wrapper } = mountContent({ ...data, display_platform_icons: { 'custom:qwen': icon, openai: icon } })
    const image = wrapper.get('nav [aria-label="Qwen"] img')
    expect(image.attributes('src')).toBe(icon)
    expect(wrapper.findAll('nav img')).toHaveLength(1)
    expect(image.classes()).toEqual(expect.arrayContaining(['w-3', 'h-3', 'object-contain']))
    expect(wrapper.get('nav [aria-label="OpenAI"] svg').classes()).toEqual(expect.arrayContaining(['w-3', 'h-3']))
    await wrapper.get('[data-model-type="image"]').trigger('click')
    expect(wrapper.get('nav [aria-label="QWEN"] img').attributes('src')).toBe(icon)
    await wrapper.setProps({ response: data })
    expect(wrapper.get('nav [aria-label="QWEN"] button [aria-hidden="true"]').text()).toBe('Q')
    await wrapper.setProps({ response: { ...data, display_platform_icons: { 'custom:qwen': icon } } })
    await wrapper.get('nav img').trigger('error')
    expect(wrapper.get('nav [aria-label="QWEN"] button [aria-hidden="true"]').text()).toBe('Q')
    wrapper.unmount()
  })

  it('shows legacy groups under Text and opens the matching media type for an exact deep link', async () => {
    const { wrapper } = mountContent(response([
      plazaGroup(1, 'Legacy', 'openai', 1, ['chat']),
      { ...plazaGroup(2, 'Images', 'openai', 2, ['make-image']), model_type: 'image' },
      { ...plazaGroup(3, 'Video', 'openai', 3, ['animate']), model_type: 'video' }
    ]))
    expect(visibleGroupIds(wrapper)).toEqual(['1'])
    await wrapper.setProps({ initialSearch: 'make-image' })
    expect(visibleGroupIds(wrapper)).toEqual(['2'])
    expect(wrapper.get('[data-model-type="image"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('input').setValue('')
    await wrapper.get('[data-model-type="video"]').trigger('click')
    expect(visibleGroupIds(wrapper)).toEqual(['3'])
    wrapper.unmount()
  })
  it('routes an OpenAI-backed group through the specific display platform', async () => {
    const { wrapper } = mountContent(response([
      plazaGroup(1, 'GPT', 'openai', 1, ['gpt']),
      { ...plazaGroup(2, 'Doubao', 'openai', 0.5, ['doubao']), display_category: 'deepseek' },
      { ...plazaGroup(3, 'Images', 'gemini', 1, ['image-model']), model_type: 'image' }
    ]))
    expect(wrapper.find('[aria-label="Gemini"]').exists()).toBe(false)
    await selectPlatform(wrapper, 'DeepSeek')
    expect(visibleGroupIds(wrapper)).toEqual(['2'])
    expect(wrapper.getComponent(PlazaGroupSectionStub).props('group').platform).toBe('openai')
    await selectPlatform(wrapper, 'OpenAI')
    expect(visibleGroupIds(wrapper)).toEqual(['1'])
    await wrapper.get('[data-model-type="image"]').trigger('click')
    expect(wrapper.find('[aria-label="OpenAI"]').exists()).toBe(false)
    expect(wrapper.find('[aria-label="Gemini"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('filters both case variants of a custom platform and resets on an unrelated type', async () => {
    const { wrapper } = mountContent(response([
      { ...plazaGroup(1, 'Qwen A', 'openai', 1, ['qwen-a']), display_category: 'custom:Qwen' },
      { ...plazaGroup(2, 'Qwen B', 'composite', 2, ['qwen-b']), display_category: 'custom:QWEN' },
      plazaGroup(3, 'GPT', 'openai', 1, ['gpt']),
      { ...plazaGroup(4, 'Images', 'gemini', 1, ['art']), model_type: 'image' }
    ]))
    expect(wrapper.findAll('[role="group"][aria-label="Qwen"]')).toHaveLength(1)
    await selectPlatform(wrapper, 'Qwen')
    expect(visibleGroupIds(wrapper)).toEqual(['1', '2'])
    await wrapper.get('[data-model-type="image"]').trigger('click')
    expect(visibleGroupIds(wrapper)).toEqual(['4'])
    wrapper.unmount()
  })

  it('matches an exact home selection until the user changes the search', async () => {
    const { wrapper } = mountContent(response([
      plazaGroup(1, 'Alpha', 'openai', 1, ['gpt-6']),
      plazaGroup(2, 'Beta', 'openai', 2, ['gpt-6-mini'])
    ]))
    await wrapper.setProps({ initialSearch: 'gpt-6' })
    expect(visibleGroupIds(wrapper)).toEqual(['1'])
    await wrapper.get('input').setValue('gpt')
    await wrapper.get('input').setValue('gpt-6')
    expect(visibleGroupIds(wrapper)).toEqual(['1', '2'])
    wrapper.unmount()
  })

  it('uses effective rates, real FilterBar events, per-dimension resets, and stable result sorting', async () => {
    const getModelPlaza = vi.spyOn(modelPlazaAPI, 'getModelPlaza')
    const data = response([
      plazaGroup(10, 'Zulu', 'openai', 1, ['Alpha model', 'Needle Hero'], 0.5),
      plazaGroup(12, 'Alpha', 'deepseek', 0.5, ['Needle Alpha']),
      plazaGroup(13, 'Beta', 'kimi', 0.5, ['Beta model']),
      plazaGroup(14, 'Gamma', 'anthropic', 0.75, ['Gamma model'])
    ])
    const { wrapper } = mountContent(data)

    expect(visibleGroupIds(wrapper)).toEqual(['12', '13', '10', '14'])
    expect(wrapper.find('[data-group-id="10"] output').text()).toBe('rate:0.5')

    await clickButton(wrapper, '0.5×')
    expect(visibleGroupIds(wrapper)).toEqual(['12', '13', '10'])
    await selectPlatform(wrapper, 'OpenAI')
    expect(visibleGroupIds(wrapper)).toEqual(['10'])
    await wrapper.get('[role="group"][aria-label="OpenAI"] button[aria-expanded]').trigger('click')
    await clickButton(wrapper, 'Zulu0.5×')
    expect(visibleGroupIds(wrapper)).toEqual(['10'])
    expect(button(wrapper, 'Zulu0.5×').getAttribute('aria-pressed')).toBe('true')

    const openAI = await selectPlatform(wrapper, 'OpenAI')
    expect(openAI.attributes('aria-pressed')).toBe('true')
    expect(button(wrapper, '0.5×').getAttribute('aria-pressed')).toBe('true')

    await clickButton(wrapper, 'All groups')
    expect(visibleGroupIds(wrapper)).toEqual(['12', '13', '10'])
    await clickButton(wrapper, 'All')
    expect(visibleGroupIds(wrapper)).toEqual(['12', '13', '10', '14'])

    await selectPlatform(wrapper, 'DeepSeek')
    expect(visibleGroupIds(wrapper)).toEqual(['12'])
    await selectPlatform(wrapper, 'Kimi')
    expect(visibleGroupIds(wrapper)).toEqual(['13'])

    expect(getModelPlaza).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('searches models case-insensitively, shows no-results, and restores results when cleared', async () => {
    const getModelPlaza = vi.spyOn(modelPlazaAPI, 'getModelPlaza')
    const data = response([
      plazaGroup(1, 'OpenAI group', 'openai', 1, ['Alpha NEEDLE', 'Second model']),
      plazaGroup(2, 'Kimi group', 'kimi', 1, ['needle another'])
    ])
    const { wrapper } = mountContent(data, { locale: 'en' })

    expect(visibleGroupIds(wrapper)).toEqual(['2', '1'])
    await wrapper.find('input').setValue('NEEDLE')
    expect(visibleGroupIds(wrapper)).toEqual(['2', '1'])
    expect(wrapper.find('[data-group-id="1"] ul').text()).toBe('Alpha NEEDLE')
    expect(wrapper.find('[data-group-id="2"] ul').text()).toBe('needle another')

    await wrapper.find('input').setValue('nothing-matches')
    expect(visibleGroupIds(wrapper)).toEqual([])
    expect(wrapper.text()).toContain(enMessages.modelPlaza.noSearchResult)

    await wrapper.find('input').setValue('')
    expect(visibleGroupIds(wrapper)).toEqual(['2', '1'])
    expect(wrapper.find('[data-group-id="1"] ul').text()).toContain('Second model')
    expect(Array.from(wrapper.element.querySelectorAll('nav [role="group"]')).map((node) => node.getAttribute('aria-label'))).toEqual([
      'OpenAI', 'Kimi'
    ])
    expect(getModelPlaza).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([false, true])('uses only the supplied visible groups when embedded=%s and response changes', async (embedded) => {
    const getModelPlaza = vi.spyOn(modelPlazaAPI, 'getModelPlaza')
    const firstResponse = response([
      plazaGroup(1, 'OpenAI visible', 'openai', 1, ['OpenAI model']),
      plazaGroup(2, 'Kimi visible', 'kimi', 0.5, ['Kimi model'])
    ])
    const restrictedResponse = response([
      plazaGroup(30, 'Gemini visible', 'gemini', 0.75, ['Gemini model'])
    ])
    const { wrapper } = mountContent(firstResponse, { embedded, locale: 'en' })

    expect(wrapper.find('h1').exists()).toBe(!embedded)
    expect(visibleGroupIds(wrapper)).toEqual(['2', '1'])
    expect(Array.from(wrapper.element.querySelectorAll('nav [role="group"]')).map((node) => node.getAttribute('aria-label'))).toEqual([
      'OpenAI', 'Kimi'
    ])

    await wrapper.setProps({ response: restrictedResponse })
    expect(visibleGroupIds(wrapper)).toEqual(['30'])
    expect(Array.from(wrapper.element.querySelectorAll('nav [role="group"]')).map((node) => node.getAttribute('aria-label'))).toEqual([
      'Gemini'
    ])
    expect(wrapper.text()).toContain('Gemini visible')
    expect(wrapper.text()).not.toContain('OpenAI visible')
    expect(wrapper.text()).not.toContain('Kimi visible')
    expect(getModelPlaza).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
