import { apiRequest } from './client'
import type { PublicSiteConfig } from './types'

export const DEFAULT_PUBLIC_SITE_CONFIG: PublicSiteConfig = {
  siteName: 'Kanri',
  defaultLocale: '',
  announcementEnabled: false,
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
    allowShareAttachments: true,
    shareViewTtlMinutes: 30,
    shareDefaultExpiryDays: 7,
    realtimeEnabled: true,
    realtimeAutoRefresh: false,
    realtimeBaseUrl: '',
    defaultPageSize: 50,
    searchDebounceMs: 250,
  },
  auth: {
    mailDeliveryEnabled: false,
    allowMagicLinkLogin: false,
    allowPasswordReset: false,
    registrationMode: 'closed',
    requireMfaForAllUsers: false,
    passwordMinLength: 8,
    passwordRequireUppercase: false,
    passwordRequireLowercase: false,
    passwordRequireDigit: false,
    passwordRequireSymbol: false,
  },
  storage: { globalMaxFileBytes: 0 },
  pats: { enabled: false, maxTokensPerUser: 0, maxExpiryDays: 0 },
  preview: {
    enabled: false,
    watermarkEnabled: true,
    watermarkOpacity: 0.25,
    watermarkRotation: -35,
    watermarkFontSize: 28,
    maxPages: 0,
    pollTimeoutSeconds: 120,
    zipPreviewMaxMb: 50,
    csvPreviewMaxRows: 500,
  },
  realtime: { heartbeatSeconds: 25 },
  features: {
    fulltextSearchEnabled: false,
    commentsEnabled: false,
    approvalsEnabled: false,
    locksEnabled: false,
    collabEnabled: false,
    notificationsEnabled: false,
    importEnabled: false,
    sensitivityLabelsEnabled: false,
    webPushConfigured: false,
    mobileOfflineCacheEnabled: false,
  },
}

export async function getPublicSiteConfig(): Promise<PublicSiteConfig> {
  return apiRequest<PublicSiteConfig>('/api/v1/site/config')
}
