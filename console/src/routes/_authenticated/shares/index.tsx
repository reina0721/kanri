import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { SharesPage, type SharesSearchState } from '@/features/shares'

const VALID_STATUS = new Set(['active', 'expired', 'revoked', 'all'])

export const Route = createFileRoute('/_authenticated/shares/')({
  validateSearch: (search: Record<string, unknown>): SharesSearchState => {
    const status =
      typeof search.status === 'string' && VALID_STATUS.has(search.status)
        ? (search.status as SharesSearchState['status'])
        : undefined
    const accessScope =
      search.accessScope === 'public' || search.accessScope === 'internal'
        ? search.accessScope
        : undefined
    return {
      status,
      accessScope,
      spaceId: typeof search.spaceId === 'string' && search.spaceId ? search.spaceId : undefined,
      q: typeof search.q === 'string' && search.q ? search.q : undefined,
    }
  },
  component: function SharesRouteComponent() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleSearchChange = useCallback(
      (next: SharesSearchState) => {
        void navigate({ search: next, replace: true })
      },
      [navigate],
    )
    return <SharesPage initialSearch={search} onSearchChange={handleSearchChange} />
  },
})
