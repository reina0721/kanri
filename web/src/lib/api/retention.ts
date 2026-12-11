import { apiRequest } from './client'
import type { SpaceRetentionStatus } from './types'

export async function getSpaceRetentionStatus(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpaceRetentionStatus> {
  return apiRequest<SpaceRetentionStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/retention/status`,
    { signal },
  )
}
