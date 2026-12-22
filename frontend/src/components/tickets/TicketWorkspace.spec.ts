import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import TicketWorkspace from './TicketWorkspace.vue'
import zhTickets from '@/i18n/locales/zh/tickets'
import enTickets from '@/i18n/locales/en/tickets'
import { ticketApiKey, type TicketApi, type TicketDetail } from '@/api/tickets'

describe('ticket reply editor', () => {
  it('retains separate drafts for public reply and internal note', async () => {
    const category = {id: 1, name:'API', description:'', enabled:true, sort_order:1, default_priority:'normal', default_assignee_id:null} as const
    const detail: TicketDetail = {id: 1, number:'TK-1', subject:'Demo', category, user:{id:2,name:'User'}, status:'pending', priority:'normal', created_at:'2026-12-21T00:00:00Z', updated_at:'2026-12-21T00:00:00Z', unread:false, version:1, messages:[], references:[], last_read_sequence:0}
    const api = {
      list: vi.fn().mockResolvedValue({items:[detail],total:1,counts:{}}),
      get: vi.fn().mockResolvedValue(detail), categories: vi.fn().mockResolvedValue([category]),
      assignees: vi.fn().mockResolvedValue([]), templates: vi.fn().mockResolvedValue([]),
      stats: vi.fn().mockResolvedValue({}), reply: vi.fn().mockResolvedValue(detail)
    } as unknown as TicketApi
    const i18n = createI18n({legacy:false,locale:'en',missingWarn:false,fallbackWarn:false,messages:{en:{}}})
    const wrapper = mount(TicketWorkspace,{props:{admin:true,currentUserId:1},global:{plugins:[i18n],provide:{[ticketApiKey as symbol]:()=>api},stubs:{BaseDialog:true,Pagination:true,Select:true,Icon:true}}})
    await flushPromises()
    await wrapper.findAll('button').find(button=>button.text()==='Demo')!.trigger('click')
    await flushPromises()
    const publicMode=wrapper.findAll('button').find(button=>button.text()==='tickets.publicReply')!
    const internalMode=wrapper.findAll('button').find(button=>button.text()==='tickets.internalNote')!
    const editor=wrapper.get('textarea[aria-label="tickets.publicReply"]')
    await editor.setValue('Public response')
    await internalMode.trigger('click')
    await wrapper.get('textarea[aria-label="tickets.internalNote"]').setValue('Private draft')
    await publicMode.trigger('click')
    expect((wrapper.get('textarea[aria-label="tickets.publicReply"]').element as HTMLTextAreaElement).value).toBe('Public response')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.reply).toHaveBeenCalledWith(1, expect.objectContaining({body:'Public response',visibility:'public'}))
    await internalMode.trigger('click')
    expect((wrapper.get('textarea[aria-label="tickets.internalNote"]').element as HTMLTextAreaElement).value).toBe('Private draft')
    wrapper.unmount()
  })
})

describe('ticket reference shortcut', () => {
  it('shows a visible warning when the original reference is unavailable', async () => {
    const api = {
      list: vi.fn().mockResolvedValue({items:[],total:0,counts:{}}),
      categories: vi.fn().mockResolvedValue([]),
      references: vi.fn().mockResolvedValue([{type:'order',id:'12',label:'another order'}]),
    } as unknown as TicketApi
    const i18n = createI18n({legacy:false,locale:'en',missingWarn:false,fallbackWarn:false,messages:{en:{}}})
    const wrapper = mount(TicketWorkspace,{props:{initialReference:{type:'order',id:'1'}},global:{plugins:[i18n],provide:{[ticketApiKey as symbol]:()=>api},stubs:{Pagination:true,Select:true,Icon:true,BaseDialog:{template:'<div><slot /></div>'}}}})
    await flushPromises()
    expect(api.references).toHaveBeenCalledWith('order','1',undefined)
    expect(wrapper.get('[role="alert"]').text()).toContain('tickets.referenceUnavailable')
    wrapper.unmount()
  })
})

