import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import PlazaModelCards from '../PlazaModelCards.vue'
import type { PlazaModel } from '@/api/modelPlaza'
import { setSiteDisplayCurrency } from '@/utils/siteCurrency'

enableAutoUnmount(afterEach)

const { copyToClipboard } = vi.hoisted(() => ({
  copyToClipboard: vi.fn().mockResolvedValue(true)
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { currency?: string; period?: string; timezone?: string }) =>
        key === 'modelPlaza.table.unitPerMillion' ? `${params?.currency} / 1M tokens` : [key, params?.period ?? params?.timezone].filter(Boolean).join(' ')
    })
  }
})

function tokenModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'claude-sonnet',
    platform: 'anthropic',
    pricing: {
      billing_mode: 'token',
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_read_price: 3e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    ...overrides
  }
}

function mountCards(
  models: PlazaModel[],
  rateMultiplier: number,
  userRateMultiplier?: number | null,
  extraProps?: {
    imageRateIndependent?: boolean
    imageRateMultiplier?: number | null
    videoRateIndependent?: boolean
    videoRateMultiplier?: number | null
    peakWindow?: string
    peakRateMultiplier?: number | null
  }
) {
  return mount(PlazaModelCards, {
    props: { models, rateMultiplier, userRateMultiplier: userRateMultiplier ?? null, ...extraProps },
    global: { stubs: { teleport: true } }
  })
}

async function openDetails(wrapper: ReturnType<typeof mountCards>) {
  await wrapper.get('button[aria-haspopup="dialog"]').trigger('click')
  return wrapper.get('[role="dialog"]')
}

function price(field: string) {
  return '[data-price-field="' + field + '"]'
}

function section(id: string) {
  return '[data-price-section="' + id + '"]'
}

