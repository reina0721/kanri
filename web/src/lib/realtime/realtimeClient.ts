import { resolveApiUrl } from '@/lib/api/client'
import { issueRealtimeTicket } from '@/lib/api/realtime'
import { useRealtimeStore } from '@/stores/realtime'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'

interface RealtimeEnvelope {
  type?: string
  event?: string
  topic?: string
  spaceId?: string
  data?: {
    spaceId?: string
    eventType?: string
  }
}

function buildRealtimeEndpoint(kind: 'ws' | 'sse', ticket: string, baseOverride?: string): string {
  const path = kind === 'ws' ? '/api/v1/realtime/ws' : '/api/v1/realtime/sse'
  const qs = `ticket=${encodeURIComponent(ticket)}`
  const trimmed = baseOverride?.trim().replace(/\/+$/, '')
  if (trimmed) {
    if (kind === 'ws') {
      const wsBase = trimmed.replace(/^http:\/\//i, 'ws://').replace(/^https:\/\//i, 'wss://')
      return `${wsBase}${path}?${qs}`
    }
    return `${trimmed}${path}?${qs}`
  }
  const resolved = resolveApiUrl(`${path}?${qs}`)
  if (kind === 'ws') {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    if (resolved.startsWith('/')) {
      return `${proto}//${window.location.host}${resolved}`
    }
    return resolved.replace(/^http:\/\//i, 'ws://').replace(/^https:\/\//i, 'wss://')
  }
  return resolved
}

export class RealtimeClient {
  private stopped = false
  private ws: WebSocket | null = null
  private es: EventSource | null = null
  private reconnectTimer: number | null = null
  private backoffMs = 1500
  private preferSSE = false

  start() {
    this.stopped = false
    void this.connect()
  }

  stop() {
    this.stopped = true
    if (this.reconnectTimer !== null) {
      window.clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    this.cleanupTransports()
    useRealtimeStore.getState().setStatus('idle')
  }

  private cleanupTransports() {
    if (this.ws) {
      try {
        this.ws.onopen = null
        this.ws.onmessage = null
        this.ws.onerror = null
        this.ws.onclose = null
        this.ws.close()
      } catch {
        // ignore
      }
      this.ws = null
    }
    if (this.es) {
      try {
        this.es.close()
      } catch {
        // ignore
      }
      this.es = null
    }
  }

  private scheduleReconnect() {
    if (this.stopped) return
    useRealtimeStore.getState().setStatus('disconnected')
    const jitter = Math.round(Math.random() * 600)
    const delay = Math.min(30_000, this.backoffMs) + jitter
    this.backoffMs = Math.min(30_000, this.backoffMs * 2)
    this.reconnectTimer = window.setTimeout(() => {
      this.reconnectTimer = null
      void this.connect()
    }, delay)
  }

  private handleRawPayload(raw: string) {
    if (!raw || raw === 'ping' || raw === 'pong') return
    let parsed: RealtimeEnvelope | null = null
    try {
      parsed = JSON.parse(raw) as RealtimeEnvelope
    } catch {
      return
    }
    if (!parsed) return
    const eventType = String(parsed.type || parsed.event || parsed.data?.eventType || '')
    if (!eventType || eventType === 'connected' || eventType === 'heartbeat' || eventType === 'ping') {
      return
    }

    const spaceId = parsed.spaceId || parsed.data?.spaceId
    const lower = eventType.toLowerCase()
    const isAcl = lower.includes('acl') || lower.includes('permission')
    const isContent =
      lower.includes('space') ||
      lower.includes('node') ||
      lower.includes('revision') ||
      lower.includes('version') ||
      lower.includes('sync') ||
      lower.includes('trash')

    if (!isAcl && !isContent) return

    const activeSpaceId = useSpacesStore.getState().activeSpaceId
    if (spaceId && activeSpaceId && spaceId !== activeSpaceId) {
      return
    }

    const isEditing =
      typeof window !== 'undefined' &&
      new URLSearchParams(window.location.search).get('mode') === 'edit'
    const autoRefresh = useSiteConfigStore.getState().config.portal.realtimeAutoRefresh

    if (autoRefresh && !isEditing) {
      if (activeSpaceId) {
        void useTreeStore.getState().reloadAllLoaded(activeSpaceId)
      }
      if (isAcl) {
        void useSpacesStore.getState().loadSpaces()
      }
      useRealtimeStore.getState().requestWorkspaceRefresh()
      return
    }

    useRealtimeStore.getState().notifyEvent({
      spaceId: spaceId || activeSpaceId || undefined,
      kind: isAcl ? 'acl' : 'content',
      eventType,
      receivedAt: Date.now(),
    })
  }

  private async connect() {
    if (this.stopped) return
    const cfg = useSiteConfigStore.getState().config
    if (!cfg.portal.realtimeEnabled || !cfg.realtime.enabled) {
      useRealtimeStore.getState().setStatus('idle')
      return
    }

    this.cleanupTransports()
    useRealtimeStore.getState().setStatus('connecting')

    let ticket: string
    try {
      const grant = await issueRealtimeTicket()
      ticket = grant.ticket
    } catch {
      this.scheduleReconnect()
      return
    }
    if (this.stopped) return

    const baseOverride = cfg.portal.realtimeBaseUrl
    if (!this.preferSSE && typeof WebSocket !== 'undefined') {
      const url = buildRealtimeEndpoint('ws', ticket, baseOverride)
      let opened = false
      const ws = new WebSocket(url)
      this.ws = ws

      ws.onopen = () => {
        opened = true
        this.backoffMs = 1500
        useRealtimeStore.getState().setStatus('ws')
      }
      ws.onmessage = (ev) => {
        if (typeof ev.data === 'string') {
          this.handleRawPayload(ev.data)
        }
      }
      ws.onerror = () => {
        if (!opened) {
          this.preferSSE = true
        }
      }
      ws.onclose = () => {
        if (this.stopped) return
        if (!opened) {
          this.preferSSE = true
          void this.connect()
          return
        }
        this.scheduleReconnect()
      }
      return
    }

    if (typeof EventSource !== 'undefined') {
      const url = buildRealtimeEndpoint('sse', ticket, baseOverride)
      const es = new EventSource(url, { withCredentials: true })
      this.es = es
      es.onopen = () => {
        this.backoffMs = 1500
        useRealtimeStore.getState().setStatus('sse')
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
