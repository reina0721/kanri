import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { isKanriApiUrl, versionAssetSrc } from '@/lib/assetSrc'
import i18next from '@/lib/i18n'
import { ExternalLink, FileText, Loader2 } from 'lucide-react'
import { lazy, Suspense, useMemo } from 'react'

const PdfCanvasViewer = lazy(() =>
  import('./PdfCanvasViewer').then((m) => ({ default: m.PdfCanvasViewer })),
)

type MarkdownPdfEmbedProps = React.ImgHTMLAttributes<HTMLImageElement> & {
  resolveAssetUrl?: (src: string) => string
}

function fileNameOf(src: string): string {
  const path = src.split(/[?#]/)[0]
  const name = path.slice(path.lastIndexOf('/') + 1)
  try {
    return decodeURIComponent(name)
  } catch {
    return name
  }
}

export function MarkdownPdfEmbed({
  src = '',
  alt,
  width,
  resolveAssetUrl,
}: MarkdownPdfEmbedProps) {
  const { disableDownload } = useWatermarkProtection()
  const resolvedSrc = useMemo(
    () => resolveAssetUrl?.(src) ?? src,
    [resolveAssetUrl, src],
  )
  const versionedSrc = useMemo(
    () => versionAssetSrc(resolvedSrc),
    [resolvedSrc],
  )
  const openLabel = i18next.t('imagePreview.openInNewTab', { ns: 'viewer' })

  if (!isKanriApiUrl(versionedSrc)) {
    const fileName = fileNameOf(resolvedSrc)
    const title = alt || fileName
    if (disableDownload) {
      return (
        <span className="markdown-pdf-embed" style={width ? { width } : undefined}>
          <span className="markdown-pdf-card">
            <FileText size={20} className="markdown-pdf-card__icon" />
            <span className="markdown-pdf-card__body">
              <span className="markdown-pdf-card__title">{title}</span>
            </span>
          </span>
        </span>
      )
    }
    return (
      <span className="markdown-pdf-embed" style={width ? { width } : undefined}>
        <a
          href={versionedSrc}
          target="_blank"
          rel="noopener noreferrer"
          className="markdown-pdf-card"
        >
          <FileText size={20} className="markdown-pdf-card__icon" />
          <span className="markdown-pdf-card__body">
            <span className="markdown-pdf-card__title">{title}</span>
            <span className="markdown-pdf-card__meta">
              {alt && fileName ? `${fileName} · ` : ''}
              {openLabel}
            </span>
          </span>
          <ExternalLink size={14} className="markdown-pdf-card__arrow ml-auto" />
        </a>
      </span>
    )
  }

  return (
    <span className="markdown-pdf-embed block" style={{ width: width || '100%' }}>
      <Suspense
        fallback={
          <span className="flex items-center justify-center py-8 text-muted-foreground">
            <Loader2 className="size-5 animate-spin" />
          </span>
        }
      >
        <PdfCanvasViewer
          src={versionedSrc}
          title={alt || i18next.t('pdfEmbed.defaultTitle', { ns: 'viewer' })}
        />
      </Suspense>
      {!disableDownload && (
        <a
          href={versionedSrc}
          target="_blank"
          rel="noopener noreferrer"
          className="markdown-pdf-embed__open-link"
        >
          <ExternalLink size={14} />
          {openLabel}
        </a>
      )}
    </span>
  )
}
