import { inject, type InjectionKey } from 'vue'
import { apiClient } from './client'

export type TicketStatus = 'pending' | 'in_progress' | 'waiting_user' | 'resolved' | 'closed'
export type TicketPriority = 'low' | 'normal' | 'high' | 'urgent'
export type TicketQueue = 'all' | 'pending' | 'mine' | 'unassigned' | 'waiting_user' | 'resolved' | 'closed'
export type TicketVisibility = 'public' | 'internal'
export type TicketReferenceType = 'usage' | 'order' | 'group' | 'api_key' | 'ticket'
export const ticketStatuses: TicketStatus[] = ['pending', 'in_progress', 'waiting_user', 'resolved', 'closed']
export const ticketPriorities: TicketPriority[] = ['low', 'normal', 'high', 'urgent']
export interface TicketPerson { id: number; name: string; email?: string }
export interface TicketCategory { id: number; name: string; description: string; enabled: boolean; sort_order: number; default_priority: TicketPriority; default_assignee_id: number | null }
export interface TicketTemplate { id: number; name: string; body: string; category_id: number | null; enabled: boolean; sort_order: number }
export interface TicketReference { type: TicketReferenceType; id: string; label: string; summary?: string }
export interface TicketAttachment { id: number; filename: string; size: number; mime_type: string }
export interface TicketMessage { id: number; sequence: number; author: TicketPerson; author_role: 'user' | 'admin' | 'system'; authored_by_viewer: boolean; body: string; visibility: TicketVisibility; created_at: string; edited_at?: string; attachments: TicketAttachment[] }
export interface TicketSummary {
  id: number; number: string; subject: string; status: TicketStatus; priority?: TicketPriority;
  category: Pick<TicketCategory, 'id' | 'name'>; user: TicketPerson; assignee?: TicketPerson | null;
  created_at: string; updated_at: string; last_public_reply_at?: string; unread: boolean;
  waiting_since?: string; overdue?: boolean; version: number
}
export interface TicketDetail extends TicketSummary {
  messages: TicketMessage[]; references: TicketReference[]; last_read_sequence: number; has_older_messages?: boolean;
  events?: { id: number; type: string; label: string; created_at: string; actor?: TicketPerson }[]
}
export interface TicketFilters {
  page: number; page_size: number; search?: string; status?: TicketStatus | ''; queue?: TicketQueue;
  priority?: TicketPriority | ''; category_id?: number | null; unread?: boolean; overdue?: boolean;
  sort?: 'updated_at_desc' | 'updated_at_asc'
}
export interface TicketCounts { pending: number; unassigned: number; overdue: number; waiting_user: number; mine: number; resolved: number; closed: number; all: number }
export interface TicketStats { total: number; first_response_seconds: number | null; resolution_seconds: number | null; final_close_seconds: number | null; reopen_rate: number }
export interface TicketList { items: TicketSummary[]; total: number; counts: TicketCounts }
export interface TicketCreate { category_id: number; subject: string; body: string; priority?: TicketPriority; user_id?: number; references?: { type: TicketReferenceType; id: string }[]; files?: File[]; request_id?: string }
export interface TicketReply { body: string; visibility: TicketVisibility; version: number; files?: File[]; status?: TicketStatus; request_id?: string }
export interface TicketEdit { version: number; text: string; request_id?: string }
export interface TicketUpdate { version: number; status?: TicketStatus; priority?: TicketPriority; assignee_id?: number | null; category_id?: number; reason?: string }
export interface TicketConfig {
  enabled: boolean; auto_close_enabled: boolean; auto_close_days: number;
  first_response_hours: Record<TicketPriority, number>; max_open_tickets: number; max_tickets_per_hour: number;
  max_attachments_per_message: number; max_attachment_mib: number; max_ticket_attachment_mib: number;
  max_user_attachment_mib: number; total_attachment_warning_mib: number;
  email_events: { created: boolean; replied: boolean; resolved: boolean; closed: boolean; assigned: boolean; overdue: boolean }
}
export interface TicketApi {
  list(filters: TicketFilters): Promise<TicketList>
  get(id: number, before?: number): Promise<TicketDetail>
  create(payload: TicketCreate): Promise<TicketDetail>
  reply(id: number, payload: TicketReply): Promise<TicketDetail>
  update(id: number, payload: TicketUpdate): Promise<TicketDetail>
  editSubject(id: number, payload: TicketEdit): Promise<TicketDetail>
  editMessage(id: number, messageId: number, payload: TicketEdit): Promise<TicketDetail>
  markRead(id: number, sequence: number): Promise<void>
  categories(): Promise<TicketCategory[]>
  assignees(): Promise<TicketPerson[]>
  users(search: string): Promise<TicketPerson[]>
  references(type: TicketReferenceType, search: string, userId?: number): Promise<TicketReference[]>
  templates(): Promise<TicketTemplate[]>
  stats(days: number): Promise<TicketStats>
  unreadCount(): Promise<{ count: number }>
  download(id: number, attachmentId: number): Promise<Blob>
  getConfig(): Promise<TicketConfig>
  saveConfig(config: TicketConfig): Promise<TicketConfig>
  saveCategory(category: Omit<TicketCategory, 'id'> & { id?: number }): Promise<TicketCategory>
  saveTemplate(template: Omit<TicketTemplate, 'id'> & { id?: number }): Promise<TicketTemplate>
}

