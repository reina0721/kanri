import { ShieldAlert } from 'lucide-react'
import { type ReactNode, useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

interface WatermarkShieldProps {
  enabled: boolean
  watermarkText?: string
  disableDownload?: boolean
  children: ReactNode
}

function buildWatermarkSvgDataUri(text: string): string {
  const safe = text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="190">
    <text x="50%" y="50%" dominant-baseline="middle" text-anchor="middle"
      transform="rotate(-24 160 95)"
      fill="rgba(120, 128, 140, 0.17)"
      font-family="Inter, system-ui, sans-serif"
      font-size="13"
      font-weight="600">${safe}</text>
  </svg>`
  return `url("data:image/svg+xml;utf8,${encodeURIComponent(svg)}")`
}

export function WatermarkShield({
  enabled,
  watermarkText,
  disableDownload = false,
  children,
}: WatermarkShieldProps) {
  const { t } = useTranslation('kanri')
  const active = enabled || disableDownload

  const label = useMemo(() => {
    const base = watermarkText?.trim() || 'Kanri Protected'
    const dateStr = new Date().toISOString().slice(0, 16).replace('T', ' ')
    return `${base} · ${dateStr}`
  }, [watermarkText])

  const bgImage = useMemo(() => (active ? buildWatermarkSvgDataUri(label) : ''), [active, label])

  useEffect(() => {
    if (!active) return
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === 's' || e.key.toLowerCase() === 'p')) {
        e.preventDefault()
        e.stopPropagation()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [active])

  if (!active) {
    return <>{children}</>
  }

  return (
    <div
      className="relative select-none"
      onContextMenu={(e) => e.preventDefault()}
      data-testid="watermark-shield"
      data-watermark-active="true"
    >
      <div className="mb-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">
        <ShieldAlert className="size-4 shrink-0" />
        <span>{t('viewer.watermarkNotice')}</span>
      </div>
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
  )
}
