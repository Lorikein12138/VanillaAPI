import { apiClient } from '../client'
import type { SEOSettings } from '@/types'

export async function getSEOSettings(): Promise<SEOSettings> {
  const { data } = await apiClient.get<SEOSettings>('/admin/settings/seo')
  return data
}

export async function updateSEOSettings(settings: SEOSettings): Promise<SEOSettings> {
  const { data } = await apiClient.put<SEOSettings>('/admin/settings/seo', settings)
  return data
}
