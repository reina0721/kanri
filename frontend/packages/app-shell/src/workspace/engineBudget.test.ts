import { describe, expect, it, vi } from 'vitest'
import { ACTIVE_ENGINE_CAP, ActiveEngineBudget } from './engineBudget.ts'

describe('ActiveEngineBudget (Active Engine Cap = 3)', () => {
  it('hibernates oldest mounted heavy engines when exceeding cap=3 and preserves snapshots', () => {
    const budget = new ActiveEngineBudget()
    expect(budget.maxActive).toBe(3)
    expect(ACTIVE_ENGINE_CAP).toBe(3)

    const destroyed: string[] = []
    for (let i = 1; i <= 5; i++) {
      const id = `tab-${i}`
      budget.mount({
        tabId: id,
        slot: 'primary',
        destroy: vi.fn(() => destroyed.push(id)),
        captureSnapshot: () => ({ scrollTop: i * 100, selectionAnchor: `blk-${i}` }),
      })
    }

    expect(budget.activeCount()).toBe(3)
    expect(destroyed).toEqual(['tab-1', 'tab-2'])
    expect(budget.getSnapshot('tab-1')?.scrollTop).toBe(100)
    expect(budget.getSnapshot('tab-2')?.selectionAnchor).toBe('blk-2')
  })
})
