import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, Pencil, Plus, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function SpacesPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.Space | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [retentionDays, setRetentionDays] = useState('30')

  const spacesQ = useQuery({
    queryKey: ['admin-spaces'],
    queryFn: () => adminAPI.adminListSpaces(true),
  })

  const openCreate = () => {
    setEditing(null)
    setName('')
    setSlug('')
    setDescription('')
    setWatermarkEnabled(false)
    setRetentionDays('30')
    setModalOpen(true)
  }

  const openEdit = (sp: adminAPI.Space) => {
    setEditing(sp)
    setName(sp.name)
    setSlug(sp.slug)
    setDescription(sp.description || '')
    setWatermarkEnabled(sp.watermarkEnabled)
    setRetentionDays(String(sp.trashRetentionDays || 30))
    setModalOpen(true)
  }

  const saveMut = useMutation({
    mutationFn: async () => {
      if (editing) {
        return adminAPI.updateSpace(editing.spaceId, {
          name: name.trim(),
          description: description.trim(),
          watermarkEnabled,
          trashRetentionDays: Number(retentionDays) || 30,
        })
      }
      return adminAPI.createSpace({
        name: name.trim(),
        slug: slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-'),
        description: description.trim() || undefined,
        watermarkEnabled,
        trashRetentionDays: Number(retentionDays) || 30,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setModalOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
    },
  })

  const handleArchive = async (sp: adminAPI.Space) => {
    if (!window.confirm(t('spaces.archiveConfirm', { name: sp.name }))) return
    await adminAPI.archiveSpace(sp.spaceId)
    toast.success(t('common.success'))
    void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
  }

  const spaces = spacesQ.data ?? []

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('spaces.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('spaces.subtitle')}</p>
          </div>
          <Button onClick={openCreate} className='gap-1.5' data-testid='spaces-create-btn'>
            <Plus className='size-4' />
            <span>{t('spaces.createSpace')}</span>
          </Button>
        </div>

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('spaces.name')}</TableHead>
                <TableHead>{t('spaces.watermark')}</TableHead>
                <TableHead>{t('spaces.retention')}</TableHead>
                <TableHead>{t('common.status')}</TableHead>
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {spaces.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='py-8 text-center text-muted-foreground'>
                    {t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                spaces.map((sp) => (
                  <TableRow key={sp.spaceId} data-testid={`space-row-${sp.slug}`}>
                    <TableCell>
                      <div className='font-medium'>{sp.name}</div>
                      <div className='font-mono text-xs text-muted-foreground'>
                        /{sp.slug} · Rev #{sp.headRevision}
                      </div>
                    </TableCell>
                    <TableCell>
                      {sp.watermarkEnabled ? (
                        <Badge className='gap-1 bg-amber-500/15 text-amber-800 hover:bg-amber-500/20 dark:text-amber-200'>
                          <ShieldCheck className='size-3.5' />
                          ON
                        </Badge>
                      ) : (
                        <Badge variant='outline'>OFF</Badge>
                      )}
                    </TableCell>
                    <TableCell className='text-sm'>{sp.trashRetentionDays}d</TableCell>
                    <TableCell>
                      {sp.archivedAt ? (
                        <Badge variant='secondary'>{t('spaces.archived')}</Badge>
                      ) : (
                        <Badge variant='outline' className='text-emerald-700 dark:text-emerald-300'>
                          {t('spaces.active')}
                        </Badge>
                      )}
                    </TableCell>
                    <TableCell className='text-right'>
                      <div className='flex justify-end gap-1'>
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          onClick={() => openEdit(sp)}
                        >
                          <Pencil className='size-3.5' />
                          <span>{t('common.edit')}</span>
                        </Button>
                        {!sp.archivedAt && (
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 gap-1 text-xs text-destructive'
                            onClick={() => void handleArchive(sp)}
                          >
                            <Archive className='size-3.5' />
                            <span>{t('spaces.archive')}</span>
                          </Button>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>

        <Dialog open={modalOpen} onOpenChange={setModalOpen}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {editing ? `${t('common.edit')} · ${editing.name}` : t('spaces.createSpace')}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                saveMut.mutate()
              }}
              className='space-y-4'
            >
              <div className='space-y-1'>
                <Label>{t('spaces.name')}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  data-testid='space-form-name'
                />
              </div>
              {!editing && (
                <div className='space-y-1'>
                  <Label>{t('spaces.slug')}</Label>
                  <Input
                    value={slug}
                    onChange={(e) => setSlug(e.target.value)}
                    required
                    placeholder='product-handbook'
                    data-testid='space-form-slug'
                  />
                </div>
              )}
              <div className='space-y-1'>
                <Label>{t('spaces.description')}</Label>
                <Textarea
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  rows={2}
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('spaces.retention')}</Label>
                <Input
                  type='number'
                  min='1'
                  max='3650'
                  value={retentionDays}
                  onChange={(e) => setRetentionDays(e.target.value)}
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border p-3'>
                <Label htmlFor='space-wm' className='cursor-pointer'>
                  {t('spaces.watermark')}
                </Label>
                <Switch
                  id='space-wm'
                  checked={watermarkEnabled}
                  onCheckedChange={setWatermarkEnabled}
                  data-testid='space-form-watermark'
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setModalOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={saveMut.isPending} data-testid='space-form-submit'>
                  {saveMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