describe('PlazaModelCards', () => {
  it('combines equal fixed video prices across resolutions and uses the official default', async () => {
    const model = tokenModel({ name: 'fixed-video', platform: 'openai', original_currency: 'CNY' })
    const fixed = { min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 9.625 }
    model.pricing = { ...model.pricing!, billing_mode: 'video', video_request_price_tiers:
      ['480p', '720p', '768p', '960p', '1080p', '1440p'].map(resolution => ({ ...fixed, resolution })) }
    model.original_pricing = { ...model.pricing, video_request_price_tiers:
      [{ ...fixed, resolution: '720p' }, { ...fixed, resolution: '' }] }

    const table = (await openDetails(mountCards([model], 1))).get(section('paid'))
    expect(table.findAll('tbody tr')).toHaveLength(1)
    expect(table.get('tbody th').text()).toBe('480p / 720p / 768p / 960p / 1080p / 1440p')
    expect(table.get('[data-original-field]').text()).toContain('¥9.625')
    expect(table.get('[data-price-field]').text()).toContain('$9.625')
  })

  it('aligns different duration boundaries and prioritizes explicit official prices over the default', async () => {
    const model = tokenModel({ name: 'fixed-video', platform: 'openai', original_currency: 'CNY' })
    model.pricing = { ...model.pricing!, billing_mode: 'video', video_request_price_tiers: [
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 10, per_request_price: 2 }
    ] }
    model.original_pricing = { ...model.pricing, video_request_price_tiers: [
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 3 },
      { resolution: '', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 4 }
    ] }

    const table = (await openDetails(mountCards([model], 1))).get(section('paid'))
    expect(table.get('[data-original-field="video-720p-0-5"]').text()).toContain('¥3.00')
    expect(table.get('[data-original-field="video-720p-5-10"]').text()).toContain('¥4.00')
    expect(table.get(price('video-720p-5-10')).text()).toContain('$2.00')
    expect(table.get('[data-original-field="video--10-"]').text()).toContain('¥4.00')
    expect(table.get(price('video--10-')).text()).toBe('-')
  })

  it('compares fixed duration rules independently of per-second fallback and applies video rate once', async () => {
    const model = tokenModel({ name: 'video-test', platform: 'openai' })
    model.pricing = { ...model.pricing!, billing_mode: 'video', per_request_price: 0.05,
      video_request_price_tiers: [{ resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 0.25 }] }
    model.original_currency = 'CNY'
    model.original_pricing = { ...model.pricing, video_request_price_tiers: [{ resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 0.5 }] }
    const dialog = await openDetails(mountCards([model], 2, 0.8, { videoRateIndependent: true, videoRateMultiplier: 1.5 }))
    const paid = dialog.get(section('paid'))
    expect(paid.get(price('video-720p-0-5')).text()).toContain('$0.375')
    expect(paid.get('[data-original-field="video-720p-0-5"]').text()).toContain('¥0.50')
    expect(paid.get(price('second-default')).text()).toContain('$0.075')
  })

  it('shows the endpoint scope and reasoning multiplier beside each effective video price', async () => {
    const model = tokenModel({ name: 'video-mixed', platform: 'openai', video_pricing_endpoint: '/v1/video/generations' })
    model.pricing = { ...model.pricing!, billing_mode: 'video', video_request_price_tiers: [
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 0.25 },
      { resolution: '720p', min_duration_seconds: 5, max_duration_seconds: 10, per_request_price: 0.25 }
    ] }
    model.video_price_reasoning = { 'video-720p-0-5': { high: 2 }, 'video-720p-5-10': { high: 3 } }
    const wrapper = mountCards([model], 1)
    expect(wrapper.text()).toContain('/v1/video/generations')
    const dialog = await openDetails(wrapper)
    expect(dialog.get(price('video-720p-0-5')).text()).toContain('high 2×')
    expect(dialog.get(price('video-720p-5-10')).text()).toContain('high 3×')
    expect(dialog.find(section('reasoning')).exists()).toBe(false)
  })

  it('keeps equal compatible video prices separate when their reasoning surcharges differ', async () => {
    const model = tokenModel()
    model.compatible_video_pricing = { ...model.pricing!, billing_mode: 'video', video_request_price_tiers: [
      { resolution: '480p', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 1 },
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 1 },
      { resolution: '1080p', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 1 }
    ] }
    model.compatible_video_price_reasoning = {
      'video-480p-0-': { high: 2 }, 'video-720p-0-': { high: 2 }, 'video-1080p-0-': { high: 3 }
    }
    const dialog = await openDetails(mountCards([model], 1))
    const table = dialog.get(section('compatible-video'))
    expect(table.findAll('tbody tr')).toHaveLength(2)
    expect(table.get(price('video-480p / 720p-0-')).text()).toContain('high 2×')
    expect(table.get(price('video-1080p-0-')).text()).toContain('high 3×')
  })

  it('keeps ordinary request pricing and adds separately scoped compatible video pricing', async () => {
    const model = tokenModel({ name: 'request-model', platform: 'openai' })
    model.pricing = { ...model.pricing!, billing_mode: 'per_request', per_request_price: 0.25 }
    model.compatible_video_pricing = { ...model.pricing, billing_mode: 'video', per_request_price: null,
      video_request_price_tiers: [{ resolution: '720p', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: 0.25 }] }
    const dialog = await openDetails(mountCards([model], 2, undefined, { videoRateIndependent: true, videoRateMultiplier: 3 }))
    expect(dialog.get(section('paid')).text()).toContain('$0.50')
    const video = dialog.get(section('compatible-video'))
    expect(video.text()).toContain('/v1/video/generations')
    expect(video.get(price('video-720p-0-')).text()).toContain('$0.75')
  })

  it.each([true, false])('discloses account-dependent compatible video pricing with primary video=%s', async (primary) => {
    const model = tokenModel({ name: 'mapped-video', platform: 'openai' })
    const emptyVideo = { ...model.pricing!, billing_mode: 'video' as const, per_request_price: null, intervals: [] }
    Object.assign(model, { video_price_depends_on_account: true })
    if (primary) {
      model.pricing = emptyVideo
      model.video_pricing_endpoint = '/v1/video/generations'
    } else {
      model.pricing = { ...model.pricing!, billing_mode: 'per_request', per_request_price: 0.25 }
      model.compatible_video_pricing = emptyVideo
    }
    const wrapper = mountCards([model], 2)
    if (primary) expect(wrapper.text()).toContain('modelPlaza.detail.videoPriceDependsOnAccount')
    const dialog = await openDetails(wrapper)
    const scoped = dialog.get(section(primary ? 'paid' : 'compatible-video'))
    expect(scoped.text()).toContain('modelPlaza.detail.videoPriceDependsOnAccount')
    expect(scoped.text()).not.toContain('modelPlaza.detail.noPricing')
    if (!primary) expect(dialog.get(section('paid')).text()).toContain('$0.50')
  })

  it('ignores reference prices from legacy API responses', async () => {
    const model = { ...tokenModel(), official_pricing: { input_price: 987e-6 } }
    const dialog = await openDetails(mountCards([model], 1))
    expect(dialog.find(section('official')).exists()).toBe(false)
    expect(dialog.text()).not.toContain('987.00')
  })

  it('omits unavailable cache rows but preserves explicit zero prices in the paid column', async () => {
    const model = tokenModel()
    model.pricing!.cache_write_price = null
    model.pricing!.cache_read_price = 0
    const dialog = await openDetails(mountCards([model], 2))
    const paid = dialog.get(section('paid'))
    expect(paid.find(price('cache_write_price')).exists()).toBe(false)
    expect(paid.get(price('cache_read_price')).text()).toBe('$0.00')
  })

  it('labels original and paid columns independently without converting values', async () => {
    const model = tokenModel()
    model.original_currency = 'CNY'
    model.original_pricing = { ...model.pricing!, output_price: 9e-6 }
    const dialog = await openDetails(mountCards([model], 2, 0.5))
    const paid = dialog.get(section('paid'))
    expect(paid.get('[data-original-field="output_price"]').text()).toBe('¥9.00')
    expect(paid.get(price('output_price')).text()).toBe('$7.50')
    expect(paid.get('thead').text()).toContain('¥ / 1M tokens')
    expect(paid.get('thead').text()).toContain('$ / 1M tokens')
    expect(paid.text()).not.toContain('modelPlaza.detail.currencyHint')
    expect(paid.get('[role="region"]').attributes('aria-description')).toContain('modelPlaza.detail.currencyHint')
  })

  it('compares channel configuration with paid prices without inferring missing prices', async () => {
    const model = tokenModel()
    model.original_pricing = { ...model.pricing!, input_price: 0, output_price: 9e-6, cache_read_price: null }
    const dialog = await openDetails(mountCards([model], 2, 0.5))
    const paid = dialog.get(section('paid'))
    expect(paid.get('[data-original-field="input_price"]').text()).toBe('$0.00')
    expect(paid.get('[data-original-field="output_price"]').text()).toBe('$9.00')
    expect(paid.get('[data-original-field="cache_read_price"]').text()).toBe('-')
    expect(paid.get(price('output_price')).text()).toBe('$7.50')
  })

  it.each([false, true])('displays inherited billing base when channel prices are absent or empty (%s)', async empty => {
    const model = tokenModel({ original_currency: 'CNY' })
    if (empty) {
      model.original_pricing = {
        ...model.pricing!, input_price: null, output_price: null,
        cache_write_price: null, cache_read_price: null
      }
    }
    const paid = (await openDetails(mountCards([model], 0.05))).get(section('paid'))
    expect(paid.get('thead').text()).toContain('modelPlaza.detail.inheritedBasePrice')
    expect(paid.get('[data-original-field="input_price"]').text()).toBe('$3.00')
    expect(paid.get(price('input_price')).text()).toBe('$0.15')
  })

  it('shows missing catalog originals without inheriting the billing base', async () => {
    const model = { ...tokenModel(), original_price_source: 'catalog' as const, original_currency: 'USD' as const }
    const paid = (await openDetails(mountCards([model], 0.05))).get(section('paid'))
    expect(paid.get('thead').text()).toContain('modelPlaza.detail.catalogOriginalPrice')
    expect(paid.text()).not.toContain('modelPlaza.detail.catalogPriceUnavailable')
    expect(paid.get('[role="region"]').attributes('aria-description')).toContain('modelPlaza.detail.catalogPriceUnavailable')
    expect(paid.get('[data-original-field="input_price"]').text()).toBe('-')
    expect(paid.get(price('input_price')).text()).toBe('$0.15')
  })

  it('shows catalog image originals in USD and keeps reference-image paid prices in site currency', async () => {
    setSiteDisplayCurrency('CNY')
    try {
      const pricing = { ...tokenModel().pricing!, billing_mode: 'image' as const, per_request_price: 0.1,
        free_reference_images: 1, excess_image_price: 0.05 }
      const model = tokenModel({ pricing, original_price_source: 'catalog', original_currency: 'USD',
        original_pricing: { ...pricing, per_request_price: 0.04, free_reference_images: null, excess_image_price: null } })
      const dialog = await openDetails(mountCards([model], 0.5))
      const paid = dialog.get(section('paid'))
      expect(paid.get('[data-original-field="per_request_price"]').text()).toContain('$0.04')
      expect(paid.get(price('per_request_price')).text()).toContain('¥0.05')
      const reference = dialog.get(section('reference-images'))
      expect(reference.find('[data-original-field]').exists()).toBe(false)
      expect(reference.get(price('excess_image_price')).text()).toContain('¥0.05')
    } finally {
      setSiteDisplayCurrency('USD')
    }
  })

  it('labels the unspecified catalog image resolution and the actual paid 8K tier separately', async () => {
    setSiteDisplayCurrency('CNY')
    try {
      const tier = { ...tokenModel().pricing!, min_tokens: 0, max_tokens: null, tier_label: '8K', per_request_price: 0.1 }
      const pricing = { ...tokenModel().pricing!, billing_mode: 'image' as const, per_request_price: null, intervals: [tier] }
      const model = tokenModel({ pricing, original_price_source: 'catalog', original_currency: 'USD',
        original_pricing: { ...pricing, per_request_price: 0.04, intervals: [] } })
      const dialog = await openDetails(mountCards([model], 0.5))
      const summary = dialog.get(section('paid'))
      const headers = summary.findAll('thead th')
      expect(headers[0].text()).toContain('USD · modelPlaza.detail.unspecifiedImageResolution')
      expect(headers[1].text()).toContain('CNY · 8K')
      expect(summary.get('[data-original-field="per_request_price"]').text()).toContain('$0.04')
      expect(summary.get(price('per_request_price')).text()).toContain('¥0.05')
      const resolution = dialog.get(section('resolution'))
      expect(resolution.get('[data-original-field]').text()).toBe('-')
      expect(resolution.get('[data-price-field]').text()).toContain('¥0.05')
      expect(resolution.get('tbody th').text()).toBe('8K')
    } finally {
      setSiteDisplayCurrency('USD')
    }
  })

  it('preserves configured reference-image currency when output pricing is inherited', async () => {
    const model = tokenModel({ original_currency: 'CNY' })
    model.pricing = { ...model.pricing!, billing_mode: 'image', per_request_price: 0.2,
      free_reference_images: 1, excess_image_price: 0.05 }
    model.original_pricing = { ...model.pricing, per_request_price: null }
    const dialog = await openDetails(mountCards([model], 0.5))
    expect(dialog.get(section('paid')).get('[data-original-field="per_request_price"]').text()).toContain('$0.20')
    expect(dialog.get(section('paid')).get(price('per_request_price')).text()).toContain('$0.10')
    expect(dialog.get(section('reference-images')).get('[data-original-field="excess_image_price"]').text()).toContain('¥0.05')
  })

  it('shows both audio second prices using the effective group rate', async () => {
    const model = tokenModel({ name: 'seed-audio-1.5' })
    model.pricing = {
      ...model.pricing!, billing_mode: 'audio',
      audio_second_price: 0.0375, audio_reference_video_second_price: 0.1125
    }
    model.original_currency = 'CNY'
    model.original_pricing = { ...model.pricing, audio_second_price: 0.025, audio_reference_video_second_price: 0.075 }
    const wrapper = mountCards([model], 3, 2, {
      imageRateIndependent: true, imageRateMultiplier: 4, videoRateIndependent: true, videoRateMultiplier: 5
    })
    expect(wrapper.get(price('audio_second_price')).text()).toContain('$0.075')
    expect(wrapper.get(price('audio_reference_video_second_price')).text()).toContain('$0.225')
    const dialog = await openDetails(wrapper)
    expect(dialog.get('[data-original-field="audio_second_price"]').text()).toContain('¥0.025')
    expect(dialog.get('[data-original-field="audio_reference_video_second_price"]').text()).toContain('¥0.075')
    expect(dialog.get(price('audio_second_price')).text()).toContain('$0.075')
    expect(dialog.get(price('audio_reference_video_second_price')).text()).toContain('$0.225')
  })

  it('shows reference pricing at its fixed site-currency price alongside output and resolution prices', async () => {
    const model = tokenModel({ name: 'seedream-5.0-pro' })
    const pricing = {
      ...model.pricing!,
      billing_mode: 'image' as const,
      free_reference_images: 1,
      excess_image_price: 0.05,
      per_request_price: 0.1,
      intervals: [{
        min_tokens: 0, max_tokens: null, tier_label: '2K', per_request_price: 0.1,
        input_price: null, output_price: null, cache_write_price: null, cache_read_price: null
      }]
    }
    model.pricing = pricing
    model.original_pricing = pricing
    model.original_currency = 'CNY'
    const dialog = await openDetails(mountCards([model], 3, null, {
      imageRateIndependent: true, imageRateMultiplier: 2
    }))

    expect(dialog.get('[data-original-field="excess_image_price"]').text()).toContain('¥0.05')
    expect(dialog.get(section('resolution')).get('[data-original-field]').text()).toContain('¥0.10')
    expect(dialog.get(price('free_reference_images')).text()).toBe('1')
    expect(dialog.get(price('excess_image_price')).text()).toContain('$0.05')
    expect(dialog.get(section('paid')).text()).toContain('$0.20')
    expect(dialog.text()).toContain('2K')
  })

  it('hides reference image pricing when both fields are absent', async () => {
    const dialog = await openDetails(mountCards([tokenModel()], 1))
    expect(dialog.find(section('reference-images')).exists()).toBe(false)
  })

  it('shows four lowest-tier paid prices and opens only the selected model details', async () => {
    const first = tokenModel({ name: 'first-model' })
    const second = tokenModel({ name: 'second-model' })
    first.pricing!.intervals = [
      { min_tokens: 1000, max_tokens: null, input_price: 20e-6, output_price: 30e-6, cache_write_price: null, cache_read_price: null, per_request_price: null },
      { min_tokens: 0, max_tokens: 1000, input_price: 0, output_price: 4e-6, cache_write_price: 2e-6, cache_read_price: 1e-6, per_request_price: null }
    ]
    const wrapper = mount(PlazaModelCards, {
      props: { models: [first, second], rateMultiplier: 0.5 },
      attachTo: document.body
    })
    try {
      const card = wrapper.findAll('li').find(item => item.find('h3').text() === first.name)!
      expect(card.findAll('dd').map(price => price.text())).toEqual(['$0.00', '$2.00', '$1.00', '$0.50'])
      expect(card.text()).not.toContain('$10.00')
      expect(document.querySelector('[role="dialog"]')).toBeNull()

      const trigger = card.get('button[aria-haspopup="dialog"]')
      const triggerElement = trigger.element as HTMLButtonElement
      triggerElement.focus()
      await trigger.trigger('click')
      await nextTick()
      const dialog = document.querySelector('[role="dialog"]')!
      expect(dialog.querySelector('h3')?.textContent).toBe(first.name)
      expect(dialog.textContent).not.toContain(second.name)
      expect(dialog.textContent).toContain('$10.00')
      expect(dialog.querySelector(section('context') + ' table')).not.toBeNull()

      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      await nextTick()
      expect(document.activeElement).toBe(trigger.element)
    } finally {
      wrapper.unmount()
    }
  })

  it('reactively uses CNY for site units and prices while preserving price precision', async () => {
    const model = tokenModel()
    model.pricing!.input_price = 1.25e-8
    const wrapper = mountCards([model], 1)
    try {
      expect(wrapper.get(price('input_price')).text()).toBe('$0.0125')
      const dialog = await openDetails(wrapper)
      setSiteDisplayCurrency('CNY')
      await nextTick()
      expect(wrapper.get(price('input_price')).text()).toBe('¥0.0125')
      expect(wrapper.get(price('output_price')).text()).toBe('¥15.00')
      expect(dialog.get(section('paid')).text()).toContain('¥ / 1M tokens')
    } finally {
      wrapper.unmount()
      setSiteDisplayCurrency('USD')
    }
  })

  it('uses the first context tier with standard prices when a lower tier has none', () => {
    const model = tokenModel()
    const emptyTier = {
      min_tokens: 0, max_tokens: 1000, input_price: null, output_price: null,
      cache_write_price: null, cache_read_price: null, per_request_price: null
    }
    model.pricing = {
      ...model.pricing!, input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
      intervals: [{ ...emptyTier, min_tokens: 1000, max_tokens: null, input_price: 0 }, emptyTier]
    }
    const cards = mountCards([model], 1)
    expect(cards.get(price('input_price')).text()).toBe('$0.00')
  })

  it('uses the client model key as the displayed model name', () => {
    const wrapper = mountCards([tokenModel({ name: 'client-name' })], 1)
    expect(wrapper.find('li').text()).toContain('client-name')
    expect(wrapper.find('li').text()).not.toContain('upstream-name')
    wrapper.unmount()
  })

  it('copies the exact model ID from the clicked model card', async () => {
    const model = tokenModel({
      name: 'provider/Model-v2',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 0.5 }]
      }
    })
    const wrapper = mountCards([tokenModel(), model], 1)
    const cards = wrapper.findAll('li').filter(card => card.get('h3').text() === model.name)
    expect(cards).toHaveLength(1)
    await cards[0].get('button[aria-label="modelPlaza.table.copyModelId"]').trigger('click')
    expect(copyToClipboard.mock.calls).toEqual([[model.name]])
    wrapper.unmount()
  })

  it.each([false, true])('shows independent 12h prices without a 1h label (intervals=%s)', async (intervals) => {
    const model = tokenModel({ name: 'gpt-6-luna', platform: 'openai' })
    model.pricing!.cache_write_price = null
    model.pricing!.cache_write_12h_price = 2e-6
    model.pricing!.cache_read_price = null
    if (intervals) {
      model.pricing!.intervals = [{ min_tokens: 0, max_tokens: null, input_price: null, output_price: null, cache_write_price: null, cache_write_12h_price: 2e-6, cache_read_price: null, per_request_price: null }]
    }
    const wrapper = mountCards([model], 0.5)
    try {
      const dialog = await openDetails(wrapper)
      expect(dialog.get(section(intervals ? 'context' : 'paid')).get(price('cache_write_12h_price')).text()).toBe('$1.00')
      expect(dialog.find(price('cache_write_1h_price')).exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    { enabled: true, multiplier: 1, userRate: 0.05, expected: 1 },
    { enabled: true, multiplier: 0.5, userRate: null, expected: 0.5 },
    { enabled: true, multiplier: 0, userRate: 0.05, expected: 0 },
    { enabled: true, multiplier: -1, userRate: null, expected: 0 },
    { enabled: false, multiplier: 1, userRate: 0.05, expected: 0.05 },
    { enabled: false, multiplier: 1, userRate: null, expected: 0.15 }
  ])('uses the video billing multiplier $expected when independent=$enabled', async (tc) => {
    const model = tokenModel({ name: 'video-test' })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 2
    const wrapper = mountCards([model], 0.15, tc.userRate, {
      imageRateIndependent: true,
      imageRateMultiplier: 9,
      videoRateIndependent: tc.enabled,
      videoRateMultiplier: tc.multiplier
    })
    try {
      expect(wrapper.text()).toContain(`$${(2 * tc.expected).toFixed(2)}`)
      const rateCell = (await openDetails(wrapper)).get('[data-price-rate] span:last-child')
      if (tc.enabled) expect(rateCell.text()).toBe(`${tc.expected}x`)
      else expect(rateCell.text()).toContain(`${tc.expected}x`)
    } finally {
      wrapper.unmount()
    }
  })

  it.each([null, 0, 2])('uses only an explicit 8K original image price (%s)', async original => {
    const model = tokenModel()
    const tier = { ...model.pricing!, min_tokens: 0, max_tokens: null, tier_label: '8K', per_request_price: 4 }
    model.pricing = { ...model.pricing!, billing_mode: 'image', intervals: [tier] }
    model.original_pricing = {
      ...model.pricing, per_request_price: 1,
      intervals: original == null ? [] : [{ ...tier, per_request_price: original }]
    }
    const dialog = await openDetails(mountCards([model], 1))
    for (const id of ['paid', 'resolution']) {
      const block = dialog.get(section(id))
      expect(block.get('[data-original-field]').text()).toContain(original == null ? '-' : '$' + original.toFixed(2))
      expect(block.get('[data-price-field]').text()).toContain('$4.00')
    }
  })

  it('applies video independent rates to resolution tiers', async () => {
    const model = tokenModel({ name: 'video-tier-test' })
    model.pricing!.billing_mode = 'video'
    model.pricing!.intervals = [{
      min_tokens: 0, max_tokens: null, tier_label: '720p',
      input_price: null, output_price: null, cache_write_price: null,
      cache_read_price: null, per_request_price: 2
    }]
    model.original_pricing = {
      ...model.pricing!, intervals: [{ ...model.pricing!.intervals[0], per_request_price: 3 }]
    }
    const wrapper = mountCards([model], 0.15, 0.05, {
      videoRateIndependent: true, videoRateMultiplier: 0.5
    })
    const resolution = (await openDetails(wrapper)).get(section('resolution'))
    expect(resolution.text()).toContain('720p')
    expect(resolution.get('[data-original-field]').text()).toContain('$3.00')
    expect(resolution.get('[data-price-field]').text()).toContain('$1.00')
    expect(wrapper.text()).toContain('$1.00')
    wrapper.unmount()
  })

  it('倍率为 1 时展示渠道单价原值($/1M),价格保底 2 位小数', async () => {
    const wrapper = mountCards([tokenModel()], 1)
    const text = (await openDetails(wrapper)).text()
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    // 缓存写 / 读(超过 2 位小数原样保留)
    expect(text).toContain('$3.75')
    expect(text).toContain('$0.30')
    // 倍率列
    expect(text).toContain('1x')
  })

  it('shows all configured reasoning multipliers in level order', async () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 3, none: 0.5, high: 1.5 }
    const wrapper = await openDetails(mountCards([model], 1))

    const badges = wrapper.findAll('[data-reasoning-effort]')
    expect(badges.map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['none', 'high', 'max'])
    expect(badges.every(badge => badge.attributes('title') === 'modelPlaza.table.reasoningMultiplierHint')).toBe(true)
    expect(wrapper.text()).toContain('modelPlaza.table.reasoningMultiplierBadge')
  })

  it('does not show automatic reasoning charges for an unconfigured Fable model', async () => {
    const wrapper = await openDetails(mountCards([tokenModel({ name: 'claude-fable-5-1' })], 1))
    expect(wrapper.find('[data-reasoning-effort]').exists()).toBe(false)
  })

  it('omits invalid or unsupported multipliers from display', async () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 0, high: Infinity, unknown: 2, low: 1 }
    const wrapper = await openDetails(mountCards([model], 1))
    expect(wrapper.findAll('[data-reasoning-effort]').map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['low'])
  })

  it('倍率 ≠ 1 时价格列为折后实付价', async () => {
    const wrapper = mountCards([tokenModel()], 0.5)
    const paid = (await openDetails(wrapper)).get(section('paid'))
    // 实付 = 3 × 0.5 / 15 × 0.5
    expect(paid.get(price('input_price')).text()).toBe('$1.50')
    expect(paid.get(price('output_price')).text()).toBe('$7.50')
    expect(paid.get('[data-original-field="input_price"]').text()).toBe('$3.00')
    expect(paid.get('[data-original-field="output_price"]').text()).toBe('$15.00')
    expect(paid.text()).toContain('0.5x')
  })

  it('用户专属倍率覆盖分组倍率,并划线展示原倍率', async () => {
    const wrapper = mountCards([tokenModel()], 1, 0.8)
    const dialog = await openDetails(wrapper)
    const text = dialog.text()
    // 实付按 0.8:3 × 0.8 = 2.4
    expect(text).toContain('$2.40')
    expect(text).toContain('$12.00')
    // 倍率列:原倍率划线 + 专属倍率
    const struck = dialog.find('[data-price-rate] .line-through')
    expect(struck.exists()).toBe(true)
    expect(struck.text()).toBe('1x')
    expect(text).toContain('0.8x')
  })

  it('按模型名降序(新版本号在前)', () => {
    const older = tokenModel({ name: 'gpt-5.5' })
    const newer = tokenModel({ name: 'gpt-5.6-sol' })

    const wrapper = mountCards([older, newer], 1)
    const names = wrapper.findAll('li > div > h3').map(heading => heading.text())
    expect(names).toEqual(['gpt-5.6-sol', 'gpt-5.5'])
  })

  it('按图片/按次计费的模型沉到末尾', () => {
    const image = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.002,
        intervals: []
      }
    })
    const pricier = tokenModel({
      name: 'gpt-5.6-terra',
    })
    const cheaper = tokenModel({
      name: 'gpt-5.6-luna',
    })

    const wrapper = mountCards([pricier, image, cheaper], 1)
    const names = wrapper.findAll('li > div > h3').map(heading => heading.text())
    expect(names[0]).toBe('gpt-5.6-terra')
    expect(names[1]).toBe('gpt-5.6-luna')
    // 首列含「按图片计费」徽章文本,只断言模型名
    expect(names[2]).toContain('gpt-image-2')
  })

  it('详情展示实付的输入输出和缓存价格', async () => {
    const wrapper = mountCards([tokenModel()], 1)
    expect(wrapper.findAll('li dd')).toHaveLength(4)
    const dialog = await openDetails(wrapper)
    expect(dialog.get(section('paid')).findAll('[data-price-field]')).toHaveLength(4)
  })

  it('实付价分别展示自定义 5m 与 1h 缓存写入价', async () => {
    const model = tokenModel()
    model.pricing!.cache_write_1h_price = 7e-6

    const wrapper = (await openDetails(mountCards([model], 1))).get(section('paid'))
    expect(wrapper.text()).toContain('$3.75')
    expect(wrapper.text()).toContain('$7.00')
    expect(wrapper.get(price('cache_write_1h_price')).text()).toBe('$7.00')
  })

  it('per_request 模型按单次价 × 倍率展示', () => {
    const model = tokenModel({
      name: 'search-tool',
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.04,
        intervals: []
      }
    })
    const wrapper = mountCards([model], 0.5)
    const text = wrapper.text()
    // 0.04 × 0.5 = 0.02,scale=1
    expect(text).toContain('$0.02')
    expect(text).toContain('modelPlaza.table.perRequest')
    // 单位后缀跟在价格后(按次 → / 次)
    expect(text).toContain('modelPlaza.table.perUnitRequest')
  })

  it('视频独立倍率开启时,金额与倍率列均覆盖用户专属倍率并按秒展示', async () => {
    const model = tokenModel({
      name: 'grok-imagine-video-1',
      pricing: {
        billing_mode: 'video',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.08,
        intervals: []
      }
    })
    const wrapper = mountCards([model], 0.15, 0.1, {
      videoRateIndependent: true,
      videoRateMultiplier: 0.25
    })
    const text = wrapper.text()

    expect(text).toContain('$0.02')
    expect(text).not.toContain('$0.008')
    expect(text).toContain('modelPlaza.table.perSecond')
    expect(text).toContain('modelPlaza.table.perUnitSecond')
    expect((await openDetails(wrapper)).get('[data-price-rate] span:last-child').text()).toBe('0.25x')
  })

  it('视频独立倍率为 0 时金额与倍率列保留 0,不回退到默认倍率', async () => {
    const model = tokenModel({
      name: 'video-zero-rate',
      pricing: {
        billing_mode: 'video',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.08,
        intervals: []
      }
    })
    const wrapper = mountCards([model], 0.15, 0.1, {
      videoRateIndependent: true,
      videoRateMultiplier: 0
    })

    expect(wrapper.text()).toContain('$0.00')
    expect((await openDetails(wrapper)).get('[data-price-rate] span:last-child').text()).toBe('0x')
  })

  it('视频独立倍率关闭或旧响应缺少字段时回退到用户专属倍率', async () => {
    const model = tokenModel({
      name: 'video-fallback',
      pricing: {
        billing_mode: 'video',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.08,
        intervals: []
      }
    })

    const closed = mountCards([model], 0.15, 0.1, {
      videoRateIndependent: false,
      videoRateMultiplier: 0.25
    })
    const oldResponse = mountCards([model], 0.15, 0.1)
    for (const wrapper of [closed, oldResponse]) {
      expect(wrapper.text()).toContain('$0.008')
      expect((await openDetails(wrapper)).get('[data-price-rate] span:last-child').text()).toContain('0.1x')
      expect(wrapper.text()).not.toContain('NaN')
    }
  })

  it('计费模式决定单位,模型名含 video 的 per_request 仍按次', () => {
    const model = tokenModel({
      name: 'grok-imagine-video-but-request',
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.08,
        intervals: []
      }
    })
    const wrapper = mountCards([model], 1)
    const text = wrapper.text()

    expect(text).toContain('modelPlaza.table.perRequest')
    expect(text).toContain('modelPlaza.table.perUnitRequest')
    expect(text).not.toContain('modelPlaza.table.perSecond')
    expect(text).not.toContain('modelPlaza.table.perUnitSecond')
  })

  it('token 模型详情展示上下文档位并按倍率折算', async () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 3e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: 200000,
            tier_label: '',
            input_price: 3e-6,
            output_price: 1.5e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          },
          {
            min_tokens: 200000,
            max_tokens: null,
            tier_label: '',
            input_price: 6e-6,
            output_price: 3e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          }
        ]
      }
    })
    const wrapper = mountCards([model], 0.5)
    const text = (await openDetails(wrapper)).get(section('context')).text()
    // 区间标签按 token 数生成
    expect(text).toContain('≤200K')
    expect(text).toContain('>200K')
    // 折后:输入 1.5 / 3,输出 7.5 / 15
    expect(text).toContain('$1.50')
    expect(text).toContain('$7.50')
    expect(text).toContain('$15.00')
  })

  it('仅配置区间倍率时按基础价格展示 input/output/cache 各档价格', async () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 10e-6,
        output_price: 50e-6,
        cache_write_price: 12.5e-6,
        cache_write_1h_price: 12.5e-6,
        cache_read_price: 2e-6,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [{
          min_tokens: 272000,
          max_tokens: null,
          tier_label: '>272K',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_write_1h_price: null,
          cache_read_price: null,
          input_multiplier: 2,
          output_multiplier: 1.5,
          cache_write_multiplier: 2,
          cache_read_multiplier: 2,
          per_request_price: null
        }]
      }
    })

    const text = (await openDetails(mountCards([model], 1))).get(section('context')).text()
    expect(text).toContain('$20.00')
    expect(text).toContain('$75.00')
    expect(text).toContain('$25.00')
    expect(text).toContain('$4.00')
    model.pricing!.intervals.unshift({
      ...model.pricing!.intervals[0], min_tokens: 0, max_tokens: 272000,
      tier_label: '<=272K', cache_write_multiplier: null, cache_read_multiplier: null
    })
    const context = (await openDetails(mountCards([model], 1))).get(section('context'))
    expect(context.text()).toContain('$12.50')
    expect(context.text()).toContain('$2.00')
    expect(context.text()).toContain('$25.00')
    expect(context.text()).toContain('$4.00')
  })

  it('生图独立倍率开启时,按图价格 × 独立倍率,不乘分组倍率;倍率列展示独立倍率', async () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      }
    })
    const wrapper = mountCards([model], 0.1, null, {
      imageRateIndependent: true,
      imageRateMultiplier: 1
    })
    const text = wrapper.text()
    // 0.02 × 1(独立倍率),而非 0.02 × 0.1
    expect(text).toContain('$0.02')
    expect(text).not.toContain('$0.002')
    // 倍率列展示独立倍率 1x,而非分组倍率 0.1x
    const rateCell = (await openDetails(wrapper)).get('[data-price-rate] span:last-child')
    expect(rateCell.text()).toBe('1x')
  })

  it('生图独立倍率关闭时,按图价格仍乘分组/专属生效倍率', async () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.2,
        intervals: []
      }
    })
    const wrapper = mountCards([model], 0.1, null, { imageRateIndependent: false })
    const text = wrapper.text()
    expect(text).toContain('$0.02')
    const rateCell = (await openDetails(wrapper)).get('[data-price-rate] span:last-child')
    expect(rateCell.text()).toBe('0.1x')
  })

  it('按图模型主行展示阶梯芯片,不把 image_output_price(每 token)当按次价', async () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        // 每 token 图片输出价:不应被当作按次单价展示
        image_output_price: 3e-5,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.01
          },
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '2K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      }
    })
    const wrapper = mountCards([model], 0.1)
    expect(wrapper.text()).toContain('$0.001')
    expect(wrapper.text()).not.toContain('$0.002')
    const text = (await openDetails(wrapper)).text()
    expect(text).toContain('modelPlaza.table.perImage')
    // 芯片:1K $0.001 / 2K $0.002,单位后缀内嵌(按图 → / 张)
    expect(text).toContain('1K')
    expect(text).toContain('$0.001')
    expect(text).toContain('2K')
    expect(text).toContain('$0.002')
    expect(text).toContain('modelPlaza.table.perUnitImage')
    // 旧 bug:image_output_price × 0.1 = 0.000003 被当按次价
    expect(text).not.toContain('$0.000003')
  })

  it('Composite 分组中相同模型名按具体平台分别展示徽章', () => {
    const anthropic = tokenModel({ name: 'shared-model', platform: 'anthropic' })
    const openai = tokenModel({ name: 'shared-model', platform: 'openai' })
    const wrapper = mount(PlazaModelCards, {
      props: {
        models: [anthropic, openai],
        platform: 'composite',
        rateMultiplier: 1
      }
    })

    const rows = wrapper.findAll('li')
    expect(rows).toHaveLength(2)
    expect(rows.map((row) => row.get('h3').text() + row.get('p').text())).toEqual([
      'shared-modelAnthropic',
      'shared-modelOpenAI'
    ])
    expect(wrapper.text()).toContain('Anthropic')
    expect(wrapper.text()).toContain('OpenAI')
  })
})

