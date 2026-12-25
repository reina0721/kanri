import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as templatesAPI from '@/lib/api/templates'
import type { DocTemplate, SpaceNode } from '@kanri/contracts-sdk'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useSessionStore } from '@/stores/session'
import { useTreeStore } from '@/stores/tree'
import { FileCode2, Globe, Loader2, Settings2, Sparkles } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

interface NewFromTemplateModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  spaceName: string
  parentId?: string
  canManageTemplates?: boolean
  onOpenManage?: () => void
  onCreated?: (node: SpaceNode) => void
}

export function NewFromTemplateModal({
  open,
  onOpenChange,
  spaceId,
  spaceName,
  parentId,
  canManageTemplates = false,
  onOpenManage,
  onCreated,
}: NewFromTemplateModalProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const profile = useSessionStore((s) => s.profile)
  const upsertNode = useTreeStore((s) => s.upsertNode)

  const [templates, setTemplates] = useState<DocTemplate[]>([])
  const [loading, setLoading] = useState(false)
  const [filter, setFilter] = useState('')
  const [selectedId, setSelectedId] = useState<string>('')
  const [title, setTitle] = useState('')
  const [filename, setFilename] = useState('')
  const [creating, setCreating] = useState(false)

  useEffect(() => {
    if (!open || !spaceId) return
    const ctrl = new AbortController()
    setLoading(true)
    setTitle('')
    setFilename('')
    setFilter('')
    templatesAPI
      .listSpaceTemplates(spaceId, { signal: ctrl.signal })
      .then((items) => {
        if (ctrl.signal.aborted) return
        setTemplates(items)
        setSelectedId((prev) =>
          items.some((it) => it.templateId === prev)
            ? prev
            : (items[0]?.templateId ?? ''),
        )
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) {
          setTemplates([])
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, spaceId, t])

  const filteredTemplates = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return templates
    return templates.filter(
      (tpl) =>
        tpl.name.toLowerCase().includes(q) ||
        (tpl.category || '').toLowerCase().includes(q) ||
        (tpl.description || '').toLowerCase().includes(q),
    )
  }, [templates, filter])

  const selectedTemplate = useMemo(
    () => templates.find((tpl) => tpl.templateId === selectedId) ?? null,
    [templates, selectedId],
  )

  const previewVars = useMemo(() => {
    const today = new Date().toISOString().slice(0, 10)
    const author = profile?.nickname || profile?.username || profile?.email || ''
    return {
      title: title.trim() || selectedTemplate?.name || t('templates.untitledPreview'),
      date: today,
      datetime: new Date().toISOString(),
      author,
      space: spaceName,
    }
  }, [title, selectedTemplate, profile, spaceName, t])

  const resolvedFilename = useMemo(() => {
    const raw = filename.trim()
    if (raw) return raw.includes('.') ? raw : `${raw}.md`
    if (selectedTemplate?.defaultFilename) {
      const rendered = templatesAPI.renderTemplatePreview(
        selectedTemplate.defaultFilename,
        previewVars,
      )
      return rendered.includes('.') ? rendered : `${rendered}.md`
    }
    const base = previewVars.title
    return base.includes('.') ? base : `${base}.md`
  }, [filename, selectedTemplate, previewVars])

  const filenameErr = resolvedFilename ? validateWindowsFilename(resolvedFilename) : null

  const renderedPreview = useMemo(() => {
    if (!selectedTemplate) return ''
    return templatesAPI.renderTemplatePreview(selectedTemplate.content, previewVars)
  }, [selectedTemplate, previewVars])

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!selectedTemplate) return
    if (filenameErr) {
      toast.error(t(`tree.filenameError.${filenameErr}`))
      return
    }
    setCreating(true)
    try {
      const created = await templatesAPI.createNodeFromTemplate(spaceId, {
        templateId: selectedTemplate.templateId,
        parentId: parentId || undefined,
        title: title.trim() || selectedTemplate.name,
        filename: filename.trim() || undefined,
      })
      upsertNode(created)
      onCreated?.(created)
      toast.success(t('templates.createdFromTemplateToast', { name: created.name }))
      onOpenChange(false)
      navigate(`/s/${spaceId}/node/${created.nodeId}?mode=edit`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[88vh] overflow-y-auto sm:max-w-3xl"
        data-testid="new-from-template-modal"
      >
        <DialogHeader>
          <div className="flex flex-wrap items-center justify-between gap-2 pr-6">
            <div>
              <DialogTitle className="flex items-center gap-2">
                <Sparkles className="size-4 text-primary" />
                <span>{t('templates.newFromTemplateTitle')}</span>
              </DialogTitle>
              <DialogDescription>{t('templates.newFromTemplateDesc')}</DialogDescription>
            </div>
            {canManageTemplates && onOpenManage && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-8 gap-1.5 text-xs"
                onClick={() => {
                  onOpenChange(false)
                  onOpenManage()
                }}
                data-testid="open-manage-templates-btn"
              >
                <Settings2 className="size-3.5" />
                <span>{t('templates.manageButton')}</span>
              </Button>
            )}
          </div>
        </DialogHeader>

        {loading ? (
          <div className="flex justify-center py-14">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : templates.length === 0 ? (
          <div className="rounded-xl border border-dashed py-12 text-center space-y-2">
            <FileCode2 className="mx-auto size-8 text-muted-foreground/40" />
            <p className="text-sm font-medium text-muted-foreground">{t('templates.empty')}</p>
            {canManageTemplates && onOpenManage && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  onOpenChange(false)
                  onOpenManage()
                }}
              >
                {t('templates.createFirstTemplate')}
              </Button>
            )}
          </div>
        ) : (
          <form onSubmit={(e) => void handleCreate(e)} className="space-y-4">
            <div className="grid grid-cols-1 gap-4 md:grid-cols-5">
              {/* Left: Template Selector */}
              <div className="space-y-2 md:col-span-2">
                <Input
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder={t('templates.filterPlaceholder')}
                  className="h-8 text-xs"
                />
                <div className="max-h-72 space-y-1.5 overflow-y-auto pr-1 custom-scrollbar">
                  {filteredTemplates.map((tpl) => {
                    const active = tpl.templateId === selectedId
                    return (
                      <button
                        key={tpl.templateId}
                        type="button"
                        onClick={() => setSelectedId(tpl.templateId)}
                        className={`flex w-full flex-col gap-1 rounded-lg border p-2.5 text-left transition-colors ${
                          active
                            ? 'border-primary bg-primary/8'
                            : 'hover:border-primary/30 hover:bg-muted/40'
                        }`}
                        data-testid={`template-option-${tpl.templateId}`}
                      >
                        <div className="flex items-center justify-between gap-1.5">
                          <span className="truncate text-xs font-semibold">{tpl.name}</span>
                          <span className="inline-flex shrink-0 items-center gap-0.5 rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                            {tpl.scope === 'global' && <Globe className="size-2.5" />}
                            {tpl.scope === 'global'
                              ? t('templates.scopeGlobal')
                              : t('templates.scopeSpace')}
                          </span>
                        </div>
                        {tpl.category && (
                          <span className="text-[10px] font-medium text-primary/80">
                            {tpl.category}
                          </span>
                        )}
                        {tpl.description && (
                          <p className="line-clamp-2 text-[11px] text-muted-foreground">
                            {tpl.description}
                          </p>
                        )}
                      </button>
                    )
                  })}
                </div>
              </div>

              {/* Right: Variables & Live Preview */}
              <div className="space-y-3 md:col-span-3">
                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label htmlFor="tpl-doc-title" className="text-xs">
                      {t('templates.docTitleLabel')}
                    </Label>
                    <Input
                      id="tpl-doc-title"
                      value={title}
                      onChange={(e) => setTitle(e.target.value)}
                      placeholder={selectedTemplate?.name || t('templates.docTitlePlaceholder')}
                      className="h-8 text-xs"
                      autoFocus
                      data-testid="template-title-input"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="tpl-doc-filename" className="text-xs">
                      {t('templates.filenameLabel')}
                    </Label>
                    <Input
                      id="tpl-doc-filename"
                      value={filename}
                      onChange={(e) => setFilename(e.target.value)}
                      placeholder={resolvedFilename}
                      className="h-8 text-xs"
                      data-testid="template-filename-input"
                    />
                  </div>
                </div>
                {filenameErr && (
                  <p className="text-xs text-destructive">
                    {t(`tree.filenameError.${filenameErr}`)}
                  </p>
                )}

                <div className="space-y-1">
                  <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                    <span className="font-medium">{t('templates.livePreviewLabel')}</span>
                    <span className="font-mono text-[10px]">{resolvedFilename}</span>
                  </div>
                  <pre
                    className="max-h-56 overflow-auto rounded-lg border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap custom-scrollbar"
                    data-testid="template-live-preview"
                  >
                    {renderedPreview || t('common.empty')}
                  </pre>
                </div>
              </div>
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={creating || !selectedTemplate || Boolean(filenameErr)}
                data-testid="template-create-submit"
              >
                {creating && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                {t('templates.createDocumentBtn')}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
