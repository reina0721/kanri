import { useMemo, type CSSProperties, type ReactNode } from 'react'
import { deriveClampedCoverAtmosphere } from '../../tokens/palette.ts'

export interface CoverAtmosphereScopeProps {
  /** Dominant hex color derived from artwork metadata (pure SSR-safe, zero canvas pixel readback). */
  readonly coverHex?: string | null
  /** Whether the surrounding surface is in dark mode (adjusts OKLCH lightness clamp window). */
  readonly dark?: boolean
  /** Fallback accent seed when `coverHex` is absent or achromatic (gray/black/white). */
  readonly fallbackSeedHex?: string
  readonly as?: 'div' | 'section' | 'article' | 'header'
  readonly className?: string
  readonly style?: CSSProperties
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Local OKLCH-clamped cover atmosphere scope for spotlight hero banners and media stage headers:
 * - Writes ONLY container-scoped `--dkf-local-*` custom properties so the global `#ffffff` / `#141416`
 *   stage canvas (`--dkf-bg`) stays 100% untinted and pure.
 * - Automatically falls back to the active theme accent when a cover is monochrome or near-neutral.
 */
export function CoverAtmosphereScope({
  coverHex,
  dark = false,
  fallbackSeedHex,
  as = 'section',
  className,
  style,
  testId,
  children,
}: CoverAtmosphereScopeProps) {
  const atmosphere = useMemo(
    () => deriveClampedCoverAtmosphere(coverHex, { dark, fallbackSeedHex }),
    [coverHex, dark, fallbackSeedHex],
  )

  const localStyle: CSSProperties = {
    ['--dkf-local-accent' as string]: atmosphere.accentHex,
    ['--dkf-local-accent-text' as string]: atmosphere.accentTextHex,
    ['--dkf-local-soft' as string]: atmosphere.softTintHex,
    ['--dkf-local-glow' as string]: atmosphere.glowRgba,
    ['--dkf-local-veil' as string]: atmosphere.veilRgba,
    ...style,
  }

  const Tag = as

  return (
    <Tag
      data-testid={testId}
      data-cover-fallback={atmosphere.usedFallback ? 'true' : 'false'}
      className={['dkf-cover-scope', className].filter(Boolean).join(' ')}
      style={localStyle}
    >
      {children}
    </Tag>
  )
}