describe('PlazaModelCards 长上下文阶梯', () => {
  function ladderIntervals() {
    return [
      {
        min_tokens: 0,
        max_tokens: 272000,
        tier_label: '≤272K',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        per_request_price: null
      },
      {
        min_tokens: 272000,
        max_tokens: null,
        tier_label: '>272K',
        input_price: 1e-5,
        output_price: 4.5e-5,
        cache_write_price: 1.25e-5,
        cache_read_price: 1e-6,
        per_request_price: null
      }
    ]
  }

  function ladderModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return tokenModel({
      name: 'gpt-5.6-sol',
      platform: 'openai',
      pricing: {
        billing_mode: 'token',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: ladderIntervals()
      },
      long_context_basis: 'whole_request',
      ...overrides
    })
  }

  it.each([false, true])('preserves all original boundaries with flat or differently tiered paid pricing (%s)', async flat => {
    const model = ladderModel()
    model.original_pricing = {
      ...model.pricing!,
      intervals: [
        { ...ladderIntervals()[0], max_tokens: 100000, tier_label: '≤100K', input_price: 2e-6 },
        { ...ladderIntervals()[1], min_tokens: 100000, tier_label: '>100K', input_price: 4e-6 }
      ]
    }
    if (flat) model.pricing!.intervals = []
    const dialog = await openDetails(mountCards([model], 0.5))
    const context = dialog.get(section('context'))
    expect(context.get('[role="region"]').attributes('tabindex')).toBe('0')
    expect(context.findAll('th[scope=colgroup]').map(cell => cell.text())).toEqual(
      flat ? ['≤100K', '>100K'] : ['≤100K', '100K–272K', '>272K']
    )
    expect(context.findAll('[data-original-field="input_price"]').map(cell => cell.text())).toEqual(
      flat ? ['$2.00', '$4.00'] : ['$2.00', '$4.00', '$4.00']
    )
    expect(context.findAll(price('input_price')).map(cell => cell.text())).toEqual(
      flat ? ['$2.50', '$2.50'] : ['$2.50', '$2.50', '$5.00']
    )
  })

  it('compares corresponding context tiers, including zero and multiplier-based channel prices', async () => {
    const model = ladderModel()
    model.original_currency = 'CNY'
    model.original_pricing = {
      ...model.pricing!, input_price: 4e-6,
      intervals: [
        { ...ladderIntervals()[1], input_price: null, input_multiplier: 3 },
        { ...ladderIntervals()[0], input_price: 0 }
      ]
    }
    const dialog = await openDetails(mountCards([model], 0.5))
    const table = dialog.get(section('context')).get('table')
    expect(table.findAll('[data-original-field="input_price"]').map(cell => cell.text())).toEqual(['¥0.00', '¥12.00'])
    expect(table.findAll(price('input_price')).map(cell => cell.text())).toEqual(['$2.50', '$5.00'])
    expect(table.findAll('th[scope=colgroup]').map(cell => cell.text())).toEqual(['≤272K', '>272K'])
  })

  it('实付上下文档位各自显示缓存读写，并按倍率折算', async () => {
    const dialog = await openDetails(mountCards([ladderModel()], 0.5))
    const table = dialog.get(section('context')).get('table')
    expect(table.findAll('th[scope=colgroup]').map(column => column.text())).toEqual(['≤272K', '>272K'])
    expect(table.findAll('[data-original-field="input_price"]').map(cell => cell.text())).toEqual(['$5.00', '$10.00'])
    expect(table.findAll(price('cache_write_price')).map(cell => cell.text())).toEqual(['$3.125', '$6.25'])
    expect(table.findAll(price('cache_read_price')).map(cell => cell.text())).toEqual(['$0.25', '$0.50'])
    expect(table.findAll(price('input_price')).map(cell => cell.text())).toEqual(['$2.50', '$5.00'])
    expect(table.findAll(price('output_price')).map(cell => cell.text())).toEqual(['$15.00', '$22.50'])
  })

  it('缓存期限只在有配置的档位显示金额，并保留同一费用行', async () => {
    const model = ladderModel()
    const tiers = model.pricing!.intervals!
    tiers[0].cache_write_price = null
    tiers[0].cache_write_12h_price = 8e-6
    tiers[1].cache_write_1h_price = 3e-6
    const dialog = await openDetails(mountCards([model], 0.5))
    const table = dialog.get(section('context')).get('table')
    expect(table.findAll(price('cache_write_1h_price')).map(cell => cell.text())).toEqual(['–', '$1.50'])
    expect(table.findAll(price('cache_write_12h_price')).map(cell => cell.text())).toEqual(['$4.00', '–'])
  })

  it('按整单或超出部分计价时，不显示表格底部说明', async () => {
    const whole = await openDetails(mountCards([ladderModel()], 1))
    expect(whole.get(section('context')).text()).not.toContain('modelPlaza.table.tierHint')
    expect(whole.get(section('context')).get('header').attributes('title')).toBe('modelPlaza.table.tierHint')
    const marginal = await openDetails(mountCards([ladderModel({ long_context_basis: 'marginal' })], 1))
    expect(marginal.get(section('context')).text()).not.toContain('modelPlaza.table.tierHintMarginal')
    expect(marginal.get(section('context')).get('header').attributes('title')).toBe('modelPlaza.table.tierHintMarginal')
  })

  it('无标签的多档按区间生成统一形态(≤上限 / >下限),并按下限升序展示', async () => {
    const model = ladderModel({
      pricing: {
        ...ladderModel().pricing!,
        // 故意乱序:展示必须按上下文从低到高
        intervals: [
          { ...ladderIntervals()[1], min_tokens: 1000000, tier_label: '' },
          { ...ladderIntervals()[0], min_tokens: 100000, max_tokens: 200000, tier_label: '' },
          { ...ladderIntervals()[0], max_tokens: 100000, tier_label: '' },
          { ...ladderIntervals()[1], min_tokens: 200000, max_tokens: 1000000, tier_label: '' }
        ]
      }
    })
    const rows = (await openDetails(mountCards([model], 1))).get(section('context')).findAll('th[scope=colgroup]')
    expect(rows.map((r) => r.text())).toEqual(['≤100K', '100K–200K', '200K–1M', '>1M'])
  })

  it('实付无阶梯时保留两项缓存标准价格', async () => {
    const wrapper = mountCards([tokenModel()], 1)
    const dialog = await openDetails(wrapper)
    const paid = dialog.get(section('paid'))
    expect(paid.get(price('cache_write_price')).text()).toBe('$3.75')
    expect(paid.get(price('cache_read_price')).text()).toBe('$0.30')
    expect(dialog.find(section('context')).exists()).toBe(false)
  })
})

