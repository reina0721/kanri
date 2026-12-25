import { resolveApiUrl } from '@/lib/api/client'
import { issueRealtimeTicket } from '@/lib/api/realtime'
import {
  dispatchRealtimeEvent,
  isRecentLocalSpaceMutation,
  subscribeRealtimeEvents,
  subscribeRealtimeEventType,
  useRealtimeStore,
  type RealtimeEventListener,
  type RealtimeStructuredEvent,
} from '@/stores/realtime'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'

export { subscribeRealtimeEvents, subscribeRealtimeEventType }
export type { RealtimeEventListener, RealtimeStructuredEvent }

interface RealtimeEnvelope {
  type?: string
  event?: string
  topic?: string
  channel?: string
  spaceId?: string
  nodeId?: string
  payload?: Record<string, unknown>
  data?: Record<string, unknown> & {
    spaceId?: string
    nodeId?: string
    eventType?: string
  }
}

function buildRealtimeEndpoint(kind: 'ws' | 'sse', ticket: string, baseOverride?: string): string {
  const path = kind === 'ws' ? '/api/v1/realtime/ws' : '/api/v1/realtime/sse'
  const qs =
    kind === 'sse'
      ? `ticket=${encodeURIComponent(ticket)}&envelope=message&surface=web`
      : `ticket=${encodeURIComponent(ticket)}&surface=web`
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

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    return value as Record<string, unknown>
  }
  return {}
}

function asNonEmptyString(value: unknown): string | undefined {
  return typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined
}

export class RealtimeClient {
  private stopped = false
  private ws: WebSocket | null = null
  private es: EventSource | null = null
  private reconnectTimer: number | null = null
  private refreshTimer: number | null = null
  private pendingAclRefresh = false
  private backoffMs = 1500
  private sseFallbackUntil = 0
  private subscribedSpaceId: string | null = null
  private spaceUnsub: (() => void) | null = null
  private broadcastChannel: BroadcastChannel | null = null
  private readonly tabId = Math.random().toString(36).slice(2, 10)

  start() {
    this.stopped = false
    if (!this.broadcastChannel && typeof BroadcastChannel !== 'undefined') {
      try {
        const bc = new BroadcastChannel('kanri-realtime-sync')
        bc.onmessage = (ev: MessageEvent) => {
          const msg = ev.data as { tabId?: string; type?: string; spaceId?: string } | null
          if (!msg || msg.tabId === this.tabId) return
          if (msg.type === 'acl_refresh') {
            this.scheduleWorkspaceRefresh(true)
          } else if (msg.type === 'session_logout') {
            void useSessionStore.getState().bootstrap()
          }
        }
        this.broadcastChannel = bc
      } catch {
        // BroadcastChannel unavailable in restricted contexts
      }
    }
    if (!this.spaceUnsub) {
      let prevSpaceId = useSpacesStore.getState().activeSpaceId
      this.spaceUnsub = useSpacesStore.subscribe((state) => {
        if (state.activeSpaceId !== prevSpaceId) {
          prevSpaceId = state.activeSpaceId
          this.syncSpaceSubscription(state.activeSpaceId)
        }
      })
    }
    void this.connect()
  }

  broadcastTabEvent(type: 'acl_refresh' | 'session_logout' | 'stepup_unlocked', spaceId?: string) {
    try {
      this.broadcastChannel?.postMessage({ tabId: this.tabId, type, spaceId })
    } catch {
      // ignore cross-tab broadcast failures
    }
  }

  stop() {
    this.stopped = true
    if (this.broadcastChannel) {
      try {
        this.broadcastChannel.close()
      } catch {
        // ignore
      }
      this.broadcastChannel = null
    }
    if (this.spaceUnsub) {
      this.spaceUnsub()
      this.spaceUnsub = null
    }
    if (this.reconnectTimer !== null) {
      window.clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    if (this.refreshTimer !== null) {
      window.clearTimeout(this.refreshTimer)
      this.refreshTimer = null
    }
    this.pendingAclRefresh = false
    this.subscribedSpaceId = null
    this.cleanupTransports()
    useRealtimeStore.getState().setStatus('idle')
  }

  private syncSpaceSubscription(nextSpaceId: string | null) {
    const prev = this.subscribedSpaceId
    if (prev === nextSpaceId) return
    this.subscribedSpaceId = nextSpaceId
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      if (prev) {
        this.ws.send(JSON.stringify({ type: 'unsubscribe', channel: `space:${prev}` }))
      }
      if (nextSpaceId) {
        this.ws.send(JSON.stringify({ type: 'subscribe', channel: `space:${nextSpaceId}` }))
      }
      return
    }
    if (this.es && !this.stopped) {
      void this.connect()
    }
  }

