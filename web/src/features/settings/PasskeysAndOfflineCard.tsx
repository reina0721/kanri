import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as passkeysAPI from '@/lib/api/passkeys'
import type { PasskeyCredential } from '@/lib/api/passkeys'
import * as offlineCache from '@/lib/offlineCache'
import type { OfflineDocumentRecord } from '@/lib/offlineCache'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Fingerprint, HardDrive, Loader2, Plus, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export function PasskeysCard() {
  const { t } = useTranslation('kanri')
  const passkeysEnabled = useSiteConfigStore((s) => Boolean(s.config.auth.passkeysEnabled))

  const [creds, setCreds] = useState<PasskeyCredential[]>([])
  const [loading, setLoading] = useState(false)
  const [name, setName] = useState('')
  const [enrolling, setEnrolling] = useState(false)
  const [deletingId, setDeletingId] = useState<string | null>(null)

  const load = useCallback(async () => {
    if (!passkeysEnabled) return
    setLoading(true)
    try {
      const items = await passkeysAPI.listMyPasskeys()
      setCreds(items)
    } catch {
      // Ignore if endpoint unavailable
    } finally {
      setLoading(false)
    }
  }, [passkeysEnabled])

  useEffect(() => {
    void load()
  }, [load])

  if (!passkeysEnabled) return null

  const supported = passkeysAPI.isPasskeySupported()

  const handleEnroll = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!supported) {
      toast.error(t('passkeys.unsupported'))
      return
    }
    setEnrolling(true)
    try {
      const created = await passkeysAPI.registerPasskey(name.trim() || 'My Passkey')
      setCreds((prev) => [created, ...prev])
      setName('')
      toast.success(t('passkeys.registeredToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('passkeys.registerFailed')).message)
    } finally {
      setEnrolling(false)
    }
  }

  const handleDelete = async (credId: string) => {
    setDeletingId(credId)
    try {
      await passkeysAPI.deleteMyPasskey(credId)
      setCreds((prev) => prev.filter((c) => c.credentialId !== credId))
      toast.success(t('passkeys.deletedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeletingId(null)
    }
  }

  return (
    <div className="space-y-4 rounded-xl border bg-card p-6" data-testid="settings-passkeys-card">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h3 className="flex items-center gap-2 font-semibold">
            <Fingerprint className="size-4 text-primary" />
            <span>{t('passkeys.title')}</span>
          </h3>
          <p className="mt-0.5 text-xs text-muted-foreground">{t('passkeys.desc')}</p>
        </div>
      </div>

      <form onSubmit={(e) => void handleEnroll(e)} className="flex flex-wrap items-end gap-2">
        <div className="min-w-[200px] flex-1 space-y-1">
          <Label htmlFor="passkey-name-input" className="text-xs">
            {t('passkeys.nameLabel')}
          </Label>
          <Input
            id="passkey-name-input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t('passkeys.namePlaceholder')}
            data-testid="passkey-name-input"
          />
        </div>
        <Button
          type="submit"
          size="sm"
          disabled={enrolling || !supported}
          data-testid="passkey-enroll-btn"
        >
          {enrolling ? (
            <Loader2 className="mr-1.5 size-3.5 animate-spin" />
          ) : (
            <Plus className="mr-1.5 size-3.5" />
          )}
          {t('passkeys.enrollBtn')}
        </Button>
      </form>

      {!supported && (
        <p className="text-xs text-amber-700 dark:text-amber-300">{t('passkeys.unsupported')}</p>
      )}

      {loading ? (
        <div className="flex justify-center py-4">
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        </div>
      ) : creds.length === 0 ? (
        <p className="py-2 text-xs text-muted-foreground">{t('passkeys.empty')}</p>
      ) : (
        <div className="space-y-2">
          {creds.map((c) => (
            <div
              key={c.credentialId}
              className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
              data-testid={`passkey-row-${c.credentialId}`}
            >
              <div className="min-w-0">
                <div className="truncate font-medium">{c.name || c.credentialId.slice(0, 12)}</div>
                <div className="text-[11px] text-muted-foreground">
                  {new Date(c.createdAt).toLocaleString()}
                </div>
              </div>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 text-destructive"
                disabled={deletingId === c.credentialId}
                onClick={() => void handleDelete(c.credentialId)}
                aria-label={t('common.delete')}
                data-testid={`passkey-delete-${c.credentialId}`}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

export function OfflineCacheCard() {
  const { t } = useTranslation('kanri')
  const enabled = useSiteConfigStore((s) => Boolean(s.config.features.mobileOfflineCacheEnabled))
  const [docs, setDocs] = useState<OfflineDocumentRecord[]>([])

  const load = useCallback(async () => {
    const items = await offlineCache.listOfflineDocuments()
    setDocs(items)
  }, [])

  useEffect(() => {
    if (enabled) void load()
  }, [enabled, load])

  if (!enabled) return null

  const handleClear = async () => {
    await offlineCache.clearOfflineCache()
    setDocs([])
    toast.success(t('pwa.cacheCleared'))
  }

  return (
    <div className="space-y-3 rounded-xl border bg-card p-6" data-testid="settings-offline-cache-card">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h3 className="flex items-center gap-2 font-semibold">
            <HardDrive className="size-4 text-primary" />
            <span>{t('pwa.offlineCacheTitle')}</span>
          </h3>
          <p className="mt-0.5 text-xs text-muted-foreground">{t('pwa.offlineCacheDesc')}</p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={docs.length === 0}
          onClick={() => void handleClear()}
          data-testid="pwa-clear-cache-btn"
        >
          <Trash2 className="mr-1.5 size-3.5" />
          {t('pwa.clearCacheBtn')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('pwa.cachedCount', { count: docs.length })}
      </p>
    </div>
  )
}
