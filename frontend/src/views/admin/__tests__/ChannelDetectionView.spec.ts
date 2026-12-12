import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import Select from '@/components/common/Select.vue'
import ChannelDetectionView from '../ChannelDetectionView.vue'

const mocks = vi.hoisted(() => ({
  config: vi.fn(),
  groups: vi.fn(),
  models: vi.fn(),
  save: vi.fn(),
  list: vi.fn(),
}))

vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: mocks }))
vi.mock('@/api/admin/accounts', () => ({ list: mocks.list }))
vi.mock('@/stores/channelDetection', () => ({
  useChannelDetectionStore: () => ({ refresh: vi.fn(), setPublicEnabled: vi.fn() }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const config = {
  enabled: true,
  interval_minutes: 60,
  suspend_minutes: 45,
  auto_confirm_missing_svg: false,
  daily_anchor_time: '',
  groups: [{ group_id: 7, model: 'detector' }],
}

beforeEach(() => {
  vi.resetAllMocks()
  mocks.config.mockResolvedValue(config)
  mocks.groups.mockResolvedValue([])
  mocks.list.mockResolvedValue({ items: [], pages: 1 })
})

it('filters the paginated account directory against the selected groups and saves a dedicated reviewer', async () => {
  mocks.list
    .mockResolvedValueOnce({
      items: [
        { id: 1, name: 'Unschedulable', schedulable: false },
        { id: 2, name: 'Detection group member', schedulable: true, group_ids: [7] },
        { id: 4, name: 'Total quota', schedulable: true, quota_limit: 10 },
        { id: 5, name: 'Daily quota', schedulable: true, quota_daily_limit: 10 },
        { id: 6, name: 'Weekly quota', schedulable: true, quota_weekly_limit: 10 },
      ],
      pages: 2,
    })
    .mockResolvedValueOnce({
      items: [{ id: 3, name: 'Separate reviewer', schedulable: true, quota_limit: 0 }],
      pages: 2,
    })
  const wrapper = mount(ChannelDetectionView)
  try {
    await flushPromises()
    const reviewer = wrapper.findAllComponents(Select).find(select => select.props('id') === 'detection-review-account')!
    expect(reviewer.exists()).toBe(true)
    expect(reviewer.props('options')).toEqual([{ value: 3, label: 'Separate reviewer' }])
    expect(mocks.list).toHaveBeenNthCalledWith(2, 2, 100, { type: 'apikey', platform: 'openai', status: 'active', lite: '1' })
    reviewer.vm.$emit('update:modelValue', 3)
    await flushPromises()
    await wrapper.get('#detection-review-model').setValue(' vision-model ')
    await wrapper.get('form').trigger('submit')
    expect(mocks.save).toHaveBeenCalledWith({
      ...config,
      vision_reviewer: { account_id: 3, model: 'vision-model' },
    })
  } finally {
    wrapper.unmount()
  }
})

it('keeps an existing reviewer visible when its account is unavailable and sends explicit clearing', async () => {
  mocks.config.mockResolvedValue({ ...config, vision_reviewer: { account_id: 99, model: 'existing' } })
  mocks.list.mockRejectedValueOnce(new Error('listing unavailable'))
  const wrapper = mount(ChannelDetectionView, { attachTo: document.body })
  try {
    await flushPromises()
    const reviewer = wrapper.findAllComponents(Select).find(select => select.props('id') === 'detection-review-account')!
    expect(reviewer.props('modelValue')).toBe(99)
    expect((wrapper.get('#detection-review-model').element as HTMLInputElement).value).toBe('existing')
    await wrapper.get('form').trigger('submit')
    expect(mocks.save).toHaveBeenLastCalledWith(config)
    await flushPromises()
    await wrapper.findAll('button')
      .find(button => button.text() === 'channelDetection.retry')!.trigger('click')
    await flushPromises()
    expect(reviewer.props('modelValue')).toBe(99)
    await wrapper.findAll('button')
      .find(button => button.text() === 'channelDetection.clearReviewer')!.trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('#detection-review-account').element)
    await wrapper.get('form').trigger('submit')
    expect(mocks.save).toHaveBeenLastCalledWith({
      ...config,
      vision_reviewer: { account_id: 0, model: '' },
    })
  } finally {
    wrapper.unmount()
  }
})
