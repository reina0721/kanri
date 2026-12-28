import { useCallback } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { type AdminFormAccessScope, type AdminFormStatus } from '@/lib/admin-api'
import { SharesPage, type SharesSearchState } from '@/features/shares'

const VALID_STATUS = new Set(['active', 'expired', 'revoked', 'all'])
const VALID_FORM_STATUS = new Set(['all', 'collecting', 'paused', 'closed', 'draft'])
const VALID_FORM_SCOPE = new Set([
  'public_anonymous',
  'org_authenticated',
  'org_scoped_teams_roles',
])

export const Route = createFileRoute('/_authenticated/shares/')({
  validateSearch: (search: Record<string, unknown>): SharesSearchState => {
    const tab = search.tab === 'forms' ? 'forms' : search.tab === 'shares' ? 'shares' : undefined
    const status =
      typeof search.status === 'string' && VALID_STATUS.has(search.status)
        ? (search.status as SharesSearchState['status'])
        : undefined
    const accessScope =
      search.accessScope === 'public' || search.accessScope === 'internal'
        ? search.accessScope
        : undefined
    const formStatus =
      typeof search.formStatus === 'string' && VALID_FORM_STATUS.has(search.formStatus)
        ? (search.formStatus as 'all' | AdminFormStatus)
        : undefined
    const formScope =
      typeof search.formScope === 'string' && VALID_FORM_SCOPE.has(search.formScope)
        ? (search.formScope as AdminFormAccessScope)
        : undefined
    return {
      tab,
      status,
      accessScope,
      spaceId: typeof search.spaceId === 'string' && search.spaceId ? search.spaceId : undefined,
      q: typeof search.q === 'string' && search.q ? search.q : undefined,
      formStatus,
      formScope,
      formSpaceId:
        typeof search.formSpaceId === 'string' && search.formSpaceId
          ? search.formSpaceId
          : undefined,
      formQ: typeof search.formQ === 'string' && search.formQ ? search.formQ : undefined,
    }
  },
  component: function SharesRouteComponent() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    const handleSearchChange = useCallback(
      (next: SharesSearchState, options?: { replace?: boolean }) => {
        void navigate({ search: next, replace: options?.replace ?? true })
      },
      [navigate],
    )
    return <SharesPage initialSearch={search} onSearchChange={handleSearchChange} />
  },
})
