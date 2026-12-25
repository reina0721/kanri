import { WatermarkShield } from '@/components/WatermarkShield'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { ImageLightbox } from '@/features/preview/ImageLightbox'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import type { PreviewSessionPayload, SpaceNode, TextContentPayload } from '@kanri/contracts-sdk'
import {
  isAudioFile,
  isEbookFile,
  isEditableTextFile,
  isEmailFile,
  isImageFile,
  isMarkdownFile,
  isOfficeFile,
  isPdfFile,
  isUnrenderableImageFile,
  isVideoFile,
  isZipFile,
} from '@/lib/capabilities'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Loader2 } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

const PdfCanvasViewer = lazy(() =>
  import('@/features/preview/PdfCanvasViewer').then((m) => ({
    default: m.PdfCanvasViewer,
  })),
)
const OfficeDocumentViewer = lazy(() =>
  import('@/features/preview/OfficeDocumentViewer').then((m) => ({
    default: m.OfficeDocumentViewer,
  })),
)
const EmailArchiveViewer = lazy(() =>
  import('@/features/preview/EmailArchiveViewer').then((m) => ({
    default: m.EmailArchiveViewer,
  })),
)
const EpubBookViewer = lazy(() =>
  import('@/features/preview/EpubBookViewer').then((m) => ({ default: m.EpubBookViewer })),
)
const ZipPreviewViewer = lazy(() =>
  import('@/features/preview/ZipPreviewViewer').then((m) => ({ default: m.ZipPreviewViewer })),
)

interface VersionPreviewModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  node: SpaceNode
  versionNo: number
}

