import { ErrorBoundary } from '@/components/ErrorBoundary'
import { TooltipProvider } from '@kanri/design-system/office'
import RequireAuth from '@/features/auth/RequireAuth'
import { SystemUnconfiguredView } from '@/features/setup/SystemUnconfiguredView'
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
import { createBrowserRouter, RouterProvider, useLocation } from 'react-router'
import { Toaster } from 'sonner'
import './App.css'

const SpaceHomeView = lazy(() =>
  import('@/features/workspace/NodeWorkspaceView').then((m) => ({
    default: m.SpaceHomeView,
  })),
)
const NodeWorkspaceView = lazy(() =>
  import('@/features/workspace/NodeWorkspaceView').then((m) => ({
    default: m.NodeWorkspaceView,
  })),
)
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
const ActionableInboxView = lazy(() =>
  import('@/features/inbox/ActionableInboxView').then((m) => ({ default: m.ActionableInboxView })),
)
const MyDriveView = lazy(() =>
  import('@/features/workspace/MyDriveView').then((m) => ({ default: m.MyDriveView })),
)
const NotFoundView = lazy(() =>
  import('@/features/workspace/NotFoundView').then((m) => ({ default: m.NotFoundView })),
)
const BasesDirectoryView = lazy(() =>
  import('@/features/bitable/BasesDirectoryView').then((m) => ({ default: m.BasesDirectoryView })),
)
const CalendarView = lazy(() =>
  import('@/features/calendar/CalendarView').then((m) => ({ default: m.CalendarView })),
)
const PublicBitableFormPage = lazy(() =>
  import('@/features/bitable/BitableFormView').then((m) => ({ default: m.PublicBitableFormPage })),
)
const TasksCenterView = lazy(() =>
  import('@/features/tasks/TasksCenterView').then((m) => ({ default: m.TasksCenterView })),
)
const TemplateCenterView = lazy(() =>
  import('@/features/templates/TemplateCenterView').then((m) => ({
    default: m.TemplateCenterView,
  })),
)
const WorkspaceAgentView = lazy(() =>
  import('@/features/ai/WorkspaceAgentView').then((m) => ({
    default: m.WorkspaceAgentView,
  })),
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
          { path: '/form/:token', element: <LazyRoute><PublicBitableFormPage /></LazyRoute> },
          {
            path: '/',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <SpaceHomeView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/inbox',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <ActionableInboxView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/drive',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <MyDriveView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/bases',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <BasesDirectoryView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/calendar',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <CalendarView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/tasks',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <TasksCenterView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/templates',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <TemplateCenterView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
          {
            path: '/ai',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <WorkspaceAgentView />
                </LazyRoute>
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
                <LazyRoute>
                  <SpaceHomeView />
                </LazyRoute>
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
                <LazyRoute>
                  <NodeWorkspaceView />
                </LazyRoute>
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
          {
            path: '*',
            element: (
              <ProtectedShell>
                <LazyRoute>
                  <NotFoundView />
                </LazyRoute>
              </ProtectedShell>
            ),
          },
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
