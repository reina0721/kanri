import {
  AlertDialog,
  Badge,
  Button,
  Clock,
  EmptyState,
  History,
  ProgressBar,
  RotateCcw,
  Select,
} from '@kanri/design-system'
import { useEffect, useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { formatLocalizedDateTime } from '../lib/i18n.ts'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { StatusSnapshot, SyncBatch } from '../types.ts'

interface HistoryViewProps {
  readonly snapshot: StatusSnapshot
  readonly wideLayout?: boolean
}

export function HistoryView({ snapshot, wideLayout = false }: HistoryViewProps) {
  const { selectedSpaceId, setSelectedSpaceId, setSnapshot, locale, t, notify } =
    useDesktopStore()

  const spaceId = selectedSpaceId || snapshot.spaces[0]?.spaceId || ''
  const [batches, setBatches] = useState<SyncBatch[]>([])
  const [loadedSpaceId, setLoadedSpaceId] = useState('')
  const [rollingBackId, setRollingBackId] = useState<string | null>(null)
  const [rollbackTarget, setRollbackTarget] = useState<SyncBatch | null>(null)

  const loading = Boolean(spaceId) && loadedSpaceId !== spaceId

  useEffect(() => {
    if (!spaceId) return
    let alive = true
    desktopBridge
      .listBatches(spaceId)
      .then(items => {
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

  const executeRollback = async (batch: SyncBatch) => {
    if (!spaceId) return
    setRollingBackId(batch.batchId)
    try {
      const snap = await desktopBridge.rollbackBatch(spaceId, batch.batchId)
      setSnapshot(snap)
      const updated = await desktopBridge.listBatches(spaceId).catch(() => batches)
      setBatches(updated)
      notify.success(t('history.rolledBackToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('history.rollbackFailed'))
    } finally {
      setRollingBackId(null)
    }
  }

  return (
    <div className={`kdesk-section${wideLayout ? ' kdesk-section--wide' : ''}`}>
      <div className="kdesk-section-head">
        <h2 className="kdesk-section-title">
          <History size={13} />
          <span>{t('history.batchesHeading')}</span>
        </h2>
        {snapshot.spaces.length > 0 ? (
          <Select
            size="sm"
            value={spaceId}
            ariaLabel={t('spaces.selectSpace')}
            testId="history-space-select"
            onValueChange={setSelectedSpaceId}
            options={snapshot.spaces.map(sp => ({
              value: sp.spaceId,
              label: sp.spaceName,
            }))}
          />
        ) : null}
      </div>

      {loading ? (
        <div className="kdesk-card" style={{ padding: 20 }}>
          <ProgressBar value={null} ariaLabel={t('common.loading')} />
        </div>
      ) : batches.length === 0 ? (
        <EmptyState
          variant="empty"
          icon={<History size={22} />}
          title={t('history.noBatches')}
          testId="history-empty-state"
        />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {batches.map(b => (
            <article
              key={b.batchId}
              className="kdesk-card"
              data-testid={`history-batch-${b.batchId}`}
            >
              <div className="kdesk-card__row">
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div
                    className="kdesk-truncate"
                    style={{ fontSize: 13, fontWeight: 700, color: 'var(--dkf-text-1)' }}
                  >
                    {b.summary || t('changes.defaultSummary')}
                  </div>
                  <div
                    className="kdesk-mono dkf-tabular"
                    style={{
                      display: 'flex',
                      flexWrap: 'wrap',
                      alignItems: 'center',
                      gap: 6,
                      marginTop: 4,
                      fontSize: 11,
                      color: 'var(--dkf-text-2)',
                    }}
                  >
                    <span>{t('spaces.revisionLabel', { rev: b.revisionNo })}</span>
                    <span>·</span>
                    <span>
                      +{b.addedCount} ~{b.modifiedCount} →{b.movedCount} -{b.deletedCount}
                    </span>
                    {b.skippedCount > 0 ? (
                      <>
                        <span>·</span>
                        <span>{t('history.skippedCount', { count: b.skippedCount })}</span>
                      </>
                    ) : null}
                  </div>
                  <div
                    className="dkf-tabular"
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 4,
                      marginTop: 4,
                      fontSize: 11,
                      color: 'var(--dkf-text-3)',
                    }}
                  >
                    <Clock size={11} />
                    <span>{formatLocalizedDateTime(b.createdAt, locale)}</span>
                    {b.rollbackRevisionNo ? (
                      <span>
                        {' · '}
                        {t('history.rolledBackToRev', { rev: b.rollbackRevisionNo })}
                      </span>
                    ) : null}
                  </div>
                </div>

                {b.rolledBackAt ? (
                  <Badge tone="neutral">{t('history.rolledBackBadge')}</Badge>
                ) : (
                  <Button
                    size="sm"
                    variant="secondary"
                    loading={rollingBackId === b.batchId}
                    leadingIcon={<RotateCcw size={13} />}
                    testId={`rollback-batch-${b.batchId}`}
                    onClick={() => setRollbackTarget(b)}
                  >
                    {t('history.rollbackBtn')}
                  </Button>
                )}
              </div>
            </article>
          ))}
        </div>
      )}

      {/* Recent Sync Activity Feed */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 4 }}>
        <h3 className="kdesk-section-title">{t('history.eventsHeading')}</h3>
        {snapshot.recentEvents.length === 0 ? (
          <div className="kdesk-card" style={{ fontSize: 12, color: 'var(--dkf-text-3)' }}>
            {t('history.noEvents')}
          </div>
        ) : (
          <div className="kdesk-card" style={{ maxHeight: 220, overflowY: 'auto', gap: 6 }}>
            {snapshot.recentEvents.slice(0, 25).map(ev => {
              const tone =
                ev.level === 'error'
                  ? 'danger'
                  : ev.level === 'warn'
                    ? 'warning'
                    : 'neutral'
              return (
                <div
                  key={ev.id}
                  style={{
                    display: 'flex',
                    alignItems: 'flex-start',
                    justifyContent: 'space-between',
                    gap: 8,
                    paddingBottom: 6,
                    borderBottom: '1px solid var(--dkf-divider)',
                    fontSize: 11.5,
                  }}
                >
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ color: 'var(--dkf-text-1)' }}>{ev.message}</div>
                    <div
                      className="dkf-tabular"
                      style={{ fontSize: 10.5, color: 'var(--dkf-text-3)', marginTop: 2 }}
                    >
                      {formatLocalizedDateTime(ev.createdAt, locale)}
                    </div>
                  </div>
                  <Badge tone={tone}>{ev.code}</Badge>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Rollback Confirmation AlertDialog */}
      <AlertDialog
        open={Boolean(rollbackTarget)}
        onOpenChange={open => {
          if (!open) setRollbackTarget(null)
        }}
        severity="warning"
        title={t('history.rollbackConfirmTitle', { rev: rollbackTarget?.revisionNo ?? 0 })}
        description={t('history.rollbackConfirmDesc')}
        cancelLabel={t('common.cancel')}
        confirmLabel={t('history.rollbackConfirmBtn')}
        testId="rollback-confirm-dialog"
        onConfirm={async () => {
          if (rollbackTarget) {
            await executeRollback(rollbackTarget)
          }
        }}
      />
    </div>
  )
}
