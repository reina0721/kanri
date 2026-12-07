import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Code2, History, Loader2, RotateCcw, Save, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

export function RuntimeConfigPanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [selectedNs, setSelectedNs] = useState('')
  const [viewMode, setViewMode] = useState<'form' | 'json'>('form')
  const [draftValues, setDraftValues] = useState<Record<string, unknown> | null>(null)
  const [draftJson, setDraftJson] = useState<string | null>(null)
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [rollingBackVersion, setRollingBackVersion] = useState<number | null>(null)

  const schemasQ = useQuery({
    queryKey: ['rc-schemas'],
    queryFn: () => adminAPI.listRuntimeConfigSchemas(),
  })

  const nsViewQ = useQuery({
    queryKey: ['rc-namespace', selectedNs],
    queryFn: () => adminAPI.getRuntimeConfigNamespace(selectedNs),
    enabled: Boolean(selectedNs),
  })

  const revisionsQ = useQuery({
    queryKey: ['rc-revisions', selectedNs],
    queryFn: () => adminAPI.listRuntimeConfigRevisions(selectedNs, 1, 20),
    enabled: Boolean(selectedNs),
  })

  const schemas = schemasQ.data ?? []
  const activeSchema =
    nsViewQ.data?.schema ?? schemas.find((s) => s.namespace === selectedNs) ?? null

  const effectiveValues = draftValues ?? nsViewQ.data?.values ?? {}
  const effectiveJson = draftJson ?? JSON.stringify(effectiveValues, null, 2)

  const selectNamespace = (namespace: string) => {
    setSelectedNs(namespace)
    setDraftValues(null)
    setDraftJson(null)
    setChangeNote('')
  }

  const updateFieldValue = (key: string, value: unknown) => {
    const next = { ...effectiveValues, [key]: value }
    setDraftValues(next)
    setDraftJson(JSON.stringify(next, null, 2))
  }

  const handleSave = async () => {
    if (!selectedNs) return
    setSaving(true)
    try {
      const payload =
        viewMode === 'json'
          ? (JSON.parse(effectiveJson) as Record<string, unknown>)
          : effectiveValues
      const saved = await adminAPI.putRuntimeConfigNamespace(
        selectedNs,
        payload,
        changeNote.trim() || t('system.runtime.defaultChangeNote'),
      )
      qc.setQueryData(['rc-namespace', selectedNs], saved)
      setDraftValues(null)
      setDraftJson(null)
      setChangeNote('')
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['rc-namespace', selectedNs] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', selectedNs] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSaving(false)
    }
  }

  const handleRollback = async (targetVersion: number) => {
    if (!selectedNs) return
    setRollingBackVersion(targetVersion)
    try {
      const restored = await adminAPI.rollbackRuntimeConfigNamespace(
        selectedNs,
        targetVersion,
        t('system.runtime.rollbackNote', { version: targetVersion }),
      )
      qc.setQueryData(['rc-namespace', selectedNs], restored)
      setDraftValues(null)
      setDraftJson(null)
      toast.success(t('system.runtime.rollbackDone', { version: targetVersion }))
      void qc.invalidateQueries({ queryKey: ['rc-namespace', selectedNs] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', selectedNs] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRollingBackVersion(null)
    }
  }

  const renderFieldControl = (field: adminAPI.RuntimeConfigFieldSchema) => {
    const val = effectiveValues[field.key]
    const fieldType = field.type.toLowerCase()

    if (fieldType === 'bool' || fieldType === 'boolean') {
      return (
        <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
          <div className='space-y-0.5'>
            <p className='text-sm font-medium'>{field.key}</p>
            <p className='text-xs text-muted-foreground'>
              {field.hotReload ? t('system.runtime.hotReloadYes') : t('system.runtime.hotReloadNo')}
            </p>
          </div>
          <Switch
            checked={Boolean(val)}
            onCheckedChange={(checked) => updateFieldValue(field.key, checked)}
          />
        </div>
      )
    }

    if (field.enum && field.enum.length > 0) {
      return (
        <div className='space-y-1.5'>
          <Label className='flex items-center gap-2 text-xs'>
            <span className='font-mono'>{field.key}</span>
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
          </Label>
          <select
            value={String(val ?? '')}
            onChange={(e) => updateFieldValue(field.key, e.target.value)}
            className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
          >
            {field.enum.map((opt) => (
              <option key={opt} value={opt}>
                {opt || t('system.runtime.emptyOption')}
              </option>
            ))}
          </select>
        </div>
      )
    }

    if (fieldType === 'int' || fieldType === 'int64' || fieldType === 'number' || fieldType === 'float') {
      return (
        <div className='space-y-1.5'>
          <Label className='flex items-center gap-2 text-xs'>
            <span className='font-mono'>{field.key}</span>
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
          </Label>
          <Input
            type='number'
            min={field.min}
            max={field.max}
            value={val === undefined || val === null ? '' : String(val)}
            onChange={(e) => {
              const raw = e.target.value
              updateFieldValue(field.key, raw === '' ? 0 : Number(raw))
            }}
            className='font-mono text-sm'
          />
        </div>
      )
    }

    return (
      <div className='space-y-1.5'>
        <Label className='flex items-center gap-2 text-xs'>
          <span className='font-mono'>{field.key}</span>
          {field.hotReload && (
            <Badge variant='outline' className='text-[10px]'>
              {t('system.runtime.hotReloadBadge')}
            </Badge>
          )}
        </Label>
        <Input
          type={field.sensitive ? 'password' : 'text'}
          value={typeof val === 'string' ? val : val == null ? '' : JSON.stringify(val)}
          onChange={(e) => updateFieldValue(field.key, e.target.value)}
          className='font-mono text-sm'
        />
      </div>
    )
  }

  return (
    <div className='grid gap-4 lg:grid-cols-12'>
      <Card className='lg:col-span-4'>
        <CardHeader>
          <CardTitle className='text-base'>{t('system.runtime.namespacesTitle')}</CardTitle>
          <CardDescription className='text-xs'>
            {t('system.runtime.namespacesDesc')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-1'>
          {schemas.map((sc) => (
            <button
              key={sc.namespace}
              type='button'
              onClick={() => selectNamespace(sc.namespace)}
              className={`flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-sm ${
                selectedNs === sc.namespace
                  ? 'bg-primary/10 font-medium text-primary'
                  : 'hover:bg-muted'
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

      <div className='space-y-4 lg:col-span-8'>
        <Card>
          <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2'>
            <div>
              <CardTitle className='font-mono text-base'>
                {selectedNs || t('system.runtime.selectNamespace')}
              </CardTitle>
              {nsViewQ.data && (
                <CardDescription className='text-xs'>
                  {t('system.runtime.currentVersion', {
                    version: nsViewQ.data.version,
                  })}
                </CardDescription>
              )}
            </div>
            {selectedNs && (
              <div className='flex gap-1.5'>
                <Button
                  type='button'
                  size='sm'
                  variant={viewMode === 'form' ? 'default' : 'outline'}
                  onClick={() => {
                    try {
                      const parsed = JSON.parse(effectiveJson) as Record<string, unknown>
                      setDraftValues(parsed)
                    } catch {
                      // Keep existing form values if raw JSON is temporarily malformed.
                    }
                    setViewMode('form')
                  }}
                >
                  <SlidersHorizontal className='mr-1.5 size-3.5' />
                  {t('system.runtime.formView')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={viewMode === 'json' ? 'default' : 'outline'}
                  onClick={() => {
                    setDraftJson(JSON.stringify(effectiveValues, null, 2))
                    setViewMode('json')
                  }}
                >
                  <Code2 className='mr-1.5 size-3.5' />
                  {t('system.runtime.jsonView')}
                </Button>
              </div>
            )}
          </CardHeader>

          <CardContent className='space-y-4'>
            {!selectedNs ? (
              <p className='py-6 text-center text-xs text-muted-foreground'>
                {t('system.runtime.selectNamespaceHint')}
              </p>
            ) : nsViewQ.isLoading ? (
              <div className='flex justify-center py-8'>
                <Loader2 className='size-5 animate-spin text-muted-foreground' />
              </div>
            ) : (
              <>
                {viewMode === 'form' && activeSchema ? (
                  <div className='space-y-3'>
                    {activeSchema.fields.map((field) => (
                      <div key={field.key}>{renderFieldControl(field)}</div>
                    ))}
                  </div>
                ) : (
                  <Textarea
                    value={effectiveJson}
                    onChange={(e) => setDraftJson(e.target.value)}
                    rows={12}
                    className='font-mono text-xs'
                  />
                )}

                <div className='flex flex-wrap gap-2 pt-2'>
                  <Input
                    value={changeNote}
                    onChange={(e) => setChangeNote(e.target.value)}
                    placeholder={t('system.changeNote')}
                    className='flex-1'
                  />
                  <Button onClick={() => void handleSave()} disabled={saving}>
                    {saving ? (
                      <Loader2 className='mr-1.5 size-4 animate-spin' />
                    ) : (
                      <Save className='mr-1.5 size-4' />
                    )}
                    {t('system.saveNamespace')}
                  </Button>
                </div>
              </>
            )}
          </CardContent>
        </Card>

        {selectedNs && (
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <History className='size-4 text-primary' />
                <span>{t('system.runtime.revisionsTitle')}</span>
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-2'>
              {(revisionsQ.data?.items ?? []).length === 0 ? (
                <p className='py-4 text-center text-xs text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                (revisionsQ.data?.items ?? []).map((rev) => {
                  const isCurrent = nsViewQ.data?.version === rev.version
                  return (
                    <div
                      key={rev.version}
                      className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
                    >
                      <div className='space-y-0.5'>
                        <div className='flex items-center gap-2'>
                          <Badge variant={isCurrent ? 'default' : 'secondary'} className='font-mono'>
                            v{rev.version}
                          </Badge>
                          <span className='font-medium'>{rev.changeNote || rev.action}</span>
                          {rev.restoredFrom && (
                            <Badge variant='outline'>
                              {t('system.runtime.restoredFromBadge', { version: rev.restoredFrom })}
                            </Badge>
                          )}
                        </div>
                        <p className='text-muted-foreground'>
                          {new Date(rev.createdAt).toLocaleString()}
                        </p>
                      </div>
                      {!isCurrent && (
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          disabled={rollingBackVersion === rev.version}
                          onClick={() => void handleRollback(rev.version)}
                        >
                          {rollingBackVersion === rev.version ? (
                            <Loader2 className='size-3.5 animate-spin' />
                          ) : (
                            <RotateCcw className='size-3.5' />
                          )}
                          <span>{t('system.runtime.rollbackBtn')}</span>
                        </Button>
                      )}
                    </div>
                  )
                })
              )}
            </CardContent>
          </Card>
        )}
      </div>
    </div>
  )
}
