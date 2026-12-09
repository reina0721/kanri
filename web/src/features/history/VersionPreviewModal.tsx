import { WatermarkShield } from '@/components/WatermarkShield'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { ImageLightbox } from '@/features/preview/ImageLightbox'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { PdfCanvasViewer } from '@/features/preview/PdfCanvasViewer'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { PreviewSessionPayload, SpaceNode, TextContentPayload } from '@/lib/api/types'
import {
  isAudioFile,
  isEditableTextFile,
  isImageFile,
  isMarkdownFile,
  isPdfFile,
  isVideoFile,
} from '@/lib/capabilities'
import { Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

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
                <PdfCanvasViewer
                  src={resolveApiUrl(previewSession.streamUrl)}
                  title={node.name}
                />
              ) : isAudioFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <div className="flex justify-center py-10">
                  <audio
                    controls
                    controlsList={previewSession.canDownload ? undefined : 'nodownload'}
                    src={resolveApiUrl(previewSession.streamUrl)}
                    className="w-full max-w-lg"
                  />
                </div>
              ) : isVideoFile(node.name, previewSession.mimeType, previewSession.previewKind) ? (
                <div className="flex justify-center bg-black/90 p-2 rounded-lg">
                  <video
                    controls
                    controlsList={previewSession.canDownload ? undefined : 'nodownload'}
                    src={resolveApiUrl(previewSession.streamUrl)}
                    className="max-h-[65vh] max-w-full rounded"
                  />
                </div>
              ) : (
                <p className="py-12 text-center text-sm text-muted-foreground">
                  {t('viewer.binaryPreviewHint')}
                </p>
              )}
            </WatermarkShield>
          ) : null}
        </div>
      </DialogContent>
    </Dialog>
  )
}
