import { Button } from '@/components/ui/button'
import { mapApiError } from '@/lib/api/errors'
import * as trashAPI from '@/lib/api/trash'
import type { SpaceNode } from '@/lib/api/types'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { formatDistanceToNow } from 'date-fns'
import { FileText, Folder, Loader2, RotateCcw, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { toast } from 'sonner'

export function TrashPage() {
  const { t } = useTranslation('kanri')
  const { spaceId } = useParams()
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const targetSpaceId = spaceId || activeSpaceId || ''
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)

  const [items, setItems] = useState<SpaceNode[]>([])
  const [loading, setLoading] = useState(true)

  const loadTrash = useCallback(async () => {
    if (!targetSpaceId) return
    setLoading(true)
    try {
      const res = await trashAPI.listSpaceTrash(targetSpaceId)
      setItems(res.items)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [targetSpaceId, t])

  useEffect(() => {
    void loadTrash()
  }, [loadTrash])

  const handleRestore = async (item: SpaceNode) => {
    try {
      await trashAPI.restoreTrashNode(targetSpaceId, item.nodeId)
      setItems((prev) => prev.filter((n) => n.nodeId !== item.nodeId))
      await reloadAllLoaded(targetSpaceId)
      toast.success(t('trash.restoredToast', { name: item.name }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handlePurge = async (item: SpaceNode) => {
    if (!window.confirm(t('trash.purgeConfirm', { name: item.name }))) return
    try {
      await trashAPI.purgeTrashNode(targetSpaceId, item.nodeId)
      setItems((prev) => prev.filter((n) => n.nodeId !== item.nodeId))
      toast.success(t('trash.purgedToast', { name: item.name }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8">
      <div className="space-y-1 border-b pb-4">
        <div className="flex items-center gap-2">
          <Trash2 className="size-5 text-primary" />
          <h1 className="text-2xl font-semibold tracking-tight">{t('trash.title')}</h1>
        </div>
        <p className="text-sm text-muted-foreground">{t('trash.subtitle')}</p>
      </div>

      {loading ? (
        <div className="flex justify-center py-16">
          <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground">
          {t('trash.empty')}
        </div>
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b bg-muted-surface/40 text-left text-xs text-muted-foreground">
                <th className="px-4 py-2.5 font-medium">{t('folder.nameCol')}</th>
                <th className="hidden px-4 py-2.5 font-medium sm:table-cell">
                  {t('trash.originalPath')}
                </th>
                <th className="hidden px-4 py-2.5 font-medium md:table-cell">
                  {t('trash.deletedAt')}
                </th>
                <th className="px-4 py-2.5 text-right font-medium">{t('common.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {items.map((item) => (
                <tr key={item.nodeId}>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      {item.kind === 'folder' ? (
                        <Folder className="size-4 text-amber-500" />
                      ) : (
                        <FileText className="size-4 text-primary" />
                      )}
                      <span className="font-medium">{item.name}</span>
                    </div>
                  </td>
                  <td className="hidden px-4 py-3 text-xs text-muted-foreground sm:table-cell">
                    {item.originalPath || '/'}
                  </td>
                  <td className="hidden px-4 py-3 text-xs text-muted-foreground md:table-cell">
                    {item.deletedAt
                      ? formatDistanceToNow(new Date(item.deletedAt), { addSuffix: true })
                      : '—'}
                  </td>
                  <td className="px-4 py-3 text-right">
                    <div className="flex justify-end gap-1.5">
                      <Button
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 text-xs"
                        onClick={() => void handleRestore(item)}
                        data-testid={`trash-restore-${item.name}`}
                      >
                        <RotateCcw className="size-3.5" />
                        <span>{t('trash.restore')}</span>
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-7 gap-1 text-xs text-destructive hover:text-destructive"
                        onClick={() => void handlePurge(item)}
                      >
                        <Trash2 className="size-3.5" />
                        <span>{t('trash.purge')}</span>
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
