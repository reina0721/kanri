import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { getFileExtension } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { Download, FileText, ListTree, Loader2, Search, ZoomIn, ZoomOut } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ClientPreviewSizeError,
  fetchBoundedArrayBuffer,
  sanitizeRenderedOfficeDom,
} from './clientOfficeUtils'
import type { PdfOutlineEntry } from './PdfCanvasViewer'

export interface DocxNativeViewerProps {
  src: string
  filename: string
  sizeBytes?: number
  maxFileBytes?: number
  canDownload?: boolean
  disableTextSelection?: boolean
  onDownload?: () => void
  onFallbackToPdf?: () => void
  onOutlineChange?: (entries: PdfOutlineEntry[], numPages: number) => void
}

interface HeadingEntry {
  id: string
  text: string
  level: number
}

export function DocxNativeViewer({
  src,
  filename,
  sizeBytes,
  maxFileBytes = 25 * 1024 * 1024,
  canDownload = true,
  disableTextSelection = false,
  onDownload,
  onFallbackToPdf,
  onOutlineChange,
}: DocxNativeViewerProps) {
  const { t } = useTranslation('kanri')
  const hostRef = useRef<HTMLDivElement | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [oversized, setOversized] = useState<{ actual: number; max: number } | null>(null)
  const [zoom, setZoom] = useState(1)
  const [headings, setHeadings] = useState<HeadingEntry[]>([])
  const [showOutline, setShowOutline] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [matchCount, setMatchCount] = useState(0)

  const ext = getFileExtension(filename)

  useEffect(() => {
    if (!onOutlineChange) return
    onOutlineChange(
      headings.map((h) => ({
        title: h.text,
        level: (h.level <= 1 ? 1 : h.level === 2 ? 2 : 3) as 1 | 2 | 3,
        onSelect: () => {
          document.getElementById(h.id)?.scrollIntoView({ behavior: 'smooth' })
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

        if (ext === 'rtf') {
          const rtfMod = await import('rtf.js')
          rtfMod.RTFJS.loggingEnabled(false)
          const doc = new rtfMod.RTFJS.Document(buf, {})
          const elems = await doc.render()
          if (cancelled) return
          const wrapper = document.createElement('div')
          wrapper.className = 'space-y-2 p-6 bg-white text-black rounded shadow-xs max-w-3xl mx-auto'
          for (const el of elems) {
            if (el instanceof HTMLElement) {
              wrapper.appendChild(el)
            }
          }
          host.appendChild(wrapper)
        } else {
          const docx = await import('docx-preview')
          await docx.renderAsync(buf, host, undefined, {
            inWrapper: true,
            ignoreWidth: false,
            ignoreHeight: false,
            breakPages: true,
            renderHeaders: true,
            renderFooters: true,
            renderFootnotes: true,
            renderEndnotes: true,
          })
        }

        if (cancelled) return
        sanitizeRenderedOfficeDom(host)

        // Extract heading outline from rendered DOM
        const nodes = Array.from(host.querySelectorAll('h1, h2, h3, h4, p[class*="heading"]'))
        const toc: HeadingEntry[] = []
        nodes.forEach((node, idx) => {
          const txt = (node.textContent || '').trim()
          if (!txt) return
          const id = `kanri-docx-h-${idx}`
          node.setAttribute('id', id)
          const tag = node.tagName.toLowerCase()
          const lvl = tag.startsWith('h') ? Number(tag[1]) || 1 : 2
          toc.push({ id, text: txt.slice(0, 120), level: lvl })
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
  }, [src, ext, maxFileBytes, sizeBytes, t])

  // Simple read-only in-document search highlighting
  useEffect(() => {
    const host = hostRef.current
    if (!host || loading) return
    const q = searchQuery.trim().toLowerCase()
    const blocks = Array.from(host.querySelectorAll('p, span, td, th, li, h1, h2, h3, h4'))
    let hits = 0
    for (const b of blocks) {
      b.classList.remove('bg-yellow-300/60', 'rounded-xs')
      if (!q) continue
      if (b.children.length === 0 && (b.textContent || '').toLowerCase().includes(q)) {
        b.classList.add('bg-yellow-300/60', 'rounded-xs')
        hits += 1
      }
    }
    setMatchCount(hits)
  }, [searchQuery, loading])

  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg border bg-background"
      data-testid="docx-native-viewer"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
        <div className="flex items-center gap-1.5">
          {headings.length > 0 && (
            <Button
              type="button"
              size="sm"
              variant={showOutline ? 'secondary' : 'ghost'}
              onClick={() => setShowOutline((v) => !v)}
            >
              <ListTree className="mr-1 size-3.5" />
              <span className="text-xs">{t('viewer.outline')}</span>
            </Button>
          )}
          <div className="relative">
            <Search className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('viewer.searchInDocument')}
              className="h-7 w-44 pl-7 text-xs"
            />
          </div>
          {searchQuery.trim() && (
            <span className="font-mono text-[11px] text-muted-foreground">{matchCount}</span>
          )}
        </div>
        <div className="flex items-center gap-1">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setZoom((z) => Math.max(0.75, Number((z - 0.1).toFixed(2))))}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="w-10 text-center font-mono text-[11px]">{Math.round(zoom * 100)}%</span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setZoom((z) => Math.min(1.5, Number((z + 0.1).toFixed(2))))}
          >
            <ZoomIn className="size-3.5" />
          </Button>
        </div>
      </div>

      {oversized ? (
        <div
          className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center text-xs"
          data-testid="docx-native-oversized"
        >
          <FileText className="size-9 text-amber-500/80" />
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
              <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
                {t('viewer.switchToPdfView')}
              </Button>
            )}
            {canDownload && onDownload && (
              <Button type="button" size="sm" onClick={onDownload} className="gap-1.5">
                <Download className="size-4" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        </div>
      ) : error ? (
        <div className="flex flex-col items-center justify-center gap-3 py-12 text-center text-xs">
          <p className="text-destructive">{error}</p>
          {onFallbackToPdf && (
            <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
              {t('viewer.switchToPdfView')}
            </Button>
          )}
        </div>
      ) : (
        <div className="flex min-h-[420px] max-h-[70vh] overflow-hidden">
          {showOutline && headings.length > 0 && (
            <div className="w-56 shrink-0 space-y-1 overflow-y-auto border-r bg-muted/20 p-2 text-xs">
              {headings.map((h) => (
                <button
                  key={h.id}
                  type="button"
                  onClick={() =>
                    document.getElementById(h.id)?.scrollIntoView({ behavior: 'smooth' })
                  }
                  style={{ paddingLeft: `${(h.level - 1) * 10 + 8}px` }}
                  className="block w-full truncate rounded py-1 pr-2 text-left hover:bg-muted"
                >
                  {h.text}
                </button>
              ))}
            </div>
          )}
          <div
            className={`relative flex-1 overflow-auto bg-neutral-100 p-4 dark:bg-neutral-900 ${
              disableTextSelection ? 'select-none' : ''
            }`}
          >
            {loading && (
              <div className="flex justify-center py-16">
                <Loader2 className="size-6 animate-spin text-primary" />
              </div>
            )}
            <div
              ref={hostRef}
              style={{
                transform: `scale(${zoom})`,
                transformOrigin: 'top center',
              }}
            />
          </div>
        </div>
      )}
    </div>
  )
}
