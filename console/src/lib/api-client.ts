import i18next from './i18n'
import axios, { AxiosError, type AxiosRequestConfig } from 'axios'

export interface PageMeta {
  page: number
  pageSize: number
  total: number
  hasMore: boolean
  nextCursor?: string
}

export class KanriAdminError extends Error {
  status: number
  code: string
  requestId?: string
  params?: Record<string, unknown>
  usedBearerToken?: boolean

  constructor(
    status: number,
    code: string,
    message: string,
    requestId?: string,
    params?: Record<string, unknown>,
    usedBearerToken?: boolean,
  ) {
    super(message)
    this.name = 'KanriAdminError'
    this.status = status
    this.code = code
    this.requestId = requestId
    this.params = params
    this.usedBearerToken = usedBearerToken
  }
}

export function getConsoleLocale(): string {
  if (typeof window === 'undefined') return 'zh-Hans'
  return window.localStorage.getItem('kanri-console-locale') || i18next.language || 'zh-Hans'
}

export const http = axios.create({
  withCredentials: true,
  headers: {
    Accept: 'application/json',
  },
})

http.interceptors.request.use((config) => {
  config.headers['Accept-Language'] = getConsoleLocale()
  config.headers['X-Kanri-Surface'] = 'console'
  return config
})

let api401Handler: ((usedBearerToken: boolean) => void) | null = null

export function registerApi401Handler(handler: (usedBearerToken: boolean) => void) {
  api401Handler = handler
}

export function parseAdminError(err: unknown, fallback?: string): KanriAdminError {
  const defaultFallback = fallback || i18next.t('common.error', { defaultValue: 'Request failed' })
  if (err instanceof KanriAdminError) return err
  if (err instanceof AxiosError) {
    const status = err.response?.status ?? 0
    const body = err.response?.data as
      | { error?: { code?: string; message?: string; requestId?: string; params?: Record<string, unknown> } }
      | undefined
    const code = body?.error?.code || `http.${status}`
    const msg = body?.error?.message || err.message || defaultFallback
    return new KanriAdminError(status, code, msg, body?.error?.requestId, body?.error?.params)
  }
  if (err instanceof Error) return new KanriAdminError(0, 'client.error', err.message)
  return new KanriAdminError(0, 'unknown', defaultFallback)
}

export async function apiRequestWithMeta<T>(
  config: AxiosRequestConfig & { bearerToken?: string },
): Promise<{ data: T; page?: PageMeta }> {
  try {
    const { bearerToken, headers, ...rest } = config
    const reqHeaders: Record<string, string> = {
      ...(headers as Record<string, string> | undefined),
    }
    if (bearerToken) {
      reqHeaders['Authorization'] = `Bearer ${bearerToken}`
    }
    const res = await http.request({
      ...rest,
      headers: reqHeaders,
    })
    if (res.status === 204) {
      return { data: undefined as T }
    }
    const payload = res.data
    if (payload && typeof payload === 'object' && 'data' in payload) {
      return {
        data: payload.data as T,
        page: payload.meta?.page as PageMeta | undefined,
      }
    }
    return { data: payload as T }
  } catch (err) {
    const parsed = parseAdminError(err)
    const usedBearer = Boolean(config.bearerToken?.trim())
    if (usedBearer) {
      parsed.usedBearerToken = true
    }
    if (parsed.status === 401) {
      api401Handler?.(usedBearer)
    }
    throw parsed
  }
}

export async function apiRequest<T>(
  config: AxiosRequestConfig & { bearerToken?: string },
): Promise<T> {
  const { data } = await apiRequestWithMeta<T>(config)
  return data
}

export function unwrapList<T>(payload: T[] | { items?: T[] } | null | undefined): T[] {
  if (!payload) return []
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload.items)) return payload.items
  return []
}
