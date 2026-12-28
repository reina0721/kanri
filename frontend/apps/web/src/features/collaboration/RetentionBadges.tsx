'use client'

import './i18n'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Lock, Scale } from 'lucide-react'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { getSpaceRetentionStatus } from './api'
import type { SpaceRetentionStatus } from './types'

export function useSpaceRetentionStatus(spaceId?: string | null) {
  return useQuery<SpaceRetentionStatus>({
    queryKey: ['space-retention-status', spaceId ?? ''],
    queryFn: ({ signal }) => getSpaceRetentionStatus(spaceId!, signal),
    enabled: Boolean(spaceId),
    staleTime: 60_000,
    retry: false,
  })
}

export interface RetentionBadgesProps {
  status?: SpaceRetentionStatus | null
  compact?: boolean
}

export function RetentionBadges({ status, compact = false }: RetentionBadgesProps) {
  const { t } = useTranslation('kanri')
  if (!status || (!status.hasLegalHold && !status.hasWorm)) return null

  const holdTooltip =
    status.holds.length > 0
      ? status.holds
          .map((h) => (h.caseNumber ? `${h.name} (${h.caseNumber})` : h.name))
          .join(', ')
      : t('retention.legalHoldTooltip')

  const wormTooltip =
    status.wormPolicies.length > 0
      ? status.wormPolicies
          .map((p) =>
            t('retention.wormPolicyDetail', {
              name: p.name,
              days: p.retentionDays,
            }),
          )
          .join('; ')
      : t('retention.wormTooltip')

  return (
    <div className="inline-flex flex-wrap items-center gap-1.5" data-testid="retention-badges">
      {status.hasLegalHold && (
        <Tooltip>
          <TooltipTrigger asChild>
            <span
              className={`inline-flex items-center gap-1 rounded-full bg-red-500/12 font-medium text-red-700 dark:text-red-300 ${
                compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-xs'
              }`}
              data-testid="legal-hold-badge"
            >
              <Scale className={compact ? 'size-2.5' : 'size-3'} />
              <span>{t('retention.legalHoldBadge')}</span>
            </span>
          </TooltipTrigger>
          <TooltipContent>{holdTooltip}</TooltipContent>
        </Tooltip>
      )}
      {status.hasWorm && (
        <Tooltip>
          <TooltipTrigger asChild>
            <span
              className={`inline-flex items-center gap-1 rounded-full bg-indigo-500/12 font-medium text-indigo-700 dark:text-indigo-300 ${
                compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-xs'
              }`}
              data-testid="worm-badge"
            >
              <Lock className={compact ? 'size-2.5' : 'size-3'} />
              <span>{t('retention.wormBadge')}</span>
            </span>
          </TooltipTrigger>
          <TooltipContent>{wormTooltip}</TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}
