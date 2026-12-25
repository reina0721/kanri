import { Button } from '@kanri/design-system/office'
import { searchLibraryNodes } from '@/lib/api/bookmarks'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { getPersonalSpace } from '@/lib/api/spaces'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { Loader2, Plus, Table2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'

export function BasesDirectoryView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const spaces = useSpacesStore((s) => s.spaces)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)

  const [bases, setBases] = useState<SpaceNode[]>([])
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)

  const loadBases = useCallback(async () => {
    setLoading(true)
    try {
      const res = await searchLibraryNodes({ q: '.kbase', page: 1, pageSize: 100 })
      setBases(res.items.filter((n) => n.name.toLowerCase().endsWith('.kbase') || n.previewKind === 'bitable'))
    } catch {
      setBases([])
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadBases()
  }, [loadBases])

  const handleCreateBase = async () => {
    setCreating(true)
    try {
      const personal = await getPersonalSpace()
      const stamp = new Date().toISOString().slice(0, 10)
      const created = await nodesAPI.createFile(personal.spaceId, {
        name: `Base-${stamp}-${Math.floor(Math.random() * 900 + 100)}.kbase`,
        content: JSON.stringify({ format: 'kanri.bitable.v1' }),
        mimeType: 'application/vnd.kanri.bitable+json',
        changeNote: 'Created Kanri Base',
      })
      setActiveSpaceId(personal.spaceId)
      navigate(`/s/${personal.spaceId}/node/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  const spaceNameMap = new Map(spaces.map((sp) => [sp.spaceId, sp.name]))

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="bases-directory-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{t('bitable.directoryTitle')}</h1>
          <p className="text-sm text-muted-foreground">{t('bitable.directorySubtitle')}</p>
        </div>
        <Button type="button" onClick={() => void handleCreateBase()} disabled={creating} className="gap-1.5">
          {creating ? <Loader2 className="size-4 animate-spin" /> : <Plus className="size-4" />}
          {t('feishu.newBitable')}
        </Button>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-16 text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      ) : bases.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-2xl border border-dashed py-16 text-center">
          <Table2 className="size-10 text-indigo-500/50" />
          <p className="text-sm font-medium">{t('bitable.directoryEmptyTitle')}</p>
          <p className="max-w-md text-xs text-muted-foreground">{t('bitable.directoryEmptyDesc')}</p>
          <Button type="button" size="sm" onClick={() => void handleCreateBase()} disabled={creating} className="mt-1 gap-1.5">
            <Plus className="size-3.5" />
            {t('feishu.newBitable')}
          </Button>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {bases.map((item) => (
            <article
              key={item.nodeId}
              className="group relative flex flex-col gap-2 rounded-xl border bg-card p-4 transition-all hover:border-indigo-500/50 hover:shadow-xs"
            >
              <div className="flex items-center gap-2.5">
                <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-indigo-500/12 text-indigo-600 dark:text-indigo-400">
                  <Table2 className="size-4" />
                </span>
                <Link
                  to={`/s/${item.spaceId}/node/${item.nodeId}`}
                  className="truncate text-sm font-semibold text-foreground after:absolute after:inset-0 group-hover:text-indigo-600 dark:group-hover:text-indigo-400"
                >
                  {item.name.replace(/\.kbase$/i, '')}
                </Link>
              </div>
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span className="truncate">{spaceNameMap.get(item.spaceId) || item.spaceId}</span>
                <span>{formatRelativeTime(item.updatedAt, i18n.language)}</span>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  )
}
