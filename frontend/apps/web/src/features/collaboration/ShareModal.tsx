'use client'

import './i18n'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { QRCodeSVG } from 'qrcode.react'
import {
  Copy,
  Download,
  Eye,
  EyeOff,
  Link2,
  Loader2,
  Lock,
  QrCode,
  Share2,
  Trash2,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { mapApiError } from '@/lib/api/errors'
import { copyTextToClipboard, formatDateTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { createShareLink, listSpaceShares, revokeShareLink } from './api'
import { hasCapability, type ShareLink, type SpaceNode } from './types'

export interface ShareModalProps {
  spaceId: string
  node: SpaceNode | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

function resolveShareUrl(publicBase: string, token: string): string {
  const path = `/share/${encodeURIComponent(token)}`
  if (publicBase && /^https?:\/\//i.test(publicBase)) {
    return `${publicBase.replace(/\/+$/, '')}${path}`
  }
  if (typeof window !== 'undefined') {
    return `${window.location.origin}${path}`
  }
  return path
}

export function ShareModal({ spaceId, node, open, onOpenChange }: ShareModalProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig, publicUrl } = useBootstrap()
  const portalCfg = siteConfig.portal

  const allowPublicShares = portalCfg.allowPublicShares ?? true
  const defaultExpiryDays = portalCfg.shareDefaultExpiryDays ?? 7
  const canDownloadNode = node
    ? !node.effectiveCapabilities ||
      node.effectiveCapabilities.length === 0 ||
      hasCapability(node.effectiveCapabilities, 'download')
    : true

  const [mode, setMode] = useState<'preview_only' | 'preview_and_download'>('preview_only')
  const [accessScope, setAccessScope] = useState<'internal' | 'public'>('internal')
  const [expiryDays, setExpiryDays] = useState<string>(String(defaultExpiryDays))
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [maxViews, setMaxViews] = useState('0')
  const [creating, setCreating] = useState(false)
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [sessionTokens, setSessionTokens] = useState<Record<string, string>>({})
  const [selectedQrToken, setSelectedQrToken] = useState<string | null>(null)
  const [links, setLinks] = useState<ShareLink[]>([])
  const [loading, setLoading] = useState(false)
  const qrContainerRef = useRef<HTMLDivElement | null>(null)

  const activeQrToken = selectedQrToken || createdToken
  const activeShareUrl = activeQrToken ? resolveShareUrl(publicUrl, activeQrToken) : ''

  useEffect(() => {
    if (!allowPublicShares && accessScope === 'public') setAccessScope('internal')
  }, [allowPublicShares, accessScope])

  useEffect(() => {
    if (!canDownloadNode && mode === 'preview_and_download') setMode('preview_only')
  }, [canDownloadNode, mode])

  useEffect(() => {
    if (open) {
      setExpiryDays(String(defaultExpiryDays))
    }
  }, [open, defaultExpiryDays])

  const nodeId = node?.nodeId

  const loadShares = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const list = await listSpaceShares(spaceId, nodeId)
      setLinks(nodeId ? list.filter((l) => l.nodeId === nodeId) : list)
    } catch {
      setLinks([])
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, nodeId])

  useEffect(() => {
    setCreatedToken(null)
    setSelectedQrToken(null)
    setShowPassword(false)
    void loadShares()
  }, [loadShares])

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node || creating) return
    setCreating(true)
    try {
      const days = Number(expiryDays)
      const expiresAt =
        days > 0 ? new Date(Date.now() + days * 86_400_000).toISOString() : undefined
      const parsedMaxViews = Number.parseInt(maxViews, 10)
      const created = await createShareLink(spaceId, {
        nodeId: node.nodeId,
        mode: canDownloadNode ? mode : 'preview_only',
        accessScope: allowPublicShares ? accessScope : 'internal',
        password: password.trim() || undefined,
        expiresAt,
        maxViews: Number.isFinite(parsedMaxViews) && parsedMaxViews > 0 ? parsedMaxViews : undefined,
      })
      if (created.token) {
        setCreatedToken(created.token)
        setSelectedQrToken(created.token)
        if (created.shareId) {
          setSessionTokens((prev) => ({ ...prev, [created.shareId]: created.token! }))
        }
      }
      setPassword('')
      await loadShares()
      void queryClient.invalidateQueries({ queryKey: ['me', 'shares'] })
      void queryClient.invalidateQueries({ queryKey: ['space-shares', spaceId] })
      toast.success(t('share.createdBanner'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  const handleRevoke = async (shareId: string) => {
    try {
      await revokeShareLink(spaceId, shareId)
      const revokedLink = links.find((l) => l.shareId === shareId)
      const revokedTok = revokedLink?.token || sessionTokens[shareId]
      setLinks((prev) => prev.filter((l) => l.shareId !== shareId))
      if (revokedTok) {
        if (createdToken === revokedTok) setCreatedToken(null)
        if (selectedQrToken === revokedTok) setSelectedQrToken(null)
      }
      setSessionTokens((prev) => {
        if (!(shareId in prev)) return prev
        const next = { ...prev }
        delete next[shareId]
        return next
      })
      void queryClient.invalidateQueries({ queryKey: ['me', 'shares'] })
      void queryClient.invalidateQueries({ queryKey: ['space-shares', spaceId] })
      toast.success(t('share.revoked'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleCopy = (url: string) => {
    copyTextToClipboard(url)
    toast.success(t('share.linkCopied'))
  }

  const handleDownloadQrSvg = () => {
    const svg = qrContainerRef.current?.querySelector('svg')
    if (!svg) return
    const serialized = new XMLSerializer().serializeToString(svg)
    const blob = new Blob([serialized], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${(node?.name || 'share').replace(/[^\w.-]+/g, '_')}-qr.svg`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-lg"
        data-testid="share-modal"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 pr-6">
            <Share2 className="size-5 text-primary" />
            <span className="truncate">
              {t('share.title')}
              {node ? ` · ${node.name}` : ''}
            </span>
          </DialogTitle>
        </DialogHeader>

        {/* Create Controlled Share Form */}
        <form
          onSubmit={(e) => void handleCreate(e)}
          className="space-y-3 rounded-xl border bg-muted/20 p-4 text-xs"
        >
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label className="text-xs">{t('share.modeLabel')}</Label>
              <select
                value={mode}
                onChange={(e) => setMode(e.target.value as 'preview_only' | 'preview_and_download')}
                className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                data-testid="share-mode-select"
              >
                <option value="preview_only">{t('share.modePreviewOnly')}</option>
                {canDownloadNode && (
                  <option value="preview_and_download">{t('share.modePreviewDownload')}</option>
                )}
              </select>
              {!canDownloadNode && (
                <p className="text-[11px] text-muted-foreground">{t('share.noDownloadPermHint')}</p>
              )}
            </div>

            <div className="space-y-1">
              <Label className="text-xs">{t('share.scopeLabel')}</Label>
              <select
                value={accessScope}
                onChange={(e) => setAccessScope(e.target.value as 'internal' | 'public')}
                className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                data-testid="share-scope-select"
              >
                <option value="internal">{t('share.scopeAuthenticated')}</option>
                {allowPublicShares && <option value="public">{t('share.scopePublic')}</option>}
              </select>
              {!allowPublicShares && (
                <p className="text-[11px] text-muted-foreground">{t('share.publicDisabledHint')}</p>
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
                data-testid="share-expiry-select"
              >
                {![0, 1, 7, 30].includes(defaultExpiryDays) && (
                  <option value={defaultExpiryDays}>{defaultExpiryDays}d</option>
                )}
                <option value="1">{t('share.expiry1d')}</option>
                <option value="7">{t('share.expiry7d')}</option>
                <option value="30">{t('share.expiry30d')}</option>
                <option value="0">{t('share.expiryNever')}</option>
              </select>
            </div>

            <div className="space-y-1">
              <Label className="text-xs">{t('share.passwordLabel')}</Label>
              <div className="relative">
                <Input
                  type={showPassword ? 'text' : 'password'}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="h-9 pr-8 text-xs"
                  data-testid="share-password-input"
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((prev) => !prev)}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  aria-label={showPassword ? t('share.hidePassword') : t('share.showPassword')}
                  data-testid="share-password-toggle"
                >
                  {showPassword ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                </button>
              </div>
            </div>

            <div className="space-y-1">
              <Label className="text-xs">{t('share.maxViewsLabel')}</Label>
              <Input
                type="number"
                min={0}
                value={maxViews}
                onChange={(e) => setMaxViews(e.target.value)}
                title={t('share.maxViewsUnlimitedHint')}
                className="h-9 text-xs tabular-nums"
                data-testid="share-max-views-input"
              />
            </div>
          </div>

          <Button
            type="submit"
            size="sm"
            disabled={creating || !node}
            className="w-full gap-1.5"
            data-testid="share-create-btn"
          >
            {creating ? <Loader2 className="size-3.5 animate-spin" /> : <Link2 className="size-3.5" />}
            <span>{t('share.createButton')}</span>
          </Button>
        </form>

        {/* Created Link & QR Code Card */}
        {activeQrToken && activeShareUrl && (
          <div
            className="space-y-3 rounded-xl border border-primary/30 bg-primary/[0.04] p-4 text-xs"
            data-testid="share-created-panel"
          >
            <div className="flex items-center gap-2">
              <Input readOnly value={activeShareUrl} className="h-8 flex-1 bg-background font-mono text-[11px]" />
              <Button
                type="button"
                size="sm"
                className="h-8 gap-1.5 shrink-0"
                onClick={() => handleCopy(activeShareUrl)}
                data-testid="share-copy-created-btn"
              >
                <Copy className="size-3.5" />
                <span>{t('common.copyLink')}</span>
              </Button>
            </div>

            <div className="flex flex-col items-center gap-2 rounded-lg border bg-background p-3 sm:flex-row sm:items-center sm:justify-between">
              <div className="flex items-center gap-3">
                <div
                  ref={qrContainerRef}
                  className="rounded-lg border bg-white p-2"
                  data-testid="share-qr-svg"
                >
                  <QRCodeSVG value={activeShareUrl} size={96} includeMargin={false} />
                </div>
                <div className="space-y-1">
                  <p className="font-semibold text-foreground">{t('share.qrTitle')}</p>
                  <p className="max-w-[200px] text-[11px] text-muted-foreground">
                    {t('share.qrModalHint')}
                  </p>
                </div>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-8 gap-1.5 text-xs"
                onClick={handleDownloadQrSvg}
                data-testid="share-download-qr-btn"
              >
                <Download className="size-3.5" />
                <span>{t('share.downloadQrSvg')}</span>
              </Button>
            </div>
          </div>
        )}

        {/* Active Links List */}
        <div className="space-y-2 text-xs">
          <p className="font-semibold text-foreground">
            {t('share.activeLinks')} ({links.length})
          </p>

          {loading ? (
            <div className="flex justify-center py-6">
              <Loader2 className="size-4 animate-spin text-muted-foreground" />
            </div>
          ) : links.length === 0 ? (
            <p className="rounded-lg border border-dashed py-6 text-center text-muted-foreground">
              {t('common.empty')}
            </p>
          ) : (
            <div className="max-h-56 space-y-2 overflow-y-auto pr-1">
              {links.map((link) => {
                const tok = link.token || sessionTokens[link.shareId]
                return (
                  <div
                    key={link.shareId}
                    className="flex items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2"
                    data-testid={`share-link-row-${link.shareId}`}
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium text-foreground">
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
                        ·{' '}
                        <span className="tabular-nums">
                          {t('share.viewsCount', { count: link.viewCount ?? 0 })}
                          {link.maxViews ? ` / ${link.maxViews}` : ''}
                        </span>
                        {link.expiresAt
                          ? ` · ${formatDateTime(link.expiresAt, i18n.language)}`
                          : ''}
                      </p>
                    </div>

                    <div className="flex shrink-0 items-center gap-1">
                      {tok && (
                        <>
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            className="size-7"
                            onClick={() => handleCopy(resolveShareUrl(publicUrl, tok))}
                            aria-label={t('common.copyLink')}
                          >
                            <Copy className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            className="size-7"
                            onClick={() => setSelectedQrToken(tok)}
                            aria-label={t('share.showQr')}
                          >
                            <QrCode className="size-3.5" />
                          </Button>
                        </>
                      )}
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 gap-1 px-2 text-destructive hover:text-destructive"
                        onClick={() => void handleRevoke(link.shareId)}
                      >
                        <Trash2 className="size-3.5" />
                        <span>{t('share.revoke')}</span>
                      </Button>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
