import * as authAPI from '@/lib/api/auth'
import { useSessionStore } from '@/stores/session'
import { create } from 'zustand'

export type ThemeMode = 'light' | 'dark' | 'system'

type DesignModeStore = {
  mode: ThemeMode
  setMode: (mode: ThemeMode, persistRemote?: boolean) => void
}

function readStoredMode(): ThemeMode {
  if (typeof window === 'undefined') return 'system'
  const val = window.localStorage.getItem('kanri-theme-mode') || window.localStorage.getItem('design-mode')
  if (val === 'light' || val === 'dark' || val === 'system') return val
  return 'system'
}

export const useDesignModeStore = create<DesignModeStore>((set) => ({
  mode: readStoredMode(),

  setMode: (mode, persistRemote = true) => {
    if (typeof window !== 'undefined') {
      window.localStorage.setItem('kanri-theme-mode', mode)
      window.localStorage.removeItem('design-mode')
    }
    set({ mode })
    if (persistRemote && Boolean(useSessionStore.getState().profile?.accountId)) {
      authAPI.patchMySettings({ themeType: mode }).catch(() => {})
    }
  },
}))
