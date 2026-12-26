import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '@/stores/auth'
import { advanceStoredLogin } from '@/api/sessionSignal'
import ChannelDetectionView from '../ChannelDetectionView.vue'

const mocks = vi.hoisted(() => ({
  adminResults: vi.fn(),
  config: vi.fn(),
  groups: vi.fn(),
  models: vi.fn(),
  save: vi.fn(),
  testVision: vi.fn(),
  trigger: vi.fn(),
  refresh: vi.fn(),
  setPublicEnabled: vi.fn(),
}))

vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: mocks }))
vi.mock('@/stores/channelDetection', () => ({
  useChannelDetectionStore: () => ({ refresh: mocks.refresh, setPublicEnabled: mocks.setPublicEnabled }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string, values?: { protocol?: string; group?: string; time?: string; status?: string }) =>
      [key, values?.protocol, values?.group, values?.time, values?.status].filter(Boolean).join(' '),
    locale: { value: 'en' },
  }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

enableAutoUnmount(afterEach)

const config = {
  enabled: true,
  public_manual_enabled: false,
  public_manual_cooldown_enabled: false,
  public_manual_cooldown_minutes: 60,
  interval_minutes: 60,
  vision_concurrency: 2,
  suspension_enabled: false,
  suspend_minutes: 45,
  auto_confirm_missing_svg: false,
  protect_last_account: false,
  daily_anchor_time: '',
  groups: [{ group_id: 7, model: 'detector' }],
}
const gemini = {
  base_url: 'https://vision.example.com/v1beta',
  protocol: 'gemini',
  model: 'gemini-flash',
}

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  setActivePinia(createPinia())
  const auth = useAuthStore()
  auth.user = { id: 1, role: 'admin' } as NonNullable<typeof auth.user>
  auth.token = 'first'
  mocks.adminResults.mockResolvedValue([])
  mocks.config.mockImplementation(async () => structuredClone(config))
  mocks.groups.mockResolvedValue([])
})

