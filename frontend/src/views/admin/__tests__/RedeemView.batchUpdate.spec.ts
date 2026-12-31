import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import RedeemView from '../RedeemView.vue'

const { generate, generateCustomBalance, getUsages, deleteCode, batchDelete } = vi.hoisted(() => ({
  generate: vi.fn(), generateCustomBalance: vi.fn(), getUsages: vi.fn(), deleteCode: vi.fn(), batchDelete: vi.fn()
}))

const { listRedeemCodes, batchUpdateRedeemCodes, getAllGroups, showSuccess, showError, showInfo } =
  vi.hoisted(() => ({
    listRedeemCodes: vi.fn(),
    batchUpdateRedeemCodes: vi.fn(),
    getAllGroups: vi.fn(),
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showInfo: vi.fn()
  }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    redeem: {
      list: listRedeemCodes,
      generate,
      generateCustomBalance,
      getUsages,
      delete: deleteCode,
      batchDelete,
      batchUpdate: batchUpdateRedeemCodes,
      exportCodes: vi.fn()
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess,
    showError,
    showInfo
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { amount?: string; days?: number }) =>
        params?.amount ?? (params?.days ? `${params.days} days` : key),
      te: (key: string) => key.startsWith('admin.redeem.errors.REDEEM_CODE_')
    })
  }
})

