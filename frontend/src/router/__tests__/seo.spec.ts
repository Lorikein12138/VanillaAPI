import { describe, expect, it, beforeEach } from 'vitest'
import { setLocale } from '@/i18n'
import { syncRouteSEO } from '../seo'
import type { PublicSettings } from '@/types'

const settings = {
  seo: { index_enabled: true, home_title: 'Home SEO', home_description: 'Description', canonical_origin: 'https://example.com', social_image_url: 'https://example.com/logo.png' },
  site_name: 'Site', model_plaza_enabled: true, model_plaza_require_auth: false,
  model_plaza_description: '  Model   prices  ', backend_mode_enabled: false,
} as PublicSettings
const route = (path: string, query = {}) => ({ path, query, meta: {}, params: {}, name: undefined })

describe('route SEO metadata', () => {
  beforeEach(async () => { await setLocale('zh') })
  it('matches public server values and clears them on private navigation', () => {
    syncRouteSEO(route('/'), settings, 'Site')
    expect(document.title).toBe('Home SEO')
    expect(document.querySelector('link[rel=canonical]')?.getAttribute('href')).toBe('https://example.com/home')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('Description')
    syncRouteSEO(route('/model-plaza'), settings, 'Site')
    expect(document.title).toBe('模型广场 - Site')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('Model prices')
    expect(JSON.parse(document.querySelector('script[type="application/ld+json"]')!.textContent!)['@type']).toBe('WebPage')
    syncRouteSEO(route('/admin/settings'), settings, 'Site')
    expect(document.title).toBe('Site')
    expect(document.querySelector('meta[name=robots]')?.getAttribute('content')).toBe('noindex, nofollow')
    expect(document.querySelector('link[rel=canonical], meta[property^="og:"], meta[name^="twitter:"], meta[name=description], script[type="application/ld+json"]')).toBeNull()
  })
  it('localizes plaza defaults and preserves custom descriptions', async () => {
    const plazaSettings = { ...settings, model_plaza_description: '' }
    syncRouteSEO(route('/model-plaza'), plazaSettings, 'Site')
    expect(document.title).toBe('模型广场 - Site')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('按分组浏览可用模型与价格')
    await setLocale('en')
    syncRouteSEO(route('/model-plaza'), plazaSettings, 'Site')
    expect(document.title).toBe('Model Plaza - Site')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('Browse available models and pricing by group')
    syncRouteSEO(route('/model-plaza'), settings, 'Site')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('Model prices')
  })
  it('updates metadata when access changes and respects the embedded query', () => {
    syncRouteSEO(route('/model-plaza', { embedded: '1' }), settings, 'Site')
    expect(document.querySelector('link[rel=canonical]')).toBeNull()
    syncRouteSEO(route('/home'), { ...settings, backend_mode_enabled: true }, 'Site')
    expect(document.querySelector('link[rel=canonical]')).toBeNull()
    syncRouteSEO(route('/home'), settings, 'Site')
    expect(document.querySelectorAll('meta[name=robots]')).toHaveLength(1)
    syncRouteSEO(route('/home'), { ...settings, seo: { ...settings.seo!, index_enabled: false } }, 'Site')
    expect(document.querySelector('meta[name=robots]')?.getAttribute('content')).toBe('noindex, nofollow')
    expect(document.querySelector('link[rel=canonical]')?.getAttribute('href')).toBe('https://example.com/home')
    expect(document.title).toBe('Home SEO')
    expect(document.querySelector('meta[name=description]')?.getAttribute('content')).toBe('Description')
    syncRouteSEO(route('/home'), { ...settings, seo: { ...settings.seo!, canonical_origin: '' } }, 'Site')
    expect(document.querySelector('link[rel=canonical], meta[property="og:url"], script[type="application/ld+json"]')).toBeNull()
    expect(document.querySelector('meta[name=robots]')?.getAttribute('content')).toBe('noindex, nofollow')
    expect(document.title).toBe('Home SEO')
    expect(document.querySelector('meta[property="og:title"]')?.getAttribute('content')).toBe('Home SEO')
  })
})
