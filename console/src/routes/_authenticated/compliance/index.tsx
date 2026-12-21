import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { CompliancePage, type ComplianceTabId } from '@/features/compliance'

const VALID_TABS = new Set<ComplianceTabId>(['holds', 'worm', 'labels', 'reports'])

export const Route = createFileRoute('/_authenticated/compliance/')({
  validateSearch: (search: Record<string, unknown>): { tab?: ComplianceTabId } => {
    const raw = typeof search.tab === 'string' ? search.tab : undefined
    return {
      tab: raw && VALID_TABS.has(raw as ComplianceTabId) ? (raw as ComplianceTabId) : undefined,
    }
  },
  component: function ComplianceRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: ComplianceTabId) => {
        void navigate({
          search: { tab: next === 'holds' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <CompliancePage initialTab={tab} onTabChange={handleTabChange} />
  },
})
