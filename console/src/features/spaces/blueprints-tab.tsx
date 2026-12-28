import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileText, Folder, Layers, Pencil, Plus, ShieldCheck, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { PropertyFieldsEditor } from './property-fields-editor'
import {
  fromDraftPropertyFields,
  toDraftPropertyFields,
  type DraftPropertyField,
} from './property-fields-utils'

interface DraftSeedDoc {
  path: string
  title: string
  content: string
}

export function BlueprintsTab() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.SpaceBlueprint | null>(null)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [retentionDays, setRetentionDays] = useState('30')
  const [quotaGB, setQuotaGB] = useState('')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [watermarkOnDownload, setWatermarkOnDownload] = useState(false)
  const [watermarkTemplate, setWatermarkTemplate] = useState('')
  const [foldersText, setFoldersText] = useState('')
  const [seedDocs, setSeedDocs] = useState<DraftSeedDoc[]>([])
  const [propertyFields, setPropertyFields] = useState<DraftPropertyField[]>([])
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.SpaceBlueprint | null>(null)

  const blueprintsQ = useQuery({
    queryKey: ['admin-space-blueprints'],
    queryFn: () => adminAPI.listSpaceBlueprints(),
  })

  const openCreate = () => {
    setEditing(null)
    setName('')
    setDescription('')
    setRetentionDays('30')
    setQuotaGB('')
    setWatermarkEnabled(false)
    setWatermarkOnDownload(false)
    setWatermarkTemplate('')
    setFoldersText('docs\nmeetings\nrunbooks')
    setSeedDocs([])
    setPropertyFields([])
    setModalOpen(true)
  }

  const openEdit = (bp: adminAPI.SpaceBlueprint) => {
    setEditing(bp)
    setName(bp.name)
    setDescription(bp.description || '')
    setRetentionDays(String(bp.defaultTrashRetentionDays || 30))
    setQuotaGB(
      bp.defaultQuotaBytes > 0
        ? String(Number((bp.defaultQuotaBytes / (1024 * 1024 * 1024)).toFixed(2)))
        : '',
    )
    setWatermarkEnabled(bp.defaultWatermarkEnabled)
    setWatermarkOnDownload(bp.defaultWatermarkOnDownload)
    setWatermarkTemplate(bp.defaultWatermarkTemplate || '')
    setFoldersText((bp.folders ?? []).join('\n'))
    setSeedDocs(
      (bp.seedDocs ?? []).map((sd) => ({
        path: sd.path,
        title: sd.title || '',
        content: sd.content,
      })),
    )
    setPropertyFields(toDraftPropertyFields(bp.propertyFields))
    setModalOpen(true)
  }

  const saveMut = useMutation({
    mutationFn: () => {
      const folders = foldersText
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
      const cleanedDocs: adminAPI.BlueprintSeedDoc[] = seedDocs
        .filter((d) => d.path.trim())
        .map((d) => ({
          path: d.path.trim(),
          title: d.title.trim() || undefined,
          content: d.content,
        }))
      const payload: adminAPI.SpaceBlueprintInput = {
        name: name.trim(),
        description: description.trim() || undefined,
        defaultTrashRetentionDays: Number(retentionDays) || 30,
        defaultQuotaBytes: quotaGB.trim()
          ? Math.max(0, Math.round(Number(quotaGB) * 1024 * 1024 * 1024))
          : 0,
        defaultWatermarkEnabled: watermarkEnabled,
        defaultWatermarkOnDownload: watermarkOnDownload,
        defaultWatermarkTemplate: watermarkEnabled ? watermarkTemplate.trim() || undefined : undefined,
        folders,
        seedDocs: cleanedDocs,
        propertyFields: fromDraftPropertyFields(propertyFields),
      }
      if (editing) {
        return adminAPI.updateSpaceBlueprint(editing.blueprintId, payload)
      }
      return adminAPI.createSpaceBlueprint(payload)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setModalOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-space-blueprints'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (blueprintId: string) => adminAPI.deleteSpaceBlueprint(blueprintId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-space-blueprints'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const blueprints = blueprintsQ.data ?? []

  return (
    <div className='space-y-4' data-testid='spaces-blueprints-tab'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <p className='text-xs text-muted-foreground'>{t('spaces.blueprints.desc')}</p>
        <Button size='sm' onClick={openCreate} className='gap-1.5' data-testid='blueprint-create-btn'>
          <Plus className='size-4' />
          <span>{t('spaces.blueprints.createBtn')}</span>
        </Button>
      </div>

      <div className='rounded-lg border bg-card'>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('spaces.blueprints.colName')}</TableHead>
              <TableHead>{t('spaces.blueprints.colStructure')}</TableHead>
              <TableHead>{t('spaces.policiesCol')}</TableHead>
              <TableHead className='text-right'>{t('common.actions')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {blueprints.length === 0 ? (
              <TableRow>
                <TableCell colSpan={4} className='py-8 text-center text-xs text-muted-foreground'>
                  {blueprintsQ.isLoading ? t('common.loading') : t('common.empty')}
                </TableCell>
              </TableRow>
            ) : (
              blueprints.map((bp) => (
                <TableRow key={bp.blueprintId} data-testid={`blueprint-row-${bp.blueprintId}`}>
                  <TableCell className='text-xs'>
                    <div className='font-medium'>{bp.name}</div>
                    {bp.description && (
                      <p className='max-w-xs truncate text-[11px] text-muted-foreground'>
                        {bp.description}
                      </p>
                    )}
                  </TableCell>
                  <TableCell className='text-xs'>
                    <div className='flex flex-wrap items-center gap-2 text-muted-foreground'>
                      <span className='inline-flex items-center gap-1'>
                        <Folder className='size-3.5' />
                        {t('spaces.blueprints.foldersCount', { count: bp.folders?.length ?? 0 })}
                      </span>
                      <span className='inline-flex items-center gap-1'>
                        <FileText className='size-3.5' />
                        {t('spaces.blueprints.seedDocsCount', { count: bp.seedDocs?.length ?? 0 })}
                      </span>
                      <span className='inline-flex items-center gap-1'>
                        <Layers className='size-3.5' />
                        {t('spaces.blueprints.fieldsCount', {
                          count: bp.propertyFields?.length ?? 0,
                        })}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className='flex flex-wrap gap-1'>
                      <Badge variant='outline' className='text-[10px]'>
                        {bp.defaultTrashRetentionDays}d
                      </Badge>
                      {bp.defaultWatermarkEnabled && (
                        <Badge variant='secondary' className='gap-1 text-[10px]'>
                          <ShieldCheck className='size-3' />
                          {t('spaces.watermarkOn')}
                        </Badge>
                      )}
                      {bp.defaultWatermarkOnDownload && (
                        <Badge variant='outline' className='text-[10px]'>
                          {t('spaces.watermarkOnDownloadBadge')}
                        </Badge>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className='text-right'>
                    <div className='flex justify-end gap-1'>
                      <Button
                        size='sm'
                        variant='outline'
                        className='h-7 gap-1 text-xs'
                        onClick={() => openEdit(bp)}
                        data-testid={`blueprint-edit-${bp.blueprintId}`}
                      >
                        <Pencil className='size-3' />
                        <span>{t('common.edit')}</span>
                      </Button>
                      <Button
                        size='icon'
                        variant='ghost'
                        className='h-7 w-7 text-destructive'
                        aria-label={t('common.delete')}
                        title={t('common.delete')}
                        onClick={() => setDeleteTarget(bp)}
                        data-testid={`blueprint-delete-${bp.blueprintId}`}
                      >
                        <Trash2 className='size-3.5' />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent
          className='max-h-[88vh] overflow-y-auto sm:max-w-2xl'
          data-testid='blueprint-dialog'
        >
          <DialogHeader>
            <DialogTitle>
              {editing ? t('spaces.blueprints.editTitle') : t('spaces.blueprints.createTitle')}
            </DialogTitle>
            <DialogDescription>{t('spaces.blueprints.desc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveMut.mutate()
            }}
            className='space-y-4'
          >
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.blueprints.colName')}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  placeholder='Engineering Handbook'
                  data-testid='blueprint-form-name'
                />
              </div>
              <div className='grid grid-cols-2 gap-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('spaces.retention')}</Label>
                  <Input
                    type='number'
                    min='1'
                    max='3650'
                    value={retentionDays}
                    onChange={(e) => setRetentionDays(e.target.value)}
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('spaces.quotaGB')}</Label>
                  <Input
                    type='number'
                    min='0'
                    step='0.5'
                    value={quotaGB}
                    onChange={(e) => setQuotaGB(e.target.value)}
                  />
                </div>
              </div>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('spaces.description')}</Label>
              <Textarea
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                rows={2}
              />
            </div>

            <div className='space-y-2.5 rounded-lg border p-3'>
              <div className='flex items-center justify-between'>
                <Label className='text-xs'>{t('spaces.watermark')}</Label>
                <Switch checked={watermarkEnabled} onCheckedChange={setWatermarkEnabled} />
              </div>
              <div className='flex items-center justify-between'>
                <Label className='text-xs'>{t('spaces.watermarkOnDownload')}</Label>
                <Switch checked={watermarkOnDownload} onCheckedChange={setWatermarkOnDownload} />
              </div>
              {watermarkEnabled && (
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('spaces.watermarkTemplate')}</Label>
                  <Input
                    value={watermarkTemplate}
                    onChange={(e) => setWatermarkTemplate(e.target.value)}
                    placeholder='{userName} | {spaceName}'
                    className='font-mono text-xs'
                  />
                </div>
              )}
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('spaces.blueprints.foldersLabel')}</Label>
              <Textarea
                value={foldersText}
                onChange={(e) => setFoldersText(e.target.value)}
                rows={3}
                placeholder={'docs\nrunbooks\nmeetings/weekly'}
                className='font-mono text-xs'
                data-testid='blueprint-form-folders'
              />
              <p className='text-[11px] text-muted-foreground'>
                {t('spaces.blueprints.foldersHint')}
              </p>
            </div>

            {/* Seed Documents */}
            <div className='space-y-2'>
              <div className='flex items-center justify-between'>
                <Label className='text-xs font-semibold'>
                  {t('spaces.blueprints.seedDocsLabel')}
                </Label>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  className='h-7 gap-1 text-xs'
                  onClick={() =>
                    setSeedDocs((prev) => [
                      ...prev,
                      { path: 'README.md', title: 'Welcome', content: '# Welcome\n' },
                    ])
                  }
                  data-testid='blueprint-add-seed-doc-btn'
                >
                  <Plus className='size-3.5' />
                  <span>{t('spaces.blueprints.addSeedDocBtn')}</span>
                </Button>
              </div>
              {seedDocs.map((doc, idx) => (
                <div key={idx} className='space-y-2 rounded-lg border bg-muted/20 p-2.5'>
                  <div className='grid gap-2 sm:grid-cols-[1fr_1fr_auto]'>
                    <Input
                      value={doc.path}
                      onChange={(e) =>
                        setSeedDocs((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, path: e.target.value } : item)),
                        )
                      }
                      placeholder='docs/onboarding.md'
                      className='h-8 font-mono text-xs'
                    />
                    <Input
                      value={doc.title}
                      onChange={(e) =>
                        setSeedDocs((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, title: e.target.value } : item)),
                        )
                      }
                      placeholder={t('spaces.blueprints.seedDocTitlePlaceholder')}
                      className='h-8 text-xs'
                    />
                    <Button
                      type='button'
                      size='icon'
                      variant='ghost'
                      className='h-8 w-8 text-destructive'
                      aria-label={t('common.delete')}
                      title={t('common.delete')}
                      onClick={() => setSeedDocs((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </div>
                  <Textarea
                    value={doc.content}
                    onChange={(e) =>
                      setSeedDocs((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, content: e.target.value } : item,
                        ),
                      )
                    }
                    onDragOver={(e) => {
                      if (e.dataTransfer.types.includes('Files')) {
                        e.preventDefault()
                        e.dataTransfer.dropEffect = 'copy'
                      }
                    }}
                    onDrop={(e) => {
                      const f = e.dataTransfer.files?.[0]
                      if (!f) return
                      const lower = f.name.toLowerCase()
                      if (
                        !lower.endsWith('.md') &&
                        !lower.endsWith('.markdown') &&
                        !lower.endsWith('.txt') &&
                        f.type !== 'text/markdown' &&
                        f.type !== 'text/plain'
                      ) {
                        return
                      }
                      e.preventDefault()
                      void f.text().then((text) => {
                        setSeedDocs((prev) =>
                          prev.map((item, i) =>
                            i === idx
                              ? {
                                  ...item,
                                  path: item.path || f.name,
                                  title: item.title || f.name.replace(/\.(md|markdown|txt)$/i, ''),
                                  content: text,
                                }
                              : item,
                          ),
                        )
                      })
                    }}
                    rows={2}
                    className='font-mono text-xs'
                  />
                </div>
              ))}
            </div>

            <PropertyFieldsEditor
              fields={propertyFields}
              onChange={setPropertyFields}
              testIdPrefix='blueprint-prop'
            />

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setModalOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={saveMut.isPending} data-testid='blueprint-form-submit'>
                {saveMut.isPending ? t('common.saving') : t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
        destructive
        title={t('common.delete')}
        desc={t('spaces.blueprints.deleteConfirm', { name: deleteTarget?.name || '' })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deleteMut.isPending}
        handleConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget.blueprintId)}
      />
    </div>
  )
}
