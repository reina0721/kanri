import { issueRealtimeTicket } from '@/lib/api/workspace'

export type RealtimeStatus = 'idle' | 'connecting' | 'ws' | 'sse' | 'reconnecting'

export interface RealtimeMessage {
  type: string
  spaceId?: string
  nodeId?: string
  payload: Record<string, unknown>
  receivedAt: number
}

type RealtimeListener = (msg: RealtimeMessage) => void
type StatusListener = (status: RealtimeStatus) => void

function buildRealtimeEndpoint(
  kind: 'ws' | 'sse',
  ticket: string,
  baseOverride?: string,
): string {
  const path = kind === 'ws' ? '/api/v1/realtime/ws' : '/api/v1/realtime/sse'
  const qs = `?ticket=${encodeURIComponent(ticket)}`
  if (baseOverride && baseOverride.trim()) {
    const clean = baseOverride.trim().replace(/\/+$/, '')
    if (kind === 'ws') {
      const wsBase = clean.replace(/^http:/i, 'ws:').replace(/^https:/i, 'wss:')
      return `${wsBase}${path}${qs}`
    }
    return `${clean}${path}${qs}`
  }
  if (typeof window === 'undefined') return `${path}${qs}`
  if (kind === 'ws') {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    return `${proto}//${window.location.host}${path}${qs}`
  }
  return `${path}${qs}`
}

export class KanriRealtimeClient {
  private ws: WebSocket | null = null
  private es: EventSource | null = null
  private stopped = true
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private backoffMs = 1500
  private sseFallbackUntil = 0
  private activeSpaceId: string | null = null
  private baseOverride = ''
  private enabled = true
  private status: RealtimeStatus = 'idle'
  private readonly listeners = new Set<RealtimeListener>()
  private readonly statusListeners = new Set<StatusListener>()

  subscribe(listener: RealtimeListener): () => void {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  subscribeStatus(listener: StatusListener): () => void {
    this.statusListeners.add(listener)
    listener(this.status)
    return () => {
      this.statusListeners.delete(listener)
    }
  }

  private setStatus(next: RealtimeStatus): void {
    if (this.status === next) return
    this.status = next
    for (const fn of this.statusListeners) {
      fn(next)
    }
  }

  configure(opts: { enabled: boolean; baseUrl?: string }): void {
    this.enabled = opts.enabled
    this.baseOverride = opts.baseUrl || ''
    if (!opts.enabled) {
      this.stop()
    }
  }

  setSpace(spaceId: string | null): void {
    if (this.activeSpaceId === spaceId) return
    const prev = this.activeSpaceId
    this.activeSpaceId = spaceId
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      if (prev) {
        try {
          this.ws.send(JSON.stringify({ type: 'unsubscribe', channel: `space:${prev}` }))
        } catch {
          // ignore
        }
      }
      if (spaceId) {
        try {
          this.ws.send(JSON.stringify({ type: 'subscribe', channel: `space:${spaceId}` }))
        } catch {
          // ignore
        }
      }
    }
  }

  start(): void {
    if (!this.enabled || typeof window === 'undefined') return
    if (!this.stopped) return
    this.stopped = false
    void this.connect()
  }

  stop(): void {
    this.stopped = true
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    this.cleanupTransports()
    this.setStatus('idle')
  }

  private cleanupTransports(): void {
    if (this.ws) {
      this.ws.onopen = null
      this.ws.onmessage = null
      this.ws.onerror = null
      this.ws.onclose = null
      try {
        this.ws.close()
      } catch {
        // ignore
      }
      this.ws = null
    }
    if (this.es) {
      this.es.onopen = null
      this.es.onmessage = null
      this.es.onerror = null
      try {
        this.es.close()
      } catch {
        // ignore
      }
      this.es = null
    }
  }

  private scheduleReconnect(): void {
    if (this.stopped || !this.enabled) return
    if (this.reconnectTimer) return
    this.setStatus('reconnecting')
    const delay = this.backoffMs
    this.backoffMs = Math.min(30_000, Math.round(this.backoffMs * 1.6))
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      void this.connect()
    }, delay)
  }

  private handleRawPayload(raw: string): void {
    let parsed: Record<string, unknown>
    try {
      parsed = JSON.parse(raw) as Record<string, unknown>
    } catch {
      return
    }
    const eventType =
      (typeof parsed.type === 'string' && parsed.type) ||
      (typeof parsed.event === 'string' && parsed.event) ||
      ''
    if (!eventType || eventType === 'ping' || eventType === 'pong' || eventType === 'heartbeat') {
      return
    }
    const dataObj =
      parsed.data && typeof parsed.data === 'object'
        ? (parsed.data as Record<string, unknown>)
        : parsed.payload && typeof parsed.payload === 'object'
          ? (parsed.payload as Record<string, unknown>)
          : parsed

    const spaceId =
      typeof dataObj.spaceId === 'string'
        ? dataObj.spaceId
        : typeof parsed.spaceId === 'string'
          ? parsed.spaceId
          : undefined
    const nodeId =
      typeof dataObj.nodeId === 'string'
        ? dataObj.nodeId
        : typeof parsed.nodeId === 'string'
          ? parsed.nodeId
          : undefined

    const msg: RealtimeMessage = {
      type: eventType,
      spaceId,
      nodeId,
      payload: dataObj,
      receivedAt: Date.now(),
    }
    for (const fn of this.listeners) {
      try {
        fn(msg)
      } catch {
        // ignore listener errors
      }
    }
  }

  private async connect(): Promise<void> {
    if (this.stopped || !this.enabled) return
    this.cleanupTransports()
    this.setStatus('connecting')

    const channels = this.activeSpaceId ? [`space:${this.activeSpaceId}`] : undefined
    let ticket: string
    try {
      const grant = await issueRealtimeTicket(channels)
      ticket = grant.ticket
    } catch {
      this.scheduleReconnect()
      return
    }
    if (this.stopped) return

    const tryWS = Date.now() >= this.sseFallbackUntil && typeof WebSocket !== 'undefined'
    if (tryWS) {
      const url = buildRealtimeEndpoint('ws', ticket, this.baseOverride)
      let opened = false
      const ws = new WebSocket(url)
      this.ws = ws

      ws.onopen = () => {
        opened = true
        this.backoffMs = 1500
        this.sseFallbackUntil = 0
        this.setStatus('ws')
      }
      ws.onmessage = (ev) => {
        if (typeof ev.data === 'string') {
          this.handleRawPayload(ev.data)
        }
      }
      ws.onerror = () => {
        if (!opened) {
          this.sseFallbackUntil = Date.now() + 60_000
        }
      }
      ws.onclose = () => {
        if (this.stopped) return
        if (!opened) {
          this.sseFallbackUntil = Date.now() + 60_000
          void this.connect()
          return
        }
        this.scheduleReconnect()
      }
      return
    }

    if (typeof EventSource !== 'undefined') {
      const url = buildRealtimeEndpoint('sse', ticket, this.baseOverride)
      const es = new EventSource(url, { withCredentials: true })
      this.es = es
      es.onopen = () => {
        this.backoffMs = 1500
        this.setStatus('sse')
      }
      es.onmessage = (ev) => {
        if (typeof ev.data === 'string') {
          this.handleRawPayload(ev.data)
        }
      }
      es.onerror = () => {
        this.cleanupTransports()
        this.scheduleReconnect()
      }
    }
  }
}

export const realtimeClient = new KanriRealtimeClient()
