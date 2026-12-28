import createClient from 'openapi-fetch'
import type { paths } from '@kanri/contracts-sdk/generated'
import { LOCALE_STORAGE_KEY } from '@/i18n'
import type { PageMeta } from './types'

export interface ApiErrorBody {
  error?: {
    code?: string
    message?: string
    params?: Record<string, unknown>
    details?: Array<{ field?: string; message?: string; code?: string }>
    requestId?: string
  }
}

export class KanriApiError extends Error {
  status: number
  code: string
  params?: Record<string, unknown>
  details?: Array<{ field?: string; message?: string; code?: string }>
  requestId?: string

  constructor(
    status: number,
    code: string,
    message: string,
    params?: Record<string, unknown>,
    details?: Array<{ field?: string; message?: string; code?: string }>,
    requestId?: string,
  ) {
    super(message)
    this.name = 'KanriApiError'
    this.status = status
    this.code = code
    this.params = params
    this.details = details
    this.requestId = requestId
  }
}

export type QueryParamValue = string | number | boolean | string[] | undefined | null

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  signal?: AbortSignal
  headers?: Record<string, string>
  query?: Record<string, QueryParamValue>
  timeoutMs?: number
}

type StepUpHandler = (err: KanriApiError) => Promise<boolean>
type SessionInvalidatedHandler = (err: KanriApiError) => void

let stepUpHandler: StepUpHandler | null = null
let stepUpInFlight: Promise<boolean> | null = null
const sessionInvalidatedListeners = new Set<SessionInvalidatedHandler>()

export function registerStepUpHandler(handler: StepUpHandler | null): void {
  stepUpHandler = handler
}

export function registerSessionInvalidatedHandler(
  handler: SessionInvalidatedHandler,
): () => void {
  sessionInvalidatedListeners.add(handler)
  return () => {
    sessionInvalidatedListeners.delete(handler)
  }
}

export function getActiveLocale(): string {
  if (typeof window === 'undefined') return 'zh-Hans'
  try {
    const stored = window.localStorage.getItem(LOCALE_STORAGE_KEY)
    if (stored) return stored
  } catch {
    // ignore
  }
  return document.documentElement.lang || 'zh-Hans'
}

export function resolveApiUrl(path: string): string {
  if (!path) return path
  if (/^https?:\/\//i.test(path) || path.startsWith('blob:') || path.startsWith('data:')) {
    return path
  }
  return path.startsWith('/') ? path : `/${path}`
}

function buildUrl(path: string, query?: Record<string, QueryParamValue>): string {
  const base = resolveApiUrl(path)
  if (!query) return base
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (Array.isArray(v)) {
      for (const item of v) {
        if (item !== undefined && item !== null && item !== '') {
          params.append(k, String(item))
        }
      }
    } else if (v !== undefined && v !== null && v !== '') {
      params.set(k, String(v))
    }
  }
  const qs = params.toString()
  if (!qs) return base
  return `${base}${base.includes('?') ? '&' : '?'}${qs}`
}

/**
 * Strongly-typed OpenAPI fetch client bound to backend/extensions/catalog/serverfull/openapi.generated.json.
 */
export const openapiClient = createClient<paths>({
  baseUrl: '',
  credentials: 'include',
})

export function isStepUpCode(status: number, code: string): boolean {
  return (
    status === 403 &&
    (code.includes('step_up') ||
      code === 'spaces.step_up_required' ||
      code === 'acl.step_up_required')
  )
}

