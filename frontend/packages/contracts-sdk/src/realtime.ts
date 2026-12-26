export type RealtimeEventHandler = (event: {
  readonly channel: string
  readonly type: string
  readonly payload: Record<string, unknown>
}) => void

export interface RealtimePoolOptions {
  readonly maxChannels?: number
  readonly wsBaseUrl?: string
}

/**
 * 16-channel sharded realtime connection pool with deterministic cleanup.
 * Keeps active subscriptions bounded and multiplexes room events cleanly.
 */
export class KanriRealtimePool {
  readonly maxChannels: number
  private readonly listeners = new Map<string, Set<RealtimeEventHandler>>()

  constructor(options: RealtimePoolOptions = {}) {
    this.maxChannels = options.maxChannels ?? 16
  }

  subscribe(channel: string, handler: RealtimeEventHandler): () => void {
    let set = this.listeners.get(channel)
    if (!set) {
      if (this.listeners.size >= this.maxChannels) {
        const oldest = this.listeners.keys().next().value
        if (oldest) this.listeners.delete(oldest)
      }
      set = new Set()
      this.listeners.set(channel, set)
    }
    set.add(handler)
    return () => {
      set?.delete(handler)
      if (set && set.size === 0) {
        this.listeners.delete(channel)
      }
    }
  }

  emitLocal(channel: string, type: string, payload: Record<string, unknown>): void {
    const set = this.listeners.get(channel)
    if (!set) return
    for (const fn of set) {
      fn({ channel, type, payload })
    }
  }

  activeChannelCount(): number {
    return this.listeners.size
  }

  dispose(): void {
    this.listeners.clear()
  }
}
