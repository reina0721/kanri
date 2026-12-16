import { createFileRoute } from '@tanstack/react-router'
import { UsersPage, type UsersPageSearchState } from '@/features/users'
import type { AdminUserSortBy, AdminUserStatusFilter } from '@/lib/admin-api'

const VALID_STATUSES = new Set<string>([
  '',
  'active',
  'muted',
  'banned',
  'locked',
  'mfa_enabled',
  'mfa_disabled',
  'memorialized',
  'deactivating',
  'soft_deleted',
  'anonymized',
  'all',
])

const VALID_SORT_BY = new Set<string>(['uid', 'createdAt', 'username', 'deletedAt', 'scheduledPurgeAt'])
const VALID_DATE_PRESETS = new Set<string>(['', '7d', '30d', '90d'])

type UsersRouteSearch = Partial<UsersPageSearchState>

export const Route = createFileRoute('/_authenticated/users/')({
  validateSearch: (raw: Record<string, unknown>): UsersRouteSearch => {
    const statusRaw = typeof raw.status === 'string' ? raw.status : undefined
    const sortByRaw = typeof raw.sortBy === 'string' ? raw.sortBy : undefined
    const sortOrderRaw = raw.sortOrder === 'desc' ? 'desc' : raw.sortOrder === 'asc' ? 'asc' : undefined
    const datePresetRaw = typeof raw.datePreset === 'string' ? raw.datePreset : undefined
    const pageNum = Number(raw.page)
    const pageSizeNum = Number(raw.pageSize)
    return {
      status: statusRaw && VALID_STATUSES.has(statusRaw) ? (statusRaw as AdminUserStatusFilter) : undefined,
      q: typeof raw.q === 'string' && raw.q ? raw.q : undefined,
      teamId: typeof raw.teamId === 'string' && raw.teamId ? raw.teamId : undefined,
      includeSubteams: raw.includeSubteams === true || raw.includeSubteams === 'true' ? true : undefined,
      role: typeof raw.role === 'string' && raw.role ? raw.role : undefined,
      datePreset:
        datePresetRaw && VALID_DATE_PRESETS.has(datePresetRaw)
          ? (datePresetRaw as '' | '7d' | '30d' | '90d')
          : undefined,
      sortBy: sortByRaw && VALID_SORT_BY.has(sortByRaw) ? (sortByRaw as AdminUserSortBy) : undefined,
      sortOrder: sortOrderRaw,
      page: Number.isFinite(pageNum) && pageNum > 1 ? Math.floor(pageNum) : undefined,
      pageSize: pageSizeNum === 50 || pageSizeNum === 100 ? pageSizeNum : undefined,
    }
  },
  component: function UsersRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()

    return (
      <UsersPage
        searchState={{
          status: search.status ?? '',
          q: search.q ?? '',
          teamId: search.teamId ?? '',
          includeSubteams: Boolean(search.includeSubteams),
          role: search.role ?? '',
          datePreset: search.datePreset ?? '',
          sortBy: search.sortBy ?? 'uid',
          sortOrder: search.sortOrder ?? 'asc',
          page: search.page ?? 1,
          pageSize: search.pageSize ?? 20,
        }}
        onSearchStateChange={(patch) => {
          void navigate({
            search: (prev) => ({
              ...prev,
              ...patch,
            }),
            replace: true,
          })
        }}
        onOpenRetentionConfig={() => {
          void navigate({
            to: '/system',
            search: { namespace: 'security.login' },
          })
        }}
      />
    )
  },
})
