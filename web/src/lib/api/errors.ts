import { KanriApiError } from './client'

export function mapApiError(
  err: unknown,
  fallback = '操作失败，请稍后重试',
): { message: string; code?: string; status?: number } {
  if (err instanceof KanriApiError) {
    return {
      message: err.message || fallback,
      code: err.code,
      status: err.status,
    }
  }
  if (err instanceof Error) {
    return { message: err.message || fallback }
  }
  return { message: fallback }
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
