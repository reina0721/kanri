import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertOctagon,
  ArrowRight,
  Database,
  HardDrive,
  Layers,
  Pencil,
  Plus,
  Server,
  Settings2,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { InfraReconfigDialog } from './infra-reconfig-dialog'
import { RuntimeConfigPanel } from './runtime-config-panel'
import { SecretsPanel } from './secrets-panel'
import { SystemUpdatePanel } from './system-update-panel'

export function SystemOpsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  // Feature flags
  const [flagKey, setFlagKey] = useState('')
  const [flagDesc, setFlagDesc] = useState('')
  const [editingFlag, setEditingFlag] = useState<adminAPI.FeatureFlag | null>(null)
  const [editEnabled, setEditEnabled] = useState(true)
  const [editRollout, setEditRollout] = useState(100)
  const [editDesc, setEditDesc] = useState('')

  // Invitations
  const [inviteCode, setInviteCode] = useState('')
  const [inviteInfo, setInviteInfo] = useState<Record<string, unknown> | null>(null)

  // Infrastructure reconfiguration modal
  const [infraOpen, setInfraOpen] = useState(false)

  const flagsQ = useQuery({
    queryKey: ['feature-flags'],
    queryFn: () => adminAPI.listFeatureFlags(),
  })

  const runtimeInfraQ = useQuery({
    queryKey: ['setup-runtime-status'],
    queryFn: () => adminAPI.getSetupStatus(),
  })

  const createFlagMut = useMutation({
    mutationFn: adminAPI.createFeatureFlag,
    onSuccess: () => {
      toast.success(t('common.success'))
      setFlagKey('')
      setFlagDesc('')
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const patchFlagMut = useMutation({
    mutationFn: ({
      key,
      body,
    }: {
      key: string
      body: { description?: string; enabled?: boolean; rolloutPercent?: number; reason?: string }
    }) => adminAPI.patchFeatureFlag(key, body),
    onSuccess: () => {
      toast.success(t('common.success'))
      setEditingFlag(null)
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openEditFlag = (flag: adminAPI.FeatureFlag) => {
    setEditingFlag(flag)
    setEditEnabled(flag.enabled)
    setEditRollout(flag.rolloutPercent)
    setEditDesc(flag.description || '')
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('system.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('system.subtitle')}</p>
        </div>

        {runtimeInfraQ.data && (
          <Card>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
              <div className='flex flex-wrap items-center gap-2'>
                <CardTitle className='text-base'>{t('setup.infraOverviewTitle')}</CardTitle>
                {typeof runtimeInfraQ.data.storeCount === 'number' &&
                  runtimeInfraQ.data.storeCount > 0 && (
                    <Badge variant='secondary' className='gap-1 font-mono text-xs'>
                      <Layers className='size-3' />
                      {t('system.infra.storeCountBadge', {
                        count: runtimeInfraQ.data.storeCount,
                      })}
                    </Badge>
                  )}
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <Button size='sm' asChild data-testid='manage-storage-topology-btn'>
                  <Link to='/storage'>
                    <Database className='mr-1.5 size-3.5' />
                    {t('system.infra.manageTopologyBtn')}
                    <ArrowRight className='ml-1.5 size-3.5' />
                  </Link>
                </Button>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => setInfraOpen(true)}
                  data-testid='open-infra-reconfig-btn'
                >
                  <Settings2 className='mr-1.5 size-3.5' />
                  {t('system.infra.reconfigBtn')}
                </Button>
              </div>
            </CardHeader>
            <CardContent className='space-y-4 text-sm'>
              <div className='grid gap-4 sm:grid-cols-3'>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <Database className='size-4' />
                    {t('setup.stepDb')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.dbMode === 'embedded'
                      ? t('setup.dbEmbeddedTitle')
                      : runtimeInfraQ.data.dbMode || 'MongoDB'}
                  </Badge>
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <Server className='size-4' />
                    {t('setup.cacheSection')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.cacheMode === 'redis'
                      ? 'Redis'
                      : t('setup.cacheMemory')}
                  </Badge>
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <HardDrive className='size-4' />
                    {t('setup.storageSection')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.storageDriver === 's3'
                      ? 'S3'
                      : t('setup.storageLocal')}
                  </Badge>
                </div>
              </div>

              {runtimeInfraQ.data.roles && (
                <div className='space-y-2 rounded-lg border bg-muted/30 px-3.5 py-2.5'>
                  <div className='text-xs font-medium text-muted-foreground'>
                    {t('system.infra.rolesOverviewLabel')}
                  </div>
                  <div className='flex flex-wrap gap-1.5'>
                    {(
                      ['config', 'data', 'audit', 'jobs', 'cache', 'blob', 'pubsub'] as const
                    ).map((roleKey) => {
                      const target = runtimeInfraQ.data?.roles?.[roleKey]
                      if (!target) return null
                      return (
                        <Badge
                          key={roleKey}
                          variant='outline'
                          className='gap-1 font-mono text-[11px]'
                        >
                          <span className='text-muted-foreground'>{roleKey}:</span>
                          <span>{target}</span>
                        </Badge>
                      )
                    })}
                  </div>
                </div>
              )}
            </CardContent>
          </Card>
        )}

        <Tabs defaultValue='runtime' className='space-y-4'>
          <TabsList className='flex-wrap'>
            <TabsTrigger value='runtime'>{t('system.runtimeTab')}</TabsTrigger>
            <TabsTrigger value='flags'>{t('system.flagsTab')}</TabsTrigger>
            <TabsTrigger value='secrets'>{t('system.secretsTab')}</TabsTrigger>
            <TabsTrigger value='invitations'>{t('system.invitationsTab')}</TabsTrigger>
            <TabsTrigger value='update'>{t('system.updateTab')}</TabsTrigger>
          </TabsList>

          <TabsContent value='runtime'>
            <RuntimeConfigPanel />
          </TabsContent>

          <TabsContent value='flags' className='space-y-4'>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (!flagKey.trim()) return
                createFlagMut.mutate({
                  key: flagKey.trim(),
                  description: flagDesc.trim(),
                  enabled: true,
                  rolloutPercent: 100,
                })
              }}
              className='flex flex-wrap gap-2'
            >
              <Input
                value={flagKey}
                onChange={(e) => setFlagKey(e.target.value)}
                placeholder='feature.new_preview'
                className='max-w-xs font-mono'
                required
              />
              <Input
                value={flagDesc}
                onChange={(e) => setFlagDesc(e.target.value)}
                placeholder={t('system.flags.descPlaceholder')}
                className='max-w-sm'
              />
              <Button type='submit' className='gap-1' disabled={createFlagMut.isPending}>
                <Plus className='size-4' />
                <span>{t('system.createFlag')}</span>
              </Button>
            </form>

            <div className='space-y-2'>
              {(flagsQ.data ?? []).map((f) => (
                <div
                  key={f.key}
                  className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card p-3 text-sm'
                >
                  <div>
                    <div className='flex items-center gap-2'>
                      <span className='font-mono font-medium'>{f.key}</span>
                      <Badge
                        variant={
                          f.killSwitch ? 'destructive' : f.enabled ? 'secondary' : 'outline'
                        }
                      >
                        {f.killSwitch
                          ? t('system.flags.killSwitchedBadge')
                          : f.enabled
                            ? `${f.rolloutPercent}%`
                            : t('system.flags.offBadge')}
                      </Badge>
                    </div>
                    <p className='text-xs text-muted-foreground'>{f.description || '—'}</p>
                  </div>
                  <div className='flex gap-1.5'>
                    <Button
                      size='sm'
                      variant='outline'
                      className='h-7 gap-1 text-xs'
                      onClick={() => openEditFlag(f)}
                    >
                      <Pencil className='size-3.5' />
                      <span>{t('common.edit')}</span>
                    </Button>
                    <Button
                      size='sm'
                      variant={f.killSwitch ? 'outline' : 'destructive'}
                      className='h-7 gap-1 text-xs'
                      onClick={async () => {
                        try {
                          await adminAPI.toggleFeatureFlagKillSwitch(
                            f.key,
                            !f.killSwitch,
                            'Console toggle',
                          )
                          void qc.invalidateQueries({ queryKey: ['feature-flags'] })
                        } catch (err) {
                          toast.error(parseAdminError(err).message)
                        }
                      }}
                    >
                      <AlertOctagon className='size-3.5' />
                      <span>{t('system.killSwitch')}</span>
                    </Button>
                    <Button
                      size='icon'
                      variant='ghost'
                      className='h-7 w-7 text-destructive'
                      onClick={async () => {
                        try {
                          await adminAPI.deleteFeatureFlag(f.key)
                          void qc.invalidateQueries({ queryKey: ['feature-flags'] })
                        } catch (err) {
                          toast.error(parseAdminError(err).message)
                        }
                      }}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </TabsContent>

          <TabsContent value='secrets'>
            <SecretsPanel />
          </TabsContent>

          <TabsContent value='invitations'>
            <Card>
              <CardContent className='space-y-4 pt-6'>
                <div className='flex max-w-md gap-2'>
                  <Input
                    value={inviteCode}
                    onChange={(e) => setInviteCode(e.target.value)}
                    placeholder='INV-XXXX'
                    className='font-mono'
                  />
                  <Button
                    onClick={async () => {
                      try {
                        const res = await adminAPI.inspectInvitation(inviteCode.trim())
                        setInviteInfo(res)
                      } catch (err) {
                        toast.error(parseAdminError(err).message)
                        setInviteInfo(null)
                      }
                    }}
                  >
                    {t('system.inspectCode')}
                  </Button>
                  <Button
                    variant='destructive'
                    onClick={async () => {
                      try {
                        await adminAPI.disableInvitation(inviteCode.trim())
                        toast.success(t('common.success'))
                      } catch (err) {
                        toast.error(parseAdminError(err).message)
                      }
                    }}
                  >
                    {t('system.disableCode')}
                  </Button>
                </div>
                {inviteInfo && (
                  <pre className='rounded-lg border bg-muted/40 p-3 font-mono text-xs'>
                    {JSON.stringify(inviteInfo, null, 2)}
                  </pre>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          <TabsContent value='update'>
            <SystemUpdatePanel />
          </TabsContent>
        </Tabs>

        <Dialog open={Boolean(editingFlag)} onOpenChange={(v) => !v && setEditingFlag(null)}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {t('system.flags.editTitle', { key: editingFlag?.key ?? '' })}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-4 py-2'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <Label>{t('system.flags.enabledLabel')}</Label>
                <Switch checked={editEnabled} onCheckedChange={setEditEnabled} />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('system.flags.rolloutLabel')}</Label>
                <Input
                  type='number'
                  min={0}
                  max={100}
                  value={editRollout}
                  onChange={(e) =>
                    setEditRollout(Math.min(100, Math.max(0, Number(e.target.value) || 0)))
                  }
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('system.flags.descPlaceholder')}</Label>
                <Input value={editDesc} onChange={(e) => setEditDesc(e.target.value)} />
              </div>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setEditingFlag(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={patchFlagMut.isPending || !editingFlag}
                onClick={() => {
                  if (!editingFlag) return
                  patchFlagMut.mutate({
                    key: editingFlag.key,
                    body: {
                      enabled: editEnabled,
                      rolloutPercent: editRollout,
                      description: editDesc.trim(),
                      reason: 'Console update',
                    },
                  })
                }}
              >
                {t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <InfraReconfigDialog open={infraOpen} onOpenChange={setInfraOpen} />
      </Main>
    </>
  )
}
