import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { SystemOpsPage, type SystemTabId } from '@/features/system'

const VALID_SYSTEM_TABS = new Set<SystemTabId>([
  'runtime',
  'diagnostics',
  'flags',
  'invitations',
  'secrets',
  'cluster',
  'maintenance',
  'update',
])

export const Route = createFileRoute('/_authenticated/system/')({
  validateSearch: (search): { namespace?: string; tab?: SystemTabId } => ({
    namespace:
      typeof search.namespace === 'string' && /^[a-z][a-z0-9_.-]*$/.test(search.namespace)
        ? search.namespace
        : undefined,
    tab:
      typeof search.tab === 'string' && VALID_SYSTEM_TABS.has(search.tab as SystemTabId)
        ? (search.tab as SystemTabId)
        : undefined,
  }),
  component: function SystemOpsRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleTabChange = useCallback(
      (nextTab: SystemTabId) => {
        void navigate({
          search: {
            tab: nextTab === 'runtime' ? undefined : nextTab,
            namespace: nextTab === 'runtime' ? search.namespace : undefined,
          },
          replace: true,
        })
      },
      [navigate, search.namespace],
    )
    const handleNamespaceChange = useCallback(
      (nextNamespace: string) => {
        void navigate({
          search: {
            tab: undefined,
            namespace: nextNamespace || undefined,
          },
          replace: true,
        })
      },
      [navigate],
    )
    return (
      <SystemOpsPage
        onTabChange={handleTabChange}
        onNamespaceChange={handleNamespaceChange}
      />
    )
  },
})
