'use client'

import { ChevronLeft, ChevronRight, Crosshair, LayoutGrid, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { splitSlidesFromMarkdown } from '../utils/frontmatter'
import { WikiReadCanvas } from './WikiReadCanvas'

export interface PresentationModeOverlayProps {
  open: boolean
  title: string
  markdown: string
  onClose: () => void
}

export function PresentationModeOverlay({
  open,
  title,
  markdown,
  onClose,
}: PresentationModeOverlayProps) {
  const { t } = useTranslation('kanri')
  const slides = useMemo(() => splitSlidesFromMarkdown(markdown, title), [markdown, title])
  const [index, setIndex] = useState(0)
  const [laserEnabled, setLaserEnabled] = useState(false)
  const [laserPos, setLaserPos] = useState<{ x: number; y: number } | null>(null)
  const [overviewOpen, setOverviewOpen] = useState(false)

  useEffect(() => {
    if (open) {
      setIndex(0)
      setOverviewOpen(false)
    }
  }, [open])

  const goPrev = useCallback(() => {
    setIndex((i) => Math.max(0, i - 1))
  }, [])

  const goNext = useCallback(() => {
    setIndex((i) => Math.min(Math.max(0, slides.length - 1), i + 1))
  }, [slides.length])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (overviewOpen) setOverviewOpen(false)
        else onClose()
      } else if (e.key === 'ArrowRight' || e.key === ' ' || e.key === 'PageDown') {
        e.preventDefault()
        goNext()
      } else if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
        e.preventDefault()
        goPrev()
      } else if (e.key === 'Home') {
        setIndex(0)
      } else if (e.key === 'End') {
        setIndex(Math.max(0, slides.length - 1))
      } else if (e.key.toLowerCase() === 'l') {
        setLaserEnabled((v) => !v)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open, overviewOpen, onClose, goNext, goPrev, slides.length])

  if (!open) return null

  const activeSlide = slides[index]
  const progressPct = slides.length > 0 ? ((index + 1) / slides.length) * 100 : 0

  return (
    <div
      className={cn(
        'fixed inset-0 z-[100] flex flex-col bg-background text-foreground',
        laserEnabled && 'cursor-none',
      )}
      onPointerMove={(e) => {
        if (laserEnabled) {
          setLaserPos({ x: e.clientX, y: e.clientY })
        }
      }}
      onPointerLeave={() => setLaserPos(null)}
      data-testid="cloud-doc-presentation-overlay"
    >
      {/* Top thin progress bar */}
      <div className="h-1 w-full bg-muted">
        <div
          className="h-full bg-primary transition-all duration-200"
          style={{ width: `${progressPct}%` }}
        />
      </div>

      {/* Subtle floating header */}
      <div className="flex items-center justify-between gap-3 border-b border-border/50 px-6 py-3">
        <span className="truncate text-sm font-medium text-muted-foreground">{title}</span>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            size="sm"
            variant={laserEnabled ? 'secondary' : 'ghost'}
            className={cn('h-8 gap-1.5 text-xs', laserEnabled && 'text-rose-600 dark:text-rose-400')}
            onClick={() => setLaserEnabled((v) => !v)}
          >
            <Crosshair className="size-3.5" />
            <span>{t('cloudDocs.presentation.laser')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant={overviewOpen ? 'secondary' : 'ghost'}
            className="h-8 gap-1.5 text-xs"
            onClick={() => setOverviewOpen((v) => !v)}
          >
            <LayoutGrid className="size-3.5" />
            <span>{t('cloudDocs.presentation.overview')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-8 gap-1.5 text-xs"
            onClick={onClose}
          >
            <X className="size-4" />
            <span>{t('cloudDocs.presentation.exit')}</span>
          </Button>
        </div>
      </div>

      {/* Main Slide Stage or Overview Grid */}
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-10 sm:px-14">
        {slides.length === 0 ? (
          <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
            {t('cloudDocs.presentation.empty')}
          </div>
        ) : overviewOpen ? (
          <div className="mx-auto grid max-w-6xl grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {slides.map((sl) => (
              <button
                key={sl.index}
                type="button"
                onClick={() => {
                  setIndex(sl.index)
                  setOverviewOpen(false)
                }}
                className={cn(
                  'flex flex-col rounded-xl border p-4 text-left transition-all hover:border-primary/60 hover:shadow-md',
                  sl.index === index ? 'border-primary bg-primary/[0.04]' : 'bg-card',
                )}
              >
                <span className="mb-1 tabular-nums text-[11px] font-semibold text-primary">
                  {sl.index + 1}
                </span>
                <span className="truncate text-sm font-semibold">{sl.title}</span>
                <p className="mt-1 line-clamp-3 text-xs text-muted-foreground">
                  {sl.markdown.replace(/^#+\s*/gm, '')}
                </p>
              </button>
            ))}
          </div>
        ) : (
          <div className="mx-auto flex min-h-full max-w-4xl flex-col justify-center">
            <div className="scale-[1.06] origin-top">
              {activeSlide && <WikiReadCanvas markdown={activeSlide.markdown} />}
            </div>
          </div>
        )}
      </div>

      {/* Bottom Slide Navigation Bar */}
      <div className="flex items-center justify-between border-t border-border/50 px-6 py-3">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={index <= 0}
          onClick={goPrev}
          className="h-8 gap-1 text-xs"
        >
          <ChevronLeft className="size-4" />
          {t('cloudDocs.presentation.prev')}
        </Button>

        <span className="tabular-nums text-xs font-medium text-muted-foreground">
          {t('cloudDocs.presentation.slideCounter', {
            current: slides.length > 0 ? index + 1 : 0,
            total: slides.length,
          })}
        </span>

        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={index >= slides.length - 1}
          onClick={goNext}
          className="h-8 gap-1 text-xs"
        >
          {t('cloudDocs.presentation.next')}
          <ChevronRight className="size-4" />
        </Button>
      </div>

      {/* Glowing Laser Pointer Cursor */}
      {laserEnabled && laserPos && (
        <span
          aria-hidden="true"
          className="pointer-events-none fixed z-[120] -translate-x-1/2 -translate-y-1/2 rounded-full bg-rose-500"
          style={{
            left: laserPos.x,
            top: laserPos.y,
            width: 14,
            height: 14,
            boxShadow:
              '0 0 0 4px rgba(244, 63, 94, 0.28), 0 0 18px 6px rgba(244, 63, 94, 0.65)',
          }}
        />
      )}
    </div>
  )
}