describe('PlazaModelCards 分时计价', () => {
  function timePricedModel() {
    return tokenModel({
      name: 'deepseek-chat',
      platform: 'deepseek',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [
          { start_time: '00:30', end_time: '08:30:00', multiplier: 0.5 },
          { start_time: '18:00', end_time: '22:00', multiplier: 1.2 }
        ]
      }
    })
  }

  it('groups every period and its context tiers in one table without a visible timezone hint', async () => {
    const model = timePricedModel()
    model.pricing!.intervals = [0, 1000].map(min => ({
      ...model.pricing!, min_tokens: min, max_tokens: min ? null : 1000, tier_label: '', input_price: min ? 6e-6 : 3e-6
    }))
    const dialog = await openDetails(mountCards([model], 0.8))
    const time = dialog.get(section('time'))
    expect(time.findAll('table')).toHaveLength(1)
    expect(time.text()).toContain('modelPlaza.detail.paidPrice')
    expect(time.text()).not.toContain('Asia/Shanghai')
    expect(time.findAll(price('input_price')).map(cell => cell.text())).toEqual(['$1.20', '$2.40', '$2.88', '$5.76'])
  })

  it('标准价留在卡面，详情逐时段展示折算价格和生效倍率', async () => {
    const wrapper = mountCards([timePricedModel()], 0.8)
    expect(wrapper.findAll('li')).toHaveLength(1)
    expect(wrapper.get('li h3').text()).toBe('deepseek-chat')
    expect(wrapper.get(price('input_price')).text()).toBe('$2.40')
    expect(wrapper.text()).not.toContain('00:30–08:30')
    const dialog = await openDetails(wrapper)
    expect(dialog.get(section('paid')).get('[data-price-rate]').text()).toContain('0.8x')
    const night = dialog.get(section('time'))
    expect(night.text()).not.toContain('Asia/Shanghai')
    expect(night.get(price('input_price')).text()).toBe('$1.20')
    expect(night.get(price('output_price')).text()).toBe('$6.00')
    expect(night.get(price('cache_write_price')).text()).toBe('$1.50')
    expect(night.get('[data-price-rate]').text()).toContain('0.4x')
    const evening = dialog.get(section('time'))
    expect(evening.text()).toContain('18:00–22:00')
    expect(night.text()).toContain('00:30–08:30')
    expect(evening.get('[data-period="18:00–22:00"]' + price('input_price')).text()).toBe('$2.88')
    expect(evening.get('[data-period="18:00–22:00"] [data-price-rate]').text()).toContain('0.96x')
  })

  it('仅工作日生效时隐藏表格底部说明', async () => {
    const model = timePricedModel()
    model.time_pricing!.weekdays_only = true
    const dialog = await openDetails(mountCards([model], 1))
    const night = dialog.get(section('time'))
    expect(night.text()).not.toContain('modelPlaza.table.timePricingRowHintWeekdays')
    expect(night.text()).not.toContain('Asia/Shanghai')
    expect(night.get('header').attributes('title')).toContain('modelPlaza.table.timePricingRowHintWeekdays')
  })

  it('每日生效时隐藏表格底部说明', async () => {
    const dialog = await openDetails(mountCards([timePricedModel()], 1))
    const night = dialog.get(section('time'))
    expect(night.text()).not.toContain('modelPlaza.table.timePricingRowHint Asia/Shanghai')
    expect(night.get('header').attributes('title')).toContain('modelPlaza.table.timePricingRowHint Asia/Shanghai')
  })

  it('隐藏高峰说明，基础价格和时段倍率保持标准口径', async () => {
    const wrapper = mountCards([timePricedModel()], 0.8, null, {
      peakWindow: '14:00-18:00 ×1.5 (UTC+08:00)',
      peakRateMultiplier: 1.5
    })
    const dialog = await openDetails(wrapper)
    const night = dialog.get(section('time'))
    expect(night.text()).not.toContain('modelPlaza.table.timePricingRowHintPeak')
    expect(night.get('header').attributes('title')).toContain('modelPlaza.table.timePricingRowHintPeak')
    expect(night.get(price('input_price')).text()).toBe('$1.20')
    expect(night.get('[data-price-rate]').text()).toContain('0.4x')
  })

  it('分组未启用高峰时省略高峰披露', async () => {
    const dialog = await openDetails(mountCards([timePricedModel()], 1))
    expect(dialog.get(section('time')).text()).not.toContain('modelPlaza.table.timePricingRowHintPeak')
  })

  it('无分时倍率时只展示标准价', async () => {
    const wrapper = mountCards([tokenModel()], 1)
    expect(wrapper.findAll('li')).toHaveLength(1)
    const dialog = await openDetails(wrapper)
    expect(dialog.find(section('time')).exists()).toBe(false)
  })
})

