export const ACTIVE_ENGINE_CAP = 3
export const DEFAULT_ENGINE_MEMORY_BUDGET_MB = 180
export const DEFAULT_GDSF_ALPHA = 0.5

export type EngineSlotRole = 'primary' | 'split' | 'sidePeek'

export type EngineKind =
  | 'sheet'
  | 'pdf'
  | 'whiteboard'
  | 'bitable'
  | 'doc'
  | 'mindnote'
  | 'folder'
  | 'default'

export interface EngineCostProfile {
  readonly memoryMB: number
  readonly bootCostMs: number
}

export const ENGINE_COST_PROFILES: Readonly<Record<EngineKind, EngineCostProfile>> = {
  sheet: { memoryMB: 80, bootCostMs: 800 },
  pdf: { memoryMB: 50, bootCostMs: 350 },
  whiteboard: { memoryMB: 40, bootCostMs: 300 },
  bitable: { memoryMB: 20, bootCostMs: 150 },
  doc: { memoryMB: 15, bootCostMs: 120 },
  mindnote: { memoryMB: 15, bootCostMs: 110 },
  folder: { memoryMB: 5, bootCostMs: 25 },
  default: { memoryMB: 15, bootCostMs: 100 },
}

export interface TabHibernationSnapshot {
  readonly tabId: string
  readonly scrollTop: number
  readonly selectionAnchor?: string
  readonly savedAt: number
}

/** Alias preserved for external consumers. */
export type EngineSnapshot = TabHibernationSnapshot

export interface MountedEngineHandle {
  readonly tabId: string
  readonly slot: EngineSlotRole
  readonly engineKind?: EngineKind | string
  readonly memoryMB?: number
  readonly bootCostMs?: number
  readonly pinnedVisible?: boolean
  readonly destroy: () => void
  readonly captureSnapshot?: () => Omit<TabHibernationSnapshot, 'tabId' | 'savedAt'>
}

/** Alias preserved for external consumers. */
export type EngineMountEntry = MountedEngineHandle

export interface ActiveEngineBudgetOptions {
  /** Legacy slot-count cap (default `ACTIVE_ENGINE_CAP = 3`). */
  readonly maxActive?: number
  /** GDSF-Landlord memory budget in MB (default `180`). */
  readonly maxMemoryMB?: number
  /** Frequency damping exponent alpha in H_i = L + (c_i * f_i^alpha) / s_i (default `0.5`). */
  readonly alpha?: number
}

interface InternalEngineRecord {
  handle: MountedEngineHandle
  readonly memoryMB: number
  readonly bootCostMs: number
  readonly hasExplicitCost: boolean
  freq: number
  priority: number
  lastAccessSeq: number
}

function resolveCostProfile(handle: MountedEngineHandle): {
  memoryMB: number
  bootCostMs: number
  hasExplicitCost: boolean
} {
  const kindKey =
    typeof handle.engineKind === 'string' && handle.engineKind in ENGINE_COST_PROFILES
      ? (handle.engineKind as EngineKind)
      : 'default'
  const profile = ENGINE_COST_PROFILES[kindKey]
  const memoryMB =
    typeof handle.memoryMB === 'number' && Number.isFinite(handle.memoryMB) && handle.memoryMB > 0
      ? handle.memoryMB
      : profile.memoryMB
  const bootCostMs =
    typeof handle.bootCostMs === 'number' &&
    Number.isFinite(handle.bootCostMs) &&
    handle.bootCostMs > 0
      ? handle.bootCostMs
      : profile.bootCostMs
  const hasExplicitCost =
    handle.engineKind !== undefined ||
    handle.memoryMB !== undefined ||
    handle.bootCostMs !== undefined
  return { memoryMB, bootCostMs, hasExplicitCost }
}

/**
 * Carbon GDSF-Landlord cost-weighted heavy-engine memory scheduler.
 *
 * Computes eviction priority:
 *   H_i = L + (c_i * f_i^alpha) / s_i
 * where:
 *   - L is the global aging clock (advances to H_victim on every budget eviction)
 *   - c_i is the cold-boot rebuild cost (ms)
 *   - s_i is the resident memory footprint (MB)
 *   - f_i is the access frequency (incremented on mount / touch)
 *   - alpha is the frequency damping exponent (default 0.5)
 *
 * Currently visible slots (`pinnedVisible` or registered via `setVisibleSlots`)
 * receive infinite protection (H_i = +Infinity).
 *
 * Legacy uniform mode (constructed with no memory options and handles omitting
 * `engineKind`/`memoryMB`/`bootCostMs`) preserves deterministic `ACTIVE_ENGINE_CAP = 3`
 * eviction order for full backward compatibility.
 */
export class ActiveEngineBudget {
  readonly maxActive: number
  readonly maxMemoryMB: number
  readonly alpha: number

  private readonly explicitMaxActive: boolean
  private readonly explicitMemoryBudget: boolean
  private readonly mounted = new Map<string, InternalEngineRecord>()
  private readonly snapshots = new Map<string, TabHibernationSnapshot>()
  private readonly visibleSlots = new Set<string>()
  private clockL = 0
  private accessSeq = 0

