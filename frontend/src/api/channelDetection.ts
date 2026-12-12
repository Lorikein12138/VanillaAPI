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
  id: number
  name: string
  active: boolean
  has_models: boolean
  mode_restricted: boolean
  claude_code_only: boolean
}

export interface DetectionConfig {
  enabled: boolean
  interval_minutes: number
  suspend_minutes: number
  auto_confirm_missing_svg: boolean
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
  svg?: string
}

export type DetectionReview = { checked_at: string } & (
  | { status: 'complete'; final: 'normal' | 'suspected' | 'obvious'; source: 'structure' | 'vision' }
  | { status: 'running' | 'pending' | 'review_failed' | 'detection_failed' | 'unreviewed' }
)

type DetectionVisionFailure =
  | 'not_configured'
  | 'account_unavailable'
  | 'raster_failed'
  | 'upstream_failed'
  | 'invalid_response'
  | 'timeout'
  | 'interrupted'

export interface PublicDetectionGroup {
  platform?: string
  display_category?: string
  name: string
  model?: string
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
  group_id: number
  trigger_state: 'idle' | 'running' | 'busy' | 'no_send'
  sample_id?: string
  latest?: { checked_at?: string; pelican_status: DetectionSample['pelican_status'] }
  confirmation?: DetectionConfirmationScope
  vision_failure?: DetectionVisionFailure
}

export interface DetectionConfirmation {
  until: string
  sync_pending: boolean
}

const adminPath = '/admin/channel-detection'
const publicPath = '/channel-detection'

export const channelDetectionAPI = {
  async config() {
    return (await apiClient.get<DetectionConfig>(adminPath, session())).data
  },
  async save(config: DetectionConfigInput) {
    await apiClient.put(adminPath, config, session())
  },
  async testVision(input: DetectionVisionTestInput, signal: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.post<DetectionVisionTestResult>(adminPath + '/vision/test', input, { signal: bound })).data)
  },
  async groups() {
    return (await apiClient.get<DetectionGroupOption[]>(adminPath + '/groups', session())).data
  },
  async models(groupID: number) {
    return (await apiClient.get<string[]>(`${adminPath}/groups/${groupID}/models`, session())).data
  },
  async publicEnabled() {
    return (await apiClient.get<{ enabled: boolean }>(publicPath + '/status', session())).data.enabled
  },
  async results(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<PublicDetectionGroup[]>(publicPath, { signal: bound })).data)
  },
  async adminResults(signal?: AbortSignal) {
    return withSessionSignal(session().signal, signal, async bound =>
      (await apiClient.get<AdminDetectionGroup[]>(adminPath + '/results', { signal: bound })).data)
  },
  async trigger(groupID: number) {
    return (await apiClient.post<{ sample_id: string }>(`${adminPath}/groups/${groupID}/trigger`, undefined, session())).data
  },
  async confirm(groupID: number, sampleID: string, scopeVersion: string) {
    return (await apiClient.post<DetectionConfirmation>(
      `${adminPath}/groups/${groupID}/samples/${sampleID}/confirm`,
      { scope_version: scopeVersion },
      session(),
    )).data
  },
}
