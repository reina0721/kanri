import { useAppShell } from '@kanri/app-shell'
import { ToastStack, useToastQueue } from '@kanri/design-system'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { mapLocaleTag, translateDesktop, type SupportedLocale } from '../lib/i18n.ts'
import type {
  ProfileSummary,
  ServiceStatus,
  StatusSnapshot,
  TransferProgress,
  TransferSpeedSample,
  UpdateCheckResult,
} from '../types.ts'

export type DesktopTab = 'spaces' | 'changes' | 'history' | 'settings'

export interface DesktopNotifyApi {
  readonly success: (msg: string) => void
  readonly info: (msg: string) => void
  readonly warning: (msg: string) => void
  readonly error: (msg: string) => void
}

export interface DesktopStoreContextValue {
  readonly snapshot: StatusSnapshot | null
  readonly profiles: readonly ProfileSummary[]
  readonly loading: boolean
  readonly error: string | null
  readonly activeTab: DesktopTab
  readonly selectedSpaceId: string
  readonly serviceStatus: ServiceStatus | null
  readonly updateInfo: UpdateCheckResult | null
  readonly transferSpeed: TransferSpeedSample
  readonly syncingAll: boolean
  readonly togglingGlobalPause: boolean
  readonly locale: SupportedLocale
  readonly t: (key: string, params?: Readonly<Record<string, string | number>>) => string
  readonly notify: DesktopNotifyApi

  readonly setActiveTab: (tab: DesktopTab) => void
  readonly setSelectedSpaceId: (spaceId: string) => void
  readonly setSnapshot: (snap: StatusSnapshot) => void
  readonly setProfiles: (profiles: ProfileSummary[]) => void
  readonly hydrate: () => Promise<void>
  readonly refreshProfiles: () => Promise<void>
  readonly refreshServiceStatus: () => Promise<void>
  readonly checkForUpdates: () => Promise<UpdateCheckResult | null>
  readonly syncAllSpaces: () => Promise<void>
  readonly toggleGlobalPause: (paused: boolean) => Promise<void>
}

export function applyDesktopTheme(theme: 'system' | 'light' | 'dark' | undefined): void {
  if (typeof document === 'undefined') return
  const pref = theme || 'system'
  const prefersDark =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  const isDark = pref === 'dark' || (pref === 'system' && prefersDark)
  document.documentElement.dataset.theme = isDark ? 'dark' : 'light'
  document.documentElement.classList.toggle('dark', isDark)
}

export function normalizeSnapshot(snap: StatusSnapshot): StatusSnapshot {
  const spaces = Array.isArray(snap.spaces) ? snap.spaces : []
  const activeTransfers = Array.isArray(snap.activeTransfers) ? snap.activeTransfers : []
  const recentEvents = Array.isArray(snap.recentEvents) ? snap.recentEvents : []
  const pendingBySpace =
    snap.pendingBySpace && typeof snap.pendingBySpace === 'object' ? snap.pendingBySpace : {}
  const remoteWipe = snap.remoteWipe
    ? {
        ...snap.remoteWipe,
        localFolders: Array.isArray(snap.remoteWipe.localFolders)
          ? snap.remoteWipe.localFolders
          : [],
      }
    : undefined

  return {
    ...snap,
    spaces,
    activeTransfers,
    recentEvents,
    pendingBySpace,
    policy: {
      ...snap.policy,
      ignoredFilenamePatterns: Array.isArray(snap.policy?.ignoredFilenamePatterns)
        ? snap.policy.ignoredFilenamePatterns
        : [],
    },
    remoteWipe,
  }
}

interface TransferTrackerState {
  timestamp: number
  bytesByKey: Map<string, { direction: 'upload' | 'download'; bytesDone: number }>
}

function computeTransferSpeed(
  prev: TransferTrackerState | null,
  transfers: readonly TransferProgress[],
  now: number,
): { nextTracker: TransferTrackerState; sample: TransferSpeedSample } {
  const nextMap = new Map<string, { direction: 'upload' | 'download'; bytesDone: number }>()
  let activeUploadCount = 0
  let activeDownloadCount = 0
  let deltaUp = 0
  let deltaDown = 0

  for (const xf of transfers) {
    if (xf.done) continue
    if (xf.direction === 'upload') activeUploadCount += 1
    else activeDownloadCount += 1
    const key = `${xf.spaceId}:${xf.direction}:${xf.relPath}`
    nextMap.set(key, { direction: xf.direction, bytesDone: xf.bytesDone })

    const prevEntry = prev?.bytesByKey.get(key)
    if (prevEntry && xf.bytesDone >= prevEntry.bytesDone) {
      const diff = xf.bytesDone - prevEntry.bytesDone
      if (xf.direction === 'upload') deltaUp += diff
      else deltaDown += diff
    } else if (!prevEntry && xf.bytesDone > 0 && prev) {
      if (xf.direction === 'upload') deltaUp += xf.bytesDone
      else deltaDown += xf.bytesDone
    }
  }

  const dtSec = prev ? Math.max(0.25, (now - prev.timestamp) / 1000) : 1
  const uploadBytesPerSec = activeUploadCount > 0 ? Math.round(deltaUp / dtSec) : 0
  const downloadBytesPerSec = activeDownloadCount > 0 ? Math.round(deltaDown / dtSec) : 0

  return {
    nextTracker: { timestamp: now, bytesByKey: nextMap },
    sample: {
      uploadBytesPerSec,
      downloadBytesPerSec,
      activeUploadCount,
      activeDownloadCount,
    },
  }
}