export function VersionPreviewModal({
  open,
  onOpenChange,
  spaceId,
  node,
  versionNo,
}: VersionPreviewModalProps) {
  const { t } = useTranslation('kanri')
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [textDoc, setTextDoc] = useState<TextContentPayload | null>(null)
  const [previewSession, setPreviewSession] = useState<PreviewSessionPayload | null>(null)

  const isText = isEditableTextFile(node.name, node.mimeType, node.previewKind)

  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    setTextDoc(null)
    setPreviewSession(null)

    if (isText) {
      nodesAPI
        .readNodeTextContent(spaceId, node.nodeId, { versionNo, signal: controller.signal })
        .then((res) => {
          if (!controller.signal.aborted) {
            setTextDoc(res)
            setLoading(false)
          }
        })
        .catch((err) => {
          if (!controller.signal.aborted) {
            setError(mapApiError(err).message)
            setLoading(false)
          }
        })
    } else {
      nodesAPI
        .createPreviewSession(spaceId, node.nodeId, { versionNo, signal: controller.signal })
        .then((res) => {
          if (!controller.signal.aborted) {
            setPreviewSession(res)
            setLoading(false)
          }
        })
        .catch((err) => {
          if (!controller.signal.aborted) {
            setError(mapApiError(err).message)
            setLoading(false)
          }
        })
    }

    return () => controller.abort()
  }, [open, spaceId, node.nodeId, versionNo, isText])

  const getVersionOfficeStatus = useCallback(
    (signal?: AbortSignal) =>
      previewAPI.getNodePreviewStatus(spaceId, node.nodeId, { versionNo, signal }),
    [spaceId, node.nodeId, versionNo],
  )
  const triggerVersionOfficeRender = useCallback(
    (force?: boolean, signal?: AbortSignal) =>
      previewAPI.triggerNodePreviewRender(spaceId, node.nodeId, Boolean(force), {
        versionNo,
        signal,
      }),
    [spaceId, node.nodeId, versionNo],
  )
  const getVersionOfficeDocumentUrl = useCallback(
    (cacheKey?: string) =>
      previewAPI.getNodePreviewDocumentUrl(spaceId, node.nodeId, { versionNo, cacheKey }),
    [spaceId, node.nodeId, versionNo],
  )
  const getVersionOfficePageUrl = useCallback(
    (page: number) => previewAPI.getNodePreviewPageUrl(spaceId, node.nodeId, page, { versionNo }),
    [spaceId, node.nodeId, versionNo],
  )
  const loadVersionSpreadsheetMeta = useCallback(
    (signal?: AbortSignal) =>
      previewAPI.getNodeSpreadsheetMeta(spaceId, node.nodeId, { versionNo, signal }),
    [spaceId, node.nodeId, versionNo],
  )
  const loadVersionSpreadsheetRows = useCallback(
    (params: {
      sheetIndex: number
      offset: number
      limit: number
      q?: string
      filterCol?: number
      signal?: AbortSignal
    }) =>
      previewAPI.getNodeSpreadsheetRows(spaceId, node.nodeId, params.sheetIndex, {
        ...params,
        versionNo,
      }),
    [spaceId, node.nodeId, versionNo],
  )
  const loadVersionSlidesMeta = useCallback(
    (signal?: AbortSignal) =>
      previewAPI.getNodeSlidesMeta(spaceId, node.nodeId, { versionNo, signal }),
    [spaceId, node.nodeId, versionNo],
  )

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl w-[94vw] max-h-[88vh] flex flex-col">
        <DialogHeader>
          <DialogTitle className="truncate pr-6">
            {node.name} · {t('history.previewModalTitle', { version: versionNo })}
          </DialogTitle>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto custom-scrollbar pr-1">
          {loading ? (
            <div className="flex justify-center py-16 text-muted-foreground">
              <Loader2 className="size-6 animate-spin" />
            </div>
          ) : error ? (
            <p className="py-12 text-center text-sm text-destructive">{error}</p>
          ) : textDoc ? (
            <WatermarkShield
              enabled={Boolean(textDoc.watermarkEnabled)}
              watermarkText={textDoc.watermarkText}
              disableDownload={!textDoc.canDownload}
              compact
            >
              {isMarkdownFile(node.name, textDoc.mimeType) ? (
                <div className="page-viewer__content rounded-lg border bg-card p-5">
                  <MarkdownPreview content={textDoc.content} enableHeadlineLinks={false} />
                </div>
              ) : (
                <StructuredTextPreview
                  name={node.name}
                  mimeType={textDoc.mimeType}
                  content={textDoc.content}
                />
              )}
            </WatermarkShield>
          ) : previewSession ? (
            <WatermarkShield
              enabled={previewSession.watermarkEnabled}
              watermarkText={previewSession.watermarkText}
              disableDownload={!previewSession.canDownload}
              compact
            >
              {isImageFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <ImageLightbox
                  src={resolveApiUrl(previewSession.streamUrl)}
                  alt={node.name}
                  allowFullscreen={false}
                />
              ) : isPdfFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <PdfCanvasViewer
                    src={resolveApiUrl(previewSession.streamUrl)}
                    title={node.name}
                    disableTextSelection={!previewSession.canDownload}
                  />
                </Suspense>
              ) : isOfficeFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <OfficeDocumentViewer
                    filename={node.name}
                    mimeType={previewSession.mimeType}
                    sizeBytes={previewSession.sizeBytes}
                    canDownload={previewSession.canDownload}
                    watermarkEnabled={previewSession.watermarkEnabled}
                    watermarkText={previewSession.watermarkText}
                    rawStreamUrl={
                      previewSession.rawStreamUrl
                        ? resolveApiUrl(previewSession.rawStreamUrl)
                        : undefined
                    }
                    getStatus={getVersionOfficeStatus}
                    triggerRender={triggerVersionOfficeRender}
                    getDocumentUrl={getVersionOfficeDocumentUrl}
                    getPageUrl={getVersionOfficePageUrl}
                    loadSpreadsheetMeta={loadVersionSpreadsheetMeta}
                    loadSpreadsheetRows={loadVersionSpreadsheetRows}
                    loadSlidesMeta={loadVersionSlidesMeta}
                  />
                </Suspense>
              ) : isEmailFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <EmailArchiveViewer
                    src={resolveApiUrl(previewSession.streamUrl)}
                    filename={node.name}
                    canDownload={previewSession.canDownload}
                    blockRemoteImages={previewCfg.emailBlockRemoteImages}
                  />
                </Suspense>
              ) : isEbookFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <EpubBookViewer
                    src={resolveApiUrl(previewSession.streamUrl)}
                    title={node.name}
                    disableTextSelection={!previewSession.canDownload}
                  />
                </Suspense>
              ) : isZipFile(previewSession.mimeType, node.name) ? (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <ZipPreviewViewer
                    src={resolveApiUrl(previewSession.streamUrl)}
                    filename={node.name}
                    sizeBytes={previewSession.sizeBytes}
                    canDownload={previewSession.canDownload}
                  />
                </Suspense>
              ) : isAudioFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <div className="flex justify-center py-10">
                  <audio
                    controls
                    crossOrigin="use-credentials"
                    controlsList={previewSession.canDownload ? undefined : 'nodownload'}
                    src={resolveApiUrl(previewSession.streamUrl)}
                    className="w-full max-w-lg"
                  />
                </div>
              ) : isVideoFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <div className="flex justify-center bg-black/90 p-2 rounded-lg">
                  <video
                    controls
                    crossOrigin="use-credentials"
                    controlsList={previewSession.canDownload ? undefined : 'nodownload'}
                    src={resolveApiUrl(previewSession.streamUrl)}
                    className="max-h-[65vh] max-w-full rounded"
                  />
                </div>
              ) : (
                <p className="py-12 text-center text-sm text-muted-foreground">
                  {isUnrenderableImageFile(node.name, previewSession.mimeType)
                    ? t('viewer.unrenderableImageHint')
                    : t('viewer.binaryPreviewHint')}
                </p>
              )}
            </WatermarkShield>
          ) : null}
        </div>
      </DialogContent>
    </Dialog>
  )
}
