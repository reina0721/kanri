import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { SpacesPage, type SpacesSearchParams } from '@/features/spaces'

export const Route = createFileRoute('/_authenticated/spaces/')({
  validateSearch: (search: Record<string, unknown>): SpacesSearchParams => {
    const rawStatus = search.status
    const rawOwnership = search.ownership
    const rawHealth = search.health
    const rawPage = Number(search.page)
    return {
      status: rawStatus === 'active' || rawStatus === 'archived' ? rawStatus : undefined,
      ownership:
        rawOwnership === 'department' ||
        rawOwnership === 'co_governed' ||
        rawOwnership === 'independent'
          ? rawOwnership
          : undefined,
      health:
        rawHealth === 'needs_attention' || rawHealth === 'orphan' || rawHealth === 'warning'
          ? rawHealth
          : undefined,
      q: typeof search.q === 'string' && search.q.trim() ? search.q : undefined,
      page: Number.isInteger(rawPage) && rawPage > 1 ? rawPage : undefined,
    }
  },
  component: function SpacesRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleSearchChange = useCallback(
      (next: SpacesSearchParams) => {
        if (
          (search.status ?? undefined) === next.status &&
          (search.ownership ?? undefined) === next.ownership &&
          (search.health ?? undefined) === next.health &&
          (search.q ?? undefined) === next.q &&
          (search.page ?? undefined) === next.page
        ) {
          return
        }
        void navigate({ search: next, replace: true })
      },
      [navigate, search.health, search.ownership, search.page, search.q, search.status],
    )
    return <SpacesPage initialSearch={search} onSearchChange={handleSearchChange} />
  },
})