describe('ticket detail refresh and new messages', () => {
  const category = { id: 1, name: 'API', description: '', enabled: true, sort_order: 1, default_priority: 'normal', default_assignee_id: null } as const
  const created = '2026-12-21T00:00:00Z'
  const firstMessage = { id: 1, sequence: 1, author: { id: 2, name: 'Requester' }, author_role: 'user', authored_by_viewer: true, body: 'Initial message', visibility: 'public', created_at: created, attachments: [] } as const
  const replyMessage = (id: number, body: string) => ({ id, sequence: id, author: { id: 1, name: 'Support' }, author_role: 'admin' as const, authored_by_viewer: false, body, visibility: 'public' as const, created_at: created, attachments: [] })
  function mountDetail(admin = false) {
    const detail: TicketDetail = {
      id: 1, number: 'TK-1', subject: 'Refresh fixture', category, user: { id: 2, name: 'Requester' },
      status: 'pending', ...(admin ? { priority: 'normal' as const } : {}), created_at: created, updated_at: created,
      unread: false, version: 1, messages: [{ ...firstMessage, authored_by_viewer: !admin, attachments: [] }], references: [], last_read_sequence: 1
    }
    const api = {
      list: vi.fn().mockResolvedValue({ items: [detail], total: 1, counts: {} }),
      get: vi.fn().mockResolvedValue(detail), markRead: vi.fn().mockResolvedValue(undefined),
      categories: vi.fn().mockResolvedValue([category]), assignees: vi.fn().mockResolvedValue([]),
      templates: vi.fn().mockResolvedValue([]), stats: vi.fn().mockResolvedValue({})
    } as unknown as TicketApi
    const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })
    const wrapper = mount(TicketWorkspace, {
      props: { admin, initialId: 1, currentUserId: 1 },
      global: {
        plugins: [i18n], provide: { [ticketApiKey as symbol]: () => api },
        stubs: {
          BaseDialog: true, Pagination: true, Icon: true,
          Select: { props: ['modelValue', 'options'], emits: ['update:modelValue'], template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option value="normal">Normal</option><option value="urgent">Urgent</option></select>' }
        }
      }
    })
    return { detail, api, wrapper }
  }

  it('refreshes user details without administrator fields and preserves a pending reply draft', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const { api, detail, wrapper } = mountDetail()
    try {
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(1)
      vi.mocked(api.get).mockResolvedValueOnce({ ...detail, version: 2, unread: true, messages: [...detail.messages, replyMessage(2, 'Latest support reply')] })
      await vi.advanceTimersByTimeAsync(30_000)
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(2)
      expect(wrapper.text()).toContain('Latest support reply')

      const editor = wrapper.get('textarea[aria-label="tickets.publicReply"]')
      await editor.setValue('My unfinished reply')
      await vi.advanceTimersByTimeAsync(30_000)
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(2)
      expect((editor.element as HTMLTextAreaElement).value).toBe('My unfinished reply')

      await editor.setValue('')
      await vi.advanceTimersByTimeAsync(30_000)
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(3)
    } finally {
      wrapper.unmount()
      visibility.mockRestore()
      vi.useRealTimers()
    }
  })

  it('marks only newly seen messages and clears the marker after the next acknowledged snapshot', async () => {
    const { api, detail, wrapper } = mountDetail()
    const readChanged = vi.fn()
    window.addEventListener('ticket-read-changed', readChanged)
    try {
      await flushPromises()
      const ownMessage = { ...firstMessage, id: 2, sequence: 2, body: 'My own reply', attachments: [] }
      const ownMessages = [...detail.messages, ownMessage]
      vi.mocked(api.get).mockResolvedValueOnce({ ...detail, unread: false, messages: ownMessages })
      await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
      await flushPromises()
      expect(api.markRead).toHaveBeenCalledWith(1, 2)
      expect(readChanged).toHaveBeenCalledTimes(1)
      expect(wrapper.findAll('article')[1].text()).not.toContain('tickets.newMessage')

      const messages = [
        ...ownMessages,
        replyMessage(3, 'New public reply'),
        { ...ownMessage, id: 4, sequence: 4, body: 'My next reply' }
      ]
      vi.mocked(api.get).mockResolvedValueOnce({ ...detail, last_read_sequence: 2, unread: true, messages })
      await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
      await flushPromises()
      expect(api.markRead).toHaveBeenCalledWith(1, 4)
      expect(readChanged).toHaveBeenCalledTimes(2)
      let articles = wrapper.findAll('article')
      expect(articles[0].text()).not.toContain('tickets.newMessage')
      expect(articles[1].text()).not.toContain('tickets.newMessage')
      expect(articles[2].text()).toContain('tickets.newMessage')
      expect(articles[3].text()).not.toContain('tickets.newMessage')

      vi.mocked(api.get).mockResolvedValueOnce({ ...detail, last_read_sequence: 4, unread: false, messages })
      await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
      await flushPromises()
      articles = wrapper.findAll('article')
      expect(articles[2].text()).not.toContain('tickets.newMessage')
      expect(api.markRead).toHaveBeenCalledTimes(2)
      expect(readChanged).toHaveBeenCalledTimes(2)
    } finally {
      window.removeEventListener('ticket-read-changed', readChanged)
      wrapper.unmount()
    }
  })

  it('shows new message badges on public system events', async () => {
    const { api, detail, wrapper } = mountDetail()
    await flushPromises()
    const system = { ...replyMessage(2, 'pending → in_progress'), author_role: 'system' as const }
    const own = { ...system, id: 3, sequence: 3, authored_by_viewer: true }
    vi.mocked(api.get).mockResolvedValueOnce({ ...detail, unread: true, messages: [...detail.messages, system, own] })
    await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
    await flushPromises()
    const capsules = wrapper.findAll('[data-testid="ticket-system-event"]')
    expect(capsules[0].text()).toContain('tickets.newMessage')
    expect(capsules[1].text()).not.toContain('tickets.newMessage')
    expect(api.markRead).toHaveBeenCalledWith(1, 3)
    wrapper.unmount()
  })

  it('does not refresh over an administrator’s unsaved property change', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const { api, wrapper } = mountDetail(true)
    try {
      await flushPromises()
      const priority = wrapper.get('#ticket-priority')
      await priority.setValue('urgent')
      await vi.advanceTimersByTimeAsync(30_000)
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(1)
      expect((priority.element as HTMLSelectElement).value).toBe('urgent')

      await priority.setValue('normal')
      await vi.advanceTimersByTimeAsync(30_000)
      await flushPromises()
      expect(api.get).toHaveBeenCalledTimes(2)
    } finally {
      wrapper.unmount()
      visibility.mockRestore()
      vi.useRealTimers()
    }
  })
})

