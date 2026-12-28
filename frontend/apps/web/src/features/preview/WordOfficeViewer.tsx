'use client'

import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  Download,
  FileDown,
  FileText,
  Info,
  ListTree,
  Loader2,
  Lock,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Wand2,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { nodesAPI } from '@/lib/api'
import { mapApiError } from '@/lib/api/errors'
import type { SpaceNode } from '@/lib/api/types'
import { cn, formatBytes } from '@/lib/utils'
import {
  ClientPreviewSizeError,
  convertDocxBufferToMarkdown,
  fetchBoundedArrayBuffer,
  getClientNativeOfficeEligibility,
  isClientDocxPreviewFormat,
  isFormatAllowedByPolicy,
  sanitizeRenderedOfficeDom,
} from './fileCapabilities'
import { formatConverterEngineLabel, mapOfficeErrorDiagnostic } from './officeDiagnostics'
import { PdfCanvasViewer } from './PdfCanvasViewer'
import type { PreviewArtifactStatus, PreviewOutlineEntry } from './types'
import { useOfficeArtifactPoller } from './useOfficeArtifactPoller'
import { usePreviewSiteConfig } from './usePreviewConfig'
import './i18n'

export interface WordOfficeViewerProps {
  spaceId?: string
  node?: SpaceNode
  filename: string
  mimeType?: string
  sizeBytes?: number
  canDownload: boolean
  canUpgradeToCloudDoc?: boolean
  watermarkEnabled: boolean
  /** Strictly gated raw source URL; never passed to client parser if DLP forbids it. */
  rawStreamUrl?: string
  initialSearchQuery?: string
  getStatus: (signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  triggerRender: (force?: boolean, signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  getDocumentUrl?: (cacheKey?: string) => string
  getPageUrl: (page: number) => string
  onDownload?: () => void
  onExportPdf?: () => void
  exportingPdf?: boolean
  onOpenDocInfo?: () => void
  onArtifactChange?: (artifact: PreviewArtifactStatus | null) => void
  onOutlineChange?: (entries: PreviewOutlineEntry[], numPages: number) => void
  onConvertedToSuite?: (createdNode: SpaceNode) => void
}

interface DocxHeading {
  id: string
  text: string
  level: 1 | 2 | 3
}

function DocxNativeSurface({
  src,
  filename,
  sizeBytes,
  maxFileBytes,
  canDownload,
  disableTextSelection,
  onDownload,
  onFallbackToPdf,
  onOutlineChange,
}: {
  src: string
  filename: string
  sizeBytes?: number
  maxFileBytes: number
  canDownload: boolean
  disableTextSelection: boolean
  onDownload?: () => void
  onFallbackToPdf?: () => void
  onOutlineChange?: (entries: PreviewOutlineEntry[], numPages: number) => void
}) {
  const { t } = useTranslation('kanri')
  const hostRef = useRef<HTMLDivElement | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [oversized, setOversized] = useState<{ actual: number; max: number } | null>(null)
  const [zoom, setZoom] = useState(1)
  const [headings, setHeadings] = useState<DocxHeading[]>([])
  const [showOutline, setShowOutline] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [matchCount, setMatchCount] = useState(0)

  useEffect(() => {
    if (!onOutlineChange) return
    onOutlineChange(
      headings.map((h) => ({
        title: h.text,
        level: h.level,
        onSelect: () => {
          document.getElementById(h.id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
        },
      })),
      0,
    )
  }, [headings, onOutlineChange])

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    setLoading(true)
    setError(null)
    setOversized(null)
    setHeadings([])

    async function renderNative() {
      try {
        const buf = await fetchBoundedArrayBuffer(src, maxFileBytes, ctrl.signal, sizeBytes)
        if (cancelled) return
        const host = hostRef.current
        if (!host) return
        host.replaceChildren()

        const docxMod = await import('docx-preview')
        await docxMod.renderAsync(buf, host, undefined, {
          inWrapper: true,
          ignoreWidth: false,
          ignoreHeight: false,
          breakPages: true,
          renderHeaders: true,
          renderFooters: true,
          renderFootnotes: true,
          renderEndnotes: true,
        })
        if (cancelled) return
        sanitizeRenderedOfficeDom(host)

        const nodes = Array.from(host.querySelectorAll('h1, h2, h3, h4, p[class*="heading"]'))
        const toc: DocxHeading[] = []
        nodes.forEach((el, idx) => {
          const text = (el.textContent || '').trim()
          if (!text) return
          const id = `kanri-docx-h-${idx}`
          el.setAttribute('id', id)
          const tag = el.tagName.toLowerCase()
          const rawLvl = tag.startsWith('h') ? Number(tag[1]) || 1 : 2
          const level = (rawLvl <= 1 ? 1 : rawLvl === 2 ? 2 : 3) as 1 | 2 | 3
          toc.push({ id, text: text.slice(0, 120), level })
        })
        setHeadings(toc)
        setLoading(false)
      } catch (err) {
        if (cancelled || (err instanceof DOMException && err.name === 'AbortError')) return
        if (err instanceof ClientPreviewSizeError) {
          setOversized({ actual: err.actualBytes, max: err.maxBytes })
          setLoading(false)
          return
        }
        setError(err instanceof Error ? err.message : t('viewer.officeRenderFailed'))
        setLoading(false)
      }
    }

    void renderNative()
    return () => {
      cancelled = true
      ctrl.abort()
    }
  }, [src, maxFileBytes, sizeBytes, t])

  // Lightweight text-node search highlight inside rendered docx-preview DOM
  useEffect(() => {
    const host = hostRef.current
    if (!host || loading) return
    const marks = Array.from(host.querySelectorAll('mark[data-kanri-search="1"]'))
    for (const mark of marks) {
      const parent = mark.parentNode
      if (parent) {
        parent.replaceChild(document.createTextNode(mark.textContent || ''), mark)
        parent.normalize()
      }
    }
    const q = searchQuery.trim()
    if (!q) {
      setMatchCount(0)
      return
    }
    const lowerQ = q.toLowerCase()
    const walker = document.createTreeWalker(host, NodeFilter.SHOW_TEXT)
    const matchingNodes: Text[] = []
    let curr = walker.nextNode()
    while (curr) {
      if (curr.nodeValue && curr.nodeValue.toLowerCase().includes(lowerQ)) {
        matchingNodes.push(curr as Text)
      }
      curr = walker.nextNode()
    }
    let count = 0
    for (const textNode of matchingNodes) {
      const value = textNode.nodeValue || ''
      const lowerVal = value.toLowerCase()
      const frag = document.createDocumentFragment()
      let cursor = 0
      let idx = lowerVal.indexOf(lowerQ, cursor)
      while (idx !== -1 && count < 300) {
        if (idx > cursor) frag.appendChild(document.createTextNode(value.slice(cursor, idx)))
        const mark = document.createElement('mark')
        mark.setAttribute('data-kanri-search', '1')
        mark.className = 'rounded bg-amber-300/70 px-0.5 text-black'
        mark.textContent = value.slice(idx, idx + q.length)
        frag.appendChild(mark)
        cursor = idx + q.length
        count += 1
        idx = lowerVal.indexOf(lowerQ, cursor)
      }
      if (cursor < value.length) {
        frag.appendChild(document.createTextNode(value.slice(cursor)))
      }
      textNode.parentNode?.replaceChild(frag, textNode)
    }
    setMatchCount(count)
    host.querySelector('mark[data-kanri-search="1"]')?.scrollIntoView({
      behavior: 'smooth',
      block: 'center',
    })
  }, [searchQuery, loading])

  if (oversized) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
        <FileText className="size-10 text-amber-500/80" />
        <div className="max-w-md space-y-1">
          <p className="text-sm font-medium">{t('viewer.clientFileTooLargeTitle')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.clientFileTooLargeDesc', {
              size: formatBytes(oversized.actual),
              limit: formatBytes(oversized.max),
            })}
          </p>
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          {onFallbackToPdf && (
            <Button size="sm" variant="outline" onClick={onFallbackToPdf}>
              {t('viewer.switchToPdfView')}
            </Button>
          )}
          {canDownload && onDownload && (
            <Button size="sm" onClick={onDownload}>
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-14 text-center">
        <AlertTriangle className="size-8 text-amber-500/80" />
        <p className="max-w-md text-sm text-muted-foreground">{error}</p>
        <div className="flex flex-wrap justify-center gap-2">
          {onFallbackToPdf && (
            <Button size="sm" variant="outline" onClick={onFallbackToPdf}>
              <FileText className="size-3.5" />
              <span>{t('viewer.switchToPdfView')}</span>
            </Button>
          )}
          {canDownload && onDownload && (
            <Button size="sm" onClick={onDownload}>
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  return (
    <div
      className={cn(
        'flex flex-col overflow-hidden rounded-xl border border-border/70 bg-background',
        disableTextSelection && 'select-none',
      )}
      data-testid="docx-native-viewer"
      aria-label={filename}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex items-center gap-2">
          {headings.length > 0 && (
            <Button
              size="sm"
              variant={showOutline ? 'secondary' : 'outline'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setShowOutline((v) => !v)}
            >
              <ListTree className="size-3.5" />
              <span>{t('viewer.outline')}</span>
            </Button>
          )}
          <div className="relative w-48">
            <Search className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('viewer.searchInDocument')}
              className="h-7 pl-7 pr-10 text-xs"
            />
            {searchQuery.trim() && (
              <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 font-mono text-[10px] text-muted-foreground">
                {matchCount}
              </span>
            )}
          </div>
        </div>
        <div className="flex items-center gap-1">
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setZoom((z) => Math.max(0.6, Number((z - 0.1).toFixed(2))))}
            aria-label={t('viewer.zoomOut')}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="w-11 text-center font-mono text-[11px] tabular-nums">
            {Math.round(zoom * 100)}%
          </span>
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setZoom((z) => Math.min(2, Number((z + 0.1).toFixed(2))))}
            aria-label={t('viewer.zoomIn')}
          >
            <ZoomIn className="size-3.5" />
          </Button>
        </div>
      </div>

      <div className="relative flex h-[calc(100dvh-13rem)] min-h-[500px] overflow-hidden bg-[#f2f3f5] dark:bg-[#111317]">
        {showOutline && headings.length > 0 && (
          <>
            <div
              className="absolute inset-0 z-10 bg-background/40 md:hidden"
              onClick={() => setShowOutline(false)}
              aria-hidden="true"
            />
            <aside className="absolute inset-y-0 left-0 z-20 w-56 shrink-0 overflow-y-auto border-r bg-card/95 p-2 shadow-lg backdrop-blur-sm md:static md:z-auto md:bg-card/80 md:shadow-none md:backdrop-blur-none">
              <p className="mb-1.5 px-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                {t('viewer.outline')}
              </p>
              <div className="space-y-0.5">
                {headings.map((h) => (
                  <button
                    key={h.id}
                    type="button"
                    onClick={() => {
                      document.getElementById(h.id)?.scrollIntoView({ behavior: 'smooth' })
                      if (typeof window !== 'undefined' && window.innerWidth < 768) {
                        setShowOutline(false)
                      }
                    }}
                    style={{ paddingLeft: `${(h.level - 1) * 12 + 8}px` }}
                    className="w-full truncate rounded px-2 py-1 text-left text-xs text-foreground/90 hover:bg-muted hover:text-primary"
                  >
                    {h.text}
                  </button>
                ))}
              </div>
            </aside>
          </>
        )}

        <div className="relative flex-1 overflow-auto p-4">
          {loading && (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-background/70">
              <Loader2 className="size-6 animate-spin text-primary" />
              <span className="text-xs text-muted-foreground">
                {t('viewer.clientRenderingDocument')}
              </span>
            </div>
          )}
          <div
            style={{
              transform: zoom !== 1 ? `scale(${zoom})` : undefined,
              transformOrigin: 'top center',
            }}
          >
            <div ref={hostRef} className="mx-auto max-w-4xl" />
          </div>
        </div>
      </div>
    </div>
  )
}

