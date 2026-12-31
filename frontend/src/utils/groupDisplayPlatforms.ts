import { getPlatformSpec } from '@/constants/platformCatalog'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { GroupDisplayCategory } from '@/types'

const CUSTOM_PREFIX = 'custom:'

export function normalizeDisplayPlatformName(raw: string): GroupDisplayCategory | null {
  const label = raw.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '')
  if (!label || [...label].length > 48 || /\p{Cc}/u.test(raw)) return null
  const key = label.toLowerCase()
  const builtin = GROUP_PLATFORM_OPTIONS.find(option =>
    option.value === key || option.label.toLowerCase() === key
  )
  return builtin?.value ?? `${CUSTOM_PREFIX}${label}`
}

export function customDisplayPlatform(value: string | undefined) {
  if (!value?.startsWith(CUSTOM_PREFIX)) return null
  const label = value.slice(CUSTOM_PREFIX.length)
  return { label, key: value.toLowerCase() }
}

export function groupDisplayPlatformKey(group: {
  platform: string
  display_category?: string
  models?: readonly { platform: string }[]
}): string {
  const custom = customDisplayPlatform(group.display_category)
  if (custom) return custom.key

  const override = GROUP_PLATFORM_OPTIONS.find(option => option.value === group.display_category)
  if (override) return override.value

  if (group.display_category === 'domestic') {
    const firstPlatform = group.models?.[0]?.platform
    // Old domestic groups only identify a provider if all model platform metadata agrees.
    if (firstPlatform && getPlatformSpec(firstPlatform)?.cn_provider &&
        group.models?.every(model => model.platform === firstPlatform)) {
      return firstPlatform
    }
  }

  return group.platform
}

export function orderGroupPlatforms(groups: readonly { platform: string; platformLabel?: string }[]) {
  const used = new Set(groups.map(group => group.platform))
  const builtIn = new Set<string>(GROUP_PLATFORM_OPTIONS.map(option => option.value))
  const custom = new Map<string, { value: string; label: string }>()
  for (const { platform, platformLabel } of groups) {
    if (platformLabel && !builtIn.has(platform) && !custom.has(platform)) {
      custom.set(platform, { value: platform, label: platformLabel })
    }
  }
  return [
    ...GROUP_PLATFORM_OPTIONS.filter(option => used.has(option.value)),
    ...[...custom.values()].sort((a, b) => a.label.localeCompare(b.label))
  ]
}

export function compareGroupsByRate(a: { rate: number; name: string }, b: { rate: number; name: string }) {
  return a.rate - b.rate || a.name.localeCompare(b.name)
}
