import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '@/stores/auth'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import GroupDetectionView from '../GroupDetectionView.vue'

const mocks = vi.hoisted(() => ({
  auth: undefined as ReturnType<typeof useAuthStore> | undefined,
  adminResults: vi.fn(),
  results: vi.fn(),
  administrator: true,
  translate: vi.fn((key: string, _values?: unknown) => key),
  trigger: vi.fn(),
  confirm: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: mocks }))
vi.mock('@/stores', () => ({
  useAuthStore: () => mocks.auth ?? ({ isAuthenticated: true, isAdmin: mocks.administrator }),
  useAppStore: () => ({ showError: mocks.showError, showSuccess: mocks.showSuccess }),
}))
vi.mock('@/stores/channelDetection', () => ({
  useChannelDetectionStore: () => ({ setPublicEnabled: vi.fn() }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: mocks.translate, locale: { value: 'en' } }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

afterEach(() => {
  mocks.auth = undefined
  vi.resetAllMocks()
  mocks.translate.mockImplementation(key => key)
  mocks.administrator = true
})

it('keeps other idle cards interactive while rendering the SVG and confirmation independently', async () => {
  const svg = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>'
  mocks.adminResults.mockResolvedValue([
    {
      group_id: 1, name: 'One', model: 'fixture', trigger_state: 'idle', sample_id: 'sample',
      sample: { checked_at: '2026-11-27T00:00:00Z', pelican_status: 'generated', svg },
      latest: { checked_at: '2026-11-27T02:00:00Z', pelican_status: 'error' },
      confirmation: { account_name: 'Account', groups: [{ id: 1, name: 'One' }], scope_version: 'scope', suspend_minutes: 45 },
    },
    { group_id: 2, name: 'Two', trigger_state: 'idle' },
    { group_id: 3, name: 'Three', trigger_state: 'busy' },
  ])
  const pending = new Map<number, () => void>()
  mocks.trigger.mockImplementation((id: number) => new Promise<void>(resolve => pending.set(id, resolve)))
  mocks.confirm.mockResolvedValue({ until: '2026-11-28T00:00:00Z', sync_pending: false })

  const wrapper = mount(GroupDetectionView, {
    global: {
      stubs: {
        Icon: true,
        ConfirmDialog: { props: ['show'], template: '<button v-if="show" @click="$emit(\'confirm\')">confirm</button>' },
      },
    },
  })
  try {
    await flushPromises()
    const [one, two, three] = wrapper.findAll('article')
    expect(one.get('img').attributes('src')).toBe('data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg))
    expect(one.get('time').attributes('datetime')).toBe('2026-11-27T00:00:00Z')
    expect(one.get('footer').text()).toContain('channelDetection.latestResult')
    expect(two.text()).toContain('channelDetection.noSample')
    expect(three.get('footer button').attributes()).toHaveProperty('disabled')

    await one.get('footer button').trigger('click')
    expect(one.get('footer button').attributes()).toHaveProperty('disabled')
    expect(two.get('footer button').attributes()).not.toHaveProperty('disabled')
    await two.get('footer button').trigger('click')
    expect(mocks.trigger.mock.calls).toEqual([[1], [2]])
    pending.get(2)?.()
    await flushPromises()
    expect(two.get('footer button').attributes()).not.toHaveProperty('disabled')
    expect(one.get('footer button').attributes()).toHaveProperty('disabled')
    pending.get(1)?.()
    await flushPromises()

    await one.findAll('footer button')[1].trigger('click')
    expect(mocks.translate).toHaveBeenCalledWith('channelDetection.confirmMessage', {
      account: 'Account', minutes: 45, group: 'One', time: expect.any(String),
    })
    await wrapper.get('main > button').trigger('click')
    await flushPromises()
    expect(mocks.confirm).toHaveBeenCalledWith(1, 'sample', 'scope')
    expect(mocks.showSuccess).toHaveBeenCalledOnce()
  } finally {
    wrapper.unmount()
  }
})

it('dismisses a confirmation when the latest result is replaced without changing the display image', async () => {
  const sample = { checked_at: '2026-11-27T00:00:00Z', pelican_status: 'generated', svg: '<svg><circle r="1"/></svg>' }
  const group = {
    group_id: 1, name: 'One', model: 'fixture', trigger_state: 'idle',
    sample, sample_id: 'old',
    latest: { checked_at: '2026-11-27T01:00:00Z', pelican_status: 'error' },
    confirmation: { account_name: 'Account', groups: [], scope_version: 'scope', suspend_minutes: 30 },
  }
  const other = { group_id: 2, name: 'Two', trigger_state: 'idle' }
  mocks.adminResults.mockResolvedValueOnce([group, other]).mockResolvedValueOnce([
    { ...group, sample_id: 'new', latest: { checked_at: '2026-11-27T02:00:00Z', pelican_status: 'untested' }, confirmation: undefined },
    other,
  ])
  mocks.trigger.mockResolvedValue(undefined)
  const wrapper = mount(GroupDetectionView, {
    global: {
      stubs: {
        Icon: true,
        ConfirmDialog: { props: ['show'], template: '<div v-if="show" role="dialog" />' },
      },
    },
  })
  try {
    await flushPromises()
    const [one, two] = wrapper.findAll('article')
    await one.findAll('footer button')[1].trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    await two.get('footer button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(one.get('time').attributes('datetime')).toBe(sample.checked_at)
    expect(one.get('img').exists()).toBe(true)
    expect(mocks.showError).toHaveBeenCalledWith('channelDetection.confirmationChanged')
    expect(mocks.confirm).not.toHaveBeenCalled()
  } finally {
    wrapper.unmount()
  }
})

it('shows only the no-sample message when a public card has no image', async () => {
  mocks.administrator = false
  mocks.results.mockResolvedValue([{ name: 'One', model: 'fixture' }])
  const wrapper = mount(GroupDetectionView)
  try {
    await flushPromises()
    const card = wrapper.get('article')
    expect(card.text()).toContain('channelDetection.noSample')
    expect(card.find('img, time, footer').exists()).toBe(false)
    expect(mocks.adminResults).not.toHaveBeenCalled()
  } finally {
    wrapper.unmount()
  }
})

it('renders each current public review separately from the previous preview and hides private failures', async () => {
  mocks.administrator = false
  const checkedAt = '2026-11-27T02:00:30Z'
  const previewAt = '2026-11-27T02:00:00Z'
  const cases = [
    { review: { status: 'complete', final: 'normal', source: 'vision' }, conclusion: 'normal', source: 'vision' },
    { review: { status: 'complete', final: 'suspected', source: 'vision' }, conclusion: 'suspected', source: 'vision' },
    { review: { status: 'complete', final: 'obvious', source: 'structure' }, conclusion: 'obvious', source: 'structure' },
    { review: { status: 'running' }, conclusion: 'running' },
    { review: { status: 'pending' }, conclusion: 'pending' },
    { review: { status: 'review_failed' }, conclusion: 'review_failed' },
    { review: { status: 'detection_failed' }, conclusion: 'detection_failed' },
    { review: { status: 'unreviewed' }, conclusion: 'unreviewed' },
  ]
  mocks.results.mockResolvedValue(cases.map(({ review }, index) => ({
    name: String(index),
    latest_review: { ...review, checked_at: checkedAt },
    vision_failure: 'timeout',
    sample: { checked_at: index === 0 ? checkedAt : previewAt, pelican_status: 'generated', svg: '<svg><circle r="1"/></svg>' },
  })))
  const wrapper = mount(GroupDetectionView)
  try {
    await flushPromises()
    const cards = wrapper.findAll('article')
    for (const [index, result] of cases.entries()) {
      const card = cards[index]
      expect(card.text()).toContain('channelDetection.reviewResult.' + result.conclusion)
      if (result.source) expect(card.text()).toContain('channelDetection.reviewSource.' + result.source)
      expect(card.text()).not.toContain('channelDetection.visionFailure')
      expect(card.get('figure time').attributes('datetime')).toBe(index === 0 ? checkedAt : previewAt)
      expect(card.get('header time').attributes('datetime')).toBe(checkedAt)
      expect(card.get('figure').text().includes('channelDetection.previousSample')).toBe(index !== 0)
    }
  } finally {
    wrapper.unmount()
  }
})

it('refreshes an administrator card during review and shows a friendly failure after polling', async () => {
  vi.useFakeTimers()
  const visibility = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  const checkedAt = '2026-11-27T02:00:00Z'
  const group = { group_id: 1, name: 'One', trigger_state: 'idle' }
  mocks.adminResults.mockResolvedValueOnce([
    { ...group, latest_review: { checked_at: checkedAt, status: 'pending' } },
  ]).mockResolvedValueOnce([
    { ...group, latest_review: { checked_at: checkedAt, status: 'review_failed' }, vision_failure: 'timeout' },
  ])
  const wrapper = mount(GroupDetectionView)
  try {
    await flushPromises()
    expect(wrapper.get('article').text()).toContain('channelDetection.reviewResult.pending')
    await vi.advanceTimersByTimeAsync(4_000)
    expect(wrapper.get('article [aria-live="polite"]').text()).toContain('channelDetection.reviewResult.review_failed')
    expect(wrapper.get('footer').text()).toContain('channelDetection.visionFailure.timeout')
  } finally {
    wrapper.unmount()
    visibility.mockRestore()
    vi.useRealTimers()
  }
})

it('shows legacy no-send attempts to administrators with a time when available', async () => {
  const checkedAt = '2026-11-27T02:00:00Z'
  const legacy = { trigger_state: 'no_send', latest: { pelican_status: 'untested' } }
  mocks.adminResults.mockResolvedValue([
    { ...legacy, group_id: 1, name: 'One', latest: { ...legacy.latest, checked_at: checkedAt } },
    { ...legacy, group_id: 2, name: 'Two' },
    {
      ...legacy, group_id: 3, name: 'Three',
      latest: { ...legacy.latest, checked_at: checkedAt },
      latest_review: { checked_at: checkedAt, status: 'detection_failed' },
    },
  ])
  const wrapper = mount(GroupDetectionView, { global: { stubs: { Icon: true } } })
  try {
    await flushPromises()
    const [timed, untimed, reviewed] = wrapper.findAll('article')
    expect(timed.get('footer').text()).toContain('channelDetection.latestResult')
    expect(mocks.translate).toHaveBeenCalledWith('channelDetection.latestResult', {
      time: new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(checkedAt)),
      status: 'channelDetection.noSend',
    })
    expect(untimed.get('footer').text()).toContain('channelDetection.noSend')
    expect(reviewed.text()).toContain('channelDetection.reviewResult.detection_failed')
    expect(reviewed.get('footer').text()).toContain('channelDetection.noSend')
    for (const card of [timed, untimed, reviewed]) {
      expect(card.text()).toContain('channelDetection.noSample')
      expect(card.findAll('footer button')).toHaveLength(1)
    }
  } finally {
    wrapper.unmount()
  }
})

it('groups by display provider while preserving base rate order and ties', async () => {
  mocks.administrator = false
  mocks.results.mockResolvedValue([
    { name: 'Cheap', platform: 'deepseek' },
    { name: 'Legacy' },
    { name: 'First', platform: 'openai', display_category: 'invalid' },
    { name: 'Tie', platform: 'openai' },
    { name: 'Expensive', platform: 'gemini', display_category: 'anthropic' },
  ])
  const wrapper = mount(GroupDetectionView)
  try {
    await flushPromises()
    expect(wrapper.findAll('article h2').map(node => node.text())).toEqual(['Expensive', 'First', 'Tie', 'Cheap', 'Legacy'])
  } finally {
    wrapper.unmount()
  }
})

it('keeps cards on rotation and discards a late result after an identity switch', async () => {
  setActivePinia(createPinia())
  const auth = useAuthStore()
  mocks.auth = auth
  auth.user = { id: 1, role: 'admin' } as NonNullable<typeof auth.user>
  auth.token = 'first'
  mocks.adminResults.mockResolvedValueOnce([{ name: 'First' }])
  const wrapper = mount(GroupDetectionView)
  try {
    await flushPromises()
    auth.token = 'renewed'
    await flushPromises()
    expect(wrapper.get('article h2').text()).toBe('First')
    expect(mocks.adminResults).toHaveBeenCalledTimes(1)
    let finish!: (value: unknown) => void
    mocks.adminResults.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    auth.user = { ...auth.user, id: 2 }
    await flushPromises()
    expect(wrapper.find('article').exists()).toBe(false)
    mocks.results.mockResolvedValueOnce([{ name: 'Public' }])
    auth.user = { ...auth.user, role: 'user' }
    await flushPromises()
    finish([{ name: 'Late' }])
    await flushPromises()
    expect(wrapper.get('article h2').text()).toBe('Public')
  } finally {
    wrapper.unmount()
  }
})
