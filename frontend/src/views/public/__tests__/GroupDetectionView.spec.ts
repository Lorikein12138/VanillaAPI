import { createPinia, setActivePinia } from 'pinia'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import enChannelDetection from '@/i18n/locales/en/channelDetection'
import zhChannelDetection from '@/i18n/locales/zh/channelDetection'
import { advanceStoredLogin } from '@/api/sessionSignal'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import GroupDetectionView from '../GroupDetectionView.vue'

const mocks = vi.hoisted(() => ({
  adminResults: vi.fn(),
  results: vi.fn(),
  trigger: vi.fn(),
  triggerPublic: vi.fn(),
  markObvious: vi.fn(),
  confirm: vi.fn(),
  setPublicEnabled: vi.fn(),
}))

vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: mocks }))
vi.mock('@/stores/channelDetection', () => ({
  useChannelDetectionStore: () => ({ setPublicEnabled: mocks.setPublicEnabled }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key === 'channelDetection.markDowngrade' ? 'Degraded' : key, locale: { value: 'en' } }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  localStorage.clear()
  setActivePinia(createPinia())
})

afterEach(() => {
  localStorage.clear()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

const checkedAt = '2026-11-27T02:00:30Z'
const previewAt = '2026-11-27T02:00:00Z'
const svg = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>'
const sample = { checked_at: previewAt, pelican_status: 'generated', svg }

it('uses only public data even for administrators and never shows management actions or failure details', async () => {
  const auth = useAuthStore()
  auth.user = { id: 1, role: 'admin' } as NonNullable<typeof auth.user>
  auth.token = 'first'
  const name = 'a'.repeat(120)
  const model = 'b'.repeat(100)
  mocks.results.mockResolvedValue([{
    name, model, sample,
    latest_review: { status: 'review_failed', checked_at: checkedAt },
    vision_failure: 'timeout', confirmation: { account_name: 'Private account' },
  }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const card = wrapper.get('article')
  expect(card.get('h2').text()).toBe(name)
  expect(card.get('header p').text()).toBe(model)
  expect(card.find('[tabindex], button, [role="dialog"]').exists()).toBe(false)
  expect(card.text()).not.toMatch(/Private account|visionFailure|confirm|trigger/)
  expect(card.get('[aria-live="polite"]').text()).toContain('channelDetection.reviewResult.review_failed')
  expect(card.get('img').attributes()).toMatchObject({
    src: 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg),
    alt: 'channelDetection.pelicanAlt',
    loading: 'lazy',
  })
  expect(card.get('img').classes()).toContain('w-full')
  expect(card.find('figcaption').exists()).toBe(false)
  expect(card.findAll('time')).toHaveLength(1)
  expect(card.get('footer').text()).toBe(card.get('footer time').text())
  expect(card.get('footer time').attributes('datetime')).toBe(checkedAt)
  expect(mocks.results).toHaveBeenCalledOnce()
  expect(mocks.adminResults).not.toHaveBeenCalled()
  expect(mocks.trigger).not.toHaveBeenCalled()
})

it('shows the unavailable sample and never invents a quality conclusion', async () => {
  mocks.results.mockResolvedValue([
    { name: 'One', model: 'fixture' },
    { name: 'Two', latest_review: { checked_at: checkedAt, status: 'detection_failed' } },
    { name: 'Three', sample },
  ])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const [noSample, noImage, sampleOnly] = wrapper.findAll('article')
  expect(noSample.text()).toContain('channelDetection.noSample')
  expect(noSample.get('.badge').text()).toContain('channelDetection.reviewResult.unreviewed')
  expect(noSample.find('img, time, footer').exists()).toBe(false)
  expect(noImage.get('footer time').attributes('datetime')).toBe(checkedAt)
  expect(noImage.get('.badge').text()).toContain('channelDetection.reviewResult.detection_failed')
  expect(noImage.get('p.grid').text()).toBe('channelDetection.reviewResult.detection_failed')
  expect(sampleOnly.findAll('time')).toHaveLength(1)
  expect(sampleOnly.get('footer time').attributes('datetime')).toBe(previewAt)
})

it('hides a previous image while the current generation is running or has failed', async () => {
  mocks.results.mockResolvedValue([
    { name: 'Running', sample, latest_review: { checked_at: checkedAt, status: 'running' } },
    { name: 'Failed', sample, latest_review: { checked_at: checkedAt, status: 'detection_failed' } },
    { name: 'Review failed', sample, latest_review: { checked_at: checkedAt, status: 'review_failed' } },
  ])

  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const [running, failed, reviewFailed] = wrapper.findAll('article')
  expect(running.find('img').exists()).toBe(false)
  expect(running.get('p.grid').text()).toBe('channelDetection.reviewResult.running')
  expect(running.get('footer time').attributes('datetime')).toBe(checkedAt)
  expect(failed.find('img').exists()).toBe(false)
  expect(failed.get('p.grid').text()).toBe('channelDetection.reviewResult.detection_failed')
  expect(failed.get('footer time').attributes('datetime')).toBe(checkedAt)
  expect(reviewFailed.find('img').exists()).toBe(true)
})

it('renders one review badge and one time when the image and review have the same instant', async () => {
  const cases = [
    { review: { status: 'complete', final: 'normal', source: 'vision' }, conclusion: 'normal', tone: 'success' },
    { review: { status: 'complete', final: 'suspected', source: 'vision' }, conclusion: 'suspected', tone: 'warning' },
    { review: { status: 'complete', final: 'obvious', source: 'structure' }, conclusion: 'obvious', tone: 'danger' },
    { review: { status: 'running' }, conclusion: 'running', tone: 'primary' },
    { review: { status: 'pending' }, conclusion: 'pending', tone: 'primary' },
    { review: { status: 'review_failed' }, conclusion: 'review_failed', tone: 'warning' },
    { review: { status: 'detection_failed' }, conclusion: 'detection_failed', tone: 'warning' },
    { review: { status: 'unreviewed' }, conclusion: 'unreviewed', tone: 'gray' },
  ]
  mocks.results.mockResolvedValue(cases.map(({ review }, index) => ({
    name: String(index),
    latest_review: { ...review, checked_at: checkedAt },
    sample: { ...sample, checked_at: '2026-11-27T10:00:30+08:00' },
  })))
  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const cards = wrapper.findAll('article')
  for (const [index, result] of cases.entries()) {
    const card = cards[index]
    expect(card.findAll('.badge')).toHaveLength(1)
    expect(card.get('.badge').classes()).toContain('badge-' + result.tone)
    expect(card.get('.badge').text()).toContain('channelDetection.reviewResult.' + result.conclusion)
    expect(card.get('footer').text()).toBe(card.get('footer time').text())
    expect(card.findAll('time')).toHaveLength(1)
    expect(card.get('footer time').attributes('datetime')).toBe(checkedAt)
  }
})

it('groups by display provider while preserving base rate order and ties', async () => {
  mocks.results.mockResolvedValue([
    { name: 'Cheap', platform: 'deepseek' },
    { name: 'Legacy' },
    { name: 'First', platform: 'openai', display_category: 'invalid' },
    { name: 'Tie', platform: 'openai' },
    { name: 'Expensive', platform: 'gemini', display_category: 'anthropic' },
  ])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  expect(wrapper.findAll('article h2').map(node => node.text())).toEqual(['Expensive', 'First', 'Tie', 'Cheap', 'Legacy'])
})

it('keeps cards on token rotation and discards a late result after an identity switch', async () => {
  const auth = useAuthStore()
  auth.user = { id: 1, role: 'admin' } as NonNullable<typeof auth.user>
  auth.token = 'first'
  mocks.results.mockResolvedValueOnce([{ name: 'First' }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  auth.token = 'renewed'
  await flushPromises()
  expect(wrapper.get('article h2').text()).toBe('First')
  expect(mocks.results).toHaveBeenCalledTimes(1)

  let finish!: (value: unknown) => void
  mocks.results.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  auth.user = { ...auth.user, id: 2 }
  await flushPromises()
  expect(wrapper.find('article').exists()).toBe(false)
  const previousSignal = mocks.results.mock.lastCall?.[0] as AbortSignal
  mocks.results.mockResolvedValueOnce([{ name: 'Public' }])
  auth.user = { ...auth.user, role: 'user' }
  await flushPromises()
  finish([{ name: 'Late' }])
  await flushPromises()
  expect(previousSignal.aborted).toBe(true)
  expect(wrapper.get('article h2').text()).toBe('Public')
  expect(mocks.adminResults).not.toHaveBeenCalled()
})

it('tracks each active phase promptly and resumes minute polling after completion', async () => {
  vi.useFakeTimers()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  const phases = ['running', 'pending', 'reviewing']
  for (const status of phases) {
    mocks.results.mockResolvedValueOnce([{ name: 'One', latest_review: { status, checked_at: checkedAt } }])
  }
  mocks.results.mockResolvedValue([{ name: 'One' }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  for (const status of phases) {
    const badge = wrapper.get('.badge')
    expect(badge.text()).toContain('channelDetection.reviewResult.' + status)
    expect(badge.classes()).toContain('badge-primary')
    await vi.advanceTimersByTimeAsync(4_000)
  }
  expect(wrapper.get('.badge').text()).toContain('channelDetection.reviewResult.unreviewed')
  await vi.advanceTimersByTimeAsync(59_999)
  expect(mocks.results).toHaveBeenCalledTimes(4)
  await vi.advanceTimersByTimeAsync(1)
  expect(mocks.results).toHaveBeenCalledTimes(5)
})

it('refreshes at a minute while visible and when returning to the tab', async () => {
  vi.useFakeTimers()
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  mocks.results.mockResolvedValue([{ name: 'One' }])
  mount(GroupDetectionView)
  await vi.advanceTimersByTimeAsync(59_999)
  expect(mocks.results).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(mocks.results).toHaveBeenCalledTimes(2)

  hidden.mockReturnValue(true)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(mocks.results).toHaveBeenCalledTimes(2)
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  expect(mocks.results).toHaveBeenCalledTimes(3)
})

it('handles transient load errors and a closed public page', async () => {
  mocks.results.mockRejectedValueOnce({ status: 500 }).mockRejectedValueOnce({ status: 404 })
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  expect(wrapper.get('[role="status"]').text()).toBe('channelDetection.loadError')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="status"]').text()).toBe('channelDetection.publicOff')
  expect(wrapper.find('button').exists()).toBe(false)
  expect(mocks.setPublicEnabled).toHaveBeenCalledWith(false)
})

it('discards a pending response when a different login starts in another tab', async () => {
  let finish!: (groups: unknown[]) => void
  mocks.results.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  const wrapper = mount(GroupDetectionView)
  const signal = mocks.results.mock.lastCall?.[0] as AbortSignal
  advanceStoredLogin()
  window.dispatchEvent(new StorageEvent('storage', { key: 'auth_login_generation' }))
  finish([{ name: 'Old login result' }])
  await flushPromises()
  expect(signal.aborted).toBe(true)
  expect(wrapper.find('article').exists()).toBe(false)
  expect(wrapper.get('[role="status"]').text()).toBe('channelDetection.sessionChanged')
  expect(mocks.results).toHaveBeenCalledOnce()
})

function signIn() {
  const auth = useAuthStore()
  auth.user = { id: 7, role: 'user' } as NonNullable<typeof auth.user>
  auth.token = 'signed-in'
  return auth
}

it('triggers only exposed cards, suppresses duplicate posts per card and replaces an outdated poll', async () => {
  signIn()
  vi.useFakeTimers()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  const groups = [{ name: 'No image', group_id: 7 }, { name: 'Has image', group_id: 8, sample }, { name: 'Hidden' }]
  let finishPoll!: (result: unknown) => void
  let finishPost!: (result: unknown) => void
  mocks.results.mockResolvedValueOnce(groups)
    .mockImplementationOnce(() => new Promise(resolve => { finishPoll = resolve }))
    .mockResolvedValueOnce([{ ...groups[0], latest_review: { status: 'running', checked_at: checkedAt } }, ...groups.slice(1)])
    .mockResolvedValue(groups)
  mocks.triggerPublic.mockImplementationOnce(() => new Promise(resolve => { finishPost = resolve }))
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  const [first, second, hidden] = wrapper.findAll('article')
  const button = first.get<HTMLButtonElement>('footer button')
  expect(second.get('footer button').exists()).toBe(true)
  expect(hidden.find('button').exists()).toBe(false)

  await vi.advanceTimersByTimeAsync(60_000)
  const oldSignal = mocks.results.mock.lastCall?.[0] as AbortSignal
  await button.trigger('click')
  await button.trigger('click')
  expect(mocks.triggerPublic.mock.calls.map(([id]) => id)).toEqual([7])
  expect(button.element.disabled).toBe(true)
  expect(second.get<HTMLButtonElement>('button').element.disabled).toBe(false)

  finishPost({ sample_id: 'sample-7' })
  await flushPromises()
  expect(button.element.disabled).toBe(false)
  expect(oldSignal.aborted).toBe(true)
  finishPoll([])
  await flushPromises()
  expect(first.get('.badge').text()).toContain('channelDetection.reviewResult.running')
  await vi.advanceTimersByTimeAsync(4_000)
  expect(mocks.results).toHaveBeenCalledTimes(4)
})

it('shows the cooldown toast only for the matching 429 reason and refreshes on a stale 404', async () => {
  signIn()
  const toast = vi.spyOn(useAppStore(), 'showError')
  mocks.results.mockResolvedValueOnce([{ name: 'One', group_id: 7 }]).mockResolvedValue([{ name: 'One' }])
  mocks.triggerPublic.mockRejectedValueOnce({ status: 429, reason: 'CHANNEL_DETECTION_PUBLIC_COOLDOWN' })
    .mockRejectedValueOnce({ status: 429, reason: 'RATE_LIMIT_EXCEEDED' })
    .mockRejectedValueOnce({ status: 409, reason: 'CHANNEL_DETECTION_BUSY' })
    .mockRejectedValueOnce({ status: 404, reason: 'CHANNEL_DETECTION_PUBLIC_MANUAL_DISABLED' })
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  const button = wrapper.get<HTMLButtonElement>('article button')
  for (const message of ['publicCooldown', 'triggerError', 'busyRetry']) {
    await button.trigger('click')
    await flushPromises()
    expect(toast).toHaveBeenLastCalledWith('channelDetection.' + message)
    expect(button.element.disabled).toBe(false)
  }
  await button.trigger('click')
  await flushPromises()
  expect(wrapper.find('article button').exists()).toBe(false)
  expect(mocks.results).toHaveBeenCalledTimes(2)
})

it('aborts an old public submission and discards its toast after logout', async () => {
  const auth = signIn()
  const toast = vi.spyOn(useAppStore(), 'showError')
  mocks.results.mockResolvedValue([{ name: 'One', group_id: 7 }])
  let rejectOld!: (error: unknown) => void
  mocks.triggerPublic.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject }))
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  await wrapper.get('article button').trigger('click')
  const signal = mocks.triggerPublic.mock.lastCall?.[1] as AbortSignal
  auth.user = null
  auth.token = null
  await flushPromises()
  rejectOld({ status: 429, reason: 'CHANNEL_DETECTION_PUBLIC_COOLDOWN' })
  await flushPromises()
  expect(signal.aborted).toBe(true)
  expect(toast).not.toHaveBeenCalled()
  expect(wrapper.find('article button').exists()).toBe(false)
  expect(mocks.triggerPublic).toHaveBeenCalledOnce()
})

it('shows results without trigger controls for signed-out visitors even when a group ID is present', async () => {
  mocks.results.mockResolvedValue([{ name: 'Public result', group_id: 7, sample }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  expect(wrapper.get('article').text()).toContain('Public result')
  expect(wrapper.get('article img').exists()).toBe(true)
  expect(wrapper.find('article button').exists()).toBe(false)
  expect(mocks.triggerPublic).not.toHaveBeenCalled()
})

it('shows the manual downgrade action only to administrators with a current sample', async () => {
  const admin = useAuthStore()
  admin.user = { id: 1, role: 'admin' } as NonNullable<typeof admin.user>
  admin.token = 'admin'
  mocks.results.mockResolvedValue([
    { name: 'Ready', group_id: 7, model: 'fixture-model', sample_id: 'sample-7', sample },
    { name: 'Empty', group_id: 8, model: 'fixture-model', sample_id: 'sample-8' },
    { name: 'Failed', group_id: 9, model: 'fixture-model', sample_id: 'sample-9', sample, latest_review: { status: 'detection_failed', checked_at: checkedAt } },
  ])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  const [ready, empty, failed] = wrapper.findAll('article')
  expect(ready.findAll('button').map(button => button.text())).toContain('Degraded')
  expect(empty.findAll('button').map(button => button.text())).not.toContain('Degraded')
  expect(failed.findAll('button').map(button => button.text())).not.toContain('Degraded')

  admin.user = { id: 2, role: 'user' } as NonNullable<typeof admin.user>
  await flushPromises()
  expect(wrapper.findAll('article')[0].findAll('button').map(button => button.text())).not.toContain('Degraded')
})

it('uses the concise completed downgrade label in both locales and keeps card actions grouped', async () => {
  const admin = useAuthStore()
  admin.user = { id: 1, role: 'admin' } as NonNullable<typeof admin.user>
  admin.token = 'admin'
  mocks.results.mockResolvedValue([{
    name: 'Ready', group_id: 7, model: 'fixture-model', sample_id: 'sample-7', sample,
  }])

  expect(zhChannelDetection.markDowngrade).toBe('已降智')
  expect(enChannelDetection.markDowngrade).toBe('Degraded')

  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const card = wrapper.get('article')
  const footer = card.get('footer')
  expect(footer.findAll('button')).toHaveLength(2)
  expect(footer.text()).toContain('Degraded')
  expect(footer.find('time').exists()).toBe(true)
  expect(footer.classes()).toContain('mt-auto')
  expect(footer.classes()).not.toContain('my-auto')
})

it('requires confirmation, suppresses duplicate marking, refreshes after success, and handles stale or generic errors', async () => {
  const admin = useAuthStore()
  admin.user = { id: 1, role: 'admin' } as NonNullable<typeof admin.user>
  admin.token = 'admin'
  const group = { name: 'Ready', group_id: 7, model: 'fixture-model', sample_id: 'sample-7', sample }
  mocks.results.mockResolvedValue([group])
  const toast = vi.spyOn(useAppStore(), 'showError')
  mocks.adminResults.mockResolvedValue([group])
  const wrapper = mount(GroupDetectionView, { global: { stubs: { teleport: true } } })
  const chooseMark = async () => {
    await mark().trigger('click')
    await flushPromises()
    await wrapper.get('[data-mark-only]').trigger('click')
  }
  await flushPromises()
  const mark = () => wrapper.get('article').findAll('button')[1]

  await mark().trigger('click')
  await flushPromises()
  expect(wrapper.find('[data-mark-suspend]').exists()).toBe(false)
  await wrapper.get('[data-cancel-mark]').trigger('click')
  expect(mocks.markObvious).not.toHaveBeenCalled()

  let finish!: (value: unknown) => void
  mocks.markObvious.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  await chooseMark()
  await mark().trigger('click')
  expect(mocks.markObvious).toHaveBeenCalledOnce()
  expect(mocks.markObvious).toHaveBeenCalledWith(7, 'sample-7', 'fixture-model', expect.any(AbortSignal))
  expect(mark().element.disabled).toBe(true)
  finish({ status: 'complete', final: 'obvious', source: 'manual' })
  await flushPromises()
  expect(mocks.results).toHaveBeenCalledTimes(2)
  expect(mark().element.disabled).toBe(false)

  mocks.markObvious.mockRejectedValueOnce({ status: 409 })
  await chooseMark()
  await flushPromises()
  expect(mocks.results).toHaveBeenCalledTimes(3)

  mocks.markObvious.mockRejectedValueOnce({ status: 500 })
  await chooseMark()
  await flushPromises()
  expect(toast).toHaveBeenCalledWith('channelDetection.markDowngradeError')
})
it('offers suspension only for a matching private scope and reloads even when sync is pending', async () => {
  const auth = useAuthStore()
  auth.user = { id: 1, role: 'admin' } as NonNullable<typeof auth.user>
  auth.token = 'admin'
  const group = { name: 'Ready', group_id: 7, model: 'fixture-model', sample_id: 'sample-7', sample }
  const confirmation = { account_name: 'Private account', scope_version: 'scope', suspend_minutes: 30, groups: [{ id: 7, name: 'Ready' }, { id: 9, name: 'Other' }] }
  mocks.results.mockResolvedValue([group])
  mocks.adminResults.mockResolvedValueOnce([{ ...group, sample_id: 'new', confirmation }]).mockResolvedValue([{ ...group, confirmation }])
  const pending = vi.spyOn(useAppStore(), 'showInfo')
  const warning = vi.spyOn(useAppStore(), 'showWarning')
  mocks.confirm.mockResolvedValue({ sync_pending: true })
  const wrapper = mount(GroupDetectionView, { global: { stubs: { teleport: true } } })
  await flushPromises()
  const open = async () => {
    await wrapper.get('article').findAll('button')[1].trigger('click')
    await flushPromises()
  }
  await open()
  expect(wrapper.find('[data-mark-suspend]').exists()).toBe(false)
  await wrapper.get('[data-cancel-mark]').trigger('click')
  await open()
  expect(wrapper.get('[role="dialog"]').text()).toContain('Other')
  expect(mocks.confirm).not.toHaveBeenCalled()
  await wrapper.get('[data-mark-suspend]').trigger('click')
  await flushPromises()
  expect(mocks.markObvious.mock.invocationCallOrder[0]).toBeLessThan(mocks.confirm.mock.invocationCallOrder[0])
  expect(mocks.confirm).toHaveBeenCalledWith(7, 'sample-7', 'scope', expect.any(AbortSignal))
  expect(pending).toHaveBeenCalledWith('channelDetection.suspensionPending')
  expect(mocks.results).toHaveBeenCalledTimes(2)

  mocks.confirm.mockRejectedValueOnce({ status: 409, reason: 'CHANNEL_DETECTION_LAST_ACCOUNT' })
  await open()
  await wrapper.get('[data-mark-suspend]').trigger('click')
  await flushPromises()
  expect(warning).toHaveBeenCalledWith('channelDetection.suspensionBlocked')
  expect(mocks.results).toHaveBeenCalledTimes(3)

  mocks.markObvious.mockRejectedValueOnce({ status: 409 })
  await open()
  await wrapper.get('[data-mark-suspend]').trigger('click')
  await flushPromises()
  expect(mocks.confirm).toHaveBeenCalledTimes(2)
})

it('shows a shared recheck on the ordinary signed-in group card', async () => {
  const auth = useAuthStore()
  auth.user = { id: 2, role: 'user' } as NonNullable<typeof auth.user>
  auth.token = 'user'
  mocks.results.mockResolvedValue([{ name: 'Ready', group_id: 7, can_recheck: true }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  expect(wrapper.get('article').text()).toContain('channelDetection.canRecheck')
  mocks.triggerPublic.mockRejectedValueOnce({ status: 409, reason: 'CHANNEL_DETECTION_BUSY' })
  mocks.results.mockResolvedValue([{ name: 'Ready', group_id: 7, latest_review: { status: 'running', checked_at: checkedAt } }])
  await wrapper.get('article button').trigger('click')
  await flushPromises()
  expect(mocks.triggerPublic).toHaveBeenCalledWith(7, expect.any(AbortSignal))
  expect(wrapper.get('article').text()).toContain('channelDetection.reviewResult.running')
  expect(wrapper.get('article').text()).not.toContain('channelDetection.canRecheck')
  expect(mocks.adminResults).not.toHaveBeenCalled()
})

it('respects reduced motion without adding a player', async () => {
  const animated = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 400"><style>circle{animation:move 2s infinite}</style><circle r="5"><animateTransform attributeName="transform"/></circle></svg>'
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener() {}, removeEventListener() {} }))
  try {
    mocks.results.mockResolvedValue([{ name: 'Group', sample: { ...sample, svg: animated } }])
    const wrapper = mount(GroupDetectionView)
    await flushPromises()
    const source = decodeURIComponent(wrapper.get('img').attributes('src'))
    expect(source).not.toContain('<animateTransform')
    expect(source).toContain('animation: none !important')
    expect(source).toContain('viewBox="0 0 640 400"')
    expect(wrapper.get('section').attributes('aria-label')).toBe('channelDetection.publicTitle')
    expect(wrapper.find('article button').exists()).toBe(false)
  } finally {
    vi.unstubAllGlobals()
  }
})

it('keeps new animation declarations in the inert SVG image URL', async () => {
  const animated = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"><animate attributeName="r" from="1" to="2" dur="1s" repeatCount="indefinite"/></circle></svg>'
  mocks.results.mockResolvedValue([{ name: 'New', sample: { ...sample, subject: 'crocodile', svg: animated } }])
  const wrapper = mount(GroupDetectionView)
  await flushPromises()
  const image = wrapper.get('img')
  expect(image.attributes('src')).toBe('data:image/svg+xml;charset=utf-8,' + encodeURIComponent(animated))
  expect(image.attributes('alt')).toBe('channelDetection.crocodileAlt')
  await image.trigger('click')
  expect(wrapper.find('article button, [aria-haspopup="dialog"]').exists()).toBe(false)
  expect(document.querySelector('[role="dialog"]')).toBeNull()
  expect(mocks.triggerPublic).not.toHaveBeenCalled()
  expect(wrapper.find('svg, iframe, object').exists()).toBe(false)
})

it.each([
  ['wide', '<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="300" viewBox="0 0 1200 300"/>'],
  ['tall', '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="1200" viewBox="0 0 300 1200"/>'],
  ['responsive', '<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 560 400"/>'],
])('keeps the %s sample at its intrinsic ratio without a fixed aspect frame', async (_name, ratioSvg) => {
  mocks.results.mockResolvedValue([{ name: 'Ratio', sample: { ...sample, svg: ratioSvg } }])

  const wrapper = mount(GroupDetectionView)
  await flushPromises()

  const figure = wrapper.get('figure.detection-sample')
  const image = figure.get('img')
  expect(figure.classes()).toEqual(expect.arrayContaining(['w-full', 'overflow-hidden']))
  expect(image.classes()).toEqual(expect.arrayContaining(['block', 'h-auto', 'w-full']))
  expect(figure.attributes('style')).toBeUndefined()
  expect(figure.classes().some(name => name.startsWith('aspect-'))).toBe(false)
  expect(image.attributes('src')).toBe('data:image/svg+xml;charset=utf-8,' + encodeURIComponent(ratioSvg))
})
