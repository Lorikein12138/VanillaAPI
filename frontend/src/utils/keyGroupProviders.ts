import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { GroupPlatform } from '@/types'

export type KeyGroupProvider = 'anthropic' | 'openai' | 'domestic' | 'other'

export const KEY_GROUP_PROVIDERS = ['anthropic', 'openai', 'domestic', 'other'] as const

// Classify by the configured upstream platform, never by a group's display name.
const PROVIDER_BY_PLATFORM: Record<GroupPlatform, KeyGroupProvider> = {
  anthropic: 'anthropic',
  openai: 'openai',
  kimi: 'domestic',
  zhipu: 'domestic',
  deepseek: 'domestic',
  minimax: 'domestic',
  gemini: 'other',
  grok: 'other',
  antigravity: 'other',
  composite: 'other',
  opencode_go: 'other',
  typesafe: 'other',
  command_code: 'other',
  cline: 'other',
  ollama_cloud: 'other'
}

export function getKeyGroupProvider(platform: GroupPlatform): KeyGroupProvider {
  return Object.prototype.hasOwnProperty.call(PROVIDER_BY_PLATFORM, platform)
    ? PROVIDER_BY_PLATFORM[platform]
    : 'other'
}

function isKeyGroupProvider(value: unknown): value is KeyGroupProvider {
  return (KEY_GROUP_PROVIDERS as readonly unknown[]).includes(value)
}

/**
 * 四类视图优先使用分组的展示分类，具体展示平台沿用对应平台的类别。
 */
export function getGroupProvider(group: {
  platform: string
  display_category?: string | null
}): KeyGroupProvider {
  if (isKeyGroupProvider(group.display_category)) return group.display_category
  const override = GROUP_PLATFORM_OPTIONS.find(option => option.value === group.display_category)
  return getKeyGroupProvider(override?.value ?? group.platform)
}

export function groupProviderRank(group: { platform?: string; display_category?: string | null }) {
  return KEY_GROUP_PROVIDERS.indexOf(getGroupProvider({
    platform: group.platform ?? '',
    display_category: group.display_category,
  }))
}

// Collections use representative provider marks rather than an invented brand logo.
export const KEY_GROUP_PROVIDER_ICONS: Record<KeyGroupProvider, GroupPlatform[]> = {
  anthropic: ['anthropic'],
  openai: ['openai'],
  domestic: ['deepseek', 'kimi'],
  other: ['gemini', 'grok']
}
