import { getSpaceRetentionStatus } from '@/lib/api/retention'
import type { SpaceRetentionStatus } from '@kanri/contracts-sdk'
import { useQuery } from '@tanstack/react-query'

const EMPTY_RETENTION: SpaceRetentionStatus = {
  spaceId: '',
  hasLegalHold: false,
  hasWorm: false,
  holds: [],
  wormPolicies: [],
}

export function useSpaceRetentionStatus(spaceId?: string | null) {
  const query = useQuery<SpaceRetentionStatus>({
    queryKey: ['space-retention', spaceId || ''],
    queryFn: async ({ signal }) => {
      if (!spaceId) return EMPTY_RETENTION
      try {
        return await getSpaceRetentionStatus(spaceId, signal)
      } catch {
        return { ...EMPTY_RETENTION, spaceId }
      }
    },
    enabled: Boolean(spaceId),
    staleTime: 60_000,
    retry: false,
  })

  const status = query.data ?? EMPTY_RETENTION
  const isDeleteProtected = Boolean(status.hasLegalHold || status.hasWorm)
  const isImmutableEditProtected = Boolean(
    status.hasLegalHold ||
      status.wormPolicies.some((p) => p.enabled && p.immutableEdits),
  )

  return {
    ...query,
    status,
    hasLegalHold: Boolean(status.hasLegalHold),
    hasWorm: Boolean(status.hasWorm),
    isDeleteProtected,
    isImmutableEditProtected,
  }
}
