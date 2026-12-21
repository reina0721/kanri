import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { GovernancePage, type GovernanceTab } from '@/features/governance'

export const Route = createFileRoute('/_authenticated/governance/')({
  validateSearch: (search: Record<string, unknown>): { tab?: GovernanceTab } => ({
    tab: search.tab === 'locks' ? 'locks' : search.tab === 'approvals' ? 'approvals' : undefined,
  }),
  component: function GovernanceRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: GovernanceTab) => {
        void navigate({
          search: { tab: next === 'approvals' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <GovernancePage initialTab={tab ?? 'approvals'} onTabChange={handleTabChange} />
  },
})
