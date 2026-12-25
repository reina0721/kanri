import { ShareAttachmentPicker } from './ShareAttachmentPicker'
import { isMarkdownFile } from '@/lib/capabilities'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { isConflictError, mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type { AttachmentCandidate, ShareLink, SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { copyTextToClipboard } from '@/lib/clipboard'
import { BASE_PATH } from '@/lib/config'
import { formatDateTime } from '@/lib/dateLocale'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { triggerBlobDownload } from '@/lib/documentExport'
import { Copy, Download, Eye, EyeOff, Link2, Loader2, Lock, QrCode, Share2, Trash2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface ShareModalProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  onClose: () => void
}

function publicShareUrl(baseUrl: string | undefined, sharePath: string): string {
  if (!baseUrl || !URL.canParse(baseUrl)) return ''
  const base = new URL(baseUrl)
  if (base.protocol !== 'http:' && base.protocol !== 'https:') return ''
  return base.origin + base.pathname.replace(/\/+$/, '') + sharePath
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
  const [showPassword, setShowPassword] = useState(false)
  const [maxViews, setMaxViews] = useState('0')
  const [creating, setCreating] = useState(false)
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [sessionTokens, setSessionTokens] = useState<Record<string, string>>({})
  const [selectedQrToken, setSelectedQrToken] = useState<string | null>(null)
  const qrContainerRef = useRef<HTMLDivElement>(null)
  const activeQrToken = selectedQrToken || createdToken
  const sharePath = createdToken ? '/share/' + encodeURIComponent(createdToken) : ''
  const currentUrl = window.location.origin + BASE_PATH + sharePath
  const deploymentUrl = document.querySelector<HTMLMetaElement>(
    'meta[name="kanri-web-url"]',
  )?.content
  const publicUrl = publicShareUrl(publicBaseUrl || deploymentUrl || '', sharePath)
  const qrSharePath = activeQrToken ? '/share/' + encodeURIComponent(activeQrToken) : ''
  const qrCurrentUrl = window.location.origin + BASE_PATH + qrSharePath
  const qrPublicUrl = publicShareUrl(publicBaseUrl || deploymentUrl || '', qrSharePath)
  const qrTargetUrl = qrPublicUrl || qrCurrentUrl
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

  const [candidates, setCandidates] = useState<{ versionNo: number; items: AttachmentCandidate[] }>()
  const [selected, setSelected] = useState<string[]>([])
  const [editing, setEditing] = useState<{ link: ShareLink; ids: string[] }>()
  const [saving, setSaving] = useState(false)
  const [candidateRefresh, setCandidateRefresh] = useState(0)
  const [candidateError, setCandidateError] = useState('')
  const canSelect = Boolean(node?.kind === 'file' && isMarkdownFile(node.name, node.mimeType) && portalCfg.allowShareAttachments)
  useEffect(() => {
    let current = true
    setCandidates(undefined)
    setSelected([])
    setEditing(undefined)
    setCandidateError('')
    if (open && node && canSelect) {
      sharesAPI.getShareAttachmentCandidates(spaceId, node.nodeId)
        .then(result => { if (current) setCandidates(result) })
        .catch(err => { if (current) setCandidateError(mapApiError(err).message) })
    }
    return () => { current = false }
  }, [open, node, spaceId, canSelect, candidateRefresh])

  useEffect(() => {
    if (mode === 'preview_and_download' && candidates) {
      setSelected(ids => ids.filter(id => candidates.items.some(item => item.nodeId === id && item.canDownload)))
    }
  }, [mode, candidates])

  const loadShares = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const list = await sharesAPI.listSpaceShares(spaceId, node?.nodeId)
      setLinks(node ? list.filter((l) => l.nodeId === node.nodeId) : list)
    } catch {
      setLinks([])
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, node])

  useEffect(() => {
    setCreatedToken(null)
    setSelectedQrToken(null)
    setShowPassword(false)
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
        ...(canSelect && candidates && selected.length ? {
          attachmentNodeIds: selected,
          documentVersionNo: candidates.versionNo,
        } : {}),
        mode: canDownloadNode ? mode : 'preview_only',
        accessScope: allowPublicShares ? accessScope : 'internal',
        password: password.trim() || undefined,
        expiresAt,
        maxViews: Number(maxViews) > 0 ? Number(maxViews) : undefined,
      })
      setCreatedToken(created.token || null)
      setSelectedQrToken(created.token || null)
      if (created.token && created.shareId) {
        setSessionTokens((prev) => ({ ...prev, [created.shareId]: created.token! }))
      }
      setPassword('')
      setSelected([])
      await loadShares()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      if (isConflictError(err)) setCandidateRefresh(n => n + 1)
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
    const ok = await copyTextToClipboard(txt)
    if (ok) {
      toast.success(t('common.copied'))
    } else {
      toast.error(t('common.unknownError'))
    }
  }

  const handleDownloadQrSvg = () => {
    const svg = qrContainerRef.current?.querySelector('svg')
    if (!svg) return
    const serialized = new XMLSerializer().serializeToString(svg)
    const blob = new Blob([serialized], { type: 'image/svg+xml;charset=utf-8' })
    const safeName = (node?.name || 'share').replace(/[^\w.-]+/g, '_')
    triggerBlobDownload(blob, `${safeName}-qr.svg`)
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

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3 sm:items-end">
            <div className="min-w-0 space-y-1">
              <Label className="block truncate text-xs">{t('share.expiryLabel')}</Label>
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
            <div className="min-w-0 space-y-1">
              <Label className="block truncate text-xs">{t('share.passwordLabel')}</Label>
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
            <div className="min-w-0 space-y-1">
              <Label className="block truncate text-xs" title={t('share.maxViewsLabel')}>
                {t('share.maxViewsLabel')}
              </Label>
              <Input
                type="number"
                min="0"
                placeholder="0"
                value={maxViews}
                onChange={(e) => setMaxViews(e.target.value)}
                className="h-9 text-xs"
              />
            </div>
          </div>

          {canSelect && candidateError && <p role="alert">{candidateError}</p>}
          {canSelect && Boolean(candidates?.items.length) && <ShareAttachmentPicker items={candidates!.items}
            selected={selected} onChange={setSelected} requireDownload={mode === 'preview_and_download'} allowAdd />}

          <Button type="submit" size="sm" disabled={creating} className="w-full gap-1.5">
            <Link2 className="size-3.5" />
            <span>{creating ? t('common.saving') : t('share.createButton')}</span>
          </Button>
        </form>

        {createdToken && (
          <div className="min-w-0 space-y-2.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
            <p className="font-medium text-emerald-800 dark:text-emerald-200">
              {t('share.createdBanner')}
            </p>
            {(publicUrl && publicUrl !== currentUrl
              ? [{ url: currentUrl, label: t('share.currentEntry') }, { url: publicUrl, label: t('share.publicEntry') }]
              : [{ url: currentUrl, label: t('share.currentEntry') }]
            ).map(({ url, label }) => (
              <div key={url} className="min-w-0 space-y-1">
                <span>{label}</span>
                <div className="flex min-w-0 items-center gap-2">
                  <Input readOnly aria-label={label} value={url} className="h-8 min-w-0 flex-1 bg-background text-xs font-mono" />
                  <Button type="button" size="sm" variant="outline" className="h-8 shrink-0 gap-1" aria-label={t('common.copyLink') + ' · ' + label} onClick={() => void copyText(url)}>
                    <Copy className="size-3.5" /><span>{t('common.copyLink')}</span>
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        {activeQrToken && (
          <div
            className="flex min-w-0 flex-col items-center gap-2.5 rounded-lg border bg-card p-3 sm:flex-row sm:justify-between"
            data-testid="share-qr-panel"
          >
            <div className="flex min-w-0 items-center gap-3">
              <div
                ref={qrContainerRef}
                className="shrink-0 rounded-md border bg-white p-1.5"
                data-testid="share-qr-svg-wrap"
              >
                <QRCodeSVG value={qrTargetUrl} size={96} includeMargin />
              </div>
              <div className="min-w-0 space-y-1 text-xs">
                <p className="font-medium">{t('share.qrTitle')}</p>
                <p className="max-w-[200px] truncate font-mono text-[11px] text-muted-foreground">
                  {qrTargetUrl}
                </p>
              </div>
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 shrink-0"
              onClick={handleDownloadQrSvg}
              data-testid="share-qr-download-btn"
            >
              <Download className="size-3.5" />
              <span>{t('share.downloadQrSvg')}</span>
            </Button>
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
                  <div className="flex items-center gap-1 shrink-0">
                    {(link.token || sessionTokens[link.shareId]) && (
                      <>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-7 px-2"
                          onClick={() => {
                            const tok = link.token || sessionTokens[link.shareId]
                            const sharePath = `${BASE_PATH}/share/${encodeURIComponent(tok)}`
                            void copyText(`${window.location.origin}${sharePath}`)
                          }}
                          aria-label={t('common.copyLink')}
                          data-testid={`share-link-copy-${link.shareId}`}
                        >
                          <Copy className="size-3.5" />
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-7 px-2"
                          onClick={() => setSelectedQrToken(link.token || sessionTokens[link.shareId])}
                          aria-label={t('share.showQr')}
                          data-testid={`share-link-qr-${link.shareId}`}
                        >
                          <QrCode className="size-3.5" />
                        </Button>
                      </>
                    )}
                    {(canSelect || Boolean(link.attachmentNodeIds?.length)) && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setEditing({ link, ids: link.attachmentNodeIds ?? [] })}
                      >
                        {t('share.attachments')}
                      </Button>
                    )}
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
                </div>
              ))}
            </div>
          )}
        </div>
        {editing && <div className="space-y-2 rounded-lg border p-3">
          <ShareAttachmentPicker items={candidates?.items ?? []} selected={editing.ids}
            onChange={ids => setEditing({ ...editing, ids })}
            requireDownload={editing.link.mode === 'preview_and_download'} allowAdd={canSelect} />
          <Button type="button" size="sm" disabled={saving} onClick={async () => {
            setSaving(true)
            try {
              await sharesAPI.updateShareAttachments(spaceId, editing.link.shareId, {
                expectedRevision: editing.link.revision ?? 0,
                attachmentNodeIds: editing.ids,
                documentVersionNo: candidates?.versionNo ?? node?.currentVersionNo ?? 0,
              })
              setEditing(undefined)
              await loadShares()
            } catch (err) {
              toast.error(mapApiError(err).message)
              if (isConflictError(err)) setCandidateRefresh(n => n + 1)
              await loadShares()
              setEditing(undefined)
            } finally { setSaving(false) }
          }}>{t('common.save')}</Button>
        </div>}
      </DialogContent>
    </Dialog>
  )
}
