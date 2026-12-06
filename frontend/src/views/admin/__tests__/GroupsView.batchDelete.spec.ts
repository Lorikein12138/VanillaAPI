import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import { advanceStoredLogin, bindSessionSignal, staleSessionSignal } from '@/api/sessionSignal'
import enOverview from '@/i18n/locales/en/admin/overview'
import type { AdminGroup, PaginatedResponse } from '@/types'
import GroupsView from '../GroupsView.vue'

const { list, deleteGroup, getUsageSummary, getCapacitySummary, getLiveCapability, getModelAllowlistCandidates, showError, auth } = vi.hoisted(() => ({
  list: vi.fn(),
  deleteGroup: vi.fn(),
  getModelAllowlistCandidates: vi.fn(),
  getUsageSummary: vi.fn(),
  getCapacitySummary: vi.fn(),
  getLiveCapability: vi.fn(),
  showError: vi.fn(),
  auth: { isSimpleMode: false, sessionSignal: vi.fn() },
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      list,
      delete: deleteGroup,
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
    },
  },
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({}) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({
    locale: { value: 'en' },
    t: (key: string, values: Record<string, string | number> = {}) => {
      const prefix = 'admin.groups.bulkDelete.'
      if (!key.startsWith(prefix)) return key
      const path = key.slice(prefix.length).split('.')
      const translation = path.reduce<unknown>((value, part) => (value as Record<string, unknown>)[part], enOverview.groups.bulkDelete)
      return typeof translation === 'string'
        ? translation.replace(/\{(\w+)\}/g, (_, field) => String(values[field]))
        : key
    },
  }),
}))

const group = (id: number, overrides: Partial<AdminGroup> = {}): AdminGroup => ({
  id,
  name: `Group ${id}`,
  platform: 'openai',
  status: 'active',
  subscription_type: 'standard',
  account_count: 0,
  ...overrides,
} as AdminGroup)

const page = (items: AdminGroup[], pageNumber = 1, pages = 1): PaginatedResponse<AdminGroup> => ({
  items,
  page: pageNumber,
  page_size: 20,
  pages,
  total: pages > 1 ? 20 + items.length : items.length,
})

const wrappers: VueWrapper[] = []
const mountView = async (desktop = true) => {
  vi.spyOn(window, 'matchMedia').mockReturnValue({
    matches: desktop,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  } as unknown as MediaQueryList)
  const wrapper = mount(GroupsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        GroupRateMultipliersModal: true,
        GroupRPMOverridesModal: true,
        Teleport: true,
      },
    },
  })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}

const rowSelections = (wrapper: VueWrapper) => wrapper.findAll<HTMLInputElement>('[data-testid="group-select-row"]')
const pageSelection = (wrapper: VueWrapper) => wrapper.get<HTMLInputElement>('[data-testid="group-select-page"]')
const openBatch = (wrapper: VueWrapper) => wrapper.get('[data-testid="group-batch-actions"] .btn-danger').trigger('click')
const confirmButton = (wrapper: VueWrapper) => wrapper.get<HTMLButtonElement>('[role="dialog"] .bg-red-600')
const result = (wrapper: VueWrapper) => wrapper.get('[data-testid="group-batch-result"]').text()
const deletedIds = () => deleteGroup.mock.calls.map(([id]) => id)

const useAdminSession = (id: number) => {
  localStorage.setItem('auth_user', JSON.stringify({ id, role: 'admin' }))
  localStorage.setItem('auth_token', `test-token-${id}`)
  advanceStoredLogin()
  const controller = new AbortController()
  auth.sessionSignal.mockImplementation(() => bindSessionSignal(controller.signal))
}

beforeEach(() => {
  localStorage.clear()
  auth.isSimpleMode = false
  auth.sessionSignal.mockReset()
  useAdminSession(1)
  showError.mockClear()
  list.mockReset().mockResolvedValue(page([group(1), group(2)]))
  deleteGroup.mockReset().mockResolvedValue(undefined)
  getModelAllowlistCandidates.mockResolvedValue([])
  getUsageSummary.mockResolvedValue([])
  getCapacitySummary.mockResolvedValue([])
  getLiveCapability.mockResolvedValue({ supported: false })
})

afterEach(() => {
  wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  vi.restoreAllMocks()
})

