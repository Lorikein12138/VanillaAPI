import { ref } from 'vue'
import type { SiteDisplayCurrency } from '@/types'

const siteDisplayCurrency = ref<SiteDisplayCurrency>('USD')

export function getSiteDisplayCurrency(): SiteDisplayCurrency {
  return siteDisplayCurrency.value
}

export function currencySymbol(currency: SiteDisplayCurrency | '' | undefined): string {
  return (currency || getSiteDisplayCurrency()) === 'CNY' ? '¥' : '$'
}

export function getSiteCurrencySymbol(): string {
  return currencySymbol(getSiteDisplayCurrency())
}

export function setSiteDisplayCurrency(value: unknown): void {
  siteDisplayCurrency.value = value === 'CNY' ? 'CNY' : 'USD'
}
