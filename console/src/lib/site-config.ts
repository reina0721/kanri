import { queryOptions, useQuery } from '@tanstack/react-query'
import type { components } from '../../../backend/extensions/domains/site/runtimeconfig/site-config.generated'
import { useAuthStore } from '@/stores/auth-store'
import { apiRequest } from './api-client'
import { PUBLIC_SITE_CONFIG_QUERY_KEY } from './query-client'

export type PublicSiteConfig = components['schemas']['SiteConfigView']

export const publicSiteConfigQuery = queryOptions({
  queryKey: PUBLIC_SITE_CONFIG_QUERY_KEY,
  queryFn: ({ signal }) => apiRequest<PublicSiteConfig>({
    url: '/api/v1/site/config',
    signal,
    headers: { 'Cache-Control': 'no-cache' },
  }),
})

export function usePublicSiteConfig() {
  const canFetch = useAuthStore(
    (s) => !s.loading && (s.setupStatus === null || s.setupStatus.configured),
  )
  return useQuery({ ...publicSiteConfigQuery, enabled: canFetch }).data
}
