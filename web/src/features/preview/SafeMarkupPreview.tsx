import { sanitizeHtmlToReact, sanitizeSvgMarkup } from '@/features/preview/sanitizeMarkup'
import { ShieldCheck } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

interface SafeMarkupPreviewProps {
  kind: 'html' | 'svg'
  content: string
  title: string
}

export function SafeMarkupPreview({ kind, content, title }: SafeMarkupPreviewProps) {
  const { t } = useTranslation('kanri')

  const svgDataUri = useMemo(() => {
    if (kind !== 'svg') return null
    const clean = sanitizeSvgMarkup(content)
    if (!clean) return null
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(clean)}`
  }, [kind, content])

  const sanitizedHtmlNodes = useMemo(() => {
    if (kind !== 'html') return null
    return sanitizeHtmlToReact(content)
  }, [kind, content])

  return (
    <div className="space-y-2 p-3" data-testid="safe-markup-preview">
      <div className="flex items-center gap-1.5 rounded-lg border border-border/60 bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground">
        <ShieldCheck className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
        <span>{t('viewer.sandboxedPreviewNotice')}</span>
      </div>

      {kind === 'svg' ? (
        svgDataUri ? (
          <div className="flex min-h-[360px] items-center justify-center rounded-lg border bg-[radial-gradient(hsl(var(--border))_1px,transparent_1px)] [background-size:16px_16px] p-6">
            <img
              src={svgDataUri}
              alt={title}
              className="max-h-[70vh] max-w-full object-contain"
              data-testid="safe-svg-preview-img"
            />
          </div>
        ) : (
          <p className="py-12 text-center text-xs text-muted-foreground">
            {t('viewer.previewLoadFailed')}
          </p>
        )
      ) : (
        <article
          aria-label={title}
          className="prose prose-sm max-w-none min-h-[60vh] overflow-auto rounded-lg border bg-card px-6 py-5 text-foreground dark:prose-invert"
          data-testid="safe-html-preview"
        >
          {sanitizedHtmlNodes}
        </article>
      )}
    </div>
  )
}
