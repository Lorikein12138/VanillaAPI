import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import ChannelDetectionView from '../ChannelDetectionView.vue'

const mocks = vi.hoisted(() => ({
  config: vi.fn(),
  groups: vi.fn(),
  models: vi.fn(),
  save: vi.fn(),
  testVision: vi.fn(),
}))

vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: mocks }))
vi.mock('@/stores/channelDetection', () => ({
  useChannelDetectionStore: () => ({ refresh: vi.fn(), setPublicEnabled: vi.fn() }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, values?: { protocol?: string }) => values?.protocol ? key + ' ' + values.protocol : key }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

enableAutoUnmount(afterEach)

const config = {
  enabled: true,
  interval_minutes: 60,
  suspend_minutes: 45,
  auto_confirm_missing_svg: false,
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
  mocks.config.mockImplementation(async () => structuredClone(config))
  mocks.groups.mockResolvedValue([])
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
  expect(mocks.save).toHaveBeenLastCalledWith({ ...config, vision_reviewer: { ...gemini, base_url: shortURL, api_key: 'test-key' } })
  expect(key.element.type).toBe('password')
  expect(key.element.value).toBe('')
  expect(mocks.config).toHaveBeenCalledTimes(2)
  refresh({ ...config, interval_minutes: 105, vision_reviewer: { ...gemini, has_api_key: true } })
  await flushPromises()
  expect(url.element.value).toBe(gemini.base_url)
  expect(wrapper.get<HTMLInputElement>('#detection-interval').element.value).toBe('60')
  expect(wrapper.text()).toContain('channelDetection.reviewerKeyStored')

  await wrapper.get('form').trigger('submit')
  expect(mocks.save).toHaveBeenLastCalledWith(config)
})

it('retains the stored key for a model edit at the saved URL and protocol', async () => {
  mocks.config
    .mockResolvedValueOnce({ ...config, vision_reviewer: { ...gemini, has_api_key: true } })
    .mockResolvedValueOnce({ ...config, vision_reviewer: { ...gemini, model: 'another-model', has_api_key: true } })
  const wrapper = await openView()
  await wrapper.get('#detection-review-model').setValue('another-model')
  await wrapper.get('form').trigger('submit')
  expect(mocks.save).toHaveBeenCalledWith({ ...config, vision_reviewer: { ...gemini, model: 'another-model' } })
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
  expect(mocks.save).toHaveBeenLastCalledWith(config)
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
  expect(mocks.save).toHaveBeenLastCalledWith({ ...config, vision_reviewer: { ...gemini, base_url: equivalentURL } })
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
    expect(mocks.save).toHaveBeenCalledWith({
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
  expect(mocks.save).toHaveBeenLastCalledWith(config)

  await wrapper.findAll('button').find(button => button.text() === 'channelDetection.clearReviewer')!.trigger('click')
  await flushPromises()
  expect(document.activeElement).toBe(wrapper.get('#detection-review-url').element)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(mocks.save).toHaveBeenLastCalledWith({ ...config, vision_reviewer: {} })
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