afterEach(() => {
  localStorage.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

async function openView() {
  const wrapper = mount(ChannelDetectionView, { attachTo: document.body, global: { stubs: { teleport: true } } })
  await flushPromises()
  return wrapper
}

async function selectProtocol(wrapper: Awaited<ReturnType<typeof openView>>, label: string) {
  await wrapper.get('#detection-review-protocol').trigger('click')
  const option = wrapper.findAll('[role="option"]').find(candidate => candidate.text() === label)
  expect(option).toBeDefined()
  await option!.trigger('click')
}

it('keeps the saved suspension rules while disabling the master switch', async () => {
  mocks.config.mockResolvedValueOnce({ ...config, suspension_enabled: true, auto_confirm_missing_svg: true })
  const wrapper = await openView()
  const master = wrapper.get('#detection-suspension-enabled')
  expect(master.attributes('aria-checked')).toBe('true')
  await master.trigger('click')
  expect(wrapper.get('#detection-suspend-minutes').attributes('disabled')).toBeDefined()
  expect(wrapper.get('[aria-labelledby="detection-auto-suspend"]').attributes('disabled')).toBeDefined()
  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toMatchObject({
    enabled: true, suspension_enabled: false, suspend_minutes: 45, auto_confirm_missing_svg: true,
  })
})

it('saves last-account protection', async () => {
  mocks.config.mockResolvedValueOnce({ ...config, suspension_enabled: true, protect_last_account: undefined })
  const wrapper = await openView()
  const toggle = wrapper.get('#detection-protect-last-account')
  expect(toggle.attributes('aria-checked')).toBe('false')
  await toggle.trigger('click')
  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toMatchObject({ protect_last_account: true })
})

it('defaults legacy concurrency to one and saves an integer from one through four with the form', async () => {
  mocks.config.mockResolvedValueOnce({ ...config, vision_concurrency: undefined })
  const wrapper = await openView()
  const field = wrapper.get<HTMLInputElement>('#detection-vision-concurrency')
  expect(field.element.value).toBe('1')
  for (const invalid of ['', '0', '2.5', '5']) {
    await field.setValue(invalid)
    expect(field.element.checkValidity()).toBe(false)
  }
  await field.setValue('4')
  expect(field.element.checkValidity()).toBe(true)
  expect(mocks.save).not.toHaveBeenCalled()
  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toEqual({ ...config, vision_concurrency: 4 })
})

it('tests the current Gemini draft and submits a write-only key', async () => {
  const shortURL = 'https://vision.example.com/'
  let refresh!: (result: typeof config & { vision_reviewer: typeof gemini & { has_api_key: boolean } }) => void
  mocks.config
    .mockResolvedValueOnce(structuredClone(config))
    .mockReturnValueOnce(new Promise(resolve => { refresh = resolve }))
  mocks.testVision.mockResolvedValue({ passed: true })
  const wrapper = await openView()
  const url = wrapper.get<HTMLInputElement>('#detection-review-url')
  await url.setValue(shortURL)
  await selectProtocol(wrapper, 'channelDetection.reviewerProtocols.gemini')
  expect(wrapper.get('#detection-review-protocol').attributes('aria-label')).toContain('channelDetection.reviewerProtocols.gemini')
  const key = wrapper.get<HTMLInputElement>('#detection-review-key')
  await key.setValue('test-key')
  await wrapper.get('#detection-review-model').setValue(gemini.model)
  await wrapper.get('#detection-review-test').trigger('click')
  await flushPromises()

  expect(mocks.testVision).toHaveBeenCalledWith({
    vision_reviewer: { ...gemini, base_url: shortURL, api_key: 'test-key' },
    groups: config.groups,
  }, expect.any(AbortSignal))
  expect(wrapper.text()).toContain('channelDetection.reviewerTestPassed')
  expect(mocks.save).not.toHaveBeenCalled()

  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save.mock.lastCall?.[0]).toEqual({ ...config, vision_reviewer: { ...gemini, base_url: shortURL, api_key: 'test-key' } })
  expect(key.element.type).toBe('password')
  expect(key.element.value).toBe('')
  expect(mocks.config).toHaveBeenCalledTimes(2)
  refresh({ ...config, interval_minutes: 105, vision_reviewer: { ...gemini, has_api_key: true } })
  await flushPromises()
  expect(url.element.value).toBe(gemini.base_url)
  expect(wrapper.get<HTMLInputElement>('#detection-interval').element.value).toBe('60')
  expect(wrapper.text()).toContain('channelDetection.reviewerKeyStored')

  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toEqual(config)
})

it('retains the stored key for a model edit at the saved URL and protocol', async () => {
  mocks.config
    .mockResolvedValueOnce({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
    .mockResolvedValueOnce({ ...config, vision_reviewer: { ...gemini, model: 'another-model', has_api_key: true } })
  const wrapper = await openView()
  await wrapper.get('#detection-review-model').setValue('another-model')
  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toEqual({ ...config, vision_reviewer: { ...gemini, model: 'another-model' } })
})

it('retains a successful save without the secret when the configuration refresh fails', async () => {
  mocks.config
    .mockResolvedValueOnce(structuredClone(config))
    .mockRejectedValueOnce(new Error('refresh failed'))
  const wrapper = await openView()
  const url = wrapper.get<HTMLInputElement>('#detection-review-url')
  await url.setValue('https://vision.example.com/')
  await selectProtocol(wrapper, 'channelDetection.reviewerProtocols.gemini')
  await wrapper.get('#detection-review-model').setValue(gemini.model)
  const key = wrapper.get<HTMLInputElement>('#detection-review-key')
  await key.setValue('test-key')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.config).toHaveBeenCalledTimes(2)
  expect(key.element.value).toBe('')
  expect(url.element.value).toBe('https://vision.example.com/')
  expect(wrapper.text()).toContain('channelDetection.reviewerKeyStored')
  expect(wrapper.text()).not.toContain('refresh failed')
  await wrapper.get('form').trigger('submit')
  expect(mocks.save.mock.lastCall?.[0]).toEqual(config)
})

it('defers equivalent URL matching to the server without sending a draft or saved key', async () => {
  mocks.config.mockImplementation(async () => ({ ...structuredClone(config), vision_reviewer: { ...gemini, has_api_key: true } }))
  mocks.testVision.mockResolvedValue({ passed: true })
  const wrapper = await openView()
  const equivalentURL = 'https://VISION.example.com:443/'
  const url = wrapper.get<HTMLInputElement>('#detection-review-url')
  await url.setValue(equivalentURL)
  expect(wrapper.text()).toContain('channelDetection.reviewerKeySameRecipient')
  await wrapper.get('#detection-review-test').trigger('click')
  await flushPromises()
  expect(mocks.testVision).toHaveBeenCalledWith({
    groups: config.groups,
    vision_reviewer: { ...gemini, base_url: equivalentURL },
  }, expect.any(AbortSignal))
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save.mock.lastCall?.[0]).toEqual({ ...config, vision_reviewer: { ...gemini, base_url: equivalentURL } })
  expect(url.element.value).toBe(gemini.base_url)
})

it.each(['URL', 'protocol'])('clears the typed key and requires a fresh key for a different %s', async field => {
  mocks.config.mockResolvedValue({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
  mocks.save.mockRejectedValueOnce({ reason: 'CHANNEL_DETECTION_VISION_KEY_REQUIRED', message: 'sensitive upstream error' })
  const wrapper = await openView()
  const key = wrapper.get<HTMLInputElement>('#detection-review-key')
  expect(key.element.value).toBe('')
  await key.setValue('previous-draft-key')
  if (field === 'URL') {
    await wrapper.get('#detection-review-url').setValue('https://other.example.com/v1beta')
  } else {
    await selectProtocol(wrapper, 'channelDetection.reviewerProtocols.anthropic')
  }
  expect(key.element.value).toBe('')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  if (field === 'URL') {
    expect(mocks.save.mock.lastCall?.[0]).toEqual({
      ...config,
      vision_reviewer: { ...gemini, base_url: 'https://other.example.com/v1beta' },
    })
  } else {
    expect(mocks.save).not.toHaveBeenCalled()
  }
  expect(wrapper.get('[role="alert"]').text()).toContain('channelDetection.reviewerKeyRequired')
  expect(document.activeElement).toBe(key.element)
})

it('focuses a translated reviewer error returned by save', async () => {
  mocks.config.mockResolvedValue({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
  mocks.save.mockRejectedValue({ reason: 'CHANNEL_DETECTION_VISION_NOT_INDEPENDENT', message: 'sensitive upstream error' })
  const wrapper = await openView()
  await wrapper.get('#detection-review-model').setValue('another-model')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  const feedback = wrapper.get('[role="alert"]')
  expect(feedback.text()).toContain('channelDetection.reviewerNotIndependent')
  expect(wrapper.text()).not.toContain('sensitive upstream error')
  expect(document.activeElement).toBe(feedback.element)
})

it('inherits the legacy reviewer unless explicitly cleared', async () => {
  mocks.config.mockResolvedValueOnce({ ...config, vision_reviewer: { account_id: 99, model: 'existing' } })
  const wrapper = await openView()
  expect(wrapper.text()).toContain('channelDetection.reviewerLegacy')
  expect(wrapper.get<HTMLInputElement>('#detection-review-model').element.value).toBe('')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save.mock.lastCall?.[0]).toEqual(config)

  await wrapper.findAll('button').find(button => button.text() === 'channelDetection.clearReviewer')!.trigger('click')
  await flushPromises()
  expect(document.activeElement).toBe(wrapper.get('#detection-review-url').element)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save.mock.lastCall?.[0]).toEqual({ ...config, vision_reviewer: {} })
  expect(wrapper.text()).not.toContain('channelDetection.reviewerLegacy')
})

it('reports a test challenge mismatch and displays only translated API failures', async () => {
  mocks.config.mockResolvedValue({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
  mocks.testVision
    .mockResolvedValueOnce({ passed: false, failure: 'challenge_mismatch' })
    .mockRejectedValueOnce({ reason: 'CHANNEL_DETECTION_VISION_NOT_INDEPENDENT', message: 'sensitive upstream error' })
  const wrapper = await openView()
  const test = wrapper.get('#detection-review-test')
  await test.trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toContain('channelDetection.reviewerTestFailures.challenge_mismatch')
  await test.trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toContain('channelDetection.reviewerNotIndependent')
  expect(wrapper.text()).not.toContain('sensitive upstream error')
})

it('discards a result after the reviewer draft changes during the request', async () => {
  mocks.config.mockResolvedValue({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
  let finish!: (result: { passed: boolean }) => void
  mocks.testVision.mockReturnValue(new Promise(resolve => { finish = resolve }))
  const wrapper = await openView()
  await wrapper.get('#detection-review-test').trigger('click')
  await wrapper.get('#detection-review-model').setValue('changed-model')
  expect(mocks.testVision.mock.calls[0][1].aborted).toBe(true)
  finish({ passed: true })
  await flushPromises()
  expect(wrapper.text()).not.toContain('channelDetection.reviewerTestPassed')
})

const groups = [7, 8, 9].map(id => ({
  id, name: 'Group ' + id, active: true, has_models: true, mode_restricted: false, claude_code_only: false,
}))
const idle = (id: number, model = 'detector') => ({
  group_id: id, name: 'Group ' + id, model, trigger_state: 'idle',
})

it('orders the entire directory by display provider and numeric multiplier, keeping ties stable', async () => {
  mocks.models.mockResolvedValue(['detector'])
  mocks.groups.mockResolvedValue([
    { ...groups[0], platform: 'openai', rate_multiplier: 10 },
    { ...groups[1], platform: 'openai', display_category: 'domestic', rate_multiplier: 0.1 },
    { ...groups[2], platform: 'anthropic', rate_multiplier: 20 },
    { ...groups[0], id: 11, platform: 'openai', rate_multiplier: 2 },
    { ...groups[0], id: 12, platform: 'openai', rate_multiplier: 2 },
  ])
  const wrapper = await openView()
  expect(wrapper.findAll('[id^="detection-group-"]').map(el => el.attributes('id')))
    .toEqual([9, 11, 12, 7, 8].map(id => 'detection-group-' + id))
  expect(wrapper.findAll('li').find(row => row.find('#detection-group-8').exists())?.text()).toContain('0.1×')
})

it('keeps a deleted selection removable without displaying a multiplier', async () => {
  const wrapper = await openView()
  const row = wrapper.get('li')
  expect(row.text()).toContain('channelDetection.groupDeleted')
  expect(row.text()).not.toContain('×')
  await row.get('[role="switch"]').trigger('click')
  expect(wrapper.find('#detection-group-7').exists()).toBe(false)
})

it('updates the group count and retains switch focus when expanding a row', async () => {
  setupDetectionRows()
  const wrapper = await openView()
  const header = wrapper.get('[aria-labelledby="detection-groups"] header')
  expect(header.text()).toContain('2 / 16')
  const toggle = wrapper.get<HTMLButtonElement>('[aria-labelledby="detection-group-9"]')
  toggle.element.focus()
  await toggle.trigger('click')
  await flushPromises()
  expect(header.text()).toContain('3 / 16')
  expect(document.activeElement).toBe(toggle.element)
  expect(wrapper.find('#detection-model-9').exists()).toBe(true)
})

function setupDetectionRows() {
  mocks.config.mockImplementation(async () => ({
    ...config, groups: [7, 8].map(group_id => ({ group_id, model: 'detector' })),
  }))
  mocks.groups.mockResolvedValue(groups)
  mocks.models.mockResolvedValue(['detector', 'new-model'])
  mocks.adminResults.mockResolvedValue([idle(7), idle(8)])
}

type Wrapper = Awaited<ReturnType<typeof openView>>
const runStatus = (wrapper: Wrapper, id: number) => wrapper.get('#detection-model-status-' + id)
const progress = (wrapper: Wrapper, id: number) => wrapper.get('#detection-progress-' + id)
const chooseModel = async (wrapper: Wrapper, id: number, name: string) => {
  await wrapper.get('#detection-model-' + id).trigger('click')
  const option = wrapper.findAll('[role="option"]').find(candidate => candidate.text() === name)
  expect(option).toBeDefined()
  await option!.trigger('click')
}

it('keeps model drafts through result refreshes without manual trigger controls', async () => {
  setupDetectionRows()
  const wrapper = await openView()
  expect(wrapper.find('[id^="detection-trigger-"]').exists()).toBe(false)
  expect(wrapper.find('#detection-batch-status').exists()).toBe(false)
  await chooseModel(wrapper, 7, 'new-model')
  await wrapper.get('[aria-labelledby="detection-group-9"]').trigger('click')
  await flushPromises()
  await chooseModel(wrapper, 9, 'detector')
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  expect(mocks.save).not.toHaveBeenCalled()
  expect(wrapper.get('#detection-model-7').text()).toContain('new-model')
  expect(wrapper.get('#detection-model-9').text()).toContain('detector')

  mocks.adminResults.mockResolvedValue([idle(7, 'new-model'), idle(8), idle(9)])
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save.mock.lastCall?.[0]).toMatchObject({
    groups: [{ group_id: 7, model: 'new-model' }, { group_id: 8, model: 'detector' }, { group_id: 9, model: 'detector' }],
  })
})

it('polls until the reviewer finishes', async () => {
  setupDetectionRows()
  vi.useFakeTimers()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  mocks.adminResults.mockResolvedValueOnce([
    { ...idle(7), latest_review: { status: 'reviewing', checked_at: '2026-11-27T02:00:00Z' } },
  ]).mockResolvedValue([idle(7)])
  const wrapper = await openView()
  expect(progress(wrapper, 7).text()).toContain('channelDetection.reviewResult.reviewing')
  await vi.advanceTimersByTimeAsync(4_000)
  expect(wrapper.find('#detection-progress-7').exists()).toBe(false)
})

it('shows detection failure next to the group name without a second status line', async () => {
  setupDetectionRows()
  mocks.adminResults.mockResolvedValue([
    { ...idle(7), latest_review: { status: 'detection_failed' }, generation_failure: 'svg_rejected' },
    idle(8),
  ])
  const wrapper = await openView()
  const result = wrapper.get('#detection-result-7')
  expect(result.text()).toContain('channelDetection.reviewResult.detection_failed')
  expect(result.text()).toContain('channelDetection.generationFailure.svg_rejected')
  expect(result.element.parentElement).toBe(wrapper.get('#detection-group-7').element.parentElement)
  expect(runStatus(wrapper, 7).text()).toBe('')
})

it('polls running, busy and pending reviews and keeps finished results beside the group name', async () => {
  setupDetectionRows()
  vi.useFakeTimers()
  const visibility = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  const checked_at = '2026-11-27T02:00:00Z'
  mocks.adminResults.mockResolvedValueOnce([
    { ...idle(7), trigger_state: 'running' },
    { ...idle(8), trigger_state: 'busy' },
  ]).mockResolvedValueOnce([
    { ...idle(7), latest_review: { checked_at, status: 'pending' } },
    idle(8),
  ]).mockResolvedValue([
    { ...idle(7), latest_review: { checked_at, status: 'review_failed' }, vision_failure: 'timeout' },
    { ...idle(8), trigger_state: 'no_send', latest: { checked_at, pelican_status: 'untested' } },
  ])
  const wrapper = await openView()
  expect(progress(wrapper, 8).text()).toContain('channelDetection.busy')
  expect(progress(wrapper, 7).text()).toContain('channelDetection.running')

  await vi.advanceTimersByTimeAsync(4_000)
  expect(progress(wrapper, 7).text()).toContain('channelDetection.reviewResult.pending')
  visibility.mockReturnValue(true)
  document.dispatchEvent(new Event('visibilitychange'))
  await vi.advanceTimersByTimeAsync(8_000)
  expect(mocks.adminResults).toHaveBeenCalledTimes(2)
  visibility.mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  expect(mocks.adminResults).toHaveBeenCalledTimes(3)
  expect(wrapper.get('#detection-result-7').attributes('title')).toContain('channelDetection.visionFailure.timeout')
  expect(wrapper.get('#detection-result-8').text()).toContain('channelDetection.noSend')
  expect(runStatus(wrapper, 7).text()).toBe('')
  expect(runStatus(wrapper, 8).text()).toBe('')
  await vi.advanceTimersByTimeAsync(59_999)
  expect(mocks.adminResults).toHaveBeenCalledTimes(3)
  await vi.advanceTimersByTimeAsync(1)
  expect(mocks.adminResults).toHaveBeenCalledTimes(4)
})

it('keeps configuration editable when results fail', async () => {
  setupDetectionRows()
  mocks.adminResults.mockRejectedValueOnce({ message: 'results secret' })
  const wrapper = await openView()
  expect(wrapper.text()).not.toContain('secret')
  expect(wrapper.text()).toContain('channelDetection.resultsLoadError')
  expect(wrapper.get<HTMLInputElement>('#detection-interval').element.disabled).toBe(false)

  const retry = wrapper.findAll('button').find(button => button.text() === 'channelDetection.retry')
  await retry!.trigger('click')
  await flushPromises()
  expect(wrapper.text()).not.toContain('channelDetection.resultsLoadError')
})

it.each(['save', 'self-test', 'refresh'])('blocks %s after a cross-tab login before storage events arrive', async action => {
  setupDetectionRows()
  const auth = useAuthStore()
  localStorage.setItem('auth_user', JSON.stringify(auth.user))
  localStorage.setItem('auth_token', 'first')
  const wrapper = await openView()
  await wrapper.get('#detection-review-url').setValue('https://review.example.test')
  await wrapper.get('#detection-review-model').setValue('vision-model')
  await wrapper.get('#detection-review-key').setValue('old-draft-key')
  const identity = auth.sessionIdentity
  advanceStoredLogin()
  localStorage.setItem('auth_user', JSON.stringify({ id: 2, role: 'admin' }))
  localStorage.setItem('auth_token', 'second')

  if (action === 'save') await wrapper.get('form').trigger('submit')
  if (action === 'self-test') await wrapper.get('#detection-review-test').trigger('click')
  if (action === 'refresh') {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    hidden.mockRestore()
  }
  await flushPromises()

  expect(auth.sessionIdentity).toBe(identity)
  expect(wrapper.find('form').exists()).toBe(false)
  expect(wrapper.get('[role="alert"]').text()).toBe('channelDetection.sessionChanged')
  expect(wrapper.find('[id^="detection-trigger-"]').exists()).toBe(false)
  expect(mocks.trigger).not.toHaveBeenCalled()
  expect(mocks.save).not.toHaveBeenCalled()
  expect(mocks.testVision).not.toHaveBeenCalled()
  expect(mocks.adminResults).toHaveBeenCalledOnce()
})

it('ignores stored token rotation and aborts results when another tab starts a new login', async () => {
  setupDetectionRows()
  const auth = useAuthStore()
  localStorage.setItem('auth_user', JSON.stringify(auth.user))
  localStorage.setItem('auth_token', 'first')
  const wrapper = await openView()
  let finish!: (results: unknown[]) => void
  mocks.adminResults.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  const signal = mocks.adminResults.mock.lastCall?.[0] as AbortSignal

  localStorage.setItem('auth_token', 'rotated')
  window.dispatchEvent(new StorageEvent('storage', { key: 'auth_token' }))
  await flushPromises()
  expect(signal.aborted).toBe(false)
  expect(wrapper.find('form').exists()).toBe(true)

  advanceStoredLogin()
  window.dispatchEvent(new StorageEvent('storage', { key: 'auth_login_generation' }))
  finish([{ ...idle(7), name: 'Result from old login' }])
  await flushPromises()
  expect(signal.aborted).toBe(true)
  expect(wrapper.find('form').exists()).toBe(false)
  expect(wrapper.get('[role="alert"]').text()).toBe('channelDetection.sessionChanged')
  expect(mocks.adminResults).toHaveBeenCalledTimes(2)
})

it('defaults absent public settings and saves public triggering independently of scheduling', async () => {
  setupDetectionRows()
  mocks.config.mockResolvedValueOnce({
    ...config,
    public_manual_enabled: undefined,
    public_manual_cooldown_enabled: undefined,
    public_manual_cooldown_minutes: undefined,
  })
  const wrapper = await openView()
  const manual = wrapper.get('#detection-public-manual-enabled')
  const cooldown = wrapper.get('#detection-public-cooldown-enabled')
  const minutes = wrapper.get<HTMLInputElement>('#detection-public-cooldown-minutes')
  expect(manual.attributes('aria-checked')).toBe('false')
  expect(cooldown.attributes('aria-checked')).toBe('false')
  expect(minutes.element.value).toBe('60')
  await cooldown.trigger('click')
  for (const invalid of ['', '0', '1.5', '10081']) {
    await minutes.setValue(invalid)
    expect(minutes.element.checkValidity()).toBe(false)
  }
  await minutes.setValue('10080')
  expect(minutes.element.checkValidity()).toBe(true)
  await manual.trigger('click')
  await wrapper.get('[aria-labelledby="detection-schedule"][role="switch"]').trigger('click')
  await wrapper.get('form').trigger('submit')
  await flushPromises()

  expect(mocks.save.mock.lastCall?.[0]).toMatchObject({
    enabled: false,
    public_manual_enabled: true,
    public_manual_cooldown_enabled: true,
    public_manual_cooldown_minutes: 10080,
    groups: config.groups,
  })
  expect(mocks.setPublicEnabled).not.toHaveBeenCalled()
  expect(mocks.refresh).toHaveBeenCalledWith(true)
  expect(wrapper.find('[id^="detection-trigger-"]').exists()).toBe(false)
  expect(mocks.trigger).not.toHaveBeenCalled()
  expect(mocks.adminResults).toHaveBeenCalledTimes(2)

  await wrapper.get('[aria-labelledby="detection-schedule"][role="switch"]').trigger('click')
  await manual.trigger('click')
  await wrapper.get('[aria-labelledby="detection-schedule"][role="switch"]').trigger('click')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.setPublicEnabled).toHaveBeenCalledWith(false)
  expect(mocks.refresh).toHaveBeenCalledTimes(2)
})

it.each([
  ['running', 'channelDetection.running'],
  ['pending', 'channelDetection.reviewResult.pending'],
  ['reviewing', 'channelDetection.reviewResult.reviewing'],
])('shows %s progress in public-only mode without manual triggers', async (status, label) => {
  setupDetectionRows()
  mocks.config.mockResolvedValueOnce({
    ...config,
    enabled: false,
    public_manual_enabled: true,
    groups: [7, 8].map(group_id => ({ group_id, model: 'detector' })),
  })
  const checked_at = '2026-11-27T02:00:00Z'
  mocks.adminResults.mockResolvedValue([
    {
      ...idle(7),
      latest: { checked_at, pelican_status: 'untested' },
      latest_review: { checked_at, status },
    },
    { ...idle(8), trigger_state: 'no_send', latest: { checked_at, pelican_status: 'untested' } },
  ])
  const wrapper = await openView()
  expect(progress(wrapper, 7).text()).toContain(label)
  expect(wrapper.find('#detection-result-7').exists()).toBe(false)
  expect(wrapper.get('#detection-result-8').text()).toContain('channelDetection.noSend')
  expect(wrapper.find('[id^="detection-trigger-"]').exists()).toBe(false)
  expect(mocks.trigger).not.toHaveBeenCalled()
})
