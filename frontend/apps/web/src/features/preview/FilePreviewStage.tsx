'use client'

import React, { useCallback, useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  Download,
  FileDown,
  Info,
  Loader2,
  RefreshCw,
  ShieldAlert,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { nodesAPI } from '@/lib/api'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/utils'
import { useRegisterNodeShellHeaderSlot } from '@/features/collaboration/NodeShellHeaderSlotContext'
import { BinaryFilePassport } from './BinaryFilePassport'
import { EmailArchiveViewer } from './EmailArchiveViewer'
import { EpubBookViewer } from './EpubBookViewer'
import {
  isAudioFile,
  isEmailFile,
  isEpubFile,
  isImageFile,
  isOfficeFile,
  isPdfFile,
  isPresentationFile,
  isSpreadsheetFile,
  isTextPreviewableFile,
  isUnrenderableImageFile,
  isVideoFile,
  isWordFile,
  isZipFile,
} from './fileCapabilities'
import { ImageZoomViewer } from './ImageZoomViewer'
import { MediaStudioPlayer } from './MediaStudioPlayer'
import { PdfCanvasViewer } from './PdfCanvasViewer'
import { PresentationSlideViewer } from './PresentationSlideViewer'
import {
  accessShareLink,
  accessShareNode,
  createNodeDownloadSession,
  createNodeExportPdfSession,
  createNodePreviewSession,
  getNodePreviewDocumentUrl,
  getNodePreviewMeta,
  getNodePreviewPageUrl,
  getNodePreviewStatus,
  getNodeSlidesMeta,
  getNodeSpreadsheetMeta,
  getNodeSpreadsheetRows,
  getSharePreviewDocumentUrl,
  getSharePreviewPageUrl,
  getSharePreviewStatus,
  getShareSlidesMeta,
  getShareSpreadsheetMeta,
  getShareSpreadsheetRows,
  triggerNodePreviewRender,
  triggerSharePreviewRender,
} from './previewApi'
import { SpreadsheetReadOnlyViewer } from './SpreadsheetReadOnlyViewer'
import { StructuredTextViewer } from './StructuredTextViewer'
import type {
  DocumentMeta,
  FilePreviewStageProps,
  PreviewArtifactStatus,
  PreviewSessionPayload,
  ShareAccessPayload,
} from './types'
import { useOfficeArtifactPoller } from './useOfficeArtifactPoller'
import { usePreviewSiteConfig } from './usePreviewConfig'
import { WatermarkShield } from './WatermarkShield'
import { WordOfficeViewer } from './WordOfficeViewer'
import { ZipArchiveViewer } from './ZipArchiveViewer'
import './i18n'

interface ResolvedPreviewGrant {
  streamUrl: string
  rawStreamUrl?: string
  downloadUrl?: string
  expiresAt?: string
  mimeType: string
  previewKind?: string
  sizeBytes?: number
  canDownload: boolean
  watermarkEnabled: boolean
  watermarkText?: string
  viewToken?: string
}

export function FilePreviewStage({
  spaceId,
  node,
  versionNo,
  searchQuery = '',
  shareContext,
  onConvertedToSuite,
  embeddedInNodeShell = false,
}: FilePreviewStageProps & { embeddedInNodeShell?: boolean }) {
  const { t } = useTranslation('kanri')
  const previewCfg = usePreviewSiteConfig()

  const effectiveSpaceId = spaceId || node.spaceId
  const isShareMode = Boolean(shareContext?.token)

  const [grant, setGrant] = useState<ResolvedPreviewGrant | null>(null)
  const [grantLoading, setGrantLoading] = useState(true)
  const [grantError, setGrantError] = useState<string | null>(null)
  const [reloadNonce, setReloadNonce] = useState(0)

  const [textContent, setTextContent] = useState<string | null>(null)
  const [textLoading, setTextLoading] = useState(false)
  const [textTooLarge, setTextTooLarge] = useState(false)
  const [textError, setTextError] = useState<string | null>(null)

  const [exportingPdf, setExportingPdf] = useState(false)
  const [docInfoOpen, setDocInfoOpen] = useState(false)
  const [docMeta, setDocMeta] = useState<DocumentMeta | null>(null)
  const [docMetaLoading, setDocMetaLoading] = useState(false)
  const [artifact, setArtifact] = useState<PreviewArtifactStatus | null>(null)

  const fetchGrant = useCallback(
    async (signal?: AbortSignal): Promise<ResolvedPreviewGrant> => {
      if (shareContext?.token) {
        let payload: ShareAccessPayload
        if (node.nodeId && shareContext.viewToken) {
          try {
            payload = await accessShareNode(shareContext.token, node.nodeId, {
              password: shareContext.password,
              viewToken: shareContext.viewToken,
              signal,
            })
          } catch {
            payload = await accessShareLink(shareContext.token, {
              password: shareContext.password,
              viewToken: shareContext.viewToken,
              signal,
            })
          }
        } else {
          payload = await accessShareLink(shareContext.token, {
            password: shareContext.password,
            viewToken: shareContext.viewToken,
            signal,
          })
        }

        const allowDownload =
          shareContext.allowDownload !== undefined
            ? shareContext.allowDownload && payload.mode !== 'preview_only'
            : payload.mode === 'preview_and_download' || Boolean(payload.downloadUrl)

        return {
          streamUrl: payload.previewUrl ? resolveApiUrl(payload.previewUrl) : '',
          rawStreamUrl: payload.rawStreamUrl ? resolveApiUrl(payload.rawStreamUrl) : undefined,
          downloadUrl: payload.downloadUrl ? resolveApiUrl(payload.downloadUrl) : undefined,
          expiresAt: payload.streamExpiresAt || payload.viewExpiresAt || undefined,
          mimeType: payload.mimeType || node.mimeType || 'application/octet-stream',
          previewKind: payload.previewKind,
          sizeBytes: payload.sizeBytes ?? node.sizeBytes,
          canDownload: allowDownload,
          watermarkEnabled: Boolean(payload.watermarkEnabled ?? shareContext.watermarkText),
          watermarkText: payload.watermarkText || shareContext.watermarkText,
          viewToken: payload.viewToken || shareContext.viewToken,
        }
      }

      if (!effectiveSpaceId) {
        throw new Error('Missing spaceId for authenticated preview')
      }

      const session: PreviewSessionPayload = await createNodePreviewSession(
        effectiveSpaceId,
        node.nodeId,
        { versionNo, purpose: 'view', signal },
      )
      return {
        streamUrl: session.streamUrl ? resolveApiUrl(session.streamUrl) : '',
        rawStreamUrl: session.rawStreamUrl ? resolveApiUrl(session.rawStreamUrl) : undefined,
        expiresAt: session.expiresAt,
        mimeType: session.mimeType || node.mimeType || 'application/octet-stream',
        previewKind: session.previewKind,
        sizeBytes: session.sizeBytes ?? node.sizeBytes,
        canDownload: Boolean(session.canDownload),
        watermarkEnabled: Boolean(session.watermarkEnabled),
        watermarkText: session.watermarkText,
      }
    },
    [
      shareContext?.token,
      shareContext?.password,
      shareContext?.viewToken,
      shareContext?.allowDownload,
      shareContext?.watermarkText,
      effectiveSpaceId,
      node.nodeId,
      node.mimeType,
      node.sizeBytes,
      versionNo,
    ],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    setGrantLoading(true)
    setGrantError(null)
    setGrant(null)
    setArtifact(null)
    setDocMeta(null)

    fetchGrant(ctrl.signal)
      .then((next) => {
        if (!ctrl.signal.aborted) {
          setGrant(next)
          setGrantLoading(false)
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) {
          setGrantError(mapApiError(err, t('viewer.streamDenied')).message)
          setGrantLoading(false)
        }
      })

    return () => ctrl.abort()
  }, [fetchGrant, reloadNonce, t])

  const effectiveMime = grant?.mimeType || node.mimeType || 'application/octet-stream'
  const effectiveSize = grant?.sizeBytes ?? node.sizeBytes
  const canDownload = grant?.canDownload ?? false
  const watermarkEnabled = Boolean(grant?.watermarkEnabled)
  const watermarkText = grant?.watermarkText || ''
  const preventCopyDownload = !canDownload

  // Determine preview renderer category
  const kind = useMemo(() => {
    const name = node.name
    const pk = grant?.previewKind
    if (isPdfFile(name, effectiveMime, pk)) return 'pdf'
    if (isWordFile(name, effectiveMime)) return 'word'
    if (isSpreadsheetFile(name, effectiveMime)) return 'spreadsheet'
    if (isPresentationFile(name, effectiveMime)) return 'presentation'
    if (isImageFile(name, effectiveMime, pk)) return 'image'
    if (isVideoFile(name, effectiveMime, pk)) return 'video'
    if (isAudioFile(name, effectiveMime, pk)) return 'audio'
    if (isZipFile(name, effectiveMime)) return 'zip'
    if (isEmailFile(name, effectiveMime)) return 'email'
    if (isEpubFile(name, effectiveMime)) return 'epub'
    if (isTextPreviewableFile(name, effectiveMime, pk)) return 'text'
    if (isUnrenderableImageFile(name, effectiveMime)) return 'unrenderable_image'
    return 'binary'
  }, [node.name, effectiveMime, grant?.previewKind])

  // Load inline text content when kind === 'text'
  const maxTextBytes = previewCfg.maxInlineTextBytes || 5 * 1024 * 1024
  useEffect(() => {
    if (kind !== 'text' || !grant) {
      setTextContent(null)
      setTextTooLarge(false)
      setTextError(null)
      return
    }
    if (effectiveSize !== undefined && effectiveSize > maxTextBytes) {
      setTextTooLarge(true)
      setTextLoading(false)
      return
    }
    const ctrl = new AbortController()
    setTextLoading(true)
    setTextTooLarge(false)
    setTextError(null)

    const loadText = async () => {
      try {
        if (!isShareMode && effectiveSpaceId) {
          const res = await nodesAPI.readNodeTextContent(effectiveSpaceId, node.nodeId, {
            versionNo,
            signal: ctrl.signal,
          })
          if (!ctrl.signal.aborted) {
            setTextContent(res.content ?? '')
            setTextLoading(false)
          }
          return
        }
        const url = grant.rawStreamUrl || grant.streamUrl
        if (!url) throw new Error(t('viewer.previewLoadFailed'))
        const res = await fetch(url, { credentials: 'include', signal: ctrl.signal })
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        const txt = await res.text()
        if (!ctrl.signal.aborted) {
          setTextContent(txt)
          setTextLoading(false)
        }
      } catch (err) {
        if (!ctrl.signal.aborted) {
          setTextError(mapApiError(err, t('viewer.previewLoadFailed')).message)
          setTextLoading(false)
        }
      }
    }

    void loadText()
    return () => ctrl.abort()
  }, [kind, grant, effectiveSize, maxTextBytes, isShareMode, effectiveSpaceId, node.nodeId, versionNo, t])

  // Permission-aware download action (Step-Up 2FA handled automatically inside apiRequest)
  const handleDownload = useCallback(async () => {
    if (!canDownload) return
    try {
      if (isShareMode) {
        const dlUrl = grant?.downloadUrl || grant?.streamUrl
        if (!dlUrl) {
          toast.error(t('viewer.streamDenied'))
          return
        }
        window.open(resolveApiUrl(dlUrl), '_blank', 'noopener,noreferrer')
        return
      }
      if (!effectiveSpaceId) return
      const dl = await createNodeDownloadSession(effectiveSpaceId, node.nodeId, { versionNo })
      if (dl.downloadUrl) {
        window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }, [canDownload, isShareMode, grant?.downloadUrl, grant?.streamUrl, effectiveSpaceId, node.nodeId, versionNo, t])

  // Controlled Export as PDF (POST .../export-pdf-session with automatic Step-Up 2FA replay)
  const handleExportPdf = useCallback(async () => {
    if (isShareMode || !effectiveSpaceId || !canDownload) return
    setExportingPdf(true)
    try {
      const dl = await createNodeExportPdfSession(effectiveSpaceId, node.nodeId, { versionNo })
      if (dl.downloadUrl) {
        window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setExportingPdf(false)
    }
  }, [isShareMode, effectiveSpaceId, canDownload, node.nodeId, versionNo, t])

  const handleOpenDocInfo = useCallback(async () => {
    setDocInfoOpen(true)
    if (docMeta) return
    if (artifact?.docMeta) {
      setDocMeta(artifact.docMeta)
      return
    }
    if (isShareMode || !effectiveSpaceId) return
    setDocMetaLoading(true)
    try {
      const meta = await getNodePreviewMeta(effectiveSpaceId, node.nodeId, { versionNo })
      setDocMeta(meta)
    } catch {
      // Optional metadata
    } finally {
      setDocMetaLoading(false)
    }
  }, [docMeta, artifact?.docMeta, isShareMode, effectiveSpaceId, node.nodeId, versionNo])

  // Unified server-render callbacks for Workspace & Public Share modes
  const shareAuth = useMemo(
    () =>
      shareContext?.token
        ? {
            nodeId: node.nodeId,
            viewToken: grant?.viewToken || shareContext.viewToken,
            password: shareContext.password,
          }
        : undefined,
    [shareContext?.token, shareContext?.viewToken, shareContext?.password, grant?.viewToken, node.nodeId],
  )

  const getStatus = useCallback(
    (signal?: AbortSignal) => {
      if (shareContext?.token) {
        return getSharePreviewStatus(shareContext.token, { ...shareAuth, signal })
      }
      return getNodePreviewStatus(effectiveSpaceId, node.nodeId, { versionNo, signal })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const triggerRender = useCallback(
    (force?: boolean, signal?: AbortSignal) => {
      if (shareContext?.token) {
        return triggerSharePreviewRender(shareContext.token, Boolean(force), {
          ...shareAuth,
          signal,
        })
      }
      return triggerNodePreviewRender(effectiveSpaceId, node.nodeId, Boolean(force), {
        versionNo,
        signal,
      })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const getDocumentUrl = useCallback(
    (cacheKey?: string) => {
      if (shareContext?.token) {
        return getSharePreviewDocumentUrl(shareContext.token, { ...shareAuth, cacheKey })
      }
      return getNodePreviewDocumentUrl(effectiveSpaceId, node.nodeId, { versionNo, cacheKey })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const getPageUrl = useCallback(
    (page: number) => {
      if (shareContext?.token) {
        return getSharePreviewPageUrl(shareContext.token, page, shareAuth)
      }
      return getNodePreviewPageUrl(effectiveSpaceId, node.nodeId, page, { versionNo })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const loadSpreadsheetMeta = useCallback(
    (signal?: AbortSignal) => {
      if (shareContext?.token) {
        return getShareSpreadsheetMeta(shareContext.token, { ...shareAuth, signal })
      }
      return getNodeSpreadsheetMeta(effectiveSpaceId, node.nodeId, { versionNo, signal })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const loadSpreadsheetRows = useCallback(
    (params: {
      sheetIndex: number
      offset: number
      limit: number
      q?: string
      filterCol?: number
      signal?: AbortSignal
    }) => {
      if (shareContext?.token) {
        return getShareSpreadsheetRows(shareContext.token, params.sheetIndex, {
          ...shareAuth,
          offset: params.offset,
          limit: params.limit,
          q: params.q,
          filterCol: params.filterCol,
          signal: params.signal,
        })
      }
      return getNodeSpreadsheetRows(effectiveSpaceId, node.nodeId, params.sheetIndex, {
        offset: params.offset,
        limit: params.limit,
        q: params.q,
        filterCol: params.filterCol,
        versionNo,
        signal: params.signal,
      })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const loadSlidesMeta = useCallback(
    (signal?: AbortSignal) => {
      if (shareContext?.token) {
        return getShareSlidesMeta(shareContext.token, { ...shareAuth, signal })
      }
      return getNodeSlidesMeta(effectiveSpaceId, node.nodeId, { versionNo, signal })
    },
    [shareContext?.token, shareAuth, effectiveSpaceId, node.nodeId, versionNo],
  )

  const renewMediaSession = useCallback(async () => {
    const next = await fetchGrant()
    setGrant(next)
    return {
      streamUrl: next.streamUrl,
      expiresAt: next.expiresAt || '',
    }
  }, [fetchGrant])

  const renewImageUrl = useCallback(async () => {
    try {
      const next = await fetchGrant()
      setGrant(next)
      return next.streamUrl || null
    } catch {
      return null
    }
  }, [fetchGrant])

  const canCreateInSpace =
    !isShareMode &&
    Boolean(effectiveSpaceId) &&
    (!node.effectiveCapabilities || node.effectiveCapabilities.includes('create'))

  const supportsPdfExport =
    !isShareMode &&
    canDownload &&
    (kind === 'pdf' || isOfficeFile(node.name, effectiveMime))

  const secureRasterPdf =
    kind === 'pdf' &&
    Boolean(grant) &&
    (previewCfg.secureRasterMode === 'always' ||
      (previewCfg.secureRasterMode === 'preview_only' && !canDownload))

  const securePdfPoller = useOfficeArtifactPoller({
    enabled: secureRasterPdf,
    triggerKey: `${node.nodeId}:${versionNo ?? ''}:pdf-raster`,
    pollTimeoutSeconds: previewCfg.pollTimeoutSeconds,
    getStatus,
    triggerRender,
    onArtifactChange: setArtifact,
  })

  const projectedStageStatus = useMemo(() => {
    if (!embeddedInNodeShell || !grant) return null
    if (preventCopyDownload) {
      return (
        <Badge variant="warning" className="h-5 gap-1 px-2 text-[10px]">
          <ShieldAlert className="size-3" />
          <span>{t('viewer.previewOnlyBadge')}</span>
        </Badge>
      )
    }
    if (effectiveSize !== undefined) {
      return (
        <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
          {formatBytes(effectiveSize)}
        </span>
      )
    }
    return null
  }, [embeddedInNodeShell, grant, preventCopyDownload, effectiveSize, t])

  const projectedStageActions = useMemo(() => {
    if (!embeddedInNodeShell || !grant) return null
    if (!supportsPdfExport && !canDownload) return null
    return (
      <div className="flex items-center gap-1.5">
        {supportsPdfExport && (
          <Button
            size="sm"
            variant="outline"
            className="h-7 gap-1 px-2 text-xs"
            disabled={exportingPdf}
            onClick={() => void handleExportPdf()}
            data-testid="stage-export-pdf-btn"
          >
            {exportingPdf ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : (
              <FileDown className="size-3.5" />
            )}
            <span className="hidden sm:inline">{t('viewer.exportPdf')}</span>
          </Button>
        )}
        {canDownload && (
          <Button
            size="sm"
            variant="default"
            className="h-7 gap-1 px-2.5 text-xs"
            onClick={() => void handleDownload()}
            data-testid="stage-download-btn"
          >
            <Download className="size-3.5" />
            <span className="hidden sm:inline">{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }, [
    embeddedInNodeShell,
    grant,
    supportsPdfExport,
    canDownload,
    exportingPdf,
    handleExportPdf,
    handleDownload,
    t,
  ])

  useRegisterNodeShellHeaderSlot(projectedStageActions, projectedStageStatus)

  if (grantLoading) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-2 rounded-xl border bg-card py-20 text-muted-foreground"
        data-testid="file-preview-stage-loading"
      >
        <Loader2 className="size-6 animate-spin text-primary" />
        <span className="text-xs">{t('common.loading')}</span>
      </div>
    )
  }

  if (grantError || !grant) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card px-6 py-20 text-center"
        data-testid="file-preview-stage-error"
      >
        <AlertTriangle className="size-9 text-amber-500/80" />
        <p className="max-w-md text-sm text-muted-foreground">
          {grantError || t('viewer.streamDenied')}
        </p>
        <Button size="sm" variant="outline" onClick={() => setReloadNonce((n) => n + 1)}>
          <RefreshCw className="size-3.5" />
          <span>{t('previewExt.retryLoad')}</span>
        </Button>
      </div>
    )
  }

  const renderViewer = () => {
    switch (kind) {
      case 'pdf':
        if (secureRasterPdf) {
          if (
            securePdfPoller.renderLoading ||
            securePdfPoller.artifact?.status === 'pending' ||
            securePdfPoller.artifact?.status === 'processing'
          ) {
            return (
              <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-muted-foreground">
                <Loader2 className="size-6 animate-spin text-primary" />
                <p className="text-sm">{t('viewer.officeConverting')}</p>
              </div>
            )
          }
          if (
            securePdfPoller.artifact?.status === 'ready' &&
            securePdfPoller.artifact.pageCount > 0
          ) {
            return (
              <PdfCanvasViewer
                title={node.name}
                totalPagesOverride={securePdfPoller.artifact.pageCount}
                rasterMode
                disableTextSelection
                getPageUrl={getPageUrl}
                initialSearchQuery={searchQuery}
                externalOutline={securePdfPoller.artifact.docMeta?.outline}
              />
            )
          }
          return (
            <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card px-6 py-16 text-center">
              <AlertTriangle className="size-9 text-amber-500/80" />
              <p className="max-w-md text-sm text-muted-foreground">
                {securePdfPoller.renderError || t('viewer.officeErrorRasterizerUnavailable')}
              </p>
              <Button size="sm" variant="outline" onClick={() => void securePdfPoller.startRender(true)}>
                <RefreshCw className="size-3.5" />
                <span>{t('viewer.officeRetryRender')}</span>
              </Button>
            </div>
          )
        }
        return (
          <PdfCanvasViewer
            src={grant.streamUrl || getDocumentUrl()}
            title={node.name}
            disableTextSelection={preventCopyDownload}
            initialSearchQuery={searchQuery}
          />
        )

      case 'word':
        return (
          <WordOfficeViewer
            spaceId={isShareMode ? undefined : effectiveSpaceId}
            node={node}
            filename={node.name}
            mimeType={effectiveMime}
            sizeBytes={effectiveSize}
            canDownload={canDownload}
            canUpgradeToCloudDoc={canCreateInSpace}
            watermarkEnabled={watermarkEnabled}
            rawStreamUrl={grant.rawStreamUrl}
            initialSearchQuery={searchQuery}
            getStatus={getStatus}
            triggerRender={triggerRender}
            getDocumentUrl={getDocumentUrl}
            getPageUrl={getPageUrl}
            onDownload={canDownload ? () => void handleDownload() : undefined}
            onArtifactChange={setArtifact}
            onConvertedToSuite={onConvertedToSuite}
          />
        )

      case 'spreadsheet':
        return (
          <SpreadsheetReadOnlyViewer
            spaceId={isShareMode ? undefined : effectiveSpaceId}
            node={node}
            title={node.name}
            sizeBytes={effectiveSize}
            canDownload={canDownload}
            canConvertToSuite={canCreateInSpace}
            rawStreamUrl={grant.rawStreamUrl || (canDownload ? grant.streamUrl : undefined)}
            initialQuery={searchQuery}
            loadMeta={loadSpreadsheetMeta}
            loadRows={loadSpreadsheetRows}
            getStatus={getStatus}
            triggerRender={triggerRender}
            getDocumentUrl={getDocumentUrl}
            getPageUrl={getPageUrl}
            onDownload={canDownload ? () => void handleDownload() : undefined}
            onArtifactChange={setArtifact}
            onConvertedToSuite={onConvertedToSuite}
          />
        )

      case 'presentation':
        return (
          <PresentationSlideViewer
            title={node.name}
            sizeBytes={effectiveSize}
            canDownload={canDownload}
            watermarkEnabled={watermarkEnabled}
            watermarkText={watermarkText}
            initialSearchQuery={searchQuery}
            getStatus={getStatus}
            triggerRender={triggerRender}
            getDocumentUrl={getDocumentUrl}
            getPageUrl={getPageUrl}
            loadSlidesMeta={loadSlidesMeta}
            onDownload={canDownload ? () => void handleDownload() : undefined}
            onArtifactChange={setArtifact}
          />
        )

      case 'image':
        return (
          <ImageZoomViewer
            src={grant.streamUrl}
            alt={node.name}
            sizeBytes={effectiveSize}
            renewSource={renewImageUrl}
            onDownload={canDownload ? () => void handleDownload() : undefined}
          />
        )

      case 'video':
      case 'audio':
        return (
          <MediaStudioPlayer
            kind={kind}
            title={node.name}
            mimeType={effectiveMime}
            sizeBytes={effectiveSize}
            initialUrl={grant.streamUrl}
            initialExpiresAt={grant.expiresAt}
            canDownload={canDownload}
            renewSession={renewMediaSession}
            onDownload={canDownload ? () => void handleDownload() : undefined}
          />
        )

      case 'zip':
        return (
          <ZipArchiveViewer
            src={grant.rawStreamUrl || grant.streamUrl}
            filename={node.name}
            sizeBytes={effectiveSize}
            canDownload={canDownload}
            onDownload={canDownload ? () => void handleDownload() : undefined}
          />
        )

      case 'email':
        return (
          <EmailArchiveViewer
            src={grant.rawStreamUrl || grant.streamUrl}
            filename={node.name}
            canDownload={canDownload}
            blockRemoteImages={previewCfg.emailBlockRemoteImages !== false}
          />
        )

      case 'epub':
        return (
          <EpubBookViewer
            src={grant.rawStreamUrl || grant.streamUrl}
            title={node.name}
            disableTextSelection={preventCopyDownload}
          />
        )

      case 'text':
        if (textTooLarge) {
          return (
            <BinaryFilePassport
              node={node}
              mimeType={effectiveMime}
              versionNo={versionNo}
              hintText={t('previewExt.textTooLargeHint', { limit: formatBytes(maxTextBytes) })}
              canDownload={canDownload}
              onDownload={canDownload ? () => void handleDownload() : undefined}
            />
          )
        }
        if (textLoading) {
          return (
            <div className="flex items-center justify-center rounded-xl border bg-card py-16 text-muted-foreground">
              <Loader2 className="size-6 animate-spin text-primary" />
            </div>
          )
        }
        if (textError) {
          return (
            <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-14 text-center">
              <AlertTriangle className="size-8 text-amber-500/80" />
              <p className="text-sm text-destructive">{textError}</p>
              <Button size="sm" variant="outline" onClick={() => setReloadNonce((n) => n + 1)}>
                <RefreshCw className="size-3.5" />
                <span>{t('previewExt.retryLoad')}</span>
              </Button>
            </div>
          )
        }
        return (
          <StructuredTextViewer
            name={node.name}
            mimeType={effectiveMime}
            content={textContent ?? ''}
            initialSearchQuery={searchQuery}
          />
        )

      case 'unrenderable_image':
        return (
          <BinaryFilePassport
            node={node}
            mimeType={effectiveMime}
            versionNo={versionNo}
            hintText={t('viewer.unrenderableImageHint')}
            canDownload={canDownload}
            onDownload={canDownload ? () => void handleDownload() : undefined}
          />
        )

      default:
        return (
          <BinaryFilePassport
            node={node}
            mimeType={effectiveMime}
            versionNo={versionNo}
            hintText={t('viewer.binaryPreviewHint')}
            canDownload={canDownload}
            onDownload={canDownload ? () => void handleDownload() : undefined}
          />
        )
    }
  }

  return (
    <div className="space-y-3" data-testid="file-preview-stage">
      {/* Compact Stage Header Bar (suppressed when embedded inside unified NodeCollaborationShell) */}
      {!embeddedInNodeShell && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/70 bg-card/80 px-3.5 py-2 text-xs print:hidden">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="truncate font-semibold text-foreground">{node.name}</span>
            {versionNo !== undefined && (
              <Badge variant="secondary" className="font-mono text-[11px] tabular-nums">
                {t('previewExt.historicalVersionBadge', { version: versionNo })}
              </Badge>
            )}
            {isShareMode && (
              <Badge variant="outline" className="text-[11px]">
                {t('previewExt.sharePreviewBadge')}
              </Badge>
            )}
            {preventCopyDownload && (
              <Badge variant="warning" className="gap-1 text-[11px]">
                <ShieldAlert className="size-3" />
                <span>{t('viewer.previewOnlyBadge')}</span>
              </Badge>
            )}
            {effectiveSize !== undefined && (
              <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                {formatBytes(effectiveSize)}
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {!isShareMode && (
              <Button
                size="sm"
                variant="ghost"
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => void handleOpenDocInfo()}
                data-testid="stage-doc-info-btn"
              >
                <Info className="size-3.5" />
                <span className="hidden sm:inline">{t('viewer.docInfo')}</span>
              </Button>
            )}
            {supportsPdfExport && (
              <Button
                size="sm"
                variant="outline"
                className="h-7 gap-1 px-2 text-xs"
                disabled={exportingPdf}
                onClick={() => void handleExportPdf()}
                data-testid="stage-export-pdf-btn"
              >
                {exportingPdf ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <FileDown className="size-3.5" />
                )}
                <span>{t('viewer.exportPdf')}</span>
              </Button>
            )}
            {canDownload && (
              <Button
                size="sm"
                variant="default"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => void handleDownload()}
                data-testid="stage-download-btn"
              >
                <Download className="size-3.5" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        </div>
      )}

      {/* DLP Watermark Shield wrapping the active viewer */}
      <WatermarkShield
        enabled={watermarkEnabled}
        text={watermarkText}
        opacity={previewCfg.watermarkOpacity}
        rotation={previewCfg.watermarkRotation}
        fontSize={previewCfg.watermarkFontSize}
        preventCopyDownload={preventCopyDownload}
      >
        {renderViewer()}
      </WatermarkShield>

      {/* Document Info Dialog */}
      <Dialog open={docInfoOpen} onOpenChange={setDocInfoOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('viewer.docInfo')}</DialogTitle>
            <DialogDescription className="truncate">{node.name}</DialogDescription>
          </DialogHeader>
          {docMetaLoading ? (
            <div className="flex justify-center py-8">
              <Loader2 className="size-5 animate-spin text-primary" />
            </div>
          ) : (
            <dl className="grid grid-cols-2 gap-2.5 text-xs">
              <div className="col-span-2 rounded-lg bg-muted/40 p-2.5">
                <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoMime')}</dt>
                <dd className="mt-0.5 break-all font-mono">{effectiveMime}</dd>
              </div>
              <div className="rounded-lg bg-muted/40 p-2.5">
                <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoSize')}</dt>
                <dd className="mt-0.5 font-mono tabular-nums">
                  {effectiveSize !== undefined ? formatBytes(effectiveSize) : '—'}
                </dd>
              </div>
              <div className="rounded-lg bg-muted/40 p-2.5">
                <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoVersion')}</dt>
                <dd className="mt-0.5 font-mono tabular-nums">
                  v{versionNo ?? node.versionNo ?? 1}
                </dd>
              </div>
              {docMeta?.title && (
                <div className="col-span-2 rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoTitle')}</dt>
                  <dd className="mt-0.5">{docMeta.title}</dd>
                </div>
              )}
              {docMeta?.author && (
                <div className="rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoAuthor')}</dt>
                  <dd className="mt-0.5">{docMeta.author}</dd>
                </div>
              )}
              {Boolean(docMeta?.pageCount || artifact?.pageCount) && (
                <div className="rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoPages')}</dt>
                  <dd className="mt-0.5 font-mono tabular-nums">
                    {docMeta?.pageCount || artifact?.pageCount}
                  </dd>
                </div>
              )}
              {Boolean(docMeta?.sheetCount) && (
                <div className="rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoSheets')}</dt>
                  <dd className="mt-0.5 font-mono tabular-nums">{docMeta?.sheetCount}</dd>
                </div>
              )}
              {Boolean(docMeta?.slideCount) && (
                <div className="rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoSlides')}</dt>
                  <dd className="mt-0.5 font-mono tabular-nums">{docMeta?.slideCount}</dd>
                </div>
              )}
              {artifact?.converterEngine && (
                <div className="col-span-2 rounded-lg bg-muted/40 p-2.5">
                  <dt className="text-[11px] text-muted-foreground">{t('viewer.docInfoEngine')}</dt>
                  <dd className="mt-0.5 font-mono">{artifact.converterEngine}</dd>
                </div>
              )}
            </dl>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
