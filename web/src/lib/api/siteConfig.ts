import { apiRequest } from './client'
import type { PublicSiteConfig } from './types'

export const DEFAULT_PUBLIC_SITE_CONFIG: PublicSiteConfig = {
  branding: {
    siteName: 'Kanri',
    tagline: '',
    logoUrl: '',
    faviconUrl: '',
    publicBaseUrl: '',
    supportEmail: '',
    announcementEnabled: false,
    announcementText: '',
    announcementVariant: 'info',
    announcementDismissible: true,
  },
  portal: {
    consoleUrl: '',
    uploadMultipartThresholdMb: 16,
    uploadChunkSizeMb: 8,
    uploadConcurrency: 3,
    avatarMaxSizeMb: 5,
    avatarAllowedMimeTypes: ['image/jpeg', 'image/png', 'image/webp', 'image/gif'],
    directorySearchEnabled: true,
    directoryShowEmail: true,
    allowPublicShares: true,
    shareDefaultExpiryDays: 7,
    realtimeEnabled: true,
    realtimeAutoRefresh: false,
    realtimeBaseUrl: '',
    defaultPageSize: 50,
    searchDebounceMs: 250,
  },
  auth: {
    allowMagicLinkLogin: false,
    require2FAForAll: false,
    minPasswordLength: 8,
    requireUppercase: false,
    requireNumber: false,
    requireSymbol: false,
  },
  storage: {
    maxFileSizeBytes: 512 * 1024 * 1024,
    defaultSpaceQuotaBytes: 0,
    quotaWarningPercent: 85,
  },
  pats: {
    enabled: true,
    maxPerUser: 20,
    maxTtlDays: 365,
    defaultTtlDays: 90,
  },
  preview: {
    enabled: true,
    officeConvertEnabled: false,
    watermarkOpacity: 0.14,
    watermarkRotationDeg: -24,
    watermarkFontSize: 16,
    thumbnailMaxWidthPx: 480,
  },
  realtime: {
    enabled: true,
    heartbeatSeconds: 30,
  },
  features: {
    fullTextSearch: false,
    comments: false,
    approvals: false,
    realtimeCollab: false,
    notifications: false,
  },
}

export async function getPublicSiteConfig(): Promise<PublicSiteConfig> {
  const raw = await apiRequest<Partial<PublicSiteConfig>>('/api/v1/site/config')
  return {
    branding: { ...DEFAULT_PUBLIC_SITE_CONFIG.branding, ...(raw?.branding ?? {}) },
    portal: { ...DEFAULT_PUBLIC_SITE_CONFIG.portal, ...(raw?.portal ?? {}) },
    auth: { ...DEFAULT_PUBLIC_SITE_CONFIG.auth, ...(raw?.auth ?? {}) },
    storage: { ...DEFAULT_PUBLIC_SITE_CONFIG.storage, ...(raw?.storage ?? {}) },
    pats: { ...DEFAULT_PUBLIC_SITE_CONFIG.pats, ...(raw?.pats ?? {}) },
    preview: { ...DEFAULT_PUBLIC_SITE_CONFIG.preview, ...(raw?.preview ?? {}) },
    realtime: { ...DEFAULT_PUBLIC_SITE_CONFIG.realtime, ...(raw?.realtime ?? {}) },
    features: { ...DEFAULT_PUBLIC_SITE_CONFIG.features, ...(raw?.features ?? {}) },
  }
}