function multipart(payload: TicketCreate | TicketReply) {
  const { files, ...data } = payload
  if (!files?.length) return data
  const form = new FormData()
  form.append('payload', JSON.stringify(data))
  files.forEach(file => form.append('files', file))
  return form
}
const unwrap = <T>(response: { data: T }) => response.data
export function createTicketApi(admin: boolean): TicketApi {
  const base = admin ? '/admin/tickets' : '/tickets'
  return {
    list: filters => apiClient.get<TicketList>(base, { params: filters }).then(unwrap),
    get: (id, before) => apiClient.get<TicketDetail>(`${base}/${id}`, { params: { before } }).then(unwrap),
    create: payload => apiClient.post<TicketDetail>(base, multipart(payload), payload.files?.length ? { headers: { 'Content-Type': 'multipart/form-data' } } : undefined).then(unwrap),
    reply: (id, payload) => apiClient.post<TicketDetail>(`${base}/${id}/messages`, multipart(payload), payload.files?.length ? { headers: { 'Content-Type': 'multipart/form-data' } } : undefined).then(unwrap),
    update: (id, payload) => admin
      ? apiClient.patch<TicketDetail>(`${base}/${id}`, payload).then(unwrap)
      : apiClient.post<TicketDetail>(`${base}/${id}/${payload.status === 'closed' ? 'close' : 'reopen'}`, { version: payload.version, status: payload.status, reason: payload.reason }).then(unwrap),
    editSubject: (id, payload) => apiClient.patch<TicketDetail>(`${base}/${id}/subject`, payload).then(unwrap),
    editMessage: (id, messageId, payload) => apiClient.patch<TicketDetail>(`${base}/${id}/messages/${messageId}`, payload).then(unwrap),
    markRead: (id, sequence) => apiClient.post(`${base}/${id}/read`, { sequence }).then(() => undefined),
    categories: () => apiClient.get<TicketCategory[]>(`${base}/categories`).then(unwrap),
    assignees: () => apiClient.get<TicketPerson[]>('/admin/tickets/assignees').then(unwrap),
    users: search => apiClient.get<TicketPerson[]>('/admin/tickets/users', { params: { search } }).then(unwrap),
    references: (type, search, userId) => apiClient.get<TicketReference[]>(`${base}/references`, { params: { type, search, user_id: userId } }).then(unwrap),
    templates: () => apiClient.get<TicketTemplate[]>('/admin/tickets/templates').then(unwrap),
    stats: days => apiClient.get<TicketStats>('/admin/tickets/statistics', { params: { days } }).then(unwrap),
    unreadCount: () => apiClient.get<{ count: number }>(`${base}/unread-count`).then(unwrap),
    download: (id, attachmentId) => apiClient.get<Blob>(`${base}/${id}/attachments/${attachmentId}`, { responseType: 'blob' }).then(unwrap),
    getConfig: () => apiClient.get<TicketConfig>('/admin/tickets/settings').then(unwrap),
    saveConfig: config => apiClient.put<TicketConfig>('/admin/tickets/settings', config).then(unwrap),
    saveCategory: category => category.id
      ? apiClient.put<TicketCategory>(`/admin/tickets/categories/${category.id}`, category).then(unwrap)
      : apiClient.post<TicketCategory>('/admin/tickets/categories', category).then(unwrap),
    saveTemplate: template => template.id
      ? apiClient.put<TicketTemplate>(`/admin/tickets/templates/${template.id}`, template).then(unwrap)
      : apiClient.post<TicketTemplate>('/admin/tickets/templates', template).then(unwrap)
  }
}
export const ticketApiKey: InjectionKey<(admin: boolean) => TicketApi> = Symbol('ticketApi')
export function useTicketApi(admin: boolean) {
  return inject(ticketApiKey, createTicketApi)(admin)
}
