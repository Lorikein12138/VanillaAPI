import type { RouteLocationNormalizedLoaded } from 'vue-router'
import type { PublicSettings, CustomMenuItem } from '@/types'
import { resolveRouteDocumentTitle } from './title'
import { i18n } from '@/i18n'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'

type SEORoute = Pick<RouteLocationNormalizedLoaded, 'path' | 'query' | 'name' | 'params' | 'meta'>

/** Keep the client policy in sync with backend/internal/web/seo.go. */
export function syncRouteSEO(route: SEORoute, settings: PublicSettings | null | undefined, siteName: string, customMenuItems: CustomMenuItem[] = []) {
  const nonce = document.querySelector<HTMLScriptElement>('script[nonce]')?.nonce
  document.head.querySelectorAll('meta[name="robots"], meta[name="description"], meta[property^="og:"], meta[name^="twitter:"], link[rel="canonical"], script[type="application/ld+json"]').forEach(node => node.remove())
  const meta = (attribute: 'name' | 'property', key: string, value: string) => {
    if (!value) return
    const node = document.createElement('meta')
    node.setAttribute(attribute, key)
    node.content = value
    document.head.append(node)
  }
  const seo = settings?.seo
  const plaza = route.path === '/model-plaza'
  const embedded = route.query?.embedded
  const publicPage = seo && !settings?.backend_mode_enabled && (
    route.path === '/' || route.path === '/home' || (plaza && settings?.model_plaza_enabled && !settings.model_plaza_require_auth && (Array.isArray(embedded) ? embedded[0] : embedded) !== '1')
  )
  if (!publicPage || !seo) {
    document.title = resolveRouteDocumentTitle(route, siteName, customMenuItems, { billingMode: resolveSiteBillingMode(settings) })
    meta('name', 'robots', 'noindex, nofollow')
    return
  }
  const name = settings?.site_name || ''
  const title = plaza ? `${i18n.global.t('modelPlaza.title')}${name ? ` - ${name}` : ''}` : seo.home_title
  const description = plaza ? (settings?.model_plaza_description?.replace(/\p{White_Space}+/gu, ' ').replace(/^ | $/g, '') || i18n.global.t('modelPlaza.description')) : seo.home_description
  const canonical = seo.canonical_origin ? seo.canonical_origin + (plaza ? '/model-plaza' : '/home') : ''
  const image = seo.social_image_url
  document.title = title
  meta('name', 'robots', seo.index_enabled && canonical ? 'index, follow' : 'noindex, nofollow')
  meta('name', 'description', description)
  if (canonical) {
    const link = document.createElement('link')
    link.rel = 'canonical'
    link.href = canonical
    document.head.append(link)
  }
  meta('property', 'og:type', 'website')
  meta('property', 'og:site_name', name)
  meta('property', 'og:title', title)
  meta('property', 'og:description', description)
  meta('property', 'og:url', canonical)
  meta('property', 'og:image', image)
  meta('name', 'twitter:card', image ? 'summary_large_image' : 'summary')
  meta('name', 'twitter:title', title)
  meta('name', 'twitter:description', description)
  meta('name', 'twitter:image', image)
  if (!canonical) return
  const script = document.createElement('script')
  script.type = 'application/ld+json'
  if (nonce) script.nonce = nonce
  script.textContent = JSON.stringify({ '@context': 'https://schema.org', '@type': plaza ? 'WebPage' : 'WebSite', name: title, url: canonical, description }).replace(/</g, '\\u003c')
  document.head.append(script)
}
