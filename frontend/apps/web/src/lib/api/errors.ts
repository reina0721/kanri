import i18next from '@/i18n'
import { KanriApiError } from './client'

const ERROR_CODE_MAP: Record<string, string> = {
  'spaces.node_locked': 'errors.nodeLocked',
  'locks.conflict': 'errors.nodeLocked',
  'spaces.approval_required': 'errors.approvalRequired',
  'spaces.quota_exceeded': 'errors.quotaExceeded',
  'dlp.download_ip_denied': 'errors.downloadIpDenied',
  'shares.public_disabled': 'errors.publicSharesDisabled',
  'spaces.legal_hold_active': 'errors.legalHoldActive',
  'spaces.worm_protected': 'errors.wormProtected',
  'spaces.batch_limit_exceeded': 'errors.batchLimitExceeded',
  'spaces.zip_limit_exceeded': 'errors.zipLimitExceeded',
  'approvals.self_approval_denied': 'errors.selfApprovalDenied',
  'approvals.already_decided': 'errors.approvalAlreadyDecided',
  'spaces.create_forbidden': 'errors.spaceCreateForbidden',
  'spaces.user_quota_exceeded': 'errors.spaceUserQuotaExceeded',
  'accounts.account_deleted': 'errors.accountDeleted',
  'auth.account_deleted': 'errors.accountDeleted',
  'accounts.account_banned': 'errors.accountBanned',
  'accounts.account_locked': 'errors.accountLocked',
  'accounts.account_deactivating': 'errors.accountDeactivating',
  'accounts.account_memorialized': 'errors.accountMemorialized',
  'accounts.password_change_required': 'errors.passwordChangeRequired',
  'accounts.password_unchanged': 'errors.passwordUnchanged',
  'accounts.password_policy_failed': 'errors.passwordPolicyFailed',
  'feedback.disabled': 'errors.feedbackDisabled',
  'feedback.rate_limited': 'errors.feedbackRateLimited',
  'feedback.closed': 'errors.feedbackClosed',
  'collab.lock_conflict': 'errors.collabLockConflict',
  'collab.retention_blocked': 'errors.collabRetentionBlocked',
  'collab.disabled': 'errors.collabDisabled',
  'collab.room_full': 'errors.collabRoomFull',
  'collab.invalid_ticket': 'errors.collabInvalidTicket',
  'collab.approval_required': 'errors.collabApprovalRequired',
  'collab.version_conflict': 'errors.collabVersionConflict',
  'collab.unavailable': 'errors.collabUnavailable',
  'spaces.version_conflict': 'errors.versionConflict',
  'spaces.name_conflict': 'errors.nameConflict',
  'spaces.sync_conflict': 'errors.syncConflict',
  'bitable.version_conflict': 'errors.versionConflict',
  'forms.version_conflict': 'errors.versionConflict',
  'spaces.idempotency_mismatch': 'errors.idempotencyMismatch',
}

const VERSION_CONFLICT_CODES = new Set([
  'spaces.version_conflict',
  'spaces.sync_conflict',
  'bitable.version_conflict',
  'forms.version_conflict',
  'collab.version_conflict',
])

export interface VersionConflictInfo {
  code: string
  currentVersionNo?: number
  expectedVersionNo?: number
  currentContent?: unknown
  currentUpdatedBy?: string
  currentUpdatedAt?: string
  sameActor?: boolean
}

export function isVersionConflictError(err: unknown): err is KanriApiError {
  if (!(err instanceof KanriApiError)) return false
  if (VERSION_CONFLICT_CODES.has(err.code)) return true
  return err.status === 409 && err.code.endsWith('.version_conflict')
}

export function isNameConflictError(err: unknown): err is KanriApiError {
  if (!(err instanceof KanriApiError)) return false
  return err.code === 'spaces.name_conflict' || (err.status === 409 && err.code.endsWith('.name_conflict'))
}

function readOptionalNumber(obj: Record<string, unknown>, keys: string[]): number | undefined {
  for (const key of keys) {
    const val = obj[key]
    if (typeof val === 'number' && Number.isFinite(val)) return val
    if (typeof val === 'string' && val.trim() !== '') {
      const parsed = Number(val)
      if (Number.isFinite(parsed)) return parsed
    }
  }
  return undefined
}

function readOptionalString(obj: Record<string, unknown>, keys: string[]): string | undefined {
  for (const key of keys) {
    const val = obj[key]
    if (typeof val === 'string' && val.length > 0) return val
  }
  return undefined
}

export function extractVersionConflictInfo(err: unknown): VersionConflictInfo | null {
  if (!isVersionConflictError(err)) return null
  const params = err.params && typeof err.params === 'object' ? err.params : {}
  const currentVersionNo = readOptionalNumber(params, [
    'currentVersionNo',
    'currentVersion',
    'latestVersionNo',
    'serverVersionNo',
    'versionNo',
  ])
  const expectedVersionNo = readOptionalNumber(params, ['expectedVersionNo', 'baseVersionNo'])
  const currentContent =
    'currentContent' in params
      ? params.currentContent
      : 'latestContent' in params
        ? params.latestContent
        : undefined
  const currentUpdatedBy = readOptionalString(params, [
    'currentUpdatedByName',
    'currentUpdatedBy',
    'updatedByName',
    'updatedBy',
  ])
  const currentUpdatedAt = readOptionalString(params, ['currentUpdatedAt', 'updatedAt'])
  const sameActor = typeof params.sameActor === 'boolean' ? params.sameActor : undefined

  return {
    code: err.code,
    currentVersionNo,
    expectedVersionNo,
    currentContent,
    currentUpdatedBy,
    currentUpdatedAt,
    sameActor,
  }
}

export function mapApiError(
  err: unknown,
  fallback?: string,
): { message: string; code?: string; status?: number } {
  const defaultMsg =
    fallback || i18next.t('common.unknownError', { ns: 'kanri', defaultValue: 'Request failed' })

  if (err instanceof KanriApiError) {
    const i18nKey = ERROR_CODE_MAP[err.code]
    const mapped = i18nKey
      ? i18next.t(i18nKey, { ns: 'kanri', defaultValue: err.message || defaultMsg })
      : err.message || defaultMsg
    return {
      message: mapped,
      code: err.code,
      status: err.status,
    }
  }
  if (err instanceof Error) {
    return { message: err.message || defaultMsg }
  }
  return { message: defaultMsg }
}

export function isBrowserInsecureForSecureCookie(): boolean {
  if (typeof window === 'undefined') return false
  const proto = window.location.protocol
  const host = window.location.hostname
  return proto === 'http:' && host !== 'localhost' && host !== '127.0.0.1' && host !== '[::1]'
}

export function shouldWarnInsecureHttpSession(sessionCookieSecure: boolean): boolean {
  return sessionCookieSecure && isBrowserInsecureForSecureCookie()
}

export function isSessionCookieRejectedError(err: unknown): boolean {
  return err instanceof KanriApiError && err.status === 401
}
