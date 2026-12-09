import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type { ShareLink, SpaceNode } from '@/lib/api/types'
import { hasCapability } from '@/lib/capabilities'
import { BASE_PATH } from '@/lib/config'
import { formatDateTime } from '@/lib/dateLocale'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Copy, Link2, Loader2, Lock, Share2, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface ShareModalProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  onClose: () => void
}

export function ShareModal({ open, spaceId, node, onClose }: ShareModalProps) {
  const { t, i18n } = useTranslation('kanri')
  const publicBaseUrl = useSiteConfigStore((s) => s.config.publicBaseUrl)
  const portalCfg = useSiteConfigStore((s) => s.config.portal)

  const allowPublicShares = portalCfg.allowPublicShares
  const defaultExpiryDays = portalCfg.shareDefaultExpiryDays
  const canDownloadNode = node
    ? hasCapability(node.effectiveCapabilities, 'download')
    : true

  const [mode, setMode] = useState<'preview_only' | 'preview_and_download'>('preview_only')
  const [accessScope, setAccessScope] = useState<'internal' | 'public'>('internal')
  const [expiryDays, setExpiryDays] = useState<string>(String(defaultExpiryDays))
  const [password, setPassword] = useState('')
  const [maxViews, setMaxViews] = useState('0')
  const [creating, setCreating] = useState(false)
  const [createdUrl, setCreatedUrl] = useState<string | null>(null)
  const [links, setLinks] = useState<ShareLink[]>([])
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    if (!allowPublicShares && accessScope === 'public') {
      setAccessScope('internal')
    }
  }, [allowPublicShares, accessScope])

  useEffect(() => {
    if (!canDownloadNode && mode === 'preview_and_download') {
      setMode('preview_only')
    }
  }, [canDownloadNode, mode])

  useEffect(() => {
    if (open) {
      setExpiryDays(String(defaultExpiryDays))
    }
  }, [open, defaultExpiryDays])

  const loadShares = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const list = await sharesAPI.listSpaceShares(spaceId)
      setLinks(node ? list.filter((l) => l.nodeId === node.nodeId) : list)
    } catch {
      setLinks([])
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, node])

  useEffect(() => {
    setCreatedUrl(null)
    void loadShares()
  }, [loadShares])

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node) return
    setCreating(true)
    try {
      const days = Number(expiryDays)
      const expiresAt =
        days > 0 ? new Date(Date.now() + days * 86400_000).toISOString() : undefined
      const created = await sharesAPI.createShareLink(spaceId, {
        nodeId: node.nodeId,
        mode: canDownloadNode ? mode : 'preview_only',
        accessScope: allowPublicShares ? accessScope : 'internal',
        password: password.trim() || undefined,
        expiresAt,
        maxViews: Number(maxViews) > 0 ? Number(maxViews) : undefined,
      })
      if (created.token) {
        const base = publicBaseUrl?.trim().replace(/\/+$/, '') || window.location.origin + BASE_PATH
        setCreatedUrl(`${base}/share/${encodeURIComponent(created.token)}`)
      }
      setPassword('')
      await loadShares()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  const handleRevoke = async (shareId: string) => {
    try {
      await sharesAPI.revokeShareLink(spaceId, shareId)
      setLinks((prev) => prev.filter((l) => l.shareId !== shareId))
      toast.success(t('share.revoked'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const copyText = async (txt: string) => {
    try {
      await navigator.clipboard.writeText(txt)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('common.unknownError'))
    }
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Share2 className="size-5 text-primary" />
            <span className="truncate">
              {t('share.title')}
              {node ? ` · ${node.name}` : ''}
            </span>
          </DialogTitle>
        </DialogHeader>

        <form
          onSubmit={(e) => void handleCreate(e)}
          className="space-y-3 rounded-xl border bg-muted-surface/20 p-4"
        >
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label className="text-xs">{t('share.modeLabel')}</Label>
              <select
                value={mode}
                onChange={(e) =>
                  setMode(e.target.value as 'preview_only' | 'preview_and_download')
                }
                className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
              >
                <option value="preview_only">{t('share.modePreviewOnly')}</option>
                {canDownloadNode && (
                  <option value="preview_and_download">{t('share.modePreviewDownload')}</option>
                )}
              </select>
              {!canDownloadNode && (
                <p className="text-[11px] text-muted-foreground">
                  {t('share.noDownloadPermHint')}
                </p>
              )}
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('share.scopeLabel')}</Label>
              <select
                value={accessScope}
                onChange={(e) => setAccessScope(e.target.value as 'internal' | 'public')}
                className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
              >
                <option value="internal">{t('share.scopeAuthenticated')}</option>
                {allowPublicShares && (
                  <option value="public">{t('share.scopePublic')}</option>
                )}
              </select>
              {!allowPublicShares && (
                <p className="text-[11px] text-muted-foreground">
                  {t('share.publicDisabledHint')}
                </p>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label className="text-xs">{t('share.expiryLabel')}</Label>
              <select
                value={expiryDays}
                onChange={(e) => setExpiryDays(e.target.value)}
                className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
              >
                {![0, 1, 7, 30].includes(defaultExpiryDays) && (
                  <option value={defaultExpiryDays}>
                    {new Intl.NumberFormat(i18n.language, { style: 'unit', unit: 'day', unitDisplay: 'long' }).format(defaultExpiryDays)}
                  </option>
                )}
                <option value="1">{t('share.expiry1d')}</option>
                <option value="7">{t('share.expiry7d')}</option>
                <option value="30">{t('share.expiry30d')}</option>
                <option value="0">{t('share.expiryNever')}</option>
              </select>
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('share.passwordLabel')}</Label>
              <Input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="h-9 text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('share.maxViewsLabel')}</Label>
              <Input
                type="number"
                min="0"
                value={maxViews}
                onChange={(e) => setMaxViews(e.target.value)}
                className="h-9 text-xs"
              />
            </div>
          </div>

          <Button type="submit" size="sm" disabled={creating} className="w-full gap-1.5">
            <Link2 className="size-3.5" />
            <span>{creating ? t('common.saving') : t('share.createButton')}</span>
          </Button>
        </form>

        {createdUrl && (
          <div className="space-y-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
            <p className="font-medium text-emerald-800 dark:text-emerald-200">
              {t('share.createdBanner')}
            </p>
            <div className="flex items-center gap-2">
              <Input readOnly value={createdUrl} className="h-8 bg-background text-xs font-mono" />
              <Button
                size="sm"
                variant="outline"
                className="h-8 gap-1"
                onClick={() => void copyText(createdUrl)}
              >
                <Copy className="size-3.5" />
                <span>{t('common.copyLink')}</span>
              </Button>
            </div>
          </div>
        )}

        <div className="space-y-2">
          <h4 className="text-xs font-semibold text-muted-foreground">{t('share.activeLinks')}</h4>
          {loading ? (
            <div className="flex justify-center py-4">
              <Loader2 className="size-4 animate-spin text-muted-foreground" />
            </div>
          ) : links.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('common.empty')}</p>
          ) : (
            <div className="max-h-48 space-y-1.5 overflow-y-auto custom-scrollbar">
              {links.map((link) => (
                <div
                  key={link.shareId}
                  className="flex items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2 text-xs"
                >
                  <div className="space-y-0.5 min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-medium">
                        {link.mode === 'preview_only'
                          ? t('share.modePreviewOnly')
                          : t('share.modePreviewDownload')}
                      </span>
                      {link.hasPassword && <Lock className="size-3 text-amber-600" />}
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      {link.accessScope === 'public'
                        ? t('share.scopePublic')
                        : t('share.scopeAuthenticated')}{' '}
                      · {t('share.viewsCount', { count: link.viewCount ?? 0 })}
                      {link.expiresAt
                        ? ` · ${formatDateTime(link.expiresAt, i18n.language)}`
                        : ''}
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 gap-1 text-destructive hover:text-destructive shrink-0"
                    onClick={() => void handleRevoke(link.shareId)}
                  >
                    <Trash2 className="size-3.5" />
                    <span>{t('share.revoke')}</span>
                  </Button>
                </div>
              ))}
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
