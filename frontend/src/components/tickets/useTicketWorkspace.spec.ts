import { describe, expect, it, vi } from 'vitest'
import { useTicketWorkspace } from './useTicketWorkspace'
import type { TicketApi, TicketDetail, TicketMessage } from '@/api/tickets'

const detail = { id: 1, number: 'T-1', subject: 'Demo', status: 'pending', version: 1, messages: [] } as unknown as TicketDetail
function setup(admin = false) {
  const api = {
    list: vi.fn().mockResolvedValue({ items: [detail], total: 1, counts: {} }),
    get: vi.fn().mockResolvedValue(detail),
    markRead: vi.fn().mockResolvedValue(undefined),
    create: vi.fn().mockResolvedValue(detail),
    reply: vi.fn().mockResolvedValue(detail),
    update: vi.fn().mockResolvedValue(detail),
    editSubject: vi.fn().mockResolvedValue(detail),
    editMessage: vi.fn().mockResolvedValue(detail),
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
  it('reopens a closed ticket for its owner', async () => {
    const { api, state } = setup()
    vi.mocked(api.get).mockResolvedValueOnce({ ...detail, status: 'closed' })
    await state.open(detail.id)
    expect(await state.update({ status: 'pending', reason: 'Still failing' })).toBe(true)
    expect(api.update).toHaveBeenCalledWith(detail.id, expect.objectContaining({ status: 'pending', reason: 'Still failing' }))
  })

  it('retains already loaded older messages and the edited server snapshot', async () => {
    const { api, state } = setup()
    const message = (sequence: number): TicketMessage => ({
      id: sequence, sequence, author: { id: 1, name: 'Owner' }, author_role: 'user', visibility: 'public',
      authored_by_viewer: true, body: 'Original ' + sequence, created_at: '2026-12-21T00:00:00Z', attachments: []
    })
    const older = [message(1), message(2)]
    const current = [message(3), message(4)]
    const snapshot = { ...detail, messages: current, has_older_messages: true, unread: false, last_read_sequence: 4 }
    vi.mocked(api.get).mockResolvedValueOnce(snapshot)
    await state.open(1)
    vi.mocked(api.get).mockResolvedValueOnce({ ...snapshot, messages: older, has_older_messages: false })
    await state.loadOlder()
    const updated = { ...older[0], body: 'Updated', edited_at: '2026-12-22T00:00:00Z' }
    const edited = { ...snapshot, messages: current, has_older_messages: true, version: 2 }
    vi.mocked(api.editMessage).mockResolvedValueOnce(edited)
    vi.mocked(api.get).mockResolvedValueOnce({ ...edited, messages: [updated, older[1]], has_older_messages: false })
    expect(await state.editMessage(1, 'Updated')).toBe(true)
    expect(state.detail.value?.messages).toEqual([updated, older[1], ...current])
    expect(state.detail.value?.has_older_messages).toBe(false)
    expect(state.detail.value?.version).toBe(2)
    expect(state.detail.value?.unread).toBe(false)
    expect(state.detail.value?.last_read_sequence).toBe(4)

    // A manual or scheduled refresh of the same open ticket must preserve the expanded range.
    const refresh = { ...edited, messages: current, has_older_messages: true, version: 3 }
    vi.mocked(api.get).mockResolvedValueOnce(refresh)
    vi.mocked(api.get).mockResolvedValueOnce({ ...refresh, messages: [updated, older[1]], has_older_messages: false })
    await state.open(1)
    expect(state.detail.value?.messages).toEqual([updated, older[1], ...current])
    expect(state.detail.value?.version).toBe(3)
    expect(state.detail.value?.has_older_messages).toBe(false)
  })

  it.each(['reopen', 'edit'] as const)('keeps successful %s writes when restoring history fails', async operation => {
    const { api, state } = setup()
    const message = (sequence: number): TicketMessage => ({
      id: sequence, sequence, author: { id: 1, name: 'Owner' }, author_role: 'user', visibility: 'public',
      authored_by_viewer: true, body: 'Original ' + sequence, created_at: '2026-12-21T00:00:00Z', attachments: []
    })
    const old = message(1)
    const current = message(2)
    const initial = { ...detail, status: 'closed' as const, messages: [current], has_older_messages: true, unread: false, last_read_sequence: 2 }
    vi.mocked(api.get).mockResolvedValueOnce(initial)
    await state.open(detail.id)
    vi.mocked(api.get).mockResolvedValueOnce({ ...initial, messages: [old], has_older_messages: false })
    await state.loadOlder()

    const saved = { ...initial, version: 2, status: operation === 'reopen' ? 'pending' as const : 'closed' as const, messages: [current], has_older_messages: true }
    const updated = operation === 'edit' ? { ...old, body: 'Updated', edited_at: '2026-12-22T00:00:00Z' } : old
    vi.mocked(api.update).mockResolvedValueOnce(saved)
    vi.mocked(api.editMessage).mockResolvedValueOnce(saved)
    vi.mocked(api.get).mockRejectedValueOnce(new Error('history read failed'))
    const ok = operation === 'reopen'
      ? await state.update({ status: 'pending', reason: 'Still failing' })
      : await state.editMessage(old.id, 'Updated')
    expect(ok).toBe(true)
    expect(state.error.value).toBe('history read failed')
    expect(state.detail.value?.version).toBe(2)
    expect(state.detail.value?.status).toBe(saved.status)
    expect(state.detail.value?.has_older_messages).toBe(true)
    expect(state.detail.value?.messages).toEqual([current])

    // The user can retry reading older messages without repeating the write.
    vi.mocked(api.get).mockResolvedValueOnce({ ...saved, messages: [updated], has_older_messages: false })
    await state.loadOlder()
    expect(state.error.value).toBe('')
    expect(state.detail.value?.messages).toEqual([updated, current])
    expect(state.detail.value?.version).toBe(2)
    expect(state.detail.value?.has_older_messages).toBe(false)

    const next = { ...saved, version: 3, status: 'closed' as const, messages: [updated, current], has_older_messages: false }
    if (operation === 'reopen') {
      vi.mocked(api.update).mockResolvedValueOnce(next)
      expect(await state.update({ status: 'closed', reason: 'Solved' })).toBe(true)
      expect(vi.mocked(api.update).mock.calls.map(([, input]) => input.version)).toEqual([1, 2])
    } else {
      vi.mocked(api.editMessage).mockResolvedValueOnce(next)
      expect(await state.editMessage(old.id, 'Updated')).toBe(true)
      const calls = vi.mocked(api.editMessage).mock.calls
      expect(calls.map(([, , input]) => input.version)).toEqual([1, 2])
      expect(calls[0][2].request_id).not.toBe(calls[1][2].request_id)
    }
    expect(state.detail.value?.version).toBe(3)
  })

  it('allows owner edits while closed and reuses the request ID on retry', async () => {
    const { api, state } = setup()
    const own = { id: 1, author_role: 'user', visibility: 'public', authored_by_viewer: true }
    const closed = { ...detail, status: 'closed', messages: [
      own, { ...own, id: 2, author_role: 'admin' }, { ...own, id: 3, authored_by_viewer: false }, { ...own, id: 4, author_role: 'system' }
    ] } as TicketDetail
    vi.mocked(api.get).mockResolvedValueOnce(closed)
    await state.open(detail.id)
    expect(await state.editMessage(2, 'edited')).toBe(false)
    expect(await state.editMessage(3, 'edited')).toBe(false)
    expect(await state.editMessage(4, 'edited')).toBe(false)
    vi.mocked(api.editMessage).mockRejectedValueOnce(new Error('uncertain response'))
    expect(await state.editMessage(1, 'edited')).toBe(false)
    vi.mocked(api.editMessage).mockResolvedValueOnce(closed)
    expect(await state.editMessage(1, 'edited')).toBe(true)
    const calls = vi.mocked(api.editMessage).mock.calls
    expect(calls[0][2].request_id).toEqual(calls[1][2].request_id)
    expect(calls[1][2]).toMatchObject({ version: 1, text: 'edited' })
    expect(await state.editSubject('New title')).toBe(true)
    expect(api.editSubject).toHaveBeenCalledWith(1, expect.objectContaining({ version: 1, text: 'New title' }))
  })
})
