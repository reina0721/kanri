import { Compass, Flame, Heart, Palette, Settings, Sparkles, Star } from 'lucide-react'
import type { ReactNode } from 'react'

export type ShadingIconPreset = 'sparkles' | 'star' | 'compass' | 'settings' | 'flame' | 'palette' | 'heart'
export type ShadingIconPosition = 'top-right' | 'bottom-right' | 'top-left' | 'bottom-left'
export type ShadingIconMotion = 'static' | 'spin' | 'elastic-steps'

export interface ShadingIconProps {
  readonly icon?: ReactNode
  readonly preset?: ShadingIconPreset
  readonly position?: ShadingIconPosition
  readonly size?: number
  readonly motion?: ShadingIconMotion
  readonly testId?: string
}

function renderPresetIcon(preset: ShadingIconPreset, size: number) {
  switch (preset) {
    case 'star':
      return <Star size={size} strokeWidth={1.3} />
    case 'compass':
      return <Compass size={size} strokeWidth={1.25} />
    case 'settings':
      return <Settings size={size} strokeWidth={1.25} />
    case 'flame':
      return <Flame size={size} strokeWidth={1.25} />
    case 'palette':
      return <Palette size={size} strokeWidth={1.25} />
    case 'heart':
      return <Heart size={size} strokeWidth={1.25} />
    default:
      return <Sparkles size={size} strokeWidth={1.25} />
  }
}

/**
 * KIRAKIRA `ShadingIcon.vue`-inspired corner background watermark icon:
 * - Tinted via `color-mix(in oklab, var(--dkf-accent), transparent 87%)` so it adds gentle
 *   visual atmosphere without polluting the pure `#ffffff` canvas.
 * - Supports KIRAKIRA's 16-step elastic mechanical rotation (`22.5deg` stepped pauses with
 *   `cubic-bezier(0.19, 1, 0.22, 1)`), continuous spin, or static mode; automatically paused
 *   during circular theme ViewTransitions and `prefers-reduced-motion`.
 */
export function ShadingIcon({
  icon,
  preset = 'sparkles',
  position = 'bottom-right',
  size = 128,
  motion = 'elastic-steps',
  testId,
}: ShadingIconProps) {
  return (
    <span
      aria-hidden="true"
      data-testid={testId}
      data-position={position}
      data-motion={motion}
      className={[
        'dkf-shading-icon',
        `dkf-shading-icon--${position}`,
        motion === 'spin'
          ? 'dkf-shading-icon--spin'
          : motion === 'elastic-steps'
            ? 'dkf-shading-icon--elastic'
            : null,
      ]
        .filter(Boolean)
        .join(' ')}
      style={{ width: `${size}px`, height: `${size}px` }}
    >
      {icon ?? renderPresetIcon(preset, size)}
    </span>
  )
}
