import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { DiagnosticsPage, type DiagnosticsTab } from '@/features/diagnostics'

export const Route = createFileRoute('/_authenticated/diagnostics/')({
  validateSearch: (search: Record<string, unknown>): { tab?: DiagnosticsTab } => ({
    tab:
      search.tab === 'console' || search.tab === 'bundle' || search.tab === 'logs'
        ? search.tab
        : undefined,
  }),
  component: function DiagnosticsRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: DiagnosticsTab) => {
        void navigate({
          search: { tab: next === 'logs' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <DiagnosticsPage initialTab={tab ?? 'logs'} onTabChange={handleTabChange} />
  },
})
