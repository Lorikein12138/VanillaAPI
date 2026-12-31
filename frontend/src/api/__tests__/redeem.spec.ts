import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getHistory } from '../redeem'
import { redeemAPI as adminRedeem } from '../admin/redeem'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post } }))

describe('admin balance codes', () => {
  it('sends a single custom code with an independent usage limit and expiry', async () => {
    post.mockResolvedValue({ data: [] })
    await adminRedeem.generateCustomBalance('新年快乐', 8.88, 10, 7)
    expect(post).toHaveBeenCalledWith('/admin/redeem-codes/generate', {
      type: 'balance', count: 1, code: '新年快乐', value: 8.88, max_uses: 10, expires_in_days: 7
    })
    await adminRedeem.generate(4, 'balance', 12)
    expect(post).toHaveBeenLastCalledWith('/admin/redeem-codes/generate', {
      type: 'balance', count: 4, value: 12
    })
  })

  it('loads only the requested page of redemptions for a code', async () => {
    const response = { items: [], total: 0, page: 2, page_size: 50, pages: 0 }
    get.mockResolvedValue({ data: response })
    expect(await adminRedeem.getUsages(22, 2, 50)).toEqual(response)
    expect(get).toHaveBeenCalledWith('/admin/redeem-codes/22/usages', {
      params: { page: 2, page_size: 50 }
    })
  })
})

describe('redemption history pagination', () => {
  beforeEach(() => vi.clearAllMocks())

  it.each([[undefined, undefined, 1, 20], [3, 50, 3, 50], [2, 100, 2, 100]])(
    'sends page %s and size %s to the server', async (page, size, expectedPage, expectedSize) => {
      const response = { items: [], total: 105, page: expectedPage, page_size: expectedSize, pages: 6 }
      get.mockResolvedValue({ data: response })
      expect(await getHistory(page, size)).toEqual(response)
      expect(get).toHaveBeenCalledWith('/redeem/history', {
        params: { page: expectedPage, page_size: expectedSize }
      })
    }
  )
})
