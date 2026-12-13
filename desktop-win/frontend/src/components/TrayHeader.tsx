import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  Cloud,
  CloudUpload,
  Fingerprint,
  Lock,
  Plus,
  RefreshCw,
  Trash2,
  Users,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { StatusSnapshot, TrayState } from '../types'

interface TrayHeaderProps {
  snapshot: StatusSnapshot
  onSyncAll: () => void
  syncingAll: boolean
}

function stateVisuals(state: TrayState) {
  switch (state) {
    case 'synced':
      return {
        dot: 'bg-emerald-500',
        pill: 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-300 dark:border-emerald-900',
        icon: <CheckCircle2 className="size-3.5 text-emerald-600" />,
      }
    case 'syncing':
      return {
        dot: 'bg-sky-500 animate-pulse',
        pill: 'bg-sky-50 text-sky-700 border-sky-200 dark:bg-sky-950/50 dark:text-sky-300 dark:border-sky-900',
        icon: <RefreshCw className="size-3.5 animate-spin text-sky-600" />,
      }
    case 'pending':
      return {
        dot: 'bg-blue-600',
        pill: 'bg-blue-50 text-blue-700 border-blue-200 dark:bg-blue-950/50 dark:text-blue-300 dark:border-blue-900',
        icon: <CloudUpload className="size-3.5 text-blue-600" />,
      }
    case 'attention':
      return {
        dot: 'bg-amber-500',
        pill: 'bg-amber-50 text-amber-800 border-amber-300 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-900',
        icon: <AlertTriangle className="size-3.5 text-amber-600" />,
      }
    default:
      return {
        dot: 'bg-slate-400',
        pill: 'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:border-slate-700',
        icon: <Cloud className="size-3.5 text-slate-500" />,
      }
  }
}

