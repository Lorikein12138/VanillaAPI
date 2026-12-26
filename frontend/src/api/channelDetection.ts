import { apiClient } from './client'
import { useAuthStore } from '@/stores/auth'

import { withSessionSignal } from './sessionSignal'

function session() {
  return { signal: useAuthStore().sessionSignal() }
}

export interface DetectionSelection {
  group_id: number
  model: string
}

export interface DetectionGroupOption {
  platform: string
  display_category?: string
  rate_multiplier: number
  id: number
  name: string
  active: boolean
  has_models: boolean
  mode_restricted: boolean
  claude_code_only: boolean
}

export interface DetectionConfig {
  enabled: boolean
  public_manual_enabled: boolean
  public_manual_cooldown_enabled: boolean
  public_manual_cooldown_minutes: number
  interval_minutes: number
  vision_concurrency: number
  suspension_enabled: boolean
  suspend_minutes: number
  auto_confirm_missing_svg: boolean
  protect_last_account: boolean
  daily_anchor_time: string
  groups: DetectionSelection[]
  vision_reviewer?: DetectionVisionReviewer | null
}

export interface DetectionVisionReviewer {
  account_id?: number
  base_url?: string
  protocol?: DetectionVisionProtocol
  has_api_key?: boolean
  model: string
}

export type DetectionVisionProtocol = 'openai' | 'gemini' | 'anthropic'

export interface DetectionVisionReviewerInput {
  base_url: string
  protocol: DetectionVisionProtocol
  api_key?: string
  model: string
}

export type DetectionConfigInput = Omit<DetectionConfig, 'vision_reviewer'> & {
  vision_reviewer?: DetectionVisionReviewerInput | Record<string, never>
}

export interface DetectionVisionTestInput {
  vision_reviewer: DetectionVisionReviewerInput
  groups: DetectionSelection[]
}

export type DetectionVisionTestFailure = Exclude<DetectionVisionFailure, 'not_configured'> | 'busy' | 'challenge_mismatch'

export interface DetectionVisionTestResult {
  passed: boolean
  failure?: DetectionVisionTestFailure
}

export interface DetectionSample {
  checked_at: string
  pelican_status: 'generated' | 'error' | 'untested'
  subject?: 'crocodile'
  svg?: string
}

export type DetectionReview = { checked_at: string } & (
  | { status: 'complete'; final: 'normal' | 'suspected' | 'obvious'; source: 'structure' | 'vision' | 'manual' }
  | { status: 'running' | 'pending' | 'reviewing' | 'review_failed' | 'detection_failed' | 'unreviewed' }
)

type DetectionVisionFailure =
  | 'not_configured'
  | 'account_unavailable'
  | 'raster_failed'
  | 'upstream_failed'
  | 'invalid_response'
  | 'token_limit'
  | 'invalid_verdict'
  | 'timeout'
  | 'interrupted'

export interface PublicDetectionGroup {
  can_recheck?: boolean
  group_id?: number
  platform?: string
  display_category?: string
  name: string
  model?: string
  sample_id?: string
  sample?: DetectionSample
  latest_review?: DetectionReview
}

export interface DetectionConfirmationScope {
  account_name: string
  groups: { id: number; name: string }[]
  scope_version: string
  suspend_minutes: number
}

export interface AdminDetectionGroup extends PublicDetectionGroup {
  confirmation?: DetectionConfirmationScope
  group_id: number
  trigger_state: 'idle' | 'running' | 'busy' | 'no_send'
  latest?: { checked_at?: string; pelican_status: DetectionSample['pelican_status'] }
  vision_failure?: DetectionVisionFailure
  generation_failure?: 'timeout' | 'svg_rejected' | 'upstream' | 'interrupted' | 'invalid_response'
}

const adminPath = '/admin/channel-detection'
const publicPath = '/channel-detection'

export const channelDetectionAPI = {
  async config(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<DetectionConfig>(adminPath, { signal: bound })).data)
  },
  async save(config: DetectionConfigInput, signal?: AbortSignal) {
    await withSessionSignal(session().signal, signal, bound =>
      apiClient.put(adminPath, config, { signal: bound }))
  },
  async testVision(input: DetectionVisionTestInput, signal: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<DetectionVisionTestResult>(adminPath + '/vision/test', input, { signal: bound })).data)
  },
  async groups(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<DetectionGroupOption[]>(adminPath + '/groups', { signal: bound })).data)
  },
  async models(groupID: number, signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<string[]>(`${adminPath}/groups/${groupID}/models`, { signal: bound })).data)
  },
  async publicEnabled() {
    return (await apiClient.get<{ enabled: boolean }>(publicPath + '/status', session())).data.enabled
  },
  async results(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<PublicDetectionGroup[]>(useAuthStore().isAdmin ? publicPath + '/admin-cards' : publicPath, { signal: bound })).data)
  },
  async triggerPublic(groupID: number, signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<{ sample_id: string }>(`${publicPath}/groups/${groupID}/trigger`, undefined, { signal: bound })).data)
  },
  async markObvious(groupID: number, sampleID: string, model: string, signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<DetectionReview>(`${adminPath}/groups/${groupID}/samples/${sampleID}/mark-obvious`, { model }, { signal: bound })).data)
  },
  async confirm(groupID: number, sampleID: string, scopeVersion: string, signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<{ until: string; sync_pending: boolean }>(`${adminPath}/groups/${groupID}/samples/${sampleID}/confirm`, { scope_version: scopeVersion }, { signal: bound })).data)
  },
  async adminResults(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<AdminDetectionGroup[]>(adminPath + '/results', { signal: bound })).data)
  },
  async trigger(groupID: number, signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<{ sample_id: string }>(`${adminPath}/groups/${groupID}/trigger`, undefined, { signal: bound })).data)
  },
}
