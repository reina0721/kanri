import { useEffect } from 'react'
import { Outlet, useLocation, useNavigate } from '@tanstack/react-router'
import { Loader2, RefreshCw, ServerOff } from 'lucide-react'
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
import { AppSidebar } from '@/components/layout/app-sidebar'
import { hasRouteAccess } from '@/components/layout/data/sidebar-data'
import { SkipToMain } from '@/components/skip-to-main'
import { ForbiddenError } from '@/features/errors/forbidden'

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
    return (
      <div className='flex h-screen items-center justify-center'>
        <Loader2 className='size-6 animate-spin text-muted-foreground' />
      </div>
    )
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
