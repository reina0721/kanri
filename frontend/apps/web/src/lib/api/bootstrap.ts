import { apiRequest } from './client'
import type { BootstrapSnapshot, PublicSiteConfig, RuntimeEnv } from './types'

export const DEFAULT_PUBLIC_SITE_CONFIG: PublicSiteConfig = {
  siteName: 'Kanri',
  defaultLocale: '',
  announcementEnabled: false,
  announcementText: '',
  announcement: null,
  customFooterText: '',
  portal: {
    consoleUrl: '',
    announcementText: '',
    uploadMultipartThresholdMb: 16,
    uploadChunkSizeMb: 8,
    uploadConcurrency: 3,
    uploadHashConcurrency: 4,
    uploadMaxTransientRetries: 3,
    avatarMaxSizeMb: 5,
    avatarAllowedMimeTypes: ['image/jpeg', 'image/png', 'image/webp', 'image/gif'],
    directorySearchEnabled: true,
    directoryShowEmail: true,
    allowPublicShares: true,
    allowShareAttachments: true,
    allowTokenRevealAfterCreate: true,
    shareViewTtlMinutes: 30,
    shareDefaultExpiryDays: 7,
    realtimeEnabled: true,
    realtimeAutoRefresh: false,
    realtimeBaseUrl: '',
    defaultPageSize: 50,
    searchDebounceMs: 250,
    editorPasteUploadEnabled: true,
    editorDropUploadEnabled: true,
    editorMaxConcurrentUploads: 3,
    editorMaxFilesPerBatch: 10,
    editorAttachmentSubfolder: '',
    commentsAllowAttachments: true,
    commentsMaxAttachments: 5,
    commentsMaxAttachmentSizeMb: 10,
    commentsAllowedMimeTypes: [
      'image/png',
      'image/jpeg',
      'image/webp',
      'image/gif',
      'application/pdf',
      'text/plain',
      'text/markdown',
      'application/zip',
    ],
  },
  auth: {
    mailDeliveryEnabled: false,
    allowMagicLinkLogin: false,
    allowPasswordReset: false,
    registrationMode: 'closed',
    requireMfaForAllUsers: false,
    requireEmailVerificationOnPasswordChange: false,
    requireMfaOnPasswordChange: true,
    passwordMinLength: 8,
    passwordRequireUppercase: false,
    passwordRequireLowercase: false,
    passwordRequireDigit: false,
    passwordRequireSymbol: false,
    ssoEnabled: false,
    forceSsoLogin: false,
    ldapEnabled: false,
    ssoProviders: [],
    passkeysEnabled: true,
  },
  storage: { globalMaxFileBytes: 0 },
  pats: { enabled: false, maxTokensPerUser: 0, maxExpiryDays: 0 },
  preview: {
    enabled: true,
    watermarkEnabled: true,
  },
  realtime: { heartbeatSeconds: 25 },
  sync: {
    desktopSyncEnabled: true,
    desktopDownloadUrl: '',
  },
  ai: {
    enabled: false,
    semanticSearchEnabled: false,
    ragEnabled: false,
    editorAssistEnabled: false,
  },
  feedback: {
    enabled: false,
    allowAttachments: true,
    maxAttachmentsPerSubmission: 5,
    maxAttachmentsPerReply: 3,
    maxAttachmentSizeMb: 10,
    allowedAttachmentMimeTypes: [
      'image/png',
      'image/jpeg',
      'image/webp',
      'image/gif',
      'application/pdf',
      'text/plain',
      'text/markdown',
      'application/json',
      'application/zip',
    ],
    maxTitleLength: 200,
    maxDescriptionLength: 8000,
    allowUserReplies: true,
    allowContextCapture: true,
    categories: ['bug', 'feature', 'ux', 'performance', 'security', 'other'],
  },
  features: {
    fulltextSearchEnabled: false,
    commentsEnabled: false,
    feedbackEnabled: false,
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

export function mergeSiteConfig(
  incoming?: Partial<PublicSiteConfig> | null,
): PublicSiteConfig {
  if (!incoming) return DEFAULT_PUBLIC_SITE_CONFIG
  const portal = { ...DEFAULT_PUBLIC_SITE_CONFIG.portal, ...(incoming.portal ?? {}) }
  const announcementText =
    incoming.announcementText ??
    portal.announcementText ??
    incoming.announcement?.message ??
    DEFAULT_PUBLIC_SITE_CONFIG.announcementText
  return {
    ...DEFAULT_PUBLIC_SITE_CONFIG,
    ...incoming,
    announcementText,
    announcement: incoming.announcement ?? null,
    customFooterText:
      incoming.customFooterText ?? DEFAULT_PUBLIC_SITE_CONFIG.customFooterText,
    portal,
    auth: { ...DEFAULT_PUBLIC_SITE_CONFIG.auth, ...(incoming.auth ?? {}) },
    storage: { ...DEFAULT_PUBLIC_SITE_CONFIG.storage, ...(incoming.storage ?? {}) },
    pats: { ...DEFAULT_PUBLIC_SITE_CONFIG.pats, ...(incoming.pats ?? {}) },
    preview: { ...DEFAULT_PUBLIC_SITE_CONFIG.preview, ...(incoming.preview ?? {}) },
    realtime: { ...DEFAULT_PUBLIC_SITE_CONFIG.realtime, ...(incoming.realtime ?? {}) },
    sync: { ...DEFAULT_PUBLIC_SITE_CONFIG.sync, ...(incoming.sync ?? {}) },
    ai: { ...DEFAULT_PUBLIC_SITE_CONFIG.ai, ...(incoming.ai ?? {}) },
    feedback: { ...DEFAULT_PUBLIC_SITE_CONFIG.feedback, ...(incoming.feedback ?? {}) },
    features: { ...DEFAULT_PUBLIC_SITE_CONFIG.features, ...(incoming.features ?? {}) },
  }
}

export async function getBootstrapSnapshot(signal?: AbortSignal): Promise<BootstrapSnapshot> {
  return apiRequest<BootstrapSnapshot>('/api/v1/bootstrap', { signal })
}

export async function getPublicSiteConfig(signal?: AbortSignal): Promise<PublicSiteConfig> {
  const raw = await apiRequest<Partial<PublicSiteConfig>>('/api/v1/site/config', { signal })
  return mergeSiteConfig(raw)
}

export async function getRuntimeEnv(signal?: AbortSignal): Promise<RuntimeEnv> {
  try {
    const res = await fetch('/api/runtime-env', {
      cache: 'no-store',
      signal,
    })
    if (!res.ok) throw new Error('runtime-env unavailable')
    const json = (await res.json()) as Partial<RuntimeEnv>
    return {
      consoleUrl: json.consoleUrl || '',
      publicUrl: json.publicUrl || '',
    }
  } catch {
    return { consoleUrl: '', publicUrl: '' }
  }
}
