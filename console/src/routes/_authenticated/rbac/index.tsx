import { createFileRoute } from '@tanstack/react-router'
import { RbacPage } from '@/features/rbac'

export interface RbacSearch {
  tab?: 'roles' | 'bindings' | 'perms' | 'explain'
  explainUid?: number
  explainPerm?: string
}

export const Route = createFileRoute('/_authenticated/rbac/')({
  validateSearch: (search: Record<string, unknown>): RbacSearch => {
    const rawTab = typeof search.tab === 'string' ? search.tab : undefined
    const tab =
      rawTab === 'roles' || rawTab === 'bindings' || rawTab === 'perms' || rawTab === 'explain'
        ? rawTab
        : undefined
    const rawUid = Number(search.explainUid)
    return {
      tab,
      explainUid: Number.isFinite(rawUid) && rawUid > 0 ? Math.floor(rawUid) : undefined,
      explainPerm:
        typeof search.explainPerm === 'string' && search.explainPerm.trim()
          ? search.explainPerm.trim()
          : undefined,
    }
  },
  component: function RbacRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <RbacPage
        initialTab={search.tab}
        initialExplainUid={search.explainUid}
        initialExplainPerm={search.explainPerm}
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
