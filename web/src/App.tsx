import { ErrorBoundary } from '@/components/ErrorBoundary'
import { TooltipProvider } from '@/components/ui/tooltip'
import LoginForm from '@/features/auth/LoginForm'
import MagicLinkVerifyPage from '@/features/auth/MagicLinkVerifyPage'
import RequireAuth from '@/features/auth/RequireAuth'
import { SettingsPage } from '@/features/settings/SettingsPage'
import { SystemUnconfiguredView } from '@/features/setup/SystemUnconfiguredView'
import ShareLandingPage from '@/features/shares/ShareLandingPage'
import { TrashPage } from '@/features/trash/TrashPage'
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
import { useEffect, useMemo } from 'react'
import { createBrowserRouter, Navigate, RouterProvider, useLocation } from 'react-router'
import { Toaster } from 'sonner'
import './App.css'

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
          { path: '/login', element: <LoginForm /> },
          { path: '/auth/magic-link', element: <MagicLinkVerifyPage /> },
          { path: '/share/:token', element: <ShareLandingPage /> },
          {
            path: '/',
            element: (
              <ProtectedShell>
                <SpaceHomeView />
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
                <TrashPage />
              </ProtectedShell>
            ),
          },
          {
            path: '/settings',
            element: (
              <ProtectedShell>
                <SettingsPage />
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
