import { apiRequest } from './client'

export type OfficeEditFallbackReason =
  | 'disabled'
  | 'unconfigured'
  | 'provider_offline'
  | 'circuit_open'
  | 'unsupported_format'
  | 'file_too_large'
  | 'permission_denied'
  | 'locked_by_other'
  | 'approval_required'
  | 'retention_protected'
  | 'dlp_restricted'
  | 'provider_mismatch'
  | 'script_load_failed'
  | 'editor_runtime_error'
  | string

export interface OfficeEditSessionPayload {
  mode: 'edit' | 'readonly_fallback'
  fallbackReason?: OfficeEditFallbackReason
  fallbackMessage?: string
  retryable?: boolean
  sessionId?: string
  providerId?: string
  scriptUrl?: string
  documentKey?: string
  editorConfig?: Record<string, unknown>
  lockAcquired?: boolean
  lockKind?: string
  lockedBy?: string
  baseVersionNo?: number
  expiresAt?: number
}

export async function createOfficeEditSession(
  spaceId: string,
  nodeId: string,
  opts?: { locale?: string; signal?: AbortSignal },
): Promise<OfficeEditSessionPayload> {
  return apiRequest<OfficeEditSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/office-edit/session`,
    {
      method: 'POST',
      body: opts?.locale ? { locale: opts.locale } : {},
      signal: opts?.signal,
    },
  )
}
