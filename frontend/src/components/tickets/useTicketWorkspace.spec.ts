import { describe, expect, it, vi } from 'vitest'
import { useTicketWorkspace } from './useTicketWorkspace'
import type { TicketApi, TicketDetail } from '@/api/tickets'

const detail = { id: 1, number: 'T-1', subject: 'Demo', status: 'pending', version: 1, messages: [] } as unknown as TicketDetail
function setup(admin = false) {
  const api = {
    list: vi.fn().mockResolvedValue({ items: [detail], total: 1, counts: {} }),
    get: vi.fn().mockResolvedValue(detail),
    markRead: vi.fn().mockResolvedValue(undefined),
    create: vi.fn().mockResolvedValue(detail),
    reply: vi.fn().mockResolvedValue(detail),
    update: vi.fn().mockResolvedValue(detail),
  } as unknown as TicketApi
  return { api, state: useTicketWorkspace(api, admin) }
}
describe('ticket workspace', () => {
  it('fetches filtered lists and opens details', async () => {
    const { api, state } = setup(true)
    state.filters.queue = 'unassigned'
    await state.loadList()
    expect(api.list).toHaveBeenCalledWith(expect.objectContaining({queue: 'unassigned'}))
    expect(state.items.value).toEqual([detail])
    await state.open(1)
    expect(state.detail.value).toEqual(detail)
  })
  it('creates a request ID on ordinary HTTP without randomUUID', async () => {
    const originalCrypto = globalThis.crypto
    vi.stubGlobal('crypto', {getRandomValues: originalCrypto.getRandomValues.bind(originalCrypto)})
    try {
      const { api, state } = setup()
      expect(await state.create({ category_id: 2, subject: 'Problem', body: 'Help' })).toBe(true)
      const id = vi.mocked(api.create).mock.calls[0][0].request_id
      expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
      expect(await state.reply('response', [], 'public')).toBe(true)
      expect(vi.mocked(api.reply).mock.calls[0][1].request_id).not.toBe(id)
    } finally {
      vi.unstubAllGlobals()
    }
  })
  it('creates a ticket and selects its details', async () => {
    const { api, state } = setup()
    const draft = { category_id: 2, subject: 'Problem', body: 'Help' }
    await state.create(draft)
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining(draft))
    expect(state.detail.value?.id).toBe(1)
  })
  it('allows admin internal notes and blocks them for users', async () => {
    const user = setup()
    await user.state.open(1)
    expect(await user.state.reply('private note', [], 'internal')).toBe(false)
    expect(user.api.reply).not.toHaveBeenCalled()
    const admin = setup(true)
    await admin.state.open(1)
    expect(await admin.state.reply('private note', [], 'internal')).toBe(true)
    expect(admin.api.reply).toHaveBeenCalledWith(1, expect.objectContaining({ body: 'private note', visibility: 'internal', version: 1 }))
  })
  it('advances the client read cursor only after the visible sequence is acknowledged', async () => {
    const { api, state } = setup()
    const message = { id: 5, sequence: 5, author: { id: 2, name: 'Support' }, author_role: 'admin' as const, authored_by_viewer: false, visibility: 'public' as const, body: 'Reply', created_at: '2026-12-21T00:00:00Z', attachments: [] }
    const unread = { ...detail, unread: true, last_read_sequence: 3, messages: [message] }
    vi.mocked(api.get).mockResolvedValueOnce({ ...unread })
    vi.mocked(api.markRead).mockRejectedValueOnce(new Error('Failed to acknowledge'))
    await state.open(1)
    expect(state.detail.value?.last_read_sequence).toBe(3)
    expect(state.detail.value?.unread).toBe(true)
    expect(state.newMessageAfterSequence.value).toBe(3)

    vi.mocked(api.get).mockResolvedValueOnce({ ...unread })
    await state.open(1)
    expect(state.detail.value?.last_read_sequence).toBe(5)
    expect(state.detail.value?.unread).toBe(false)
    expect(state.newMessageAfterSequence.value).toBe(3)
    expect(api.markRead).toHaveBeenCalledWith(1, 5)
    state.closeDetail()
    expect(state.newMessageAfterSequence.value).toBeNull()
  })
  it('returns failure and preserves selected details for retry', async () => {
    const { api, state } = setup()
    await state.open(1)
    vi.mocked(api.reply).mockRejectedValueOnce(new Error('network'))
    expect(await state.reply('retry me', [], 'public')).toBe(false)
    expect(state.error.value).toBe('network')
    expect(state.detail.value?.id).toBe(1)
    expect(await state.reply('retry me', [], 'public')).toBe(true)
    expect(vi.mocked(api.reply).mock.calls[0][1].request_id).toBe(vi.mocked(api.reply).mock.calls[1][1].request_id)
  })
  it('blocks mutation during detail refresh and blocks a refresh during mutation', async () => {
    const { api, state } = setup(true)
    await state.open(1)
    let finishRead!: (value: TicketDetail) => void
    vi.mocked(api.get).mockImplementationOnce(() => new Promise(resolve => { finishRead = resolve }))
    const pendingRead = state.open(1)
    expect(await state.update({status: 'resolved'})).toBe(false)
    expect(api.update).not.toHaveBeenCalled()
    finishRead({...detail, version: 2})
    await pendingRead
    let finishWrite!: (value: TicketDetail) => void
    vi.mocked(api.update).mockImplementationOnce(() => new Promise(resolve => { finishWrite = resolve }))
    const pendingWrite = state.update({status: 'resolved'})
    await state.open(1)
    expect(api.get).toHaveBeenCalledTimes(2)
    finishWrite({...detail, status: 'resolved', version: 3})
    await pendingWrite
    expect(state.detail.value?.version).toBe(3)
  })
  it('blocks mutations during older-message pagination', async () => {
    const { api, state } = setup(true)
    vi.mocked(api.get).mockResolvedValueOnce({...detail, has_older_messages:true})
    await state.open(1)
    let finishRead!: (value: TicketDetail) => void
    vi.mocked(api.get).mockImplementationOnce(() => new Promise(resolve => { finishRead = resolve }))
    const older = state.loadOlder()
    expect(await state.reply('message', [], 'public')).toBe(false)
    expect(api.reply).not.toHaveBeenCalled()
    finishRead(detail)
    await older
    expect(await state.reply('message', [], 'public')).toBe(true)
  })
  it('reuses the logical reply request ID across refresh after an uncertain write', async () => {
    const { api, state } = setup()
    await state.open(1)
    vi.mocked(api.reply).mockRejectedValueOnce(new Error('lost response'))
    expect(await state.reply('same reply', [], 'public')).toBe(false)
    vi.mocked(api.get).mockResolvedValueOnce({...detail, version:2})
    await state.open(1)
    expect(await state.reply('same reply', [], 'public')).toBe(true)
    const calls = vi.mocked(api.reply).mock.calls
    expect(calls[0][1].request_id).toBe(calls[1][1].request_id)
    expect(calls[1][1].version).toBe(2)
  })
  it('rejects user-admin property changes even when closing the ticket', async () => {
    const { api, state } = setup()
    await state.open(1)
    expect(await state.update({status:'closed',priority:'urgent'})).toBe(false)
    expect(await state.update({status:'closed',assignee_id:null})).toBe(false)
    expect(await state.update({status:'closed',category_id:2})).toBe(false)
    expect(api.update).not.toHaveBeenCalled()
    expect(await state.update({status:'closed',reason:'Done'})).toBe(true)
  })
  it('blocks user create and reply when disabled', async () => {
    const { api, state } = setup()
    await state.open(1)
    state.enabled.value = false
    expect(await state.create({category_id: 2, subject: 'Hello', body: 'Body'})).toBe(false)
    expect(await state.reply('message', [], 'public')).toBe(false)
    expect(api.create).not.toHaveBeenCalled()
    expect(api.reply).not.toHaveBeenCalled()
  })
})
