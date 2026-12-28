'use client'

import { useEffect, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bell, Loader2, Save, ShieldCheck, Smartphone, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import {
  authAPI,
  mapApiError,
  notificationsAPI,
  type NotificationPreferences,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

const MUTABLE_KIND_GROUPS = ['mention', 'comment', 'approval', 'share'] as const
const DIGEST_MODES = ['immediate', 'hourly', 'daily', 'off'] as const

export function NotificationsSettingsTab() {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const prefsQuery = useQuery({
    queryKey: ['me', 'notification-preferences'],
    queryFn: ({ signal }) => notificationsAPI.getNotificationPreferences(signal),
  })

  const devicesQuery = useQuery({
    queryKey: ['me', 'push-devices'],
    queryFn: ({ signal }) => notificationsAPI.listPushDevices(signal),
  })

  const [prefs, setPrefs] = useState<NotificationPreferences>({
    inAppEnabled: true,
    emailEnabled: true,
    pushEnabled: false,
    mutedKinds: [],
    quietHoursEnabled: false,
    quietHoursStart: '22:00',
    quietHoursEnd: '08:00',
    digestMode: 'immediate',
  })
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (prefsQuery.data) {
      setPrefs((prev) => ({
        ...prev,
        ...prefsQuery.data,
        mutedKinds: Array.isArray(prefsQuery.data.mutedKinds) ? prefsQuery.data.mutedKinds : [],
      }))
    }
  }, [prefsQuery.data])

  const toggleMutedKind = (kind: string, muted: boolean) => {
    setPrefs((prev) => {
      const current = Array.isArray(prev.mutedKinds) ? prev.mutedKinds : []
      const next = muted
        ? current.includes(kind)
          ? current
          : [...current, kind]
        : current.filter((k) => k !== kind)
      return { ...prev, mutedKinds: next }
    })
  }

  const handleSave = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const updated = await notificationsAPI.updateNotificationPreferences({
        inAppEnabled: prefs.inAppEnabled,
        emailEnabled: prefs.emailEnabled,
        pushEnabled: prefs.pushEnabled,
        mutedKinds: prefs.mutedKinds,
        quietHoursEnabled: Boolean(prefs.quietHoursEnabled),
        quietHoursStart: prefs.quietHoursStart || undefined,
        quietHoursEnd: prefs.quietHoursEnd || undefined,
        quietHoursTimezone: prefs.quietHoursTimezone || undefined,
        digestMode: prefs.digestMode || 'immediate',
        digestHour: prefs.digestHour,
      })
      setPrefs(updated)
      toast.success(t('notifications.prefsSaved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Bell className="size-4 text-primary" />
            <span>{t('notifications.channelsTitle')}</span>
          </CardTitle>
          <CardDescription>{t('notifications.channelsDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleSave(e)} className="space-y-6">
            <div className="space-y-3">
              {(
                [
                  ['inAppEnabled', 'notifications.channelInApp', 'notifications.channelInAppDesc'],
                  ['emailEnabled', 'notifications.channelEmail', 'notifications.channelEmailDesc'],
                  ['pushEnabled', 'notifications.channelPush', 'notifications.channelPushDesc'],
                ] as const
              ).map(([key, labelKey, descKey]) => (
                <div
                  key={key}
                  className="flex items-center justify-between gap-4 rounded-lg border px-4 py-2.5"
                >
                  <div className="space-y-0.5">
                    <Label htmlFor={`notif-${key}`} className="text-sm">
                      {t(labelKey)}
                    </Label>
                    <p className="text-xs text-muted-foreground">{t(descKey)}</p>
                  </div>
                  <Switch
                    id={`notif-${key}`}
                    checked={Boolean(prefs[key])}
                    onCheckedChange={(v) => setPrefs((prev) => ({ ...prev, [key]: v }))}
                  />
                </div>
              ))}
            </div>

            <div className="space-y-2.5 border-t pt-4">
              <div>
                <p className="text-sm font-medium">{t('notifications.mutedKindsTitle')}</p>
                <p className="text-xs text-muted-foreground">{t('notifications.mutedKindsDesc')}</p>
              </div>
              <div className="grid gap-2.5 sm:grid-cols-2">
                {MUTABLE_KIND_GROUPS.map((kind) => {
                  const isMuted = (prefs.mutedKinds ?? []).includes(kind)
                  return (
                    <div
                      key={kind}
                      className="flex items-center justify-between rounded-lg border px-3.5 py-2.5"
                    >
                      <Label htmlFor={`notif-mute-${kind}`} className="text-sm">
                        {t(`notifications.kindGroups.${kind}`)}
                      </Label>
                      <Switch
                        id={`notif-mute-${kind}`}
                        checked={isMuted}
                        onCheckedChange={(checked) => toggleMutedKind(kind, checked)}
                      />
                    </div>
                  )
                })}
              </div>
            </div>

            <div className="space-y-3 border-t pt-4">
              <div className="flex items-center justify-between gap-4 rounded-lg border px-4 py-2.5">
                <div className="space-y-0.5">
                  <Label htmlFor="notif-quiet-hours" className="text-sm">
                    {t('notifications.quietHoursTitle')}
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {t('notifications.quietHoursDesc')}
                  </p>
                </div>
                <Switch
                  id="notif-quiet-hours"
                  checked={Boolean(prefs.quietHoursEnabled)}
                  onCheckedChange={(v) => setPrefs((prev) => ({ ...prev, quietHoursEnabled: v }))}
                />
              </div>

              {prefs.quietHoursEnabled && (
                <div className="grid max-w-md gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="notif-qh-start" className="text-xs">
                      {t('notifications.quietHoursStart')}
                    </Label>
                    <Input
                      id="notif-qh-start"
                      type="time"
                      value={prefs.quietHoursStart || '22:00'}
                      onChange={(e) =>
                        setPrefs((prev) => ({ ...prev, quietHoursStart: e.target.value }))
                      }
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="notif-qh-end" className="text-xs">
                      {t('notifications.quietHoursEnd')}
                    </Label>
                    <Input
                      id="notif-qh-end"
                      type="time"
                      value={prefs.quietHoursEnd || '08:00'}
                      onChange={(e) =>
                        setPrefs((prev) => ({ ...prev, quietHoursEnd: e.target.value }))
                      }
                    />
                  </div>
                </div>
              )}

              <div className="max-w-xs space-y-1.5">
                <Label htmlFor="notif-digest-mode">{t('notifications.digestModeLabel')}</Label>
                <select
                  id="notif-digest-mode"
                  value={prefs.digestMode || 'immediate'}
                  onChange={(e) =>
                    setPrefs((prev) => ({ ...prev, digestMode: e.target.value }))
                  }
                  className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                >
                  {DIGEST_MODES.map((mode) => (
                    <option key={mode} value={mode}>
                      {t(`notifications.digestModes.${mode}`)}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <Button type="submit" size="sm" disabled={saving}>
              {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
              <span>{t('common.save')}</span>
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Smartphone className="size-4 text-primary" />
            <span>{t('notifications.registeredDevicesTitle')}</span>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {(devicesQuery.data ?? []).length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('notifications.devicesEmpty')}</p>
          ) : (
            (devicesQuery.data ?? []).map((dev) => (
              <div
                key={dev.deviceId}
                className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
              >
                <div className="min-w-0">
                  <p className="truncate font-medium">{dev.label || dev.platform || dev.deviceId}</p>
                  <p className="truncate text-muted-foreground">{dev.endpoint}</p>
                </div>
                <div className="flex gap-1">
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() =>
                      void notificationsAPI
                        .testPushDevice(dev.deviceId)
                        .then((res) => {
                          if (res.delivered === false) {
                            toast.error(res.errorText || res.error || t('notifications.testPushFailed'))
                          } else {
                            toast.success(t('notifications.testPushSuccess'))
                          }
                        })
                        .catch((err) => toast.error(mapApiError(err).message))
                    }
                  >
                    {t('notifications.sendTestPush')}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('common.remove')}
                    onClick={() =>
                      void notificationsAPI
                        .deletePushDevice(dev.deviceId)
                        .then(() => {
                          toast.success(t('notifications.deviceRemoved'))
                          return queryClient.invalidateQueries({ queryKey: ['me', 'push-devices'] })
                        })
                        .catch((err) => toast.error(mapApiError(err).message))
                    }
                  >
                    <Trash2 className="size-3.5 text-destructive" />
                  </Button>
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  )
}

export function UploadRulesTab() {
  const { t } = useTranslation('kanri')
  const { settings, setSettingsLocal } = useBootstrap()
  const spaces = useWorkspaceUiStore((s) => s.spacesCache)

  const initial = settings?.uploadIgnore
  const [preflightMode, setPreflightMode] = useState<'smart' | 'always' | 'silent'>(
    initial?.preflightMode || 'smart',
  )
  const [respectLocal, setRespectLocal] = useState(initial?.respectLocalGitignore ?? true)
  const [respectSpace, setRespectSpace] = useState(initial?.respectSpaceIgnore ?? true)
  const [enabledPresets, setEnabledPresets] = useState<string[] | undefined>(
    initial?.enabledPresets ?? initial?.presets,
  )
  const [globalPatterns, setGlobalPatterns] = useState(
    initial?.globalPatterns ?? '.DS_Store\nThumbs.db\nnode_modules/\n.git/\n*.tmp',
  )
  const [spacePatterns, setSpacePatterns] = useState<Record<string, string>>(
    initial?.spacePatterns ?? {},
  )
  const [selectedSpaceId, setSelectedSpaceId] = useState(spaces[0]?.spaceId ?? '')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    const cfg = settings?.uploadIgnore
    if (!cfg) return
    if (cfg.preflightMode) setPreflightMode(cfg.preflightMode)
    if (typeof cfg.respectLocalGitignore === 'boolean') setRespectLocal(cfg.respectLocalGitignore)
    if (typeof cfg.respectSpaceIgnore === 'boolean') setRespectSpace(cfg.respectSpaceIgnore)
    if (cfg.enabledPresets || cfg.presets) {
      setEnabledPresets(cfg.enabledPresets ?? cfg.presets)
    }
    if (typeof cfg.globalPatterns === 'string') setGlobalPatterns(cfg.globalPatterns)
    if (cfg.spacePatterns) setSpacePatterns(cfg.spacePatterns)
  }, [settings?.uploadIgnore])

  const handleSave = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const updated = await authAPI.patchMySettings({
        uploadIgnore: {
          preflightMode,
          respectLocalGitignore: respectLocal,
          respectSpaceIgnore: respectSpace,
          ...(enabledPresets ? { enabledPresets } : {}),
          globalPatterns,
          spacePatterns,
        },
      })
      setSettingsLocal(updated)
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ShieldCheck className="size-4 text-primary" />
          <span>{t('uploadRules.settingsTitle')}</span>
        </CardTitle>
        <CardDescription>{t('uploadRules.settingsDesc')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void handleSave(e)} className="space-y-5">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="ur-mode">{t('uploadRules.preflightModeLabel')}</Label>
              <select
                id="ur-mode"
                value={preflightMode}
                onChange={(e) => setPreflightMode(e.target.value as 'smart' | 'always' | 'silent')}
                className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
              >
                <option value="smart">{t('uploadRules.preflightModeSmart')}</option>
                <option value="always">{t('uploadRules.preflightModeAlways')}</option>
                <option value="silent">{t('uploadRules.preflightModeSilent')}</option>
              </select>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between rounded-lg border px-3 py-2">
                <Label className="text-xs">{t('uploadRules.respectLocalGitignore')}</Label>
                <Switch checked={respectLocal} onCheckedChange={setRespectLocal} />
              </div>
              <div className="flex items-center justify-between rounded-lg border px-3 py-2">
                <Label className="text-xs">{t('uploadRules.respectSpaceIgnore')}</Label>
                <Switch checked={respectSpace} onCheckedChange={setRespectSpace} />
              </div>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="ur-global">{t('uploadRules.globalPatternsLabel')}</Label>
            <Textarea
              id="ur-global"
              rows={5}
              className="font-mono text-xs"
              value={globalPatterns}
              onChange={(e) => setGlobalPatterns(e.target.value)}
            />
          </div>

          {spaces.length > 0 && (
            <div className="space-y-2 border-t pt-4">
              <div className="flex items-center justify-between gap-2">
                <Label>{t('uploadRules.perSpacePersonalTitle')}</Label>
                <select
                  value={selectedSpaceId}
                  onChange={(e) => setSelectedSpaceId(e.target.value)}
                  className="h-8 rounded-lg border border-input bg-background px-2.5 text-xs"
                >
                  {spaces.map((sp) => (
                    <option key={sp.spaceId} value={sp.spaceId}>
                      {sp.name}
                    </option>
                  ))}
                </select>
              </div>
              {selectedSpaceId && (
                <Textarea
                  rows={4}
                  className="font-mono text-xs"
                  value={spacePatterns[selectedSpaceId] ?? ''}
                  onChange={(e) =>
                    setSpacePatterns((prev) => ({
                      ...prev,
                      [selectedSpaceId]: e.target.value,
                    }))
                  }
                />
              )}
            </div>
          )}

          <div className="flex justify-end">
            <Button type="submit" size="sm" disabled={saving}>
              {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
              <span>{t('common.save')}</span>
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
