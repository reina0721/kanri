'use client'

import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Lock, ShieldAlert } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { getSpaceRetentionStatusDetailed } from '../api'
import { isDeleteProtectedStatus, type SpaceRetentionStatus } from '../types'

export function useSpaceRetentionStatus(spaceId?: string | null) {
  const query = useQuery({
    queryKey: ['space', spaceId, 'retention'],
    queryFn: ({ signal }) => getSpaceRetentionStatusDetailed(spaceId!, signal),
    enabled: Boolean(spaceId),
    staleTime: 30_000,
    retry: false,
  })

  const status = query.data ?? null
  const isDeleteProtected = isDeleteProtectedStatus(status)
  return {
    status,
    isLoading: query.isLoading,
    isDeleteProtected,
    legalHoldActive: Boolean(status?.legalHoldActive || (status?.legalHolds?.length ?? 0) > 0),
    wormActive: Boolean(
      status?.wormActive ||
        (status?.wormPolicies?.length ?? 0) > 0 ||
        (status?.policies?.length ?? 0) > 0,
    ),
  }
}

export function RetentionBadges({ status }: { status?: SpaceRetentionStatus | null }) {
  const { t } = useTranslation('kanri')
  if (!status) return null

  const hasLegalHold = Boolean(status.legalHoldActive || (status.legalHolds?.length ?? 0) > 0)
  const wormList = status.wormPolicies ?? status.policies ?? []
  const hasWorm = Boolean(status.wormActive || wormList.length > 0)

  if (!hasLegalHold && !hasWorm) return null

  return (
    <div className="inline-flex flex-wrap items-center gap-1.5" data-testid="retention-badges">
      {hasLegalHold && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Badge variant="destructive" className="gap-1 text-[11px]">
              <ShieldAlert className="size-3" />
              <span>{t('retention.legalHoldBadge')}</span>
            </Badge>
          </TooltipTrigger>
          <TooltipContent>{t('retention.legalHoldTooltip')}</TooltipContent>
        </Tooltip>
      )}
      {hasWorm && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Badge variant="warning" className="gap-1 text-[11px]">
              <Lock className="size-3" />
              <span>{t('retention.wormBadge')}</span>
            </Badge>
          </TooltipTrigger>
          <TooltipContent>
            <div className="space-y-1">
              <p>{t('retention.wormTooltip')}</p>
              {wormList.map((p, idx) => (
                <p key={p.policyId || idx} className="text-[11px] opacity-90">
                  {t('retention.wormPolicyDetail', { name: p.name, days: p.retentionDays })}
                </p>
              ))}
            </div>
          </TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}
