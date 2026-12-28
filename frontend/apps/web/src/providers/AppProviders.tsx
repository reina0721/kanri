import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LazyMotion, MotionConfig } from 'motion/react'
import { I18nextProvider } from 'react-i18next'
import i18n, { detectPreferredLocale, switchLocale } from '@/i18n'
import {
  authAPI,
  DEFAULT_PUBLIC_SITE_CONFIG,
  getBootstrapSnapshot,
  getRuntimeEnv,
  mergeSiteConfig,
  notificationsAPI,
  registerSessionInvalidatedHandler,
  registerStepUpHandler,
  type BootstrapSnapshot,
  type KanriApiError,
  type MeResponse,
  type MyEffectivePermissions,
  type PublicSiteConfig,
  type SessionStatus,
  type SetupStatusSnapshot,
  type UserProfile,
  type UserSettings,
} from '@/lib/api'
import { realtimeClient, type RealtimeStatus } from '@/lib/realtime/realtimeClient'
import {
  notifyExternalNodeVersion,
  syncCanonicalNodeCaches,
} from '@/lib/sync/saveCoordinator'
import { useWorkspaceUiStore, type AccentPreset, type ThemeMode } from '@/stores/ui'
import { TooltipProvider } from '@/components/ui/tooltip'
import { Toaster } from '@/components/ui/sonner'
import { StepUpDialog } from '@/components/StepUpDialog'

export type SystemState = 'loading' | 'ready' | 'setup_required' | 'unavailable'

const loadMotionFeatures = () =>
  import('@/lib/motion/motionFeatures').then((m) => m.domMax)

export function createAppQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 45_000,
        gcTime: 10 * 60_000,
        retry: 1,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
      },
    },
  })
}

export const appQueryClient = createAppQueryClient()

export interface BootstrapContextValue {
  systemState: SystemState
  initialized: boolean
  loading: boolean
  setup: SetupStatusSnapshot | null
  bootstrapped: boolean
  siteConfig: PublicSiteConfig
  session: SessionStatus
  me: MeResponse | null
  profile: UserProfile | null
  settings: UserSettings | null
  permissions: MyEffectivePermissions | null
  consoleUrl: string
  publicUrl: string
  realtimeStatus: RealtimeStatus
  isAdmin: boolean
  canCreateSpace: boolean
  refreshBootstrap: () => Promise<BootstrapSnapshot | null>
  setProfileLocal: (profile: UserProfile | null) => void
  setSettingsLocal: (settings: UserSettings | null) => void
  logout: () => Promise<void>
}

const BootstrapContext = createContext<BootstrapContextValue | null>(null)

export function useBootstrap(): BootstrapContextValue {
  const ctx = useContext(BootstrapContext)
  if (!ctx) {
    throw new Error('useBootstrap must be used inside AppProviders')
  }
  return ctx
}

function deriveIsAdmin(perms: MyEffectivePermissions | null): boolean {
  if (!perms) return false
  if (perms.isSuperAdmin || perms.isAdmin || perms.canAccessConsole) return true
  const list = perms.permissions ?? []
  return list.some((p) => p.startsWith('admin.') || p === '*')
}

function deriveCanCreateSpace(perms: MyEffectivePermissions | null): boolean {
  if (!perms) return false
  if (perms.isSuperAdmin || perms.isAdmin) return true
  const list = perms.permissions ?? []
  return list.includes('*') || list.includes('spaces.create') || list.includes('admin.spaces.write')
}

export interface AppProvidersProps {
  children: React.ReactNode
  queryClient?: QueryClient
}

