'use client'

import React, { useCallback, useEffect, useRef, useState } from 'react'
import type { Book, NavItem, Rendition } from 'epubjs'
import {
  AlertTriangle,
  BookOpen,
  ChevronLeft,
  ChevronRight,
  ListTree,
  Loader2,
  Minus,
  Plus,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useWatermarkProtection } from './WatermarkShield'
import './i18n'

export interface EpubChapterItem {
  id: string
  label: string
  level: 1 | 2 | 3
  active: boolean
  onSelect: () => void
}

export interface EpubBookViewerProps {
  src: string
  title: string
  disableTextSelection?: boolean
  onChaptersChange?: (chapters: EpubChapterItem[]) => void
}

export function EpubBookViewer({
  src,
  title,
  disableTextSelection = false,
  onChaptersChange,
}: EpubBookViewerProps) {
  const { t } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const selectionLocked = disableTextSelection || protection.preventCopyDownload

  const viewerRef = useRef<HTMLDivElement | null>(null)
  const bookRef = useRef<Book | null>(null)
  const renditionRef = useRef<Rendition | null>(null)

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [toc, setToc] = useState<NavItem[]>([])
  const [tocOpen, setTocOpen] = useState(true)
  const [fontSizePct, setFontSizePct] = useState(100)
  const [currentHref, setCurrentHref] = useState('')

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    setLoading(true)
    setError(null)
    setToc([])

    async function loadEpub() {
      try {
        const res = await fetch(src, { credentials: 'include', signal: ctrl.signal })
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        const buf = await res.arrayBuffer()
        if (cancelled) return

        const host = viewerRef.current
        if (!host) return
        host.replaceChildren()

        const epubMod = await import('epubjs')
        const ePub = epubMod.default
        const book = ePub(buf)
        bookRef.current = book

        const rendition = book.renderTo(host, {
          width: '100%',
          height: '100%',
          spread: 'none',
          flow: 'paginated',
        })
        renditionRef.current = rendition

        rendition.on('relocated', (loc: { start?: { href?: string } }) => {
          if (!cancelled && loc?.start?.href) {
            setCurrentHref(loc.start.href)
          }
        })

        await rendition.display()
        if (cancelled) {
          book.destroy()
          return
        }

        try {
          const nav = await book.loaded.navigation
          if (!cancelled && Array.isArray(nav?.toc)) {
            setToc(nav.toc)
          }
        } catch {
          // Optional navigation TOC
        }

        if (!cancelled) setLoading(false)
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('viewer.epubLoadFailed'))
          setLoading(false)
        }
      }
    }

    void loadEpub()
    return () => {
      cancelled = true
      ctrl.abort()
      try {
        renditionRef.current?.destroy()
        bookRef.current?.destroy()
      } catch {
        // ignore teardown errors
      }
      renditionRef.current = null
      bookRef.current = null
    }
  }, [src, t])

  useEffect(() => {
    const rendition = renditionRef.current
    if (!rendition) return
    try {
      rendition.themes.fontSize(`${fontSizePct}%`)
      if (selectionLocked) {
        rendition.themes.default({
          body: { 'user-select': 'none', '-webkit-user-select': 'none' },
        })
      }
    } catch {
      // ignore before iframe attaches
    }
  }, [fontSizePct, selectionLocked, loading])

  const goPrev = useCallback(() => {
    void renditionRef.current?.prev()
  }, [])

  const goNext = useCallback(() => {
    void renditionRef.current?.next()
  }, [])

  const jumpToHref = useCallback((href: string) => {
    void renditionRef.current?.display(href)
  }, [])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      if (target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) return
      if (e.key === 'ArrowLeft') goPrev()
      else if (e.key === 'ArrowRight') goNext()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [goPrev, goNext])

  useEffect(() => {
    if (!onChaptersChange) return
    const flat: EpubChapterItem[] = []
    const walk = (items: NavItem[], depth: number) => {
      for (const item of items) {
        const lvl = (depth <= 0 ? 1 : depth === 1 ? 2 : 3) as 1 | 2 | 3
        const active = Boolean(
          currentHref && item.href && currentHref.includes(item.href.split('#')[0] || ''),
        )
        flat.push({
          id: item.id || item.href,
          label: item.label?.trim() || item.href,
          level: lvl,
          active,
          onSelect: () => jumpToHref(item.href),
        })
        if (item.subitems?.length) walk(item.subitems, depth + 1)
      }
    }
    walk(toc, 0)
    onChaptersChange(flat)
  }, [onChaptersChange, toc, currentHref, jumpToHref])

  const renderTocItems = (items: NavItem[], depth = 0): React.ReactNode =>
    items.map((item) => {
      const active =
        Boolean(currentHref && item.href && currentHref.includes(item.href.split('#')[0] || ''))
      return (
        <div key={item.id || item.href}>
          <button
            type="button"
            onClick={() => jumpToHref(item.href)}
            style={{ paddingLeft: `${depth * 12 + 8}px` }}
            className={cn(
              'w-full truncate rounded py-1 pr-2 text-left text-xs transition-colors',
              active
                ? 'bg-primary/10 font-medium text-primary'
                : 'text-foreground/80 hover:bg-muted',
            )}
          >
            {item.label?.trim() || item.href}
          </button>
          {item.subitems && item.subitems.length > 0 && renderTocItems(item.subitems, depth + 1)}
        </div>
      )
    })

  return (
    <div
      className={cn(
        'flex flex-col overflow-hidden rounded-xl border border-border/70 bg-background',
        selectionLocked && 'select-none',
      )}
      data-testid="epub-book-viewer"
      aria-label={title}
    >
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex items-center gap-1.5">
          {toc.length > 0 && (
            <Button
              size="sm"
              variant={tocOpen ? 'secondary' : 'outline'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setTocOpen((v) => !v)}
            >
              <ListTree className="size-3.5" />
              <span>{t('viewer.epubChapters')}</span>
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            className="h-7 px-2"
            onClick={goPrev}
            disabled={loading}
            data-testid="epub-prev-btn"
          >
            <ChevronLeft className="size-3.5" />
            <span className="hidden sm:inline">{t('viewer.prevPage')}</span>
          </Button>
          <Button
            size="sm"
            variant="outline"
            className="h-7 px-2"
            onClick={goNext}
            disabled={loading}
            data-testid="epub-next-btn"
          >
            <span className="hidden sm:inline">{t('viewer.nextPage')}</span>
            <ChevronRight className="size-3.5" />
          </Button>
        </div>

        <div className="flex items-center gap-1">
          <BookOpen className="mr-1 hidden size-3.5 text-muted-foreground sm:inline" />
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setFontSizePct((s) => Math.max(80, s - 10))}
            aria-label={t('viewer.zoomOut')}
          >
            <Minus className="size-3.5" />
          </Button>
          <span className="w-10 text-center font-mono text-[11px] tabular-nums">
            {fontSizePct}%
          </span>
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setFontSizePct((s) => Math.min(160, s + 10))}
            aria-label={t('viewer.zoomIn')}
          >
            <Plus className="size-3.5" />
          </Button>
        </div>
      </div>

      {error ? (
        <div
          className="flex flex-col items-center justify-center gap-2 py-14 text-center text-sm text-destructive"
          data-testid="epub-viewer-error"
        >
          <AlertTriangle className="size-6" />
          <p>{error}</p>
        </div>
      ) : (
        <div className="flex h-[74vh] min-h-[500px] overflow-hidden">
          {tocOpen && toc.length > 0 && (
            <aside
              className="hidden w-56 shrink-0 space-y-0.5 overflow-y-auto border-r bg-muted/20 p-2 sm:block"
              data-testid="epub-toc-sidebar"
            >
              {renderTocItems(toc)}
            </aside>
          )}
          <div className="relative flex-1 bg-white dark:bg-neutral-950">
            {loading && (
              <div className="absolute inset-0 z-10 flex items-center justify-center bg-background/70">
                <Loader2 className="size-6 animate-spin text-primary" />
              </div>
            )}
            <div ref={viewerRef} className="h-full w-full" />
          </div>
        </div>
      )}
    </div>
  )
}
