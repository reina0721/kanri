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
  const { method = 'GET', body, signal, headers = {}, query } = options
  const url = buildUrl(path, query)

  const reqHeaders: Record<string, string> = {
    Accept: 'application/json',
    'Accept-Language': getActiveLocale(),
    ...headers,
  }
  let reqBody: BodyInit | undefined
  if (body !== undefined) {
    if (body instanceof FormData || body instanceof Blob || body instanceof ArrayBuffer) {
      reqBody = body
    } else {
      reqHeaders['Content-Type'] = 'application/json'
      reqBody = JSON.stringify(body)
    }
  }

  const res = await fetch(url, {
    method,
    credentials: 'include',
    headers: reqHeaders,
    body: reqBody,
    signal,
  })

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
