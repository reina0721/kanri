import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileCode2, Pencil, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useFileDropPaste } from '@/lib/file-drop-paste'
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

const TEMPLATE_VARIABLES = ['{{title}}', '{{date}}', '{{author}}'] as const

export function GlobalTemplatesTab() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.GlobalDocTemplate | null>(null)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [category, setCategory] = useState('')
  const [defaultFilename, setDefaultFilename] = useState('')
  const [defaultTagsText, setDefaultTagsText] = useState('')
  const [content, setContent] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.GlobalDocTemplate | null>(null)

  const templatesQ = useQuery({
    queryKey: ['admin-global-doc-templates'],
    queryFn: () => adminAPI.listGlobalDocTemplates(),
  })

  const openCreate = () => {
    setEditing(null)
    setName('')
    setDescription('')
    setCategory('General')
    setDefaultFilename('{{title}}.md')
    setDefaultTagsText('')
    setContent('# {{title}}\n\n- **Date**: {{date}}\n- **Author**: {{author}}\n\n## Summary\n')
    setModalOpen(true)
  }

  const openEdit = (tpl: adminAPI.GlobalDocTemplate) => {
    setEditing(tpl)
    setName(tpl.name)
    setDescription(tpl.description || '')
    setCategory(tpl.category || '')
    setDefaultFilename(tpl.defaultFilename || '')
    setDefaultTagsText((tpl.defaultTags ?? []).join(', '))
    setContent(tpl.content || '')
    setModalOpen(true)
  }

  const saveMut = useMutation({
    mutationFn: () => {
      const defaultTags = defaultTagsText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      const payload: adminAPI.GlobalDocTemplateInput = {
        name: name.trim(),
        description: description.trim() || undefined,
        category: category.trim() || undefined,
        defaultFilename: defaultFilename.trim() || undefined,
        defaultTags: defaultTags.length > 0 ? defaultTags : undefined,
        content,
      }
      if (editing) {
        return adminAPI.updateGlobalDocTemplate(editing.templateId, {
          ...payload,
          defaultTags,
        })
      }
      return adminAPI.createGlobalDocTemplate(payload)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setModalOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-global-doc-templates'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (templateId: string) => adminAPI.deleteGlobalDocTemplate(templateId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-global-doc-templates'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const templates = templatesQ.data ?? []

  const { dragActive: tplDragActive, dropHandlers: tplDropHandlers } = useFileDropPaste({
    disabled: saveMut.isPending,
    allowPaste: false,
    accept: ['.md', '.markdown', '.txt', 'text/markdown', 'text/plain'],
    maxFiles: 1,
    onFiles: (files) => {
      const f = files[0]
      if (!f) return
      void f.text().then((text) => {
        setContent(text)
        if (!name.trim()) setName(f.name.replace(/\.(md|markdown|txt)$/i, ''))
        if (!defaultFilename.trim()) setDefaultFilename(f.name)
      })
    },
  })

  return (
    <div className='space-y-4' data-testid='spaces-templates-tab'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <p className='text-xs text-muted-foreground'>{t('spaces.templates.desc')}</p>
        <Button size='sm' onClick={openCreate} className='gap-1.5' data-testid='template-create-btn'>
          <Plus className='size-4' />
          <span>{t('spaces.templates.createBtn')}</span>
        </Button>
      </div>

      <div className='rounded-lg border bg-card'>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('spaces.templates.colName')}</TableHead>
              <TableHead>{t('spaces.templates.colCategory')}</TableHead>
              <TableHead>{t('spaces.templates.colFilename')}</TableHead>
              <TableHead className='text-right'>{t('common.actions')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {templates.length === 0 ? (
              <TableRow>
                <TableCell colSpan={4} className='py-8 text-center text-xs text-muted-foreground'>
                  {templatesQ.isLoading ? t('common.loading') : t('common.empty')}
                </TableCell>
              </TableRow>
            ) : (
              templates.map((tpl) => (
                <TableRow key={tpl.templateId} data-testid={`template-row-${tpl.templateId}`}>
                  <TableCell className='text-xs'>
                    <div className='flex items-center gap-1.5 font-medium'>
                      <FileCode2 className='size-3.5 text-primary' />
                      <span>{tpl.name}</span>
                    </div>
                    {tpl.description && (
                      <p className='mt-0.5 max-w-sm truncate text-[11px] text-muted-foreground'>
                        {tpl.description}
                      </p>
                    )}
                  </TableCell>
                  <TableCell>
                    {tpl.category ? (
                      <Badge variant='secondary' className='text-[11px]'>
                        {tpl.category}
                      </Badge>
                    ) : (
                      <span className='text-xs text-muted-foreground'>—</span>
                    )}
                  </TableCell>
                  <TableCell className='font-mono text-xs text-muted-foreground'>
                    {tpl.defaultFilename || '—'}
                  </TableCell>
                  <TableCell className='text-right'>
                    <div className='flex justify-end gap-1'>
                      <Button
                        size='sm'
                        variant='outline'
                        className='h-7 gap-1 text-xs'
                        onClick={() => openEdit(tpl)}
                        data-testid={`template-edit-${tpl.templateId}`}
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
                        onClick={() => setDeleteTarget(tpl)}
                        data-testid={`template-delete-${tpl.templateId}`}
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
          className='max-h-[88vh] overflow-y-auto sm:max-w-xl'
          data-testid='template-dialog'
        >
          <DialogHeader>
            <DialogTitle>
              {editing ? t('spaces.templates.editTitle') : t('spaces.templates.createTitle')}
            </DialogTitle>
            <DialogDescription>{t('spaces.templates.desc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveMut.mutate()
            }}
            className='space-y-3'
          >
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.templates.colName')}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  placeholder='RFC Design Proposal'
                  data-testid='template-form-name'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.templates.colCategory')}</Label>
                <Input
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  placeholder='Engineering'
                  data-testid='template-form-category'
                />
              </div>
            </div>

            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.templates.colFilename')}</Label>
                <Input
                  value={defaultFilename}
                  onChange={(e) => setDefaultFilename(e.target.value)}
                  placeholder='{{title}}.md'
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.templates.defaultTagsLabel')}</Label>
                <Input
                  value={defaultTagsText}
                  onChange={(e) => setDefaultTagsText(e.target.value)}
                  placeholder='rfc, architecture'
                  className='text-xs'
                />
              </div>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('spaces.description')}</Label>
              <Input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            </div>

            <div className='space-y-1.5'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <Label className='text-xs'>{t('spaces.templates.bodyLabel')}</Label>
                <div className='flex flex-wrap items-center gap-1'>
                  {TEMPLATE_VARIABLES.map((v) => (
                    <button
                      key={v}
                      type='button'
                      onClick={() => setContent((prev) => `${prev}${prev ? ' ' : ''}${v}`)}
                      className='rounded border bg-muted px-1.5 py-0.5 font-mono text-[10px] hover:bg-muted/80'
                    >
                      +{v}
                    </button>
                  ))}
                </div>
              </div>
              <div
                className={`rounded-md transition-colors ${tplDragActive ? 'ring-2 ring-primary' : ''}`}
                {...tplDropHandlers}
              >
                <Textarea
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  rows={8}
                  required
                  className='font-mono text-xs'
                  data-testid='template-form-content'
                />
              </div>
              <p className='text-[11px] text-muted-foreground'>
                {t('spaces.templates.variablesHint', {
                  title: '{{title}}',
                  date: '{{date}}',
                  author: '{{author}}',
                })}{' '}
                · {t('spaces.templates.dropFileHint')}
              </p>
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setModalOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={saveMut.isPending} data-testid='template-form-submit'>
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
        desc={t('spaces.templates.deleteConfirm', { name: deleteTarget?.name || '' })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deleteMut.isPending}
        handleConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget.templateId)}
      />
    </div>
  )
}
