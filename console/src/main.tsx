import { StrictMode } from 'react'
import ReactDOM from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider, createRouter } from '@tanstack/react-router'
import { buildRedirectFromLocation, isAuthRoutePath } from '@/lib/auth-redirect'
import i18next from '@/lib/i18n'
import {
  queryClient,
  registerAuth401Handler,
  registerBearer401Handler,
} from '@/lib/query-client'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { DirectionProvider } from './context/direction-provider'
import { FontProvider } from './context/font-provider'
import { ThemeProvider } from './context/theme-provider'
import { routeTree } from './routeTree.gen'
import './styles/index.css'

const router = createRouter({
  routeTree,
  context: { queryClient },
  defaultPreload: 'intent',
  defaultPreloadStaleTime: 0,
})

registerAuth401Handler(() => {
  const loc = router.state.location
  if (isAuthRoutePath(loc.pathname)) {
    if (useAuthStore.getState().profile) {
      useAuthStore.getState().auth.reset()
    }
    return
  }
  useAuthStore.getState().auth.reset()
  const redirect = buildRedirectFromLocation(loc.pathname, loc.searchStr, loc.hash)
  void router.navigate({
    to: '/sign-in',
    search: redirect ? { redirect } : undefined,
    replace: true,
  })
})

registerBearer401Handler(() => {
  useAuthStore.getState().auth.clearBearerSession()
  toast.error(i18next.t('elevated.unlockRequired'))
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

const rootElement = document.getElementById('root')!
if (!rootElement.hasAttribute('data-mounted')) {
  rootElement.setAttribute('data-mounted', 'true')
  document.documentElement.removeAttribute('data-boot-sidebar')
  // Start single-flight bootstrap before initial render so SiteBranding reuses snap.siteConfig
  // without issuing a duplicate /api/v1/site/config request or triggering Setup Mode 503s.
  void useAuthStore.getState().auth.bootstrap()
  const root = ReactDOM.createRoot(rootElement)
  root.render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>
          <FontProvider>
            <DirectionProvider>
              <RouterProvider router={router} />
            </DirectionProvider>
          </FontProvider>
        </ThemeProvider>
      </QueryClientProvider>
    </StrictMode>
  )
}
