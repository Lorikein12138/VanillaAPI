import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { upstreamRefusalCooldown, type RefusalConfig } from '@/api/admin/upstreamRefusalCooldown'
import adminSettings from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import RefusalEntitySelector from '../RefusalEntitySelector.vue'
import Card from '../UpstreamRefusalCooldownCard.vue'

vi.mock('@/api/admin/upstreamRefusalCooldown', () => ({
  upstreamRefusalCooldown: { getConfig: vi.fn(), saveConfig: vi.fn(), list: vi.fn(), clear: vi.fn() },
}))

function config(): RefusalConfig {
  return {
    version: '',
    mode: 'observe',
    categories: ['general_harms'],
    account_ids: [],
    group_ids: [],
    scope: 'account',
    ladder_minutes: [5, 10, 15, 30, 60],
    window_hours: 3,
    allowed_count: 5,
    overflow_scope: 'account',
    overflow_hours: 24,
    exempt_user_ids: [],
    site_exempt_user_ids: [],
  }
}

function mountCard(active = true) {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { ...common, admin: adminSettings } },
  })
  return mount(Card, {
    attachTo: document.body,
    props: { active },
    global: {
      plugins: [i18n],
      stubs: {
        RefusalEntitySelector: true,
        ConfirmDialog: {
          props: ['show', 'message'],
          emits: ['confirm'],
          template: '<button v-if="show" data-test="confirm" @click="$emit(\'confirm\')">{{ message }}</button>',
        },
      },
    },
  })
}

describe('UpstreamRefusalCooldownCard', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(upstreamRefusalCooldown.getConfig).mockResolvedValue(config())
    vi.mocked(upstreamRefusalCooldown.list).mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 })
  })

  it('loads when opened and saves the intersection with variable ladder lengths', async () => {
    const wrapper = mountCard(false)
    expect(upstreamRefusalCooldown.getConfig).not.toHaveBeenCalled()
    await wrapper.setProps({ active: true })
    await flushPromises()
    expect(wrapper.text()).toContain('Count refusals and record events')
    const selectors = wrapper.findAllComponents(RefusalEntitySelector)
    selectors[0].vm.$emit('update:modelValue', [10])
    selectors[1].vm.$emit('update:modelValue', [20])
    await wrapper.get('[aria-label="Remove step 2"]').trigger('click')
    vi.mocked(upstreamRefusalCooldown.saveConfig).mockResolvedValue({
      ...config(), version: 'saved', account_ids: [10], group_ids: [20], ladder_minutes: [5, 15, 30, 60],
    })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('must match both')
    expect(upstreamRefusalCooldown.saveConfig).toHaveBeenCalledWith(expect.objectContaining({
      account_ids: [10], group_ids: [20], ladder_minutes: [5, 15, 30, 60],
    }))
    expect(wrapper.text()).toContain('Saved')
    wrapper.unmount()
  })

  it('keeps edited values after invalid input and failed saving', async () => {
    const wrapper = mountCard()
    await flushPromises()
    await wrapper.get('#refusal-window').setValue(169)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(upstreamRefusalCooldown.saveConfig).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('1–168 hours')
    expect(document.activeElement?.id).toBe('refusal-window')
    expect(wrapper.get('#refusal-window').attributes('aria-invalid')).toBe('true')
    await wrapper.get('#refusal-window').setValue(4)
    vi.mocked(upstreamRefusalCooldown.saveConfig).mockRejectedValue(new Error('failed'))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Your changes are still here')
    expect((wrapper.get('#refusal-window').element as HTMLInputElement).value).toBe('4')
    wrapper.unmount()
  })

  it('keeps the draft on conflict until reloading is confirmed and uses the new version', async () => {
    const wrapper = mountCard()
    await flushPromises()
    await wrapper.get('#refusal-window').setValue(4)
    vi.mocked(upstreamRefusalCooldown.saveConfig).mockRejectedValueOnce({ status: 409 })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Another administrator changed these settings')
    expect((wrapper.get('#refusal-window').element as HTMLInputElement).value).toBe('4')
    expect(upstreamRefusalCooldown.getConfig).toHaveBeenCalledTimes(1)

    const reload = wrapper.findAll('button').find((button) => button.text() === 'Load latest settings')
    expect(reload).toBeDefined()
    await reload!.trigger('click')
    expect(upstreamRefusalCooldown.getConfig).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="confirm"]').text()).toContain('discard the unsaved edits')
    vi.mocked(upstreamRefusalCooldown.getConfig).mockResolvedValueOnce({ ...config(), version: 'updated', window_hours: 5 })
    await wrapper.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect((wrapper.get('#refusal-window').element as HTMLInputElement).value).toBe('5')
    await wrapper.get('#refusal-window').setValue(6)
    vi.mocked(upstreamRefusalCooldown.saveConfig).mockResolvedValue({ ...config(), version: 'saved', window_hours: 6 })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(upstreamRefusalCooldown.saveConfig).toHaveBeenLastCalledWith(expect.objectContaining({ version: 'updated', window_hours: 6 }))
    wrapper.unmount()
  })

  it('confirms the active scope before clearing the selected cooldown', async () => {
    vi.mocked(upstreamRefusalCooldown.list).mockResolvedValueOnce({
      items: [{ id: 'site:7:0', user_id: 7, scope: 'site', target_id: 0, until_ms: Date.now() + 10000, retry_after: 10, category: 'general_harms', count: 6 }],
      total: 1, page: 1, page_size: 20, pages: 1,
    })
    const wrapper = mountCard()
    await flushPromises()
    await wrapper.findAll('button').find((button) => button.text() === 'Clear cooldown')?.trigger('click')
    const confirmation = wrapper.get('[data-test="confirm"]')
    expect(confirmation.text()).toContain('user #7')
    expect(confirmation.text()).toContain('Site-wide account access')
    await confirmation.trigger('click')
    await flushPromises()
    expect(upstreamRefusalCooldown.clear).toHaveBeenCalledWith('site:7:0')
    expect(wrapper.text()).toContain('No active cooldowns')
    wrapper.unmount()
  })
})
