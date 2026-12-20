import * as adminAPI from '@/lib/admin-api'
import type { RemoteEntityOption, RemotePageResult } from '@/components/remote-entity-combobox'

export function formatUserOptionLabel(user: adminAPI.UserProfile): string {
  const primary = user.nickname?.trim() || user.username?.trim() || user.email?.trim()
  if (primary && user.username && primary !== user.username) {
    return `${primary} (@${user.username})`
  }
  return primary || `UID #${user.uid}`
}

export async function fetchAdminSpaceOptions({
  q,
  page,
  pageSize,
}: {
  q: string
  page: number
  pageSize: number
}): Promise<RemotePageResult> {
  const res = await adminAPI.adminListSpacesPaged({
    q: q || undefined,
    page,
    pageSize,
    includeArchived: true,
  })
  const items: RemoteEntityOption[] = res.items.map((sp) => ({
    value: sp.spaceId,
    label: sp.name || sp.slug,
    description: sp.slug ? `/${sp.slug}` : undefined,
    badge: sp.archivedAt ? 'archived' : undefined,
  }))
  const hasMore = Boolean(
    res.page?.hasMore ?? (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
  )
  return { items, hasMore, total: res.page?.total }
}

export async function fetchAdminUserOptions({
  q,
  page,
  pageSize,
  status,
}: {
  q: string
  page: number
  pageSize: number
  status?: adminAPI.AdminUserStatusFilter
}): Promise<RemotePageResult> {
  const res = await adminAPI.listAdminUsers({
    q: q || undefined,
    status,
    page,
    pageSize,
  })
  const items: RemoteEntityOption[] = res.items.map((u) => ({
    value: u.accountId,
    label: formatUserOptionLabel(u),
    description: u.email || (u.department ? u.department : undefined),
    badge: `UID ${u.uid}`,
  }))
  const hasMore = Boolean(
    res.page?.hasMore ?? (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
  )
  return { items, hasMore, total: res.page?.total }
}

export async function fetchActiveAdminUserOptions(params: {
  q: string
  page: number
  pageSize: number
}): Promise<RemotePageResult> {
  return fetchAdminUserOptions({ ...params, status: 'active' })
}

export async function fetchAdminTeamOptions({
  q,
  page,
  pageSize,
}: {
  q: string
  page: number
  pageSize: number
}): Promise<RemotePageResult> {
  const res = await adminAPI.listTeamsPaged({
    q: q || undefined,
    page,
    pageSize,
  })
  const items: RemoteEntityOption[] = res.items.map((tm) => ({
    value: tm.teamId,
    label: tm.name,
    description: tm.slug ? `/${tm.slug}` : undefined,
    badge: tm.kind,
  }))
  const hasMore = Boolean(
    res.page?.hasMore ?? (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
  )
  return { items, hasMore, total: res.page?.total }
}

export async function fetchAdminRoleOptions({
  q,
  page,
  pageSize,
}: {
  q: string
  page: number
  pageSize: number
}): Promise<RemotePageResult> {
  const res = await adminAPI.listRbacRolesPaged({
    q: q || undefined,
    page,
    pageSize,
  })
  const items: RemoteEntityOption[] = res.items.map((r) => ({
    value: r.name,
    label: r.name,
    description: r.description || undefined,
    badge: r.category || undefined,
  }))
  const hasMore = Boolean(
    res.page?.hasMore ?? (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
  )
  return { items, hasMore, total: res.page?.total }
}

export async function fetchAdminUserUidOptions({
  q,
  page,
  pageSize,
}: {
  q: string
  page: number
  pageSize: number
}): Promise<RemotePageResult> {
  const res = await adminAPI.listAdminUsers({
    q: q || undefined,
    page,
    pageSize,
  })
  const items: RemoteEntityOption[] = res.items.map((u) => ({
    value: String(u.uid),
    label: formatUserOptionLabel(u),
    description: u.email || (u.department ? u.department : undefined),
    badge: `UID ${u.uid}`,
  }))
  const hasMore = Boolean(
    res.page?.hasMore ?? (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
  )
  return { items, hasMore, total: res.page?.total }
}
