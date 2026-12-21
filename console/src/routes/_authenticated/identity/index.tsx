import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { IdentityConsolePage, type IdentityTab } from '@/features/identity'

const VALID_TABS = new Set<IdentityTab>([
  'providers',
  'directory-sync',
  'guests',
  'service-accounts',
  'registration',
])

export const Route = createFileRoute('/_authenticated/identity/')({
  validateSearch: (search: Record<string, unknown>): { tab?: IdentityTab } => {
    const raw = typeof search.tab === 'string' ? search.tab : undefined
    return {
      tab: raw && VALID_TABS.has(raw as IdentityTab) ? (raw as IdentityTab) : undefined,
    }
  },
  component: function IdentityRouteComponent() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (next: IdentityTab) => {
        void navigate({
          search: { tab: next === 'providers' ? undefined : next },
          replace: true,
        })
      },
      [navigate],
    )
    return <IdentityConsolePage initialTab={tab ?? 'providers'} onTabChange={handleTabChange} />
  },
})
