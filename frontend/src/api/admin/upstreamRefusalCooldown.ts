import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'

const path = '/admin/settings/upstream-refusal-cooldown'

export type RefusalMode = 'off' | 'observe' | 'enforce'
export type RefusalScope = 'account' | 'group' | 'site'
export type RefusalCategory =
  | 'frontier_llm'
  | 'reasoning_extraction'
  | 'cyber'
  | 'bio'
  | 'general_harms'
  | 'uncategorized'

export interface RefusalConfig {
  version: string
  mode: RefusalMode
  categories: RefusalCategory[]
  account_ids: number[]
  group_ids: number[]
  scope: Exclude<RefusalScope, 'site'>
  ladder_minutes: number[]
  window_hours: number
  allowed_count: number
  overflow_scope: Exclude<RefusalScope, 'group'>
  overflow_hours: number
  exempt_user_ids: number[]
  site_exempt_user_ids: number[]
}

export interface ActiveRefusalCooldown {
  id: string
  user_id: number
  scope: RefusalScope
  target_id: number
  until_ms: number
  retry_after: number
  category: RefusalCategory
  count: number
}

export const upstreamRefusalCooldown = {
  async getConfig(): Promise<RefusalConfig> {
    const { data } = await apiClient.get<RefusalConfig>(path)
    return data
  },
  async saveConfig(config: RefusalConfig): Promise<RefusalConfig> {
    const { data } = await apiClient.put<RefusalConfig>(path, config)
    return data
  },
  async list(page: number, pageSize: number): Promise<PaginatedResponse<ActiveRefusalCooldown>> {
    const { data } = await apiClient.get<PaginatedResponse<ActiveRefusalCooldown>>(`${path}/active`, {
      params: { page, page_size: pageSize },
    })
    return data
  },
  async clear(id: string): Promise<void> {
    await apiClient.delete(`${path}/active/${encodeURIComponent(id)}`)
  },
}
