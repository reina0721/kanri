import { apiRequest, unwrapList } from './client'
import type { RecentActivityItem } from '@kanri/contracts-sdk'

export async function listMyActivity(limit = 20): Promise<RecentActivityItem[]> {
  const data = await apiRequest<RecentActivityItem[] | { items?: RecentActivityItem[] }>(
    '/api/v1/me/activity',
    { query: { limit } },
  )
  return unwrapList(data)
}
