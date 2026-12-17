import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRightLeft, ExternalLink, GitBranch, Loader2, SearchCheck, Shield, ShieldBan, ShieldCheck, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { capabilityLabel } from '@/lib/acl-i18n'
import { parseAdminError } from '@/lib/api-client'
import {
  fetchAdminSpaceOptions,
  fetchAdminTeamOptions,
  fetchAdminUserOptions,
} from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

interface UserOrgRbacPanelProps {
  user: adminAPI.UserProfile
  onUpdated?: () => void
}

export function UserOrgRbacPanel({ user, onUpdated }: UserOrgRbacPanelProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()

  const [managerOverride, setManagerOverride] = useState<string | null>(null)
  const [managerLabelOverride, setManagerLabelOverride] = useState<string | null>(null)
  const [primaryTeamOverride, setPrimaryTeamOverride] = useState<string | null>(null)
  const [primaryTeamLabelOverride, setPrimaryTeamLabelOverride] = useState<string | null>(null)

  const [transferOpen, setTransferOpen] = useState(false)
  const [transferTargetId, setTransferTargetId] = useState('')
  const [transferTargetLabel, setTransferTargetLabel] = useState('')

  const [simSpaceId, setSimSpaceId] = useState('')
  const [simSpaceLabel, setSimSpaceLabel] = useState('')
  const [simResult, setSimResult] = useState<adminAPI.ACLExplainResponse | null>(null)
  const [simLoading, setSimLoading] = useState(false)

  const handleSimulateSpaceAcl = async () => {
    if (!simSpaceId) return
    setSimLoading(true)
    try {
      const res = await adminAPI.explainACL(simSpaceId, null, user.accountId)
      setSimResult(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSimLoading(false)
    }
  }

  const reportingQ = useQuery({
    queryKey: ['admin-user-reporting', user.accountId],
    queryFn: () => adminAPI.getUserReportingLine(user.accountId),
    retry: false,
  })

  const rolesQ = useQuery({
    queryKey: ['admin-user-roles-detail', user.uid],
    queryFn: () => adminAPI.getUserRoles(user.uid),
    retry: false,
  })

  const managerId = managerOverride ?? reportingQ.data?.managerAccountId ?? user.managerAccountId ?? ''
  const hydratedManager = reportingQ.data?.manager
  const managerLabel =
    managerLabelOverride ??
    (hydratedManager
      ? hydratedManager.nickname ||
        hydratedManager.username ||
        hydratedManager.email ||
        (hydratedManager.uid ? `#${hydratedManager.uid}` : managerId)
      : managerId)
  const primaryTeamId =
    primaryTeamOverride ?? reportingQ.data?.primaryTeamId ?? user.primaryTeamId ?? ''
  const primaryTeamLabel =
    primaryTeamLabelOverride ?? reportingQ.data?.primaryTeamName ?? primaryTeamId

  const saveReportingMut = useMutation({
    mutationFn: () =>
      adminAPI.setUserReportingLine(user.accountId, {
        managerAccountId: managerId,
        primaryTeamId,
      }),
    onSuccess: () => {
      toast.success(t('users.detail.reportingSaved'))
      setManagerOverride(null)
      setManagerLabelOverride(null)
      setPrimaryTeamOverride(null)
      setPrimaryTeamLabelOverride(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-reporting', user.accountId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-detail', user.uid] })
      onUpdated?.()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const transferReportsMut = useMutation({
    mutationFn: () => adminAPI.transferDirectReports(user.accountId, transferTargetId),
    onSuccess: (res) => {
      toast.success(t('users.detail.transferReportsDone', { count: res.transferredCount }))
      setTransferOpen(false)
      setTransferTargetId('')
      setTransferTargetLabel('')
      void qc.invalidateQueries({ queryKey: ['admin-user-reporting', user.accountId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-delete-impact', user.uid] })
      onUpdated?.()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const subordinates = reportingQ.data?.directReports ?? []
  const directAssignments = rolesQ.data?.assignments ?? []
  const directRoleNames = rolesQ.data?.roleNames ?? user.roles ?? []
  const inheritedRoles = rolesQ.data?.inheritedRoles ?? user.inheritedRoles ?? []

  return (
    <div className='space-y-4'>
      {/* Reporting Line & Primary Department */}
      <div className='space-y-3 rounded-lg border p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div>
            <div className='flex items-center gap-1.5 text-sm font-semibold'>
              <GitBranch className='size-4 text-primary' />
              <span>{t('users.detail.reportingTitle')}</span>
            </div>
            <p className='mt-0.5 text-xs text-muted-foreground'>{t('users.detail.reportingDesc')}</p>
          </div>
          {subordinates.length > 0 && (
            <Button
              size='sm'
              variant='outline'
              className='h-7 gap-1.5 text-xs'
              onClick={() => setTransferOpen(true)}
              data-testid='user-transfer-reports-btn'
            >
              <ArrowRightLeft className='size-3.5' />
              <span>{t('users.detail.transferReportsBtn')}</span>
            </Button>
          )}
        </div>

          {reportingQ.isError && (
            <div className='flex items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
              <span>{parseAdminError(reportingQ.error).message}</span>
              <Button size='sm' variant='outline' className='h-7 text-xs' onClick={() => void reportingQ.refetch()}>
                {t('common.refresh')}
              </Button>
            </div>
          )}
          <div className='grid gap-3 sm:grid-cols-2'>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('users.detail.directManager')}</Label>
            <RemoteEntityCombobox
              queryKeyPrefix={`user-reporting-mgr-${user.accountId}`}
              fetchPage={fetchAdminUserOptions}
              value={managerId}
              selectedLabel={managerLabel}
              placeholder={t('users.detail.directManager')}
              searchPlaceholder={t('combobox.searchUsers')}
              clearable
              onChange={(val, opt) => {
                setManagerOverride(val)
                setManagerLabelOverride(opt?.label ?? '')
              }}
            />
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('users.detail.primaryDepartment')}</Label>
            <RemoteEntityCombobox
              queryKeyPrefix={`user-reporting-team-${user.accountId}`}
              fetchPage={fetchAdminTeamOptions}
              value={primaryTeamId}
              selectedLabel={primaryTeamLabel}
              placeholder={t('users.detail.primaryDepartment')}
              searchPlaceholder={t('combobox.searchTeams')}
              clearable
              onChange={(val, opt) => {
                setPrimaryTeamOverride(val)
                setPrimaryTeamLabelOverride(opt?.label ?? '')
              }}
            />
          </div>
        </div>

        <div className='flex justify-end'>
          <Button
            size='sm'
            className='h-8 text-xs'
            disabled={saveReportingMut.isPending}
            onClick={() => saveReportingMut.mutate()}
            data-testid='user-save-reporting-btn'
          >
            {saveReportingMut.isPending && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
            {t('users.detail.saveReporting')}
          </Button>
        </div>

        {/* Subordinates */}
        <div className='space-y-1.5 border-t pt-2.5'>
          <div className='flex items-center gap-1.5 text-xs font-medium text-muted-foreground'>
            <Users className='size-3.5' />
            <span>{t('users.detail.subordinatesTitle', { count: subordinates.length })}</span>
          </div>
          {subordinates.length === 0 ? (
            <p className='text-xs text-muted-foreground'>{t('users.detail.noSubordinates')}</p>
          ) : (
            <div className='flex flex-wrap gap-1.5'>
              {subordinates.map((sub) => (
                <Badge key={sub.accountId} variant='outline' className='text-[11px]'>
                  {sub.nickname || sub.username || sub.email || sub.accountId}
                  {sub.uid ? ` #${sub.uid}` : ''}
                </Badge>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* RBAC Direct vs Inherited Roles Breakdown */}
      <div className='space-y-3 rounded-lg border p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex items-center gap-1.5 text-sm font-semibold'>
            <Shield className='size-4 text-primary' />
            <span>{t('users.detail.directRolesTitle')}</span>
          </div>
          <Button size='sm' variant='outline' className='h-7 gap-1.5 text-xs' asChild>
            <Link to='/rbac' search={{ tab: 'explain', explainUid: user.uid }}>
              <ExternalLink className='size-3.5' />
              <span>{t('users.detail.explainRbacBtn')}</span>
            </Link>
          </Button>
        </div>

        {directAssignments.length > 0 ? (
          <div className='flex flex-wrap gap-1.5'>
            {directAssignments.map((a) => (
              <Badge key={a.roleId || a.roleName} variant='default' className='gap-1 text-xs'>
                <span>{a.roleName}</span>
                {a.scopeKind && a.scopeKind !== 'global' && (
                  <span className='opacity-80'>[{t(`rbac.scopes.${a.scopeKind}`)}]</span>
                )}
                {a.expiresAt && (
                  <span className='opacity-80'>
                    ({formatTimestamp(a.expiresAt, i18n.language)})
                  </span>
                )}
              </Badge>
            ))}
          </div>
        ) : (
          <div className='flex flex-wrap gap-1.5'>
            {directRoleNames.map((rn) => (
              <Badge key={rn} variant='default' className='text-xs'>
                {rn}
              </Badge>
            ))}
          </div>
        )}

        <div className='space-y-1.5 border-t pt-2.5'>
          <div className='text-xs font-medium text-muted-foreground'>
            {t('users.detail.inheritedRolesTitle')}
          </div>
          {inheritedRoles.length === 0 ? (
            <p className='text-xs text-muted-foreground'>{t('users.detail.noInheritedRoles')}</p>
          ) : (
            <div className='flex flex-wrap gap-1.5'>
              {inheritedRoles.map((rn) => (
                <Badge key={rn} variant='secondary' className='text-xs'>
                  {rn}
                </Badge>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* L3 Resource ACL Quick Simulator */}
      <div className='space-y-3 rounded-lg border p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div>
            <div className='flex items-center gap-1.5 text-sm font-semibold'>
              <SearchCheck className='size-4 text-primary' />
              <span>{t('users.detail.aclSimTitle')}</span>
            </div>
            <p className='mt-0.5 text-xs text-muted-foreground'>{t('users.detail.aclSimDesc')}</p>
          </div>
          <Button size='sm' variant='outline' className='h-7 gap-1.5 text-xs' asChild>
            <Link
              to='/acl'
              search={{
                tab: 'audit',
                accountId: user.accountId,
                spaceId: simSpaceId || undefined,
              }}
            >
              <ExternalLink className='size-3.5' />
              <span>{t('users.detail.openAclCenterBtn')}</span>
            </Link>
          </Button>
        </div>

        <div className='flex flex-wrap gap-2'>
          <RemoteEntityCombobox
            queryKeyPrefix={`user-acl-sim-space-${user.accountId}`}
            fetchPage={fetchAdminSpaceOptions}
            value={simSpaceId}
            selectedLabel={simSpaceLabel}
            placeholder={t('acl.selectSpace')}
            searchPlaceholder={t('combobox.searchSpaces')}
            className='min-w-[200px] flex-1'
            onChange={(val, opt) => {
              setSimSpaceId(val)
              setSimSpaceLabel(opt?.label ?? '')
              setSimResult(null)
            }}
          />
          <Button
            size='sm'
            disabled={!simSpaceId || simLoading}
            onClick={() => void handleSimulateSpaceAcl()}
            data-testid='user-acl-sim-btn'
          >
            {simLoading && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
            {t('acl.explainRun')}
          </Button>
        </div>

        {simResult && (
          <div className='space-y-2 rounded-md border bg-muted/20 p-3 text-xs'>
            <div className='flex flex-wrap items-center gap-1.5'>
              {simResult.superAdminOverride && (
                <Badge variant='secondary' className='gap-1 text-[10px]'>
                  <ShieldCheck className='size-3' />
                  {t('acl.explainSuperAdminOverride')}
                </Badge>
              )}
              {simResult.ownerTeamImplicitManage && (
                <Badge variant='secondary' className='gap-1 text-[10px]'>
                  <ShieldCheck className='size-3' />
                  {t('acl.explainOwnerTeamImplicit')}
                </Badge>
              )}
            </div>
            <div className='flex flex-wrap gap-1'>
              {simResult.effective.length === 0 ? (
                <Badge variant='destructive'>
                  {simResult.traverseOnly ? t('acl.explainTraverseOnly') : t('acl.explainNoAccess')}
                </Badge>
              ) : (
                simResult.effective.map((c) => (
                  <Badge
                    key={c}
                    variant='secondary'
                    className='border-emerald-500/30 bg-emerald-500/10 text-[10px] text-emerald-800 dark:text-emerald-300'
                  >
                    {capabilityLabel(t, c)}
                  </Badge>
                ))
              )}
            </div>
            {(simResult.blockedByOrgCeilings?.length ?? 0) > 0 && (
              <div className='space-y-1 border-t pt-2 text-destructive'>
                <div className='flex items-center gap-1 font-medium'>
                  <ShieldBan className='size-3.5' />
                  <span>
                    {t('acl.explainOrgCeilingsTitle', {
                      count: simResult.blockedByOrgCeilings?.length ?? 0,
                    })}
                  </span>
                </div>
                {(simResult.blockedByOrgCeilings ?? []).map((hit, idx) => (
                  <div key={`${hit.teamId}-${idx}`} className='text-[11px]'>
                    {hit.teamName || hit.teamId} ({hit.pattern}):{' '}
                    {hit.capabilities.map((c) => capabilityLabel(t, c)).join(', ')}
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Transfer Direct Reports Dialog */}
      <Dialog open={transferOpen} onOpenChange={setTransferOpen}>
        <DialogContent className='max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('users.detail.transferReportsTitle')}</DialogTitle>
            <DialogDescription>{t('users.detail.transferReportsDesc')}</DialogDescription>
          </DialogHeader>
          <div className='space-y-2 py-2'>
            <Label>{t('users.detail.transferReportsTarget')}</Label>
            <RemoteEntityCombobox
              queryKeyPrefix='transfer-direct-reports-target'
              fetchPage={fetchAdminUserOptions}
              value={transferTargetId}
              selectedLabel={transferTargetLabel}
              placeholder={t('users.detail.transferReportsTarget')}
              searchPlaceholder={t('combobox.searchUsers')}
              clearable
              onChange={(val, opt) => {
                setTransferTargetId(val)
                setTransferTargetLabel(opt?.label ?? '')
              }}
            />
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setTransferOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              disabled={transferReportsMut.isPending}
              onClick={() => transferReportsMut.mutate()}
              data-testid='user-transfer-reports-confirm'
            >
              {t('common.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
