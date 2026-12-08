import { DEFAULT_PUBLIC_SITE_CONFIG, getPublicSiteConfig } from '@/lib/api/siteConfig'
import type { PublicSiteConfig } from '@/lib/api/types'
import { create } from 'zustand'

interface SiteConfigState {
  config: PublicSiteConfig
  loaded: boolean
  loading: boolean
  loadSiteConfig: (force?: boolean) => Promise<PublicSiteConfig>
  getConsoleUrl: (subPath?: string, fallbackHint?: string) => string
}

function applyBrandingToDocument(config: PublicSiteConfig) {
  if (typeof document === 'undefined') return
  const siteName = config.branding.siteName?.trim() || 'Kanri'
  document.title = siteName
  const faviconUrl = config.branding.faviconUrl?.trim()
  if (faviconUrl) {
    let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    if (!link) {
      link = document.createElement('link')
      link.rel = 'icon'
      document.head.appendChild(link)
    }
    link.href = faviconUrl
  }
}

export const useSiteConfigStore = create<SiteConfigState>((set, get) => ({
  config: DEFAULT_PUBLIC_SITE_CONFIG,
  loaded: false,
  loading: false,

  loadSiteConfig: async (force = false) => {
    if (get().loaded && !force) return get().config
    if (get().loading) return get().config
    set({ loading: true })
    try {
      const config = await getPublicSiteConfig()
      applyBrandingToDocument(config)
      set({ config, loaded: true, loading: false })
      return config
    } catch {
      set({ loaded: true, loading: false })
      return get().config
    }
  },

  getConsoleUrl: (subPath = '', fallbackHint = '') => {
    const portalUrl = get().config.portal.consoleUrl?.trim()
    const envUrl = (import.meta.env.VITE_CONSOLE_URL as string | undefined)?.trim()
    const base = (portalUrl || envUrl || fallbackHint || '/console').replace(/\/+$/, '')
    if (!subPath) return base
    const normalizedSub = subPath.startsWith('/') ? subPath : `/${subPath}`
    if (base.endsWith(normalizedSub)) return base
    return `${base}${normalizedSub}`
  },
}))
