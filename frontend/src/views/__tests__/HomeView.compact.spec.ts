import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'

import { getModelPlaza } from '@/api/modelPlaza'
import HomeView from '../HomeView.vue'

const { appStore, authStore } = vi.hoisted(() => ({
  appStore: {
    cachedPublicSettings: {} as Record<string, unknown>,
    siteName: 'Fallback site',
    siteLogo: '',
    docUrl: '',
    publicSettingsLoaded: true,
    fetchPublicSettings: vi.fn(),
  },
  authStore: {
    isAuthenticated: false,
    isAdmin: false,
    user: null as { email?: string } | null,
    checkAuth: vi.fn(),
    logout: vi.fn(),
  },
}))

vi.mock('@/api/modelPlaza', () => ({ getModelPlaza: vi.fn().mockResolvedValue({ groups: [] }) }))

vi.mock('@/api/channelDetection', () => ({
  channelDetectionAPI: { publicEnabled: vi.fn().mockResolvedValue(false) },
}))

vi.mock('@/stores', () => ({
  useAppStore: () => appStore,
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

function mountHome(settings: Record<string, unknown> = {}) {
  appStore.cachedPublicSettings = {
    site_name: 'Test site',
    site_subtitle: 'Test subtitle',
    ...settings,
  }

  return mount(HomeView, {
    attachTo: document.body,
    global: {
      plugins: [createPinia()],
      stubs: {
        RouterLink: RouterLinkStub,
        LocaleSwitcher: { template: '<div data-testid="locale-switcher" />' },
        Icon: { template: '<span data-testid="icon" />' },
      },
    },
  })
}

function mountVanilla(settings: Record<string, unknown> = {}) {
  return mountHome({ custom_home_enabled: true, custom_home_template: 'vanillaapi', ...settings })
}

function compactDestination(wrapper: ReturnType<typeof mountHome>) {
  return wrapper.get('[data-testid="compact-home"]').findComponent(RouterLinkStub).props('to')
}

function modelPlazaDestination(wrapper: ReturnType<typeof mountHome>) {
  return wrapper
    .findAllComponents(RouterLinkStub)
    .find((link) => link.props('to') === '/model-plaza')
    ?.props('to')
}

describe('HomeView compact mode', () => {
  enableAutoUnmount(afterEach)

  beforeEach(() => {
    authStore.isAuthenticated = false
    authStore.isAdmin = false
    authStore.user = null
    vi.mocked(getModelPlaza).mockClear()
    authStore.checkAuth.mockClear()
    authStore.logout.mockClear()
    appStore.fetchPublicSettings.mockClear()
    localStorage.clear()
    document.documentElement.classList.remove('dark')
    vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: false } as MediaQueryList)
  })

  it('renders custom HTML ahead of compact mode', () => {
    const wrapper = mountVanilla({
      compact_home_enabled: true,
      home_content: '<section id="custom-home">Custom home</section>',
    })

    expect(wrapper.get('#custom-home').text()).toBe('Custom home')
    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
  })

  it('renders custom URL content ahead of compact mode', () => {
    const wrapper = mountVanilla({
      compact_home_enabled: true,
      home_content: ' https://example.com/home ',
    })

    expect(wrapper.get('iframe').attributes('src')).toBe('https://example.com/home?theme=light')
    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
  })

  it('passes the current dark theme to the custom URL', () => {
    document.documentElement.classList.add('dark')
    const wrapper = mountHome({ home_content: 'https://example.com/home?lang=zh' })

    expect(wrapper.get('iframe').attributes('src')).toBe('https://example.com/home?lang=zh&theme=dark')
  })

  it('applies theme messages only from the custom URL origin', () => {
    const wrapper = mountHome({ home_content: 'https://example.com/home' })
    const post = (origin: string, data: unknown) =>
      window.dispatchEvent(new MessageEvent('message', { origin, data }))

    post('https://evil.example', { type: 'vanilla-theme', theme: 'dark' })
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    post('https://example.com', { type: 'vanilla-theme', theme: 'dark' })
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(localStorage.getItem('theme')).toBe('dark')

    post('https://example.com', { type: 'vanilla-theme', theme: 'light' })
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    wrapper.unmount()
    post('https://example.com', { type: 'vanilla-theme', theme: 'dark' })
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('treats whitespace-only custom content as empty and selects compact mode', () => {
    const wrapper = mountHome({ compact_home_enabled: true, home_content: ' \n\t ' })

    expect(wrapper.get('[data-testid="compact-home"]').text()).toContain('Test site')
  })

  it.each([undefined, false])('selects the default home when compact mode is %s', (enabled) => {
    const settings = enabled === undefined ? {} : { compact_home_enabled: enabled }
    const wrapper = mountHome(settings)

    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
    expect(wrapper.find('.entry-home').exists()).toBe(false)
    expect(wrapper.text()).toContain('home.features.unifiedGateway')
    expect(wrapper.get('h1').text()).toContain('Test site')
  })

  it.each([false, true])('falls back on unknown template, compact=%s', (compact) => {
    const wrapper = mountVanilla({ custom_home_template: 'unknown', compact_home_enabled: compact })
    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(compact)
    expect(wrapper.find('canvas').exists()).toBe(false)
    expect(wrapper.text().includes('home.features.unifiedGateway')).toBe(!compact)
  })

  it('ignores a disabled template and leaves navigation keys alone', async () => {
    const wrapper = mountVanilla({ custom_home_enabled: false })
    await flushPromises()
    expect(wrapper.text()).toContain('home.features.unifiedGateway')
    const event = new KeyboardEvent('keydown', { key: 'End', cancelable: true })
    window.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(false)
  })

  it('chooses the template before compact mode and releases its key handler on unmount', async () => {
    const wrapper = mountVanilla({ compact_home_enabled: true, home_content: '  ' })
    await flushPromises()
    expect(wrapper.find('.entry-home').exists()).toBe(true)
    expect(wrapper.get('[data-testid="locale-switcher"]').attributes()).toHaveProperty('upward')
    const key = new KeyboardEvent('keydown', { key: 'End', bubbles: true, cancelable: true })
    wrapper.get('.credits > button').element.dispatchEvent(key)
    expect(key.defaultPrevented).toBe(false)
    wrapper.unmount()
    const after = new KeyboardEvent('keydown', { key: 'End', cancelable: true })
    window.dispatchEvent(after)
    expect(after.defaultPrevented).toBe(false)
  })

  it('presents ten scenes with one heading and accessible actions', () => {
    const docs = 'https://blog.lorikein.com/docs/vanilla-api'
    const wrapper = mountVanilla({ doc_url: docs, registration_enabled: true })
    expect(wrapper.findAll('.story h1')).toHaveLength(1)
    expect(wrapper.findAll('.story h2')).toHaveLength(9)
    expect(wrapper.get('.story h1').text()).toContain('home.entry.story.brand')
    expect(wrapper.get('.story a[href="' + docs + '"]').exists()).toBe(true)
    expect(wrapper.get('.story canvas').attributes('aria-hidden')).toBe('true')
    expect(wrapper.find('video').exists()).toBe(false)
  })

  it('follows native scroll distance in both directions without intercepting the wheel', async () => {
    const wrapper = mountVanilla()
    await flushPromises()
    const main = wrapper.get('main')
    Object.defineProperty(main.element, 'clientHeight', { value: 800 })
    const wheel = new WheelEvent('wheel', { deltaY: 16, bubbles: true, cancelable: true })
    main.element.dispatchEvent(wheel)
    expect(wheel.defaultPrevented).toBe(false)
    for (const top of [16, 66, 16, 800, 1280, 6600, 6800, 6610, 6400]) {
      main.element.scrollTop = top
      await main.trigger('scroll')
      const position = wrapper.getComponent({ name: 'GlassStory' }).props('position')
      expect(position).toBe(top === 6800 || top === 6610 ? 9 : Math.min(8, top / 800))
    }
  })

  it('opens the final scene with End and resets the directory on restart', async () => {
    const wrapper = mountVanilla({ model_plaza_enabled: true })
    await flushPromises()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'End' }))
    await flushPromises()
    expect(wrapper.get('.story').classes()).toContain('finale')
    const catalog = wrapper.get('details.browse').element as HTMLDetailsElement
    catalog.open = true
    await wrapper.get('.credits > button').trigger('click')
    await flushPromises()
    expect(wrapper.get('.story').classes()).not.toContain('finale')
    expect(catalog.open).toBe(false)
  })

  it('uses the configured support email in the template', () => {
    const wrapper = mountVanilla({ contact_info: 'team@example.com' })
    expect(wrapper.get('.resources a[href^="mailto:"]').attributes('href')).toBe('mailto:team@example.com')
  })

  it('separates navigation and guest actions and keeps support links in the final scene', () => {
    const docs = 'https://blog.lorikein.com/docs/vanilla-api'
    const wrapper = mountVanilla({ doc_url: docs, registration_enabled: true })
    expect(wrapper.get('header nav a').attributes('href')).toBe(docs)
    expect(wrapper.findAll('header nav a')).toHaveLength(1)
    expect(wrapper.get('header .right').findAllComponents(RouterLinkStub).map(l => l.props('to')))
      .toEqual(['/login', '/register'])
    expect(wrapper.find('.entry-home footer').exists()).toBe(false)
    expect(wrapper.get('.story .resources a[href="mailto:support@lorikein.com"]').text()).toBe('support@lorikein.com')
    for (const column of wrapper.findAll('.story .link-group')) {
      const lengths = column.findAll('a').map(link => link.text().length)
      expect(lengths).toEqual([...lengths].sort((a, b) => a - b))
    }
  })

  it.each([false, true])('shows only logout on the right when signed in (admin=%s)', async (admin) => {
    authStore.isAuthenticated = true
    authStore.isAdmin = admin
    const header = mountVanilla({ doc_url: 'https://example.com/docs', registration_enabled: true }).get('header')
    expect(header.get('nav a').attributes('href')).toBe('https://example.com/docs')
    expect(header.get('nav').getComponent(RouterLinkStub).props('to'))
      .toBe(admin ? '/admin/dashboard' : '/dashboard')
    expect(header.findAll('.right a')).toHaveLength(0)
    expect(header.get('.right button').text()).toBe('nav.logout')
    await header.get('.right button').trigger('click')
    expect(authStore.logout).toHaveBeenCalledOnce()
  })

  it.each([
    [false, false, true, false, ['home.docs', 'nav.modelPlaza']],
    [true, false, true, false, ['home.docs', 'home.dashboard', 'nav.modelPlaza']],
    [true, true, true, true, ['home.docs', 'home.dashboard', 'nav.modelPlaza']],
    [false, false, true, true, ['home.docs']],
    [true, false, false, false, ['home.docs', 'home.dashboard']],
  ] as const)('orders template Dock navigation (signed in=%s, admin=%s, enabled=%s, protected=%s)', (signedIn, admin, enabled, requiresAuth, labels) => {
    authStore.isAuthenticated = signedIn
    authStore.isAdmin = admin
    const nav = mountVanilla({
      doc_url: 'https://example.com/docs',
      model_plaza_enabled: enabled,
      model_plaza_require_auth: requiresAuth,
    }).get('header nav')

    expect(nav.findAll('a').map(link => link.text())).toEqual(labels)
    expect(nav.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual([
      ...(signedIn ? [admin ? '/admin/dashboard' : '/dashboard'] : []),
      ...(enabled && (signedIn || !requiresAuth) ? ['/model-plaza'] : []),
    ])
  })

  it('only offers registration when enabled and signed out', () => {
    const links = (enabled: boolean) => mountVanilla({ registration_enabled: enabled })
      .findAllComponents(RouterLinkStub).map(link => link.props('to'))
    expect(links(false)).not.toContain('/register')
    expect(links(true)).toContain('/register')
    authStore.isAuthenticated = true
    expect(links(true)).not.toContain('/register')
    expect(links(true)).toContain('/dashboard')
  })

  it('links unauthenticated visitors to login', () => {
    expect(compactDestination(mountHome({ compact_home_enabled: true }))).toBe('/login')
  })

  it('links authenticated users to their dashboard', () => {
    authStore.isAuthenticated = true

    expect(compactDestination(mountHome({ compact_home_enabled: true }))).toBe('/dashboard')
  })

  it('links administrators to the admin dashboard', () => {
    authStore.isAuthenticated = true
    authStore.isAdmin = true

    const wrapper = mountHome({ compact_home_enabled: true })
    expect(compactDestination(wrapper)).toBe('/admin/dashboard')
    expect(authStore.checkAuth).toHaveBeenCalledOnce()
    expect(appStore.fetchPublicSettings).not.toHaveBeenCalled()
  })

  it('shows the model plaza link to anonymous visitors when public access is enabled', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('hides the model plaza link from anonymous visitors when sign-in is required', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: true,
    })

    expect(modelPlazaDestination(wrapper)).toBeUndefined()
  })

  it('shows the model plaza link to authenticated visitors when sign-in is required', () => {
    authStore.isAuthenticated = true

    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: true,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('does not fetch a protected catalog on the public home', () => {
    mountVanilla({ model_plaza_enabled: true, model_plaza_require_auth: true })
    expect(getModelPlaza).not.toHaveBeenCalled()
  })

  it('groups repeated models and links the selected model to the plaza', async () => {
    vi.mocked(getModelPlaza).mockResolvedValueOnce({
      groups: [
        { id: 1, models: [{name: 'claude-opus-5-5'}, {name: 'gpt-6.2-sol'}] },
        { id: 2, models: [{name: 'claude-opus-5-5'}] },
      ]
    } as Awaited<ReturnType<typeof getModelPlaza>>)
    const wrapper = mountVanilla({ model_plaza_enabled: true })
    await flushPromises()
    expect(wrapper.findAll('.cards strong')).toHaveLength(2)
    await wrapper.findAll('.filters button')[2].trigger('click')
    expect(wrapper.get('.cards code, .cards small').text()).toBe('gpt-6.2-sol')
    expect(wrapper.get('.cards').getComponent(RouterLinkStub).props('to')).toEqual({
      path: '/model-plaza', query: { model: 'gpt-6.2-sol' },
    })
  })

  it('keeps the home available if the model request fails', async () => {
    vi.mocked(getModelPlaza).mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountVanilla({ model_plaza_enabled: true })
    await flushPromises()
    expect(wrapper.find('.catalog').exists()).toBe(false)
    expect(wrapper.findAll('.story h2')).toHaveLength(9)
  })

  it('shows the model plaza link on the default home', () => {
    const wrapper = mountHome({
      model_plaza_enabled: true,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('hides the model plaza link when the feature is disabled', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: false,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBeUndefined()
  })
})
