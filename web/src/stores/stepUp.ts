import { create } from 'zustand'

export type StepUpScope = 'download' | 'acl_change'

export interface StepUpRequest {
  scope: StepUpScope
  targetId?: string
  resolve: (verified: boolean) => void
}

interface StepUpStore {
  pending: StepUpRequest | null
  waiters: Array<(verified: boolean) => void>
  promptStepUp: (scope: StepUpScope, targetId?: string) => Promise<boolean>
  close: (verified: boolean) => void
}

const STEP_UP_CHANNEL = 'kanri-stepup-sync'
const tabId = Math.random().toString(36).slice(2, 10)

let stepUpChannel: BroadcastChannel | null = null
function ensureBroadcastChannel(onRemoteUnlocked: (scope: StepUpScope) => void) {
  if (stepUpChannel || typeof BroadcastChannel === 'undefined') return
  try {
    stepUpChannel = new BroadcastChannel(STEP_UP_CHANNEL)
    stepUpChannel.onmessage = (ev: MessageEvent) => {
      const msg = ev.data as { tabId?: string; type?: string; scope?: StepUpScope } | null
      if (!msg || msg.tabId === tabId) return
      if (msg.type === 'unlocked' && msg.scope) {
        onRemoteUnlocked(msg.scope)
      }
    }
  } catch {
    stepUpChannel = null
  }
}

/**
 * Single-flight Step-Up verification queue:
 * Concurrent 403 STEP_UP_REQUIRED calls share one dialog and all awaiting promises
 * resume seamlessly once verified (including across browser tabs via BroadcastChannel).
 */
export const useStepUpStore = create<StepUpStore>((set, get) => {
  ensureBroadcastChannel((unlockedScope) => {
    const cur = get().pending
    if (cur && cur.scope === unlockedScope) {
      get().close(true)
    }
  })

  return {
    pending: null,
    waiters: [],
    promptStepUp: (scope, targetId) =>
      new Promise<boolean>((resolve) => {
        const state = get()
        if (state.pending) {
          set({ waiters: [...state.waiters, resolve] })
          return
        }
        set({
          pending: { scope, targetId, resolve },
          waiters: [],
        })
      }),
    close: (verified) => {
      const { pending, waiters } = get()
      set({ pending: null, waiters: [] })
      if (verified && pending && stepUpChannel) {
        try {
          stepUpChannel.postMessage({ tabId, type: 'unlocked', scope: pending.scope })
        } catch {
          // ignore cross-tab broadcast failure
        }
      }
      pending?.resolve(verified)
      for (const waiter of waiters) {
        try {
          waiter(verified)
        } catch {
          // isolate waiter errors
        }
      }
    },
  }
})