export function WordOfficeViewer({
  spaceId,
  node,
  filename,
  sizeBytes,
  canDownload,
  canUpgradeToCloudDoc = false,
  watermarkEnabled,
  rawStreamUrl,
  initialSearchQuery = '',
  getStatus,
  triggerRender,
  getDocumentUrl,
  getPageUrl,
  onDownload,
  onExportPdf,
  exportingPdf = false,
  onOpenDocInfo,
  onArtifactChange,
  onOutlineChange,
  onConvertedToSuite,
}: WordOfficeViewerProps) {
  const { t } = useTranslation('kanri')
  const previewCfg = usePreviewSiteConfig()

  const formatAllowed = useMemo(
    () => isFormatAllowedByPolicy(filename, previewCfg.enabledFormats, previewCfg.disabledFormats),
    [filename, previewCfg.enabledFormats, previewCfg.disabledFormats],
  )

  const secureRasterForced =
    previewCfg.secureRasterMode === 'always' ||
    (previewCfg.secureRasterMode === 'preview_only' && !canDownload)

  const serverRenderAvailable =
    previewCfg.enabled && previewCfg.officeServerRenderEnabled !== false

  const clientEligibility = useMemo(
    () =>
      getClientNativeOfficeEligibility({
        mode: previewCfg.officeClientViewerMode,
        watermarkDeliveryMode: previewCfg.watermarkDeliveryMode,
        maxFileMb: previewCfg.officeClientMaxFileMb,
        canDownload,
        watermarkEnabled,
        secureRasterForced,
        rawStreamUrl,
        sizeBytes,
      }),
    [
      previewCfg.officeClientViewerMode,
      previewCfg.watermarkDeliveryMode,
      previewCfg.officeClientMaxFileMb,
      canDownload,
      watermarkEnabled,
      secureRasterForced,
      rawStreamUrl,
      sizeBytes,
    ],
  )

  const canUseClientNative = clientEligibility.eligible && isClientDocxPreviewFormat(filename)
  const preferClient = Boolean(previewCfg.officeClientPrefer || !serverRenderAvailable)
  const defaultMode: 'native' | 'pdf' =
    canUseClientNative && preferClient ? 'native' : serverRenderAvailable ? 'pdf' : canUseClientNative ? 'native' : 'pdf'

  const [viewMode, setViewMode] = useState<'native' | 'pdf'>(defaultMode)
  const [converting, setConverting] = useState(false)
  const autoFallbackRef = useRef<string | null>(null)

  useEffect(() => {
    setViewMode(defaultMode)
  }, [defaultMode, filename])

  useEffect(() => {
    if (viewMode === 'native' && !canUseClientNative) {
      setViewMode('pdf')
    }
  }, [viewMode, canUseClientNative])

  const poller = useOfficeArtifactPoller({
    enabled: viewMode === 'pdf' && serverRenderAvailable && formatAllowed,
    triggerKey: `${filename}:${sizeBytes ?? ''}:word-pdf`,
    pollTimeoutSeconds: previewCfg.pollTimeoutSeconds,
    getStatus,
    triggerRender,
    onArtifactChange,
  })

  // Auto-fallback to client docx-preview when server conversion fails or is client_only
  useEffect(() => {
    if (!canUseClientNative || viewMode !== 'pdf') return
    const key = `${filename}:${sizeBytes ?? ''}`
    if (autoFallbackRef.current === key) return
    const normalizedErr = poller.artifact?.errorCode?.replace(/^renderer\./, '')
    const nonFallback = new Set(['password_protected', 'format_disabled', 'file_too_large'])
    const shouldFallback =
      !serverRenderAvailable ||
      poller.artifact?.status === 'unsupported' ||
      normalizedErr === 'client_only' ||
      (poller.artifact?.status === 'failed' && (!normalizedErr || !nonFallback.has(normalizedErr)))
    if (shouldFallback) {
      autoFallbackRef.current = key
      setViewMode('native')
    }
  }, [canUseClientNative, viewMode, serverRenderAvailable, poller.artifact, filename, sizeBytes])

  const canShowUpgrade = Boolean(
    canUpgradeToCloudDoc &&
      spaceId &&
      node &&
      /\.docx$/i.test(filename) &&
      rawStreamUrl,
  )

  const handleUpgradeToCloudDoc = async () => {
    if (!spaceId || !node || !rawStreamUrl) return
    setConverting(true)
    try {
      const buf = await fetchBoundedArrayBuffer(
        rawStreamUrl,
        Math.max(25, previewCfg.officeClientMaxFileMb ?? 25) * 1024 * 1024,
        undefined,
        sizeBytes,
      )
      const markdown = await convertDocxBufferToMarkdown(buf)
      const baseName = filename.replace(/\.docx$/i, '')
      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId || undefined,
        name: `${baseName}.md`,
        content: markdown,
        mimeType: 'text/markdown',
        changeNote: `Converted from ${filename}`,
      })
      toast.success(t('previewExt.convertedToCloudDocToast'))
      onConvertedToSuite?.(created)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setConverting(false)
    }
  }

  if (!formatAllowed) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-center"
        data-testid="word-format-disabled"
      >
        <Lock className="size-10 text-amber-500/70" />
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.officeErrorFormatDisabledHint')}
          </p>
        </div>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload}>
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  const engineLabel =
    viewMode === 'native'
      ? formatConverterEngineLabel('browser_native', t)
      : formatConverterEngineLabel(poller.artifact?.converterEngine, t)

  const diag = mapOfficeErrorDiagnostic(
    poller.artifact?.errorCode,
    poller.timedOut,
    poller.renderError,
    t,
  )

  const hasControlStrip = Boolean(
    (canUseClientNative && serverRenderAvailable) ||
      engineLabel ||
      poller.artifact?.rasterEnforced ||
      canShowUpgrade ||
      (canDownload && onExportPdf) ||
      onOpenDocInfo,
  )

  return (
    <div className="space-y-2.5" data-testid="word-office-viewer">
      {/* Control strip */}
      {hasControlStrip && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-1.5 text-xs print:hidden">
        <div className="flex flex-wrap items-center gap-1.5">
          {canUseClientNative && serverRenderAvailable && (
            <div className="inline-flex rounded-md border bg-background p-0.5">
              <button
                type="button"
                onClick={() => setViewMode('native')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'native'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="word-mode-native"
              >
                <Sparkles className="size-3" />
                <span>{t('viewer.officeModeNative')}</span>
              </button>
              <button
                type="button"
                onClick={() => setViewMode('pdf')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'pdf'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="word-mode-pdf"
              >
                <FileText className="size-3" />
                <span>{t('viewer.officeModePdf')}</span>
              </button>
            </div>
          )}

          {engineLabel && (
            <Badge variant="outline" className="font-normal">
              {engineLabel}
            </Badge>
          )}
          {poller.artifact?.rasterEnforced && (
            <Badge variant="warning" className="gap-1">
              <ShieldCheck className="size-3" />
              <span>{t('viewer.officeRasterProtectedBadge')}</span>
            </Badge>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {canShowUpgrade && (
            <Button
              size="sm"
              variant="default"
              className="h-7 gap-1.5 px-2.5 text-xs"
              disabled={converting}
              onClick={() => void handleUpgradeToCloudDoc()}
              data-testid="upgrade-docx-to-cloud-doc-btn"
            >
              {converting ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Wand2 className="size-3.5" />
              )}
              <span>
                {converting
                  ? t('previewExt.upgrading')
                  : t('previewExt.upgradeToCloudDoc')}
              </span>
            </Button>
          )}
          {canDownload && onExportPdf && (
            <Button
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2 text-xs"
              disabled={exportingPdf}
              onClick={onExportPdf}
            >
              {exportingPdf ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileDown className="size-3.5" />
              )}
              <span>{t('viewer.exportPdf')}</span>
            </Button>
          )}
          {onOpenDocInfo && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7"
              onClick={onOpenDocInfo}
              title={t('viewer.docInfo')}
              aria-label={t('viewer.docInfo')}
            >
              <Info className="size-3.5" />
            </Button>
          )}
        </div>
      </div>
      )}

      {/* Viewer Surface */}
      {viewMode === 'native' && canUseClientNative && rawStreamUrl ? (
        <DocxNativeSurface
          src={rawStreamUrl}
          filename={filename}
          sizeBytes={sizeBytes}
          maxFileBytes={clientEligibility.maxBytes}
          canDownload={canDownload}
          disableTextSelection={!canDownload}
          onDownload={onDownload}
          onFallbackToPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
          onOutlineChange={onOutlineChange}
        />
      ) : poller.artifact?.status === 'ready' && poller.artifact.pageCount > 0 ? (
        getDocumentUrl &&
        poller.artifact.deliveryMode === 'pdf_range' &&
        !poller.artifact.rasterEnforced ? (
          <PdfCanvasViewer
            src={getDocumentUrl(poller.artifact.pdfBlobHash || poller.artifact.sourceSha256)}
            title={filename}
            disableTextSelection={!canDownload}
            initialSearchQuery={initialSearchQuery}
            externalOutline={poller.artifact.docMeta?.outline}
            onOutlineChange={onOutlineChange}
          />
        ) : (
          <PdfCanvasViewer
            title={filename}
            totalPagesOverride={poller.artifact.pageCount}
            disableTextSelection={!canDownload || Boolean(poller.artifact.rasterEnforced)}
            rasterMode={Boolean(poller.artifact.rasterEnforced)}
            getPageUrl={getPageUrl}
            initialSearchQuery={initialSearchQuery}
            externalOutline={poller.artifact.docMeta?.outline}
            onOutlineChange={onOutlineChange}
          />
        )
      ) : poller.renderLoading ||
        poller.artifact?.status === 'pending' ||
        poller.artifact?.status === 'processing' ? (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-muted-foreground"
          data-testid="word-preview-loading"
        >
          <Loader2 className="size-6 animate-spin text-primary" />
          <p className="text-sm">{t('viewer.officeConverting')}</p>
        </div>
      ) : (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card px-6 py-16 text-center"
          data-testid="word-preview-failed"
        >
          {diag.icon === 'lock' ? (
            <Lock className="size-10 text-amber-500/70" />
          ) : (
            <AlertTriangle className="size-10 text-muted-foreground/60" />
          )}
          <div className="max-w-md space-y-1">
            <p className="text-sm font-medium">{diag.title}</p>
            {diag.hint && <p className="text-xs text-muted-foreground">{diag.hint}</p>}
          </div>
          <div className="flex flex-wrap justify-center gap-2">
            {diag.retryable && serverRenderAvailable && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => void poller.startRender(true)}
              >
                <RefreshCw className="size-3.5" />
                <span>{t('viewer.officeRetryRender')}</span>
              </Button>
            )}
            {canUseClientNative && (
              <Button size="sm" variant="outline" onClick={() => setViewMode('native')}>
                <Sparkles className="size-3.5" />
                <span>{t('viewer.officeModeNative')}</span>
              </Button>
            )}
            {canDownload && onDownload && (
              <Button size="sm" onClick={onDownload}>
                <Download className="size-4" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
