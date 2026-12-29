import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'

import type { ApiKey } from '@/types'
import { keysAPI } from '@/api'
import { setSiteDisplayCurrency } from '@/utils/siteCurrency'
import KeysView from '../KeysView.vue'

const {
  listKeys,
  updateKey,
  bulkDeleteKeys,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getUserGroupRates,
  showError,
  showSuccess,
  showWarning,
  copyToClipboard,
  isCurrentStep,
  nextStep,
} = vi.hoisted(() => ({
  listKeys: vi.fn(),
  updateKey: vi.fn(),
  bulkDeleteKeys: vi.fn(),
  getPublicSettings: vi.fn(),
  getDashboardApiKeysUsage: vi.fn(),
  getAvailableGroups: vi.fn(),
  getUserGroupRates: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  showWarning: vi.fn(),
  copyToClipboard: vi.fn(),
  isCurrentStep: vi.fn(),
  nextStep: vi.fn(),
}))

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'keys.apiKey': 'API Key',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.id': 'ID',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: vi.fn(),
    update: updateKey,
    bulkDelete: bulkDeleteKeys,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getUserGroupRates,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
    showWarning,
  }),
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => key.startsWith('keys.bulkDelete.') && params
        ? `${key} ${Object.values(params).join('/')}`
        : messages[key] ?? key,
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-test-key',
  name: 'test-key',
  group_id: null,
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const AppLayoutStub = {
  template: '<div><slot /></div>',
}

const TablePageLayoutStub = {
  template: `
    <div>
      <slot name="filters" />
      <slot name="actions" />
      <slot name="table" />
      <slot name="pagination" />
    </div>
  `,
}