// Max 组响应只下发基础模型，AG 组响应只下发 thinking 模型；表格按收到的 models 逐行渲染，不按名字后缀增删行。
describe('PlazaModelCards Max 与 AG thinking 分组响应', () => {
  function maxBase(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return tokenModel({ name: 'claude-opus-4-6', platform: 'anthropic', ...overrides })
  }

  function agThinking(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return tokenModel({ name: 'claude-opus-4-6-thinking', platform: 'antigravity', ...overrides })
  }

  function rowNames(wrapper: ReturnType<typeof mountCards>): string[] {
    return wrapper.findAll('li > div > h3').map(heading => heading.text())
  }

  it('Max 基础模型单独成组时只渲染一行，名称原样', () => {
    expect(rowNames(mountCards([maxBase()], 1))).toEqual(['claude-opus-4-6'])
  })

  it('AG thinking 模型单独成组时只渲染一行，保留 -thinking 后缀', () => {
    expect(rowNames(mountCards([agThinking()], 1))).toEqual(['claude-opus-4-6-thinking'])
  })

  it('同表出现基础名与 thinking 名时各自成行，不合并也不去后缀', () => {
    expect(rowNames(mountCards([maxBase(), agThinking()], 1)).sort())
      .toEqual(['claude-opus-4-6', 'claude-opus-4-6-thinking'])
  })

  it('Max 与 AG 各自使用本组倍率折算价格与倍率列，互不串用', async () => {
    const max = mountCards([maxBase()], 1.5)
    const ag = mountCards([agThinking()], 0.8)
    const maxDialog = await openDetails(max)
    const agDialog = await openDetails(ag)
    // 输入价 3e-6 $/token：Max × 1.5 → $4.50，AG × 0.8 → $2.40
    expect(maxDialog.text()).toContain('$4.50')
    expect(maxDialog.text()).toContain('1.5x')
    expect(maxDialog.text()).not.toContain('0.8x')
    expect(agDialog.text()).toContain('$2.40')
    expect(agDialog.text()).toContain('0.8x')
    expect(agDialog.text()).not.toContain('1.5x')
  })

  it('token 行单位保持每百万 token，thinking 行不出现按次或按秒单位', () => {
    const text = mountCards([maxBase(), agThinking()], 1).text()
    expect(text).toContain('$ / 1M tokens')
    expect(text).not.toContain('modelPlaza.table.perUnitRequest')
    expect(text).not.toContain('modelPlaza.table.perUnitSecond')
  })

  it('按次计费的 thinking 模型仍按次展示，单价乘本行倍率', () => {
    const model = agThinking({
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.04,
        intervals: []
      }
    })
    const text = mountCards([model], 0.5).text()
    // 0.04 × 0.5 = 0.02；单位跟随计费模式，不跟随模型名
    expect(text).toContain('$0.02')
    expect(text).toContain('modelPlaza.table.perUnitRequest')
    expect(text).not.toContain('modelPlaza.table.perUnitSecond')
  })
})

