import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import {
  GovernancePage,
  type GovernanceSearchState,
  type GovernanceTab,
} from '@/features/governance'

const VALID_APPROVAL_STATUSES = new Set([
  'pending',
  'approved',
  'rejected',
  'withdrawn',
  'expired',
  'all',
])

export const Route = createFileRoute('/_authenticated/governance/')({
  validateSearch: (search: Record<string, unknown>): GovernanceSearchState => {
    const tab: GovernanceTab | undefined =
      search.tab === 'locks' ? 'locks' : search.tab === 'approvals' ? 'approvals' : undefined
    const status =
      typeof search.status === 'string' && VALID_APPROVAL_STATUSES.has(search.status)
        ? search.status
        : undefined
    const lockKind =
      search.lockKind === 'exclusive' || search.lockKind === 'advisory'
        ? search.lockKind
        : undefined
    return {
      tab,
      spaceId: typeof search.spaceId === 'string' && search.spaceId ? search.spaceId : undefined,
      status,
      overdue: search.overdue === true || search.overdue === 'true' ? true : undefined,
      escalated: search.escalated === true || search.escalated === 'true' ? true : undefined,
      lockSpaceId:
        typeof search.lockSpaceId === 'string' && search.lockSpaceId
          ? search.lockSpaceId
          : undefined,
      lockKind,
    }
  },
  component: function GovernanceRouteComponent() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleSearchChange = useCallback(
      (next: GovernanceSearchState) => {
        void navigate({ search: next, replace: true })
      },
      [navigate],
    )
    return (
      <GovernancePage
        initialSearch={search}
        onSearchChange={handleSearchChange}
      />
    )
  },
})