async function executeRequest<T>(
  path: string,
  options: RequestOptions = {},
  isRetry = false,
): Promise<{ data: T; page?: PageMeta }> {
  const method = options.method ?? 'GET'
  const url = buildUrl(path, options.query)
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'Accept-Language': getActiveLocale(),
    'X-Client-Platform': 'web',
    ...(options.headers ?? {}),
  }

  let body: BodyInit | undefined
  if (options.body !== undefined) {
    if (typeof FormData !== 'undefined' && options.body instanceof FormData) {
      body = options.body
    } else if (typeof Blob !== 'undefined' && options.body instanceof Blob) {
      body = options.body
    } else if (typeof options.body === 'string') {
      headers['Content-Type'] = headers['Content-Type'] ?? 'text/plain;charset=utf-8'
      body = options.body
    } else {
      headers['Content-Type'] = headers['Content-Type'] ?? 'application/json'
      body = JSON.stringify(options.body)
    }
  }

  const timeoutMs = options.timeoutMs ?? 20_000
  const controller = new AbortController()
  let timedOut = false
  const onExternalAbort = () => controller.abort()
  if (options.signal) {
    if (options.signal.aborted) controller.abort()
    else options.signal.addEventListener('abort', onExternalAbort, { once: true })
  }
  const timer =
    timeoutMs > 0 && typeof setTimeout !== 'undefined'
      ? setTimeout(() => {
          timedOut = true
          controller.abort()
        }, timeoutMs)
      : null

  let res: Response
  try {
    res = await fetch(url, {
      method,
      headers,
      body,
      credentials: 'include',
      cache: 'no-store',
      signal: controller.signal,
    })
  } catch (err) {
    if (timedOut && !options.signal?.aborted) {
      throw new KanriApiError(504, 'http.timeout', 'Request timed out')
    }
    throw err
  } finally {
    if (timer) clearTimeout(timer)
    options.signal?.removeEventListener('abort', onExternalAbort)
  }

  if (res.status === 204) {
    return { data: undefined as T }
  }

  const contentType = (res.headers.get('content-type') ?? '').toLowerCase()
  const isJson = contentType.includes('application/json')
  let parsed: Record<string, unknown> | null = null
  if (isJson) {
    try {
      parsed = (await res.json()) as Record<string, unknown>
    } catch {
      parsed = null
    }
  }

  if (!res.ok) {
    const errObj = (parsed as ApiErrorBody | null)?.error
    const code = typeof errObj?.code === 'string' ? errObj.code : `http.${res.status}`
    const message =
      typeof errObj?.message === 'string' ? errObj.message : res.statusText || 'Request failed'
    const apiError = new KanriApiError(
      res.status,
      code,
      message,
      errObj?.params,
      errObj?.details,
      errObj?.requestId,
    )

    // Singleflight Step-Up 2FA replay
    if (isStepUpCode(res.status, code) && !isRetry && stepUpHandler) {
      if (!stepUpInFlight) {
        stepUpInFlight = stepUpHandler(apiError).finally(() => {
          stepUpInFlight = null
        })
      }
      const verified = await stepUpInFlight
      if (verified) {
        return executeRequest<T>(path, options, true)
      }
    }

    // Notify session store on auth invalidation (ignore login/auth endpoints themselves
    // and resource-level passcode errors like password-protected forms or shares)
    const isResourcePasscodeError =
      code === 'forms.invalid_password' ||
      code === 'shares.invalid_password' ||
      code.endsWith('.invalid_password')
    if (
      !path.startsWith('/api/v1/auth/') &&
      !isResourcePasscodeError &&
      (res.status === 401 ||
        code === 'auth.session_revoked' ||
        code === 'accounts.account_deleted' ||
        code === 'accounts.account_banned')
    ) {
      for (const listener of sessionInvalidatedListeners) {
        try {
          listener(apiError)
        } catch {
          // ignore listener errors
        }
      }
    }

    throw apiError
  }

  if (parsed && 'data' in parsed) {
    const meta = parsed.meta as { page?: PageMeta } | undefined
    return {
      data: parsed.data as T,
      page: meta?.page,
    }
  }

  if (parsed !== null) {
    return { data: parsed as unknown as T }
  }

  const text = await res.text()
  return { data: text as unknown as T }
}

export async function apiRequest<T>(path: string, options?: RequestOptions): Promise<T> {
  const res = await executeRequest<T>(path, options)
  return res.data
}

export async function apiRequestWithMeta<T>(
  path: string,
  options?: RequestOptions,
): Promise<{ data: T; page?: PageMeta }> {
  return executeRequest<T>(path, options)
}

export function unwrapList<T>(input: T[] | { items?: T[] } | null | undefined): T[] {
  if (!input) return []
  if (Array.isArray(input)) return input
  return Array.isArray(input.items) ? input.items : []
}
