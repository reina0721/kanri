import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  GitBranch,
  Search,
  Shield,
  ShieldBan,
  Users,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { formatTimestamp } from '@/lib/format-date'
import { permissionLabel } from '@/lib/rbac-i18n'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { QueryErrorBanner } from '@/components/query-error-state'
import { RemoteEntityCombobox, type RemoteEntityOption } from '@/components/remote-entity-combobox'

async function fetchUserUidOptions(params: {
  q: string
  page: number
  pageSize: number
}): Promise<{ items: RemoteEntityOption[]; hasMore: boolean }> {
  const res = await adminAPI.listAdminUsers({
    q: params.q || undefined,
    page: params.page,
    pageSize: params.pageSize,
  })
  return {
    items: res.items.map((u: adminAPI.UserProfile) => ({
      value: String(u.uid),
      label: u.nickname ? `${u.nickname} (@${u.username})` : `@${u.username}`,
      description: `${u.email || ''} · UID #${u.uid}`,
    })),
    hasMore: Boolean(res.page?.hasMore),
  }
}

interface ExplainTabProps {
  initialUid?: number
  initialPermission?: string
  onTargetChange?: (uid?: number, perm?: string) => void
}

export function ExplainTab({ initialUid, initialPermission, onTargetChange }: ExplainTabProps) {
  const { t, i18n } = useTranslation()
  const [selectedUidStr, setSelectedUidStr] = useState(initialUid ? String(initialUid) : '')
  const [selectedUserLabel, setSelectedUserLabel] = useState(
    initialUid ? `UID #${initialUid}` : '',
  )
  const [permInput, setPermInput] = useState(initialPermission ?? '')
  const [appliedPerm, setAppliedPerm] = useState(initialPermission ?? '')

  const uidNum = Number(selectedUidStr)
  const validUid = Number.isFinite(uidNum) && uidNum > 0 ? Math.floor(uidNum) : 0

  const explainQ = useQuery({
    queryKey: ['rbac-explain', validUid, appliedPerm],
    queryFn: () => adminAPI.explainUserRbac(validUid, appliedPerm || undefined),
    enabled: validUid > 0,
  })

  const data = explainQ.data

  const sourceKindLabel = (k: string) => {
    switch (k) {
      case 'direct':
        return t('rbac.explainSourceDirect')
      case 'team':
        return t('rbac.explainSourceTeam')
      case 'role_inherit':
        return t('rbac.explainSourceInherit')
      default:
        return t('rbac.explainSourceBuiltin')
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className='text-base'>{t('rbac.explainTitle')}</CardTitle>
        <CardDescription className='text-xs'>{t('rbac.explainDesc')}</CardDescription>
      </CardHeader>
      <CardContent className='space-y-5'>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            const nextPerm = permInput.trim()
            setAppliedPerm(nextPerm)
            onTargetChange?.(validUid || undefined, nextPerm || undefined)
          }}
          className='flex flex-wrap items-center gap-2'
        >
          <RemoteEntityCombobox
            queryKeyPrefix='rbac-explain-user'
            fetchPage={fetchUserUidOptions}
            value={selectedUidStr}
            selectedLabel={selectedUserLabel}
            placeholder={t('rbac.explainSelectUser')}
            searchPlaceholder={t('combobox.searchUsers')}
            className='min-w-[240px] flex-1'
            testId='rbac-explain-user-select'
            onChange={(val, opt) => {
              setSelectedUidStr(val)
              setSelectedUserLabel(opt?.label ?? '')
              const parsed = Number(val)
              onTargetChange?.(
                Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined,
                appliedPerm || undefined,
              )
            }}
          />
          <Input
            value={permInput}
            onChange={(e) => setPermInput(e.target.value)}
            placeholder={t('rbac.explainPermissionPlaceholder')}
            className='min-w-[240px] flex-1 font-mono text-xs'
            data-testid='rbac-explain-perm-input'
          />
          <Button type='submit' size='sm' disabled={validUid <= 0} className='gap-1.5'>
            <Search className='size-3.5' />
            <span>{t('rbac.explainRunBtn')}</span>
          </Button>
        </form>

        {validUid <= 0 ? (
          <p className='rounded-md border border-dashed py-10 text-center text-xs text-muted-foreground'>
            {t('rbac.explainEmpty')}
          </p>
        ) : explainQ.isLoading ? (
          <p className='py-8 text-center text-xs text-muted-foreground'>{t('common.loading')}</p>
        ) : explainQ.isError ? (
          <QueryErrorBanner
            error={explainQ.error}
            onRetry={() => void explainQ.refetch()}
            isRetrying={explainQ.isFetching}
            testId='rbac-explain-error'
          />
        ) : !data ? null : (
          <div className='space-y-5' data-testid='rbac-explain-result'>
            {data.isSuperAdmin && (
              <div className='flex items-center gap-2 rounded-md border border-primary/30 bg-primary/5 px-3 py-2 text-xs text-primary'>
                <Shield className='size-4 shrink-0' />
                <span>{t('rbac.explainSuperAdminBypass')}</span>
              </div>
            )}

            {/* Specific permission verdict */}
            {data.targetPermission && (
              <div
                className={`rounded-lg border p-3.5 text-xs ${
                  data.targetAllowed
                    ? 'border-emerald-500/40 bg-emerald-500/5'
                    : 'border-destructive/40 bg-destructive/5'
                }`}
                data-testid='rbac-explain-verdict'
              >
                <div className='flex flex-wrap items-center gap-2'>
                  {data.targetAllowed ? (
                    <CheckCircle2 className='size-4 text-emerald-600' />
                  ) : (
                    <XCircle className='size-4 text-destructive' />
                  )}
                  <Badge variant={data.targetAllowed ? 'default' : 'destructive'}>
                    {data.targetAllowed ? t('rbac.explainAllowed') : t('rbac.explainDenied')}
                  </Badge>
                  <code className='font-mono font-semibold'>{data.targetPermission}</code>
                </div>
                {(data.targetSources ?? []).length > 0 && (
                  <div className='mt-2 flex flex-wrap gap-1.5'>
                    {(data.targetSources ?? []).map((s, idx) => (
                      <Badge key={idx} variant='secondary' className='text-[10px]'>
                        {sourceKindLabel(s.sourceKind)}: {s.roleName}
                        {s.teamName ? ` (${s.teamName})` : ''}
                        {s.scopeKind && s.scopeKind !== 'global'
                          ? ` [${t(`rbac.scopes.${s.scopeKind}`)}]`
                          : ''}
                      </Badge>
                    ))}
                  </div>
                )}
                {(data.targetDeniedBy ?? []).length > 0 && (
                  <div className='mt-2 space-y-1 text-destructive'>
                    {(data.targetDeniedBy ?? []).map((d, idx) => (
                      <div key={idx} className='flex items-center gap-1.5'>
                        <ShieldBan className='size-3.5 shrink-0' />
                        <span>
                          SCP {d.teamName || d.teamId}: <code>{d.pattern}</code>
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {/* SoD Conflicts */}
            {(data.sodConflicts ?? []).length > 0 && (
              <div className='space-y-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs'>
                <div className='flex items-center gap-1.5 font-semibold text-amber-800 dark:text-amber-300'>
                  <AlertTriangle className='size-4' />
                  <span>{t('rbac.explainSoDConflicts')}</span>
                </div>
                <div className='flex flex-wrap gap-1.5'>
                  {(data.sodConflicts ?? []).map((c, i) => (
                    <Badge key={i} variant='destructive' className='font-mono text-[10px]'>
                      {c.roleA} ⚔ {c.roleB}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {/* Direct & Team-Inherited Roles */}
            <div className='grid gap-4 md:grid-cols-2'>
              <div className='space-y-2 rounded-lg border p-3'>
                <div className='flex items-center gap-1.5 text-xs font-semibold'>
                  <Shield className='size-3.5 text-primary' />
                  <span>{t('rbac.explainDirectRoles')}</span>
                </div>
                {(data.directRoles ?? []).length === 0 ? (
                  <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
                ) : (
                  <div className='space-y-1.5'>
                    {(data.directRoles ?? []).map((dr) => (
                      <div
                        key={dr.roleId || dr.roleName}
                        className='flex flex-wrap items-center justify-between gap-1 rounded bg-muted/40 px-2 py-1.5 text-xs'
                      >
                        <span className='font-medium'>{dr.roleName}</span>
                        <div className='flex items-center gap-1'>
                          <Badge variant='outline' className='text-[10px]'>
                            {t(`rbac.scopes.${dr.scopeKind || 'global'}`)}
                          </Badge>
                          {dr.expiresAt && (
                            <Badge variant='secondary' className='text-[10px]'>
                              {formatTimestamp(dr.expiresAt, i18n.language)}
                            </Badge>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div className='space-y-2 rounded-lg border p-3'>
                <div className='flex items-center gap-1.5 text-xs font-semibold'>
                  <Users className='size-3.5 text-primary' />
                  <span>{t('rbac.explainTeamRoles')}</span>
                </div>
                {(data.inheritedTeamRoles ?? []).length === 0 ? (
                  <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
                ) : (
                  <div className='space-y-1.5'>
                    {(data.inheritedTeamRoles ?? []).map((tr) => (
                      <div
                        key={tr.bindingId}
                        className='flex flex-wrap items-center justify-between gap-1 rounded bg-muted/40 px-2 py-1.5 text-xs'
                      >
                        <div>
                          <span className='font-medium'>{tr.roleName}</span>
                          <span className='ml-1.5 text-[11px] text-muted-foreground'>
                            ({tr.teamName || tr.teamId})
                          </span>
                        </div>
                        <Badge variant='outline' className='text-[10px]'>
                          {t(`rbac.scopes.${tr.scopeKind || 'global'}`)}
                        </Badge>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>

            {/* Role Inheritance Chain */}
            {(data.inheritedRoleChain ?? []).length > 0 && (
              <div className='space-y-2 rounded-lg border p-3'>
                <div className='flex items-center gap-1.5 text-xs font-semibold'>
                  <GitBranch className='size-3.5 text-primary' />
                  <span>{t('rbac.explainRoleChain')}</span>
                </div>
                <div className='flex flex-wrap gap-1.5'>
                  {(data.inheritedRoleChain ?? []).map((edge, idx) => (
                    <Badge key={idx} variant='secondary' className='font-mono text-[10px]'>
                      {edge.childRoleName} → {edge.parentRoleName}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {/* Org SCP Denials */}
            {(data.deniedByOrgCeiling ?? []).length > 0 && (
              <div className='space-y-2 rounded-lg border border-destructive/30 bg-destructive/5 p-3'>
                <div className='flex items-center gap-1.5 text-xs font-semibold text-destructive'>
                  <ShieldBan className='size-3.5' />
                  <span>{t('rbac.explainOrgCeilings')}</span>
                </div>
                <div className='flex flex-wrap gap-1.5'>
                  {(data.deniedByOrgCeiling ?? []).map((d, idx) => (
                    <Badge key={idx} variant='destructive' className='font-mono text-[10px]'>
                      {d.permission} ({d.teamName || d.teamId}: {d.pattern})
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {/* Expired Grants */}
            {(data.expiredGrants ?? []).length > 0 && (
              <div className='space-y-2 rounded-lg border p-3'>
                <div className='flex items-center gap-1.5 text-xs font-semibold text-muted-foreground'>
                  <Clock className='size-3.5' />
                  <span>{t('rbac.explainExpiredGrants')}</span>
                </div>
                <div className='flex flex-wrap gap-1.5'>
                  {(data.expiredGrants ?? []).map((g, idx) => (
                    <Badge key={idx} variant='outline' className='gap-1 text-[10px]'>
                      <span className='line-through'>
                        {sourceKindLabel(g.sourceKind)}: {g.roleName}
                        {g.teamName ? ` (${g.teamName})` : ''}
                      </span>
                      {g.expiresAt && (
                        <span className='font-mono text-muted-foreground'>
                          · {formatTimestamp(g.expiresAt, i18n.language)}
                        </span>
                      )}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {/* Effective Permissions Table */}
            <div className='space-y-2'>
              <h4 className='text-xs font-semibold'>
                {t('rbac.explainEffectivePerms', {
                  count: (data.effectivePermissions ?? []).length,
                })}
              </h4>
              <div className='grid max-h-[360px] gap-1.5 overflow-y-auto pr-1 sm:grid-cols-2'>
                {(data.effectivePermissions ?? []).map((ep) => (
                  <div
                    key={ep.code}
                    className='flex flex-col gap-1 rounded-md border px-2.5 py-2 text-xs'
                  >
                    <div className='font-medium'>{permissionLabel(t, ep.code)}</div>
                    <div className='font-mono text-[10px] text-muted-foreground'>{ep.code}</div>
                    <div className='flex flex-wrap gap-1 pt-0.5'>
                      {(ep.sources ?? []).map((src, i) => (
                        <Badge key={i} variant='secondary' className='text-[9px]'>
                          {sourceKindLabel(src.sourceKind)} · {src.roleName}
                          {src.teamName ? ` (${src.teamName})` : ''}
                        </Badge>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