describe('admin group batch deletion', () => {
  it('submits a serial snapshot once and preserves only a visible failed group for retry', async () => {
    const first = group(1)
    const subscription = group(2, { subscription_type: 'subscription' })
    list.mockResolvedValueOnce(page([first, subscription])).mockResolvedValueOnce(page([subscription])).mockResolvedValueOnce(page([]))
    let completeFirst!: () => void
    deleteGroup.mockImplementationOnce(() => new Promise<void>(resolve => { completeFirst = resolve }))
      .mockRejectedValueOnce({ status: 409, reason: 'GROUP_NOT_EMPTY', message: 'group contains accounts' })

    const wrapper = await mountView()
    await rowSelections(wrapper)[0].setValue(true)
    expect(pageSelection(wrapper).element.indeterminate).toBe(true)
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    const dialog = wrapper.findAllComponents(ConfirmDialog).find(item => item.props('show'))!
    expect(dialog.text()).toContain('Delete 2 selected groups?')
    expect(dialog.text()).toContain('cannot be undone')
    expect(dialog.text()).toContain('Subscriptions associated')
    const panel = wrapper.get('[role="dialog"]')
    const description = panel.get(`[id="${panel.attributes('aria-describedby')}"]`).text()
    expect(description).toContain('cannot be undone')
    expect(description).toContain('Subscriptions associated')
    dialog.vm.$emit('confirm')
    dialog.vm.$emit('confirm')
    await flushPromises()
    expect(deletedIds()).toEqual([1])
    expect(confirmButton(wrapper).element.disabled).toBe(true)
    expect(dialog.text()).toContain('Processing group 1 of 2')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(dialog.props('show')).toBe(true)

    completeFirst()
    await flushPromises()
    expect(deletedIds()).toEqual([1, 2])
    expect(deleteGroup.mock.calls[0][1]).toBe(deleteGroup.mock.calls[1][1])
    expect(staleSessionSignal(list.mock.calls[1][3].signal)).toBe(false)
    expect(getUsageSummary.mock.calls[1][0]).toBe(list.mock.calls[1][3].signal)
    expect(getCapacitySummary.mock.calls[1][0]).toBe(list.mock.calls[1][3].signal)
    expect(result(wrapper)).toBe('Deleted: 1 · Failed: 1')
    expect(wrapper.text()).toContain('Group 2 (#2): This group can only be deleted')
    expect(rowSelections(wrapper).map(row => row.element.checked)).toEqual([true])

    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    await flushPromises()
    expect(deletedIds()).toEqual([1, 2, 2])
    expect(result(wrapper)).toBe('Deleted: 1')
    expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
  })

  it('selects only eligible groups on mobile and keeps selection when the confirmation is cancelled', async () => {
    auth.isSimpleMode = true
    list.mockResolvedValue(page([
      group(1, { account_count: 1 }),
      group(2, { name: 'openai-default' }),
    ]))

    const wrapper = await mountView(false)
    expect(rowSelections(wrapper)[0].element.disabled).toBe(true)
    expect(wrapper.get('#group-selection-reason-1').text()).toContain('after its accounts are removed')
    await pageSelection(wrapper).setValue(true)
    expect(rowSelections(wrapper).map(row => row.element.checked)).toEqual([false, true])
    expect(pageSelection(wrapper).element.checked).toBe(true)
    await openBatch(wrapper)
    const cancel = wrapper.findAll('[role="dialog"] button').find(button => button.text() === 'common.cancel')!
    await cancel.trigger('click')
    expect(deleteGroup).not.toHaveBeenCalled()
    expect(rowSelections(wrapper)[1].element.checked).toBe(true)
    const clear = wrapper.findAll('[data-testid="group-batch-actions"] button').find(button => button.text() === 'Clear selection')!
    await clear.trigger('click')
    expect(pageSelection(wrapper).element.checked).toBe(false)
  })

  it('invalidates a confirmed snapshot immediately when search changes before debounce', async () => {
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    const dialog = wrapper.findAllComponents(ConfirmDialog).find(item => item.props('show'))!
    await wrapper.get('input[type="text"]').setValue('different')
    dialog.vm.$emit('confirm')
    expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
    expect(pageSelection(wrapper).element.disabled).toBe(true)
    expect(list).toHaveBeenCalledTimes(1)
    expect(deleteGroup).not.toHaveBeenCalled()
  })

  it('clears selected rows when the table sorts or pagination changes', async () => {
    const wrapper = await mountView()
    const pagination = wrapper.getComponent(Pagination)
    for (const change of [
      () => pagination.vm.$emit('update:page', 1),
      () => pagination.vm.$emit('update:pageSize', 50),
      () => wrapper.getComponent(DataTable).vm.$emit('sort', 'name', 'desc'),
    ]) {
      await pageSelection(wrapper).setValue(true)
      change()
      await flushPromises()
      expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
    }
  })

  it('tracks an already absent group separately and reloads the last available page', async () => {
    list.mockResolvedValueOnce(page([group(1)], 1, 2))
      .mockResolvedValueOnce(page([group(2)], 2, 2))
      .mockResolvedValueOnce({ ...page([], 2), total: 1 })
      .mockResolvedValueOnce(page([group(1)]))
    deleteGroup.mockRejectedValueOnce({ status: 404, reason: 'GROUP_NOT_FOUND' })
    const wrapper = await mountView()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    await flushPromises()

    expect(result(wrapper)).toBe('Already absent: 1')
    expect(list.mock.calls.map(([pageNumber]) => pageNumber)).toEqual([1, 2, 2, 1])
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
    expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
  })

  it.each([
    [{ status: 0, code: 'ERR_NETWORK' }, 'Outcome unknown: 1'],
    [{ status: 401 }, 'Failed: 1'],
    [{ code: 'ERR_CANCELED' }, 'Outcome unknown: 1'],
  ])('stops later deletions on interruption %j and blocks retry until the list refresh succeeds', async (failure, counts) => {
    list.mockResolvedValueOnce(page([group(1), group(2)])).mockRejectedValueOnce(new Error('Refresh failed'))
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    deleteGroup.mockRejectedValueOnce(failure)
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    await flushPromises()

    expect(deletedIds()).toEqual([1])
    expect(result(wrapper)).toContain(`${counts} · Not attempted: 1`)
    expect(wrapper.get<HTMLButtonElement>('[data-testid="group-batch-actions"] .btn-danger').element.disabled).toBe(true)
    expect(showError).toHaveBeenCalledWith('admin.groups.failedToLoad')
    expect(log).toHaveBeenCalled()

    list.mockResolvedValueOnce(page([group(2)]))
    await wrapper.get('button[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(rowSelections(wrapper).map(row => row.element.checked)).toEqual([true])
  })

  it('keeps the session that opened the dialog when a different admin logs in before confirmation', async () => {
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    useAdminSession(2)
    await confirmButton(wrapper).trigger('click')
    await flushPromises()

    expect(auth.sessionSignal).toHaveBeenCalledTimes(1)
    expect(deleteGroup).not.toHaveBeenCalled()
    expect(list).toHaveBeenCalledTimes(1)
    expect(result(wrapper)).toBe('Not attempted: 2 · The session ended or changed.')
    expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
    expect(pageSelection(wrapper).element.disabled).toBe(true)
  })

  it('reports an unconfirmed in-flight deletion and sends no later requests after a session switch', async () => {
    let finishFirst!: () => void
    deleteGroup.mockImplementationOnce(() => new Promise<void>(resolve => { finishFirst = resolve }))
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    useAdminSession(2)
    expect(staleSessionSignal(deleteGroup.mock.calls[0][1])).toBe(true)
    finishFirst()
    await flushPromises()

    expect(deletedIds()).toEqual([1])
    expect(list).toHaveBeenCalledTimes(1)
    expect(result(wrapper)).toBe('Outcome unknown: 1 · Not attempted: 1 · The session ended or changed.')
    expect(wrapper.text()).toContain('Group 1 (#1): Deletion could not be confirmed.')
    expect(wrapper.find('[data-testid="group-batch-actions"]').exists()).toBe(false)
  })

  it('aborts the in-flight request on unmount without attempting later groups or refreshing', async () => {
    deleteGroup.mockImplementationOnce((_id: number, signal: AbortSignal) => new Promise((_, reject) => {
      signal.addEventListener('abort', () => reject({ code: 'ERR_CANCELED' }), { once: true })
    }))
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    const signal = deleteGroup.mock.calls[0][1] as AbortSignal
    expect(signal.aborted).toBe(false)
    wrapper.unmount()
    wrappers.pop()
    await flushPromises()

    expect(signal.aborted).toBe(true)
    expect(deletedIds()).toEqual([1])
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('stops after a compliance lock and requires a later list refresh before retrying', async () => {
    deleteGroup.mockRejectedValueOnce({ status: 423, code: 'ADMIN_COMPLIANCE_ACK_REQUIRED' })
    const wrapper = await mountView()
    await pageSelection(wrapper).setValue(true)
    await openBatch(wrapper)
    await confirmButton(wrapper).trigger('click')
    await flushPromises()

    expect(deletedIds()).toEqual([1])
    expect(list).toHaveBeenCalledTimes(1)
    expect(result(wrapper)).toBe('Failed: 1 · Not attempted: 1')
    expect(wrapper.text()).toContain('Complete the administrator compliance acknowledgement')
    expect(wrapper.get<HTMLButtonElement>('[data-testid="group-batch-actions"] .btn-danger').element.disabled).toBe(true)
  })
})
