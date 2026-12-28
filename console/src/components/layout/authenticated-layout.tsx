import { useEffect } from 'react'
import { Outlet, useLocation, useNavigate } from '@tanstack/react-router'
import { RefreshCw, ServerOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { buildRedirectFromLocation, isAuthRoutePath } from '@/lib/auth-redirect'
import { getCookie } from '@/lib/cookies'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { LayoutProvider } from '@/context/layout-provider'
import { SearchProvider } from '@/context/search-provider'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { Skeleton } from '@/components/ui/skeleton'
import { AppSidebar } from '@/components/layout/app-sidebar'
import { hasRouteAccess } from '@/components/layout/data/sidebar-data'
import { SkipToMain } from '@/components/skip-to-main'
import { ForbiddenError } from '@/features/errors/forbidden'

function ConsoleBootstrapSkeleton({ sidebarOpen }: { sidebarOpen: boolean }) {
  return (
    <div
      className='flex min-h-svh w-full bg-background'
      aria-busy='true'
      data-testid='console-bootstrap-skeleton'
    >
      {/* Left sidebar rail skeleton matching AppSidebar width */}
      <aside
        aria-hidden='true'
        className={cn(
          'hidden shrink-0 flex-col border-e border-sidebar-border bg-sidebar md:flex',
          sidebarOpen ? 'w-64' : 'w-12',
        )}
      >
        <div
          className={cn(
            'flex h-16 items-center gap-2.5 border-b border-sidebar-border/50 px-3',
            !sidebarOpen && 'justify-center px-2',
          )}
        >
          <Skeleton className='size-8 shrink-0 rounded-lg' />
          {sidebarOpen && (
            <div className='flex flex-1 flex-col gap-1.5'>
              <Skeleton className='h-3.5 w-24' />
              <Skeleton className='h-2.5 w-16' />
            </div>
          )}
        </div>

        <div className={cn('flex flex-1 flex-col gap-5 p-3', !sidebarOpen && 'items-center px-2')}>
          {[4, 4, 3].map((count, groupIdx) => (
            <div key={groupIdx} className='flex w-full flex-col gap-1.5'>
              {sidebarOpen && <Skeleton className='mb-1 h-2.5 w-16' />}
              {Array.from({ length: count }).map((_, rowIdx) => (
                <div
                  key={rowIdx}
                  className={cn(
                    'flex h-8 items-center gap-2.5 rounded-md px-2',
                    !sidebarOpen && 'justify-center px-0',
                  )}
                >
                  <Skeleton className='size-4 shrink-0 rounded-sm' />
                  {sidebarOpen && (
                    <Skeleton
                      className='h-3'
                      style={{ width: `${58 + ((groupIdx * 11 + rowIdx * 17) % 30)}%` }}
                    />
                  )}
                </div>
              ))}
            </div>
          ))}
        </div>

        <div
          className={cn(
            'flex items-center gap-2.5 border-t border-sidebar-border/50 p-3',
            !sidebarOpen && 'justify-center px-2',
          )}
        >
          <Skeleton className='size-8 shrink-0 rounded-lg' />
          {sidebarOpen && (
            <div className='flex flex-1 flex-col gap-1.5'>
              <Skeleton className='h-3 w-24' />
              <Skeleton className='h-2.5 w-32' />
            </div>
          )}
        </div>
      </aside>

      {/* Main workspace column skeleton matching ConsoleHeader + Main */}
      <div className='flex min-w-0 flex-1 flex-col' aria-hidden='true'>
        <header className='sticky top-0 z-10 flex h-16 items-center gap-3 border-b border-border/60 bg-background/95 px-4'>
          <Skeleton className='size-7 rounded-md' />
          <div className='h-6 w-px bg-border' />
          <Skeleton className='h-8 w-44 rounded-md sm:w-64' />
          <div className='ms-auto flex items-center gap-2'>
            <Skeleton className='h-8 w-8 rounded-md sm:w-24' />
            <Skeleton className='size-8 rounded-md' />
            <Skeleton className='size-8 rounded-md' />
            <Skeleton className='size-8 rounded-full' />
          </div>
        </header>

        <div className='mx-auto w-full max-w-7xl flex-1 space-y-6 px-4 py-6'>
          <div className='flex flex-wrap items-center justify-between gap-4'>
            <div className='space-y-2'>
              <Skeleton className='h-7 w-56' />
              <Skeleton className='h-4 w-80 max-w-full' />
            </div>
            <Skeleton className='h-8 w-24 rounded-md' />
          </div>

          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            {Array.from({ length: 4 }).map((_, idx) => (
              <div
                key={idx}
                className='space-y-3 rounded-xl border border-border/60 bg-card p-5'
              >
                <div className='flex items-center justify-between'>
                  <Skeleton className='h-3.5 w-24' />
                  <Skeleton className='size-4 rounded-sm' />
                </div>
                <Skeleton className='h-7 w-20' />
                <Skeleton className='h-3 w-32' />
              </div>
            ))}
          </div>

          <div className='rounded-xl border border-border/60 bg-card'>
            <div className='flex items-center justify-between border-b border-border/50 px-6 py-4'>
              <div className='space-y-1.5'>
                <Skeleton className='h-4 w-36' />
                <Skeleton className='h-3 w-64 max-w-full' />
              </div>
              <Skeleton className='h-8 w-28 rounded-md' />
            </div>
            <div className='divide-y divide-border/40 px-6'>
              {Array.from({ length: 5 }).map((_, idx) => (
                <div key={idx} className='flex items-center gap-4 py-3.5'>
                  <Skeleton className='h-4 w-40' />
                  <Skeleton className='h-5 w-16 rounded-full' />
                  <Skeleton className='hidden h-4 w-28 sm:block' />
                  <Skeleton className='ms-auto h-4 w-20' />
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

type AuthenticatedLayoutProps = {
  children?: React.ReactNode
}

export function AuthenticatedLayout({ children }: AuthenticatedLayoutProps) {
  const { t } = useTranslation()
  const defaultOpen = getCookie('sidebar_state') !== 'false'
  const navigate = useNavigate()
  const location = useLocation()
  const initialized = useAuthStore((s) => s.initialized)
  const loading = useAuthStore((s) => s.loading)
  const setupStatus = useAuthStore((s) => s.setupStatus)
  const bootstrapped = useAuthStore((s) => s.bootstrapped)
  const backendUnreachable = useAuthStore((s) => s.backendUnreachable)
  const profile = useAuthStore((s) => s.profile)
  const permissions = useAuthStore((s) => s.permissions)
  const isSuperAdmin = useAuthStore((s) => s.isSuperAdmin)
  const bootstrap = useAuthStore((s) => s.auth.bootstrap)

  useEffect(() => {
    if (!initialized) {
      void bootstrap()
    }
  }, [initialized, bootstrap])

  useEffect(() => {
    if (!initialized || backendUnreachable) return
    if (setupStatus && !setupStatus.configured) {
      void navigate({ to: '/setup', replace: true })
      return
    }
    if (bootstrapped === false) {
      void navigate({ to: '/bootstrap', replace: true })
      return
    }
    if (!profile) {
      if (isAuthRoutePath(location.pathname)) return
      const currentTarget = buildRedirectFromLocation(
        location.pathname,
        location.searchStr,
        location.hash,
      )
      void navigate({
        to: '/sign-in',
        search: currentTarget ? { redirect: currentTarget } : {},
        replace: true,
      })
    }
  }, [
    initialized,
    backendUnreachable,
    setupStatus,
    bootstrapped,
    profile,
    navigate,
    location.pathname,
    location.searchStr,
    location.hash,
  ])

  if (initialized && backendUnreachable) {
    return (
      <div className='flex min-h-screen items-center justify-center bg-background p-4'>
        <Card className='w-full max-w-md'>
          <CardHeader className='text-center space-y-2'>
            <div className='mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-destructive/10 text-destructive'>
              <ServerOff className='size-6' />
            </div>
            <CardTitle>{t('setup.unreachableTitle')}</CardTitle>
            <CardDescription>{t('setup.unreachableDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <Button
              className='w-full'
              onClick={() => void bootstrap()}
              disabled={loading}
            >
              <RefreshCw className={cn('mr-2 size-4', loading && 'animate-spin')} />
              {t('setup.retryButton')}
            </Button>
          </CardContent>
        </Card>
      </div>
    )
  }

  if (!initialized || !profile || (setupStatus && !setupStatus.configured)) {
    return <ConsoleBootstrapSkeleton sidebarOpen={defaultOpen} />
  }

  const routeAllowed = hasRouteAccess(location.pathname, permissions, isSuperAdmin)

  return (
    <SearchProvider>
      <LayoutProvider>
        <SidebarProvider defaultOpen={defaultOpen}>
          <SkipToMain />
          <AppSidebar />
          <SidebarInset
            className={cn(
              '@container/content',
              'has-data-[layout=fixed]:h-svh',
              'peer-data-[variant=inset]:has-data-[layout=fixed]:h-[calc(100svh-(var(--spacing)*4))]'
            )}
          >
            {routeAllowed ? (children ?? <Outlet />) : <ForbiddenError />}
          </SidebarInset>
        </SidebarProvider>
      </LayoutProvider>
    </SearchProvider>
  )
}
