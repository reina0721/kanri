import {
  CloudOff,
  FolderSync,
  GitCompareArrows,
  History,
  Loader2,
  Settings,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Toaster, toast } from 'sonner'
import { HistoryView } from './components/HistoryView'
import { OnboardingView } from './components/OnboardingView'
import { PendingDiffView } from './components/PendingDiffView'
import { RemoteWipeDialog } from './components/RemoteWipeDialog'
import { SettingsView } from './components/SettingsView'
import { SpacesDashboard } from './components/SpacesDashboard'
import { TrayHeader } from './components/TrayHeader'
import { desktopBridge } from './lib/bridge'
import './lib/i18n'
import { useDesktopStore, type DesktopTab } from './stores/desktopStore'

export default function App() {
  const { t } = useTranslation('desktop')
  const snapshot = useDesktopStore((s) => s.snapshot)
  const loading = useDesktopStore((s) => s.loading)
  const activeTab = useDesktopStore((s) => s.activeTab)
  const setActiveTab = useDesktopStore((s) => s.setActiveTab)
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)
  const hydrate = useDesktopStore((s) => s.hydrate)

  const [syncingAll, setSyncingAll] = useState(false)

  useEffect(() => {
    void hydrate()
    const unsubscribe = desktopBridge.subscribeEvents((nextSnap) => {
      setSnapshot(nextSnap)
    })
    return unsubscribe
  }, [hydrate, setSnapshot])

  const handleSyncAll = async () => {
    if (!snapshot) return
    setSyncingAll(true)
    try {
      for (const sp of snapshot.spaces) {
        if (!sp.paused) {
          await desktopBridge.pullSpace(sp.spaceId)
        }
      }
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
      toast.success(t('spaces.pulledToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('spaces.pullFailed'))
    } finally {
      setSyncingAll(false)
    }
  }

  if (loading && !snapshot) {
    return (
      <div className="flex h-screen items-center justify-center">
        <Loader2 className="size-6 animate-spin text-blue-600" />
      </div>
    )
  }

  const totalPending = snapshot
    ? snapshot.spaces.reduce(
        (acc, sp) => acc + sp.pendingCount + sp.conflictCount + sp.deniedCount + sp.invalidCount,
        0,
      )
    : 0

  const navItems: { id: DesktopTab; label: string; icon: React.ReactNode; badge?: number }[] = [
    { id: 'spaces', label: t('nav.spaces'), icon: <FolderSync className="size-4" /> },
    {
      id: 'changes',
      label: t('nav.changes'),
      icon: <GitCompareArrows className="size-4" />,
      badge: totalPending > 0 ? totalPending : undefined,
    },
    { id: 'history', label: t('nav.history'), icon: <History className="size-4" /> },
    { id: 'settings', label: t('nav.settings'), icon: <Settings className="size-4" /> },
  ]

  return (
    <div className="flex h-screen flex-col bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <Toaster position="top-center" richColors />

      {!snapshot || !snapshot.signedIn ? (
        <OnboardingView />
      ) : (
        <>
          <TrayHeader snapshot={snapshot} onSyncAll={handleSyncAll} syncingAll={syncingAll} />

          {snapshot.offlineCount > 0 && (
            <div className="flex items-center gap-2 border-b border-amber-200 bg-amber-50 px-4 py-1.5 text-[11px] text-amber-800 dark:border-amber-900 dark:bg-amber-950/50 dark:text-amber-200">
              <CloudOff className="size-3.5 shrink-0" />
              <span>{t('header.offlineQueue', { count: snapshot.offlineCount })}</span>
            </div>
          )}

          {snapshot.activeTransfers.length > 0 && (
            <div className="border-b border-slate-200 bg-sky-50/70 px-4 py-1.5 text-[11px] text-sky-900 dark:border-slate-800 dark:bg-sky-950/30 dark:text-sky-200">
              {snapshot.activeTransfers.slice(0, 2).map((xf) => {
                const pct =
                  xf.bytesTotal > 0 ? Math.min(100, Math.round((xf.bytesDone / xf.bytesTotal) * 100)) : 0
                return (
                  <div key={`${xf.direction}:${xf.relPath}`} className="flex items-center justify-between gap-2">
                    <span className="truncate font-mono">
                      {xf.direction === 'upload' ? '↑' : '↓'} {xf.relPath}
                    </span>
                    <span className="shrink-0 font-mono">{pct}%</span>
                  </div>
                )
              })}
            </div>
          )}

          <main className="flex-1 overflow-y-auto">
            {activeTab === 'spaces' && <SpacesDashboard snapshot={snapshot} />}
            {activeTab === 'changes' && <PendingDiffView snapshot={snapshot} />}
            {activeTab === 'history' && <HistoryView snapshot={snapshot} />}
            {activeTab === 'settings' && <SettingsView snapshot={snapshot} />}
          </main>

          <nav className="grid grid-cols-4 border-t border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900">
            {navItems.map((item) => {
              const active = activeTab === item.id
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setActiveTab(item.id)}
                  data-testid={`nav-${item.id}`}
                  className={`relative flex flex-col items-center justify-center gap-0.5 py-2 text-[11px] font-medium transition ${
                    active
                      ? 'text-blue-600 dark:text-blue-400'
                      : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-200'
                  }`}
                >
                  {item.icon}
                  <span>{item.label}</span>
                  {item.badge !== undefined && (
                    <span className="absolute right-3 top-1 rounded-full bg-blue-600 px-1.5 text-[9px] font-bold text-white">
                      {item.badge}
                    </span>
                  )}
                </button>
              )
            })}
          </nav>
        </>
      )}

      {snapshot?.remoteWipe?.active && <RemoteWipeDialog notice={snapshot.remoteWipe} />}
    </div>
  )
}
