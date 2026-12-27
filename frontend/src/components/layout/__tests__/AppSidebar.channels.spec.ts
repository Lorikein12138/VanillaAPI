import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: true, isSimpleMode: true, isAuthenticated: true })
const app = reactive({
  sidebarScrollTop: 0,
  fetchPublicSettings: vi.fn().mockResolvedValue(undefined),
  publicSettingsLoaded: true,
  cachedPublicSettings: {
    available_channels_enabled: true,
    channel_monitor_enabled: true,
    support_tickets_enabled: true
  }
})

const unreadCount = vi.fn().mockResolvedValue({ count: 4 })
vi.mock('@/api/tickets', () => ({ useTicketApi: () => ({ unreadCount }) }))

vi.mock('@/stores/channelDetection', () => ({ useChannelDetectionStore: () => ({ ready: true, publicEnabled: false }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ customMenuItems: [], ready: true, generation: 0, fetch: vi.fn() })
}))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/admin/channels/monitor' }),
  useRouter: () => ({})
}))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: { value: false }, refreshBatchImageAccess: vi.fn() })
}))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { template: '<span />' } }))

enableAutoUnmount(afterEach)

function renderLinks() {
  const wrapper = mount(AppSidebar, { global: { stubs: { RouterLink: RouterLinkStub } } })
  return () => wrapper.findAllComponents(RouterLinkStub).map((link) => link.props('to'))
}

describe('channel navigation', () => {
  beforeEach(() => {
    auth.isAdmin = true
    auth.isAuthenticated = true
    unreadCount.mockClear()
    auth.isSimpleMode = true
    app.cachedPublicSettings = { available_channels_enabled: true, channel_monitor_enabled: true, support_tickets_enabled: true }
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([true, false])('limits workbench navigation to opted-in personal accounts (admin=%s)', async isAdmin => {
    auth.isAdmin = isAdmin
    auth.isSimpleMode = false
    const links = renderLinks()
    expect(links()).not.toContain('/workbench')
    Object.assign(app.cachedPublicSettings, { creation_workbench_enabled: true })
    await nextTick()
    expect(links().filter(path => path === '/workbench')).toHaveLength(1)
    auth.isSimpleMode = true
    await nextTick()
    expect(links()).not.toContain('/workbench')
    auth.isSimpleMode = false
    auth.isAuthenticated = false
    auth.isAdmin = false
    await nextTick()
    expect(links()).not.toContain('/workbench')
  })

  it.each([true, false])('honors both public switches independently in simple mode (admin=%s)', async (isAdmin) => {
    auth.isAdmin = isAdmin
    const links = renderLinks()
    expect(links()).toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links().includes('/admin/channels/monitor')).toBe(isAdmin)
    expect(links()).not.toContain('/admin/channels/pricing')
    expect(links()).not.toContain('/subscriptions')

    app.cachedPublicSettings.channel_monitor_enabled = false
    await nextTick()
    expect(links()).toContain('/available-channels')
    expect(links()).not.toContain('/monitor')
    expect(links()).not.toContain('/admin/channels/monitor')

    app.cachedPublicSettings = { available_channels_enabled: false, channel_monitor_enabled: true, support_tickets_enabled: true }
    await nextTick()
    expect(links()).not.toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links().includes('/admin/channels/monitor')).toBe(isAdmin)
  })

  it('keeps one copy of each link in the full admin sidebar', () => {
    auth.isSimpleMode = false
    const links = renderLinks()
    for (const path of ['/available-channels', '/monitor', '/admin/channels/monitor', '/admin/channels/pricing']) {
      expect(links().filter((link) => link === path)).toHaveLength(1)
    }
  })

  it('does not request private ticket counts for anonymous public-page visitors', async () => {
    auth.isAuthenticated = false
    renderLinks()
    await flushPromises()
    window.dispatchEvent(new Event('ticket-read-changed'))
    await flushPromises()
    expect(unreadCount).not.toHaveBeenCalled()
  })

  it('loads ticket counts after login and stops requests after logout', async () => {
    auth.isAuthenticated = false
    renderLinks()
    await flushPromises()
    unreadCount.mockClear()
    auth.isAuthenticated = true
    await flushPromises()
    expect(unreadCount).toHaveBeenCalledTimes(1)
    unreadCount.mockClear()
    auth.isAuthenticated = false
    await flushPromises()
    window.dispatchEvent(new Event('ticket-read-changed'))
    await flushPromises()
    expect(unreadCount).not.toHaveBeenCalled()
  })
})
