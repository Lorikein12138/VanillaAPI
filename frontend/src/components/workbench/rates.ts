import type { Create, Option, VideoSpec } from '@/api/workbench'
import { imageTier, money } from './creation'
import { activeTier, videoSpecs } from './videoSpecs'

type Translate = (key: string) => string
export function tierRate(tier: VideoSpec, t: Translate) {
  return money(tier.unit_price) + ' / ' + t('workbench.unit.' + tier.unit)
}

export function optionRate(option: Option, t: Translate, input?: Create) {
  const unit = (key: string) => ' / ' + t('workbench.unit.' + key)
  const dynamic = t('workbench.dynamic')
  const specs = videoSpecs(option)
  if (specs) {
    if (input) {
      const active = activeTier(specs, input.parameters)
      return active ? tierRate(active, t) : dynamic
    }
    const bands = (['second', 'request'] as const).flatMap(key => {
      const prices = specs.filter(s => s.unit === key).map(s => s.unit_price)
      if (!prices.length) return []
      const min = Math.min(...prices)
      const max = Math.max(...prices)
      return [(min === max ? money(min) : money(min) + ' – ' + money(max)) + unit(key)]
    })
    return bands.join(' · ') || dynamic
  }
  const base = option.unit_price != null && option.unit ? money(option.unit_price) + unit(option.unit) : dynamic
  if (option.kind === 'image' && option.image_unit_prices && input) {
    const price = option.image_unit_prices[imageTier(String(input.parameters.size))]
    return typeof price === 'number' ? money(price) + unit('image') : dynamic
  }
  if (option.kind === 'text' && option.unit === 'million_tokens') {
    const rates: string[] = []
    if (option.input_unit_price != null) rates.push(t('workbench.inputRate') + ' ' + money(option.input_unit_price))
    if (option.output_unit_price != null) rates.push(t('workbench.outputRate') + ' ' + money(option.output_unit_price))
    return rates.length ? rates.join(' · ') + unit(option.unit) : t('workbench.combinedRate') + ' · ' + base
  }
  if (option.kind === 'audio' && option.inputs.some(i => i.role === 'reference_video')) {
    const reference = t('workbench.slot.reference_video') + ' ' + (option.reference_video_unit_price != null
      ? money(option.reference_video_unit_price) + unit('second') : dynamic)
    if (input) return input.assets.some(a => a.role === 'reference_video') ? reference : base
    return base + ' · ' + reference
  }
  return base
}
