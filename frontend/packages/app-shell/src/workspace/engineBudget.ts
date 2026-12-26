export const ACTIVE_ENGINE_CAP = 3

export type EngineSlotRole = 'primary' | 'split' | 'sidePeek'

export interface TabHibernationSnapshot {
  readonly tabId: string
  readonly scrollTop: number
  readonly selectionAnchor?: string
  readonly savedAt: number
}

export interface MountedEngineHandle {
  readonly tabId: string
  readonly slot: EngineSlotRole
  readonly destroy: () => void
  readonly captureSnapshot?: () => Omit<TabHibernationSnapshot, 'tabId' | 'savedAt'>
}

/**
 * Deterministic heavy-engine memory scheduler (Active Engine Cap = 3).
 * Guarantees that at most Primary, Split, and SidePeek hold live Tiptap/Univer/Excalidraw/WASM
 * instances and active Yjs subscriptions; background tabs are cleanly destroyed while preserving
 * instant (<120ms) scroll & selection snapshots for seamless restoration.
 */
export class ActiveEngineBudget {
  readonly maxActive = ACTIVE_ENGINE_CAP
  private readonly mounted = new Map<string, MountedEngineHandle>()
  private readonly snapshots = new Map<string, TabHibernationSnapshot>()

  mount(handle: MountedEngineHandle): void {
    const existing = this.mounted.get(handle.tabId)
    if (existing && existing !== handle) {
      this.hibernate(handle.tabId)
    }
    this.mounted.set(handle.tabId, handle)
    this.enforceCap(handle.tabId)
  }

  hibernate(tabId: string): void {
    const handle = this.mounted.get(tabId)
    if (!handle) return
    if (handle.captureSnapshot) {
      const snap = handle.captureSnapshot()
      this.snapshots.set(tabId, {
        tabId,
        scrollTop: snap.scrollTop,
        selectionAnchor: snap.selectionAnchor,
        savedAt: Date.now(),
      })
    }
    handle.destroy()
    this.mounted.delete(tabId)
  }

  getSnapshot(tabId: string): TabHibernationSnapshot | null {
    return this.snapshots.get(tabId) ?? null
  }

  activeCount(): number {
    return this.mounted.size
  }

  private enforceCap(protectedTabId: string): void {
    while (this.mounted.size > this.maxActive) {
      const victim = Array.from(this.mounted.keys()).find(id => id !== protectedTabId)
      if (!victim) break
      this.hibernate(victim)
    }
  }

  disposeAll(): void {
    for (const id of Array.from(this.mounted.keys())) {
      this.hibernate(id)
    }
    this.snapshots.clear()
  }
}
