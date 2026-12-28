import { Button, Dialog, InlineAlert, ShieldAlert } from '@kanri/design-system'
import { useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { RemoteWipeNotice } from '../types.ts'

export function RemoteWipeDialog({ notice }: { readonly notice: RemoteWipeNotice }) {
  const { setSnapshot, t, notify } = useDesktopStore()
  const [busyMode, setBusyMode] = useState<'keep' | 'delete' | null>(null)

  const resolve = async (deleteFiles: boolean) => {
    setBusyMode(deleteFiles ? 'delete' : 'keep')
    try {
      const snap = await desktopBridge.resolveRemoteWipe(deleteFiles)
      setSnapshot(snap)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setBusyMode(null)
    }
  }

  const canDeleteLocal =
    notice.remoteWipe && notice.wipePolicy === 'prompt' && notice.localFolders.length > 0

  return (
    <Dialog
      open={notice.active}
      onOpenChange={() => {}}
      dismissible={false}
      compact
      title={t('wipe.title')}
      testId="remote-wipe-dialog"
      footer={
        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, width: '100%' }}>
          <Button
            size="sm"
            variant="secondary"
            loading={busyMode === 'keep'}
            disabled={busyMode !== null}
            testId="remote-wipe-keep-btn"
            onClick={() => void resolve(false)}
          >
            {t('wipe.keepLocalBtn')}
          </Button>
          {canDeleteLocal ? (
            <Button
              size="sm"
              variant="primary"
              severity="danger"
              loading={busyMode === 'delete'}
              disabled={busyMode !== null}
              testId="remote-wipe-delete-btn"
              onClick={() => void resolve(true)}
            >
              {t('wipe.deleteLocalBtn')}
            </Button>
          ) : null}
        </div>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <InlineAlert tone="danger">
          <span style={{ display: 'inline-flex', alignItems: 'flex-start', gap: 6 }}>
            <ShieldAlert size={15} style={{ flexShrink: 0, marginTop: 2 }} />
            <span>{notice.remoteWipe ? t('wipe.descRemoteWipe') : t('wipe.descRevoked')}</span>
          </span>
        </InlineAlert>

        {canDeleteLocal ? (
          <ul
            style={{
              margin: 0,
              padding: '8px 10px',
              listStyle: 'none',
              maxHeight: 120,
              overflowY: 'auto',
              borderRadius: 'var(--dkf-radius-sm)',
              background: 'var(--dkf-inset-bg)',
              display: 'flex',
              flexDirection: 'column',
              gap: 4,
            }}
          >
            {notice.localFolders.map(dir => (
              <li
                key={dir}
                className="kdesk-mono kdesk-truncate"
                style={{ fontSize: 11, color: 'var(--dkf-text-2)' }}
              >
                {dir}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
    </Dialog>
  )
}
