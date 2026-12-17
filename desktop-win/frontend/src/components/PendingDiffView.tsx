import {
  AlertTriangle,
  ArrowRight,
  Check,
  CloudUpload,
  FileMinus2,
  FilePenLine,
  FilePlus2,
  Loader2,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { PushOp, StatusSnapshot, SyncConflict } from '../types'

interface PendingDiffViewProps {
  snapshot: StatusSnapshot
}

function opKey(op: PushOp) {
  return `${op.op}:${op.oldPath || ''}:${op.path}`
}

function opBadge(op: PushOp) {
  switch (op.op) {
    case 'create_file':
    case 'create_folder':
    case 'mkdir':
      return {
        symbol: '+',
        cls: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300',
        icon: <FilePlus2 className="size-3.5 text-emerald-600" />,
      }
    case 'update_file':
    case 'upsert_file':
      return {
        symbol: '~',
        cls: 'bg-blue-50 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300',
        icon: <FilePenLine className="size-3.5 text-blue-600" />,
      }
    case 'move':
      return {
        symbol: '→',
        cls: 'bg-violet-50 text-violet-700 dark:bg-violet-950/60 dark:text-violet-300',
        icon: <ArrowRight className="size-3.5 text-violet-600" />,
      }
    case 'delete':
      return {
        symbol: '-',
        cls: 'bg-red-50 text-red-700 dark:bg-red-950/60 dark:text-red-300',
        icon: <FileMinus2 className="size-3.5 text-red-600" />,
      }
    default:
      return {
        symbol: '~',
        cls: 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300',
        icon: <FilePenLine className="size-3.5 text-slate-500" />,
      }
  }
}

export function PendingDiffView({ snapshot }: PendingDiffViewProps) {
  const { t } = useTranslation('desktop')
  const selectedSpaceId = useDesktopStore((s) => s.selectedSpaceId)
  const setSelectedSpaceId = useDesktopStore((s) => s.setSelectedSpaceId)
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)

  const spaceId = selectedSpaceId || snapshot.spaces[0]?.spaceId || ''
  const pending = spaceId ? snapshot.pendingBySpace[spaceId] : undefined
  const ops = pending?.ops ?? []
  const invalidPaths = pending?.invalidPaths ?? []
  const conflicts = pending?.conflicts ?? []
  const deniedOps = pending?.deniedOps ?? []

  const [deselected, setDeselected] = useState<Record<string, boolean>>({})
  const [summary, setSummary] = useState('')
  const [scanning, setScanning] = useState(false)
  const [pushing, setPushing] = useState(false)
  const [revertingPath, setRevertingPath] = useState<string | null>(null)
  const [conflictModalOpen, setConflictModalOpen] = useState(false)

  const selectedOps = ops.filter((op) => !deselected[opKey(op)])

  const handleScan = async () => {
    if (!spaceId) return
    setScanning(true)
    try {
      await desktopBridge.scanSpace(spaceId)
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setScanning(false)
    }
  }

  const handleCommit = async (
    policy: 'abort' | 'skip_conflicts' | 'overwrite_remote' | 'keep_renamed',
  ) => {
    if (!spaceId || selectedOps.length === 0) return
    setPushing(true)
    try {
      const snap = await desktopBridge.commitPush({
        spaceId,
        planId: pending?.lastPlanId,
        operations: selectedOps,
        summary: summary.trim() || t('changes.defaultSummary'),
        conflictPolicy: policy,
      })
      setSnapshot(snap)
      setConflictModalOpen(false)
      setSummary('')
      toast.success(t('changes.pushedToast'))
    } catch (err) {
      const fresh = await desktopBridge.getSnapshot().catch(() => null)
      if (fresh) {
        setSnapshot(fresh)
        if ((fresh.pendingBySpace[spaceId]?.conflicts?.length ?? 0) > 0) {
          setConflictModalOpen(true)
          return
        }
      }
      toast.error(err instanceof Error ? err.message : t('changes.pushFailed'))
    } finally {
      setPushing(false)
    }
  }

  const handleRevertLocal = async (relPath: string) => {
    if (!spaceId) return
    setRevertingPath(relPath)
    try {
      const snap = await desktopBridge.revertLocalNode(spaceId, relPath)
      setSnapshot(snap)
      toast.success(t('changes.revertedToast', { path: relPath }))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setRevertingPath(null)
    }
  }

  return (
    <div className="space-y-3 p-4">
      <div className="flex items-center justify-between gap-2">
        <select
          value={spaceId}
          onChange={(e) => setSelectedSpaceId(e.target.value)}
          className="flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium dark:border-slate-700 dark:bg-slate-900"
        >
          {snapshot.spaces.map((sp) => (
            <option key={sp.spaceId} value={sp.spaceId}>
              {sp.spaceName}
            </option>
          ))}
        </select>
        <button
          type="button"
          onClick={handleScan}
          disabled={scanning || !spaceId}
          className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800"
        >
          <RefreshCw className={`size-3.5 ${scanning ? 'animate-spin' : ''}`} />
          {t('changes.rescanBtn')}
        </button>
      </div>

      {conflicts.length > 0 && (
        <div
          className="rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs dark:border-amber-800 dark:bg-amber-950/40"
          data-testid="conflicts-banner"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 font-semibold text-amber-900 dark:text-amber-200">
              <AlertTriangle className="size-4 shrink-0" />
              <span>{t('changes.conflictsBanner', { count: conflicts.length })}</span>
            </div>
            <button
              type="button"
              onClick={() => setConflictModalOpen(true)}
              className="rounded-md bg-amber-600 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-amber-500"
              data-testid="open-conflict-modal-btn"
            >
              {t('changes.resolveConflictsBtn')}
            </button>
          </div>
        </div>
      )}

      {deniedOps.length > 0 && (
        <div
          className="space-y-2 rounded-xl border border-red-300 bg-red-50 p-3 text-xs dark:border-red-900 dark:bg-red-950/40"
          data-testid="denied-ops-banner"
        >
          <div className="flex items-center gap-1.5 font-semibold text-red-800 dark:text-red-200">
            <ShieldAlert className="size-4 shrink-0" />
            <span>{t('changes.deniedBannerTitle', { count: deniedOps.length })}</span>
          </div>
          <ul className="space-y-1.5">
            {deniedOps.map((d) => (
              <li
                key={`${d.op}:${d.path}`}
                className="flex items-center justify-between gap-2 rounded-lg bg-white/80 px-2.5 py-1.5 dark:bg-slate-900/80"
              >
                <div className="min-w-0">
                  <p className="truncate font-mono text-[11px] font-medium">{d.path}</p>
                  <p className="text-[10px] text-red-600 dark:text-red-400">{d.reason}</p>
                </div>
                <button
                  type="button"
                  disabled={revertingPath === d.path}
                  onClick={() => void handleRevertLocal(d.path)}
                  className="inline-flex shrink-0 items-center gap-1 rounded-md border border-red-300 px-2 py-1 text-[11px] font-medium text-red-700 hover:bg-red-100 disabled:opacity-50 dark:border-red-800 dark:text-red-300"
                  data-testid={`revert-local-${d.path}`}
                >
                  {revertingPath === d.path ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : (
                    <RotateCcw className="size-3" />
                  )}
                  {t('changes.revertToCloudBtn')}
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}

      {invalidPaths.length > 0 && (
        <div className="space-y-1.5 rounded-xl border border-amber-200 bg-amber-50/70 p-3 text-xs dark:border-amber-900 dark:bg-amber-950/30">
          <p className="font-semibold text-amber-800 dark:text-amber-300">
            {t('changes.invalidPathsTitle', { count: invalidPaths.length })}
          </p>
          <ul className="space-y-1">
            {invalidPaths.map((iss) => (
              <li key={iss.relPath} className="text-[11px]">
                <span className="font-mono font-medium">{iss.relPath}</span> — {iss.message}
              </li>
            ))}
          </ul>
        </div>
      )}

      {ops.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-300 p-6 text-center dark:border-slate-700">
          <Check className="mx-auto size-6 text-emerald-500" />
          <p className="mt-1.5 text-xs font-medium">{t('changes.allClean')}</p>
        </div>
      ) : (
        <>
          <div className="max-h-56 space-y-1 overflow-y-auto rounded-xl border border-slate-200 bg-white p-2 dark:border-slate-800 dark:bg-slate-900">
            {ops.map((op) => {
              const key = opKey(op)
              const checked = !deselected[key]
              const badge = opBadge(op)
              return (
                <label
                  key={key}
                  className="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-xs hover:bg-slate-50 dark:hover:bg-slate-800/60"
                >
                  <input
                    type="checkbox"
                    checked={checked}
                    onChange={(e) =>
                      setDeselected((prev) => ({ ...prev, [key]: !e.target.checked }))
                    }
                    className="size-3.5 rounded accent-blue-600"
                  />
                  {badge.icon}
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] font-bold ${badge.cls}`}
                  >
                    {badge.symbol}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-mono text-[11px]">
                    {op.op === 'move' && op.oldPath ? `${op.oldPath} → ${op.path}` : op.path}
                  </span>
                </label>
              )
            })}
          </div>

          <div className="space-y-2 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
            <input
              type="text"
              value={summary}
              onChange={(e) => setSummary(e.target.value)}
              placeholder={t('changes.summaryPlaceholder')}
              className="w-full rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-xs outline-none focus:border-blue-500 dark:border-slate-700"
              data-testid="commit-summary-input"
            />
            <button
              type="button"
              disabled={pushing || selectedOps.length === 0}
              onClick={() => void handleCommit('abort')}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
              data-testid="push-changes-btn"
            >
              {pushing ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <CloudUpload className="size-3.5" />
              )}
              {t('changes.pushSelectedBtn', { count: selectedOps.length })}
            </button>
          </div>
        </>
      )}

      {conflictModalOpen && conflicts.length > 0 && (
        <ConflictResolutionModal
          conflicts={conflicts}
          busy={pushing}
          onClose={() => setConflictModalOpen(false)}
          onResolve={(policy) => void handleCommit(policy)}
        />
      )}
    </div>
  )
}

function ConflictResolutionModal({
  conflicts,
  busy,
  onClose,
  onResolve,
}: {
  conflicts: SyncConflict[]
  busy: boolean
  onClose: () => void
  onResolve: (policy: 'keep_renamed' | 'overwrite_remote' | 'skip_conflicts') => void
}) {
  const { t } = useTranslation('desktop')
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      data-testid="conflict-resolution-modal"
    >
      <div className="w-full max-w-md space-y-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-xl dark:border-slate-800 dark:bg-slate-900">
        <div className="flex items-center gap-2 text-amber-600">
          <AlertTriangle className="size-5 shrink-0" />
          <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('conflicts.modalTitle')}
          </h3>
        </div>
        <p className="text-xs text-slate-500">{t('conflicts.modalDesc')}</p>

        <div className="max-h-48 space-y-2 overflow-y-auto">
          {conflicts.map((c) => (
            <div
              key={`${c.op}:${c.path}`}
              className="rounded-lg border border-amber-200 bg-amber-50/50 p-2.5 text-xs dark:border-amber-900 dark:bg-amber-950/30"
            >
              <p className="font-mono font-semibold">{c.path}</p>
              <div className="mt-1 grid grid-cols-2 gap-1 text-[11px] text-slate-600 dark:text-slate-300">
                <span>
                  {t('conflicts.cloudVersion')}: v{c.remoteVersionNo ?? '?'}
                </span>
                <span>
                  {t('conflicts.cloudEditor')}:{' '}
                  {c.remoteUpdatedByName || c.remoteUpdatedBy || '-'}
                </span>
                {c.remoteSizeBytes !== undefined && c.remoteSizeBytes > 0 && (
                  <span>
                    {t('conflicts.cloudSize')}: {Math.max(1, Math.round(c.remoteSizeBytes / 1024))} KB
                  </span>
                )}
                <span>
                  {t('conflicts.reason')}: {c.reason}
                </span>
              </div>
            </div>
          ))}
        </div>

        <div className="grid grid-cols-1 gap-1.5 pt-1">
          <button
            type="button"
            disabled={busy}
            onClick={() => onResolve('keep_renamed')}
            className="rounded-lg bg-blue-600 px-3 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
            data-testid="conflict-keep-renamed"
          >
            {t('conflicts.keepRenamed')}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => onResolve('overwrite_remote')}
            className="rounded-lg border border-amber-400 bg-amber-50 px-3 py-1.5 text-xs font-medium text-amber-900 hover:bg-amber-100 disabled:opacity-50 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
            data-testid="conflict-overwrite-remote"
          >
            {t('conflicts.overwriteRemote')}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => onResolve('skip_conflicts')}
            className="rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:hover:bg-slate-800"
            data-testid="conflict-skip"
          >
            {t('conflicts.skipConflicts')}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onClose}
            className="rounded-lg px-3 py-1 text-xs text-slate-500 hover:text-slate-700"
          >
            {t('common.cancel')}
          </button>
        </div>
      </div>
    </div>
  )
}