describe('ticket closure statistics', () => {
  it.each([345600, null])('shows initial resolution separately from final closure (%s)', async finalClose => {
    const api = {
      list: vi.fn().mockResolvedValue({ items: [], total: 0, counts: {} }),
      categories: vi.fn().mockResolvedValue([]), assignees: vi.fn().mockResolvedValue([]),
      templates: vi.fn().mockResolvedValue([]),
      stats: vi.fn().mockResolvedValue({ total: 3, first_response_seconds: 3600, resolution_seconds: 86400, final_close_seconds: finalClose, reopen_rate: 0.5 })
    } as unknown as TicketApi
    const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })
    const wrapper = mount(TicketWorkspace, { props: { admin: true }, global: { plugins: [i18n], provide: { [ticketApiKey as symbol]: () => api }, stubs: { BaseDialog: true, Pagination: true, Select: true, Icon: true } } })
    try {
      await flushPromises()
      const metric = (label: string) => wrapper.findAll('p').find(p => p.text() === label)?.element.parentElement?.textContent
      expect(metric('tickets.resolution')).toContain('1.0 tickets.day')
      expect(metric('tickets.finalClose')).toContain(finalClose == null ? '—' : '4.0 tickets.day')
    } finally {
      wrapper.unmount()
    }
  })
})

