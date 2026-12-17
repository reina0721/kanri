import {
  WatermarkProtectionContext,
  type WatermarkProtectionState,
} from '@/components/watermarkProtectionContext'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { ShieldAlert } from 'lucide-react'
import { type ReactNode, useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'

interface WatermarkShieldProps {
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
  const clampedOpacity = Math.max(0.05, Math.min(0.6, opacity || 0.14))
  const clampedFont = Math.max(10, Math.min(36, fontSize || 14))
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="340" height="200">
    <text x="50%" y="50%" dominant-baseline="middle" text-anchor="middle"
      transform="rotate(${rotationDeg} 170 100)"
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
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const active = enabled && Boolean(watermarkText)
  const label = watermarkText ?? ''

  const innerFrameRef = useRef<HTMLElement | null>(null)

  const bgImage = useMemo(
    () =>
      active
        ? buildWatermarkSvgDataUri(
            label,
            previewCfg.watermarkOpacity,
            previewCfg.watermarkRotation,
            previewCfg.watermarkFontSize,
          )
        : '',
    [
      active,
      label,
      previewCfg.watermarkOpacity,
      previewCfg.watermarkRotation,
      previewCfg.watermarkFontSize,
    ],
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
        // Allow Ctrl+C inside unrelated inputs/textareas/dialogs outside this protected shield,
        // while still blocking document-level and in-shield copying.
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
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [disableDownload])

  // Imperatively managed watermark overlay guarded by MutationObserver so casual DevTools
  // removal or style tampering self-heals immediately without crashing React's reconciler.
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
    const ensureOverlayIntact = () => {
      if (healing) return
      healing = true
      try {
        if (!container.contains(overlay)) {
          overlay = createOverlay()
          container.appendChild(overlay)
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

    const observer =
      typeof MutationObserver !== 'undefined'
        ? new MutationObserver(() => {
            ensureOverlayIntact()
          })
        : null

    // Observe only direct childList mutations on container (to detect overlay removal)
    // and attributes on the overlay itself — never subtree mutations on children!
    const observeOverlay = (target: HTMLElement) => {
      observer?.observe(target, {
        attributes: true,
        attributeFilter: ['style', 'class', 'hidden'],
      })
    }

    const ensureOverlayIntactWithReobserve = () => {
      const prev = overlay
      ensureOverlayIntact()
      if (overlay !== prev) {
        observeOverlay(overlay)
      }
    }

    const scopedObserver =
      typeof MutationObserver !== 'undefined'
        ? new MutationObserver(() => {
            ensureOverlayIntactWithReobserve()
          })
        : null

    scopedObserver?.observe(container, { childList: true })
    scopedObserver?.observe(overlay, {
      attributes: true,
      attributeFilter: ['style', 'class', 'hidden'],
    })

    return () => {
      observer?.disconnect()
      scopedObserver?.disconnect()
      if (overlay.parentNode) {
        overlay.parentNode.removeChild(overlay)
      }
    }
  }, [active, bgImage, compact])

  const ctxValue = useMemo<WatermarkProtectionState>(
    () => ({ active, disableDownload, watermarkText: label }),
    [active, disableDownload, label],
  )

  const Frame = compact ? 'span' : 'div'
  const frameClass = compact ? 'relative inline-block max-w-full' : 'relative'
  const protectedMode = active || disableDownload
  return (
    <WatermarkProtectionContext.Provider value={ctxValue}>
      <Frame
        className={disableDownload ? frameClass + ' select-none' : frameClass}
        onContextMenu={disableDownload ? (e) => e.preventDefault() : undefined}
        onDragStart={disableDownload ? (e) => e.preventDefault() : undefined}
        onCopy={disableDownload ? (e) => e.preventDefault() : undefined}
        data-testid={protectedMode ? 'watermark-shield' : undefined}
        data-watermark-active={protectedMode ? active : undefined}
        data-print-protected={protectedMode ? disableDownload : undefined}
      >
        {active && !compact && (
          <div className="mb-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200 print:hidden">
            <ShieldAlert className="size-4 shrink-0" />
            <span>{t('viewer.watermarkNotice')}</span>
          </div>
        )}
        <Frame
          ref={(el) => {
            innerFrameRef.current = el
          }}
          className={frameClass}
        >
          {children}
        </Frame>
      </Frame>
    </WatermarkProtectionContext.Provider>
  )
}
