import i18next from '@/lib/i18n'
import { KanriApiError } from './client'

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
    return {
      message: err.message || defaultMsg,
      code: err.code,
      status: err.status,
    }
  }
  if (err instanceof Error) {
    return { message: err.message || defaultMsg }
  }
  return { message: defaultMsg }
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
  return err instanceof KanriApiError && (err.status === 423 || err.code === 'spaces.node_locked')
}

export function isApprovalRequiredError(err: unknown): err is KanriApiError {
  return err instanceof KanriApiError && err.code === 'spaces.approval_required'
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
