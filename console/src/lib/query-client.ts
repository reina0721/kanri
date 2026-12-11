import { QueryCache, QueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { KanriAdminError } from './api-client'

export const PUBLIC_SITE_CONFIG_QUERY_KEY = ['public-site-config'] as const

let unauthorizedHandler: (() => void) | null = null
let bearerUnauthorizedHandler: (() => void) | null = null

export function registerAuth401Handler(handler: () => void) {
  unauthorizedHandler = handler
}

export function registerBearer401Handler(handler: () => void) {
  bearerUnauthorizedHandler = handler
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: false,
      refetchOnWindowFocus: false,
      staleTime: 60 * 1000,
    },
    mutations: {
      onError: (error) => {
        if (error instanceof KanriAdminError) {
          toast.error(error.message)
        }
      },
    },
  },
  queryCache: new QueryCache({
    onError: (error) => {
      if (error instanceof KanriAdminError && error.status === 401) {
        if (error.usedBearerToken) {
          bearerUnauthorizedHandler?.()
          return
        }
        queryClient.clear()
        unauthorizedHandler?.()
      }
    },
  }),
})
