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