export function AppProviders({ children, queryClient: externalQueryClient }: AppProvidersProps) {
  const [queryClient] = useState(() => externalQueryClient ?? appQueryClient)

  const [systemState, setSystemState] = useState<SystemState>('loading')
  const [initialized, setInitialized] = useState(false)
  const [loading, setLoading] = useState(true)
  const [setup, setSetup] = useState<SetupStatusSnapshot | null>(null)
  const [bootstrapped, setBootstrapped] = useState(true)
  const [siteConfig, setSiteConfig] = useState<PublicSiteConfig>(DEFAULT_PUBLIC_SITE_CONFIG)
  const [session, setSession] = useState<SessionStatus>({ authenticated: false })
  const [me, setMe] = useState<MeResponse | null>(null)
  const [permissions, setPermissions] = useState<MyEffectivePermissions | null>(null)
  const [consoleUrl, setConsoleUrl] = useState('http://localhost:5174')
  const [publicUrl, setPublicUrl] = useState('')
  const [realtimeStatus, setRealtimeStatus] = useState<RealtimeStatus>('idle')

  // Step-up dialog state
  const [stepUpState, setStepUpState] = useState<{ open: boolean; reason?: string }>({
    open: false,
  })
  const stepUpResolverRef = useRef<((ok: boolean) => void) | null>(null)

  const reducedMotion = useWorkspaceUiStore((s) => s.reducedMotion)
  const hydratePreferences = useWorkspaceUiStore((s) => s.hydratePreferences)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)
  const setAccentColor = useWorkspaceUiStore((s) => s.setAccentColor)
  const setReducedMotion = useWorkspaceUiStore((s) => s.setReducedMotion)
  const setUnreadNotifications = useWorkspaceUiStore((s) => s.setUnreadNotifications)
  const incrementUnreadNotifications = useWorkspaceUiStore((s) => s.incrementUnreadNotifications)
  const resetWorkspaceState = useWorkspaceUiStore((s) => s.resetWorkspaceState)

  const refreshBootstrap = useCallback(async (): Promise<BootstrapSnapshot | null> => {
    setLoading(true)
    try {
      const [snapshot, runtime] = await Promise.all([
        getBootstrapSnapshot(),
        getRuntimeEnv(),
      ])
      const mergedConfig = mergeSiteConfig(snapshot.siteConfig)
      setSetup(snapshot.setup)
      setBootstrapped(Boolean(snapshot.bootstrapped))
      setSiteConfig(mergedConfig)

      // Runtime env wins over baked defaults so prebuilt Docker images always link to real Console
      const resolvedConsoleUrl = (
        runtime.consoleUrl ||
        mergedConfig.portal.consoleUrl ||
        snapshot.setup?.defaults?.consoleUrlHint ||
        'http://localhost:5174'
      )
        .replace(/\/+$/, '')
        .replace(/\/setup\/?$/, '')
      setConsoleUrl(resolvedConsoleUrl)
      setPublicUrl(runtime.publicUrl || '')

      if (snapshot.setup && snapshot.setup.configured === false) {
        setSystemState('setup_required')
        setSession({ authenticated: false })
        setMe(null)
        setPermissions(null)
      } else {
        setSystemState('ready')
        setSession(snapshot.session ?? { authenticated: false })
        setMe(snapshot.me ?? null)
        setPermissions(snapshot.permissions ?? null)

        // Pure Vite SPA: apply preferred locale immediately without SSR hydration deferral
        const preferredLocale =
          snapshot.me?.settings?.locale || detectPreferredLocale(mergedConfig.defaultLocale)
        void switchLocale(preferredLocale, Boolean(snapshot.me?.settings?.locale))

        const serverSettings = snapshot.me?.settings
        if (serverSettings?.themeType) {
          setThemeMode(serverSettings.themeType as ThemeMode)
        }
        if (serverSettings?.accentColor) {
          const acc = serverSettings.accentColor as AccentPreset
          if (['blue', 'sakura', 'violet', 'emerald', 'amber'].includes(acc)) {
            setAccentColor(acc)
          }
        }
        if (typeof serverSettings?.reducedMotion === 'boolean') {
          setReducedMotion(serverSettings.reducedMotion)
        }
      }
      return snapshot
    } catch {
      setSystemState('unavailable')
      return null
    } finally {
      setInitialized(true)
      setLoading(false)
    }
  }, [setAccentColor, setReducedMotion, setThemeMode])

  // Hydrate client localStorage preferences & run initial bootstrap after mount
  useEffect(() => {
    hydratePreferences()
    const preferred = detectPreferredLocale()
    void switchLocale(preferred, false)
    void refreshBootstrap()
  }, [hydratePreferences, refreshBootstrap])

  // Register global Step-Up 2FA handler
  useEffect(() => {
    registerStepUpHandler(
      (err: KanriApiError) =>
        new Promise<boolean>((resolve) => {
          stepUpResolverRef.current = resolve
          const reason = err.code.includes('acl') ? 'acl' : 'download'
          setStepUpState({ open: true, reason })
        }),
    )
    return () => {
      registerStepUpHandler(null)
    }
  }, [])

  // Register global session invalidation handler
  useEffect(() => {
    return registerSessionInvalidatedHandler(() => {
      realtimeClient.stop()
      queryClient.clear()
      resetWorkspaceState()
      setSession({ authenticated: false })
      setMe(null)
      setPermissions(null)
    })
  }, [queryClient, resetWorkspaceState])

  // Wire RealtimeClient & live notification count when authenticated
  useEffect(() => {
    const unsubStatus = realtimeClient.subscribeStatus(setRealtimeStatus)
    if (!session.authenticated) {
      realtimeClient.stop()
      return unsubStatus
    }

    realtimeClient.configure({
      enabled: Boolean(siteConfig.portal.realtimeEnabled),
      baseUrl: siteConfig.portal.realtimeBaseUrl,
    })
    realtimeClient.start()

    if (siteConfig.features.notificationsEnabled) {
      notificationsAPI
        .listNotifications({ unreadOnly: true, pageSize: 1 })
        .then((res) => setUnreadNotifications(res.unreadCount))
        .catch(() => {})
    }

    const unsubEvents = realtimeClient.subscribe((msg) => {
      const lower = msg.type.toLowerCase()
      if (lower === 'notification.created') {
        incrementUnreadNotifications()
        void queryClient.invalidateQueries({ queryKey: ['notifications'] })
      } else if (lower === 'notification.read') {
        void queryClient.invalidateQueries({ queryKey: ['notifications'] })
      } else if (
        lower.includes('space') ||
        lower.includes('node') ||
        lower.includes('trash') ||
        lower.includes('acl')
      ) {
        if (msg.spaceId && msg.nodeId) {
          const rawVer = msg.payload.versionNo ?? msg.payload.currentVersionNo
          const versionNo =
            typeof rawVer === 'number'
              ? rawVer
              : typeof rawVer === 'string' && rawVer.trim() !== ''
                ? Number(rawVer)
                : undefined
          if (typeof versionNo === 'number' && Number.isFinite(versionNo)) {
            const updatedAt =
              typeof msg.payload.updatedAt === 'string' ? msg.payload.updatedAt : undefined
            const updatedBy =
              typeof msg.payload.updatedByName === 'string'
                ? msg.payload.updatedByName
                : typeof msg.payload.updatedBy === 'string'
                  ? msg.payload.updatedBy
                  : undefined
            syncCanonicalNodeCaches(queryClient, msg.spaceId, msg.nodeId, {
              currentVersionNo: versionNo,
              versionNo,
              updatedAt,
            })
            notifyExternalNodeVersion(msg.spaceId, msg.nodeId, {
              versionNo,
              updatedAt,
              updatedBy,
            })
          }
        }
        void queryClient.invalidateQueries({ queryKey: ['spaces'] })
        if (msg.spaceId) {
          void queryClient.invalidateQueries({ queryKey: ['tree', msg.spaceId] })
        }
      }
    })

    return () => {
      unsubEvents()
      unsubStatus()
      realtimeClient.stop()
    }
  }, [
    incrementUnreadNotifications,
    queryClient,
    session.authenticated,
    setUnreadNotifications,
    siteConfig.features.notificationsEnabled,
    siteConfig.portal.realtimeBaseUrl,
    siteConfig.portal.realtimeEnabled,
  ])

  const setProfileLocal = useCallback((profile: UserProfile | null) => {
    setMe((prev) => (profile ? { profile, settings: prev?.settings ?? {} } : null))
  }, [])

  const setSettingsLocal = useCallback((settings: UserSettings | null) => {
    setMe((prev) => (prev && settings ? { ...prev, settings } : prev))
  }, [])

  const logout = useCallback(async () => {
    try {
      await authAPI.logout()
    } catch {
      // ignore network error on logout
    } finally {
      realtimeClient.stop()
      queryClient.clear()
      resetWorkspaceState()
      setSession({ authenticated: false })
      setMe(null)
      setPermissions(null)
    }
  }, [queryClient, resetWorkspaceState])

  const value = useMemo<BootstrapContextValue>(
    () => ({
      systemState,
      initialized,
      loading,
      setup,
      bootstrapped,
      siteConfig,
      session,
      me,
      profile: me?.profile ?? null,
      settings: me?.settings ?? null,
      permissions,
      consoleUrl,
      publicUrl,
      realtimeStatus,
      isAdmin: deriveIsAdmin(permissions),
      canCreateSpace: deriveCanCreateSpace(permissions),
      refreshBootstrap,
      setProfileLocal,
      setSettingsLocal,
      logout,
    }),
    [
      systemState,
      initialized,
      loading,
      setup,
      bootstrapped,
      siteConfig,
      session,
      me,
      permissions,
      consoleUrl,
      publicUrl,
      realtimeStatus,
      refreshBootstrap,
      setProfileLocal,
      setSettingsLocal,
      logout,
    ],
  )

  return (
    <QueryClientProvider client={queryClient}>
      <LazyMotion features={loadMotionFeatures} strict>
        <MotionConfig reducedMotion={reducedMotion ? 'always' : 'user'}>
          <I18nextProvider i18n={i18n}>
            <TooltipProvider delayDuration={250}>
              <BootstrapContext.Provider value={value}>
                {children}
                <StepUpDialog
                  open={stepUpState.open}
                  reason={stepUpState.reason}
                  passkeysEnabled={Boolean(siteConfig.auth.passkeysEnabled)}
                  onResolve={(ok) => {
                    setStepUpState({ open: false })
                    const resolver = stepUpResolverRef.current
                    stepUpResolverRef.current = null
                    resolver?.(ok)
                  }}
                />
                <Toaster />
              </BootstrapContext.Provider>
            </TooltipProvider>
          </I18nextProvider>
        </MotionConfig>
      </LazyMotion>
    </QueryClientProvider>
  )
}
