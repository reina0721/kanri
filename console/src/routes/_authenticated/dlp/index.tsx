import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { DlpCenterPage, type DlpTabId } from '@/features/dlp'

const VALID_TABS = new Set<DlpTabId>([
  'policy',
  'protected-nodes',
  'ip-tester',
  'content-scan',
  'antivirus',
])

export const Route = createFileRoute('/_authenticated/dlp/')({
  validateSearch: (search: Record<string, unknown>): { tab?: DlpTabId } => {
    const raw = typeof search.tab === 'string' ? search.tab : undefined
    return {
      tab: raw && VALID_TABS.has(raw as DlpTabId) ? (raw as DlpTabId) : undefined,
    }
  },
  component: function DlpRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: DlpTabId) => {
        void navigate({
          search: { tab: next === 'policy' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <DlpCenterPage initialTab={tab ?? 'policy'} onTabChange={handleTabChange} />
  },
})
