import { ErrorBoundary } from '@/components/ErrorBoundary'
import { TooltipProvider } from '@/components/ui/tooltip'
import RequireAuth from '@/features/auth/RequireAuth'
import { SystemUnconfiguredView } from '@/features/setup/SystemUnconfiguredView'
import { NodeWorkspaceView, SpaceHomeView } from '@/features/workspace/NodeWorkspaceView'
import AppLayout from '@/layout/AppLayout'
import { BASE_PATH } from '@/lib/config'
import '@/lib/i18n'
import { useFavoritesStore } from '@/stores/favorites'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import { useUserSettingsStore } from '@/stores/userSettings'
import useApplyDesignMode from '@/useApplyDesignMode'
import { Loader2 } from 'lucide-react'
import { lazy, Suspense, useEffect, useMemo } from 'react'
import { createBrowserRouter, Navigate, RouterProvider, useLocation } from 'react-router'
import { Toaster } from 'sonner'
import './App.css'

const LoginForm = lazy(() => import('@/features/auth/LoginForm'))
const RegisterPage = lazy(() => import('@/features/auth/RegisterPage'))
const ForgotPasswordPage = lazy(() => import('@/features/auth/ForgotPasswordPage'))
const MagicLinkVerifyPage = lazy(() => import('@/features/auth/MagicLinkVerifyPage'))
const DesktopAuthorizePage = lazy(() => import('@/features/auth/DesktopAuthorizePage'))
const ShareLandingPage = lazy(() => import('@/features/shares/ShareLandingPage'))
const TrashPage = lazy(() =>
  import('@/features/trash/TrashPage').then((m) => ({ default: m.TrashPage })),
)
const SettingsPage = lazy(() =>
  import('@/features/settings/SettingsPage').then((m) => ({ default: m.SettingsPage })),
)
const SpaceSettingsPage = lazy(() =>
  import('@/features/spaces/SpaceSettingsPage').then((m) => ({ default: m.SpaceSettingsPage })),
)
const TagsSummaryView = lazy(() =>
  import('@/features/workspace/TagsSummaryView').then((m) => ({ default: m.TagsSummaryView })),
)
const RecentFilesView = lazy(() =>
  import('@/features/workspace/RecentFilesView').then((m) => ({ default: m.RecentFilesView })),
)
const MySharesView = lazy(() =>
  import('@/features/workspace/MySharesView').then((m) => ({ default: m.MySharesView })),
)

function RouteFallback() {
  return (
    <div className="flex min-h-[40vh] items-center justify-center text-muted-foreground">
      <Loader2 className="size-6 animate-spin" />
    </div>
  )
}

function LazyRoute({ children }: { children: React.ReactNode }) {
  return <Suspense fallback={<RouteFallback />}>{children}</Suspense>
}

function ProtectedShell({ children }: { children: React.ReactNode }) {
  const location = useLocation()
  return (
    <RequireAuth>
      <AppLayout>
        <ErrorBoundary resetKey={location.pathname}>{children}</ErrorBoundary>
      </AppLayout>
    </RequireAuth>
  )
}

export default function App() {
  useApplyDesignMode()

  const bootstrap = useSessionStore((s) => s.bootstrap)
  const systemState = useSessionStore((s) => s.systemState)
  const profile = useSessionStore((s) => s.profile)
  const settings = useSessionStore((s) => s.settings)

  const loadSpaces = useSpacesStore((s) => s.loadSpaces)
  const resetSpaces = useSpacesStore((s) => s.reset)
  const loadFavorites = useFavoritesStore((s) => s.loadFavorites)
  const clearFavorites = useFavoritesStore((s) => s.clearFavorites)
  const hydrateFromServer = useUserSettingsStore((s) => s.hydrateFromServer)

  useEffect(() => {
    void bootstrap()
  }, [bootstrap])

  useEffect(() => {
    if (profile?.accountId) {
      void loadSpaces()
      void loadFavorites()
    } else {
      resetSpaces()
      clearFavorites()
    }
  }, [profile?.accountId, loadSpaces, resetSpaces, loadFavorites, clearFavorites])

  useEffect(() => {
    if (settings) {
      hydrateFromServer(settings)
    }
  }, [settings, hydrateFromServer])

  const router = useMemo(
    () =>
      createBrowserRouter(
        [
          { path: '/login', element: <LazyRoute><LoginForm /></LazyRoute> },
          { path: '/register', element: <LazyRoute><RegisterPage /></LazyRoute> },
          { path: '/forgot-password', element: <LazyRoute><ForgotPasswordPage /></LazyRoute> },
          { path: '/auth/magic-link', element: <LazyRoute><MagicLinkVerifyPage /></LazyRoute> },
          {
            path: '/auth/desktop',
            element: (
              <RequireAuth>
                <LazyRoute>
                  <DesktopAuthorizePage />
                </LazyRoute>
              </RequireAuth>
            ),
          },
          { path: '/share/:token', element: <LazyRoute><ShareLandingPage /></LazyRoute> },
          {
            path: '/',
            element: (
              <ProtectedShell>
                <SpaceHomeView />
              </ProtectedShell>
            ),
          },
          {
            path: '/tags',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <TagsSummaryView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/recent',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <RecentFilesView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/shares',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <MySharesView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/s/:spaceId',
            element: (
              <ProtectedShell>
                <SpaceHomeView />
              </ProtectedShell>
            ),
          },
          {
            path: '/s/:spaceId/settings',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <SpaceSettingsPage />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/s/:spaceId/node/:nodeId',
            element: (
              <ProtectedShell>
                <NodeWorkspaceView />
              </ProtectedShell>
            ),
          },
          {
            path: '/s/:spaceId/trash',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <TrashPage />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/settings',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <SettingsPage />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          { path: '*', element: <Navigate to="/" replace /> },
        ],
        { basename: BASE_PATH || undefined },
      ),
    [],
  )

  return (
    <TooltipProvider delayDuration={300}>
      <Toaster richColors position="bottom-right" />
      <ErrorBoundary>
        {systemState === 'checking' ? (
          <div className="min-h-screen flex items-center justify-center bg-background">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
          </div>
        ) : systemState === 'unconfigured' || systemState === 'unreachable' ? (
          <SystemUnconfiguredView mode={systemState} />
        ) : (
          <RouterProvider router={router} />
        )}
      </ErrorBoundary>
    </TooltipProvider>
  )
}
