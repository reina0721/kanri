'use client'

import './i18n'
import { type ReactNode, useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldAlert } from 'lucide-react'
import { useBootstrap } from '@/providers/AppProviders'

export interface WatermarkShieldProps {
  enabled: boolean
  watermarkText?: string
  disableDownload?: boolean
  compact?: boolean
  children: ReactNode
}

function buildWatermarkSvgDataUri(
  text: string,
  opacity: number,
  rotationDeg: number,
  fontSize: number,
): string {
  const safe = text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
  const clampedOpacity = Math.max(0.06, Math.min(0.55, opacity || 0.14))
  const clampedFont = Math.max(10, Math.min(34, fontSize || 14))
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="190">
    <text x="50%" y="50%" dominant-baseline="middle" text-anchor="middle"
      transform="rotate(${rotationDeg} 160 95)"
      fill="rgba(120, 128, 140, ${clampedOpacity})"
      font-family="Inter, system-ui, sans-serif"
      font-size="${clampedFont}"
      font-weight="600">${safe}</text>
  </svg>`
  return `url("data:image/svg+xml;utf8,${encodeURIComponent(svg)}")`
}

export function WatermarkShield({
  enabled,
  watermarkText,
  disableDownload = false,
  compact = false,
  children,
}: WatermarkShieldProps) {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const previewCfg = siteConfig.preview as Record<string, unknown>

  const active = enabled && Boolean(watermarkText)
  const label = watermarkText ?? ''
  const innerFrameRef = useRef<HTMLDivElement | null>(null)

  const opacity =
    typeof previewCfg.watermarkOpacity === 'number' ? previewCfg.watermarkOpacity : 0.14
  const rotation =
    typeof previewCfg.watermarkRotation === 'number' ? previewCfg.watermarkRotation : -28
  const fontSize =
    typeof previewCfg.watermarkFontSize === 'number' ? previewCfg.watermarkFontSize : 14

  const bgImage = useMemo(
    () => (active ? buildWatermarkSvgDataUri(label, opacity, rotation, fontSize) : ''),
    [active, label, opacity, rotation, fontSize],
  )

  useEffect(() => {
    if (!disableDownload) return
    const onKeyDown = (e: KeyboardEvent) => {
      const k = e.key.toLowerCase()
      if (!(e.ctrlKey || e.metaKey)) return
      if (k === 's' || k === 'p') {
        e.preventDefault()
        e.stopPropagation()
        return
      }
      if (k === 'c') {
        const frame = innerFrameRef.current
        const targetEl = e.target instanceof HTMLElement ? e.target : null
        const targetInsideFrame = Boolean(frame && targetEl && frame.contains(targetEl))
        const isEditableOutside = Boolean(
          targetEl &&
            !targetInsideFrame &&
            (['INPUT', 'TEXTAREA', 'SELECT'].includes(targetEl.tagName) ||
              targetEl.isContentEditable ||
              targetEl.closest('[role="dialog"]')),
        )
        if (!isEditableOutside) {
          e.preventDefault()
          e.stopPropagation()
        }
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [disableDownload])

  // Imperative overlay with MutationObserver self-healing
  useEffect(() => {
    const container = innerFrameRef.current
    if (!active || !bgImage || !container) return

    const baseClass =
      'pointer-events-none absolute inset-0 z-20 rounded-lg print:fixed print:inset-0 print:block'

    const applyStyles = (el: HTMLDivElement) => {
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

    let overlay = document.createElement('div')
    applyStyles(overlay)
    container.appendChild(overlay)

    let healing = false
    const observer =
      typeof MutationObserver !== 'undefined'
        ? new MutationObserver(() => {
            if (healing) return
            healing = true
            try {
              if (!container.contains(overlay)) {
                overlay = document.createElement('div')
                applyStyles(overlay)
                container.appendChild(overlay)
                observer?.observe(overlay, {
                  attributes: true,
                  attributeFilter: ['style', 'class', 'hidden'],
                })
                return
              }
              const st = overlay.style
              if (
                overlay.hasAttribute('hidden') ||
                overlay.className !== baseClass ||
                st.display !== 'block' ||
                st.visibility !== 'visible' ||
                st.opacity !== '1' ||
                !st.backgroundImage
              ) {
                applyStyles(overlay)
              }
            } finally {
              healing = false
            }
          })
        : null

    observer?.observe(container, { childList: true })
    observer?.observe(overlay, {
      attributes: true,
      attributeFilter: ['style', 'class', 'hidden'],
    })

    return () => {
      observer?.disconnect()
      if (overlay.parentNode) {
        overlay.parentNode.removeChild(overlay)
      }
    }
  }, [active, bgImage])

  const protectedMode = active || disableDownload

  return (
    <div
      className={disableDownload ? 'relative select-none' : 'relative'}
      onContextMenu={disableDownload ? (e) => e.preventDefault() : undefined}
      onDragStart={disableDownload ? (e) => e.preventDefault() : undefined}
      onCopy={disableDownload ? (e) => e.preventDefault() : undefined}
      data-testid={protectedMode ? 'watermark-shield' : undefined}
      data-watermark-active={protectedMode ? active : undefined}
    >
      {active && !compact && (
        <div className="mb-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200 print:hidden">
          <ShieldAlert className="size-4 shrink-0" />
          <span>{t('viewer.watermarkNotice')}</span>
        </div>
      )}
      <div ref={innerFrameRef} className="relative">
        {children}
      </div>
    </div>
  )
}
