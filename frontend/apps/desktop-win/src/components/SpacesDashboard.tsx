import {
  AlertTriangle,
  Badge,
  Button,
  Checkbox,
  Dialog,
  Download,
  EmptyState,
  ExternalLink,
  FolderOpen,
  InlineAlert,
  Play,
  Plus,
  ProgressBar,
  RefreshCw,
  Select,
  SoftIconButton,
  TextField,
  Tooltip,
  Trash2,
} from '@kanri/design-system'
import { useState, type FormEvent } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { formatLocalizedDateTime } from '../lib/i18n.ts'
import { CloudIcon, PauseIcon } from '../lib/icons.tsx'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { AvailableSpace, FolderTreeNode, SpaceView, StatusSnapshot } from '../types.ts'

const ENTIRE_SPACE_SENTINEL = '__entire__'

interface SpacesDashboardProps {
  readonly snapshot: StatusSnapshot
  readonly wideLayout?: boolean
  readonly onOpenSpaceInWorkspace?: (space: SpaceView) => void
}

export function SpacesDashboard({
  snapshot,
  wideLayout = false,
  onOpenSpaceInWorkspace,
}: SpacesDashboardProps) {
  const { setSnapshot, setActiveTab, setSelectedSpaceId, locale, t, notify } = useDesktopStore()

  const [mountOpen, setMountOpen] = useState(false)
  const [available, setAvailable] = useState<AvailableSpace[]>([])
  const [loadingAvail, setLoadingAvail] = useState(false)
  const [chosenSpaceId, setChosenSpaceId] = useState('')
  const [localPath, setLocalPath] = useState('')
  const [localPathTouched, setLocalPathTouched] = useState(false)
  const [syncMode, setSyncMode] = useState<'manual' | 'auto'>(snapshot.policy.effectiveSyncMode)
  const [hydrationMode, setHydrationMode] = useState<'full' | 'on_demand'>(
    snapshot.policy.effectiveHydrationMode,
  )
  const [folders, setFolders] = useState<FolderTreeNode[]>([])
  const [folderError, setFolderError] = useState<string | null>(null)
  const [rootNodeId, setRootNodeId] = useState('')
  const [prefix, setPrefix] = useState('')
  const [mounting, setMounting] = useState(false)
  const [hydrationBusySpace, setHydrationBusySpace] = useState('')

  const [unmountTarget, setUnmountTarget] = useState<SpaceView | null>(null)
  const [unmountDeleteLocal, setUnmountDeleteLocal] = useState(false)
  const [unmounting, setUnmounting] = useState(false)

  const suggestLocalPath = (spaceName: string) => {
    const root = snapshot.osIntegration?.workspaceRoot?.trim()
    if (!root || !spaceName.trim()) return ''
    const safeName = spaceName.replace(/[<>:"/\\|?*]/g, '_').trim() || 'Space'
    return `${root.replace(/[\\/]$/, '')}\\${safeName}`
  }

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
    setSyncMode(snapshot.policy.effectiveSyncMode)
    setHydrationMode(snapshot.policy.effectiveHydrationMode)
    try {
      const list = await desktopBridge.listAvailableSpaces()
      setAvailable(list)
      const first = list[0]
      if (first) {
        setChosenSpaceId(first.spaceId)
        setLocalPath(suggestLocalPath(first.name))
        if (snapshot.policy.allowSelectiveSubtreePull) {
          await loadFoldersForSpace(first.spaceId)
        }
      } else {
        setChosenSpaceId('')
        setLocalPath('')
      }
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('spaces.loadFailed'))
    } finally {
      setLoadingAvail(false)
    }
  }

  const handleSpaceChange = async (spId: string) => {
    setChosenSpaceId(spId)
    setRootNodeId('')
    setPrefix('')
    if (!localPathTouched) {
      const sp = available.find(s => s.spaceId === spId)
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
      notify.error(err instanceof Error ? err.message : t('spaces.pickFolderFailed'))
    }
  }

  const handleMountSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!chosenSpaceId || !localPath.trim()) return
    const sp = available.find(s => s.spaceId === chosenSpaceId)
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
      notify.success(t('spaces.mountedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('spaces.mountFailed'))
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
        notify.success(t('spaces.syncBidirectionalToast', { pulled, pushed: result.pushed }))
      } else if (result.pendingLocal > 0 && pulled > 0) {
        notify.info(
          t('spaces.syncPulledPendingToast', { pulled, pending: result.pendingLocal }),
        )
      } else if (result.pendingLocal > 0) {
        notify.info(t('spaces.syncPendingOnlyToast', { pending: result.pendingLocal }))
      } else if (pulled > 0) {
        notify.success(t('spaces.pulledToast'))
      } else {
        notify.success(t('spaces.syncUpToDateToast'))
      }
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('spaces.pullFailed'))
    }
  }

  const handleTogglePause = async (spaceId: string, paused: boolean) => {
    try {
      const snap = await desktopBridge.setSpacePaused(spaceId, paused)
      setSnapshot(snap)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const handleToggleMode = async (spaceId: string, nextMode: 'manual' | 'auto') => {
    try {
      const snap = await desktopBridge.setSpaceSyncMode(spaceId, nextMode)
      setSnapshot(snap)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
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
      notify.success(t('spaces.hydrationModeUpdated'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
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
      notify.success(t('spaces.hydratedToast', { count: res.processed }))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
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
        notify.warning(res.message)
      } else {
        notify.success(t('spaces.dehydratedToast', { count: res.processed }))
      }
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setHydrationBusySpace('')
    }
  }

  const confirmUnmount = async () => {
    if (!unmountTarget) return
    setUnmounting(true)
    try {
      const snap = await desktopBridge.unmountSpace(unmountTarget.spaceId, unmountDeleteLocal)
      setSnapshot(snap)
      setUnmountTarget(null)
      setUnmountDeleteLocal(false)
      notify.success(t('spaces.unmountedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setUnmounting(false)
    }
  }

  return (
    <div className={`kdesk-section${wideLayout ? ' kdesk-section--wide' : ''}`}>
      <div className="kdesk-section-head">
        <h2 className="kdesk-section-title">{t('spaces.heading')}</h2>
        <Button
          variant="primary"
          shape="capsule"
          size="sm"
          leadingIcon={<Plus size={14} />}
          testId="mount-space-btn"
          onClick={() => void openMountModal()}
        >
          {t('spaces.mountBtn')}
        </Button>
      </div>

      {snapshot.spaces.length === 0 ? (
        <EmptyState
          variant="empty"
          icon={<FolderOpen size={24} />}
          title={t('spaces.emptyTitle')}
          description={t('spaces.emptyDesc')}
          testId="spaces-empty-state"
          action={
            <Button
              variant="primary"
              shape="capsule"
              size="sm"
              leadingIcon={<Plus size={14} />}
              onClick={() => void openMountModal()}
            >
              {t('spaces.mountBtn')}
            </Button>
          }
        />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {snapshot.spaces.map(sp => {
            const alertCount = sp.conflictCount + sp.deniedCount + sp.invalidCount
            const syncedLabel =
              sp.lastSyncedAt > 0
                ? t('spaces.lastSynced', {
                    time: formatLocalizedDateTime(sp.lastSyncedAt, locale),
                  })
                : t('spaces.neverSynced')

            return (
              <article
                key={sp.spaceId}
                className="kdesk-card"
                data-testid={`space-card-${sp.spaceId}`}
              >
                <div className="kdesk-card__row">
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                      <span
                        className="kdesk-truncate"
                        style={{ fontSize: 14, fontWeight: 700, color: 'var(--dkf-text-1)' }}
                      >
                        {sp.spaceName}
                      </span>
                      {sp.paused ? <Badge tone="neutral">{t('spaces.pausedBadge')}</Badge> : null}
                    </div>
                    <p
                      className="kdesk-mono kdesk-truncate"
                      style={{ margin: '3px 0 0', fontSize: 11, color: 'var(--dkf-text-2)' }}
                    >
                      {sp.localPath}
                    </p>
                    <p
                      className="dkf-tabular"
                      style={{ margin: '3px 0 0', fontSize: 11, color: 'var(--dkf-text-3)' }}
                    >
                      {t('spaces.revisionLabel', { rev: sp.headRevision })}
                      {sp.prefix ? ` · /${sp.prefix}` : ''}
                      {` · ${syncedLabel}`}
                    </p>
                  </div>

                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 2, flexShrink: 0 }}>
                    <Tooltip content={t('spaces.openLocal')} side="top">
                      <SoftIconButton
                        size="xs"
                        label={t('spaces.openLocal')}
                        onClick={() => void desktopBridge.openFolder(sp.localPath)}
                      >
                        <FolderOpen size={14} />
                      </SoftIconButton>
                    </Tooltip>
                    {onOpenSpaceInWorkspace ? (
                      <Tooltip content={t('spaces.openInWorkspace')} side="top">
                        <SoftIconButton
                          size="xs"
                          label={t('spaces.openInWorkspace')}
                          onClick={() => onOpenSpaceInWorkspace(sp)}
                        >
                          <ExternalLink size={14} />
                        </SoftIconButton>
                      </Tooltip>
                    ) : snapshot.account?.serverUrl ? (
                      <Tooltip content={t('spaces.openWeb')} side="top">
                        <SoftIconButton
                          size="xs"
                          label={t('spaces.openWeb')}
                          onClick={() =>
                            void desktopBridge.openUrl(
                              `${snapshot.account?.serverUrl}/s/${sp.spaceId}`,
                            )
                          }
                        >
                          <ExternalLink size={14} />
                        </SoftIconButton>
                      </Tooltip>
                    ) : null}
                    <Tooltip content={t('spaces.syncNow')} side="top">
                      <SoftIconButton
                        size="xs"
                        label={t('spaces.syncNow')}
                        testId={`sync-space-${sp.spaceId}`}
                        onClick={() => void handleSyncSpace(sp.spaceId)}
                      >
                        <RefreshCw size={14} className={sp.syncing ? 'kdesk-spin' : undefined} />
                      </SoftIconButton>
                    </Tooltip>
                    <Tooltip content={sp.paused ? t('spaces.resume') : t('spaces.pause')} side="top">
                      <SoftIconButton
                        size="xs"
                        label={sp.paused ? t('spaces.resume') : t('spaces.pause')}
                        testId={`pause-space-${sp.spaceId}`}
                        onClick={() => void handleTogglePause(sp.spaceId, !sp.paused)}
                      >
                        {sp.paused ? <Play size={14} /> : <PauseIcon size={14} />}
                      </SoftIconButton>
                    </Tooltip>
                    <Tooltip content={t('spaces.unmount')} side="top">
                      <SoftIconButton
                        size="xs"
                        severity="danger"
                        label={t('spaces.unmount')}
                        testId={`unmount-space-${sp.spaceId}`}
                        onClick={() => {
                          setUnmountTarget(sp)
                          setUnmountDeleteLocal(false)
                        }}
                      >
                        <Trash2 size={14} />
                      </SoftIconButton>
                    </Tooltip>
                  </div>
                </div>

                {sp.syncing ? (
                  <ProgressBar value={null} height={3} ariaLabel={t('trayState.syncing')} />
                ) : null}

                {sp.lastError ? <InlineAlert tone="danger">{sp.lastError}</InlineAlert> : null}

                <div className="kdesk-card__divider kdesk-space-controls">
                  <div className="kdesk-space-selects">
                    <Select
                      size="sm"
                      value={sp.syncMode}
                      disabled={!snapshot.policy.allowAutoSync}
                      ariaLabel={t('spaces.syncModeLabel')}
                      testId={`sync-mode-${sp.spaceId}`}
                      onValueChange={val =>
                        void handleToggleMode(sp.spaceId, val as 'manual' | 'auto')
                      }
                      options={
                        snapshot.policy.allowAutoSync
                          ? [
                              { value: 'manual', label: t('spaces.modeManual') },
                              { value: 'auto', label: t('spaces.modeAuto') },
                            ]
                          : [{ value: 'manual', label: t('spaces.modeManual') }]
                      }
                    />
                    <Select
                      size="sm"
                      value={sp.hydrationMode || 'full'}
                      disabled={
                        !snapshot.policy.allowOnDemandHydration ||
                        hydrationBusySpace === sp.spaceId
                      }
                      ariaLabel={t('spaces.hydrationModeLabel')}
                      testId={`hydration-mode-${sp.spaceId}`}
                      onValueChange={val =>
                        void handleToggleHydrationMode(
                          sp.spaceId,
                          val as 'full' | 'on_demand',
                        )
                      }
                      options={
                        snapshot.policy.allowOnDemandHydration
                          ? [
                              { value: 'full', label: t('spaces.hydrationFull') },
                              { value: 'on_demand', label: t('spaces.hydrationOnDemand') },
                            ]
                          : [{ value: 'full', label: t('spaces.hydrationFull') }]
                      }
                    />
                    {sp.hydrationMode === 'on_demand' ? (
                      <>
                        <Button
                          size="sm"
                          variant="tertiary"
                          disabled={hydrationBusySpace === sp.spaceId}
                          leadingIcon={<Download size={13} />}
                          testId={`hydrate-space-${sp.spaceId}`}
                          onClick={() => void handleHydrateSpace(sp.spaceId)}
                        >
                          {t('spaces.keepOfflineBtn')}
                        </Button>
                        {snapshot.policy.allowOnDemandHydration ? (
                          <Button
                            size="sm"
                            variant="tertiary"
                            disabled={hydrationBusySpace === sp.spaceId}
                            leadingIcon={<CloudIcon size={13} />}
                            testId={`dehydrate-space-${sp.spaceId}`}
                            onClick={() => void handleDehydrateSpace(sp.spaceId)}
                          >
                            {t('spaces.freeUpSpaceBtn')}
                          </Button>
                        ) : null}
                      </>
                    ) : null}
                  </div>

                  <div className="kdesk-space-badges">
                    {sp.pendingCount > 0 ? (
                      <button
                        type="button"
                        className="kdesk-pill-btn kdesk-pill-btn--accent dkf-tabular"
                        onClick={() => {
                          setSelectedSpaceId(sp.spaceId)
                          setActiveTab('changes')
                        }}
                      >
                        {t('spaces.pendingPill', { count: sp.pendingCount })}
                      </button>
                    ) : null}
                    {alertCount > 0 ? (
                      <button
                        type="button"
                        className="kdesk-pill-btn kdesk-pill-btn--warning dkf-tabular"
                        onClick={() => {
                          setSelectedSpaceId(sp.spaceId)
                          setActiveTab('changes')
                        }}
                      >
                        <AlertTriangle size={12} />
                        {t('spaces.attentionPill', { count: alertCount })}
                      </button>
                    ) : null}
                  </div>
                </div>
              </article>
            )
          })}
        </div>
      )}

      {/* Mount Knowledge Space Dialog */}
      <Dialog
        open={mountOpen}
        onOpenChange={setMountOpen}
        compact
        title={t('spaces.mountDialogTitle')}
        testId="mount-space-dialog"
        footer={
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, width: '100%' }}>
            <Button size="sm" variant="tertiary" onClick={() => setMountOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              loading={mounting}
              disabled={!chosenSpaceId || !localPath.trim()}
              testId="confirm-mount-btn"
              onClick={e => void handleMountSubmit(e)}
            >
              {t('spaces.confirmMountBtn')}
            </Button>
          </div>
        }
      >
        <form
          onSubmit={e => void handleMountSubmit(e)}
          style={{ display: 'flex', flexDirection: 'column', gap: 12 }}
        >
          {loadingAvail ? (
            <div style={{ padding: '16px 0' }}>
              <ProgressBar value={null} ariaLabel={t('common.loading')} />
            </div>
          ) : available.length === 0 ? (
            <InlineAlert tone="info">{t('spaces.noAvailableSpaces')}</InlineAlert>
          ) : (
            <>
              <div className="kdesk-form-field">
                <span className="kdesk-form-label">{t('spaces.selectSpace')}</span>
                <Select
                  size="sm"
                  fullWidth
                  value={chosenSpaceId}
                  ariaLabel={t('spaces.selectSpace')}
                  testId="mount-select-space"
                  onValueChange={val => void handleSpaceChange(val)}
                  options={available.map(sp => ({ value: sp.spaceId, label: sp.name }))}
                />
              </div>

              {snapshot.policy.allowSelectiveSubtreePull && folderError ? (
                <InlineAlert
                  tone="warning"
                  action={
                    <Button
                      size="sm"
                      variant="tertiary"
                      onClick={() => void loadFoldersForSpace(chosenSpaceId)}
                    >
                      {t('common.retry')}
                    </Button>
                  }
                >
                  {folderError}
                </InlineAlert>
              ) : null}

              {snapshot.policy.allowSelectiveSubtreePull && folders.length > 0 ? (
                <div className="kdesk-form-field">
                  <span className="kdesk-form-label">{t('spaces.subtreeLabel')}</span>
                  <Select
                    size="sm"
                    fullWidth
                    value={rootNodeId || ENTIRE_SPACE_SENTINEL}
                    ariaLabel={t('spaces.subtreeLabel')}
                    onValueChange={val => {
                      const nid = val === ENTIRE_SPACE_SENTINEL ? '' : val
                      setRootNodeId(nid)
                      const found = folders.find(x => x.nodeId === nid)
                      setPrefix(found ? found.name : '')
                    }}
                    options={[
                      { value: ENTIRE_SPACE_SENTINEL, label: t('spaces.entireSpace') },
                      ...folders.map(f => ({ value: f.nodeId, label: `/${f.name}` })),
                    ]}
                  />
                </div>
              ) : null}

              <div className="kdesk-form-field">
                <label htmlFor="kdesk-mount-local-path" className="kdesk-form-label">
                  {t('spaces.localFolderLabel')}
                </label>
                <div className="kdesk-inline-row">
                  <div className="kdesk-grow">
                    <TextField
                      id="kdesk-mount-local-path"
                      size="sm"
                      type="text"
                      value={localPath}
                      onValueChange={next => {
                        setLocalPath(next)
                        setLocalPathTouched(true)
                      }}
                      placeholder="C:\Users\...\Kanri\Space"
                      testId="mount-local-path-input"
                      required
                    />
                  </div>
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => void handlePickFolder()}
                  >
                    {t('spaces.browseBtn')}
                  </Button>
                </div>
              </div>

              <div className="kdesk-form-field">
                <span className="kdesk-form-label">{t('spaces.syncModeLabel')}</span>
                <Select
                  size="sm"
                  fullWidth
                  value={syncMode}
                  disabled={!snapshot.policy.allowAutoSync}
                  ariaLabel={t('spaces.syncModeLabel')}
                  onValueChange={val => setSyncMode(val as 'manual' | 'auto')}
                  options={
                    snapshot.policy.allowAutoSync
                      ? [
                          { value: 'manual', label: t('spaces.modeManual') },
                          { value: 'auto', label: t('spaces.modeAuto') },
                        ]
                      : [{ value: 'manual', label: t('spaces.modeManual') }]
                  }
                />
                <p className="kdesk-form-hint">{t('spaces.syncModeHint')}</p>
              </div>

              <div className="kdesk-form-field">
                <span className="kdesk-form-label">{t('spaces.hydrationModeLabel')}</span>
                <Select
                  size="sm"
                  fullWidth
                  value={hydrationMode}
                  disabled={!snapshot.policy.allowOnDemandHydration}
                  ariaLabel={t('spaces.hydrationModeLabel')}
                  onValueChange={val => setHydrationMode(val as 'full' | 'on_demand')}
                  options={
                    snapshot.policy.allowOnDemandHydration
                      ? [
                          { value: 'full', label: t('spaces.hydrationFull') },
                          { value: 'on_demand', label: t('spaces.hydrationOnDemand') },
                        ]
                      : [{ value: 'full', label: t('spaces.hydrationFull') }]
                  }
                />
                <p className="kdesk-form-hint">{t('spaces.hydrationHint')}</p>
              </div>
            </>
          )}
        </form>
      </Dialog>

      {/* Safe Unmount Confirmation Dialog */}
      <Dialog
        open={Boolean(unmountTarget)}
        onOpenChange={open => {
          if (!open) {
            setUnmountTarget(null)
            setUnmountDeleteLocal(false)
          }
        }}
        compact
        title={t('spaces.unmountConfirmTitle', { name: unmountTarget?.spaceName ?? '' })}
        description={t('spaces.unmountConfirmDesc')}
        testId="unmount-space-dialog"
        footer={
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, width: '100%' }}>
            <Button
              size="sm"
              variant="tertiary"
              onClick={() => {
                setUnmountTarget(null)
                setUnmountDeleteLocal(false)
              }}
            >
              {t('common.cancel')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              severity="danger"
              loading={unmounting}
              testId="confirm-unmount-btn"
              onClick={() => void confirmUnmount()}
            >
              {t('spaces.unmountConfirmBtn')}
            </Button>
          </div>
        }
      >
        <Checkbox
          checked={unmountDeleteLocal}
          onCheckedChange={setUnmountDeleteLocal}
          label={t('spaces.unmountDeleteLocalLabel')}
          testId="unmount-delete-local-checkbox"
        />
      </Dialog>
    </div>
  )
}
