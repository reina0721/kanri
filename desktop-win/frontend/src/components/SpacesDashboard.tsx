import {
  AlertTriangle,
  Cloud,
  CloudDownload,
  ExternalLink,
  FolderOpen,
  FolderPlus,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  Trash2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { AvailableSpace, FolderTreeNode, StatusSnapshot } from '../types'

interface SpacesDashboardProps {
  snapshot: StatusSnapshot
}

export function SpacesDashboard({ snapshot }: SpacesDashboardProps) {
  const { t } = useTranslation('desktop')
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)
  const setActiveTab = useDesktopStore((s) => s.setActiveTab)
  const setSelectedSpaceId = useDesktopStore((s) => s.setSelectedSpaceId)

  const [mountOpen, setMountOpen] = useState(false)
  const [available, setAvailable] = useState<AvailableSpace[]>([])
  const [loadingAvail, setLoadingAvail] = useState(false)
  const [chosenSpaceId, setChosenSpaceId] = useState('')
  const [localPath, setLocalPath] = useState('')
  const [localPathTouched, setLocalPathTouched] = useState(false)
  const [syncMode, setSyncMode] = useState<'manual' | 'auto'>(snapshot.policy.effectiveSyncMode)

  const suggestLocalPath = (spaceName: string) => {
    const root = snapshot.osIntegration?.workspaceRoot?.trim()
    if (!root || !spaceName.trim()) return ''
    const safeName = spaceName.replace(/[<>:"/\\|?*]/g, '_').trim() || 'Space'
    return `${root.replace(/[\\/]$/, '')}\\${safeName}`
  }
  const [hydrationMode, setHydrationMode] = useState<'full' | 'on_demand'>(
    snapshot.policy.effectiveHydrationMode,
  )
  const [folders, setFolders] = useState<FolderTreeNode[]>([])
  const [folderError, setFolderError] = useState<string | null>(null)
  const [rootNodeId, setRootNodeId] = useState('')
  const [prefix, setPrefix] = useState('')
  const [mounting, setMounting] = useState(false)
  const [hydrationBusySpace, setHydrationBusySpace] = useState('')

  const loadFoldersForSpace = async (spId: string) => {
    setFolderError(null)
    try {
      const fList = await desktopBridge.listSpaceFolders(spId)
      setFolders(fList)
    } catch (err) {
      setFolders([])
      setFolderError(err instanceof Error ? err.message : t('spaces.folderLoadFailed'))
    }
  }

  const openMountModal = async () => {
    setMountOpen(true)
    setLoadingAvail(true)
    setFolderError(null)
    setLocalPathTouched(false)
    try {
      const list = await desktopBridge.listAvailableSpaces()
      setAvailable(list)
      if (list[0]) {
        setChosenSpaceId(list[0].spaceId)
        setLocalPath(suggestLocalPath(list[0].name))
        if (snapshot.policy.allowSelectiveSubtreePull) {
          await loadFoldersForSpace(list[0].spaceId)
        }
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('spaces.loadFailed'))
    } finally {
      setLoadingAvail(false)
    }
  }

  const handleSpaceChange = async (spId: string) => {
    setChosenSpaceId(spId)
    setRootNodeId('')
    setPrefix('')
    if (!localPathTouched) {
      const sp = available.find((s) => s.spaceId === spId)
      if (sp) setLocalPath(suggestLocalPath(sp.name))
    }
    if (snapshot.policy.allowSelectiveSubtreePull && spId) {
      await loadFoldersForSpace(spId)
    }
  }

  const handlePickFolder = async () => {
    try {
      const res = await desktopBridge.pickLocalFolder()
      if (res.path) {
        setLocalPath(res.path)
        setLocalPathTouched(true)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('spaces.pickFolderFailed'))
    }
  }

  const handleMountSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!chosenSpaceId || !localPath.trim()) return
    const sp = available.find((s) => s.spaceId === chosenSpaceId)
    setMounting(true)
    try {
      const snap = await desktopBridge.mountSpace({
        spaceId: chosenSpaceId,
        spaceName: sp?.name || chosenSpaceId,
        localPath: localPath.trim(),
        rootNodeId: rootNodeId || undefined,
        prefix: prefix || undefined,
        syncMode,
        hydrationMode,
      })
      setSnapshot(snap)
      setMountOpen(false)
      setLocalPath('')
      setRootNodeId('')
      setPrefix('')
      toast.success(t('spaces.mountedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('spaces.mountFailed'))
    } finally {
      setMounting(false)
    }
  }

  const handleSyncSpace = async (spaceId: string) => {
    try {
      const { result, snapshot: snap } = await desktopBridge.syncSpace(spaceId)
      setSnapshot(snap)
      const pulled = result.pulled + result.removed
      if (result.pushed > 0) {
        toast.success(t('spaces.syncBidirectionalToast', { pulled, pushed: result.pushed }))
      } else if (result.pendingLocal > 0 && pulled > 0) {
        toast.info(t('spaces.syncPulledPendingToast', { pulled, pending: result.pendingLocal }))
      } else if (result.pendingLocal > 0) {
        toast.info(t('spaces.syncPendingOnlyToast', { pending: result.pendingLocal }))
      } else if (pulled > 0) {
        toast.success(t('spaces.pulledToast'))
      } else {
        toast.success(t('spaces.syncUpToDateToast'))
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('spaces.pullFailed'))
    }
  }

  const handleTogglePause = async (spaceId: string, paused: boolean) => {
    try {
      const snap = await desktopBridge.setSpacePaused(spaceId, paused)
      setSnapshot(snap)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const handleToggleMode = async (spaceId: string, nextMode: 'manual' | 'auto') => {
    try {
      const snap = await desktopBridge.setSpaceSyncMode(spaceId, nextMode)
      setSnapshot(snap)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const handleToggleHydrationMode = async (
    spaceId: string,
    nextMode: 'full' | 'on_demand',
  ) => {
    setHydrationBusySpace(spaceId)
    try {
      const snap = await desktopBridge.setSpaceHydrationMode(spaceId, nextMode)
      setSnapshot(snap)
      toast.success(t('spaces.hydrationModeUpdated'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setHydrationBusySpace('')
    }
  }

  const handleHydrateSpace = async (spaceId: string) => {
    setHydrationBusySpace(spaceId)
    try {
      const res = await desktopBridge.hydrateSpace(spaceId)
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
      toast.success(t('spaces.hydratedToast', { count: res.processed }))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setHydrationBusySpace('')
    }
  }

  const handleDehydrateSpace = async (spaceId: string) => {
    setHydrationBusySpace(spaceId)
    try {
      const res = await desktopBridge.dehydrateSpace(spaceId)
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
      if (res.processed === 0 && res.message) {
        toast.warning(res.message)
      } else {
        toast.success(t('spaces.dehydratedToast', { count: res.processed }))
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setHydrationBusySpace('')
    }
  }

  const handleUnmount = async (spaceId: string) => {
    try {
      const snap = await desktopBridge.unmountSpace(spaceId, false)
      setSnapshot(snap)
      toast.success(t('spaces.unmountedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  return (
    <div className="space-y-3 p-4">
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
          {t('spaces.heading')}
        </h2>
        <button
          type="button"
          onClick={openMountModal}
          className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-blue-500"
          data-testid="mount-space-btn"
        >
          <FolderPlus className="size-3.5" />
          {t('spaces.mountBtn')}
        </button>
      </div>

      {snapshot.spaces.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-300 p-6 text-center dark:border-slate-700">
          <p className="text-xs font-medium text-slate-600 dark:text-slate-300">
            {t('spaces.emptyTitle')}
          </p>
          <p className="mt-1 text-[11px] text-slate-400">{t('spaces.emptyDesc')}</p>
        </div>
      ) : (
        <div className="space-y-2.5">
          {snapshot.spaces.map((sp) => {
            const hasAlerts = sp.conflictCount > 0 || sp.deniedCount > 0 || sp.invalidCount > 0
            return (
              <div
                key={sp.spaceId}
                className="rounded-xl border border-slate-200 bg-white p-3 shadow-2xs dark:border-slate-800 dark:bg-slate-900"
                data-testid={`space-card-${sp.spaceId}`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate text-sm font-semibold">{sp.spaceName}</span>
                      {sp.paused && (
                        <span className="rounded bg-slate-200 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                          {t('spaces.pausedBadge')}
                        </span>
                      )}
                    </div>
                    <p className="truncate font-mono text-[11px] text-slate-500">{sp.localPath}</p>
                    <p className="mt-0.5 text-[11px] text-slate-400">
                      Rev #{sp.headRevision}
                      {sp.prefix ? ` · /${sp.prefix}` : ''}
                    </p>
                  </div>

                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      onClick={() => void desktopBridge.openFolder(sp.localPath)}
                      title={t('spaces.openLocal')}
                      className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
                    >
                      <FolderOpen className="size-3.5" />
                    </button>
                    {snapshot.account?.serverUrl && (
                      <button
                        type="button"
                        onClick={() =>
                          void desktopBridge.openUrl(
                            `${snapshot.account!.serverUrl}/s/${sp.spaceId}`,
                          )
                        }
                        title={t('spaces.openWeb')}
                        className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
                      >
                        <ExternalLink className="size-3.5" />
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => void handleSyncSpace(sp.spaceId)}
                      title={t('spaces.syncNow')}
                      className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
                    >
                      <RefreshCw className={`size-3.5 ${sp.syncing ? 'animate-spin text-blue-600' : ''}`} />
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleTogglePause(sp.spaceId, !sp.paused)}
                      title={sp.paused ? t('spaces.resume') : t('spaces.pause')}
                      className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
                    >
                      {sp.paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleUnmount(sp.spaceId)}
                      title={t('spaces.unmount')}
                      className="rounded-md p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  </div>
                </div>

                <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-2 dark:border-slate-800">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <select
                      value={sp.syncMode}
                      disabled={!snapshot.policy.allowAutoSync}
                      onChange={(e) =>
                        void handleToggleMode(sp.spaceId, e.target.value as 'manual' | 'auto')
                      }
                      className="rounded-md border border-slate-200 bg-transparent px-1.5 py-0.5 text-[11px] dark:border-slate-700"
                    >
                      <option value="manual">{t('spaces.modeManual')}</option>
                      {snapshot.policy.allowAutoSync && (
                        <option value="auto">{t('spaces.modeAuto')}</option>
                      )}
                    </select>
                    <select
                      value={sp.hydrationMode || 'full'}
                      disabled={
                        !snapshot.policy.allowOnDemandHydration ||
                        hydrationBusySpace === sp.spaceId
                      }
                      onChange={(e) =>
                        void handleToggleHydrationMode(
                          sp.spaceId,
                          e.target.value as 'full' | 'on_demand',
                        )
                      }
                      data-testid={`hydration-mode-${sp.spaceId}`}
                      className="rounded-md border border-slate-200 bg-transparent px-1.5 py-0.5 text-[11px] dark:border-slate-700"
                    >
                      <option value="full">{t('spaces.hydrationFull')}</option>
                      {snapshot.policy.allowOnDemandHydration && (
                        <option value="on_demand">{t('spaces.hydrationOnDemand')}</option>
                      )}
                    </select>
                    {sp.hydrationMode === 'on_demand' && (
                      <>
                        <button
                          type="button"
                          disabled={hydrationBusySpace === sp.spaceId}
                          onClick={() => void handleHydrateSpace(sp.spaceId)}
                          title={t('spaces.keepOfflineBtn')}
                          data-testid={`hydrate-space-${sp.spaceId}`}
                          className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                        >
                          <CloudDownload className="size-3" />
                          {t('spaces.keepOfflineBtn')}
                        </button>
                        {snapshot.policy.allowOnDemandHydration && (
                          <button
                            type="button"
                            disabled={hydrationBusySpace === sp.spaceId}
                            onClick={() => void handleDehydrateSpace(sp.spaceId)}
                            title={t('spaces.freeUpSpaceBtn')}
                            data-testid={`dehydrate-space-${sp.spaceId}`}
                            className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                          >
                            <Cloud className="size-3" />
                            {t('spaces.freeUpSpaceBtn')}
                          </button>
                        )}
                      </>
                    )}
                  </div>

                  <div className="flex items-center gap-1.5">
                    {sp.pendingCount > 0 && (
                      <button
                        type="button"
                        onClick={() => {
                          setSelectedSpaceId(sp.spaceId)
                          setActiveTab('changes')
                        }}
                        className="rounded-full bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 hover:bg-blue-100 dark:bg-blue-950/60 dark:text-blue-300"
                      >
                        {t('spaces.pendingPill', { count: sp.pendingCount })}
                      </button>
                    )}
                    {hasAlerts && (
                      <button
                        type="button"
                        onClick={() => {
                          setSelectedSpaceId(sp.spaceId)
                          setActiveTab('changes')
                        }}
                        className="inline-flex items-center gap-1 rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800 hover:bg-amber-100 dark:bg-amber-950/60 dark:text-amber-300"
                      >
                        <AlertTriangle className="size-3" />
                        {t('spaces.attentionPill', {
                          count: sp.conflictCount + sp.deniedCount + sp.invalidCount,
                        })}
                      </button>
                    )}
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {mountOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
          <form
            onSubmit={handleMountSubmit}
            className="w-full max-w-sm space-y-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-xl dark:border-slate-800 dark:bg-slate-900"
          >
            <h3 className="text-sm font-semibold">{t('spaces.mountDialogTitle')}</h3>
            {loadingAvail ? (
              <div className="flex justify-center py-6">
                <Loader2 className="size-5 animate-spin text-blue-600" />
              </div>
            ) : (
              <>
                <div className="space-y-1">
                  <label className="text-xs font-medium">{t('spaces.selectSpace')}</label>
                  <select
                    value={chosenSpaceId}
                    onChange={(e) => void handleSpaceChange(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 text-xs dark:border-slate-700"
                  >
                    {available.map((sp) => (
                      <option key={sp.spaceId} value={sp.spaceId}>
                        {sp.name}
                      </option>
                    ))}
                  </select>
                </div>

                {snapshot.policy.allowSelectiveSubtreePull && folderError && (
                  <div className="flex items-center justify-between gap-2 rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-800 dark:border-amber-900 dark:bg-amber-950/50 dark:text-amber-300">
                    <span className="truncate">{folderError}</span>
                    <button
                      type="button"
                      onClick={() => void loadFoldersForSpace(chosenSpaceId)}
                      className="shrink-0 font-medium underline"
                    >
                      {t('common.retry')}
                    </button>
                  </div>
                )}

                {snapshot.policy.allowSelectiveSubtreePull && folders.length > 0 && (
                  <div className="space-y-1">
                    <label className="text-xs font-medium">{t('spaces.subtreeLabel')}</label>
                    <select
                      value={rootNodeId}
                      onChange={(e) => {
                        const nid = e.target.value
                        setRootNodeId(nid)
                        const f = folders.find((x) => x.nodeId === nid)
                        setPrefix(f ? f.name : '')
                      }}
                      className="w-full rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 text-xs dark:border-slate-700"
                    >
                      <option value="">{t('spaces.entireSpace')}</option>
                      {folders.map((f) => (
                        <option key={f.nodeId} value={f.nodeId}>
                          /{f.name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                <div className="space-y-1">
                  <label className="text-xs font-medium">{t('spaces.localFolderLabel')}</label>
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={localPath}
                      onChange={(e) => {
                        setLocalPath(e.target.value)
                        setLocalPathTouched(true)
                      }}
                      placeholder="C:\Users\...\Kanri\Space"
                      className="flex-1 rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 font-mono text-xs dark:border-slate-700"
                      required
                    />
                    <button
                      type="button"
                      onClick={handlePickFolder}
                      className="rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs hover:bg-slate-100 dark:border-slate-700 dark:hover:bg-slate-800"
                    >
                      {t('spaces.browseBtn')}
                    </button>
                  </div>
                </div>

                <div className="space-y-1">
                  <label className="text-xs font-medium">{t('spaces.syncModeLabel')}</label>
                  <select
                    value={syncMode}
                    disabled={!snapshot.policy.allowAutoSync}
                    onChange={(e) => setSyncMode(e.target.value as 'manual' | 'auto')}
                    className="w-full rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 text-xs dark:border-slate-700"
                  >
                    <option value="manual">{t('spaces.modeManual')}</option>
                    {snapshot.policy.allowAutoSync && (
                      <option value="auto">{t('spaces.modeAuto')}</option>
                    )}
                  </select>
                  <p className="text-[10px] text-slate-500">{t('spaces.syncModeHint')}</p>
                </div>

                <div className="space-y-1">
                  <label className="text-xs font-medium">{t('spaces.hydrationModeLabel')}</label>
                  <select
                    value={hydrationMode}
                    disabled={!snapshot.policy.allowOnDemandHydration}
                    onChange={(e) => setHydrationMode(e.target.value as 'full' | 'on_demand')}
                    className="w-full rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 text-xs dark:border-slate-700"
                  >
                    <option value="full">{t('spaces.hydrationFull')}</option>
                    {snapshot.policy.allowOnDemandHydration && (
                      <option value="on_demand">{t('spaces.hydrationOnDemand')}</option>
                    )}
                  </select>
                  <p className="text-[10px] text-slate-500">{t('spaces.hydrationHint')}</p>
                </div>
              </>
            )}

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setMountOpen(false)}
                className="rounded-lg border border-slate-300 px-3 py-1.5 text-xs dark:border-slate-700"
              >
                {t('common.cancel')}
              </button>
              <button
                type="submit"
                disabled={mounting || !chosenSpaceId || !localPath.trim()}
                className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
              >
                {mounting && <Loader2 className="size-3.5 animate-spin" />}
                {t('spaces.confirmMountBtn')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
