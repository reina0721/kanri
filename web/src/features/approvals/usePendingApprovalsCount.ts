import { listMyApprovals } from '@/lib/api/approvals'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useQuery } from '@tanstack/react-query'

export function usePendingApprovalsCount() {
  const accountId = useSessionStore((s) => s.profile?.accountId)
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)

  const query = useQuery({
    queryKey: ['my-approvals-pending-count', accountId || ''],
    queryFn: async ({ signal }) => {
      try {
        const res = await listMyApprovals({
          role: 'pending_my_review',
          status: 'pending',
          page: 1,
          pageSize: 1,
          signal,
        })
        return res.page?.total ?? res.items.length
      } catch {
        return 0
      }
    },
    enabled: Boolean(accountId) && approvalsEnabled,
    staleTime: 30_000,
    retry: false,
  })

  return query.data ?? 0
}
