import { describe, expect, it, vi } from 'vitest'
import {
  ACTIVE_ENGINE_CAP,
  ActiveEngineBudget,
  DEFAULT_ENGINE_MEMORY_BUDGET_MB,
  type MountedEngineHandle,
} from './engineBudget'

function createHandle(
  tabId: string,
  overrides: Partial<Omit<MountedEngineHandle, 'destroy'>> = {},
): MountedEngineHandle & { destroy: ReturnType<typeof vi.fn<() => void>> } {
  const destroy = vi.fn<() => void>()
  return {
    tabId,
    slot: 'primary',
    destroy,
    captureSnapshot: () => ({ scrollTop: 120, selectionAnchor: `anchor:${tabId}` }),
    ...overrides,
  }
}

describe('ActiveEngineBudget (legacy cap + Carbon GDSF-Landlord)', () => {
  it('preserves backward-compatible ACTIVE_ENGINE_CAP = 3 eviction for legacy handles', () => {
    const budget = new ActiveEngineBudget()
    expect(budget.maxActive).toBe(ACTIVE_ENGINE_CAP)

    const h1 = createHandle('tab-1')
    const h2 = createHandle('tab-2')
    const h3 = createHandle('tab-3')
    const h4 = createHandle('tab-4')

    budget.mount(h1)
    budget.mount(h2)
    budget.mount(h3)
    expect(budget.activeCount()).toBe(3)
    expect(h1.destroy).not.toHaveBeenCalled()

    budget.mount(h4)
    expect(budget.activeCount()).toBe(3)
    expect(h1.destroy).toHaveBeenCalledTimes(1)
    expect(budget.has('tab-1')).toBe(false)
    expect(budget.has('tab-2')).toBe(true)
    expect(budget.has('tab-3')).toBe(true)
    expect(budget.has('tab-4')).toBe(true)

    const snap = budget.getSnapshot('tab-1')
    expect(snap).not.toBeNull()
    expect(snap?.scrollTop).toBe(120)
    expect(snap?.selectionAnchor).toBe('anchor:tab-1')
  })

  it('evicts one-off PDF (H=7.0), preserves high-frequency Univer Sheet (H=30.0), and advances aging clock L=7.0', () => {
    const budget = new ActiveEngineBudget()
    expect(budget.maxMemoryMB).toBe(DEFAULT_ENGINE_MEMORY_BUDGET_MB)

    // 1. Mount Univer Sheet (80MB, 800ms) and touch 8 more times -> f=9, H = 0 + (800 * sqrt(9)) / 80 = 30.0
    const sheet = createHandle('sheet-1', {
      engineKind: 'sheet',
      memoryMB: 80,
      bootCostMs: 800,
    })
    budget.mount(sheet)
    for (let i = 0; i < 8; i++) {
      expect(budget.touch('sheet-1')).toBe(true)
    }
    expect(budget.getPriority('sheet-1')).toBeCloseTo(30.0, 6)

    // 2. Mount two one-off PDFs (50MB, 350ms, f=1 each -> H = 7.0); total = 180MB (at budget)
    const pdf1 = createHandle('pdf-1', {
      engineKind: 'pdf',
      memoryMB: 50,
      bootCostMs: 350,
    })
    const pdf2 = createHandle('pdf-2', {
      engineKind: 'pdf',
      memoryMB: 50,
      bootCostMs: 350,
    })
    budget.mount(pdf1)
    budget.mount(pdf2)

    expect(budget.totalMemoryMB()).toBe(180)
    expect(budget.getPriority('pdf-1')).toBeCloseTo(7.0, 6)
    expect(budget.getPriority('pdf-2')).toBeCloseTo(7.0, 6)
    expect(budget.agingClock()).toBe(0)

    // 3. Mount Whiteboard (40MB, 300ms, f=1 -> total 220MB > 180MB)
    const whiteboard = createHandle('wb-1', {
      engineKind: 'whiteboard',
      memoryMB: 40,
      bootCostMs: 300,
    })
    budget.mount(whiteboard)

    // Must evict oldest lowest-priority PDF (pdf-1, H=7.0), preserving Univer Sheet (H=30.0)
    expect(pdf1.destroy).toHaveBeenCalledTimes(1)
    expect(budget.has('pdf-1')).toBe(false)
    expect(sheet.destroy).not.toHaveBeenCalled()
    expect(budget.has('sheet-1')).toBe(true)
    expect(budget.has('pdf-2')).toBe(true)
    expect(budget.has('wb-1')).toBe(true)

    // Aging clock L advances to victim priority (7.0) and total memory returns within 180MB
    expect(budget.agingClock()).toBeCloseTo(7.0, 6)
    expect(budget.totalMemoryMB()).toBe(170)

    // Newly touched/mounted items incorporate aging clock L=7.0
    expect(budget.touch('wb-1')).toBe(true)
    expect(budget.getPriority('wb-1')).toBeCloseTo(7.0 + (300 * Math.sqrt(2)) / 40, 6)
  })

  it('never evicts a currently visible slot (setVisibleSlots or pinnedVisible)', () => {
    const budget = new ActiveEngineBudget({ maxMemoryMB: 180 })

    const sheet = createHandle('sheet-1', {
      engineKind: 'sheet',
      memoryMB: 80,
      bootCostMs: 800,
    })
    const pdf1 = createHandle('pdf-1', {
      engineKind: 'pdf',
      memoryMB: 50,
      bootCostMs: 350,
    })
    const pdf2 = createHandle('pdf-2', {
      engineKind: 'pdf',
      memoryMB: 50,
      bootCostMs: 350,
      pinnedVisible: true,
    })

    budget.mount(sheet)
    for (let i = 0; i < 8; i++) {
      budget.touch('sheet-1')
    }
    budget.mount(pdf1)
    budget.mount(pdf2)

    // Protect pdf-1 via setVisibleSlots while pdf-2 is pinnedVisible
    budget.setVisibleSlots(['pdf-1'])
    expect(budget.getPriority('pdf-1')).toBe(Number.POSITIVE_INFINITY)
    expect(budget.getPriority('pdf-2')).toBe(Number.POSITIVE_INFINITY)

    // Mounting whiteboard (40MB) exceeds 180MB; both PDFs are visible so neither may be evicted
    const whiteboard = createHandle('wb-1', {
      engineKind: 'whiteboard',
      memoryMB: 40,
      bootCostMs: 300,
    })
    budget.mount(whiteboard)

    expect(pdf1.destroy).not.toHaveBeenCalled()
    expect(pdf2.destroy).not.toHaveBeenCalled()
    expect(budget.has('pdf-1')).toBe(true)
    expect(budget.has('pdf-2')).toBe(true)
    expect(budget.has('wb-1')).toBe(true)
    // Only non-visible sheet-1 was eligible for eviction
    expect(sheet.destroy).toHaveBeenCalledTimes(1)
    expect(budget.has('sheet-1')).toBe(false)
  })
})