export function TrayHeader({ snapshot, onSyncAll, syncingAll }: TrayHeaderProps) {
  const { t } = useTranslation('desktop')
  const profiles = useDesktopStore((s) => s.profiles)
  const setProfiles = useDesktopStore((s) => s.setProfiles)
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)

  const [menuOpen, setMenuOpen] = useState(false)
  const [profileBusy, setProfileBusy] = useState(false)
  const [helloBusy, setHelloBusy] = useState(false)

  const vis = stateVisuals(snapshot.trayState)
  const hello = snapshot.hello
  const showHelloBtn = snapshot.policy.effectiveWindowsHelloAllowed
  const showProfilesMenu = profiles.length > 1 || snapshot.policy.effectiveMultiAccountAllowed

  const handleSwitchProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.switchProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      setMenuOpen(false)
      toast.success(t('profiles.switchedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleCreateProfile = async () => {
    setProfileBusy(true)
    try {
      const label = t('profiles.defaultNewLabel', { count: profiles.length + 1 })
      const res = await desktopBridge.createProfile(label)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      setMenuOpen(false)
      toast.success(t('profiles.createdToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleDeleteProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.deleteProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      toast.success(t('profiles.deletedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleHelloToggle = async () => {
    setHelloBusy(true)
    try {
      if (hello?.unlocked) {
        await desktopBridge.lockHello()
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        toast.info(t('hello.lockedToast'))
      } else {
        await desktopBridge.unlockWithHello(t('hello.promptTitle'), t('hello.promptMessage'))
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        toast.success(t('hello.unlockedToast'))
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('hello.failedToast'))
    } finally {
      setHelloBusy(false)
    }
  }

  return (
    <header className="relative flex items-center justify-between gap-2 border-b border-slate-200 bg-white px-4 py-3 dark:border-slate-800 dark:bg-slate-900">
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          <span className={`size-2.5 shrink-0 rounded-full ${vis.dot}`} />
          {showProfilesMenu ? (
            <button
              type="button"
              onClick={() => setMenuOpen((o) => !o)}
              data-testid="profile-switcher-btn"
              className="inline-flex min-w-0 items-center gap-1 rounded-md px-1 py-0.5 text-left text-sm font-semibold hover:bg-slate-100 dark:hover:bg-slate-800"
            >
              <span className="truncate">{snapshot.account?.siteName || 'Kanri Desktop'}</span>
              <ChevronDown className="size-3.5 shrink-0 text-slate-400" />
            </button>
          ) : (
            <span className="truncate text-sm font-semibold">
              {snapshot.account?.siteName || 'Kanri Desktop'}
            </span>
          )}
        </div>
        <p className="truncate text-[11px] text-slate-500 dark:text-slate-400">
          {snapshot.account?.nickname || snapshot.account?.email}
        </p>
      </div>

      <div className="flex items-center gap-1.5">
        {showHelloBtn && (
          <button
            type="button"
            onClick={() => void handleHelloToggle()}
            disabled={helloBusy}
            title={hello?.unlocked ? t('hello.lockAction') : t('hello.unlockAction')}
            data-testid="header-hello-btn"
            className={`rounded-lg border p-1.5 transition disabled:opacity-50 ${
              hello?.unlocked
                ? 'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100 dark:border-emerald-900 dark:bg-emerald-950/40 dark:text-emerald-300'
                : 'border-slate-200 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800'
            }`}
          >
            {hello?.unlocked ? (
              <Fingerprint className="size-3.5" />
            ) : (
              <Lock className="size-3.5" />
            )}
          </button>
        )}
        <span
          className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium ${vis.pill}`}
          data-testid="tray-state-badge"
        >
          {vis.icon}
          {t(`trayState.${snapshot.trayState}`)}
        </span>
        <button
          type="button"
          onClick={onSyncAll}
          disabled={syncingAll}
          title={t('header.syncAll')}
          className="rounded-lg border border-slate-200 p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          <RefreshCw className={`size-3.5 ${syncingAll ? 'animate-spin' : ''}`} />
        </button>
      </div>

      {menuOpen && (
        <div
          className="absolute left-3 top-14 z-40 w-64 rounded-xl border border-slate-200 bg-white p-2 shadow-lg dark:border-slate-700 dark:bg-slate-900"
          data-testid="profile-switcher-menu"
        >
          <div className="mb-1.5 flex items-center gap-1.5 px-2 py-1 text-[11px] font-semibold text-slate-500">
            <Users className="size-3.5" />
            <span>{t('profiles.menuHeading')}</span>
          </div>
          <div className="max-h-48 space-y-1 overflow-y-auto">
            {profiles.map((p) => (
              <div
                key={p.id}
                className={`flex items-center justify-between gap-1 rounded-lg px-2 py-1.5 text-xs ${
                  p.active
                    ? 'bg-blue-50 text-blue-800 dark:bg-blue-950/50 dark:text-blue-200'
                    : 'hover:bg-slate-100 dark:hover:bg-slate-800'
                }`}
              >
                <button
                  type="button"
                  disabled={profileBusy || p.active}
                  onClick={() => void handleSwitchProfile(p.id)}
                  data-testid={`switch-profile-${p.id}`}
                  className="min-w-0 flex-1 text-left"
                >
                  <p className="truncate font-medium">
                    {p.siteName || p.label}
                    {p.active && ` (${t('profiles.activeBadge')})`}
                  </p>
                  <p className="truncate text-[10px] text-slate-500">
                    {p.email || p.nickname || t('profiles.notSignedIn')}
                  </p>
                </button>
                {profiles.length > 1 && (
                  <button
                    type="button"
                    disabled={profileBusy}
                    onClick={() => void handleDeleteProfile(p.id)}
                    title={t('profiles.removeBtn')}
                    data-testid={`delete-profile-${p.id}`}
                    className="rounded p-1 text-slate-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                  >
                    <Trash2 className="size-3" />
                  </button>
                )}
              </div>
            ))}
          </div>
          {snapshot.policy.effectiveMultiAccountAllowed && (
            <button
              type="button"
              disabled={profileBusy}
              onClick={() => void handleCreateProfile()}
              data-testid="add-profile-btn"
              className="mt-2 flex w-full items-center justify-center gap-1 rounded-lg border border-dashed border-slate-300 px-2.5 py-1.5 text-xs font-medium text-blue-600 hover:bg-blue-50 disabled:opacity-50 dark:border-slate-700 dark:text-blue-400 dark:hover:bg-blue-950/30"
            >
              <Plus className="size-3.5" />
              {t('profiles.addAccountBtn')}
            </button>
          )}
        </div>
      )}
    </header>
  )
}
