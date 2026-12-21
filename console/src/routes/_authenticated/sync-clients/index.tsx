import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { SyncClientsPage, type SyncClientsSearchState } from '@/features/sync-clients'

export const Route = createFileRoute('/_authenticated/sync-clients/')({
  validateSearch: (search: Record<string, unknown>): SyncClientsSearchState => ({
    q: typeof search.q === 'string' && search.q ? search.q : undefined,
    platform: typeof search.platform === 'string' && search.platform ? search.platform : undefined,
    includeRevoked:
      search.includeRevoked === true || search.includeRevoked === 'true' ? true : undefined,
  }),
  component: function SyncClientsRouteComponent() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleSearchChange = useCallback(
      (next: SyncClientsSearchState) => {
        void navigate({ search: next, replace: true })
      },
      [navigate],
    )
    return <SyncClientsPage initialSearch={search} onSearchChange={handleSearchChange} />
  },
})
