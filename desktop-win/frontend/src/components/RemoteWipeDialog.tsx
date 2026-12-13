import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { RemoteWipeNotice } from '../types'

export function RemoteWipeDialog({ notice }: { notice: RemoteWipeNotice }) {
  const { t } = useTranslation('desktop')
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)

  const resolve = async (deleteFiles: boolean) => {
    const snap = await desktopBridge.resolveRemoteWipe(deleteFiles)
    setSnapshot(snap)
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
      data-testid="remote-wipe-dialog"
    >
      <div className="w-full max-w-sm space-y-3 rounded-2xl border border-red-300 bg-white p-4 shadow-xl dark:border-red-900 dark:bg-slate-900">
        <div className="flex items-center gap-2 text-red-600">
          <ShieldAlert className="size-5 shrink-0" />
          <h3 className="text-sm font-semibold">{t('wipe.title')}</h3>
        </div>
        <p className="text-xs text-slate-600 dark:text-slate-300">
          {notice.remoteWipe ? t('wipe.descRemoteWipe') : t('wipe.descRevoked')}
        </p>
        {notice.localFolders.length > 0 && notice.wipePolicy === 'prompt' && (
          <ul className="max-h-24 overflow-y-auto rounded-lg bg-slate-100 p-2 font-mono text-[10px] dark:bg-slate-800">
            {notice.localFolders.map((dir) => (
              <li key={dir} className="truncate">
                {dir}
              </li>
            ))}
          </ul>
        )}
        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={() => void resolve(false)}
            className="rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-medium dark:border-slate-700"
          >
            {t('wipe.keepLocalBtn')}
          </button>
          {notice.remoteWipe && notice.wipePolicy === 'prompt' && notice.localFolders.length > 0 && (
            <button
              type="button"
              onClick={() => void resolve(true)}
              className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500"
            >
              {t('wipe.deleteLocalBtn')}
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
