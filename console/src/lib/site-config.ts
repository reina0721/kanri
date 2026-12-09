import { queryOptions, useQuery } from '@tanstack/react-query'
import type { components } from '../../../backend/extensions/domains/site/runtimeconfig/site-config.generated'
import { apiRequest } from './api-client'

type PublicSiteConfig = components['schemas']['SiteConfigView']

export const publicSiteConfigQuery = queryOptions({
  queryKey: ['public-site-config'] as const,
  queryFn: ({ signal }) => apiRequest<PublicSiteConfig>({
    url: '/api/v1/site/config',
    signal,
    headers: { 'Cache-Control': 'no-cache' },
  }),
})

export function usePublicSiteConfig() {
  return useQuery(publicSiteConfigQuery).data
}
