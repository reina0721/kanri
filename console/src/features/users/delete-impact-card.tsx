import { AlertTriangle, ArrowRightLeft, Loader2, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { AccountDeleteImpact, BulkDeleteImpactSummary } from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

interface DeleteImpactCardProps {
  loading?: boolean
  single?: AccountDeleteImpact | null
  bulk?: BulkDeleteImpactSummary | null
  onTransferAssets?: () => void
}

export function DeleteImpactCard({ loading, single, bulk, onTransferAssets }: DeleteImpactCardProps) {
  const { t } = useTranslation()

  if (loading) {
    return (
      <div className='flex items-center gap-2 rounded-md border bg-muted/40 px-3 py-2.5 text-xs text-muted-foreground'>
        <Loader2 className='size-3.5 animate-spin' />
        <span>{t('users.impact.loading')}</span>
      </div>
    )
  }

  if (!single && !bulk) return null

  const ownedSpaces = single ? (single.domainCounts?.spaces?.ownedSpaces ?? 0) : (bulk?.ownedSpaces ?? 0)
  const ownedIndependentSpaces = single
    ? (single.domainCounts?.spaces?.ownedIndependentSpaces ?? 0)
    : 0
  const ownedDepartmentSpaces = single
    ? (single.domainCounts?.spaces?.ownedDepartmentSpaces ?? 0)
    : 0
  const ownedNodes = single ? (single.domainCounts?.spaces?.ownedNodes ?? 0) : (bulk?.ownedNodes ?? 0)
  const activeShares = single ? (single.domainCounts?.spaces?.activeShares ?? 0) : (bulk?.activeShares ?? 0)
  const teams = single ? (single.domainCounts?.teams?.teamCount ?? 0) : (bulk?.teamMemberships ?? 0)
  const directReports = single ? (single.domainCounts?.teams?.directReportsCount ?? 0) : 0
  const leadTeams = single ? (single.domainCounts?.teams?.leadTeamsCount ?? 0) : 0
  const soleOwnerTeams = single ? (single.domainCounts?.teams?.soleOwnerTeamsCount ?? 0) : 0
  const sessions = single ? single.activeSessions : (bulk?.activeSessions ?? 0)
  const pats = single ? (single.domainCounts?.pats?.activePats ?? 0) : (bulk?.activePats ?? 0)
  const syncClients = single ? (single.domainCounts?.sync?.syncClients ?? 0) : (bulk?.syncClients ?? 0)
  const locks = single ? (single.domainCounts?.locks?.activeLocks ?? 0) : (bulk?.activeLocks ?? 0)

  const legalHoldBlocked = single ? single.legalHoldActive : (bulk?.legalHoldCount ?? 0) > 0
  const lastSuperAdminBlocked = single ? single.isLastSuperAdmin : (bulk?.lastSuperAdminCount ?? 0) > 0
  const memorializedBlocked = single
    ? single.lifecycleState === 'memorialized'
    : (bulk?.memorializedCount ?? 0) > 0

  const metrics = [
    ...(single
      ? [
          {
            key: 'independentSpaces',
            label: t('users.impact.ownedIndependentSpaces'),
            value: ownedIndependentSpaces,
            warn: ownedIndependentSpaces > 0,
          },
          {
            key: 'departmentSpaces',
            label: t('users.impact.ownedDepartmentSpaces'),
            value: ownedDepartmentSpaces,
            warn: false,
          },
        ]
      : [{ key: 'spaces', label: t('users.impact.ownedSpaces'), value: ownedSpaces, warn: ownedSpaces > 0 }]),
    { key: 'nodes', label: t('users.impact.ownedNodes'), value: ownedNodes, warn: ownedNodes > 0 },
    { key: 'shares', label: t('users.impact.activeShares'), value: activeShares, warn: activeShares > 0 },
    { key: 'teams', label: t('users.impact.teams'), value: teams, warn: false },
    ...(single
      ? [
          {
            key: 'directReports',
            label: t('users.impact.directReports'),
            value: directReports,
            warn: directReports > 0,
          },
          {
            key: 'leadTeams',
            label: t('users.impact.leadTeams'),
            value: leadTeams,
            warn: leadTeams > 0,
          },
          {
            key: 'soleOwnerTeams',
            label: t('users.impact.soleOwnerTeams'),
            value: soleOwnerTeams,
            warn: soleOwnerTeams > 0,
          },
        ]
      : []),
    { key: 'sessions', label: t('users.impact.sessions'), value: sessions, warn: false },
    { key: 'pats', label: t('users.impact.pats'), value: pats, warn: false },
    { key: 'sync', label: t('users.impact.syncClients'), value: syncClients, warn: false },
    { key: 'locks', label: t('users.impact.locks'), value: locks, warn: false },
  ]

  return (
    <div className='space-y-2.5 rounded-md border bg-muted/30 p-3 text-xs' data-testid='delete-impact-card'>
      <div className='flex items-center justify-between gap-2'>
        <span className='font-medium text-foreground'>{t('users.impact.title')}</span>
        {bulk && (
          <Badge variant='outline' className='font-mono tabular-nums text-[11px]'>
            {t('users.impact.accountsCount', { count: bulk.totalAccounts })}
          </Badge>
        )}
      </div>

      {(legalHoldBlocked || lastSuperAdminBlocked || memorializedBlocked) && (
        <div className='space-y-1 rounded border border-destructive/30 bg-destructive/10 px-2.5 py-2 text-destructive'>
          {legalHoldBlocked && (
            <div className='flex items-center gap-1.5'>
              <ShieldAlert className='size-3.5 shrink-0' />
              <span>
                {single
                  ? t('users.impact.legalHoldSingle', { reason: single.legalHoldReason || '—' })
                  : t('users.impact.legalHoldBulk', { count: bulk?.legalHoldCount ?? 0 })}
              </span>
            </div>
          )}
          {lastSuperAdminBlocked && (
            <div className='flex items-center gap-1.5'>
              <AlertTriangle className='size-3.5 shrink-0' />
              <span>{t('users.impact.lastSuperAdmin')}</span>
            </div>
          )}
          {memorializedBlocked && (
            <div className='flex items-center gap-1.5'>
              <AlertTriangle className='size-3.5 shrink-0' />
              <span>{t('users.impact.memorialized')}</span>
            </div>
          )}
        </div>
      )}

      <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-4'>
        {metrics.map((m) => (
          <div
            key={m.key}
            className={`rounded border px-2 py-1.5 ${
              m.warn ? 'border-amber-500/40 bg-amber-500/5' : 'bg-background/60'
            }`}
          >
            <div className='text-[11px] text-muted-foreground'>{m.label}</div>
            <div className='font-mono text-sm font-semibold tabular-nums'>{m.value}</div>
          </div>
        ))}
      </div>

      {single && (ownedSpaces > 0 || ownedNodes > 0) && onTransferAssets && (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-2.5 py-2 text-amber-800 dark:text-amber-300'>
          <span>{t('users.impact.handoverRecommended')}</span>
          <Button
            type='button'
            size='sm'
            variant='outline'
            className='h-7 text-xs'
            onClick={onTransferAssets}
            data-testid='impact-transfer-assets-btn'
          >
            <ArrowRightLeft className='mr-1.5 size-3.5' />
            {t('users.transfer.action')}
          </Button>
        </div>
      )}
    </div>
  )
}