it('displays custom duration tiers and per-second prices together', async () => {
  const model = tokenModel({ name: 'custom-video', platform: 'openai' })
  model.pricing = {
    ...model.pricing!,
    billing_mode: 'video',
    video_request_price_tiers: [
      { resolution: '704p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 1.2 },
      { resolution: '704p', min_duration_seconds: 5, max_duration_seconds: 10, per_request_price: 2.4 },
      { resolution: '928p', min_duration_seconds: 0, max_duration_seconds: 10, per_request_price: 3.6 }
    ],
    intervals: [
      { tier_label: '672p', min_tokens: 0, max_tokens: null, per_request_price: 0.23 },
      { tier_label: '1536p', min_tokens: 0, max_tokens: null, per_request_price: 0.45 }
    ]
  }
  const paid = (await openDetails(mountCards([model], 1))).get(section('paid'))
  expect(paid.get(price('video-704p-0-5')).text()).toContain('$1.20')
  expect(paid.get(price('video-704p-5-10')).text()).toContain('$2.40')
  expect(paid.get(price('video-928p-0-10')).text()).toContain('$3.60')
  expect(paid.get(price('second-672p')).text()).toContain('$0.23')
  expect(paid.get(price('second-1536p')).text()).toContain('$0.45')
})

it('keeps a custom resolution separate from the opposite price card fallback', async () => {
  const model = tokenModel({ name: 'custom-video', platform: 'openai', original_currency: 'CNY' })
  model.pricing = { ...model.pricing!, billing_mode: 'video', video_request_price_tiers: [
    { resolution: '704p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 1.2 }
  ] }
  model.original_pricing = { ...model.pricing, video_request_price_tiers: [
    { resolution: '', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 2.4 }
  ] }
  const paid = (await openDetails(mountCards([model], 1))).get(section('paid'))
  expect(paid.get('[data-original-field="video-704p-0-5"]').text()).toBe('-')
  expect(paid.get('[data-original-field="video--0-5"]').text()).toContain('¥2.40')
})
