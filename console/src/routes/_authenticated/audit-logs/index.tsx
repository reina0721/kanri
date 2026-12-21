import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { AuditLogsPage, type AuditLogsTab } from '@/features/audit-logs'

export const Route = createFileRoute('/_authenticated/audit-logs/')({
  validateSearch: (search: Record<string, unknown>): { tab?: AuditLogsTab } => ({
    tab: search.tab === 'siem' ? 'siem' : search.tab === 'search' ? 'search' : undefined,
  }),
  component: function AuditLogsRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: AuditLogsTab) => {
        void navigate({
          search: { tab: next === 'search' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <AuditLogsPage initialTab={tab ?? 'search'} onTabChange={handleTabChange} />
  },
})
