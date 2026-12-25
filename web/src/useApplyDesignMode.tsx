import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { useUserSettingsStore } from '@/stores/userSettings'
import { useLayoutEffect, useSyncExternalStore } from 'react'

function applyDesignMode(mode: 'light' | 'dark' | 'system') {
  const root = document.documentElement

  let appliedMode: 'light' | 'dark'
  if (mode === 'system') {
    const prefersDark =
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-color-scheme: dark)').matches
    appliedMode = prefersDark ? 'dark' : 'light'
  } else {
    appliedMode = mode
  }

  root.dataset.theme = appliedMode
  root.classList.toggle('dark', appliedMode === 'dark')
  root.style.colorScheme = appliedMode

  const themeMeta = document.querySelector('meta[name="theme-color"]')
  if (themeMeta) {
    themeMeta.setAttribute('content', appliedMode === 'dark' ? '#141416' : '#ffffff')
  }
}

function applyAppearancePreferences(accentColor: string, reducedMotion: boolean) {
  const root = document.documentElement
  const cleanAccent = accentColor.trim().toLowerCase()
  if (cleanAccent && cleanAccent !== 'default' && cleanAccent !== 'blue') {
    root.setAttribute('data-accent', cleanAccent)
  } else {
    root.removeAttribute('data-accent')
  }

  if (reducedMotion) {
    root.setAttribute('data-reduced-motion', 'true')
  } else {
    root.removeAttribute('data-reduced-motion')
  }
}

export default function useApplyDesignMode() {
  const mode = useDesignModeStore((s) => s.mode)
  const accentColor = useUserSettingsStore((s) => s.accentColor)
  const reducedMotion = useUserSettingsStore((s) => s.reducedMotion)
  const prefersDark = useSyncExternalStore(
    (onStoreChange) => {
      if (typeof window === 'undefined' || mode !== 'system' || typeof window.matchMedia !== 'function') {
        return () => {}
      }

      const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
      mediaQuery.addEventListener('change', onStoreChange)
      return () => {
        mediaQuery.removeEventListener('change', onStoreChange)
      }
    },
    () => {
      if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
      return window.matchMedia('(prefers-color-scheme: dark)').matches
    },
    () => false,
  )

  useLayoutEffect(() => {
    applyDesignMode(mode)
  }, [mode, prefersDark])

  useLayoutEffect(() => {
    applyAppearancePreferences(accentColor, reducedMotion)
  }, [accentColor, reducedMotion])
}
