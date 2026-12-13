import {
  BookOpenCheck,
  CheckCircle2,
  Globe,
  KeyRound,
  Laptop,
  Loader2,
  Users,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { useDesktopStore } from '../stores/desktopStore'
import type { BrowserAuthStartResult, SiteProbeResult } from '../types'

export function OnboardingView() {
  const { t } = useTranslation('desktop')
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)
  const profiles = useDesktopStore((s) => s.profiles)
  const setProfiles = useDesktopStore((s) => s.setProfiles)
  const refreshProfiles = useDesktopStore((s) => s.refreshProfiles)

  const [serverUrl, setServerUrl] = useState('https://')
  const [deviceName, setDeviceName] = useState('')
  const [probing, setProbing] = useState(false)
  const [siteInfo, setSiteInfo] = useState<SiteProbeResult | null>(null)
  const [authMode, setAuthMode] = useState<'browser' | 'pat'>('browser')
  const [pendingFlow, setPendingFlow] = useState<BrowserAuthStartResult | null>(null)
  const [manualCode, setManualCode] = useState('')
  const [patToken, setPatToken] = useState('')
  const [busy, setBusy] = useState(false)

  const allowBrowser = siteInfo?.sync ? siteInfo.sync.allowBrowserAuth : true

  const handleProbe = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!serverUrl.trim()) return
    setProbing(true)
    try {
      const info = await desktopBridge.probeServer(serverUrl.trim())
      setSiteInfo(info)
      if (info.sync && !info.sync.allowBrowserAuth) {
        setAuthMode('pat')
      }
      toast.success(t('onboarding.serverConnected', { site: info.siteName || 'Kanri' }))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('onboarding.probeFailed'))
    } finally {
      setProbing(false)
    }
  }

  const handleStartBrowserLogin = async () => {
    setBusy(true)
    try {
      const flow = await desktopBridge.startBrowserLogin(serverUrl.trim(), deviceName.trim())
      setPendingFlow(flow)
      await desktopBridge.openUrl(flow.authorizeUrl)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!manualCode.trim()) return
    setBusy(true)
    try {
      const snap = await desktopBridge.completeManualCode(
        serverUrl.trim(),
        manualCode.trim(),
        deviceName.trim(),
      )
      setSnapshot(snap)
      void refreshProfiles()
      toast.success(t('onboarding.loginSuccess'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handlePATLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!patToken.trim()) return
    setBusy(true)
    try {
      const snap = await desktopBridge.loginWithPAT(
        serverUrl.trim(),
        patToken.trim(),
        deviceName.trim(),
      )
      setSnapshot(snap)
      void refreshProfiles()
      toast.success(t('onboarding.loginSuccess'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleSwitchProfile = async (profileId: string) => {
    setBusy(true)
    try {
      const res = await desktopBridge.switchProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex h-full flex-col justify-between overflow-y-auto p-5">
      <div className="space-y-4">
        {profiles.length > 1 && (
          <div className="flex items-center justify-between gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs dark:border-slate-800 dark:bg-slate-900">
            <span className="inline-flex items-center gap-1.5 font-medium text-slate-600 dark:text-slate-300">
              <Users className="size-3.5 text-blue-600" />
              {t('profiles.switchLabel')}
            </span>
            <select
              value={profiles.find((p) => p.active)?.id ?? ''}
              disabled={busy}
              onChange={(e) => void handleSwitchProfile(e.target.value)}
              data-testid="onboarding-profile-select"
              className="rounded-md border border-slate-300 bg-transparent px-2 py-1 text-xs dark:border-slate-700"
            >
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.siteName || p.label}
                  {p.email ? ` (${p.email})` : ''}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="flex items-center gap-3">
          <div className="flex size-10 items-center justify-center rounded-xl bg-blue-600 text-white shadow-sm">
            <BookOpenCheck className="size-5" />
          </div>
          <div>
            <h1 className="text-base font-semibold tracking-tight">
              {siteInfo?.siteName ? `${siteInfo.siteName} Desktop` : t('onboarding.title')}
            </h1>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {t('onboarding.subtitle')}
            </p>
          </div>
        </div>

        <form onSubmit={handleProbe} className="space-y-2 rounded-xl border border-slate-200 bg-white p-3.5 dark:border-slate-800 dark:bg-slate-900">
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300">
            {t('onboarding.serverUrlLabel')}
          </label>
          <div className="flex gap-2">
            <input
              type="url"
              value={serverUrl}
              onChange={(e) => setServerUrl(e.target.value)}
              placeholder="https://docs.example.com"
              className="flex-1 rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 text-xs outline-none focus:border-blue-500 dark:border-slate-700"
              data-testid="onboarding-server-url"
              required
            />
            <button
              type="submit"
              disabled={probing}
              className="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50 dark:bg-blue-600 dark:hover:bg-blue-500"
              data-testid="onboarding-probe-btn"
            >
              {probing ? <Loader2 className="size-3.5 animate-spin" /> : <Globe className="size-3.5" />}
              {t('onboarding.connectBtn')}
            </button>
          </div>

          <div className="pt-1">
            <label className="block text-[11px] text-slate-500 dark:text-slate-400">
              {t('onboarding.deviceNameLabel')}
            </label>
            <div className="mt-1 flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1 dark:border-slate-700">
              <Laptop className="size-3.5 text-slate-400" />
              <input
                type="text"
                value={deviceName}
                onChange={(e) => setDeviceName(e.target.value)}
                placeholder={t('onboarding.deviceNamePlaceholder')}
                className="w-full bg-transparent text-xs outline-none"
              />
            </div>
          </div>

          {siteInfo && (
            <div className="flex items-center gap-1.5 rounded-lg bg-emerald-50 px-2.5 py-1.5 text-xs text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300">
              <CheckCircle2 className="size-3.5 shrink-0" />
              <span>{t('onboarding.siteVerified', { site: siteInfo.siteName || 'Kanri' })}</span>
            </div>
          )}
        </form>

        {siteInfo && (
          <div className="space-y-3 rounded-xl border border-slate-200 bg-white p-3.5 dark:border-slate-800 dark:bg-slate-900">
            <div className="flex gap-1 rounded-lg bg-slate-100 p-1 dark:bg-slate-800">
              {allowBrowser && (
                <button
                  type="button"
                  onClick={() => setAuthMode('browser')}
                  className={`flex-1 rounded-md py-1 text-xs font-medium transition ${
                    authMode === 'browser'
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-500'
                  }`}
                >
                  {t('onboarding.browserAuthTab')}
                </button>
              )}
              <button
                type="button"
                onClick={() => setAuthMode('pat')}
                className={`flex-1 rounded-md py-1 text-xs font-medium transition ${
                  authMode === 'pat'
                    ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                    : 'text-slate-500'
                }`}
              >
                {t('onboarding.patAuthTab')}
              </button>
            </div>

            {authMode === 'browser' && allowBrowser ? (
              <div className="space-y-3">
                <p className="text-xs text-slate-600 dark:text-slate-300">
                  {t('onboarding.browserAuthHint')}
                </p>
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleStartBrowserLogin}
                  className="flex w-full items-center justify-center gap-2 rounded-lg bg-blue-600 px-3 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  data-testid="onboarding-browser-login-btn"
                >
                  {busy && <Loader2 className="size-3.5 animate-spin" />}
                  {t('onboarding.signInWithBrowser')}
                </button>

                {pendingFlow && (
                  <form onSubmit={handleManualSubmit} className="space-y-2 border-t border-slate-200 pt-3 dark:border-slate-800">
                    <p className="text-[11px] text-slate-500">
                      {t('onboarding.waitingCallback')}
                    </p>
                    <div className="flex gap-2">
                      <input
                        type="text"
                        value={manualCode}
                        onChange={(e) => setManualCode(e.target.value)}
                        placeholder={t('onboarding.manualCodePlaceholder')}
                        className="flex-1 rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 font-mono text-xs outline-none dark:border-slate-700"
                      />
                      <button
                        type="submit"
                        disabled={busy || !manualCode.trim()}
                        className="rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:hover:bg-slate-800"
                      >
                        {t('onboarding.verifyCodeBtn')}
                      </button>
                    </div>
                  </form>
                )}
              </div>
            ) : (
              <form onSubmit={handlePATLogin} className="space-y-2.5">
                <label className="flex items-center gap-1.5 text-xs font-medium text-slate-700 dark:text-slate-300">
                  <KeyRound className="size-3.5 text-blue-600" />
                  {t('onboarding.patLabel')}
                </label>
                <input
                  type="password"
                  value={patToken}
                  onChange={(e) => setPatToken(e.target.value)}
                  placeholder="kr_pat_..."
                  className="w-full rounded-lg border border-slate-300 bg-transparent px-2.5 py-1.5 font-mono text-xs outline-none focus:border-blue-500 dark:border-slate-700"
                  data-testid="onboarding-pat-input"
                  required
                />
                <button
                  type="submit"
                  disabled={busy}
                  className="flex w-full items-center justify-center gap-2 rounded-lg bg-blue-600 px-3 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  data-testid="onboarding-pat-submit-btn"
                >
                  {busy && <Loader2 className="size-3.5 animate-spin" />}
                  {t('onboarding.patSubmitBtn')}
                </button>
              </form>
            )}
          </div>
        )}
      </div>

      <p className="pt-3 text-center text-[11px] text-slate-400">
        {t('onboarding.credManagerNotice')}
      </p>
    </div>
  )
}
