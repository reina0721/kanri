import {
  WatermarkProtectionContext,
  type WatermarkProtectionState,
} from '@/components/watermarkProtectionContext'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { ShieldAlert } from 'lucide-react'
import { type ReactNode, useEffect, useMemo, useState } from 'react'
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
  const active = enabled || disableDownload

  const [minuteTick, setMinuteTick] = useState(() => Math.floor(Date.now() / 60000))

  useEffect(() => {
    if (!active) return
    const timer = window.setInterval(() => {
      setMinuteTick(Math.floor(Date.now() / 60000))
    }, 60_000)
    return () => window.clearInterval(timer)
  }, [active])

  const label = useMemo(() => {
    const base = watermarkText?.trim() || 'Kanri Protected'
    const d = new Date(minuteTick * 60000)
    const dateStr = d.toISOString().slice(0, 16).replace('T', ' ')
    // Avoid duplicating timestamp if server watermark already carries one
    if (/\d{4}-\d{2}-\d{2}/.test(base)) {
      return base
    }
    return `${base} · ${dateStr}`
  }, [watermarkText, minuteTick])

  const bgImage = useMemo(
    () =>
      active
        ? buildWatermarkSvgDataUri(
            label,
            previewCfg.watermarkOpacity,
            previewCfg.watermarkRotationDeg,
            previewCfg.watermarkFontSize,
          )
        : '',
    [active, label, previewCfg.watermarkOpacity, previewCfg.watermarkRotationDeg, previewCfg.watermarkFontSize],
  )

  useEffect(() => {
    if (!active) return
    const onKeyDown = (e: KeyboardEvent) => {
      const k = e.key.toLowerCase()
      if ((e.ctrlKey || e.metaKey) && (k === 's' || k === 'p' || (disableDownload && k === 'c'))) {
        e.preventDefault()
        e.stopPropagation()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [active, disableDownload])

  const ctxValue = useMemo<WatermarkProtectionState>(
    () => ({ active, disableDownload, watermarkText: label }),
    [active, disableDownload, label],
  )

  if (!active) {
    return (
      <WatermarkProtectionContext.Provider value={ctxValue}>
        {children}
      </WatermarkProtectionContext.Provider>
    )
  }

  return (
    <WatermarkProtectionContext.Provider value={ctxValue}>
      <div
        className="relative select-none"
        onContextMenu={(e) => e.preventDefault()}
        onDragStart={(e) => e.preventDefault()}
        onCopy={disableDownload ? (e) => e.preventDefault() : undefined}
        data-testid="watermark-shield"
        data-watermark-active="true"
      >
        {!compact && (
          <div className="mb-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">
            <ShieldAlert className="size-4 shrink-0" />
            <span>{t('viewer.watermarkNotice')}</span>
          </div>
        )}
        <div className="relative">
          {children}
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 z-20 rounded-lg"
            style={{
              backgroundImage: bgImage,
              backgroundRepeat: 'repeat',
            }}
          />
        </div>
      </div>
    </WatermarkProtectionContext.Provider>
  )
}