const DesktopStoreContext = createContext<DesktopStoreContextValue | null>(null)

export function DesktopProvider({
  toastPlacement = 'top-center',
  children,
}: {
  readonly toastPlacement?: 'top-center' | 'bottom-right'
  readonly children: ReactNode
}) {
  const { locale, setLocale } = useAppShell()
  const toastQueue = useToastQueue()

  const [snapshot, setSnapshotState] = useState<StatusSnapshot | null>(null)
  const [profiles, setProfiles] = useState<ProfileSummary[]>([])
  const [loading, setLoading] = useState<boolean>(true)
  const [error, setError] = useState<string | null>(null)
  const [activeTab, setActiveTab] = useState<DesktopTab>('spaces')
  const [selectedSpaceId, setSelectedSpaceId] = useState<string>('')
  const [serviceStatus, setServiceStatus] = useState<ServiceStatus | null>(null)
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null)
  const [syncingAll, setSyncingAll] = useState<boolean>(false)
  const [togglingGlobalPause, setTogglingGlobalPause] = useState<boolean>(false)
  const [transferSpeed, setTransferSpeed] = useState<TransferSpeedSample>({
    uploadBytesPerSec: 0,
    downloadBytesPerSec: 0,
    activeUploadCount: 0,
    activeDownloadCount: 0,
  })

  const trackerRef = useRef<TransferTrackerState | null>(null)
  const localeRef = useRef<SupportedLocale>(locale)
  localeRef.current = locale
  const snapshotRef = useRef<StatusSnapshot | null>(snapshot)
  snapshotRef.current = snapshot

  const t = useCallback(
    (key: string, params?: Readonly<Record<string, string | number>>) =>
      translateDesktop(locale, key, params),
    [locale],
  )

  const notify = useMemo<DesktopNotifyApi>(
    () => ({
      success: msg => {
        toastQueue.pushToast(msg, 'success')
      },
      info: msg => {
        toastQueue.pushToast(msg, 'info')
      },
      warning: msg => {
        toastQueue.pushToast(msg, 'warning')
      },
      error: msg => {
        toastQueue.pushToast(msg, 'danger', { durationMs: 4800 })
      },
    }),
    [toastQueue],
  )

  const setSnapshot = useCallback(
    (rawSnap: StatusSnapshot) => {
      const snap = normalizeSnapshot(rawSnap)
      const now = typeof performance !== 'undefined' ? performance.now() : Date.now()
      const { nextTracker, sample } = computeTransferSpeed(
        trackerRef.current,
        snap.activeTransfers,
        now,
      )
      trackerRef.current = nextTracker
      setTransferSpeed(sample)

      if (snap.prefs?.language) {
        const target = mapLocaleTag(snap.prefs.language)
        if (localeRef.current !== target) {
          setLocale(target)
        }
      }
      applyDesktopTheme(snap.prefs?.theme)

      setSelectedSpaceId(prevSelected =>
        prevSelected && snap.spaces.some(s => s.spaceId === prevSelected)
          ? prevSelected
          : (snap.spaces[0]?.spaceId ?? ''),
      )
      setSnapshotState(snap)
      setLoading(false)
      setError(null)
    },
    [setLocale],
  )

  const hydrate = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const [snap, sysLoc, profs] = await Promise.all([
        desktopBridge.getSnapshot(),
        desktopBridge.getSystemLocale().catch(() => ({ locale: 'zh-Hans' })),
        desktopBridge.listProfiles().catch(() => [] as ProfileSummary[]),
      ])
      const targetLoc = mapLocaleTag(snap.prefs?.language || sysLoc.locale)
      if (localeRef.current !== targetLoc) {
        setLocale(targetLoc)
      }
      setProfiles(profs)
      setSnapshot(snap)
    } catch (err) {
      setLoading(false)
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [setLocale, setSnapshot])

  const refreshProfiles = useCallback(async () => {
    try {
      const profs = await desktopBridge.listProfiles()
      setProfiles(profs)
    } catch {
      // Ignore if profile manager is unavailable
    }
  }, [])

  const refreshServiceStatus = useCallback(async () => {
    try {
      const st = await desktopBridge.getServiceStatus()
      setServiceStatus(st)
    } catch {
      // Ignore if Windows service manager is unavailable
    }
  }, [])

  const checkForUpdates = useCallback(async (): Promise<UpdateCheckResult | null> => {
    try {
      const res = await desktopBridge.checkUpdate()
      setUpdateInfo(res)
      return res
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err)
      const current = snapshotRef.current
      const fallback: UpdateCheckResult = {
        status: 'error',
        available: false,
        currentVersion: current?.appVersion ?? '',
        latestVersion: current?.appVersion ?? '',
        channel: current?.policy.desktopUpdateChannel ?? 'stable',
        error: msg,
      }
      setUpdateInfo(fallback)
      return fallback
    }
  }, [])

  const syncAllSpaces = useCallback(async () => {
    const current = snapshotRef.current
    if (!current) return
    setSyncingAll(true)
    try {
      let totalPulled = 0
      let totalPushed = 0
      let totalPending = 0
      let latestSnap = current
      for (const sp of current.spaces) {
        if (!sp.paused) {
          const res = await desktopBridge.syncSpace(sp.spaceId)
          totalPulled += res.result.pulled + res.result.removed
          totalPushed += res.result.pushed
          totalPending += res.result.pendingLocal
          latestSnap = res.snapshot
        }
      }
      setSnapshot(latestSnap)
      const loc = localeRef.current
      if (totalPushed > 0) {
        notify.success(
          translateDesktop(loc, 'spaces.syncBidirectionalToast', {
            pulled: totalPulled,
            pushed: totalPushed,
          }),
        )
      } else if (totalPending > 0 && totalPulled > 0) {
        notify.info(
          translateDesktop(loc, 'spaces.syncPulledPendingToast', {
            pulled: totalPulled,
            pending: totalPending,
          }),
        )
      } else if (totalPending > 0) {
        notify.info(
          translateDesktop(loc, 'spaces.syncPendingOnlyToast', { pending: totalPending }),
        )
      } else if (totalPulled > 0) {
        notify.success(translateDesktop(loc, 'spaces.pulledToast'))
      } else {
        notify.success(translateDesktop(loc, 'spaces.syncUpToDateToast'))
      }
    } catch (err) {
      notify.error(
        err instanceof Error
          ? err.message
          : translateDesktop(localeRef.current, 'spaces.pullFailed'),
      )
    } finally {
      setSyncingAll(false)
    }
  }, [notify, setSnapshot])

  const toggleGlobalPause = useCallback(
    async (paused: boolean) => {
      const current = snapshotRef.current
      if (!current || current.spaces.length === 0) return
      setTogglingGlobalPause(true)
      try {
        let latestSnap = current
        for (const sp of current.spaces) {
          if (sp.paused !== paused) {
            latestSnap = await desktopBridge.setSpacePaused(sp.spaceId, paused)
          }
        }
        setSnapshot(latestSnap)
        notify.info(
          translateDesktop(
            localeRef.current,
            paused ? 'header.syncPausedAllToast' : 'header.syncResumedAllToast',
          ),
        )
      } catch (err) {
        notify.error(
          err instanceof Error
            ? err.message
            : translateDesktop(localeRef.current, 'common.actionFailed'),
        )
      } finally {
        setTogglingGlobalPause(false)
      }
    },
    [notify, setSnapshot],
  )

  useEffect(() => {
    void hydrate()
    const unsubscribe = desktopBridge.subscribeEvents(nextSnap => {
      setSnapshot(nextSnap)
    })
    return unsubscribe
  }, [hydrate, setSnapshot])

  const themePref = snapshot?.prefs.theme ?? 'system'
  useEffect(() => {
    applyDesktopTheme(themePref)
    if (
      themePref !== 'system' ||
      typeof window === 'undefined' ||
      typeof window.matchMedia !== 'function'
    ) {
      return
    }
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const onChange = () => applyDesktopTheme('system')
    mq.addEventListener?.('change', onChange)
    return () => mq.removeEventListener?.('change', onChange)
  }, [themePref])

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = locale
    }
  }, [locale])

  const value = useMemo<DesktopStoreContextValue>(
    () => ({
      snapshot,
      profiles,
      loading,
      error,
      activeTab,
      selectedSpaceId,
      serviceStatus,
      updateInfo,
      transferSpeed,
      syncingAll,
      togglingGlobalPause,
      locale,
      t,
      notify,
      setActiveTab,
      setSelectedSpaceId,
      setSnapshot,
      setProfiles,
      hydrate,
      refreshProfiles,
      refreshServiceStatus,
      checkForUpdates,
      syncAllSpaces,
      toggleGlobalPause,
    }),
    [
      snapshot,
      profiles,
      loading,
      error,
      activeTab,
      selectedSpaceId,
      serviceStatus,
      updateInfo,
      transferSpeed,
      syncingAll,
      togglingGlobalPause,
      locale,
      t,
      notify,
      setSnapshot,
      hydrate,
      refreshProfiles,
      refreshServiceStatus,
      checkForUpdates,
      syncAllSpaces,
      toggleGlobalPause,
    ],
  )

  return (
    <DesktopStoreContext.Provider value={value}>
      {children}
      <ToastStack
        manager={toastQueue.manager}
        placement={toastPlacement}
        closeLabel={t('common.close')}
      />
    </DesktopStoreContext.Provider>
  )
}

export function useDesktopStore(): DesktopStoreContextValue {
  const ctx = useContext(DesktopStoreContext)
  if (!ctx) {
    throw new Error('useDesktopStore must be used inside DesktopProvider')
  }
  return ctx
}
