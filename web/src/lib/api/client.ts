import { API_BASE_URL } from '@/lib/config'

export interface PageMeta {
  page: number
  pageSize: number
  total: number
  hasMore: boolean
  nextCursor?: string
}

export interface ApiEnvelope<T> {
  data: T
  meta?: {
    page?: PageMeta
  }
}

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
  /** Per-attempt timeout in milliseconds; defaults to 20000ms for non-binary calls. Pass 0 to disable. */
  timeoutMs?: number
}

const DEFAULT_API_TIMEOUT_MS = 20_000
const TRANSIENT_GET_RETRY_DELAY_MS = 300
const RETRYABLE_GATEWAY_STATUSES = new Set([502, 503, 504])

function isTransientNetworkError(err: unknown): boolean {
  if (!(err instanceof TypeError)) return false
  const msg = err.message.toLowerCase()
  // Never retry deterministic URL parsing / invalid request construction errors (e.g. jsdom relative URLs)
  if (msg.includes('failed to parse url') || msg.includes('invalid url')) {
    return false
  }
  return true
}

function isAbortError(err: unknown): boolean {
  return (
    (err instanceof DOMException && err.name === 'AbortError') ||
    (err instanceof Error && err.name === 'AbortError')
  )
}

function sleepAbortable(ms: number, signal?: AbortSignal): Promise<void> {
  if (signal?.aborted) {
    return Promise.reject(new DOMException('The operation was aborted.', 'AbortError'))
  }
  return new Promise((resolve, reject) => {
    const timer = window.setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    const onAbort = () => {
      window.clearTimeout(timer)
      reject(new DOMException('The operation was aborted.', 'AbortError'))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

async function fetchWithTimeout(
  url: string,
  init: RequestInit,
  timeoutMs: number,
  externalSignal?: AbortSignal,
): Promise<Response> {
  if (timeoutMs <= 0) {
    return fetch(url, { ...init, signal: externalSignal })
  }
  const controller = new AbortController()
  let timedOut = false
  const onExternalAbort = () => controller.abort()
  if (externalSignal) {
    if (externalSignal.aborted) {
      controller.abort()
    } else {
      externalSignal.addEventListener('abort', onExternalAbort, { once: true })
    }
  }
  const timer = window.setTimeout(() => {
    timedOut = true
    controller.abort()
  }, timeoutMs)
  try {
    return await fetch(url, { ...init, signal: controller.signal })
  } catch (err) {
    if (timedOut && !externalSignal?.aborted) {
      throw new KanriApiError(504, 'http.timeout', 'Request timed out')
    }
    throw err
  } finally {
    window.clearTimeout(timer)
    externalSignal?.removeEventListener('abort', onExternalAbort)
  }
}

export function getActiveLocale(): string {
  if (typeof window === 'undefined') return 'zh-Hans'
  const stored = window.localStorage.getItem('kanri-locale')
  if (stored) return stored
  const docLang = document.documentElement.lang
  return docLang || 'zh-Hans'
}

export function resolveApiUrl(path: string): string {
  if (!path) return path
  if (/^https?:\/\//i.test(path) || path.startsWith('blob:') || path.startsWith('data:')) {
    return path
  }
  if (!API_BASE_URL) return path
  if (path.startsWith(API_BASE_URL + '/') || path === API_BASE_URL) return path
  return `${API_BASE_URL}${path.startsWith('/') ? path : `/${path}`}`
}

function buildUrl(
  path: string,
  query?: Record<string, QueryParamValue>,
): string {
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
  return base.includes('?') ? `${base}&${qs}` : `${base}?${qs}`
}

type SessionInvalidatedListener = (err: KanriApiError) => void
let onSessionInvalidated: SessionInvalidatedListener | null = null

export function registerSessionInvalidatedHandler(listener: SessionInvalidatedListener | null): void {
  onSessionInvalidated = listener
}

const SESSION_TERMINATING_CODES = new Set([
  'auth.account_deleted',
  'accounts.account_deleted',
  'accounts.account_banned',
  'auth.session_revoked',
])

export async function apiRequestWithMeta<T>(
  path: string,
  options: RequestOptions = {},
): Promise<{ data: T; page?: PageMeta }> {
  const { method = 'GET', body, signal, headers = {}, query, timeoutMs } = options
  const url = buildUrl(path, query)

  const reqHeaders: Record<string, string> = {
    Accept: 'application/json',
    'Accept-Language': getActiveLocale(),
    ...headers,
  }
  let reqBody: BodyInit | undefined
  const isBinaryUpload =
    body instanceof FormData || body instanceof Blob || body instanceof ArrayBuffer
  if (body !== undefined) {
    if (isBinaryUpload) {
      reqBody = body
    } else {
      reqHeaders['Content-Type'] = 'application/json'
      reqBody = JSON.stringify(body)
    }
  }

  const effectiveTimeoutMs =
    timeoutMs !== undefined ? timeoutMs : isBinaryUpload ? 0 : DEFAULT_API_TIMEOUT_MS
  const maxAttempts = method === 'GET' ? 2 : 1

  let res: Response | null = null
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    try {
      const candidate = await fetchWithTimeout(
        url,
        {
          method,
          credentials: 'include',
          headers: reqHeaders,
          body: reqBody,
        },
        effectiveTimeoutMs,
        signal,
      )
      if (
        attempt < maxAttempts &&
        RETRYABLE_GATEWAY_STATUSES.has(candidate.status) &&
        !signal?.aborted
      ) {
        // Consume body before retrying to release the underlying connection cleanly.
        await candidate.text().catch(() => {})
        await sleepAbortable(TRANSIENT_GET_RETRY_DELAY_MS, signal)
        continue
      }
      res = candidate
      break
    } catch (err) {
      if (signal?.aborted || isAbortError(err)) {
        throw err
      }
      const isRetryableErr =
        isTransientNetworkError(err) ||
        (err instanceof KanriApiError && RETRYABLE_GATEWAY_STATUSES.has(err.status))
      if (attempt < maxAttempts && isRetryableErr) {
        await sleepAbortable(TRANSIENT_GET_RETRY_DELAY_MS, signal)
        continue
      }
      throw err
    }
  }

  if (!res) {
    throw new KanriApiError(502, 'http.502', 'Bad Gateway')
  }

  if (res.status === 204) {
    return { data: undefined as T }
  }

  const text = await res.text()
  let parsed: unknown = null
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = text
    }
  }

  if (!res.ok) {
    const errBody = (parsed && typeof parsed === 'object' ? parsed : {}) as ApiErrorBody
    const err = errBody.error
    const apiErr = new KanriApiError(
      res.status,
      err?.code || `http.${res.status}`,
      err?.message || res.statusText || `Request failed (${res.status})`,
      err?.params,
      err?.details,
      err?.requestId,
    )
    const isAuthEntryPath =
      path.startsWith('/api/v1/auth/login') ||
      path.startsWith('/api/v1/auth/register') ||
      path.startsWith('/api/v1/auth/password-change-required') ||
      path.startsWith('/api/v1/auth/session')
    if (
      onSessionInvalidated &&
      !isAuthEntryPath &&
      (res.status === 401 || SESSION_TERMINATING_CODES.has(apiErr.code))
    ) {
      onSessionInvalidated(apiErr)
    }
    throw apiErr
  }

  if (parsed && typeof parsed === 'object' && 'data' in parsed) {
    const env = parsed as ApiEnvelope<T>
    return { data: env.data, page: env.meta?.page }
  }

  return { data: parsed as T }
}

export async function apiRequest<T>(
  path: string,
  options: RequestOptions = {},
): Promise<T> {
  const { data } = await apiRequestWithMeta<T>(path, options)
  return data
}

export function unwrapList<T>(payload: T[] | { items?: T[] } | null | undefined): T[] {
  if (!payload) return []
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload.items)) return payload.items
  return []
}