const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <table>
      <thead>
        <tr>
          <th v-for="column in columns" :key="column.key">
            <slot :name="'header-' + column.key" :column="column">{{ column.label }}</slot>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in data" :key="row.id">
          <td v-for="column in columns" :key="column.key">
            <slot :name="'cell-' + column.key" :row="row" :value="row[column.key]">
              {{ row[column.key] }}
            </slot>
          </td>
        </tr>
      </tbody>
    </table>
  `
}

const SelectStub = {
  props: ['modelValue', 'options'],
  emits: ['update:modelValue', 'change'],
  setup(props: { options: Array<{ value: unknown; label: string }> }, { emit }: { emit: (event: string, ...args: unknown[]) => void }) {
    const onChange = (event: Event) => {
      const raw = (event.target as HTMLSelectElement).value
      const option = props.options.find((item) => String(item.value ?? '') === raw)
      const value = option ? option.value : raw
      emit('update:modelValue', value)
      emit('change', value, option ?? null)
    }
    return { onChange }
  },
  template: `
    <select v-bind="$attrs" :value="modelValue ?? ''" @change="onChange">
      <option v-for="option in options" :key="String(option.value ?? '')" :value="option.value ?? ''">
        {{ option.label }}
      </option>
    </select>
  `
}

describe('admin RedeemView', () => {
  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''

    listRedeemCodes.mockReset()
    batchUpdateRedeemCodes.mockReset()
    getAllGroups.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    showInfo.mockReset()
    generate.mockReset().mockResolvedValue([])
    generateCustomBalance.mockReset().mockResolvedValue([])
    deleteCode.mockReset()
    getUsages.mockReset()
    batchDelete.mockReset().mockResolvedValue({ deleted: 1 })

    listRedeemCodes.mockResolvedValue({
      items: [
        {
          id: 1,
          code: 'CODE-1',
          type: 'balance',
          value: 10,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        },
        {
          id: 2,
          code: 'CODE-2',
          type: 'balance',
          value: 20,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        }
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    batchUpdateRedeemCodes.mockResolvedValue({ updated: 1, message: 'ok' })
    getAllGroups.mockResolvedValue([])
  })

  async function mountView() {
    const wrapper = mount(RedeemView, {
      attachTo: document.body,
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: true,
          ConfirmDialog: {
            props: ['show'],
            template: '<button v-if="show" class="confirm" @click="$emit(\'confirm\')" />'
          },
          Select: SelectStub,
          GroupBadge: true,
          GroupOptionItem: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    return wrapper
  }

  async function openCustomForm() {
    const wrapper = await mountView()
    await wrapper.findAll('button').find(b => b.text() === 'admin.redeem.generateCodes')!.trigger('click')
    await wrapper.get('input[value="custom"]').setValue()
    return wrapper
  }

  it('previews the maximum balance and creates a single shared code with its own expiry', async () => {
    const wrapper = await openCustomForm()
    expect(wrapper.get('input[name=max_uses]').element).toHaveProperty('value', '1')
    await wrapper.get('input[name=code]').setValue(' 新年快乐 ')
    await wrapper.get('input[name=value]').setValue('8.88')
    await wrapper.get('input[name=max_uses]').setValue('10')
    await wrapper.findAll('form button').find(b => b.text() === '7 days')!.trigger('click')
    expect(wrapper.text()).toContain('88.80')
    await wrapper.get('form').trigger('submit')
    expect(generateCustomBalance).toHaveBeenCalledWith('新年快乐', 8.88, 10, 7)
    expect(generate).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('rejects malformed custom codes, invalid limits and non-positive values', async () => {
    const wrapper = await openCustomForm()
    for (const code of [' ', 'A B', 'pAy-test', 'A!', '𠀀'.repeat(33)]) {
      await wrapper.get('input[name=code]').setValue(code)
      await wrapper.get('form').trigger('submit')
    }
    await wrapper.get('input[name=code]').setValue('𠀀'.repeat(32))
    for (const count of ['0', '1.1', '100001']) {
      await wrapper.get('input[name=max_uses]').setValue(count)
      await wrapper.get('form').trigger('submit')
    }
    await wrapper.get('input[name=max_uses]').setValue('100000')
    await wrapper.get('input[name=value]').setValue('0')
    await wrapper.get('form').trigger('submit')
    expect(generateCustomBalance).not.toHaveBeenCalled()
    expect(generate).not.toHaveBeenCalled()
    await wrapper.get('input[name=value]').setValue('1')
    await wrapper.get('form').trigger('submit')
    expect(generateCustomBalance).toHaveBeenCalledWith('𠀀'.repeat(32), 1, 100000, undefined)
    wrapper.unmount()
  })

  it.each(['REDEEM_CODE_CONFLICT', 'REDEEM_CODE_INVALID_CUSTOM'])(
    'keeps the form on %s and omits custom options for other types', async reason => {
      generateCustomBalance.mockRejectedValueOnce({ reason, message: 'Internal details' })
      const wrapper = await openCustomForm()
      await wrapper.get('input[name=code]').setValue('New-年_1')
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(showError).toHaveBeenCalledWith(`admin.redeem.errors.${reason}`)
      await wrapper.get('form select').setValue('concurrency')
      expect(wrapper.find('input[name=code]').exists()).toBe(false)
      await wrapper.get('form').trigger('submit')
      expect(generate).toHaveBeenCalledWith(1, 'concurrency', 10, undefined, undefined, undefined)
      wrapper.unmount()
    }
  )

  it('shows the effective status and keeps claims visible after a code stops accepting users', async () => {
    const shared = { type: 'balance', value: 8.88, max_uses: 10 }
    listRedeemCodes.mockResolvedValue({
      items: [
        { ...shared, id: 1, code: 'Full', status: 'used', used_count: 10 },
        { ...shared, id: 2, code: 'Expired', status: 'expired', used_count: 7 },
        { ...shared, id: 3, code: 'Disabled', status: 'disabled', used_count: 1 }
      ],
      total: 3, pages: 1
    })
    const wrapper = await mountView()
    const rows = wrapper.findAll('tbody tr')
    for (const [i, status] of ['exhausted', 'expired', 'disabled'].entries()) {
      expect(rows[i].text()).toContain(`admin.redeem.status.${status}`)
      expect(rows[i].text()).toContain('admin.redeem.viewUsages')
      expect(rows[i].text()).not.toContain('common.delete')
    }
    wrapper.unmount()
  })

  it('refreshes a stale row and explains why deletion lost a race with a claim', async () => {
    const row = { id: 2, code: 'Holiday', type: 'balance', status: 'unused', value: 8.88, max_uses: 10 }
    listRedeemCodes.mockResolvedValueOnce({ items: [row], total: 1, pages: 1 })
      .mockResolvedValue({ items: [{ ...row, used_count: 1 }], total: 1, pages: 1 })
    deleteCode.mockRejectedValue({ reason: 'REDEEM_CODE_HAS_CLAIMS', message: 'Internal details' })
    const wrapper = await mountView()
    await wrapper.findAll('tbody button').find(b => b.text() === 'common.delete')!.trigger('click')
    await wrapper.get('button.confirm').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('admin.redeem.errors.REDEEM_CODE_HAS_CLAIMS')
    expect(wrapper.get('tbody').text()).toContain('1 / 10')
    expect(wrapper.get('tbody').text()).not.toContain('common.delete')
    wrapper.unmount()
  })

  it('shows progress and paged claims while protecting used codes from deletion', async () => {
    const shared = { id: 3, code: '新年快乐', type: 'balance', status: 'unused', value: 8.88, max_uses: 50, used_count: 21 }
    listRedeemCodes.mockResolvedValue({
      items: [shared, { ...shared, id: 4, code: 'Gift', max_uses: 1, used_count: 0 }],
      total: 2, pages: 1
    })
    getUsages.mockResolvedValue({ items: [
      { id: 1, user_id: 5, user_email: 'test@example.org', value: 8.88, used_at: '2026-03-08T00:00:00Z' }
    ], total: 21, page: 1, page_size: 20, pages: 2 })
    const wrapper = await mountView()
    const [claimed, unused] = wrapper.findAll('tbody tr')
    expect(claimed.text()).toContain('21 / 50')
    expect(claimed.text()).toContain('admin.redeem.status.available')
    expect(claimed.text()).not.toContain('common.delete')
    expect(unused.text()).toContain('common.delete')
    expect(unused.text()).toContain('0 / 1')
    await claimed.get('[data-test="view-usages"]').trigger('click')
    await flushPromises()
    expect(getUsages).toHaveBeenCalledWith(3, 1, 20)
    expect(wrapper.text()).toContain('test@example.org')
    wrapper.get('[role=dialog]').getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
    await flushPromises()
    expect(getUsages).toHaveBeenCalledWith(3, 2, 20)
    await wrapper.get('[role=dialog] button').trigger('click')
    await wrapper.findAll('select')[1].setValue('unused')
    await wrapper.get('button.btn-danger').trigger('click')
    await wrapper.get('button.confirm').trigger('click')
    await flushPromises()
    expect(batchDelete).toHaveBeenCalledWith([4])
    wrapper.unmount()
  })

  it('submits only checked fields for selected redeem codes', async () => {
    const wrapper = await mountView()
    await wrapper.findAll('[data-test="select-code"]')[0].setValue(true)
    await wrapper.get('[data-test="batch-update-open"]').trigger('click')
    await flushPromises()

    await wrapper.get('[data-test="batch-field-status"]').setValue(true)
    await wrapper.get('[data-test="batch-status-select"]').setValue('disabled')
    await wrapper.get('[data-test="batch-field-notes"]').setValue(true)
    await wrapper.get('[data-test="batch-notes-input"]').setValue('maintenance')
    await wrapper.get('[data-test="batch-update-form"]').trigger('submit')
    await flushPromises()

    expect(batchUpdateRedeemCodes).toHaveBeenCalledWith([1], {
      status: 'disabled',
      notes: 'maintenance'
    })
    expect(showSuccess).toHaveBeenCalledWith('admin.redeem.batchUpdateSuccess')
    wrapper.unmount()
  })
})
