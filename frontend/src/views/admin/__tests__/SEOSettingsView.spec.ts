import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import SEOSettingsView from '../settings/SEOSettingsView.vue'
import { getSEOSettings, updateSEOSettings } from '@/api/admin/seo'
import { createI18n } from 'vue-i18n'

const state = vi.hoisted(() => ({
  refresh: vi.fn(), success: vi.fn(),
  settings: { index_enabled: true, home_title: '', home_description: '', canonical_origin: '', social_image_url: '' },
}))
vi.mock('@/api/admin/seo', () => ({ getSEOSettings: vi.fn(), updateSEOSettings: vi.fn() }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ fetchPublicSettings: state.refresh, showSuccess: state.success, cachedPublicSettings: { seo: { ...state.settings, home_title: 'Inherited title' } } }) }))
const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })

async function render(props: { active?: boolean; generalSaving?: boolean } = {}) {
  const wrapper = mount(SEOSettingsView, { props, global: { plugins: [i18n] } })
  await flushPromises()
  return wrapper
}

describe('SEO settings view', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings })
    vi.mocked(updateSEOSettings).mockResolvedValue({ ...state.settings, home_title: 'New title' })
    state.refresh.mockResolvedValue({ seo: { ...state.settings, home_title: 'Inherited title' } })
  })
  it('loads raw settings, shows inherited values, saves overrides and refreshes public settings', async () => {
    const wrapper = await render()
    const title = wrapper.get('#home_title')
    expect((title.element as HTMLInputElement).value).toBe('')
    expect(title.attributes('placeholder')).toBe('Inherited title')
    await title.setValue('New title')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateSEOSettings).toHaveBeenCalledWith({ ...state.settings, home_title: 'New title' })
    expect(state.refresh).toHaveBeenCalledTimes(2)
    expect(state.refresh).toHaveBeenCalledWith(true)
    expect(state.success).toHaveBeenCalledOnce()
    wrapper.unmount()
  })
  it('rejects invalid origins and reports API failures without losing edits', async () => {
    const wrapper = await render()
    await wrapper.get('#canonical_origin').setValue('https://example.com/path')
    await wrapper.get('form').trigger('submit')
    expect(updateSEOSettings).not.toHaveBeenCalled()
    expect(wrapper.get('[role=alert]').text()).toBe('admin.seo.urlError')
    await wrapper.get('#canonical_origin').setValue('https://example.com')
    vi.mocked(updateSEOSettings).mockRejectedValue(new Error('Save failed'))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toBe('Save failed')
    expect((wrapper.get('#canonical_origin').element as HTMLInputElement).value).toBe('https://example.com')
    wrapper.unmount()
  })
})

describe('effective preview freshness', () => {
  it('waits for a pending general save before requesting effective SEO settings', async () => {
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings })
    state.refresh.mockClear().mockResolvedValue({ seo: { ...state.settings, home_title: 'Updated site name' } })
    const wrapper = await render({ active: true, generalSaving: true })
    expect(state.refresh).not.toHaveBeenCalled()
    expect(wrapper.get('#home_title').attributes('placeholder')).toBe('')
    expect(wrapper.get('[role=status]').text()).toBe('common.loading')
    await wrapper.setProps({ generalSaving: false })
    await flushPromises()
    expect(state.refresh).toHaveBeenCalledOnce()
    expect(wrapper.text()).toContain('Updated site name')
    wrapper.unmount()
  })
  it('discards a refresh that overlaps a general save and hides stale data if the final refresh fails', async () => {
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings })
    let resolveOld!: (value: unknown) => void
    state.refresh.mockClear().mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve })).mockResolvedValueOnce(null)
    const wrapper = await render({ active: true })
    await wrapper.setProps({ active: false, generalSaving: true })
    await wrapper.setProps({ active: true })
    await wrapper.setProps({ generalSaving: false })
    resolveOld({ seo: { ...state.settings, home_title: 'Stale title' } })
    await flushPromises()
    expect(state.refresh).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).not.toContain('Stale title')
    expect(wrapper.get('[role=alert]').text()).toBe('admin.seo.previewUnavailable')
    wrapper.unmount()
  })
  it('labels the saved preview as private when backend mode is enabled', async () => {
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings })
    state.refresh.mockResolvedValueOnce({ seo: { ...state.settings, home_title: 'Saved title' }, backend_mode_enabled: true })
    const wrapper = await render()
    expect(wrapper.text()).toContain('admin.seo.backendModePreviewHint')
    expect(wrapper.text()).not.toContain('admin.seo.previewHint')
    expect(wrapper.text()).toContain('Saved title')
    expect(wrapper.text()).toContain('admin.seo.noindex')
    wrapper.unmount()
  })
  it('keeps the raw form available and hides stale preview on initial refresh failure', async () => {
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings, home_title: 'Existing override' })
    state.refresh.mockResolvedValueOnce(null).mockResolvedValueOnce({ seo: { ...state.settings, home_title: 'Current title' } })
    const wrapper = await render()
    expect((wrapper.get('#home_title').element as HTMLInputElement).value).toBe('Existing override')
    expect(wrapper.get('[role=alert]').text()).toBe('admin.seo.previewUnavailable')
    expect(wrapper.text()).not.toContain('Inherited title')
    expect(wrapper.get('#home_title').attributes('placeholder')).toBe('')
    await wrapper.get('[data-testid=retry-preview]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Current title')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('retains successfully saved raw settings when refresh fails, and retries preview only', async () => {
    vi.mocked(getSEOSettings).mockResolvedValue({ ...state.settings })
    vi.mocked(updateSEOSettings).mockResolvedValue({ ...state.settings, home_title: 'New title' })
    state.refresh.mockResolvedValueOnce({ seo: { ...state.settings, home_title: 'Old title' } }).mockResolvedValueOnce(null).mockResolvedValueOnce({ seo: { ...state.settings, home_title: 'New title' } })
    const wrapper = await render()
    expect(wrapper.text()).toContain('Old title')
    await wrapper.get('#home_title').setValue('New title')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).not.toContain('Old title')
    expect(wrapper.get('[role=alert]').text()).toBe('admin.seo.previewUnavailable')
    expect((wrapper.get('#home_title').element as HTMLInputElement).value).toBe('New title')
    const saves = vi.mocked(updateSEOSettings).mock.calls.length
    await wrapper.get('[data-testid=retry-preview]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('New title')
    expect(vi.mocked(updateSEOSettings).mock.calls.length).toBe(saves)
    wrapper.unmount()
  })
})