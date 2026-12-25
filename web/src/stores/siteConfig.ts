import { DEFAULT_PUBLIC_SITE_CONFIG, getPublicSiteConfig } from '@/lib/api/siteConfig'
import type { PublicSiteConfig } from '@kanri/contracts-sdk'
import { resolveApiUrl } from '@/lib/api/client'
import i18next, { detectInitialLocale } from '@/lib/i18n'
import { useUserSettingsStore } from './userSettings'
import { create } from 'zustand'

interface SiteConfigState {
  config: PublicSiteConfig
  loaded: boolean
  loading: boolean
  hydrateSiteConfig: (config: PublicSiteConfig) => void
  loadSiteConfig: (force?: boolean) => Promise<PublicSiteConfig>
  getConsoleUrl: (subPath?: string, fallbackHint?: string) => string
}

function applyBrandingToDocument(config: PublicSiteConfig) {
  document.title = config.siteName?.trim() || DEFAULT_PUBLIC_SITE_CONFIG.siteName
  let icon = document.querySelector<HTMLLinkElement>('link[data-site-icon]')
  if (config.faviconUrl) {
    if (!icon) {
      icon = document.createElement('link')
      icon.rel = 'icon'
      icon.dataset.siteIcon = ''
      document.head.appendChild(icon)
    }
    icon.href = resolveApiUrl(config.faviconUrl)
  } else {
    icon?.remove()
  }
  const locale = detectInitialLocale(config.defaultLocale)
  if (locale !== i18next.language) void i18next.changeLanguage(locale)
  useUserSettingsStore.setState({ locale })
}

let pending: Promise<PublicSiteConfig> | undefined

export const useSiteConfigStore = create<SiteConfigState>((set, get) => ({
  config: DEFAULT_PUBLIC_SITE_CONFIG,
  loaded: false,
  loading: false,

  hydrateSiteConfig: (config) => {
    const merged: PublicSiteConfig = {
      ...DEFAULT_PUBLIC_SITE_CONFIG,
      ...config,
      portal: { ...DEFAULT_PUBLIC_SITE_CONFIG.portal, ...(config.portal ?? {}) },
      auth: { ...DEFAULT_PUBLIC_SITE_CONFIG.auth, ...(config.auth ?? {}) },
      storage: { ...DEFAULT_PUBLIC_SITE_CONFIG.storage, ...(config.storage ?? {}) },
      pats: { ...DEFAULT_PUBLIC_SITE_CONFIG.pats, ...(config.pats ?? {}) },
      preview: { ...DEFAULT_PUBLIC_SITE_CONFIG.preview, ...(config.preview ?? {}) },
      realtime: { ...DEFAULT_PUBLIC_SITE_CONFIG.realtime, ...(config.realtime ?? {}) },
      sync: { ...DEFAULT_PUBLIC_SITE_CONFIG.sync, ...(config.sync ?? {}) },
      ai: { ...DEFAULT_PUBLIC_SITE_CONFIG.ai, ...(config.ai ?? {}) },
      feedback: { ...DEFAULT_PUBLIC_SITE_CONFIG.feedback, ...(config.feedback ?? {}) },
      features: { ...DEFAULT_PUBLIC_SITE_CONFIG.features, ...(config.features ?? {}) },
    }
    applyBrandingToDocument(merged)
    set({ config: merged, loaded: true, loading: false })
  },

  loadSiteConfig: async (force = false) => {
    if (get().loaded && !force) return get().config
    if (pending) return pending
    set({ loading: true })
    pending = getPublicSiteConfig()
      .then((config) => {
        applyBrandingToDocument(config)
        set({ config, loaded: true })
        return config
      })
      .catch(() => get().config)
      .finally(() => {
        pending = undefined
        set({ loading: false })
      })
    return pending
  },

  getConsoleUrl: (subPath = '', fallbackHint = '') => {
    const deploymentUrl = document.querySelector<HTMLMetaElement>(
      'meta[name="kanri-console-url"]',
    )?.content
    const portalUrl = get().config.portal.consoleUrl?.trim()
    const envUrl = (import.meta.env.VITE_CONSOLE_URL as string | undefined)?.trim()
    const base = (deploymentUrl || portalUrl || envUrl || fallbackHint || '/console').replace(/\/+$/, '')
    if (!subPath) return base
    const normalizedSub = subPath.startsWith('/') ? subPath : `/${subPath}`
    if (base.endsWith(normalizedSub)) return base
    return `${base}${normalizedSub}`
  },
}))
