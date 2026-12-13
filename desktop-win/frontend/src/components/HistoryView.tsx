import { History, Loader2, RotateCcw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { StatusSnapshot, SyncBatch } from '../types'

interface HistoryViewProps {
  snapshot: StatusSnapshot
}

export function HistoryView({ snapshot }: HistoryViewProps) {
  const { t } = useTranslation('desktop')
  const selectedSpaceId = useDesktopStore((s) => s.selectedSpaceId)
  const setSelectedSpaceId = useDesktopStore((s) => s.setSelectedSpaceId)
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)

  const spaceId = selectedSpaceId || snapshot.spaces[0]?.spaceId || ''
  const [batches, setBatches] = useState<SyncBatch[]>([])
  const [loadedSpaceId, setLoadedSpaceId] = useState('')
  const [rollingBackId, setRollingBackId] = useState<string | null>(null)
  const loading = Boolean(spaceId) && loadedSpaceId !== spaceId

  useEffect(() => {
    if (!spaceId) return
    let alive = true
    desktopBridge
      .listBatches(spaceId)
      .then((items) => {
        if (alive) {
          setBatches(items)
          setLoadedSpaceId(spaceId)
        }
      })
      .catch(() => {
        if (alive) {
          setBatches([])
          setLoadedSpaceId(spaceId)
        }
      })
    return () => {
      alive = false
    }
  }, [spaceId])

  const handleRollback = async (batchId: string) => {
    if (!spaceId) return
    setRollingBackId(batchId)
    try {
      const snap = await desktopBridge.rollbackBatch(spaceId, batchId)
      setSnapshot(snap)
      const updated = await desktopBridge.listBatches(spaceId).catch(() => batches)
      setBatches(updated)
      toast.success(t('history.rolledBackToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('history.rollbackFailed'))
    } finally {
      setRollingBackId(null)
    }
  }

  return (
    <div className="space-y-4 p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">
          <History className="size-3.5" />
          <span>{t('history.batchesHeading')}</span>
        </div>
        {snapshot.spaces.length > 0 && (
          <select
            value={spaceId}
            onChange={(e) => setSelectedSpaceId(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs dark:border-slate-700 dark:bg-slate-900"
          >
            {snapshot.spaces.map((sp) => (
              <option key={sp.spaceId} value={sp.spaceId}>
                {sp.spaceName}
              </option>
            ))}
          </select>
        )}
      </div>

      {loading ? (
        <div className="flex justify-center py-8">
          <Loader2 className="size-5 animate-spin text-blue-600" />
        </div>
      ) : batches.length === 0 ? (
        <p className="rounded-xl border border-dashed border-slate-300 py-5 text-center text-xs text-slate-500 dark:border-slate-700">
          {t('history.noBatches')}
        </p>
      ) : (
        <div className="space-y-2">
          {batches.map((b) => (
            <div
              key={b.batchId}
              className="rounded-xl border border-slate-200 bg-white p-3 text-xs dark:border-slate-800 dark:bg-slate-900"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="truncate font-semibold">{b.summary || t('changes.defaultSummary')}</p>
                  <p className="mt-0.5 font-mono text-[11px] text-slate-500">
                    Rev #{b.revisionNo} · +{b.addedCount} ~{b.modifiedCount} →{b.movedCount} -
                    {b.deletedCount}
                  </p>
                </div>
                {b.rolledBackAt ? (
                  <span className="shrink-0 rounded bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-500 dark:bg-slate-800">
                    {t('history.rolledBackBadge')}
                  </span>
                ) : (
                  <button
                    type="button"
                    disabled={rollingBackId === b.batchId}
                    onClick={() => void handleRollback(b.batchId)}
                    className="inline-flex shrink-0 items-center gap-1 rounded-md border border-slate-300 px-2 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:hover:bg-slate-800"
                    data-testid={`rollback-batch-${b.batchId}`}
                  >
                    {rollingBackId === b.batchId ? (
                      <Loader2 className="size-3 animate-spin" />
                    ) : (
                      <RotateCcw className="size-3" />
                    )}
                    {t('history.rollbackBtn')}
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {snapshot.recentEvents.length > 0 && (
        <div className="space-y-1.5">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
            {t('history.eventsHeading')}
          </h3>
          <div className="max-h-40 space-y-1 overflow-y-auto rounded-xl border border-slate-200 bg-white p-2 text-[11px] dark:border-slate-800 dark:bg-slate-900">
            {snapshot.recentEvents.slice(0, 20).map((ev) => (
              <div key={ev.id} className="flex items-start justify-between gap-2 py-0.5">
                <span className="text-slate-700 dark:text-slate-300">{ev.message}</span>
                <span className="shrink-0 font-mono text-[10px] text-slate-400">{ev.code}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