describe('localized ticket history and editing', () => {
  it.each([
    ['zh', zhTickets, '待处理 → 处理中', '已解决 → 已关闭 · 已完成', '已解决 → 待处理', '未分配', '标题已修改', '已编辑'],
    ['en', enTickets, 'Pending → In progress', 'Resolved → Closed · 已完成', 'Resolved → Pending', 'Unassigned', 'Subject changed', 'Edited']
  ] as const)('renders safe history with the %s locale', async (locale, tickets, changed, closed, reopened, unassigned, subjectChanged, edited) => {
    const timestamp = '2026-12-21T00:00:00Z'
    const category = { id: 1, name: 'API', description: '', enabled: true, sort_order: 1, default_priority: 'normal', default_assignee_id: null } as const
    const systemMessage = (id: number, body: string) => ({
      id, sequence: id, author: { id: 0, name: 'System' }, author_role: 'system' as const,
      authored_by_viewer: false, visibility: 'public' as const, body, created_at: timestamp, attachments: []
    })
    const detail: TicketDetail = {
      id: 1, number: 'TK-1', subject: 'Updated title', category, user: { id: 2, name: 'User' }, status: 'closed', priority: 'urgent',
      created_at: timestamp, updated_at: timestamp, unread: false, version: 5, last_read_sequence: 5, references: [],
      messages: [
        { ...systemMessage(1, 'My content'), author_role: 'user', edited_at: timestamp, authored_by_viewer: true },
        systemMessage(2, 'pending → in_progress'),
        systemMessage(3, 'resolved → closed: 已完成'),
        systemMessage(4, 'resolved → pending (message #45)'),
        systemMessage(5, 'subject_changed:{"from":"Original <b>title</b>","to":"Updated title"}')
      ],
      events: [
        { id: 1, type: 'assigned', label: '{"from":{"kind":"unassigned"},"to":{"kind":"person","name":"Admin"}}', created_at: timestamp },
        { id: 2, type: 'priority_changed', label: 'normal → urgent', created_at: timestamp },
        { id: 3, type: 'created', label: 'Ticket created', created_at: timestamp }
      ]
    }
    const api = {
      list: vi.fn().mockResolvedValue({ items: [detail], total: 1, counts: {} }),
      get: vi.fn().mockResolvedValue(detail), categories: vi.fn().mockResolvedValue([category]),
      assignees: vi.fn().mockResolvedValue([]), templates: vi.fn().mockResolvedValue([]), stats: vi.fn().mockResolvedValue({})
    } as unknown as TicketApi
    const i18n = createI18n({ legacy: false, locale, messages: { [locale]: { tickets } }, missingWarn: false, fallbackWarn: false })
    const global = { plugins: [i18n], provide: { [ticketApiKey as symbol]: () => api }, stubs: { BaseDialog: true, Pagination: true, Select: true, Icon: true } }
    const user = mount(TicketWorkspace, { props: { initialId: 1 }, global })
    await flushPromises()
    const system = user.findAll('[data-testid="ticket-system-event"]')
    expect(system).toHaveLength(4)
    expect(system[0].text()).toContain(changed)
    expect(system[1].text()).toContain(closed)
    expect(system[2].text()).toContain(reopened)
    expect(system[2].text()).not.toContain('#45')
    expect(system[3].text()).toContain(subjectChanged)
    expect(system[3].text()).toContain('Original <b>title</b>')
    expect(system[3].find('b').exists()).toBe(false)
    expect(user.text()).toContain(edited)
    expect(user.text()).toContain(tickets.priorities.urgent)
    expect(user.findAll('button').filter(button => button.text() === tickets.editMessage)).toHaveLength(1)
    expect(user.findAll('button').some(button => button.text() === tickets.editSubject)).toBe(true)
    expect(user.findAll('button').some(button => button.text() === tickets.reopen)).toBe(true)
    expect(user.find('#ticket-priority').exists()).toBe(false)
    user.unmount()

    const admin = mount(TicketWorkspace, { props: { initialId: 1, admin: true }, global })
    await flushPromises()
    expect(admin.text()).toContain(unassigned + ' → Admin')
    expect(admin.text()).toContain(tickets.priorities.normal + ' → ' + tickets.priorities.urgent)
    expect(admin.text()).not.toContain('normal → urgent')
    expect(admin.findAll('button').some(button => button.text() === tickets.editMessage)).toBe(false)
    admin.unmount()
  })
})
