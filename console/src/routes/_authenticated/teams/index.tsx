import { createFileRoute } from '@tanstack/react-router'
import { TeamsPage } from '@/features/teams'

export interface TeamsSearch {
  teamId?: string
  tab?: 'members' | 'rbac' | 'reporting' | 'acl'
}

export const Route = createFileRoute('/_authenticated/teams/')({
  validateSearch: (search: Record<string, unknown>): TeamsSearch => {
    const rawTab = typeof search.tab === 'string' ? search.tab : undefined
    const tab =
      rawTab === 'members' || rawTab === 'rbac' || rawTab === 'reporting' || rawTab === 'acl'
        ? rawTab
        : undefined
    return {
      teamId: typeof search.teamId === 'string' && search.teamId.trim() ? search.teamId : undefined,
      tab,
    }
  },
  component: function TeamsRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <TeamsPage
        initialTeamId={search.teamId}
        initialTab={search.tab}
        onUrlStateChange={(patch) => {
          void navigate({
            search: (prev) => ({ ...prev, ...patch }),
            replace: true,
          })
        }}
      />
    )
  },
})