  private scheduleWorkspaceRefresh(includeAcl: boolean) {
    if (includeAcl) {
      this.pendingAclRefresh = true
    }
    if (this.refreshTimer !== null) return
    this.refreshTimer = window.setTimeout(() => {
      this.refreshTimer = null
      const reloadAcl = this.pendingAclRefresh
      this.pendingAclRefresh = false
      const activeSpaceId = useSpacesStore.getState().activeSpaceId
      if (activeSpaceId) {
        void useTreeStore.getState().reloadAllLoaded(activeSpaceId)
      }
      if (reloadAcl) {
        void useSpacesStore.getState().loadSpaces()
      }
      useRealtimeStore.getState().requestWorkspaceRefresh()
    }, 300)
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

  handleRawPayload(raw: string) {
    if (!raw || raw === 'ping' || raw === 'pong') return
    let parsed: RealtimeEnvelope | null = null
    try {
      parsed = JSON.parse(raw) as RealtimeEnvelope
    } catch {
      return
    }
    if (!parsed || typeof parsed !== 'object') return

    const payloadObj = {
      ...asRecord(parsed.data),
      ...asRecord(parsed.payload),
    }
    const eventType = String(
      parsed.event || parsed.type || asNonEmptyString(payloadObj.eventType) || '',
    ).trim()
    if (
      !eventType ||
      eventType === 'connected' ||
      eventType === 'heartbeat' ||
      eventType === 'ping' ||
      eventType === 'pong' ||
      eventType === 'subscribed' ||
      eventType === 'unsubscribed'
    ) {
      return
    }

    const channelSpaceId =
      typeof parsed.channel === 'string' && parsed.channel.startsWith('space:')
        ? parsed.channel.slice('space:'.length)
        : undefined
    const spaceId =
      asNonEmptyString(payloadObj.spaceId) ||
      asNonEmptyString(parsed.spaceId) ||
      channelSpaceId
    const nodeId = asNonEmptyString(payloadObj.nodeId) || asNonEmptyString(parsed.nodeId)
    const receivedAt = Date.now()
    const lower = eventType.toLowerCase()

    const structuredEvent: RealtimeStructuredEvent = {
      eventType,
      channel: parsed.channel,
      spaceId,
      nodeId,
      data: payloadObj,
      receivedAt,
    }

    // 1. User-scoped notification events MUST bypass activeSpaceId filtering
    // so cross-space notifications arrive immediately.
    if (lower === 'notification.created' || lower === 'notification.read') {
      dispatchRealtimeEvent(structuredEvent)
      return
    }

    // 2. Structured domain events consumed directly by live stores & drawers.
    const isLockEvent = lower === 'node.locked' || lower === 'node.unlocked'
    const isCommentEvent =
      lower === 'comment.created' ||
      lower === 'comment.updated' ||
      lower === 'comment.deleted' ||
      lower === 'comment.resolved' ||
      lower === 'comment.reopened'
    const isApprovalEvent = lower.startsWith('approval.')

    if (isLockEvent || isCommentEvent || isApprovalEvent) {
      dispatchRealtimeEvent(structuredEvent)
      if (isLockEvent || isCommentEvent || isApprovalEvent) {
        return
      }
    }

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

    const effectiveSpaceId = spaceId || activeSpaceId || undefined
    const actorAccountId =
      asNonEmptyString(payloadObj.actorAccountId) || asNonEmptyString(parsed.data?.actorAccountId)
    const currentAccountId = useSessionStore.getState().profile?.accountId
    const isSelfActor = Boolean(
      actorAccountId && currentAccountId && actorAccountId === currentAccountId,
    )

    // Suppress echo banners caused by this browser tab's own save/create/delete/rename mutations.
    if (
      !isAcl &&
      isRecentLocalSpaceMutation(effectiveSpaceId, nodeId) &&
      (!actorAccountId || isSelfActor)
    ) {
      return
    }

    const isEditing =
      typeof window !== 'undefined' &&
      new URLSearchParams(window.location.search).get('mode') === 'edit'
    const autoRefresh = useSiteConfigStore.getState().config.portal.realtimeAutoRefresh

    if (autoRefresh && !isEditing) {
      this.scheduleWorkspaceRefresh(isAcl)
      return
    }

    useRealtimeStore.getState().notifyEvent({
      spaceId: effectiveSpaceId,
      kind: isAcl ? 'acl' : 'content',
      eventType,
      receivedAt,
      selfActor: !isAcl && isSelfActor ? true : undefined,
    })
  }

  private async connect() {
    if (this.stopped) return
    const cfg = useSiteConfigStore.getState().config
    if (!cfg.portal.realtimeEnabled) {
      useRealtimeStore.getState().setStatus('idle')
      return
    }

    this.cleanupTransports()
    useRealtimeStore.getState().setStatus('connecting')

    const activeSpaceId = useSpacesStore.getState().activeSpaceId
    const channels = activeSpaceId ? [`space:${activeSpaceId}`] : undefined
    let ticket: string
    try {
      const grant = await issueRealtimeTicket(channels)
      ticket = grant.ticket
    } catch {
      this.scheduleReconnect()
      return
    }
    if (this.stopped) return

    const baseOverride = cfg.portal.realtimeBaseUrl
    const tryWS = Date.now() >= this.sseFallbackUntil && typeof WebSocket !== 'undefined'
    if (tryWS) {
      const url = buildRealtimeEndpoint('ws', ticket, baseOverride)
      let opened = false
      const ws = new WebSocket(url)
      this.ws = ws

      ws.onopen = () => {
        opened = true
        this.backoffMs = 1500
        this.sseFallbackUntil = 0
        this.subscribedSpaceId = activeSpaceId
        const latestSpaceId = useSpacesStore.getState().activeSpaceId
        if (latestSpaceId && latestSpaceId !== activeSpaceId) {
          this.syncSpaceSubscription(latestSpaceId)
        }
        useRealtimeStore.getState().setStatus('ws')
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
      const url = buildRealtimeEndpoint('sse', ticket, baseOverride)
      const es = new EventSource(url, { withCredentials: true })
      this.es = es
      es.onopen = () => {
        this.backoffMs = 1500
        this.subscribedSpaceId = activeSpaceId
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
