import { TooltipWrapper } from '@/components/TooltipWrapper'
import type { SpaceRetentionStatus } from '@kanri/contracts-sdk'
import { Lock, Scale } from 'lucide-react'
import { useTranslation } from 'react-i18next'

interface RetentionBadgesProps {
  status: SpaceRetentionStatus
  compact?: boolean
}

export function RetentionBadges({ status, compact = false }: RetentionBadgesProps) {
  const { t } = useTranslation('kanri')
  if (!status.hasLegalHold && !status.hasWorm) return null

  const holdTooltip = status.holds.length > 0
    ? status.holds
        .map((h) => (h.caseNumber ? `${h.name} (${h.caseNumber})` : h.name))
        .join(', ')
    : t('retention.legalHoldTooltip')

  const wormTooltip = status.wormPolicies.length > 0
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
        <TooltipWrapper label={holdTooltip}>
          <span
            className={`inline-flex items-center gap-1 rounded-full bg-red-500/12 font-medium text-red-700 dark:text-red-300 ${
              compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-xs'
            }`}
            data-testid="legal-hold-badge"
          >
            <Scale className={compact ? 'size-2.5' : 'size-3'} />
            <span>{t('retention.legalHoldBadge')}</span>
          </span>
        </TooltipWrapper>
      )}
      {status.hasWorm && (
        <TooltipWrapper label={wormTooltip}>
          <span
            className={`inline-flex items-center gap-1 rounded-full bg-indigo-500/12 font-medium text-indigo-700 dark:text-indigo-300 ${
              compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-xs'
            }`}
            data-testid="worm-badge"
          >
            <Lock className={compact ? 'size-2.5' : 'size-3'} />
            <span>{t('retention.wormBadge')}</span>
          </span>
        </TooltipWrapper>
      )}
    </div>
  )
}
