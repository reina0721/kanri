import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as notificationsAPI from '@/lib/api/notifications'
import type {
  NotificationDigestMode,
  NotificationPreferences,
  PushDevice,
} from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserSettingsStore } from '@/stores/userSettings'
import { Bell, BellOff, BellRing, Loader2, Send, Smartphone, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

const NOTIFICATION_KINDS = [
  'comment.mention',
  'comment.reply',
  'approval.submitted',
  'approval.stage_advanced',
  'approval.approved',
  'approval.rejected',
  'document.review_due',
  'lock.force_unlocked',
] as const

const DIGEST_MODES: NotificationDigestMode[] = ['immediate', 'hourly', 'daily', 'off']

function base64UrlToUint8Array(base64Url: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64Url.length % 4)) % 4)
  const base64 = (base64Url + padding).replace(/-/g, '+').replace(/_/g, '/')
  const raw = window.atob(base64)
  const output = new Uint8Array(new ArrayBuffer(raw.length))
  for (let i = 0; i < raw.length; i += 1) {
    output[i] = raw.charCodeAt(i)
  }
  return output
}

function arrayBufferToBase64Url(buf: ArrayBuffer | null): string {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let binary = ''
  for (let i = 0; i < bytes.byteLength; i += 1) {
    binary += String.fromCharCode(bytes[i]!)
  }
  return window.btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

function defaultPrefs(fallbackTz: string): NotificationPreferences {
  return {
    inAppEnabled: true,
    emailEnabled: true,
    pushEnabled: true,
    mutedKinds: [],
    quietHoursEnabled: false,
    quietHoursStart: '22:00',
    quietHoursEnd: '08:00',
    quietHoursTimezone: fallbackTz || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
    digestMode: 'immediate',
    digestHour: 9,
  }
}

export function NotificationSettingsTab() {
  const { t, i18n } = useTranslation('kanri')
  const userTimezone = useUserSettingsStore((s) => s.timezone)
  const webPushConfiguredFlag = useSiteConfigStore(
    (s) => Boolean(s.config.features.webPushConfigured),
  )

  const [prefs, setPrefs] = useState<NotificationPreferences>(() => defaultPrefs(userTimezone))
  const [devices, setDevices] = useState<PushDevice[]>([])
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  const [webPushConfigured, setWebPushConfigured] = useState(webPushConfiguredFlag)
  const [vapidPublicKey, setVapidPublicKey] = useState('')
  const [browserSubscribed, setBrowserSubscribed] = useState(false)
  const [browserEndpoint, setBrowserEndpoint] = useState('')
  const [pushBusy, setPushBusy] = useState(false)
  const [testingDeviceId, setTestingDeviceId] = useState<string | null>(null)
  const [removeTarget, setRemoveTarget] = useState<PushDevice | null>(null)

  const pushSupported =
    typeof window !== 'undefined' &&
    'serviceWorker' in navigator &&
    'PushManager' in window &&
    typeof Notification !== 'undefined'

  const loadAll = useCallback(async () => {
    setLoading(true)
    try {
      const [prefRes, devRes, keyRes] = await Promise.all([
        notificationsAPI.getNotificationPreferences().catch(() => defaultPrefs(userTimezone)),
        notificationsAPI.listPushDevices().catch(() => []),
        notificationsAPI.getWebPushKey().catch(() => ({ configured: false, vapidPublicKey: '' })),
      ])
      setPrefs({
        ...defaultPrefs(userTimezone),
        ...prefRes,
        mutedKinds: Array.isArray(prefRes.mutedKinds) ? prefRes.mutedKinds : [],
      })
      setDevices(devRes)
      setWebPushConfigured(Boolean(keyRes.configured && keyRes.vapidPublicKey))
      setVapidPublicKey(keyRes.vapidPublicKey || '')

      if (pushSupported) {
        try {
          const reg =
            (await navigator.serviceWorker.getRegistration('/')) ??
            (await navigator.serviceWorker.getRegistration('/sw-push.js'))
          const sub = await reg?.pushManager.getSubscription()
          setBrowserSubscribed(Boolean(sub))
          setBrowserEndpoint(sub?.endpoint || '')
        } catch {
          setBrowserSubscribed(false)
          setBrowserEndpoint('')
        }
      }
    } finally {
      setLoading(false)
    }
  }, [pushSupported, userTimezone])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const handleSavePrefs = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const updated = await notificationsAPI.updateNotificationPreferences(prefs)
      setPrefs({
        ...prefs,
        ...updated,
        mutedKinds: Array.isArray(updated.mutedKinds) ? updated.mutedKinds : [],
      })
      toast.success(t('notifications.prefsSaved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const toggleMutedKind = (kind: string) => {
    setPrefs((prev) => ({
      ...prev,
      mutedKinds: prev.mutedKinds.includes(kind)
        ? prev.mutedKinds.filter((k) => k !== kind)
        : [...prev.mutedKinds, kind],
    }))
  }

  const handleSubscribeBrowser = async () => {
    if (!pushSupported) return
    setPushBusy(true)
    try {
      let key = vapidPublicKey
      if (!key) {
        const res = await notificationsAPI.getWebPushKey()
        if (!res.configured || !res.vapidPublicKey) {
          toast.error(t('notifications.webPushNotConfigured'))
          return
        }
        key = res.vapidPublicKey
        setVapidPublicKey(key)
        setWebPushConfigured(true)
      }

      const permission = await Notification.requestPermission()
      if (permission !== 'granted') {
        toast.error(t('notifications.webPushPermissionDenied'))
        return
      }

      const registration =
        (await navigator.serviceWorker.getRegistration('/')) ??
        (await navigator.serviceWorker.register('/sw-push.js'))
      await navigator.serviceWorker.ready
      const sub = await registration.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: base64UrlToUint8Array(key),
      })

      const p256dh = arrayBufferToBase64Url(sub.getKey('p256dh'))
      const authSecret = arrayBufferToBase64Url(sub.getKey('auth'))
      const label = navigator.userAgent.slice(0, 64)

      const registered = await notificationsAPI.registerPushDevice({
        channel: 'webpush',
        platform: 'web',
        label,
        endpoint: sub.endpoint,
        p256dh,
        authSecret,
      })
      setBrowserSubscribed(true)
      setBrowserEndpoint(sub.endpoint)
      setDevices((prev) => [
        registered,
        ...prev.filter((d) => d.deviceId !== registered.deviceId),
      ])
      toast.success(t('notifications.webPushSubscribed'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setPushBusy(false)
    }
  }

  const handleUnsubscribeBrowser = async () => {
    if (!pushSupported) return
    setPushBusy(true)
    try {
      const reg =
        (await navigator.serviceWorker.getRegistration('/')) ??
        (await navigator.serviceWorker.getRegistration('/sw-push.js'))
      const sub = await reg?.pushManager.getSubscription()
      const endpoint = sub?.endpoint || browserEndpoint
      if (sub) {
        await sub.unsubscribe()
      }
      const matching = devices.find((d) => d.endpoint === endpoint)
      if (matching) {
        await notificationsAPI.deletePushDevice(matching.deviceId).catch(() => {})
        setDevices((prev) => prev.filter((d) => d.deviceId !== matching.deviceId))
      }
      setBrowserSubscribed(false)
      setBrowserEndpoint('')
      toast.success(t('notifications.webPushUnsubscribed'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setPushBusy(false)
    }
  }

  const handleTestDevice = async (device: PushDevice) => {
    setTestingDeviceId(device.deviceId)
    try {
      const result = await notificationsAPI.testPushDevice(device.deviceId, {
        title: t('notifications.testPushTitle'),
        body: t('notifications.testPushBody'),
      })
      if (result.delivered) {
        toast.success(t('notifications.testPushSuccess'))
      } else {
        toast.error(result.errorText || t('notifications.testPushFailed'))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setTestingDeviceId(null)
    }
  }

  const handleRemoveDevice = async (device: PushDevice) => {
    setRemoveTarget(null)
    try {
      await notificationsAPI.deletePushDevice(device.deviceId)
      setDevices((prev) => prev.filter((d) => d.deviceId !== device.deviceId))
      if (device.endpoint === browserEndpoint) {
        setBrowserSubscribed(false)
        setBrowserEndpoint('')
      }
      toast.success(t('notifications.deviceRemoved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  if (loading) {
    return (
      <div className="flex justify-center rounded-xl border bg-card py-14">
        <Loader2 className="size-5 animate-spin text-muted-foreground" />
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <form
        onSubmit={(e) => void handleSavePrefs(e)}
        className="space-y-6 rounded-xl border bg-card p-6"
        data-testid="notification-prefs-form"
      >
        {/* Channels */}
        <div className="space-y-3 border-b pb-5">
          <div>
            <h3 className="font-semibold">{t('notifications.channelsTitle')}</h3>
            <p className="mt-0.5 text-xs text-muted-foreground">
              {t('notifications.channelsDesc')}
            </p>
          </div>

          <div className="space-y-2.5">
            <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
              <div>
                <p className="text-sm font-medium">{t('notifications.channelInApp')}</p>
                <p className="text-xs text-muted-foreground">
                  {t('notifications.channelInAppDesc')}
                </p>
              </div>
              <Switch
                checked={prefs.inAppEnabled}
                onCheckedChange={(v) => setPrefs((p) => ({ ...p, inAppEnabled: v }))}
                aria-label={t('notifications.channelInApp')}
              />
            </div>

            <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
              <div>
                <p className="text-sm font-medium">{t('notifications.channelEmail')}</p>
                <p className="text-xs text-muted-foreground">
                  {t('notifications.channelEmailDesc')}
                </p>
              </div>
              <Switch
                checked={prefs.emailEnabled}
                onCheckedChange={(v) => setPrefs((p) => ({ ...p, emailEnabled: v }))}
                aria-label={t('notifications.channelEmail')}
              />
            </div>

            <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
              <div>
                <p className="text-sm font-medium">{t('notifications.channelPush')}</p>
                <p className="text-xs text-muted-foreground">
                  {t('notifications.channelPushDesc')}
                </p>
              </div>
              <Switch
                checked={prefs.pushEnabled}
                onCheckedChange={(v) => setPrefs((p) => ({ ...p, pushEnabled: v }))}
                aria-label={t('notifications.channelPush')}
              />
            </div>
          </div>
        </div>

        {/* Muted notification kinds */}
        <div className="space-y-3 border-b pb-5">
          <div>
            <h3 className="font-semibold">{t('notifications.mutedKindsTitle')}</h3>
            <p className="mt-0.5 text-xs text-muted-foreground">
              {t('notifications.mutedKindsDesc')}
            </p>
          </div>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {NOTIFICATION_KINDS.map((kind) => {
              const muted = prefs.mutedKinds.includes(kind)
              return (
                <label
                  key={kind}
                  className="flex cursor-pointer items-center gap-2.5 rounded-lg border px-3 py-2 text-xs hover:bg-muted/30"
                >
                  <input
                    type="checkbox"
                    checked={muted}
                    onChange={() => toggleMutedKind(kind)}
                    className="accent-primary"
                  />
                  <span>
                    {t(`notifications.kinds.${kind}`, {
                      nsSeparator: false,
                      defaultValue: kind,
                    })}
                  </span>
                </label>
              )
            })}
          </div>
        </div>

        {/* Quiet Hours */}
        <div className="space-y-3 border-b pb-5">
          <div className="flex items-center justify-between gap-4">
            <div>
              <h3 className="font-semibold">{t('notifications.quietHoursTitle')}</h3>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('notifications.quietHoursDesc')}
              </p>
            </div>
            <Switch
              checked={prefs.quietHoursEnabled}
              onCheckedChange={(v) => setPrefs((p) => ({ ...p, quietHoursEnabled: v }))}
              aria-label={t('notifications.quietHoursTitle')}
            />
          </div>

          {prefs.quietHoursEnabled && (
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="space-y-1">
                <Label className="text-xs">{t('notifications.quietHoursStart')}</Label>
                <Input
                  type="time"
                  value={prefs.quietHoursStart}
                  onChange={(e) =>
                    setPrefs((p) => ({ ...p, quietHoursStart: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-1">
                <Label className="text-xs">{t('notifications.quietHoursEnd')}</Label>
                <Input
                  type="time"
                  value={prefs.quietHoursEnd}
                  onChange={(e) =>
                    setPrefs((p) => ({ ...p, quietHoursEnd: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-1">
                <Label className="text-xs">{t('notifications.quietHoursTimezone')}</Label>
                <Input
                  value={prefs.quietHoursTimezone}
                  onChange={(e) =>
                    setPrefs((p) => ({ ...p, quietHoursTimezone: e.target.value }))
                  }
                  placeholder="Asia/Tokyo"
                />
              </div>
            </div>
          )}
        </div>

        {/* Email Digest */}
        <div className="space-y-3">
          <div>
            <h3 className="font-semibold">{t('notifications.digestTitle')}</h3>
            <p className="mt-0.5 text-xs text-muted-foreground">
              {t('notifications.digestDesc')}
            </p>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label className="text-xs">{t('notifications.digestModeLabel')}</Label>
              <select
                value={prefs.digestMode}
                onChange={(e) =>
                  setPrefs((p) => ({
                    ...p,
                    digestMode: e.target.value as NotificationDigestMode,
                  }))
                }
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
              >
                {DIGEST_MODES.map((m) => (
                  <option key={m} value={m}>
                    {t(`notifications.digestModes.${m}`)}
                  </option>
                ))}
              </select>
            </div>
            {prefs.digestMode === 'daily' && (
              <div className="space-y-1">
                <Label className="text-xs">{t('notifications.digestHourLabel')}</Label>
                <select
                  value={prefs.digestHour}
                  onChange={(e) =>
                    setPrefs((p) => ({ ...p, digestHour: Number(e.target.value) }))
                  }
                  className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                >
                  {Array.from({ length: 24 }, (_, hr) => (
                    <option key={hr} value={hr}>
                      {String(hr).padStart(2, '0')}:00
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>
        </div>

        <div>
          <Button type="submit" disabled={saving} data-testid="save-notification-prefs-btn">
            {saving ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      </form>

      {/* Browser Web Push & Push Devices */}
      <div className="space-y-4 rounded-xl border bg-card p-6" data-testid="web-push-card">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="flex items-center gap-2 font-semibold">
              <BellRing className="size-4 text-primary" />
              <span>{t('notifications.webPushTitle')}</span>
            </h3>
            <p className="mt-0.5 text-xs text-muted-foreground">
              {t('notifications.webPushDesc')}
            </p>
          </div>
          {pushSupported && webPushConfigured && (
            browserSubscribed ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={pushBusy}
                onClick={() => void handleUnsubscribeBrowser()}
                className="gap-1.5"
                data-testid="web-push-unsubscribe-btn"
              >
                <BellOff className="size-3.5" />
                <span>{t('notifications.webPushUnsubscribeBtn')}</span>
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                disabled={pushBusy}
                onClick={() => void handleSubscribeBrowser()}
                className="gap-1.5"
                data-testid="web-push-subscribe-btn"
              >
                {pushBusy ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Bell className="size-3.5" />
                )}
                <span>{t('notifications.webPushSubscribeBtn')}</span>
              </Button>
            )
          )}
        </div>

        {!pushSupported ? (
          <p className="rounded-lg border border-dashed py-4 text-center text-xs text-muted-foreground">
            {t('notifications.webPushUnsupported')}
          </p>
        ) : !webPushConfigured ? (
          <p className="rounded-lg border border-dashed py-4 text-center text-xs text-muted-foreground">
            {t('notifications.webPushNotConfigured')}
          </p>
        ) : null}

        <div className="space-y-2">
          <p className="text-xs font-medium text-muted-foreground">
            {t('notifications.registeredDevicesTitle')}
          </p>
          {devices.length === 0 ? (
            <p className="rounded-lg border border-dashed py-6 text-center text-xs text-muted-foreground">
              {t('notifications.devicesEmpty')}
            </p>
          ) : (
            devices.map((dev) => (
              <div
                key={dev.deviceId}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2.5 text-sm"
                data-testid={`push-device-${dev.deviceId}`}
              >
                <div className="min-w-0 flex-1 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <Smartphone className="size-4 shrink-0 text-primary" />
                    <span className="truncate font-medium">
                      {dev.label || dev.platform || dev.channel}
                    </span>
                    <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] uppercase text-muted-foreground">
                      {dev.channel}
                    </span>
                  </div>
                  <p className="truncate text-[11px] text-muted-foreground">
                    {dev.endpoint}
                    {dev.lastUsedAt
                      ? ` · ${formatRelativeTime(dev.lastUsedAt, i18n.language)}`
                      : ''}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 gap-1 text-xs"
                    disabled={testingDeviceId === dev.deviceId}
                    onClick={() => void handleTestDevice(dev)}
                    data-testid={`push-device-test-${dev.deviceId}`}
                  >
                    {testingDeviceId === dev.deviceId ? (
                      <Loader2 className="size-3 animate-spin" />
                    ) : (
                      <Send className="size-3" />
                    )}
                    <span>{t('notifications.sendTestPush')}</span>
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 text-xs text-destructive hover:text-destructive"
                    onClick={() => setRemoveTarget(dev)}
                    data-testid={`push-device-remove-${dev.deviceId}`}
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      <AlertDialog
        open={removeTarget !== null}
        onOpenChange={(o) => !o && setRemoveTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('notifications.removeDeviceConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('notifications.removeDeviceConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => removeTarget && void handleRemoveDevice(removeTarget)}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
