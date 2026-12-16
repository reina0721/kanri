import { createFileRoute } from '@tanstack/react-router'
import { AclCenterPage } from '@/features/acl'

export interface AclRouteSearch {
  tab?: 'matrix' | 'presets' | 'audit'
  spaceId?: string
  nodeId?: string
  accountId?: string
}

export const Route = createFileRoute('/_authenticated/acl/')({
  validateSearch: (search: Record<string, unknown>): AclRouteSearch => {
    const rawTab = typeof search.tab === 'string' ? search.tab : undefined
    const tab =
      rawTab === 'matrix' || rawTab === 'presets' || rawTab === 'audit' ? rawTab : undefined
    const spaceId = typeof search.spaceId === 'string' && search.spaceId ? search.spaceId : undefined
    const nodeId = typeof search.nodeId === 'string' && search.nodeId ? search.nodeId : undefined
    const accountId =
      typeof search.accountId === 'string' && search.accountId ? search.accountId : undefined
    return { tab, spaceId, nodeId, accountId }
  },
  component: function AclRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <AclCenterPage
        initialTab={search.tab}
        initialSpaceId={search.spaceId}
        initialNodeId={search.nodeId}
        initialAccountId={search.accountId}
        onUrlStateChange={(patch) => {
          void navigate({
            search: (prev) => ({
              ...prev,
              ...patch,
            }),
            replace: true,
          })
        }}
      />
    )
  },
})
