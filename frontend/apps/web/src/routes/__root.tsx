import { AppShellProvider, FeishuWorkspaceShell, useAppShell } from '@kanri/app-shell'
import {
  Button,
  LIGHT_CANVAS_HEX,
  RefreshCw,
  StatusStage,
  getCriticalBootCss,
  getThemeBootInlineScript,
  type DesignSystemLinkRenderer,
} from '@kanri/design-system'
import { createWebHostPorts, isDynamicImportChunkError } from '@kanri/host-ports'
import { negotiateAcceptLanguage, resolveTextDirection, type SupportedLocale } from '@kanri/i18n'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  HeadContent,
  Outlet,
  Scripts,
  createRootRoute,
  useRouter,
  useRouterState,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { createServerFn } from '@tanstack/react-start'
import { getRequestHeader } from '@tanstack/react-start/server'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import appCss from '../styles.css?url'

const getBootstrapContext = createServerFn({ method: 'GET' }).handler(async () => {
  const acceptLanguage = getRequestHeader('accept-language')
  const defaultLocale = process.env.KANRI_DEFAULT_LOCALE || 'zh-Hans'
  const locale = negotiateAcceptLanguage(
    acceptLanguage,
    negotiateAcceptLanguage(defaultLocale, 'zh-Hans'),
  )
  return {
    locale,
    dir: resolveTextDirection(locale),
  }
})

export const Route = createRootRoute({
  loader: () => getBootstrapContext(),
  head: () => ({
    meta: [
      { charSet: 'utf-8' },
      { name: 'viewport', content: 'width=device-width, initial-scale=1, viewport-fit=cover' },
      { name: 'theme-color', content: LIGHT_CANVAS_HEX },
      { title: 'Kanri' },
    ],
    links: [{ rel: 'stylesheet', href: appCss }],
  }),
  notFoundComponent: RootNotFound,
  errorComponent: RootErrorBoundary,
  component: RootComponent,
})

function RootNotFound() {
  const { t } = useAppShell()
  return (
    <FeishuWorkspaceShell>
      <StatusStage
        code={404}
        testId="root-not-found"
        title={t('status.404.title')}
        description={t('status.404.desc')}
        action={
          <Button variant="primary" shape="capsule" href="/">
            {t('status.backHome')}
          </Button>
        }
      />
    </FeishuWorkspaceShell>
  )
}

function RootErrorBoundary({ error, reset }: ErrorComponentProps) {
  const { ports, t, networkStatus } = useAppShell()
  const router = useRouter()
  const isChunkSkew = isDynamicImportChunkError(error)
  const isOffline = networkStatus === 'offline' || !ports.navigation.isOnline()

  useEffect(() => {
    if (!isChunkSkew || isOffline || typeof window === 'undefined') return
    ports.navigation.attemptVersionSkewReload(window.location.href)
  }, [isChunkSkew, isOffline, ports.navigation])

  return (
    <FeishuWorkspaceShell>
      <StatusStage
        code={isOffline ? 'offline' : 500}
        testId="root-error-stage"
        title={isOffline ? t('status.offline.title') : isChunkSkew ? t('error.versionSkewTitle') : t('status.500.title')}
        description={isOffline ? t('status.offline.desc') : isChunkSkew ? t('error.versionSkewDesc') : t('status.500.desc')}
        action={
          <Button
            variant="primary"
            shape="capsule"
            leadingIcon={<RefreshCw size={15} />}
            onClick={() => {
              reset()
              void router.invalidate()
            }}
          >
            {isChunkSkew ? t('error.reloadApp') : t('common.retry')}
          </Button>
        }
      />
    </FeishuWorkspaceShell>
  )
}

function RootComponent() {
  const { locale, dir } = Route.useLoaderData()
  const router = useRouter()
  const isRoutePending = useRouterState({
    select: s => s.isLoading || s.status === 'pending',
  })
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { staleTime: 30_000, retry: 1 },
        },
      }),
  )
  const [ports] = useState(() => createWebHostPorts())

  const renderRouterLink = useCallback<DesignSystemLinkRenderer>(
    ({ href, onClick, children, ...rest }) => (
      <a
        {...rest}
        href={href}
        onClick={event => {
          onClick?.(event)
          if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
            return
          }
          event.preventDefault()
          void router.navigate({ href })
        }}
      >
        {children}
      </a>
    ),
    [router],
  )

  return (
    <RootDocument locale={locale} dir={dir}>
      <QueryClientProvider client={queryClient}>
        <AppShellProvider
          ports={ports}
          initialLocale={locale}
          renderLink={renderRouterLink}
          routeLoading={isRoutePending}
        >
          <Outlet />
        </AppShellProvider>
      </QueryClientProvider>
    </RootDocument>
  )
}

function RootDocument({
  locale,
  dir,
  children,
}: Readonly<{ locale: SupportedLocale; dir: 'ltr' | 'rtl'; children: ReactNode }>) {
  return (
    <html lang={locale} dir={dir} suppressHydrationWarning>
      <head>
        <style href="dkf-critical" precedence="dkf-critical" data-dkf-critical="true">
          {getCriticalBootCss()}
        </style>
        <HeadContent />
        <script data-dkf-boot="true" dangerouslySetInnerHTML={{ __html: getThemeBootInlineScript() }} />
      </head>
      <body>
        {children}
        <Scripts />
      </body>
    </html>
  )
}
