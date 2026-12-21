import { createFileRoute } from '@tanstack/react-router'
import { StorageTopologyPage, type StorageTabId } from '@/features/storage'

const VALID_TABS = new Set<StorageTabId>(['stores', 'bindings', 'topology', 'mobility', 'capacity'])

export const Route = createFileRoute('/_authenticated/storage/')({
  validateSearch: (search: Record<string, unknown>): { tab?: StorageTabId } => ({
    tab:
      typeof search.tab === 'string' && VALID_TABS.has(search.tab as StorageTabId)
        ? (search.tab as StorageTabId)
        : undefined,
  }),
  component: function StorageRoute() {
    const { tab } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <StorageTopologyPage
        initialTab={tab}
        onTabChange={(next) => {
          void navigate({
            search: { tab: next === 'stores' ? undefined : next },
            replace: true,
          })
        }}
      />
    )
  },
})
