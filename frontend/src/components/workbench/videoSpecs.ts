import type { Create, Option, VideoSpec } from '@/api/workbench'

type Parameters = Create['parameters']

// Absent metadata means the legacy independent fields are still authoritative.
// A supplied list is exhaustive, including gaps between adjacent price bands.
export function videoSpecs(option?: Option) {
  if (option?.kind !== 'video' || !Array.isArray(option.video_specs)) return undefined
  const duration = option.fields.find(f => f.key === 'duration' && f.type === 'number')
  const resolutions = option.fields.find(f => f.key === 'resolution' && f.type === 'select')?.options
  if (!duration || !resolutions) return []
  const start = duration.min ?? 1
  const step = duration.step ?? 1
  if (!Number.isSafeInteger(start) || !Number.isSafeInteger(step) || step < 1) return []
  return option.video_specs.flatMap(spec => {
    if (!resolutions.includes(spec.resolution) || !Number.isFinite(spec.unit_price) || spec.unit_price < 0 ||
      !Number.isSafeInteger(spec.min_seconds) || !Number.isSafeInteger(spec.max_seconds) ||
      !['second','request'].includes(spec.unit)) return []
    const low = Math.max(1, start, spec.min_seconds)
    const high = Math.min(duration.max ?? spec.max_seconds, spec.max_seconds)
    const min_seconds = start + Math.ceil((low - start) / step) * step
    const max_seconds = start + Math.floor((high - start) / step) * step
    return min_seconds <= max_seconds ? [{ ...spec, min_seconds, max_seconds, step }] : []
  })
}

export type Tier = VideoSpec & { step: number }
export function covers(tier: Tier, seconds: number) {
  return seconds >= tier.min_seconds && seconds <= tier.max_seconds && (seconds - tier.min_seconds) % tier.step === 0
}
export function activeTier(tiers: Tier[], params: Parameters) {
  return tiers.find(s => s.resolution === params.resolution && covers(s, Number(params.duration)))
}
export function nearestTier(tiers: Tier[], params: Parameters) {
  const preferred = tiers.filter(t => t.resolution === params.resolution)
  const candidates = preferred.length ? preferred : tiers
  const wanted = Number(params.duration)
  let closest: { resolution: string; duration: number } | undefined
  for (const tier of candidates) {
    const snapped = tier.min_seconds + Math.round((wanted - tier.min_seconds) / tier.step) * tier.step
    const duration = Number.isFinite(snapped) ? Math.max(tier.min_seconds, Math.min(tier.max_seconds, snapped)) : tier.min_seconds
    if (!closest || Math.abs(duration - wanted) < Math.abs(closest.duration - wanted) ||
        (Math.abs(duration - wanted) === Math.abs(closest.duration - wanted) && duration < closest.duration)) {
      closest = { resolution: tier.resolution, duration }
    }
  }
  return closest
}

export function pricedDurations(tiers: Tier[], preferred: string | number) {
  const values = new Map<number, string>()
  for (const tier of tiers) {
    for (let n = tier.min_seconds; n <= tier.max_seconds; n += tier.step) {
      if (tier.resolution === preferred || !values.has(n)) values.set(n, tier.resolution)
    }
  }
  return [...values].sort(([a], [b]) => a - b)
}
