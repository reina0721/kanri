import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { KanriAdminError, registerApi401Handler } from './api-client'

export const PUBLIC_SITE_CONFIG_QUERY_KEY = ['public-site-config'] as const

let unauthorizedHandler: (() => void) | null = null
let bearerUnauthorizedHandler: (() => void) | null = null

export function registerAuth401Handler(handler: () => void) {
  unauthorizedHandler = handler
}

export function registerBearer401Handler(handler: () => void) {
  bearerUnauthorizedHandler = handler
}

function handleUnauthorized401(usedBearerToken: boolean) {
  if (usedBearerToken) {
    bearerUnauthorizedHandler?.()
    return
  }
  queryClient.clear()
  unauthorizedHandler?.()
}

registerApi401Handler(handleUnauthorized401)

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
        handleUnauthorized401(Boolean(error.usedBearerToken))
      }
    },
  }),
  mutationCache: new MutationCache({
    onError: (error) => {
      if (error instanceof KanriAdminError && error.status === 401) {
        handleUnauthorized401(Boolean(error.usedBearerToken))
      }
    },
  }),
})
