import {
  BookOpen,
  Button,
  CheckCircle2,
  Copy,
  ExternalLink,
  Globe,
  InlineAlert,
  Segmented,
  Select,
  TextField,
  Users,
  X,
} from '@kanri/design-system'
import { useEffect, useState, type FormEvent } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { KeyIcon, LaptopIcon } from '../lib/icons.tsx'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { BrowserAuthStartResult, SiteProbeResult } from '../types.ts'

interface OnboardingViewProps {
  readonly workspaceMode?: boolean
  readonly onContinueOffline?: () => void
}

export function OnboardingView({
  workspaceMode = false,
  onContinueOffline,
}: OnboardingViewProps) {
  const {
    snapshot,
    setSnapshot,
    profiles,
    setProfiles,
    refreshProfiles,
    t,
    notify,
  } = useDesktopStore()

  const preconfiguredUrl = snapshot?.osIntegration?.preconfiguredServerUrl ?? ''
  const [serverUrlDraft, setServerUrlDraft] = useState<string | null>(null)
  const serverUrl = serverUrlDraft ?? preconfiguredUrl
  const [deviceName, setDeviceName] = useState('')
  const [probing, setProbing] = useState(false)
  const [siteInfo, setSiteInfo] = useState<SiteProbeResult | null>(null)
  const [authMode, setAuthMode] = useState<'browser' | 'pat'>('browser')
  const [pendingFlow, setPendingFlow] = useState<BrowserAuthStartResult | null>(null)
  const [manualCode, setManualCode] = useState('')
  const [patToken, setPatToken] = useState('')
  const [busy, setBusy] = useState(false)

  const authFlow = snapshot?.authFlow
  const isWaitingAuth =
    authFlow?.state !== 'failed' &&
    (Boolean(pendingFlow) || authFlow?.state === 'waiting' || authFlow?.state === 'exchanging')

  // Poll snapshot while browser authorization is in flight so UI transitions immediately
  // even when push events are delayed.
  useEffect(() => {
    if (!isWaitingAuth || snapshot?.signedIn) return
    const timer = window.setInterval(() => {
      void (async () => {
        let nextSnap
        try {
          nextSnap = await desktopBridge.getSnapshot()
        } catch {
          return
        }
        try {
          setSnapshot(nextSnap)
          if (nextSnap.signedIn) {
            setPendingFlow(null)
            void refreshProfiles()
            notify.success(t('onboarding.loginSuccess'))
          } else if (nextSnap.authFlow?.state === 'failed') {
            setPendingFlow(null)
          }
        } catch (err) {
          console.error('[KanriDesktop] failed to apply polled snapshot:', err)
        }
      })()
    }, 1200)
    return () => window.clearInterval(timer)
  }, [isWaitingAuth, snapshot?.signedIn, setSnapshot, refreshProfiles, notify, t])

  const allowBrowser = siteInfo?.sync ? siteInfo.sync.allowBrowserAuth : true

  const handleProbe = async (e: FormEvent) => {
    e.preventDefault()
    if (!serverUrl.trim()) return
    setProbing(true)
    try {
      const info = await desktopBridge.probeServer(serverUrl.trim())
      setSiteInfo(info)
      if (info.sync && !info.sync.allowBrowserAuth) {
        setAuthMode('pat')
      }
      notify.success(t('onboarding.serverConnected', { site: info.siteName || 'Kanri' }))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('onboarding.probeFailed'))
    } finally {
      setProbing(false)
    }
  }

  const handleStartBrowserLogin = async () => {
    setBusy(true)
    try {
      const flow = await desktopBridge.startBrowserLogin(serverUrl.trim(), deviceName.trim())
      setPendingFlow(flow)
      void desktopBridge
        .getSnapshot()
        .then(setSnapshot)
        .catch(() => {})
      await desktopBridge.openUrl(flow.authorizeUrl)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleCancelBrowserLogin = async () => {
    setBusy(true)
    try {
      const snap = await desktopBridge.cancelBrowserLogin()
      setPendingFlow(null)
      setSnapshot(snap)
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleCopyAuthUrl = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      notify.success(t('onboarding.copiedUrlToast'))
    } catch {
      notify.error(t('common.actionFailed'))
    }
  }

  const handleManualSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!manualCode.trim()) return
    setBusy(true)
    try {
      const snap = await desktopBridge.completeManualCode(
        serverUrl.trim(),
        manualCode.trim(),
        deviceName.trim(),
      )
      setPendingFlow(null)
      setSnapshot(snap)
      void refreshProfiles()
      notify.success(t('onboarding.loginSuccess'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
    } finally {
      setBusy(false)
    }
  }

  const cleanedPat = patToken
    .trim()
    .replace(/^["'`]|["'`]$/g, '')
    .trim()

  const handlePATLogin = async (e: FormEvent) => {
    e.preventDefault()
    if (!cleanedPat) return
    setBusy(true)
    try {
      const snap = await desktopBridge.loginWithPAT(
        serverUrl.trim(),
        cleanedPat,
        deviceName.trim(),
      )
      setPendingFlow(null)
      setSnapshot(snap)
      void refreshProfiles()
      notify.success(t('onboarding.loginSuccess'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('onboarding.authFailed'))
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
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setBusy(false)
    }
  }

  const activeAuthorizeUrl = pendingFlow?.authorizeUrl || authFlow?.authorizeUrl || ''
  const activeProfileId = profiles.find(p => p.active)?.id ?? profiles[0]?.id ?? ''

  return (
    <div
      className={`kdesk-onboarding${workspaceMode ? ' kdesk-onboarding--workspace' : ''}`}
      data-testid="desktop-onboarding-view"
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {profiles.length > 1 ? (
          <div className="kdesk-card">
            <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
              <span
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 6,
                  fontSize: 12,
                  fontWeight: 600,
                  color: 'var(--dkf-text-2)',
                }}
              >
                <Users size={14} />
                {t('profiles.switchLabel')}
              </span>
              <Select
                size="sm"
                value={activeProfileId}
                disabled={busy}
                ariaLabel={t('profiles.switchLabel')}
                testId="onboarding-profile-select"
                onValueChange={id => void handleSwitchProfile(id)}
                options={profiles.map(p => ({
                  value: p.id,
                  label: `${p.siteName || p.label}${p.email ? ` (${p.email})` : ''}`,
                }))}
              />
            </div>
          </div>
        ) : null}

        <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
          <div className="kdesk-brand-mark">
            <BookOpen size={20} />
          </div>
          <div style={{ minWidth: 0 }}>
            <h1 style={{ margin: 0, fontSize: 17, fontWeight: 750, letterSpacing: '-0.01em' }}>
              {siteInfo?.siteName ? `${siteInfo.siteName}` : t('onboarding.title')}
            </h1>
            <p style={{ margin: '2px 0 0', fontSize: 12, color: 'var(--dkf-text-2)' }}>
              {t('onboarding.subtitle')}
            </p>
          </div>
        </div>

        <form onSubmit={e => void handleProbe(e)} className="kdesk-card">
          <div className="kdesk-form-field">
            <label htmlFor="kdesk-server-url" className="kdesk-form-label">
              {t('onboarding.serverUrlLabel')}
            </label>
            <div className="kdesk-inline-row">
              <div className="kdesk-grow">
                <TextField
                  id="kdesk-server-url"
                  size="sm"
                  type="text"
                  inputMode="url"
                  autoComplete="url"
                  value={serverUrl}
                  onValueChange={setServerUrlDraft}
                  placeholder="https://docs.example.com"
                  leadingIcon={<Globe size={14} />}
                  testId="onboarding-server-url"
                  required
                />
              </div>
              <Button
                type="submit"
                size="sm"
                variant="primary"
                loading={probing}
                testId="onboarding-probe-btn"
              >
                {t('onboarding.connectBtn')}
              </Button>
            </div>
          </div>

          <div className="kdesk-form-field">
            <label htmlFor="kdesk-device-name" className="kdesk-form-label">
              {t('onboarding.deviceNameLabel')}
            </label>
            <TextField
              id="kdesk-device-name"
              size="sm"
              type="text"
              value={deviceName}
              onValueChange={setDeviceName}
              placeholder={t('onboarding.deviceNamePlaceholder')}
              leadingIcon={<LaptopIcon size={14} />}
              testId="onboarding-device-name"
            />
          </div>

          {siteInfo ? (
            <InlineAlert tone="success" testId="onboarding-site-verified">
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <CheckCircle2 size={14} />
                {t('onboarding.siteVerified', { site: siteInfo.siteName || 'Kanri' })}
              </span>
            </InlineAlert>
          ) : null}
        </form>

        {authFlow?.state === 'failed' && authFlow.error ? (
          <InlineAlert
            tone="danger"
            title={t('onboarding.authFailed')}
            testId="onboarding-auth-error"
          >
            {authFlow.error}
          </InlineAlert>
        ) : null}

        {siteInfo ? (
          <div className="kdesk-card" data-testid="onboarding-auth-card">
            <Segmented
              ariaLabel={t('onboarding.title')}
              size="sm"
              fullWidth
              value={allowBrowser ? authMode : 'pat'}
              onValueChange={val => setAuthMode(val as 'browser' | 'pat')}
              options={
                allowBrowser
                  ? [
                      { id: 'browser', label: t('onboarding.browserAuthTab') },
                      { id: 'pat', label: t('onboarding.patAuthTab') },
                    ]
                  : [{ id: 'pat', label: t('onboarding.patAuthTab') }]
              }
            />

            {authMode === 'browser' && allowBrowser ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <p className="kdesk-form-hint">{t('onboarding.browserAuthHint')}</p>
                <Button
                  variant="primary"
                  shape="capsule"
                  size="sm"
                  loading={busy}
                  testId="onboarding-browser-login-btn"
                  onClick={() => void handleStartBrowserLogin()}
                  style={{ width: '100%' }}
                >
                  {t('onboarding.signInWithBrowser')}
                </Button>

                {isWaitingAuth ? (
                  <form
                    onSubmit={e => void handleManualSubmit(e)}
                    className="kdesk-card__divider"
                    style={{ display: 'flex', flexDirection: 'column', gap: 10 }}
                  >
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 8,
                      }}
                    >
                      <span
                        style={{
                          fontSize: 11.5,
                          fontWeight: 600,
                          color: 'var(--dkf-accent-text)',
                        }}
                      >
                        {authFlow?.state === 'exchanging'
                          ? t('onboarding.exchangingToken')
                          : t('onboarding.waitingCallback')}
                      </span>
                      <Button
                        size="sm"
                        variant="tertiary"
                        disabled={busy}
                        leadingIcon={<X size={13} />}
                        onClick={() => void handleCancelBrowserLogin()}
                      >
                        {t('common.cancel')}
                      </Button>
                    </div>

                    {activeAuthorizeUrl ? (
                      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                        <Button
                          size="sm"
                          variant="secondary"
                          leadingIcon={<ExternalLink size={13} />}
                          onClick={() => void desktopBridge.openUrl(activeAuthorizeUrl)}
                        >
                          {t('onboarding.reopenBrowserBtn')}
                        </Button>
                        <Button
                          size="sm"
                          variant="secondary"
                          leadingIcon={<Copy size={13} />}
                          onClick={() => void handleCopyAuthUrl(activeAuthorizeUrl)}
                        >
                          {t('onboarding.copyAuthLinkBtn')}
                        </Button>
                      </div>
                    ) : null}

                    <div className="kdesk-inline-row">
                      <div className="kdesk-grow">
                        <TextField
                          size="sm"
                          value={manualCode}
                          onValueChange={setManualCode}
                          placeholder={t('onboarding.manualCodePlaceholder')}
                          testId="onboarding-manual-code"
                        />
                      </div>
                      <Button
                        type="submit"
                        size="sm"
                        variant="secondary"
                        disabled={busy || !manualCode.trim()}
                      >
                        {t('onboarding.verifyCodeBtn')}
                      </Button>
                    </div>
                  </form>
                ) : null}
              </div>
            ) : (
              <form
                onSubmit={e => void handlePATLogin(e)}
                style={{ display: 'flex', flexDirection: 'column', gap: 10 }}
              >
                <div className="kdesk-form-field">
                  <label htmlFor="kdesk-pat-input" className="kdesk-form-label">
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                      <KeyIcon size={14} />
                      {t('onboarding.patLabel')}
                    </span>
                  </label>
                  <TextField
                    id="kdesk-pat-input"
                    size="sm"
                    type="password"
                    value={patToken}
                    onValueChange={setPatToken}
                    placeholder="kr_pat_..."
                    showPasswordLabel={t('onboarding.showPat')}
                    hidePasswordLabel={t('onboarding.hidePat')}
                    testId="onboarding-pat-input"
                    required
                  />
                </div>
                {cleanedPat.length > 0 && !cleanedPat.startsWith('kr_pat_') ? (
                  <InlineAlert tone="warning">{t('onboarding.patPrefixHint')}</InlineAlert>
                ) : null}
                <Button
                  type="submit"
                  variant="primary"
                  shape="capsule"
                  size="sm"
                  loading={busy}
                  testId="onboarding-pat-submit-btn"
                  style={{ width: '100%' }}
                >
                  {t('onboarding.patSubmitBtn')}
                </Button>
              </form>
            )}
          </div>
        ) : null}

        {workspaceMode && onContinueOffline ? (
          <Button
            variant="tertiary"
            size="sm"
            testId="onboarding-continue-offline"
            onClick={onContinueOffline}
            style={{ alignSelf: 'center' }}
          >
            {t('workspace.continueOfflineBtn')}
          </Button>
        ) : null}
      </div>

      <p
        style={{
          margin: 0,
          textAlign: 'center',
          fontSize: 11,
          color: 'var(--dkf-text-3)',
        }}
      >
        {t('onboarding.credManagerNotice')}
      </p>
    </div>
  )
}
