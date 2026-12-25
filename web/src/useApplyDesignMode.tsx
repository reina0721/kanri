import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { useUserSettingsStore } from '@/stores/userSettings'
import { useLayoutEffect, useSyncExternalStore } from 'react'

function applyDesignMode(mode: 'light' | 'dark' | 'system') {
  const root = document.documentElement

  let appliedMode: 'light' | 'dark'
  if (mode === 'system') {
    const prefersLight = window.matchMedia(
      '(prefers-color-scheme: light)',
    ).matches
    appliedMode = prefersLight ? 'light' : 'dark'
  } else {
    appliedMode = mode
  }

  if (appliedMode === 'dark') {
    root.classList.add('dark')
    root.style.colorScheme = 'dark'
  } else {
    root.classList.remove('dark')
    root.style.colorScheme = 'light'
  }

  const themeMeta = document.querySelector('meta[name="theme-color"]')
  if (themeMeta) {
    themeMeta.setAttribute('content', appliedMode === 'dark' ? '#14161a' : '#ffffff')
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
  const prefersLight = useSyncExternalStore(
    (onStoreChange) => {
      if (typeof window === 'undefined' || mode !== 'system') {
        return () => {}
      }

      const mediaQuery = window.matchMedia('(prefers-color-scheme: light)')
      mediaQuery.addEventListener('change', onStoreChange)
      return () => {
        mediaQuery.removeEventListener('change', onStoreChange)
      }
    },
    () => {
      if (typeof window === 'undefined') return true
      return window.matchMedia('(prefers-color-scheme: light)').matches
    },
    () => true,
  )

  useLayoutEffect(() => {
    applyDesignMode(mode)
  }, [mode, prefersLight])

  useLayoutEffect(() => {
    applyAppearancePreferences(accentColor, reducedMotion)
  }, [accentColor, reducedMotion])
}