  constructor(options?: ActiveEngineBudgetOptions) {
    this.explicitMaxActive = options?.maxActive !== undefined
    this.explicitMemoryBudget = options?.maxMemoryMB !== undefined || options?.alpha !== undefined
    this.maxActive = options?.maxActive ?? ACTIVE_ENGINE_CAP
    this.maxMemoryMB = options?.maxMemoryMB ?? DEFAULT_ENGINE_MEMORY_BUDGET_MB
    this.alpha = options?.alpha ?? DEFAULT_GDSF_ALPHA
  }

  private computePriority(bootCostMs: number, memoryMB: number, freq: number): number {
    return this.clockL + (bootCostMs * Math.pow(freq, this.alpha)) / memoryMB
  }

  private isProtected(tabId: string, record: InternalEngineRecord, protectedTabId?: string): boolean {
    return (
      tabId === protectedTabId ||
      record.handle.pinnedVisible === true ||
      this.visibleSlots.has(tabId)
    )
  }

  private isGdsfMemoryMode(): boolean {
    if (this.explicitMemoryBudget) return true
    for (const record of this.mounted.values()) {
      if (record.hasExplicitCost) return true
    }
    return false
  }

  mount(handle: MountedEngineHandle): void {
    const existing = this.mounted.get(handle.tabId)
    if (existing) {
      if (existing.handle === handle) {
        this.touch(handle.tabId)
        return
      }
      this.hibernate(handle.tabId)
    }

    const { memoryMB, bootCostMs, hasExplicitCost } = resolveCostProfile(handle)
    this.accessSeq += 1
    const record: InternalEngineRecord = {
      handle,
      memoryMB,
      bootCostMs,
      hasExplicitCost,
      freq: 1,
      priority: this.computePriority(bootCostMs, memoryMB, 1),
      lastAccessSeq: this.accessSeq,
    }

    this.mounted.set(handle.tabId, record)
    this.enforceBudget(handle.tabId)
  }

  touch(tabId: string): boolean {
    const record = this.mounted.get(tabId)
    if (!record) return false
    record.freq += 1
    this.accessSeq += 1
    record.lastAccessSeq = this.accessSeq
    record.priority = this.computePriority(record.bootCostMs, record.memoryMB, record.freq)
    return true
  }

  setVisibleSlots(tabIds: Iterable<string>): void {
    this.visibleSlots.clear()
    for (const id of tabIds) {
      if (id) this.visibleSlots.add(id)
    }
  }

  hibernate(tabId: string): void {
    const record = this.mounted.get(tabId)
    if (!record) return
    if (record.handle.captureSnapshot) {
      const snap = record.handle.captureSnapshot()
      this.snapshots.set(tabId, {
        tabId,
        scrollTop: snap.scrollTop,
        selectionAnchor: snap.selectionAnchor,
        savedAt: Date.now(),
      })
    }
    record.handle.destroy()
    this.mounted.delete(tabId)
  }

  getSnapshot(tabId: string): TabHibernationSnapshot | null {
    return this.snapshots.get(tabId) ?? null
  }

  activeCount(): number {
    return this.mounted.size
  }

  totalMemoryMB(): number {
    let total = 0
    for (const record of this.mounted.values()) {
      total += record.memoryMB
    }
    return total
  }

  agingClock(): number {
    return this.clockL
  }

  getPriority(tabId: string): number | null {
    const record = this.mounted.get(tabId)
    if (!record) return null
    if (this.isProtected(tabId, record)) return Number.POSITIVE_INFINITY
    return record.priority
  }

  has(tabId: string): boolean {
    return this.mounted.has(tabId)
  }

  activeTabIds(): string[] {
    return Array.from(this.mounted.keys())
  }

  private pickVictim(protectedTabId?: string): [string, InternalEngineRecord] | null {
    let bestId: string | null = null
    let bestRecord: InternalEngineRecord | null = null

    for (const [id, record] of this.mounted.entries()) {
      if (this.isProtected(id, record, protectedTabId)) continue
      if (
        !bestRecord ||
        record.priority < bestRecord.priority ||
        (record.priority === bestRecord.priority &&
          record.lastAccessSeq < bestRecord.lastAccessSeq)
      ) {
        bestId = id
        bestRecord = record
      }
    }

    return bestId && bestRecord ? [bestId, bestRecord] : null
  }

  private needsEviction(): boolean {
    const gdsfMode = this.isGdsfMemoryMode()
    if (this.totalMemoryMB() > this.maxMemoryMB) return true
    if (!gdsfMode || this.explicitMaxActive) {
      return this.mounted.size > this.maxActive
    }
    return false
  }

  private enforceBudget(protectedTabId: string): void {
    while (this.needsEviction()) {
      const victim = this.pickVictim(protectedTabId)
      if (!victim) break
      const [victimId, victimRecord] = victim
      if (Number.isFinite(victimRecord.priority) && victimRecord.priority > this.clockL) {
        this.clockL = victimRecord.priority
      }
      this.hibernate(victimId)
    }
  }

  disposeAll(): void {
    for (const id of Array.from(this.mounted.keys())) {
      this.hibernate(id)
    }
    this.snapshots.clear()
    this.visibleSlots.clear()
    this.clockL = 0
  }
}
