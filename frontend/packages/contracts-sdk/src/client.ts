import type { HostPorts } from '@kanri/host-ports'
import type { paths as OpenAPIPaths } from './generated/openapi.d.ts'

export type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export interface KanriApiErrorPayload {
  readonly code?: string
  readonly message?: string
  readonly details?: Record<string, unknown>
}

export class KanriApiError extends Error {
  readonly status: number
  readonly code: string
  readonly details?: Record<string, unknown>

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message)
    this.name = 'KanriApiError'
    this.status = status
    this.code = code
    this.details = details
  }
}

export interface CreateKanriClientOptions {
  readonly baseUrl?: string
  readonly ports: HostPorts
  readonly onStepUpRequired?: () => Promise<boolean>
}

export interface RequestOptions {
  readonly method?: HttpMethod
  readonly query?: Record<string, string | number | boolean | undefined>
  readonly body?: unknown
  readonly headers?: Record<string, string>
  readonly signal?: AbortSignal
}

export interface KanriClient {
  request<T>(path: string, options?: RequestOptions): Promise<T>
  get<T>(path: string, query?: RequestOptions['query'], signal?: AbortSignal): Promise<T>
  post<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T>
  put<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T>
  patch<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T>
  del<T>(path: string, options?: Omit<RequestOptions, 'method'>): Promise<T>
  readonly _openApiPaths?: OpenAPIPaths
}

function buildUrl(baseUrl: string, path: string, query?: RequestOptions['query']): string {
  const cleanBase = baseUrl.replace(/\/+$/, '')
  const cleanPath = path.startsWith('/') ? path : `/${path}`
  if (!query) return `${cleanBase}${cleanPath}`
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (v !== undefined && v !== null) {
      params.set(k, String(v))
    }
  }
  const qs = params.toString()
  return qs ? `${cleanBase}${cleanPath}?${qs}` : `${cleanBase}${cleanPath}`
}

export function createKanriClient(options: CreateKanriClientOptions): KanriClient {
  const baseUrl = options.baseUrl ?? ''
  let stepUpInFlight: Promise<boolean> | null = null

  async function execute<T>(path: string, reqOpts: RequestOptions = {}, isRetry = false): Promise<T> {
    const method = reqOpts.method ?? 'GET'
    const headers: Record<string, string> = {
      Accept: 'application/json',
      ...(reqOpts.headers ?? {}),
    }
    const platformHeader = options.ports.auth.getPlatformHeader()
    if (platformHeader) {
      headers['X-Client-Platform'] = platformHeader
    }
    if (options.ports.auth.tokenDelivery === 'bearer') {
      const snap = await options.ports.auth.readBearerSnapshot()
      if (snap?.accessToken) {
        headers.Authorization = `Bearer ${snap.accessToken}`
      }
    }

    let body: BodyInit | undefined
    if (reqOpts.body !== undefined) {
      if (typeof FormData !== 'undefined' && reqOpts.body instanceof FormData) {
        body = reqOpts.body
      } else if (typeof Blob !== 'undefined' && reqOpts.body instanceof Blob) {
        body = reqOpts.body
      } else {
        headers['Content-Type'] = headers['Content-Type'] ?? 'application/json'
        body = JSON.stringify(reqOpts.body)
      }
    }

    const res = await fetch(buildUrl(baseUrl, path, reqOpts.query), {
      method,
      headers,
      body,
      credentials: options.ports.auth.tokenDelivery === 'cookie' ? 'include' : 'omit',
      signal: reqOpts.signal,
    })

    if (res.status === 204) {
      return undefined as T
    }

    const contentType = res.headers.get('content-type') ?? ''
    const isJson = contentType.includes('application/json')
    const parsed = isJson ? ((await res.json()) as Record<string, unknown>) : null

    if (!res.ok) {
      const errObj = (parsed?.error as KanriApiErrorPayload | undefined) ?? (parsed as KanriApiErrorPayload | null)
      const code = typeof errObj?.code === 'string' ? errObj.code : `http.${res.status}`
      const message = typeof errObj?.message === 'string' ? errObj.message : res.statusText || 'Request failed'

      // Singleflight Step-Up 2FA in-place replay
      if (res.status === 403 && code.includes('step_up') && !isRetry && options.onStepUpRequired) {
        if (!stepUpInFlight) {
          stepUpInFlight = options.onStepUpRequired().finally(() => {
            stepUpInFlight = null
          })
        }
        const ok = await stepUpInFlight
        if (ok) {
          return execute<T>(path, reqOpts, true)
        }
      }

      throw new KanriApiError(res.status, code, message, errObj?.details)
    }

    if (parsed && 'data' in parsed && Object.keys(parsed).length <= 3) {
      return parsed.data as T
    }
    return (parsed ?? (await res.text())) as T
  }

  return {
    request: execute,
    get: (path, query, signal) => execute(path, { method: 'GET', query, signal }),
    post: (path, body, opts) => execute(path, { ...opts, method: 'POST', body }),
    put: (path, body, opts) => execute(path, { ...opts, method: 'PUT', body }),
    patch: (path, body, opts) => execute(path, { ...opts, method: 'PATCH', body }),
    del: (path, opts) => execute(path, { ...opts, method: 'DELETE' }),
  }
}
