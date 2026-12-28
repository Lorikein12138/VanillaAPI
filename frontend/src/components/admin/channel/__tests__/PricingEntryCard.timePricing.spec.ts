import { flushPromises, shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import { apiIntervalsToForm, formVideoTiersToAPI, validateVideoTiers, type PricingFormEntry } from '../types'
import channelsAPI from '@/api/admin/channels'

vi.mock('@/api/admin/channels', () => ({
  default: { getModelDefaultPricing: vi.fn() },
}))

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function createEntry(billingMode: PricingFormEntry['billing_mode'] = 'token'): PricingFormEntry {
  return {
    models: [],
    billing_mode: billingMode,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [{ start_time: '09:00', end_time: '12:00', multiplier: '2.00' }],
    },
  }
}

describe('PricingEntryCard time pricing visibility', () => {
  it('is hidden by default', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry() },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(false)
  })

  it('is shown for token pricing when explicitly enabled', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), enableTimePricing: true },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(true)
  })

  it('is hidden for non-token pricing even when explicitly enabled', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry('per_request'), enableTimePricing: true },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(false)
  })

  it('clears time periods when changing billing mode', () => {
    const entry = createEntry()
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry, enableTimePricing: true },
    })

    wrapper.findComponent({ name: 'Select' }).vm.$emit('update:modelValue', 'image')

    expect(wrapper.emitted('update')?.[0]?.[0]).toEqual({
      ...entry,
      billing_mode: 'image',
      intervals: [],
      time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
    })
    expect(entry.time_pricing.periods).toHaveLength(1)
  })
})

describe('PricingEntryCard request multipliers', () => {
  it('shows Fast and Flex controls only when explicitly enabled', () => {
    const hidden = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(hidden.text()).not.toContain('admin.channels.form.fastMultiplier')

    const shown = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), enableTierMultipliers: true },
    })
    expect(shown.text()).toContain('admin.channels.form.fastMultiplier')
    expect(shown.text()).toContain('admin.channels.form.flexMultiplier')
    expect(shown.text()).toContain('admin.channels.form.reasoningEffortMultipliers')
  })

  it.each(['token', 'per_request', 'image', 'video'] as const)('supports every reasoning level for %s pricing and account statistics', billingMode => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: createEntry(billingMode) } })
    expect(wrapper.findAll('[data-reasoning-effort]').map(input => input.attributes('data-reasoning-effort')))
      .toEqual(['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
  })

  it('edits levels independently, then clears individual and all overrides', async () => {
    const entry = { ...createEntry(), reasoning_effort_multipliers: { high: 1.5, max: 3 } }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    const update = () => wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry

    await wrapper.get('[data-reasoning-effort="high"]').setValue('0.75')
    expect(update().reasoning_effort_multipliers).toEqual({ high: '0.75', max: 3 })
    expect(entry.reasoning_effort_multipliers.high).toBe(1.5)
    await wrapper.setProps({ entry: update() })

    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    expect(update().reasoning_effort_multipliers).toEqual({ high: '0.75' })
    await wrapper.setProps({ entry: update() })

    await wrapper.get('[data-testid="reasoning-effort-multipliers"] button').trigger('click')
    expect(update().reasoning_effort_multipliers).toBeNull()
    await wrapper.setProps({ entry: update() })
    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="high"]').element.value).toBe('')
  })

  it('clearing the last configured level restores default billing', async () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { max: 3 } } },
    })
    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    expect((wrapper.emitted('update')![0][0] as PricingFormEntry).reasoning_effort_multipliers).toBeNull()
  })

  it('marks invalid multipliers and shows a validation error', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { high: 0, max: 2 } } },
    })
    expect(wrapper.get('[data-reasoning-effort="high"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('[data-reasoning-effort="max"]').attributes('aria-invalid')).toBe('false')
    expect(wrapper.get('[role="alert"]').text()).toContain('reasoningEffortMultiplierPositive')
  })

  it('does not assign a model-specific multiplier to Fable', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), models: ['claude-fable-5-1'] } },
    })
    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="max"]').element.value).toBe('')
    expect(wrapper.get('[data-reasoning-effort="max"]').attributes('placeholder'))
      .toBe('admin.channels.form.reasoningEffortMultiplierDefault')
  })

  it('keeps custom effort multipliers when auto-filling model token prices', async () => {
    vi.mocked(channelsAPI.getModelDefaultPricing).mockResolvedValue({
      found: true, input_price: 3e-6, output_price: 15e-6,
    })
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { high: 0.5 } } },
    })
    wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', ['example-model'])
    await flushPromises()
    expect(wrapper.emitted('update')!.at(-1)![0]).toMatchObject({
      models: ['example-model'], input_price: 3, output_price: 15,
      reasoning_effort_multipliers: { high: 0.5 },
    })
  })

  it('does not auto-fill prices when adding a model to an entry that already has models', async () => {
    vi.mocked(channelsAPI.getModelDefaultPricing).mockClear()
    vi.mocked(channelsAPI.getModelDefaultPricing).mockResolvedValue({
      found: true, input_price: 2e-6, output_price: 10e-6,
    })
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), models: ['gpt-5.5', 'gpt-6-sol'] } },
    })
    wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', ['gpt-5.5', 'gpt-6-sol', 'gpt-6-astra'])
    await flushPromises()
    expect(channelsAPI.getModelDefaultPricing).not.toHaveBeenCalled()
    const updates = wrapper.emitted('update')!
    expect(updates).toHaveLength(1)
    expect(updates[0][0]).toMatchObject({
      models: ['gpt-5.5', 'gpt-6-sol', 'gpt-6-astra'], input_price: null, output_price: null,
      cache_write_price: null, cache_read_price: null,
    })
  })

  it('does not auto-fill prices when several models are added to an empty entry at once', async () => {
    vi.mocked(channelsAPI.getModelDefaultPricing).mockClear()
    vi.mocked(channelsAPI.getModelDefaultPricing).mockResolvedValue({
      found: true, input_price: 2e-6, output_price: 10e-6,
    })
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry() },
    })
    wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', ['claude-opus-5', 'claude-sonnet-5'])
    await flushPromises()
    expect(channelsAPI.getModelDefaultPricing).not.toHaveBeenCalled()
    expect(wrapper.emitted('update')!.at(-1)![0]).toMatchObject({ input_price: null, output_price: null })
  })
})