const DataTableStub = {
  name: 'DataTable',
  props: { columns: Array, data: Array, selectedKeys: Array, selectable: Boolean, loading: Boolean },
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <button data-test="sort-current-concurrency" @click="$emit('sort', 'current_concurrency', 'asc')">
        Sort Current Concurrency
      </button>
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <slot name="cell-name" :value="row.name" :row="row" />
        <slot name="cell-group" :value="row.group" :row="row" />
        <slot name="cell-actions" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"></select>',
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const PaginationStub = {
  name: 'Pagination',
  props: ['page', 'total', 'pageSize'],
  emits: ['update:page', 'update:pageSize'],
  template: `
    <div>
      <button data-test="page-size-50" @click="$emit('update:pageSize', 50)">50</button>
      <button data-test="page-2" @click="$emit('update:page', 2)">Page 2</button>
    </div>
  `,
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const mountView = async () => {
  const wrapper = mount(KeysView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: PaginationStub,
        BaseDialog: {
          props: ['show', 'title'],
          emits: ['close'],
          template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
        },
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: true,
        EndpointPopover: true,
        GroupBadge: true,
        GroupOptionItem: true,
        Teleport: true,
      },
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

describe('user KeysView column settings', () => {
  beforeEach(() => {
    localStorage.clear()
    setSiteDisplayCurrency('USD')

    listKeys.mockReset()
    updateKey.mockReset()
    bulkDeleteKeys.mockReset()
    vi.mocked(keysAPI.create).mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupRates.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    showWarning.mockReset()
    vi.mocked(keysAPI.delete).mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupRates.mockResolvedValue({})
    isCurrentStep.mockReturnValue(false)
  })

  it('opens the current media platform and updates an existing key only after a group is chosen', async () => {
    const key = { ...createApiKey(), group_id: 2, group: { id: 2, name: 'Original group', platform: 'openai' } }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, group_id: 3 })
    getAvailableGroups.mockResolvedValue([
      { id: 1, name: 'Text group', platform: 'openai' },
      { id: 2, name: 'Original group', platform: 'openai', model_type: 'image', display_category: 'custom:Studio' },
      { id: 3, name: 'Video group', platform: 'openai', model_type: 'video', display_category: 'custom:Studio' }
    ])

    const wrapper = await mountView()
    await wrapper.get('.group\\/dropdown button').trigger('click')
    const select = (field: string) => wrapper.findComponent(`[id="key-switch-${field}"]`)
    expect(wrapper.get<HTMLInputElement>('input[name="key-switch-type"][value="image"]').element.checked).toBe(true)
    expect(select('platform').props('modelValue')).toBe('custom:studio')
    expect(select('group').props('modelValue')).toBe(2)
    await wrapper.get('input[name="key-switch-type"][value="video"]').setValue()
    expect(select('group').props('options').map((option: { value: number }) => option.value)).toEqual([3])
    expect(updateKey).not.toHaveBeenCalled()
    await select('group').vm.$emit('update:modelValue', 3)
    await flushPromises()
    expect(updateKey).toHaveBeenCalledWith(1, { group_id: 3 })
    expect(wrapper.find('[id="key-switch-group"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Test group', platform } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        expect(params.get('endpoint')).toBe(`${window.location.origin}/antigravity`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { choice: 'claudeCode', app: 'claude' },
    { choice: 'codexHttp', app: 'codex' },
    { choice: 'geminiCli', app: 'gemini' },
  ])('imports a composite key to CC Switch as $app after choosing $choice', async ({ choice, app }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Composite group', platform: 'composite' } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      await getButtonByText(wrapper, 'keys.importToCcSwitch').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      expect(open).not.toHaveBeenCalled()
      const dialogText = wrapper.get('[role="dialog"]').text()
      expect(dialogText).toContain('keys.ccsClientSelect.claudeCode')
      expect(dialogText).toContain('keys.ccsClientSelect.codexHttp')
      expect(dialogText).toContain('keys.ccsClientSelect.geminiCli')
      expect(dialogText).not.toContain('keys.ccsClientSelect.codexWebSocket')

      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (app === 'claude' || app === 'gemini') {
        expect(params.get('endpoint')).toBe(window.location.origin)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain('\nsupports_websockets = false\n')
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSelect = wrapper.findAllComponents({ name: 'Select' })
      .find((select) => select.props('options').length === 2 &&
        select.props('options')[0].value === 'active')!
    statusSelect.vm.$emit('update:modelValue', 'inactive')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'DataTable' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSelect.props('modelValue')).toBe(formStatus)
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    expect(table.props('selectable')).toBe(true)
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it.each(['filter', 'page size', 'sort'])('clears selection on %s changes', async (change) => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    if (change === 'filter') {
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    } else if (change === 'page size') {
      await wrapper.get('[data-test="page-size-50"]').trigger('click')
    } else {
      table.vm.$emit('sort', 'created_at', 'asc')
    }
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  describe('bulk deletion', () => {
    const keys = [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }]

    const openConfirmation = async (wrapper: VueWrapper, ids: number[]) => {
      const table = wrapper.getComponent({ name: 'DataTable' })
      table.vm.$emit('update:selectedKeys', ids)
      await nextTick()
      await wrapper.get('[data-test="bulk-delete-keys"]').trigger('click')
      const dialog = wrapper.findAllComponents({ name: 'ConfirmDialog' })
        .find((candidate) => candidate.props('title') === 'keys.bulkDelete.title')!
      expect(dialog.props('show')).toBe(true)
      expect(dialog.props('danger')).toBe(true)
      return { table, dialog }
    }

    beforeEach(() => {
      listKeys.mockResolvedValue({ items: keys, total: 2, pages: 1 })
    })

    it('cancels without deleting or clearing the selection', async () => {
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1, 2])

      expect(dialog.props('message')).toBe('keys.bulkDelete.confirm 2')
      dialog.vm.$emit('cancel')
      await nextTick()

      expect(dialog.props('show')).toBe(false)
      expect(bulkDeleteKeys).not.toHaveBeenCalled()
      expect(table.props('selectedKeys')).toEqual([1, 2])
      wrapper.unmount()
    })

    it.each(['search', 'page', 'page size', 'sort', 'refresh'])(
      'invalidates the confirmation when %s starts a list reload',
      async (change) => {
        const wrapper = await mountView()
        const { table, dialog } = await openConfirmation(wrapper, [1])
        if (change === 'search') {
          // The search event arrives after the confirmation opens because the input is debounced.
          const search = wrapper.getComponent({ name: 'SearchInput' })
          search.vm.$emit('update:modelValue', 'Second')
          search.vm.$emit('search', 'Second')
        } else if (change === 'sort') {
          table.vm.$emit('sort', 'created_at', 'asc')
        } else {
          const controls: Record<string, string> = {
            page: '[data-test="page-2"]',
            'page size': '[data-test="page-size-50"]',
            refresh: 'button[title="Refresh"]',
          }
          void wrapper.get(controls[change]).trigger('click')
        }
        dialog.vm.$emit('confirm')
        await flushPromises()

        expect(listKeys).toHaveBeenCalledTimes(2)
        expect(dialog.props('show')).toBe(false)
        expect(bulkDeleteKeys).not.toHaveBeenCalled()
        wrapper.unmount()
      }
    )

    it.each(['opening', 'confirming'])(
      'blocks %s bulk deletion on page 2 until the search applies on page 1',
      async (stage) => {
        listKeys.mockResolvedValue({ items: keys, total: 40, pages: 2 })
        const wrapper = await mountView()
        await wrapper.get('[data-test="page-2"]').trigger('click')
        await flushPromises()
        const table = wrapper.getComponent({ name: 'DataTable' })
        const confirmation = stage === 'confirming'
          ? (await openConfirmation(wrapper, [1])).dialog
          : undefined
        if (!confirmation) table.vm.$emit('update:selectedKeys', [1])

        const search = wrapper.getComponent({ name: 'SearchInput' })
        search.vm.$emit('update:modelValue', 'Second')
        await nextTick()
        const button = wrapper.get<HTMLButtonElement>('[data-test="bulk-delete-keys"]')
        expect(button.element.disabled).toBe(true)
        if (confirmation) confirmation.vm.$emit('confirm')
        else await button.trigger('click')
        await nextTick()

        expect(bulkDeleteKeys).not.toHaveBeenCalled()
        expect(listKeys.mock.calls.map(([page]) => page)).toEqual([1, 2])
        expect(wrapper.findAllComponents({ name: 'ConfirmDialog' })
          .find((dialog) => dialog.props('title') === 'keys.bulkDelete.title')?.props('show')).toBe(false)

        search.vm.$emit('search', 'Second')
        await flushPromises()
        expect(listKeys).toHaveBeenLastCalledWith(
          1, expect.any(Number), expect.objectContaining({ search: 'Second' }), expect.any(Object)
        )
        expect(table.props('selectedKeys')).toEqual([])
        const { dialog } = await openConfirmation(wrapper, [2])
        expect(dialog.props('message')).toBe('keys.bulkDelete.confirm 1')
        wrapper.unmount()
      }
    )

    it('rejects confirmation when the visible selection differs from the snapshot', async () => {
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1])
      table.vm.$emit('update:selectedKeys', [1, 2])
      dialog.vm.$emit('confirm')
      await nextTick()

      expect(dialog.props('show')).toBe(false)
      expect(bulkDeleteKeys).not.toHaveBeenCalled()
      expect(table.props('selectedKeys')).toEqual([1, 2])
      wrapper.unmount()
    })

    it.each(['before opening', 'before confirming'])(
      'blocks bulk deletion with a key edit still in flight %s',
      async (stage) => {
        const key = { ...keys[0], group_id: 1 }
        listKeys.mockResolvedValueOnce({ items: [key, keys[1]], total: 2, pages: 1 })
        let finishUpdate!: (result: ApiKey) => void
        updateKey.mockReturnValue(new Promise((resolve) => { finishUpdate = resolve }))
        const wrapper = await mountView()
        const table = wrapper.getComponent({ name: 'DataTable' })
        const confirmation = stage === 'before confirming'
          ? (await openConfirmation(wrapper, [1])).dialog
          : undefined
        if (!confirmation) table.vm.$emit('update:selectedKeys', [1])

        await getButtonByText(wrapper, 'common.edit').trigger('click')
        await wrapper.get('#key-form').trigger('submit')
        expect(updateKey).toHaveBeenCalledOnce()
        await wrapper.get('[data-test="close-dialog"]').trigger('click')
        const button = wrapper.get<HTMLButtonElement>('[data-test="bulk-delete-keys"]')
        expect(button.element.disabled).toBe(true)
        if (confirmation) confirmation.vm.$emit('confirm')
        else await button.trigger('click')
        await nextTick()

        expect(bulkDeleteKeys).not.toHaveBeenCalled()
        expect(wrapper.findAllComponents({ name: 'ConfirmDialog' })
          .find((dialog) => dialog.props('title') === 'keys.bulkDelete.title')?.props('show')).toBe(false)
        finishUpdate(key)
        await flushPromises()
        expect(button.element.disabled).toBe(false)
        wrapper.unmount()
      }
    )

    it('submits the visible snapshot once and locks conflicting controls until refresh', async () => {
      let finishDelete!: (result: { succeededIds: number[]; failures: [] }) => void
      bulkDeleteKeys.mockReturnValue(new Promise((resolve) => { finishDelete = resolve }))
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1, 99, 1])
      expect(dialog.props('message')).toBe('keys.bulkDelete.confirm 1')

      dialog.vm.$emit('confirm')
      dialog.vm.$emit('confirm')
      await nextTick()

      expect(bulkDeleteKeys.mock.calls).toEqual([[[1]]])
      expect(wrapper.get<HTMLButtonElement>('[data-test="bulk-edit-keys"]').element.disabled).toBe(true)
      const singleDelete = getButtonByText(wrapper, 'common.delete')
      expect(singleDelete.attributes('disabled')).toBeDefined()
      table.vm.$emit('update:selectedKeys', [2])
      await wrapper.get('[data-test="page-2"]').trigger('click')
      wrapper.getComponent({ name: 'SearchInput' }).vm.$emit('search')
      expect(table.props('selectedKeys')).toEqual([1])
      expect(listKeys).toHaveBeenCalledOnce()

      let finishRefresh!: (result: { items: ApiKey[]; total: number; pages: number }) => void
      listKeys.mockReturnValueOnce(new Promise((resolve) => { finishRefresh = resolve }))
      finishDelete({ succeededIds: [1], failures: [] })
      await flushPromises()
      expect(table.props('data')).toEqual([keys[1]])
      expect(wrapper.get<HTMLButtonElement>('button[title="Refresh"]').element.disabled).toBe(true)

      finishRefresh({ items: [keys[1]], total: 1, pages: 1 })
      await flushPromises()
      expect(wrapper.get<HTMLButtonElement>('button[title="Refresh"]').element.disabled).toBe(false)
      expect(table.props('selectedKeys')).toEqual([])
      expect(showSuccess).toHaveBeenCalledWith('keys.bulkDelete.success 1')
      wrapper.unmount()
    })

    it('keeps visible failures selected and reports a partial result', async () => {
      bulkDeleteKeys.mockResolvedValue({ succeededIds: [1], failures: [{ id: 2, error: new Error() }] })
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1, 2])
      listKeys.mockResolvedValueOnce({ items: [keys[1]], total: 1, pages: 1 })
      dialog.vm.$emit('confirm')
      await flushPromises()

      expect(showWarning).toHaveBeenCalledWith('keys.bulkDelete.partialFailure 1/1/2')
      expect(table.props('data')).toEqual([keys[1]])
      expect(table.props('selectedKeys')).toEqual([2])
      await wrapper.get('[data-test="bulk-delete-keys"]').trigger('click')
      expect(dialog.props('message')).toBe('keys.bulkDelete.confirm 1')
      expect(dialog.props('show')).toBe(true)
      wrapper.unmount()
    })

    it('reports all failed IDs, including those that leave the page after refresh', async () => {
      bulkDeleteKeys.mockResolvedValue({
        succeededIds: [],
        failures: keys.map(({ id, key }) => ({ id, error: new Error(key) })),
      })
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1, 2])
      listKeys.mockResolvedValueOnce({ items: [keys[1]], total: 1, pages: 1 })
      dialog.vm.$emit('confirm')
      await flushPromises()

      expect(showError).toHaveBeenCalledWith('keys.bulkDelete.failure 2/1, 2')
      expect(showSuccess).not.toHaveBeenCalled()
      expect(table.props('selectedKeys')).toEqual([2])
      wrapper.unmount()
    })

    it('reports refresh failure separately and leaves deleted rows removed', async () => {
      bulkDeleteKeys.mockResolvedValue({ succeededIds: [1], failures: [{ id: 2, error: new Error() }] })
      const wrapper = await mountView()
      const { table, dialog } = await openConfirmation(wrapper, [1, 2])
      listKeys.mockRejectedValueOnce(new Error('offline'))
      dialog.vm.$emit('confirm')
      await flushPromises()

      expect(showWarning).toHaveBeenCalledWith('keys.bulkDelete.partialFailure 1/1/2')
      expect(showError).toHaveBeenCalledWith('keys.bulkDelete.refreshFailed')
      expect(table.props('data')).toEqual([keys[1]])
      expect(table.props('selectedKeys')).toEqual([2])
      wrapper.unmount()
    })

    it.each([false, true])('returns to the prior page after emptying the last page (refresh failure: %s)', async (refreshFails) => {
      bulkDeleteKeys.mockResolvedValue({ succeededIds: [2], failures: [] })
      listKeys.mockResolvedValueOnce({ items: [keys[0]], total: 21, pages: 2 })
      const wrapper = await mountView()
      listKeys.mockResolvedValueOnce({ items: [keys[1]], total: 21, pages: 2 })
      await wrapper.get('[data-test="page-2"]').trigger('click')
      await flushPromises()

      const { table, dialog } = await openConfirmation(wrapper, [2])
      if (refreshFails) listKeys.mockRejectedValueOnce(new Error('offline'))
      listKeys.mockResolvedValueOnce({ items: [], total: 20, pages: 1 })
      listKeys.mockResolvedValueOnce({ items: [keys[0]], total: 20, pages: 1 })
      dialog.vm.$emit('confirm')
      await flushPromises()

      if (refreshFails) {
        expect(table.props('data')).toEqual([])
        expect(showError).toHaveBeenCalledWith('keys.bulkDelete.refreshFailed')
        await wrapper.get('button[title="Refresh"]').trigger('click')
        await flushPromises()
      }
      expect(listKeys.mock.calls.map(([page]) => page)).toEqual(refreshFails ? [1, 2, 2, 2, 1] : [1, 2, 2, 1])
      expect(wrapper.getComponent({ name: 'Pagination' }).props('page')).toBe(1)
      expect(table.props('data')).toEqual([keys[0]])
      expect(table.props('selectedKeys')).toEqual([])
      wrapper.unmount()
    })
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(true)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Current Concurrency')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it('renders the current concurrency value', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-test="current-concurrency"]').text()).toBe('3')
  })

  it('marks current concurrency as sortable', async () => {
    const wrapper = await mountView()

    const currentConcurrencyColumn = visibleColumnMeta(wrapper).find(
      (column) => column.key === 'current_concurrency'
    )
    expect(currentConcurrencyColumn?.sortable).toBe(true)
  })

  it.each([
    { key: 'current_concurrency', order: 'asc' },
    { key: 'group', order: 'asc' },
    { key: 'group', order: 'desc' },
  ] as const)('keeps filters and resets pagination and selection when sorting $key $order', async ({ key, order }) => {
    getAvailableGroups.mockResolvedValue([{ id: 42, name: 'OpenAI' }])
    const wrapper = await mountView()

    await wrapper.get('[data-test="page-size-50"]').trigger('click')
    await flushPromises()

    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'target')
    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()

    const selects = wrapper.findAllComponents({ name: 'Select' })
    await selects[0].vm.$emit('update:modelValue', 42)
    await flushPromises()
    await selects[1].vm.$emit('update:modelValue', 'active')
    await flushPromises()

    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect(table.props('selectedKeys')).toEqual([1])
    expect(visibleColumnMeta(wrapper).find((column) => column.key === key)?.sortable).toBe(true)
    listKeys.mockClear()

    table.vm.$emit('sort', key, order)
    await flushPromises()

    expect(table.props('selectedKeys')).toEqual([])
    expect(listKeys).toHaveBeenLastCalledWith(
      1,
      50,
      {
        search: 'target',
        status: 'active',
        group_id: 42,
        sort_by: key,
        sort_order: order,
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  describe('key group picker', () => {
    const availableGroups = [
      { id: 1, name: 'Claude', platform: 'anthropic' },
      { id: 2, name: 'Image A', platform: 'openai', model_type: 'image', display_category: 'custom:Studio' },
      { id: 3, name: 'Image B', platform: 'openai', model_type: 'image', display_category: 'custom:STUDIO' },
      { id: 4, name: 'Gemini relay', platform: 'openai', model_type: 'image', display_category: 'gemini' },
      { id: 5, name: 'Audio', platform: 'openai', model_type: 'audio', display_category: 'domestic' },
      { id: 6, name: 'Video', platform: 'openai', model_type: 'video', display_category: 'custom:Studio' }
    ]
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[id="key-form-group"]')
    const platformSelect = (wrapper: VueWrapper) => wrapper.findComponent('[id="key-form-platform"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const chooseType = (wrapper: VueWrapper, value: string) =>
      wrapper.get(`input[name="key-form-type"][value="${value}"]`).setValue()
    const choosePlatform = (wrapper: VueWrapper, value: string) =>
      platformSelect(wrapper).vm.$emit('update:modelValue', value)
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    it('defaults legacy groups to text and filters configured platforms within each media type', async () => {
      const wrapper = await openCreate()
      expect(optionIds(wrapper)).toEqual([1])
      await chooseType(wrapper, 'image')
      expect(platformSelect(wrapper).props('options')).toEqual([
        { value: 'gemini', label: 'Gemini' },
        { value: 'custom:studio', label: 'Studio' }
      ])
      expect(optionIds(wrapper)).toEqual([])
      await choosePlatform(wrapper, 'custom:studio')
      expect(optionIds(wrapper)).toEqual([2, 3])
      await choosePlatform(wrapper, 'gemini')
      expect(optionIds(wrapper)).toEqual([4])
      await chooseType(wrapper, 'audio')
      expect(platformSelect(wrapper).props('modelValue')).toBe('domestic')
      expect(optionIds(wrapper)).toEqual([5])
      await chooseType(wrapper, 'video')
      expect(optionIds(wrapper)).toEqual([6])
      wrapper.unmount()
    })

    it('matches the plaza platform order and sorts groups by effective rate, then name', async () => {
      getAvailableGroups.mockResolvedValue([
        { id: 10, name: 'Custom image', platform: 'openai', model_type: 'image', display_category: 'custom:A Studio', rate_multiplier: 1 },
        { id: 11, name: 'Gemini image', platform: 'gemini', model_type: 'image', rate_multiplier: 1 },
        { id: 12, name: 'Zulu', platform: 'openai', model_type: 'image', rate_multiplier: 0.25 },
        { id: 13, name: 'Bravo', platform: 'openai', model_type: 'image', rate_multiplier: 0.75 },
        { id: 14, name: 'Alpha', platform: 'openai', model_type: 'image', rate_multiplier: 1 },
      ])
      getUserGroupRates.mockResolvedValue({ 12: 2, 14: 0.75 })
      const wrapper = await openCreate()
      expect(platformSelect(wrapper).props('options').map((option: { value: string }) => option.value))
        .toEqual(['openai', 'gemini', 'custom:a studio'])
      await choosePlatform(wrapper, 'openai')
      expect(optionIds(wrapper)).toEqual([14, 13, 12])
      wrapper.unmount()
    })

    it('clears stale selections and submits only the newly selected group', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await chooseType(wrapper, 'image')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')

      await choosePlatform(wrapper, 'gemini')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 4)
      await choosePlatform(wrapper, 'custom:studio')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await groupSelect(wrapper).vm.$emit('update:modelValue', 4)
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await groupSelect(wrapper).vm.$emit('update:modelValue', 3)
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 3 })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 3])
      wrapper.unmount()
    })

    it('handles empty and late-arriving groups', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      expect(wrapper.findAll<HTMLInputElement>('input[name="key-form-type"]').every(input => input.element.disabled)).toBe(true)
      expect(wrapper.text()).toContain('common.noGroupsAvailable')
      expect(optionIds(wrapper)).toEqual([])
      resolveGroups([availableGroups[5]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[value="video"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="text"]').element.disabled).toBe(true)
      expect(optionIds(wrapper)).toEqual([6])
      wrapper.unmount()
    })

    it('resets creation filters when the dialog is reopened', async () => {
      const wrapper = await openCreate()
      await chooseType(wrapper, 'video')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 6)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect(optionIds(wrapper)).toEqual([1])
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      wrapper.unmount()
    })

    it('locates the bound group when opening the edit form', async () => {
      listKeys.mockResolvedValueOnce({
        items: [{ ...createApiKey(), group_id: 6 }],
        total: 1, page: 1, page_size: 20, pages: 1
      })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.get<HTMLInputElement>('input[name="key-form-type"][value="video"]').element.checked).toBe(true)
      expect(platformSelect(wrapper).props('modelValue')).toBe('custom:studio')
      expect(groupSelect(wrapper).props('modelValue')).toBe(6)
      expect(optionIds(wrapper)).toEqual([6])
      wrapper.unmount()
    })
  })

  describe('usage stats loading', () => {
    it('keeps refreshed CNY usage when an aborted response arrives late', async () => {
      setSiteDisplayCurrency('CNY')
      let resolveOldUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValueOnce(new Promise((resolve) => { resolveOldUsage = resolve }))
      const wrapper = await mountView()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 3.25 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-test="usage"]').text()).toContain('¥0.0000')
      expect(wrapper.get('[data-test="usage"]').text()).toContain('¥3.2500')

      resolveOldUsage({ stats: { 1: { api_key_id: 1, today_actual_cost: 5, total_actual_cost: 10 } } })
      await flushPromises()
      expect(wrapper.get('[data-test="usage"]').text()).toContain('¥3.2500')
      expect(wrapper.get('[data-test="usage"]').text()).not.toContain('¥10.0000')
    })

    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'DataTable' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })
})
