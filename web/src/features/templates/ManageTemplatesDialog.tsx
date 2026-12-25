import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { uploadAsset } from '@/lib/api/assets'
import { mapApiError } from '@/lib/api/errors'
import * as templatesAPI from '@/lib/api/templates'
import type { DocTemplate, LifecycleStatus } from '@kanri/contracts-sdk'
import { useFileDropPaste } from '@/lib/upload/fileDropPaste'
import { attachmentMarkdown } from '@/features/editor/attachmentMarkdown'
import { FileCode2, Loader2, Pencil, Plus, Trash2, Upload } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface ManageTemplatesDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
}

const VARIABLE_TOKENS = ['{{title}}', '{{date}}', '{{author}}', '{{space}}'] as const

export function ManageTemplatesDialog({
  open,
  onOpenChange,
  spaceId,
}: ManageTemplatesDialogProps) {
  const { t } = useTranslation('kanri')

  const [items, setItems] = useState<DocTemplate[]>([])
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [editing, setEditing] = useState<DocTemplate | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<DocTemplate | null>(null)

  const [name, setName] = useState('')
  const [category, setCategory] = useState('')
  const [description, setDescription] = useState('')
  const [defaultFilename, setDefaultFilename] = useState('')
  const [defaultTags, setDefaultTags] = useState('')
  const [defaultLifecycle, setDefaultLifecycle] = useState<'' | LifecycleStatus>('')
  const [content, setContent] = useState('')
  const [uploadingAsset, setUploadingAsset] = useState(false)

  const handleTemplateFiles = useCallback(
    async (files: File[]) => {
      for (const file of files) {
        const lower = file.name.toLowerCase()
        if (lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.txt') || file.type === 'text/markdown' || file.type === 'text/plain') {
          try {
            const text = await file.text()
            setContent(text)
            if (!name.trim()) {
              setName(file.name.replace(/\.(md|markdown|txt)$/i, ''))
            }
            if (!defaultFilename.trim()) {
              setDefaultFilename(file.name)
            }
            toast.success(t('upload.importedTextFile', { filename: file.name }))
          } catch {
            toast.error(t('upload.uploadFailed', { filename: file.name }))
          }
        } else if (file.type.startsWith('image/') && spaceId) {
          setUploadingAsset(true)
          try {
            const res = await uploadAsset({ spaceId }, file)
            const md = attachmentMarkdown(res.name, file.type, res.file)
            setContent((prev) => (prev ? `${prev}\n${md}\n` : `${md}\n`))
            toast.success(t('upload.uploadedFile', { filename: res.name }))
          } catch (err) {
            toast.error(mapApiError(err, t('upload.uploadFailed', { filename: file.name })).message)
          } finally {
            setUploadingAsset(false)
          }
        } else {
          toast.error(t('upload.unsupportedType', { filename: file.name }))
        }
      }
    },
    [spaceId, name, defaultFilename, t],
  )

  const {
    dragActive: contentDragActive,
    dropHandlers: contentDropHandlers,
    pasteHandler: contentPasteHandler,
  } = useFileDropPaste({
    disabled: saving || uploadingAsset,
    maxFiles: 3,
    onFiles: (files) => void handleTemplateFiles(files),
  })

  const resetForm = () => {
    setEditing(null)
    setName('')
    setCategory('')
    setDescription('')
    setDefaultFilename('')
    setDefaultTags('')
    setDefaultLifecycle('')
    setContent('# {{title}}\n\n- Date: {{date}}\n- Author: {{author}}\n\n')
  }

  const loadTemplates = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const list = await templatesAPI.listSpaceTemplates(spaceId, { scope: 'space' })
      setItems(list)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, t])

  useEffect(() => {
    if (open) {
      resetForm()
      void loadTemplates()
    }
  }, [open, loadTemplates])

  const startEdit = (tpl: DocTemplate) => {
    setEditing(tpl)
    setName(tpl.name)
    setCategory(tpl.category ?? '')
    setDescription(tpl.description ?? '')
    setDefaultFilename(tpl.defaultFilename ?? '')
    setDefaultTags((tpl.defaultTags ?? []).join(', '))
    setDefaultLifecycle((tpl.defaultLifecycleStatus as '' | LifecycleStatus) || '')
    setContent(tpl.content)
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    setSaving(true)
    const parsedTags = defaultTags
      .split(/[,，]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    try {
      if (editing) {
        const updated = await templatesAPI.updateSpaceTemplate(spaceId, editing.templateId, {
          name: name.trim(),
          category: category.trim(),
          description: description.trim(),
          defaultFilename: defaultFilename.trim(),
          defaultTags: parsedTags,
          defaultLifecycleStatus: defaultLifecycle,
          content,
        })
        setItems((prev) =>
          prev.map((it) => (it.templateId === updated.templateId ? updated : it)),
        )
        toast.success(t('templates.updatedToast'))
      } else {
        const created = await templatesAPI.createSpaceTemplate(spaceId, {
          name: name.trim(),
          category: category.trim() || undefined,
          description: description.trim() || undefined,
          defaultFilename: defaultFilename.trim() || undefined,
          defaultTags: parsedTags.length > 0 ? parsedTags : undefined,
          defaultLifecycleStatus: defaultLifecycle || undefined,
          content,
        })
        setItems((prev) => [created, ...prev])
        toast.success(t('templates.createdToast'))
      }
      resetForm()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const executeDelete = async () => {
    if (!deleteTarget) return
    const target = deleteTarget
    setDeleteTarget(null)
    try {
      await templatesAPI.deleteSpaceTemplate(spaceId, target.templateId)
      setItems((prev) => prev.filter((it) => it.templateId !== target.templateId))
      if (editing?.templateId === target.templateId) resetForm()
      toast.success(t('templates.deletedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          className="max-h-[88vh] overflow-y-auto sm:max-w-4xl"
          data-testid="manage-templates-dialog"
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <FileCode2 className="size-4 text-primary" />
              <span>{t('templates.manageTitle')}</span>
            </DialogTitle>
            <DialogDescription>{t('templates.manageDesc')}</DialogDescription>
          </DialogHeader>

          <div className="grid grid-cols-1 gap-5 md:grid-cols-5">
            {/* Existing space templates */}
            <div className="space-y-2 md:col-span-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-muted-foreground">
                  {t('templates.spaceTemplatesCount', { count: items.length })}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-7 gap-1 text-xs"
                  onClick={resetForm}
                >
                  <Plus className="size-3.5" />
                  <span>{t('templates.newTemplateBtn')}</span>
                </Button>
              </div>
              {loading ? (
                <div className="flex justify-center py-8">
                  <Loader2 className="size-4 animate-spin text-muted-foreground" />
                </div>
              ) : items.length === 0 ? (
                <p className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
                  {t('templates.emptySpaceTemplates')}
                </p>
              ) : (
                <div className="max-h-96 space-y-1.5 overflow-y-auto pr-1 custom-scrollbar">
                  {items.map((tpl) => (
                    <div
                      key={tpl.templateId}
                      className={`flex items-start justify-between gap-2 rounded-lg border p-2.5 text-xs ${
                        editing?.templateId === tpl.templateId
                          ? 'border-primary bg-primary/5'
                          : 'bg-card'
                      }`}
                    >
                      <div className="min-w-0 flex-1">
                        <p className="truncate font-semibold">{tpl.name}</p>
                        {tpl.category && (
                          <p className="text-[10px] text-primary/80">{tpl.category}</p>
                        )}
                        {tpl.description && (
                          <p className="line-clamp-1 text-[11px] text-muted-foreground">
                            {tpl.description}
                          </p>
                        )}
                      </div>
                      <div className="flex shrink-0 items-center gap-0.5">
                        <Button
                          type="button"
                          size="icon"
                          variant="ghost"
                          className="h-6 w-6"
                          onClick={() => startEdit(tpl)}
                          aria-label={t('common.edit')}
                        >
                          <Pencil className="size-3" />
                        </Button>
                        <Button
                          type="button"
                          size="icon"
                          variant="ghost"
                          className="h-6 w-6 text-destructive hover:text-destructive"
                          onClick={() => setDeleteTarget(tpl)}
                          aria-label={t('common.delete')}
                        >
                          <Trash2 className="size-3" />
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Editor form */}
            <form onSubmit={(e) => void handleSave(e)} className="space-y-3 md:col-span-3">
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="manage-tpl-name" className="text-xs">
                    {t('templates.nameLabel')}
                  </Label>
                  <Input
                    id="manage-tpl-name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={t('templates.namePlaceholder')}
                    required
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="manage-tpl-cat" className="text-xs">
                    {t('templates.categoryLabel')}
                  </Label>
                  <Input
                    id="manage-tpl-cat"
                    value={category}
                    onChange={(e) => setCategory(e.target.value)}
                    placeholder={t('templates.categoryPlaceholder')}
                    className="h-8 text-xs"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <Label htmlFor="manage-tpl-desc" className="text-xs">
                  {t('space.description')}
                </Label>
                <Input
                  id="manage-tpl-desc"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  className="h-8 text-xs"
                />
              </div>

              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                <div className="space-y-1">
                  <Label htmlFor="manage-tpl-file" className="text-xs">
                    {t('templates.defaultFilenameLabel')}
                  </Label>
                  <Input
                    id="manage-tpl-file"
                    value={defaultFilename}
                    onChange={(e) => setDefaultFilename(e.target.value)}
                    placeholder="{{date}}-{{title}}.md"
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="manage-tpl-tags" className="text-xs">
                    {t('templates.defaultTagsLabel')}
                  </Label>
                  <Input
                    id="manage-tpl-tags"
                    value={defaultTags}
                    onChange={(e) => setDefaultTags(e.target.value)}
                    placeholder="spec, meeting"
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="manage-tpl-lifecycle" className="text-xs">
                    {t('metadata.lifecycleLabel')}
                  </Label>
                  <select
                    id="manage-tpl-lifecycle"
                    value={defaultLifecycle}
                    onChange={(e) =>
                      setDefaultLifecycle(e.target.value as '' | LifecycleStatus)
                    }
                    className="h-8 w-full rounded-md border border-input bg-background px-2 text-xs"
                  >
                    <option value="">{t('metadata.lifecycle.draft')}</option>
                    <option value="draft">{t('metadata.lifecycle.draft')}</option>
                    <option value="in_review">{t('metadata.lifecycle.in_review')}</option>
                    <option value="published">{t('metadata.lifecycle.published')}</option>
                    <option value="archived">{t('metadata.lifecycle.archived')}</option>
                  </select>
                </div>
              </div>

              <div className="space-y-1">
                <div className="flex flex-wrap items-center justify-between gap-1">
                  <Label htmlFor="manage-tpl-content" className="text-xs">
                    {t('templates.contentLabel')}
                  </Label>
                  <div className="flex flex-wrap items-center gap-1">
                    {VARIABLE_TOKENS.map((tok) => (
                      <button
                        key={tok}
                        type="button"
                        onClick={() => setContent((c) => `${c}${tok}`)}
                        className="rounded border bg-muted/60 px-1.5 py-0.5 font-mono text-[10px] hover:bg-accent"
                      >
                        {tok}
                      </button>
                    ))}
                  </div>
                </div>
                <div
                  className={`relative rounded-md transition-colors ${
                    contentDragActive ? 'ring-2 ring-primary' : ''
                  }`}
                  {...contentDropHandlers}
                  onPaste={contentPasteHandler}
                >
                  <Textarea
                    id="manage-tpl-content"
                    value={content}
                    onChange={(e) => setContent(e.target.value)}
                    rows={8}
                    className="font-mono text-xs"
                  />
                  {contentDragActive && (
                    <div className="pointer-events-none absolute inset-0 flex items-center justify-center rounded-md border-2 border-dashed border-primary bg-primary/10 text-xs font-medium text-primary">
                      <Upload className="mr-1.5 size-3.5" />
                      {t('upload.dropTemplateFileHint')}
                    </div>
                  )}
                </div>
                <p className="text-[11px] text-muted-foreground">
                  {t('upload.dropTemplateFileHint')}
                </p>
              </div>

              <div className="flex justify-end gap-2">
                {editing && (
                  <Button type="button" size="sm" variant="outline" onClick={resetForm}>
                    {t('common.cancel')}
                  </Button>
                )}
                <Button type="submit" size="sm" disabled={saving || !name.trim()}>
                  {saving && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                  {editing ? t('common.save') : t('common.create')}
                </Button>
              </div>
            </form>
          </div>
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={deleteTarget !== null}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('templates.deleteConfirmTitle', { name: deleteTarget?.name ?? '' })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('templates.deleteConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeDelete()}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
