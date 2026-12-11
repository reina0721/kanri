import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  Scale,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Unlock,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'

export function CompliancePage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.retention.write'))
  const unlocked = Boolean(bearerToken.trim())

  // Filters
  const [holdStatusFilter, setHoldStatusFilter] = useState<'' | 'active' | 'released'>('')
  const [holdScopeFilter, setHoldScopeFilter] = useState<'' | adminAPI.LegalHoldScopeType>('')
  const [wormSpaceFilter, setWormSpaceFilter] = useState('')

  // Legal Hold create & release dialogs
  const [holdCreateOpen, setHoldCreateOpen] = useState(false)
  const [holdCaseNumber, setHoldCaseNumber] = useState('')
  const [holdName, setHoldName] = useState('')
  const [holdScopeType, setHoldScopeType] = useState<adminAPI.LegalHoldScopeType>('space')
  const [holdSpaceId, setHoldSpaceId] = useState('')
  const [holdTargetId, setHoldTargetId] = useState('')
  const [holdReason, setHoldReason] = useState('')

  const [releaseTarget, setReleaseTarget] = useState<adminAPI.LegalHold | null>(null)
  const [releaseReason, setReleaseReason] = useState('')

  // WORM create / edit / delete dialogs
  const [wormModalOpen, setWormModalOpen] = useState(false)
  const [editingWorm, setEditingWorm] = useState<adminAPI.WORMPolicy | null>(null)
  const [wormName, setWormName] = useState('')
  const [wormDesc, setWormDesc] = useState('')
  const [wormScopeType, setWormScopeType] = useState<'space' | 'folder'>('space')
  const [wormSpaceId, setWormSpaceId] = useState('')
  const [wormTargetId, setWormTargetId] = useState('')
  const [wormRetentionDays, setWormRetentionDays] = useState('365')
  const [wormMode, setWormMode] = useState<adminAPI.WORMMode>('governance')
  const [wormImmutableEdits, setWormImmutableEdits] = useState(false)
  const [wormEnabled, setWormEnabled] = useState(true)
  const [deleteWormTarget, setDeleteWormTarget] = useState<adminAPI.WORMPolicy | null>(null)

  const spacesQ = useQuery({
    queryKey: ['admin-spaces', { includeArchived: true }],
    queryFn: () => adminAPI.adminListSpaces(true),
  })

  const holdsQ = useQuery({
    queryKey: ['admin-retention-legal-holds', holdStatusFilter, holdScopeFilter],
    queryFn: () =>
      adminAPI.listLegalHolds({
        status: holdStatusFilter || undefined,
        scopeType: holdScopeFilter || undefined,
        page: 1,
        pageSize: 100,
      }),
  })

  const wormQ = useQuery({
    queryKey: ['admin-retention-worm-policies', wormSpaceFilter],
    queryFn: () =>
      adminAPI.listWORMPolicies({
        spaceId: wormSpaceFilter || undefined,
        page: 1,
        pageSize: 100,
      }),
  })

  const spaces = useMemo(() => spacesQ.data ?? [], [spacesQ.data])
  const spacesById = useMemo(
    () => Object.fromEntries(spaces.map((s) => [s.spaceId, s])),
    [spaces],
  )

  const requireToken = () => {
    const tok = bearerToken.trim()
    if (!tok) {
      throw new Error(t('elevated.unlockRequired'))
    }
    return tok
  }

  const createHoldMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      const targetId = holdScopeType === 'space' ? holdSpaceId : holdTargetId.trim()
      return adminAPI.createLegalHold(tok, {
        caseNumber: holdCaseNumber.trim() || undefined,
        name: holdName.trim(),
        reason: holdReason.trim() || undefined,
        scopeType: holdScopeType,
        spaceId: holdScopeType === 'account' ? undefined : holdSpaceId || undefined,
        targetId,
      })
    },
    onSuccess: () => {
      toast.success(t('compliance.holds.createdToast'))
      setHoldCreateOpen(false)
      setHoldCaseNumber('')
      setHoldName('')
      setHoldScopeType('space')
      setHoldSpaceId('')
      setHoldTargetId('')
      setHoldReason('')
      void qc.invalidateQueries({ queryKey: ['admin-retention-legal-holds'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const releaseHoldMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      return adminAPI.releaseLegalHold(tok, releaseTarget!.holdId, releaseReason.trim() || undefined)
    },
    onSuccess: () => {
      toast.success(t('compliance.holds.releasedToast'))
      setReleaseTarget(null)
      setReleaseReason('')
      void qc.invalidateQueries({ queryKey: ['admin-retention-legal-holds'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openCreateWorm = () => {
    setEditingWorm(null)
    setWormName('')
    setWormDesc('')
    setWormScopeType('space')
    setWormSpaceId(spaces[0]?.spaceId || '')
    setWormTargetId('')
    setWormRetentionDays('365')
    setWormMode('governance')
    setWormImmutableEdits(false)
    setWormEnabled(true)
    setWormModalOpen(true)
  }

  const openEditWorm = (policy: adminAPI.WORMPolicy) => {
    setEditingWorm(policy)
    setWormName(policy.name)
    setWormDesc(policy.description || '')
    setWormScopeType(policy.scopeType === 'folder' ? 'folder' : 'space')
    setWormSpaceId(policy.spaceId)
    setWormTargetId(policy.targetId)
    setWormRetentionDays(String(policy.retentionDays))
    setWormMode(policy.mode === 'compliance' ? 'compliance' : 'governance')
    setWormImmutableEdits(policy.immutableEdits)
    setWormEnabled(policy.enabled)
    setWormModalOpen(true)
  }

  const saveWormMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      const days = Math.max(1, Number(wormRetentionDays) || 30)
      if (editingWorm) {
        return adminAPI.updateWORMPolicy(tok, editingWorm.policyId, {
          name: wormName.trim(),
          description: wormDesc.trim(),
          retentionDays: days,
          immutableEdits: wormImmutableEdits,
          enabled: editingWorm.mode === 'compliance' ? true : wormEnabled,
        })
      }
      const targetId = wormScopeType === 'space' ? wormSpaceId : wormTargetId.trim()
      return adminAPI.createWORMPolicy(tok, {
        name: wormName.trim(),
        description: wormDesc.trim() || undefined,
        scopeType: wormScopeType,
        spaceId: wormSpaceId,
        targetId,
        retentionDays: days,
        mode: wormMode,
        immutableEdits: wormImmutableEdits,
        enabled: wormEnabled,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setWormModalOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-retention-worm-policies'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteWormMut = useMutation({
    mutationFn: (policyId: string) => {
      const tok = requireToken()
      return adminAPI.deleteWORMPolicy(tok, policyId)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteWormTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-retention-worm-policies'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const holds = holdsQ.data?.items ?? []
  const wormPolicies = wormQ.data?.items ?? []

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='compliance-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('compliance.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('compliance.subtitle')}</p>
          </div>
        </div>

        {canWrite && <ElevatedBearerBar description={t('compliance.elevatedDesc')} />}

        <Tabs defaultValue='holds' className='space-y-4'>
          <TabsList>
            <TabsTrigger value='holds' data-testid='compliance-tab-holds'>
              {t('compliance.tabs.holds')} ({holds.length})
            </TabsTrigger>
            <TabsTrigger value='worm' data-testid='compliance-tab-worm'>
              {t('compliance.tabs.worm')} ({wormPolicies.length})
            </TabsTrigger>
          </TabsList>

          {/* Legal Holds Tab */}
          <TabsContent value='holds' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <Scale className='size-4 text-primary' />
                    <span>{t('compliance.holds.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('compliance.holds.desc')}
                  </CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <select
                    value={holdStatusFilter}
                    onChange={(e) =>
                      setHoldStatusFilter(e.target.value as '' | 'active' | 'released')
                    }
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                    data-testid='holds-filter-status'
                  >
                    <option value=''>{t('users.filterAll')}</option>
                    <option value='active'>{t('compliance.holds.statusActive')}</option>
                    <option value='released'>{t('compliance.holds.statusReleased')}</option>
                  </select>
                  <select
                    value={holdScopeFilter}
                    onChange={(e) =>
                      setHoldScopeFilter(e.target.value as '' | adminAPI.LegalHoldScopeType)
                    }
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                  >
                    <option value=''>{t('compliance.holds.allScopes')}</option>
                    <option value='space'>{t('compliance.scopes.space')}</option>
                    <option value='folder'>{t('compliance.scopes.folder')}</option>
                    <option value='node'>{t('compliance.scopes.node')}</option>
                    <option value='account'>{t('compliance.scopes.account')}</option>
                  </select>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void holdsQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                  {canWrite && (
                    <Button
                      type='button'
                      size='sm'
                      disabled={!unlocked}
                      onClick={() => {
                        setHoldSpaceId(spaces[0]?.spaceId || '')
                        setHoldCreateOpen(true)
                      }}
                      data-testid='holds-create-btn'
                    >
                      <Plus className='mr-1.5 size-4' />
                      {t('compliance.holds.createBtn')}
                    </Button>
                  )}
                </div>
              </CardHeader>
              <CardContent>
                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('compliance.holds.colCase')}</TableHead>
                        <TableHead>{t('compliance.holds.colScope')}</TableHead>
                        <TableHead>{t('compliance.holds.colReason')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead>{t('compliance.holds.colTimestamps')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {holds.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={6}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {holdsQ.isLoading ? t('common.loading') : t('common.empty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        holds.map((hold) => {
                          const sp = hold.spaceId ? spacesById[hold.spaceId] : undefined
                          const isActive = hold.status === 'active'
                          return (
                            <TableRow key={hold.holdId} data-testid={`legal-hold-row-${hold.holdId}`}>
                              <TableCell className='text-xs'>
                                <div className='font-medium'>{hold.name}</div>
                                {hold.caseNumber && (
                                  <div className='font-mono text-[11px] text-muted-foreground'>
                                    {hold.caseNumber}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge variant='outline' className='text-[10px]'>
                                  {t(`compliance.scopes.${hold.scopeType}`, {
                                    defaultValue: hold.scopeType,
                                  })}
                                </Badge>
                                <div className='mt-1 font-mono text-[11px] text-muted-foreground'>
                                  {sp ? `${sp.name} (${hold.targetId})` : hold.targetId}
                                </div>
                              </TableCell>
                              <TableCell className='max-w-xs text-xs text-muted-foreground'>
                                <div>{hold.reason || '—'}</div>
                                {hold.releaseReason && (
                                  <div className='mt-0.5 text-[11px] text-emerald-700 dark:text-emerald-300'>
                                    {t('compliance.holds.releaseReasonInline', {
                                      reason: hold.releaseReason,
                                    })}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell>
                                {isActive ? (
                                  <Badge
                                    variant='destructive'
                                    className='gap-1 text-[11px]'
                                    data-testid={`hold-status-${hold.holdId}`}
                                  >
                                    <Lock className='size-3' />
                                    {t('compliance.holds.statusActive')}
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant='secondary'
                                    className='gap-1 text-[11px]'
                                    data-testid={`hold-status-${hold.holdId}`}
                                  >
                                    <Unlock className='size-3' />
                                    {t('compliance.holds.statusReleased')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell className='whitespace-nowrap text-[11px] text-muted-foreground'>
                                <div>{new Date(hold.createdAt).toLocaleString()}</div>
                                {hold.releasedAt && (
                                  <div>
                                    {t('compliance.holds.releasedAtLabel')}:{' '}
                                    {new Date(hold.releasedAt).toLocaleString()}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && isActive && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='outline'
                                    className='h-7 gap-1 text-xs'
                                    disabled={!unlocked}
                                    onClick={() => {
                                      setReleaseTarget(hold)
                                      setReleaseReason('')
                                    }}
                                    data-testid={`hold-release-btn-${hold.holdId}`}
                                  >
                                    <Unlock className='size-3.5' />
                                    <span>{t('compliance.holds.releaseBtn')}</span>
                                  </Button>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* WORM Policies Tab */}
          <TabsContent value='worm' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <ShieldCheck className='size-4 text-primary' />
                    <span>{t('compliance.worm.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>{t('compliance.worm.desc')}</CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <select
                    value={wormSpaceFilter}
                    onChange={(e) => setWormSpaceFilter(e.target.value)}
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                  >
                    <option value=''>{t('compliance.worm.allSpaces')}</option>
                    {spaces.map((sp) => (
                      <option key={sp.spaceId} value={sp.spaceId}>
                        {sp.name}
                      </option>
                    ))}
                  </select>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void wormQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                  {canWrite && (
                    <Button
                      type='button'
                      size='sm'
                      disabled={!unlocked}
                      onClick={openCreateWorm}
                      data-testid='worm-create-btn'
                    >
                      <Plus className='mr-1.5 size-4' />
                      {t('compliance.worm.createBtn')}
                    </Button>
                  )}
                </div>
              </CardHeader>
              <CardContent>
                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('compliance.worm.colName')}</TableHead>
                        <TableHead>{t('compliance.worm.colScope')}</TableHead>
                        <TableHead>{t('compliance.worm.colMode')}</TableHead>
                        <TableHead>{t('compliance.worm.colRetention')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {wormPolicies.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={6}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {wormQ.isLoading ? t('common.loading') : t('common.empty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        wormPolicies.map((pol) => {
                          const sp = spacesById[pol.spaceId]
                          const isCompliance = pol.mode === 'compliance'
                          return (
                            <TableRow key={pol.policyId} data-testid={`worm-policy-row-${pol.policyId}`}>
                              <TableCell className='text-xs'>
                                <div className='font-medium'>{pol.name}</div>
                                {pol.description && (
                                  <p className='max-w-xs truncate text-[11px] text-muted-foreground'>
                                    {pol.description}
                                  </p>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge variant='outline' className='text-[10px]'>
                                  {t(`compliance.scopes.${pol.scopeType}`, {
                                    defaultValue: pol.scopeType,
                                  })}
                                </Badge>
                                <div className='mt-1 font-mono text-[11px] text-muted-foreground'>
                                  {sp ? sp.name : pol.spaceId}
                                  {pol.scopeType === 'folder' ? ` / ${pol.targetId}` : ''}
                                </div>
                              </TableCell>
                              <TableCell>
                                {isCompliance ? (
                                  <Badge
                                    variant='destructive'
                                    className='gap-1 text-[11px]'
                                    data-testid={`worm-mode-${pol.policyId}`}
                                  >
                                    <ShieldAlert className='size-3' />
                                    {t('compliance.worm.modeCompliance')}
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant='secondary'
                                    className='text-[11px]'
                                    data-testid={`worm-mode-${pol.policyId}`}
                                  >
                                    {t('compliance.worm.modeGovernance')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <div className='font-mono font-medium'>
                                  {t('compliance.worm.retentionDaysValue', {
                                    days: pol.retentionDays,
                                  })}
                                </div>
                                {pol.immutableEdits && (
                                  <Badge variant='outline' className='mt-1 text-[10px]'>
                                    {t('compliance.worm.immutableEditsBadge')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell>
                                <Badge
                                  variant={pol.enabled ? 'secondary' : 'outline'}
                                  className='text-[11px]'
                                >
                                  {pol.enabled
                                    ? t('compliance.worm.enabledBadge')
                                    : t('compliance.worm.disabledBadge')}
                                </Badge>
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && (
                                  <div className='flex justify-end gap-1'>
                                    <Button
                                      type='button'
                                      size='sm'
                                      variant='outline'
                                      className='h-7 gap-1 text-xs'
                                      disabled={!unlocked}
                                      onClick={() => openEditWorm(pol)}
                                      data-testid={`worm-edit-btn-${pol.policyId}`}
                                    >
                                      <Pencil className='size-3' />
                                      <span>{t('common.edit')}</span>
                                    </Button>
                                    <Button
                                      type='button'
                                      size='icon'
                                      variant='ghost'
                                      className='h-7 w-7 text-destructive'
                                      disabled={!unlocked || (isCompliance && pol.enabled)}
                                      title={
                                        isCompliance && pol.enabled
                                          ? t('compliance.worm.complianceImmutableTooltip')
                                          : t('common.delete')
                                      }
                                      onClick={() => setDeleteWormTarget(pol)}
                                      data-testid={`worm-delete-btn-${pol.policyId}`}
                                    >
                                      <Trash2 className='size-3.5' />
                                    </Button>
                                  </div>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>

        {/* Create Legal Hold Dialog */}
        <Dialog open={holdCreateOpen} onOpenChange={setHoldCreateOpen}>
          <DialogContent className='sm:max-w-lg' data-testid='hold-create-dialog'>
            <DialogHeader>
              <DialogTitle>{t('compliance.holds.createDialogTitle')}</DialogTitle>
              <DialogDescription>{t('compliance.holds.createDialogDesc')}</DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createHoldMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.nameLabel')}</Label>
                  <Input
                    value={holdName}
                    onChange={(e) => setHoldName(e.target.value)}
                    required
                    placeholder='2026 Regulatory Audit Preservation'
                    data-testid='hold-form-name'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.caseNumberLabel')}</Label>
                  <Input
                    value={holdCaseNumber}
                    onChange={(e) => setHoldCaseNumber(e.target.value)}
                    placeholder='CASE-2026-001'
                    className='font-mono text-xs'
                    data-testid='hold-form-case'
                  />
                </div>
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.scopeTypeLabel')}</Label>
                  <select
                    value={holdScopeType}
                    onChange={(e) =>
                      setHoldScopeType(e.target.value as adminAPI.LegalHoldScopeType)
                    }
                    className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                    data-testid='hold-form-scope'
                  >
                    <option value='space'>{t('compliance.scopes.space')}</option>
                    <option value='folder'>{t('compliance.scopes.folder')}</option>
                    <option value='node'>{t('compliance.scopes.node')}</option>
                    <option value='account'>{t('compliance.scopes.account')}</option>
                  </select>
                </div>

                {holdScopeType !== 'account' && (
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('spaces.name')}</Label>
                    <select
                      value={holdSpaceId}
                      onChange={(e) => setHoldSpaceId(e.target.value)}
                      required
                      className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                      data-testid='hold-form-space'
                    >
                      <option value=''>{t('acl.selectSpace')}</option>
                      {spaces.map((sp) => (
                        <option key={sp.spaceId} value={sp.spaceId}>
                          {sp.name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
              </div>

              {holdScopeType !== 'space' && (
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.targetIdLabel')}</Label>
                  <Input
                    value={holdTargetId}
                    onChange={(e) => setHoldTargetId(e.target.value)}
                    required
                    placeholder={t('compliance.holds.targetIdPlaceholder')}
                    className='font-mono text-xs'
                    data-testid='hold-form-target'
                  />
                </div>
              )}

              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.holds.colReason')}</Label>
                <Textarea
                  value={holdReason}
                  onChange={(e) => setHoldReason(e.target.value)}
                  rows={2}
                  placeholder={t('compliance.holds.reasonPlaceholder')}
                  data-testid='hold-form-reason'
                />
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setHoldCreateOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={createHoldMut.isPending}
                  data-testid='hold-form-submit'
                >
                  {createHoldMut.isPending ? t('common.saving') : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Release Legal Hold Dialog */}
        <Dialog open={releaseTarget !== null} onOpenChange={(o) => !o && setReleaseTarget(null)}>
          <DialogContent className='sm:max-w-md' data-testid='hold-release-dialog'>
            <DialogHeader>
              <DialogTitle>{t('compliance.holds.releaseDialogTitle')}</DialogTitle>
              <DialogDescription>
                {t('compliance.holds.releaseDialogDesc', { name: releaseTarget?.name || '' })}
              </DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                releaseHoldMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.holds.releaseReasonLabel')}</Label>
                <Textarea
                  value={releaseReason}
                  onChange={(e) => setReleaseReason(e.target.value)}
                  rows={2}
                  required
                  placeholder={t('compliance.holds.releaseReasonPlaceholder')}
                  data-testid='hold-release-reason'
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setReleaseTarget(null)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={releaseHoldMut.isPending}
                  data-testid='hold-release-submit'
                >
                  {releaseHoldMut.isPending
                    ? t('common.saving')
                    : t('compliance.holds.releaseBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Create / Edit WORM Policy Dialog */}
        <Dialog open={wormModalOpen} onOpenChange={setWormModalOpen}>
          <DialogContent
            className='max-h-[88vh] overflow-y-auto sm:max-w-lg'
            data-testid='worm-dialog'
          >
            <DialogHeader>
              <DialogTitle>
                {editingWorm
                  ? t('compliance.worm.editDialogTitle')
                  : t('compliance.worm.createDialogTitle')}
              </DialogTitle>
              <DialogDescription>{t('compliance.worm.dialogDesc')}</DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                saveWormMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.worm.colName')}</Label>
                <Input
                  value={wormName}
                  onChange={(e) => setWormName(e.target.value)}
                  required
                  placeholder='7-Year Financial Record Immutability'
                  data-testid='worm-form-name'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.description')}</Label>
                <Textarea
                  value={wormDesc}
                  onChange={(e) => setWormDesc(e.target.value)}
                  rows={2}
                />
              </div>

              {!editingWorm && (
                <>
                  <div className='grid gap-3 sm:grid-cols-2'>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('compliance.holds.scopeTypeLabel')}</Label>
                      <select
                        value={wormScopeType}
                        onChange={(e) => setWormScopeType(e.target.value as 'space' | 'folder')}
                        className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                        data-testid='worm-form-scope'
                      >
                        <option value='space'>{t('compliance.scopes.space')}</option>
                        <option value='folder'>{t('compliance.scopes.folder')}</option>
                      </select>
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('spaces.name')}</Label>
                      <select
                        value={wormSpaceId}
                        onChange={(e) => setWormSpaceId(e.target.value)}
                        required
                        className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                        data-testid='worm-form-space'
                      >
                        <option value=''>{t('acl.selectSpace')}</option>
                        {spaces.map((sp) => (
                          <option key={sp.spaceId} value={sp.spaceId}>
                            {sp.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  </div>
                  {wormScopeType === 'folder' && (
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('compliance.worm.folderNodeIdLabel')}</Label>
                      <Input
                        value={wormTargetId}
                        onChange={(e) => setWormTargetId(e.target.value)}
                        required
                        className='font-mono text-xs'
                      />
                    </div>
                  )}
                </>
              )}

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.worm.retentionDaysLabel')}</Label>
                  <Input
                    type='number'
                    min={editingWorm?.mode === 'compliance' ? editingWorm.retentionDays : 1}
                    max={36500}
                    value={wormRetentionDays}
                    onChange={(e) => setWormRetentionDays(e.target.value)}
                    required
                    data-testid='worm-form-days'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.worm.colMode')}</Label>
                  <select
                    value={wormMode}
                    disabled={Boolean(editingWorm)}
                    onChange={(e) => setWormMode(e.target.value as adminAPI.WORMMode)}
                    className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm disabled:opacity-60'
                    data-testid='worm-form-mode'
                  >
                    <option value='governance'>{t('compliance.worm.modeGovernance')}</option>
                    <option value='compliance'>{t('compliance.worm.modeCompliance')}</option>
                  </select>
                </div>
              </div>

              {wormMode === 'compliance' && (
                <div
                  className='flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2.5 text-xs text-destructive'
                  data-testid='worm-compliance-warning'
                >
                  <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                  <p>{t('compliance.worm.complianceModeWarning')}</p>
                </div>
              )}

              <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                <div>
                  <Label className='text-xs'>{t('compliance.worm.immutableEditsLabel')}</Label>
                  <p className='text-[11px] text-muted-foreground'>
                    {t('compliance.worm.immutableEditsHint')}
                  </p>
                </div>
                <Switch checked={wormImmutableEdits} onCheckedChange={setWormImmutableEdits} />
              </div>

              <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                <Label className='text-xs'>{t('compliance.worm.enabledLabel')}</Label>
                <Switch
                  checked={wormEnabled}
                  disabled={editingWorm?.mode === 'compliance'}
                  onCheckedChange={setWormEnabled}
                />
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setWormModalOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  variant={wormMode === 'compliance' && !editingWorm ? 'destructive' : 'default'}
                  disabled={saveWormMut.isPending}
                  data-testid='worm-form-submit'
                >
                  {saveWormMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={deleteWormTarget !== null}
          onOpenChange={(o) => !o && setDeleteWormTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('compliance.worm.deleteConfirm', { name: deleteWormTarget?.name || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteWormMut.isPending}
          handleConfirm={() => deleteWormTarget && deleteWormMut.mutate(deleteWormTarget.policyId)}
        />
      </Main>
    </>
  )
}
