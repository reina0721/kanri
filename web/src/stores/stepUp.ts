import { create } from 'zustand'

export interface StepUpRequest {
  scope: 'download' | 'acl_change'
  targetId?: string
  resolve: (verified: boolean) => void
}

interface StepUpStore {
  pending: StepUpRequest | null
  promptStepUp: (scope: 'download' | 'acl_change', targetId?: string) => Promise<boolean>
  close: (verified: boolean) => void
}

export const useStepUpStore = create<StepUpStore>((set, get) => ({
  pending: null,
  promptStepUp: (scope, targetId) =>
    new Promise<boolean>((resolve) => {
      const existing = get().pending
      if (existing) {
        existing.resolve(false)
      }
      set({ pending: { scope, targetId, resolve } })
    }),
  close: (verified) => {
    const req = get().pending
    set({ pending: null })
    req?.resolve(verified)
  },
}))
