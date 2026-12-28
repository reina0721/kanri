import {
  AlertTriangle,
  Badge,
  Button,
  Check,
  Checkbox,
  Dialog,
  EmptyState,
  InlineAlert,
  RefreshCw,
  RotateCcw,
  Select,
  ShieldAlert,
  TextField,
  Upload,
} from '@kanri/design-system'
import { useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { formatByteSize, formatLocalizedDateTime } from '../lib/i18n.ts'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type {
  ConflictResolutionPolicy,
  PushOp,
  StatusSnapshot,
  SyncConflict,
} from '../types.ts'

interface PendingDiffViewProps {
  readonly snapshot: StatusSnapshot
  readonly wideLayout?: boolean
}

function opKey(op: PushOp): string {
  return `${op.op}:${op.oldPath || ''}:${op.path}`
}

function opVisual(op: PushOp): { symbol: string; modifier: 'add' | 'update' | 'move' | 'delete'; labelKey: string } {
  switch (op.op) {
    case 'create_file':
      return { symbol: '+', modifier: 'add', labelKey: 'changes.opCreate' }
    case 'create_folder':
    case 'mkdir':
      return { symbol: '+', modifier: 'add', labelKey: 'changes.opFolder' }
    case 'update_file':
    case 'upsert_file':
      return { symbol: '~', modifier: 'update', labelKey: 'changes.opUpdate' }
    case 'move':
      return { symbol: '→', modifier: 'move', labelKey: 'changes.opMove' }
    case 'delete':
      return { symbol: '-', modifier: 'delete', labelKey: 'changes.opDelete' }
    default:
      return { symbol: '~', modifier: 'update', labelKey: 'changes.opUpdate' }
  }
}

export function PendingDiffView({ snapshot, wideLayout = false }: PendingDiffViewProps) {
  const { selectedSpaceId, setSelectedSpaceId, setSnapshot, locale, t, notify } =
    useDesktopStore()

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

  const selectedOps = ops.filter(op => !deselected[opKey(op)])
  const allSelected = ops.length > 0 && selectedOps.length === ops.length
  const someSelected = selectedOps.length > 0 && selectedOps.length < ops.length

  const toggleSelectAll = (checked: boolean) => {
    if (checked) {
      setDeselected({})
    } else {
      const next: Record<string, boolean> = {}
      for (const op of ops) next[opKey(op)] = true
      setDeselected(next)
    }
  }

  const handleScan = async () => {
    if (!spaceId) return
    setScanning(true)
    try {
      await desktopBridge.scanSpace(spaceId)
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setScanning(false)
    }
  }

  const handleCommit = async (policy: ConflictResolutionPolicy) => {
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
      setDeselected({})
      notify.success(t('changes.pushedToast'))
    } catch (err) {
      const fresh = await desktopBridge.getSnapshot().catch(() => null)
      if (fresh) {
        setSnapshot(fresh)
        if ((fresh.pendingBySpace[spaceId]?.conflicts?.length ?? 0) > 0) {
          setConflictModalOpen(true)
          return
        }
      }
      notify.error(err instanceof Error ? err.message : t('changes.pushFailed'))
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
      notify.success(t('changes.revertedToast', { path: relPath }))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setRevertingPath(null)
    }
  }

  if (snapshot.spaces.length === 0) {
    return (
      <div className={`kdesk-section${wideLayout ? ' kdesk-section--wide' : ''}`}>
        <EmptyState
          variant="empty"
          icon={<Check size={24} />}
          title={t('changes.noSpacesMounted')}
        />
      </div>
    )
  }

  return (
    <div className={`kdesk-section${wideLayout ? ' kdesk-section--wide' : ''}`}>
      <div className="kdesk-inline-row">
        <div className="kdesk-grow">
          <Select
            size="sm"
            fullWidth
            value={spaceId}
            ariaLabel={t('spaces.selectSpace')}
            testId="changes-space-select"
            onValueChange={setSelectedSpaceId}
            options={snapshot.spaces.map(sp => ({
              value: sp.spaceId,
              label: sp.spaceName,
            }))}
          />
        </div>
        <Button
          size="sm"
          variant="secondary"
          loading={scanning}
          disabled={!spaceId}
          leadingIcon={<RefreshCw size={13} className={scanning ? 'kdesk-spin' : undefined} />}
          testId="changes-rescan-btn"
          onClick={() => void handleScan()}
        >
          {t('changes.rescanBtn')}
        </Button>
      </div>

      {/* Conflicts Banner + Side-by-Side Preview */}
      {conflicts.length > 0 ? (
        <div
          className="kdesk-card"
          style={{ gap: 10 }}
          data-testid="conflicts-banner"
        >
          <InlineAlert
            tone="warning"
            title={t('changes.conflictsBanner', { count: conflicts.length })}
            action={
              <Button
                size="sm"
                variant="primary"
                severity="warning"
                testId="open-conflict-modal-btn"
                onClick={() => setConflictModalOpen(true)}
              >
                {t('changes.resolveConflictsBtn')}
              </Button>
            }
          >
            {t('conflicts.sideBySideHint')}
          </InlineAlert>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {conflicts.map(conflict => {
              const localOp = ops.find(o => o.path === conflict.path)
              return (
                <ConflictSideBySideCard
                  key={`${conflict.op}:${conflict.path}`}
                  conflict={conflict}
                  localOp={localOp}
                  reverting={revertingPath === conflict.path}
                  onRevertLocal={() => void handleRevertLocal(conflict.path)}
                  locale={locale}
                  t={t}
                />
              )
            })}
          </div>
        </div>
      ) : null}

      {/* Permission Denied Operations */}
      {deniedOps.length > 0 ? (
        <div className="kdesk-card" data-testid="denied-ops-banner">
          <InlineAlert tone="danger">
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
              <ShieldAlert size={14} />
              {t('changes.deniedBannerTitle', { count: deniedOps.length })}
            </span>
          </InlineAlert>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            {deniedOps.map(d => (
              <div
                key={`${d.op}:${d.path}`}
                className="kdesk-diff-row"
                style={{ justifyContent: 'space-between' }}
              >
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div className="kdesk-mono kdesk-truncate" style={{ fontWeight: 600 }}>
                    {d.path}
                  </div>
                  <div style={{ fontSize: 11, color: 'var(--dkf-danger-text)' }}>{d.reason}</div>
                </div>
                <Button
                  size="sm"
                  variant="secondary"
                  severity="danger"
                  loading={revertingPath === d.path}
                  leadingIcon={<RotateCcw size={12} />}
                  testId={`revert-local-${d.path}`}
                  onClick={() => void handleRevertLocal(d.path)}
                >
                  {t('changes.revertToCloudBtn')}
                </Button>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {/* Invalid Windows / Kanri Path Issues */}
      {invalidPaths.length > 0 ? (
        <InlineAlert
          tone="warning"
          title={t('changes.invalidPathsTitle', { count: invalidPaths.length })}
          testId="invalid-paths-banner"
        >
          <ul style={{ margin: '4px 0 0', paddingLeft: 16 }}>
            {invalidPaths.map(iss => (
              <li key={iss.relPath} style={{ fontSize: 11.5 }}>
                <span className="kdesk-mono" style={{ fontWeight: 600 }}>
                  {iss.relPath}
                </span>
                {` — ${iss.message}`}
              </li>
            ))}
          </ul>
        </InlineAlert>
      ) : null}

      {/* Pending Ops Checklist & Commit Box */}
      {ops.length === 0 ? (
        <EmptyState
          variant="empty"
          icon={<Check size={24} />}
          title={t('changes.allClean')}
          testId="changes-all-clean"
        />
      ) : (
        <>
          <div className="kdesk-card">
            <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
              <Checkbox
                checked={allSelected}
                indeterminate={someSelected}
                onCheckedChange={toggleSelectAll}
                label={t('changes.selectAllLabel', {
                  selected: selectedOps.length,
                  total: ops.length,
                })}
                testId="changes-select-all"
              />
              <div style={{ display: 'inline-flex', gap: 4 }}>
                {pending && pending.addedCount > 0 ? (
                  <Badge tone="success">+{pending.addedCount}</Badge>
                ) : null}
                {pending && pending.modifiedCount > 0 ? (
                  <Badge tone="soft">~{pending.modifiedCount}</Badge>
                ) : null}
                {pending && pending.movedCount > 0 ? (
                  <Badge tone="warning">→{pending.movedCount}</Badge>
                ) : null}
                {pending && pending.deletedCount > 0 ? (
                  <Badge tone="danger">-{pending.deletedCount}</Badge>
                ) : null}
              </div>
            </div>

            <div className="kdesk-diff-list">
              {ops.map(op => {
                const key = opKey(op)
                const checked = !deselected[key]
                const vis = opVisual(op)
                return (
                  <div key={key} className="kdesk-diff-row">
                    <Checkbox
                      checked={checked}
                      ariaLabel={op.path}
                      onCheckedChange={nextChecked =>
                        setDeselected(prev => ({ ...prev, [key]: !nextChecked }))
                      }
                    />
                    <span className={`kdesk-op-symbol kdesk-op-symbol--${vis.modifier}`}>
                      {vis.symbol}
                    </span>
                    <span className="kdesk-mono kdesk-truncate" style={{ flex: 1, fontSize: 11.5 }}>
                      {op.op === 'move' && op.oldPath ? `${op.oldPath} → ${op.path}` : op.path}
                    </span>
                    {op.sizeBytes !== undefined && op.sizeBytes > 0 ? (
                      <span
                        className="dkf-tabular"
                        style={{ fontSize: 11, color: 'var(--dkf-text-3)', flexShrink: 0 }}
                      >
                        {formatByteSize(op.sizeBytes, locale)}
                      </span>
                    ) : null}
                  </div>
                )
              })}
            </div>
          </div>

          <div className="kdesk-card">
            <TextField
              size="sm"
              value={summary}
              onValueChange={setSummary}
              placeholder={t('changes.summaryPlaceholder')}
              testId="commit-summary-input"
            />
            <Button
              variant="primary"
              shape="capsule"
              size="sm"
              loading={pushing}
              disabled={selectedOps.length === 0}
              leadingIcon={<Upload size={14} />}
              testId="push-changes-btn"
              onClick={() => void handleCommit('abort')}
              style={{ width: '100%' }}
            >
              {t('changes.pushSelectedBtn', { count: selectedOps.length })}
            </Button>
          </div>
        </>
      )}

      {/* Side-by-Side Conflict Resolution Decision Modal */}
      <Dialog
        open={conflictModalOpen && conflicts.length > 0}
        onOpenChange={setConflictModalOpen}
        size="md"
        title={t('conflicts.modalTitle')}
        description={t('conflicts.modalDesc')}
        testId="conflict-resolution-modal"
        footer={
          <div
            style={{
              display: 'flex',
              flexDirection: 'column',
              gap: 8,
              width: '100%',
            }}
          >
            <Button
              size="sm"
              variant="primary"
              loading={pushing}
              testId="conflict-keep-renamed"
              onClick={() => void handleCommit('keep_renamed')}
              style={{ width: '100%' }}
            >
              {t('conflicts.keepBoth')}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              severity="warning"
              loading={pushing}
              testId="conflict-overwrite-remote"
              onClick={() => void handleCommit('overwrite_remote')}
              style={{ width: '100%' }}
            >
              {t('conflicts.keepLocal')}
            </Button>
            <div style={{ display: 'flex', gap: 8 }}>
              <Button
                size="sm"
                variant="secondary"
                loading={pushing}
                testId="conflict-skip"
                onClick={() => void handleCommit('skip_conflicts')}
                style={{ flex: 1 }}
              >
                {t('conflicts.keepRemote')}
              </Button>
              <Button
                size="sm"
                variant="tertiary"
                disabled={pushing}
                onClick={() => setConflictModalOpen(false)}
              >
                {t('common.cancel')}
              </Button>
            </div>
          </div>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {conflicts.map(conflict => {
            const localOp = ops.find(o => o.path === conflict.path)
            return (
              <ConflictSideBySideCard
                key={`${conflict.op}:${conflict.path}`}
                conflict={conflict}
                localOp={localOp}
                reverting={revertingPath === conflict.path}
                onRevertLocal={() => void handleRevertLocal(conflict.path)}
                locale={locale}
                t={t}
              />
            )
          })}
        </div>
      </Dialog>
    </div>
  )
}

function ConflictSideBySideCard({
  conflict,
  localOp,
  reverting,
  onRevertLocal,
  locale,
  t,
}: {
  readonly conflict: SyncConflict
  readonly localOp?: PushOp
  readonly reverting: boolean
  readonly onRevertLocal: () => void
  readonly locale: 'zh-Hans' | 'zh-Hant' | 'en' | 'ja' | 'ko'
  readonly t: (key: string, params?: Readonly<Record<string, string | number>>) => string
}) {
  const localVis = localOp ? opVisual(localOp) : null
  return (
    <div className="kdesk-conflict-card" data-testid={`conflict-item-${conflict.path}`}>
      <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
        <span
          className="kdesk-mono kdesk-truncate"
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 6,
            fontSize: 12,
            fontWeight: 700,
            color: 'var(--dkf-text-1)',
          }}
        >
          <AlertTriangle size={13} style={{ color: 'var(--dkf-warning-text)', flexShrink: 0 }} />
          <span className="kdesk-truncate">{conflict.path}</span>
        </span>
        <Button
          size="sm"
          variant="tertiary"
          loading={reverting}
          leadingIcon={<RotateCcw size={12} />}
          testId={`conflict-revert-${conflict.path}`}
          onClick={onRevertLocal}
        >
          {t('conflicts.revertSingleBtn')}
        </Button>
      </div>

      <div className="kdesk-conflict-grid">
        <div className="kdesk-conflict-pane">
          <span className="kdesk-conflict-pane__title">{t('changes.localSideLabel')}</span>
          <span>
            {t('changes.localOpLabel')}:{' '}
            <strong>{localVis ? t(localVis.labelKey) : conflict.op}</strong>
          </span>
          {localOp?.sizeBytes !== undefined ? (
            <span className="dkf-tabular">
              {t('changes.localSizeLabel')}: {formatByteSize(localOp.sizeBytes, locale)}
            </span>
          ) : null}
          {localOp?.baseVersionNo !== undefined ? (
            <span className="dkf-tabular">
              {t('changes.localBaseVersion', { version: localOp.baseVersionNo })}
            </span>
          ) : null}
        </div>

        <div className="kdesk-conflict-pane">
          <span className="kdesk-conflict-pane__title">{t('changes.cloudSideLabel')}</span>
          <span className="dkf-tabular">
            {t('conflicts.cloudVersion')}: <strong>v{conflict.remoteVersionNo ?? '?'}</strong>
          </span>
          <span className="kdesk-truncate">
            {t('conflicts.cloudEditor')}:{' '}
            {conflict.remoteUpdatedByName || conflict.remoteUpdatedBy || '—'}
          </span>
          {conflict.remoteSizeBytes !== undefined && conflict.remoteSizeBytes > 0 ? (
            <span className="dkf-tabular">
              {t('conflicts.cloudSize')}: {formatByteSize(conflict.remoteSizeBytes, locale)}
            </span>
          ) : null}
          {conflict.remoteUpdatedAt ? (
            <span className="dkf-tabular">
              {t('conflicts.cloudUpdatedAt')}:{' '}
              {formatLocalizedDateTime(conflict.remoteUpdatedAt, locale)}
            </span>
          ) : null}
        </div>
      </div>

      <div style={{ fontSize: 11, color: 'var(--dkf-warning-text)' }}>
        {t('conflicts.reason')}: {conflict.reason}
      </div>
    </div>
  )
}
