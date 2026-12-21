import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { WebhooksPage, type WebhooksTab } from '@/features/webhooks'

export const Route = createFileRoute('/_authenticated/webhooks/')({
  validateSearch: (search: Record<string, unknown>): { tab?: WebhooksTab } => ({
    tab: search.tab === 'space' ? 'space' : search.tab === 'global' ? 'global' : undefined,
  }),
  component: function WebhooksRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: WebhooksTab) => {
        void navigate({
          search: { tab: next === 'global' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <WebhooksPage initialTab={tab ?? 'global'} onTabChange={handleTabChange} />
  },
})
