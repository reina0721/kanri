'use client'

import { useEffect, useState } from 'react'

export const TAB_STRIP_MODE_STORAGE_KEY = 'kanri-pref-tab-strip-mode'
export const TAB_STRIP_MODE_CHANGED_EVENT = 'kanri:tab-strip-mode-changed'

export type TabStripModePref = 'site' | 'hidden' | 'compact'
export type EffectiveTabStripMode = 'hidden' | 'compact'

export function normalizeTabStripModePref(raw: unknown): TabStripModePref {
  if (raw === 'hidden' || raw === 'compact' || raw === 'site') return raw
  return 'site'
}

export function normalizeEffectiveTabStripMode(raw: unknown): EffectiveTabStripMode {
  return raw === 'compact' ? 'compact' : 'hidden'
}

export function readTabStripModePref(): TabStripModePref {
  if (typeof window === 'undefined') return 'site'
  try {
    return normalizeTabStripModePref(window.localStorage.getItem(TAB_STRIP_MODE_STORAGE_KEY))
  } catch {
    return 'site'
  }
}

export function writeTabStripModePref(pref: TabStripModePref): void {
  const normalized = normalizeTabStripModePref(pref)
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(TAB_STRIP_MODE_STORAGE_KEY, normalized)
  } catch {
    // ignore storage quota errors
  }
  window.dispatchEvent(new CustomEvent<TabStripModePref>(TAB_STRIP_MODE_CHANGED_EVENT, { detail: normalized }))
}

export function resolveEffectiveTabStripMode(
  pref: TabStripModePref,
  siteDefault?: string | null,
): EffectiveTabStripMode {
  if (pref === 'compact') return 'compact'
  if (pref === 'hidden') return 'hidden'
  return normalizeEffectiveTabStripMode(siteDefault ?? 'hidden')
}

export function useTabStripModePref(): TabStripModePref {
  const [pref, setPref] = useState<TabStripModePref>('site')

  useEffect(() => {
    setPref(readTabStripModePref())
    const onCustom = (ev: Event) => {
      const detail = (ev as CustomEvent<TabStripModePref>).detail
      setPref(detail ? normalizeTabStripModePref(detail) : readTabStripModePref())
    }
    const onStorage = (ev: StorageEvent) => {
      if (ev.key === null || ev.key === TAB_STRIP_MODE_STORAGE_KEY) {
        setPref(readTabStripModePref())
      }
    }
    window.addEventListener(TAB_STRIP_MODE_CHANGED_EVENT, onCustom)
    window.addEventListener('storage', onStorage)
    return () => {
      window.removeEventListener(TAB_STRIP_MODE_CHANGED_EVENT, onCustom)
      window.removeEventListener('storage', onStorage)
    }
  }, [])

  return pref
}

export function useEffectiveTabStripMode(siteDefault?: string | null): EffectiveTabStripMode {
  const pref = useTabStripModePref()
  return resolveEffectiveTabStripMode(pref, siteDefault)
}