describe('video request tiers', () => {
  it('preserves zero and accepts adjacent intervals with resolution-specific precedence', () => {
    const entry = { ...createEntry('video'), video_request_price_tiers: [
      { resolution: '', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '0' },
      { resolution: '', min_duration_seconds: 5, max_duration_seconds: '', per_request_price: '0.25' },
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '0.40' },
    ] }
    expect(validateVideoTiers(entry, key => key)).toBeNull()
    expect(formVideoTiersToAPI(entry)).toEqual([
      { resolution: '', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 0 },
      { resolution: '', min_duration_seconds: 5, max_duration_seconds: null, per_request_price: 0.25 },
      { resolution: '720p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: 0.40 },
    ])
    entry.video_request_price_tiers[1].min_duration_seconds = 4
    expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoTierOverlap')
    entry.video_request_price_tiers[1].min_duration_seconds = 5
    entry.video_request_price_tiers[1].per_request_price = ''
    expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoTierInvalid')
    expect(formVideoTiersToAPI({ ...entry, billing_mode: 'audio' })).toEqual([])
  })

  it('adds a distinct per-video tier', async () => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: createEntry('video') } })
    await wrapper.get('[data-testid="add-video-request-tier"]').trigger('click')
    const entry = wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry
    expect(entry.video_request_price_tiers).toEqual([{ resolution: '', min_duration_seconds: 0, max_duration_seconds: null, per_request_price: null }])
    await wrapper.setProps({ entry })
    const tierRow = wrapper.get('[aria-label="common.remove"]')
    await tierRow.trigger('click')
    expect((wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry).video_request_price_tiers).toEqual([])
  })
})

describe('custom video resolution tiers', () => {
  it('normalizes custom labels before comparing duration ranges', () => {
    const entry = { ...createEntry('video'), video_request_price_tiers: [
      { resolution: '672', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '1' },
      { resolution: '1408 × 704', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '2' },
      { resolution: '928P', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '3' },
      { resolution: '1536p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '4' },
      { resolution: '2K', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '5' },
      { resolution: '1440p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '6' },
    ] }
    expect(validateVideoTiers(entry, key => key)).toBeNull()
    expect(formVideoTiersToAPI(entry).map(tier => tier.resolution)).toEqual(['672p', '704p', '928p', '1536p', '2k', '1440p'])
    entry.video_request_price_tiers.push({ resolution: '704p', min_duration_seconds: 4, max_duration_seconds: 6, per_request_price: '7' })
    expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoTierOverlap')
    entry.video_request_price_tiers[6].resolution = '704i'
    expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoTierInvalid')
  })

  it('reads and edits a saved custom resolution', async () => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: { ...createEntry('video'), video_request_price_tiers: [
      { resolution: '1536p', min_duration_seconds: 0, max_duration_seconds: 5, per_request_price: '1' },
    ] } } })
    const field = wrapper.get<HTMLInputElement>('[data-testid="video-request-resolution"]')
    expect(field.element.value).toBe('1536p')
    await field.setValue('928')
    const entry = wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry
    expect(formVideoTiersToAPI(entry)[0].resolution).toBe('928p')
  })
})

it('preserves a stored legacy label but rejects new malformed labels and conflicting aliases', () => {
  const intervals = apiIntervalsToForm([
    { min_tokens: 0, max_tokens: null, tier_label: '704i', per_request_price: 1 },
    { min_tokens: 0, max_tokens: null, tier_label: '1408×704', per_request_price: 2 }
  ])
  const entry = { ...createEntry('video'), intervals }
  expect(validateVideoTiers(entry, key => key)).toBeNull()
  intervals[0].tier_label = '928i'
  expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoSecondTierInvalid')
  intervals[0].tier_label = '704p'
  expect(validateVideoTiers(entry, key => key)).toBe('admin.channels.form.videoSecondTierConflict')
})
