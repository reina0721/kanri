import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertOctagon, Database, HardDrive, Plus, Server, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function SystemOpsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  // Runtime config
  const [selectedNs, setSelectedNs] = useState('')
  const [jsonEditor, setJsonEditor] = useState('')
  const [changeNote, setChangeNote] = useState('')

  // Feature flags
  const [flagKey, setFlagKey] = useState('')
  const [flagDesc, setFlagDesc] = useState('')

  // Invitations
  const [inviteCode, setInviteCode] = useState('')
  const [inviteInfo, setInviteInfo] = useState<Record<string, unknown> | null>(null)

  const schemasQ = useQuery({
    queryKey: ['rc-schemas'],
    queryFn: () => adminAPI.listRuntimeConfigSchemas(),
  })

  const flagsQ = useQuery({
    queryKey: ['feature-flags'],
    queryFn: () => adminAPI.listFeatureFlags(),
  })

  const updateStatusQ = useQuery({
    queryKey: ['system-update-status'],
    queryFn: () => adminAPI.getSystemUpdateStatus(),
  })

  const runtimeInfraQ = useQuery({
    queryKey: ['setup-runtime-status'],
    queryFn: () => adminAPI.getSetupStatus(),
  })

  const handleSelectNamespace = async (ns: string) => {
    setSelectedNs(ns)
    try {
      const view = await adminAPI.getRuntimeConfigNamespace(ns)
      setJsonEditor(JSON.stringify(view.values, null, 2))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleSaveNamespace = async () => {
    if (!selectedNs) return
    try {
      const parsed = JSON.parse(jsonEditor) as Record<string, unknown>
      await adminAPI.putRuntimeConfigNamespace(selectedNs, parsed, changeNote || 'Console update')
      toast.success(t('common.success'))
      setChangeNote('')
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const createFlagMut = useMutation({
    mutationFn: adminAPI.createFeatureFlag,
    onSuccess: () => {
      toast.success(t('common.success'))
      setFlagKey('')
      setFlagDesc('')
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
  })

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
            <CardHeader className='pb-3'>
              <CardTitle className='text-base'>{t('setup.infraOverviewTitle')}</CardTitle>
            </CardHeader>
            <CardContent className='grid gap-4 sm:grid-cols-3 text-sm'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <span className='flex items-center gap-2 text-muted-foreground'>
                  <Database className='size-4' />
                  {t('setup.stepDb')}
                </span>
                <Badge variant='secondary'>
                  {runtimeInfraQ.data.dbMode === 'embedded'
                    ? t('setup.dbEmbeddedTitle')
                    : 'MongoDB'}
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
            </CardContent>
          </Card>
        )}

        <Tabs defaultValue='runtime' className='space-y-4'>
          <TabsList>
            <TabsTrigger value='runtime'>{t('system.runtimeTab')}</TabsTrigger>
            <TabsTrigger value='flags'>{t('system.flagsTab')}</TabsTrigger>
            <TabsTrigger value='invitations'>{t('system.invitationsTab')}</TabsTrigger>
            <TabsTrigger value='update'>{t('system.updateTab')}</TabsTrigger>
          </TabsList>

          <TabsContent value='runtime' className='grid gap-4 lg:grid-cols-12'>
            <Card className='lg:col-span-4'>
              <CardHeader>
                <CardTitle className='text-base'>Namespaces</CardTitle>
              </CardHeader>
              <CardContent className='space-y-1'>
                {(schemasQ.data ?? []).map((sc) => (
                  <button
                    key={sc.namespace}
                    type='button'
                    onClick={() => void handleSelectNamespace(sc.namespace)}
                    className={`flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-sm ${
                      selectedNs === sc.namespace ? 'bg-primary/10 font-medium text-primary' : 'hover:bg-muted'
                    }`}
                  >
                    <span className='font-mono'>{sc.namespace}</span>
                    <Badge variant='outline' className='text-[10px]'>
                      {sc.fields.length}
                    </Badge>
                  </button>
                ))}
              </CardContent>
            </Card>
            <Card className='lg:col-span-8'>
              <CardHeader>
                <CardTitle className='font-mono text-base'>
                  {selectedNs || 'Select a namespace'}
                </CardTitle>
              </CardHeader>
              <CardContent className='space-y-3'>
                {selectedNs && (
                  <>
                    <Textarea
                      value={jsonEditor}
                      onChange={(e) => setJsonEditor(e.target.value)}
                      rows={12}
                      className='font-mono text-xs'
                    />
                    <div className='flex gap-2'>
                      <Input
                        value={changeNote}
                        onChange={(e) => setChangeNote(e.target.value)}
                        placeholder={t('system.changeNote')}
                      />
                      <Button onClick={() => void handleSaveNamespace()}>
                        {t('system.saveNamespace')}
                      </Button>
                    </div>
                  </>
                )}
              </CardContent>
            </Card>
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
                placeholder='Description'
                className='max-w-sm'
              />
              <Button type='submit' className='gap-1'>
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
                      <Badge variant={f.killSwitch ? 'destructive' : f.enabled ? 'secondary' : 'outline'}>
                        {f.killSwitch ? 'KILL-SWITCHED' : f.enabled ? `${f.rolloutPercent}%` : 'OFF'}
                      </Badge>
                    </div>
                    <p className='text-xs text-muted-foreground'>{f.description || '—'}</p>
                  </div>
                  <div className='flex gap-1.5'>
                    <Button
                      size='sm'
                      variant={f.killSwitch ? 'outline' : 'destructive'}
                      className='h-7 gap-1 text-xs'
                      onClick={async () => {
                        await adminAPI.toggleFeatureFlagKillSwitch(
                          f.key,
                          !f.killSwitch,
                          'Console toggle',
                        )
                        void qc.invalidateQueries({ queryKey: ['feature-flags'] })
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
                        await adminAPI.deleteFeatureFlag(f.key)
                        void qc.invalidateQueries({ queryKey: ['feature-flags'] })
                      }}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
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
            <Card>
              <CardHeader>
                <CardTitle className='text-base'>{t('system.updateTab')}</CardTitle>
              </CardHeader>
              <CardContent className='space-y-2 text-sm'>
                {updateStatusQ.data ? (
                  <div className='grid gap-3 sm:grid-cols-2'>
                    <div className='rounded-lg border p-3'>
                      <Label className='text-xs text-muted-foreground'>Mode</Label>
                      <p className='font-mono font-medium'>{updateStatusQ.data.mode}</p>
                    </div>
                    <div className='rounded-lg border p-3'>
                      <Label className='text-xs text-muted-foreground'>Active Version</Label>
                      <p className='font-mono font-medium'>{updateStatusQ.data.activeVersion}</p>
                    </div>
                    <div className='rounded-lg border p-3'>
                      <Label className='text-xs text-muted-foreground'>Phase</Label>
                      <p className='font-mono font-medium'>{updateStatusQ.data.phase}</p>
                    </div>
                    <div className='rounded-lg border p-3'>
                      <Label className='text-xs text-muted-foreground'>Runtime</Label>
                      <p className='font-mono text-xs'>
                        {updateStatusQ.data.stamp
                          ? `${updateStatusQ.data.stamp.os}/${updateStatusQ.data.stamp.arch} (${updateStatusQ.data.stamp.goVersion})`
                          : '—'}
                      </p>
                    </div>
                  </div>
                ) : (
                  <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
