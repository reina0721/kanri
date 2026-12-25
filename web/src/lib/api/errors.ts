import i18next from '@/lib/i18n'
import { getActiveLocale, KanriApiError, type ApiErrorBody } from './client'

export function mapApiError(
  err: unknown,
  fallback?: string,
): { message: string; code?: string; status?: number } {
  const defaultMsg =
    fallback ?? i18next.t('common.unknownError', { ns: 'kanri' })
  if (err instanceof KanriApiError) {
    if (err.code === 'spaces.node_locked') {
      return {
        message: i18next.t('errors.nodeLocked', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.approval_required') {
      return {
        message: i18next.t('errors.approvalRequired', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.quota_exceeded') {
      return {
        message: i18next.t('errors.quotaExceeded', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.download_ip_denied') {
      return {
        message: i18next.t('errors.downloadIpDenied', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.public_shares_disabled') {
      return {
        message: i18next.t('errors.publicSharesDisabled', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.legal_hold_active') {
      return {
        message: i18next.t('errors.legalHoldActive', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.worm_protected') {
      return {
        message: i18next.t('errors.wormProtected', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.batch_limit_exceeded') {
      return {
        message: i18next.t('errors.batchLimitExceeded', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.zip_limit_exceeded') {
      return {
        message: i18next.t('errors.zipLimitExceeded', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'approvals.self_approval_denied') {
      return {
        message: i18next.t('errors.selfApprovalDenied', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'approvals.already_decided') {
      return {
        message: i18next.t('errors.approvalAlreadyDecided', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.create_forbidden') {
      return {
        message: i18next.t('errors.spaceCreateForbidden', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'spaces.user_quota_exceeded') {
      return {
        message: i18next.t('errors.spaceUserQuotaExceeded', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'auth.account_deleted' || err.code === 'accounts.account_deleted') {
      return {
        message: i18next.t('errors.accountDeleted', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.account_banned') {
      return {
        message: i18next.t('errors.accountBanned', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.account_locked') {
      return {
        message: i18next.t('errors.accountLocked', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.account_deactivating') {
      return {
        message: i18next.t('errors.accountDeactivating', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.account_memorialized') {
      return {
        message: i18next.t('errors.accountMemorialized', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.password_change_required') {
      return {
        message: i18next.t('errors.passwordChangeRequired', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.password_unchanged') {
      return {
        message: i18next.t('errors.passwordUnchanged', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.totp_code_required') {
      return {
        message: i18next.t('errors.totpCodeRequired', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.verification_code_required') {
      return {
        message: i18next.t('errors.verificationCodeRequired', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'accounts.password_policy_failed') {
      return {
        message: i18next.t('errors.passwordPolicyFailed', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'renderer.corrupted_archive') {
      return {
        message: i18next.t('errors.rendererCorruptedArchive', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'renderer.timeout') {
      return {
        message: i18next.t('errors.rendererTimeout', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'renderer.conversion_failed') {
      return {
        message: i18next.t('errors.rendererConversionFailed', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'feedback.disabled') {
      return {
        message: i18next.t('errors.feedbackDisabled', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'feedback.rate_limited') {
      return {
        message: i18next.t('errors.feedbackRateLimited', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'feedback.attachment_quarantined' || err.code === 'comments.attachment_quarantined') {
      return {
        message: i18next.t('errors.attachmentQuarantined', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'feedback.attachment_invalid' || err.code === 'comments.attachment_invalid') {
      return {
        message: i18next.t('errors.attachmentInvalid', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    if (err.code === 'feedback.closed') {
      return {
        message: i18next.t('errors.feedbackClosed', { ns: 'kanri', defaultValue: err.message || defaultMsg }),
        code: err.code,
        status: err.status,
      }
    }
    const baseMessage = err.message || defaultMsg
    const upstreamCode =
      typeof err.params?.upstreamCode === 'string' ? err.params.upstreamCode.trim() : ''
    const displayMessage =
      upstreamCode && !baseMessage.includes(upstreamCode)
        ? `${baseMessage} (${upstreamCode})`
        : baseMessage
    return {
      message: displayMessage,
      code: err.code,
      status: err.status,
    }
  }
  if (err instanceof Error) {
    return { message: err.message || defaultMsg }
  }
  return { message: defaultMsg }
}

/**
 * Probes a failed inline preview/media URL to surface the exact backend error reason
 * (e.g., 404 missing blob, 503 missing CJK font, 403 expired token, 422 quarantined,
 * or 200 unsupported browser media codec) instead of an opaque load error.
 */
export async function diagnoseStreamFailure(
  url: string,
  signal?: AbortSignal,
): Promise<string | null> {
  if (!url || typeof fetch !== 'function') return null
  try {
    const res = await fetch(url, {
      method: 'GET',
      credentials: 'include',
      headers: {
        Accept: 'application/json, */*;q=0.1',
        'Accept-Language': getActiveLocale(),
        Range: 'bytes=0-0',
      },
      signal,
    })
    if (res.ok || res.status === 206) {
      try {
        await res.body?.cancel()
      } catch {
        // Ignore stream cancellation error
      }
      const ct = (res.headers.get('content-type') ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
      console.warn('[Kanri Preview Diagnostic] Stream returned OK but browser failed to decode', {
        url,
        status: res.status,
        contentType: ct,
      })
      return i18next.t('viewer.unsupportedBrowserCodec', {
        ns: 'kanri',
        contentType: ct || 'unknown',
        defaultValue:
          'The file was fetched successfully, but your browser cannot decode this format ({{contentType}}). Download the original file to open it locally.',
      })
    }
    const ct = (res.headers.get('content-type') ?? '').toLowerCase()
    if (ct.includes('application/json')) {
      const parsed = (await res.json()) as ApiErrorBody
      const apiErr = parsed?.error
      if (apiErr?.message) {
        console.warn('[Kanri Preview Diagnostic]', {
          url,
          status: res.status,
          code: apiErr.code,
          message: apiErr.message,
        })
        return apiErr.message
      }
    }
    console.warn('[Kanri Preview Diagnostic] Stream HTTP error', {
      url,
      status: res.status,
    })
    if (res.status === 404) {
      return i18next.t('viewer.previewNotFound', {
        ns: 'kanri',
        defaultValue: 'File content was not found in storage (HTTP 404). Re-uploading the file can restore missing objects.',
      })
    }
    if (res.status === 403) {
      return i18next.t('viewer.streamDenied', {
        ns: 'kanri',
        defaultValue: 'The preview link expired or access was denied.',
      })
    }
    return `HTTP ${res.status}`
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return null
    console.warn('[Kanri Preview Diagnostic] Probe failed', { url, err })
    return null
  }
}

export function isConflictError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.status === 409
}

export function isNotFoundError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.status === 404
}

export function isForbiddenError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.status === 403
}

export function isUnauthorizedError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.status === 401
}

export function isStepUpRequiredError(err: unknown): err is KanriApiError {
  return (
    err instanceof KanriApiError &&
    err.status === 403 &&
    (err.code === 'spaces.step_up_required' || err.code === 'acl.step_up_required')
  )
}

export function isNodeLockedError(err: unknown): err is KanriApiError {
  return (
    err instanceof KanriApiError &&
    (err.status === 423 ||
      err.code === 'spaces.node_locked' ||
      err.code === 'locks.conflict' ||
      err.code === 'collab.lock_conflict')
  )
}

export function isApprovalRequiredError(err: unknown): err is KanriApiError {
  return (
    err instanceof KanriApiError &&
    (err.code === 'spaces.approval_required' || err.code === 'collab.approval_required')
  )
}

export function isQuotaExceededError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && (err.status === 507 || err.code === 'spaces.quota_exceeded')
}

export function isLegalHoldError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.code === 'spaces.legal_hold_active'
}

export function isWormProtectedError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.code === 'spaces.worm_protected'
}
