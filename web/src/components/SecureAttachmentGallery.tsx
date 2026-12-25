import { Button } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/config'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { useDialogsStore } from '@/stores/dialogs'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { QueryClient, QueryClientContext, useQuery } from '@tanstack/react-query'
import { Download, Eye, FileText, Image as ImageIcon, Loader2 } from 'lucide-react'
import { useContext, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export interface SecureAttachmentItem {
  blobHash: string
  filename: string
  mimeType: string
  sizeBytes: number
}

interface SecureAttachmentGalleryProps {
  attachments: SecureAttachmentItem[]
  onRequestPreviewUrl: (blobHash: string) => Promise<{ url: string }>
  onRequestDownloadUrl?: (blobHash: string) => Promise<{ url: string }>
  canDownload?: boolean
}

function ImageAttachmentThumb({
  att,
  onRequestPreviewUrl,
  onOpenLightbox,
}: {
  att: SecureAttachmentItem
  onRequestPreviewUrl: (blobHash: string) => Promise<{ url: string }>
  onOpenLightbox: (src: string, alt: string) => void
}) {
  const fetcherRef = useRef(onRequestPreviewUrl)
  useEffect(() => {
    fetcherRef.current = onRequestPreviewUrl
  }, [onRequestPreviewUrl])
  const streamGrantTtlSeconds = useSiteConfigStore(
    (s) => s.config.preview.streamGrantTtlSeconds ?? 300,
  )
  const appQueryClient = useContext(QueryClientContext)
  const fallbackQueryClient = useMemo(
    () =>
      appQueryClient
        ? undefined
        : new QueryClient({ defaultOptions: { queries: { retry: false } } }),
    [appQueryClient],
  )
  const activeQueryClient = appQueryClient ?? fallbackQueryClient

  const thumbQ = useQuery(
    {
      queryKey: ['secure-attachment-preview', att.blobHash],
      queryFn: async () => {
        const g = await fetcherRef.current(att.blobHash)
        return resolveApiUrl(g.url)
      },
      staleTime: Math.max(30_000, (streamGrantTtlSeconds - 60) * 1000),
      gcTime: Math.max(60_000, streamGrantTtlSeconds * 1000),
      retry: false,
      refetchOnWindowFocus: false,
    },
    activeQueryClient,
  )

  const src = thumbQ.data ?? null
  const loading = thumbQ.isPending

  return (
    <button
      type="button"
      onClick={() => {
        if (src) onOpenLightbox(src, att.filename)
      }}
      disabled={!src}
      className="group relative flex h-16 w-20 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted/40 transition-all hover:border-primary/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      title={att.filename}
      data-testid={`attachment-thumb-${att.blobHash.slice(0, 8)}`}
    >
      {loading ? (
        <Loader2 className="size-4 animate-spin text-muted-foreground" />
      ) : src ? (
        <>
          <img
            src={src}
            alt={att.filename}
            className="h-full w-full object-cover transition-transform group-hover:scale-105"
          />
          <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 text-white opacity-0 transition-all group-hover:bg-black/30 group-hover:opacity-100">
            <Eye className="size-4" />
          </span>
        </>
      ) : (
        <ImageIcon className="size-4 text-muted-foreground" />
      )}
    </button>
  )
}

export function SecureAttachmentGallery({
  attachments,
  onRequestPreviewUrl,
  onRequestDownloadUrl,
  canDownload = true,
}: SecureAttachmentGalleryProps) {
  const { t } = useTranslation('kanri')
  const openDialog = useDialogsStore((s) => s.openDialog)
  const [downloadingHash, setDownloadingHash] = useState<string | null>(null)

  if (!attachments || attachments.length === 0) return null

  const images = attachments.filter((a) => a.mimeType.startsWith('image/'))
  const files = attachments.filter((a) => !a.mimeType.startsWith('image/'))

  const handleDownload = async (att: SecureAttachmentItem) => {
    if (!onRequestDownloadUrl || !canDownload) return
    setDownloadingHash(att.blobHash)
    try {
      const grant = await onRequestDownloadUrl(att.blobHash)
      const resolved = resolveApiUrl(grant.url)
      const a = document.createElement('a')
      a.href = resolved
      a.download = att.filename
      a.rel = 'noopener noreferrer'
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDownloadingHash(null)
    }
  }

  return (
    <div className="mt-2 space-y-1.5" data-testid="secure-attachment-gallery">
      {images.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {images.map((att) => (
            <div key={att.blobHash} className="flex flex-col items-start gap-0.5">
              <ImageAttachmentThumb
                att={att}
                onRequestPreviewUrl={onRequestPreviewUrl}
                onOpenLightbox={(src, alt) =>
                  openDialog(DIALOG_IMAGE_PREVIEW, {
                    src,
                    alt,
                    disableDownload: !canDownload,
                  })
                }
              />
              {canDownload && onRequestDownloadUrl && (
                <button
                  type="button"
                  onClick={() => void handleDownload(att)}
                  className="max-w-20 truncate text-[10px] text-muted-foreground hover:text-primary hover:underline"
                  title={att.filename}
                >
                  {att.filename}
                </button>
              )}
            </div>
          ))}
        </div>
      )}

      {files.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {files.map((att) => (
            <div
              key={att.blobHash}
              className="inline-flex max-w-full items-center gap-1.5 rounded-md border bg-muted/30 px-2 py-1 text-xs"
            >
              <FileText className="size-3.5 shrink-0 text-muted-foreground" />
              <span className="max-w-[160px] truncate font-medium" title={att.filename}>
                {att.filename}
              </span>
              <span className="shrink-0 text-[10px] text-muted-foreground">
                {formatBytes(att.sizeBytes)}
              </span>
              {canDownload && onRequestDownloadUrl && (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="h-5 w-5 shrink-0"
                  disabled={downloadingHash === att.blobHash}
                  onClick={() => void handleDownload(att)}
                  aria-label={t('common.download')}
                >
                  {downloadingHash === att.blobHash ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : (
                    <Download className="size-3" />
                  )}
                </Button>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
