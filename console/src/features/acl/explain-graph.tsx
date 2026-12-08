import { useQuery } from '@tanstack/react-query'
import { ArrowRight, CheckCircle2, ShieldAlert, ShieldOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import {
  capabilityLabel,
  presetKeyLabel,
  resolvePrincipalDisplay,
} from '@/lib/acl-i18n'
import { Badge } from '@/components/ui/badge'

interface ExplainGraphProps {
  spaceId: string
  spaceName?: string
  nodeId: string
  explain: adminAPI.ACLExplainResponse
  users: adminAPI.UserProfile[]
  teams: adminAPI.Team[]
  presets: adminAPI.ACLPreset[]
}

export function ExplainGraph({
  spaceId,
  spaceName,
  nodeId,
  explain,
  users,
  teams,
  presets,
}: ExplainGraphProps) {
  const { t } = useTranslation()

  const breadcrumbsQ = useQuery({
    queryKey: ['space-node-breadcrumbs', spaceId, nodeId],
    queryFn: () => adminAPI.getNodeBreadcrumbs(spaceId, nodeId),
    enabled: Boolean(spaceId && nodeId),
    retry: false,
  })

  const crumbs = breadcrumbsQ.data ?? []

  return (
    <div
      className='space-y-3 rounded-lg border bg-card p-3.5 text-xs'
      data-testid='console-acl-explain-result'
    >
      {/* Inheritance Chain Path */}
      <div className='space-y-1.5'>
        <p className='font-semibold text-muted-foreground'>{t('acl.explainChainTitle')}</p>
        <div className='flex flex-wrap items-center gap-1.5 rounded-md border bg-muted/25 p-2'>
          <Badge variant='outline' className='text-[11px]'>
            {spaceName || t('acl.spaceRoot')}
          </Badge>
          {crumbs.map((c) => {
            const brokenHere = explain.inheritanceBrokenAt === c.nodeId
            return (
              <div key={c.nodeId} className='flex items-center gap-1.5'>
                {brokenHere ? (
                  <span className='inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300'>
                    <ShieldOff className='size-3' />
                    {t('acl.inheritanceBreakBarrier')}
                  </span>
                ) : (
                  <ArrowRight className='size-3 text-muted-foreground' />
                )}
                <Badge
                  variant={c.nodeId === nodeId ? 'default' : 'outline'}
                  className='text-[11px]'
                >
                  {c.name}
                </Badge>
              </div>
            )
          })}
          {nodeId && crumbs.length === 0 && (
            <>
              {explain.inheritanceBrokenAt ? (
                <span className='inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300'>
                  <ShieldOff className='size-3' />
                  {t('acl.inheritanceBreakBarrier')}
                </span>
              ) : (
                <ArrowRight className='size-3 text-muted-foreground' />
              )}
              <Badge variant='default' className='font-mono text-[10px]'>
                {nodeId}
              </Badge>
            </>
          )}
        </div>
      </div>

      {/* Effective Capabilities */}
      <div className='border-t pt-2.5'>
        <p className='mb-1.5 font-semibold'>{t('acl.explainEffectiveCaps')}</p>
        <div className='flex flex-wrap gap-1'>
          {explain.effective.length === 0 ? (
            <Badge variant='destructive'>
              {explain.traverseOnly ? t('acl.explainTraverseOnly') : t('acl.explainNoAccess')}
            </Badge>
          ) : (
            explain.effective.map((c) => (
              <Badge
                key={c}
                variant='secondary'
                title={c}
                className='border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-300'
              >
                {capabilityLabel(t, c)}
              </Badge>
            ))
          )}
        </div>
      </div>

      {/* Explicit Deny Rules */}
      {explain.matchedDenyRules?.length > 0 && (
        <div className='space-y-1.5 border-t pt-2.5'>
          <p className='flex items-center gap-1 font-semibold text-destructive'>
            <ShieldAlert className='size-3.5' />
            {t('acl.explainMatchedDeny', { count: explain.matchedDenyRules.length })}
          </p>
          {explain.matchedDenyRules.map((r) => (
            <div
              key={r.ruleId}
              className='space-y-1 rounded-md border border-destructive/30 bg-destructive/10 p-2'
            >
              <div className='flex flex-wrap items-center gap-1.5'>
                <span className='font-medium'>
                  {resolvePrincipalDisplay(t, r.principalKind, r.principalId, users, teams)}
                </span>
                <Badge variant='outline' className='text-[10px]'>
                  {r.targetKind}
                </Badge>
                {r.presetKey && (
                  <Badge variant='outline' className='text-[10px]'>
                    {presetKeyLabel(t, r.presetKey, presets)}
                  </Badge>
                )}
              </div>
              <div className='flex flex-wrap gap-1'>
                {(r.capabilities ?? []).map((c) => (
                  <span
                    key={c}
                    className='rounded bg-destructive/15 px-1.5 py-0.5 text-[10px] font-medium text-destructive'
                  >
                    − {capabilityLabel(t, c)}
                  </span>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Matched Allow Rules */}
      {explain.matchedAllowRules?.length > 0 && (
        <div className='space-y-1.5 border-t pt-2.5'>
          <p className='flex items-center gap-1 font-semibold text-emerald-700 dark:text-emerald-400'>
            <CheckCircle2 className='size-3.5' />
            {t('acl.explainMatchedAllow', { count: explain.matchedAllowRules.length })}
          </p>
          {explain.matchedAllowRules.map((r) => (
            <div
              key={r.ruleId}
              className='space-y-1 rounded-md border border-emerald-500/25 bg-emerald-500/5 p-2'
            >
              <div className='flex flex-wrap items-center gap-1.5'>
                <span className='font-medium'>
                  {resolvePrincipalDisplay(t, r.principalKind, r.principalId, users, teams)}
                </span>
                <Badge variant='outline' className='text-[10px]'>
                  {r.targetKind}
                </Badge>
                {r.presetKey && (
                  <Badge variant='outline' className='text-[10px]'>
                    {presetKeyLabel(t, r.presetKey, presets)}
                  </Badge>
                )}
              </div>
              <div className='flex flex-wrap gap-1'>
                {(r.capabilities ?? []).map((c) => (
                  <span key={c} className='rounded bg-muted px-1.5 py-0.5 text-[10px]'>
                    + {capabilityLabel(t, c)}
                  </span>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Blocked Ancestor Rules */}
      {explain.blockedAncestorRules?.length > 0 && (
        <div className='space-y-1.5 border-t pt-2.5'>
          <p className='flex items-center gap-1 font-semibold text-amber-700 dark:text-amber-400'>
            <ShieldOff className='size-3.5' />
            {t('acl.explainBlockedAncestors', { count: explain.blockedAncestorRules.length })}
          </p>
          {explain.blockedAncestorRules.map((r) => (
            <div
              key={r.ruleId}
              className='rounded-md border border-dashed bg-muted/40 p-2 text-muted-foreground opacity-75'
            >
              <span className='line-through'>
                {resolvePrincipalDisplay(t, r.principalKind, r.principalId, users, teams)} →{' '}
                {(r.capabilities ?? []).map((c) => capabilityLabel(t, c)).join(', ')}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
