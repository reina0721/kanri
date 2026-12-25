import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { DirectoryUserCard } from '@kanri/contracts-sdk'

export async function searchUserDirectory(params: {
  q?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: DirectoryUserCard[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<DirectoryUserCard[] | { items?: DirectoryUserCard[] }>(
    '/api/v1/users/directory',
    {
      query: {
        q: params.q,
        page: params.page ?? 1,
        pageSize: params.pageSize ?? 20,
      },
      signal: params.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function resolveUsers(accountIds: string[]): Promise<Record<string, DirectoryUserCard>> {
  const unique = Array.from(new Set(accountIds.map((id) => id.trim()).filter(Boolean)))
  if (unique.length === 0) return {}
  const data = await apiRequest<{ users?: Record<string, DirectoryUserCard> }>(
    '/api/v1/users/resolve',
    {
      method: 'POST',
      body: { accountIds: unique.slice(0, 100) },
    },
  )
  return data?.users ?? {}
}
