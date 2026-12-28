'use client'

import React, { createContext, useContext, useEffect, useMemo, useRef } from 'react'
import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import './i18n'

export interface WatermarkProtectionState {
  active: boolean
  preventCopyDownload: boolean
  watermarkText?: string
}

export const WatermarkProtectionContext = createContext<WatermarkProtectionState>({
  active: false,
  preventCopyDownload: false,
})

export function useWatermarkProtection(): WatermarkProtectionState {
  return useContext(WatermarkProtectionContext)
}

export interface WatermarkShieldProps {
  enabled?: boolean
  text?: string
  opacity?: number
  rotation?: number
  fontSize?: number
  preventCopyDownload?: boolean
  compact?: boolean
  className?: string
  children: React.ReactNode
}

function escapeXml(raw: string): string {
  return raw
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&apos;')
}

function buildWatermarkSvgDataUri(
  text: string,
  opacity: number,
  rotationDeg: number,
  fontSize: number,
): string {
  const safe = escapeXml(text)
  const clampedOpacity = Math.max(0.04, Math.min(0.6, Number.isFinite(opacity) ? opacity : 0.14))
  const clampedFont = Math.max(10, Math.min(36, Number.isFinite(fontSize) ? fontSize : 14))
  const clampedRotation = Number.isFinite(rotationDeg) ? rotationDeg : -24
  // Estimate generous tile width so long CJK + Latin watermarks never clip
  const approxWidth = Math.max(320, Math.min(540, Math.round(text.length * clampedFont * 0.95 + 120)))
  const tileHeight = Math.max(190, Math.round(approxWidth * 0.56))
  const cx = Math.round(approxWidth / 2)
  const cy = Math.round(tileHeight / 2)
  const fontFamily =
    "PingFang SC, Hiragino Sans GB, Microsoft YaHei, Hiragino Sans, Apple SD Gothic Neo, Noto Sans SC, Inter, system-ui, sans-serif"

  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${approxWidth}" height="${tileHeight}">
    <text x="50%" y="50%" dominant-baseline="middle" text-anchor="middle"
      transform="rotate(${clampedRotation} ${cx} ${cy})"
      fill="rgba(120, 128, 140, ${clampedOpacity})"
      font-family="${fontFamily}"
      font-size="${clampedFont}"
      font-weight="600">${safe}</text>
  </svg>`
  return `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`
}

export function WatermarkShield({
  enabled = false,
  text = '',
  opacity = 0.14,
  rotation = -24,
  fontSize = 14,
  preventCopyDownload = false,
  compact = false,
  className,
  children,
}: WatermarkShieldProps) {
  const { t } = useTranslation('kanri')
  const trimmedText = text.trim()
  const active = Boolean(enabled && trimmedText)
  const innerFrameRef = useRef<HTMLElement | null>(null)

  const bgImage = useMemo(
    () => (active ? buildWatermarkSvgDataUri(trimmedText, opacity, rotation, fontSize) : ''),
    [active, trimmedText, opacity, rotation, fontSize],
  )

  // Block Ctrl/Cmd+S, Ctrl/Cmd+P, and in-shield Ctrl/Cmd+C when preventCopyDownload is active
  useEffect(() => {
    if (!preventCopyDownload) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey)) return
      const key = e.key.toLowerCase()
      if (key === 's' || key === 'p') {
        e.preventDefault()
        e.stopPropagation()
        return
      }
      if (key === 'c') {
        const frame = innerFrameRef.current
        const targetEl = e.target instanceof HTMLElement ? e.target : null
        const targetInsideFrame = Boolean(frame && targetEl && frame.contains(targetEl))
        const isEditableOutsideFrame = Boolean(
          targetEl &&
            !targetInsideFrame &&
            (['INPUT', 'TEXTAREA', 'SELECT'].includes(targetEl.tagName) ||
              targetEl.isContentEditable ||
              targetEl.closest('[role="dialog"]')),
        )
        if (!isEditableOutsideFrame) {
          e.preventDefault()
          e.stopPropagation()
        }
      }
    }
    const onBeforePrint = () => {
      document.documentElement.setAttribute('data-kanri-print-blocked', 'true')
    }
    const onAfterPrint = () => {
      document.documentElement.removeAttribute('data-kanri-print-blocked')
    }

    window.addEventListener('keydown', onKeyDown, true)
    window.addEventListener('beforeprint', onBeforePrint)
    window.addEventListener('afterprint', onAfterPrint)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
      window.removeEventListener('beforeprint', onBeforePrint)
      window.removeEventListener('afterprint', onAfterPrint)
      document.documentElement.removeAttribute('data-kanri-print-blocked')
    }
  }, [preventCopyDownload])

  // Imperatively managed watermark overlay guarded by MutationObserver so DevTools
  // removal or inline style tampering self-heals immediately without breaking React reconciler.
  useEffect(() => {
    const container = innerFrameRef.current
    if (!active || !bgImage || !container) return

    const tag = compact ? 'span' : 'div'
    const baseClass =
      'pointer-events-none absolute inset-0 z-20 rounded-lg print:fixed print:inset-0 print:block'

    const applyOverlayStyles = (el: HTMLElement) => {
      el.setAttribute('aria-hidden', 'true')
      el.setAttribute('data-testid', 'watermark-shield-overlay')
      el.removeAttribute('hidden')
      el.className = baseClass
      el.style.position = 'absolute'
      el.style.inset = '0'
      el.style.display = 'block'
      el.style.visibility = 'visible'
      el.style.opacity = '1'
      el.style.pointerEvents = 'none'
      el.style.zIndex = '20'
      el.style.backgroundImage = bgImage
      el.style.backgroundRepeat = 'repeat'
    }

    const createOverlay = (): HTMLElement => {
      const el = document.createElement(tag)
      applyOverlayStyles(el)
      return el
    }

    let overlay: HTMLElement = createOverlay()
    container.appendChild(overlay)

    let healing = false
    let observer: MutationObserver | null = null

    const attachObserver = () => {
      if (!observer) return
      observer.observe(container, { childList: true })
      observer.observe(overlay, {
        attributes: true,
        attributeFilter: ['style', 'class', 'hidden'],
      })
    }

    const ensureOverlayIntact = () => {
      if (healing) return
      healing = true
      try {
        if (!container.contains(overlay)) {
          overlay = createOverlay()
          container.appendChild(overlay)
          observer?.disconnect()
          attachObserver()
          return
        }
        const st = overlay.style
        if (
          overlay.hasAttribute('hidden') ||
          overlay.className !== baseClass ||
          st.display !== 'block' ||
          st.visibility !== 'visible' ||
          st.opacity !== '1' ||
          st.pointerEvents !== 'none' ||
          !st.backgroundImage
        ) {
          applyOverlayStyles(overlay)
        }
      } finally {
        healing = false
      }
    }

    if (typeof MutationObserver !== 'undefined') {
      observer = new MutationObserver(() => {
        ensureOverlayIntact()
      })
      attachObserver()
    }

    return () => {
      observer?.disconnect()
      if (overlay.parentNode) {
        overlay.parentNode.removeChild(overlay)
      }
    }
  }, [active, bgImage, compact])

  const ctxValue = useMemo<WatermarkProtectionState>(
    () => ({
      active,
      preventCopyDownload,
      watermarkText: trimmedText || undefined,
    }),
    [active, preventCopyDownload, trimmedText],
  )

  const Frame = compact ? 'span' : 'div'
  const frameClass = compact ? 'relative inline-block max-w-full' : 'relative'
  const protectedMode = active || preventCopyDownload

  return (
    <WatermarkProtectionContext.Provider value={ctxValue}>
      {preventCopyDownload && (
        <style>{`@media print { [data-kanri-shield-body="protected"] { display: none !important; } [data-kanri-print-shield-banner="true"] { display: flex !important; } }`}</style>
      )}
      <Frame
        className={cn(frameClass, preventCopyDownload && 'select-none', className)}
        onContextMenu={preventCopyDownload ? (e) => e.preventDefault() : undefined}
        onDragStart={preventCopyDownload ? (e) => e.preventDefault() : undefined}
        onCopy={preventCopyDownload ? (e) => e.preventDefault() : undefined}
        data-testid={protectedMode ? 'watermark-shield' : undefined}
        data-watermark-active={protectedMode ? active : undefined}
        data-print-protected={protectedMode ? preventCopyDownload : undefined}
      >
        {active && !compact && (
          <div className="mb-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200 print:hidden">
            <ShieldAlert className="size-4 shrink-0" />
            <span>{t('viewer.watermarkNotice')}</span>
          </div>
        )}
        {preventCopyDownload && (
          <div
            data-kanri-print-shield-banner="true"
            className="hidden items-center justify-center rounded-lg border border-border p-12 text-center text-sm font-medium text-foreground"
          >
            {t('previewExt.printBlockedNotice')}
          </div>
        )}
        <Frame
          ref={(el) => {
            innerFrameRef.current = el
          }}
          data-kanri-shield-body={preventCopyDownload ? 'protected' : undefined}
          className={frameClass}
        >
          {children}
        </Frame>
      </Frame>
    </WatermarkProtectionContext.Provider>
  )
}
