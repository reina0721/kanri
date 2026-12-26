import { CheckCircle2, Palette as PaletteIcon, Sparkles } from 'lucide-react'
import type { ComponentPropsWithRef } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { hexWithAlpha, mixOklabHex } from '../../tokens/palette.ts'

export interface PaletteCardProps extends Omit<ComponentPropsWithRef<'button'>, 'title'> {
  readonly title: string
  readonly subtitle: string
  readonly accentHex: string
  readonly selected: boolean
  readonly isCustom?: boolean
}

/**
 * KIRAKIRA-Cerasus `appearance.vue`-inspired borderless 16:10 character palette card,
 * supporting roving WAI-ARIA `radiogroup` `tabIndex` and React 19 native `ref`.
 */
export function PaletteCard({
  ref,
  title,
  subtitle,
  accentHex,
  selected,
  isCustom = false,
  tabIndex,
  className,
  style,
  ...rest
}: PaletteCardProps) {
  const softTint = mixOklabHex(accentHex, '#ffffff', 0.84)
  const midTint = mixOklabHex(accentHex, '#ffffff', 0.62)
  const pressedWaveTint = hexWithAlpha(mixOklabHex(accentHex, '#000000', 0.045), 0.24)

  return (
    <button
      {...rippleProps({ disabled: Boolean(rest.disabled), tone: 'tinted' })}
      ref={ref}
      type="button"
      role="radio"
      tabIndex={tabIndex ?? (selected ? 0 : -1)}
      aria-checked={selected}
      className={['dkf-palette-card', className].filter(Boolean).join(' ')}
      style={{
        ['--dkf-ripple-tinted' as string]: pressedWaveTint,
        ...style,
      }}
      {...rest}
    >
      <div
        data-dkf-ripple-surface=""
        className="dkf-palette-card__stage"
        style={{
          background: isCustom
            ? 'conic-gradient(from 120deg at 78% 28%, rgb(240 110 142 / 0.28), rgb(245 158 11 / 0.26), rgb(62 180 137 / 0.26), rgb(69 129 225 / 0.28), rgb(155 93 229 / 0.28), rgb(240 110 142 / 0.28)), var(--dkf-surface-elevated)'
            : `radial-gradient(circle at 84% 22%, ${midTint} 0%, ${softTint} 52%, var(--dkf-surface-elevated) 100%)`,
          padding: '12px 14px',
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
        }}
      >
        <div style={{ position: 'relative', zIndex: 2 }}>
          <div style={{ fontSize: '15px', fontWeight: 750, color: accentHex, lineHeight: 1.2 }}>
            {title}
          </div>
          <div style={{ marginTop: '3px', fontSize: '12px', color: hexWithAlpha(accentHex, 0.82), fontWeight: 550 }}>
            {subtitle}
          </div>
        </div>
        <div style={{ position: 'relative', zIndex: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <span
            aria-hidden="true"
            style={{
              width: '18px',
              height: '18px',
              borderRadius: '9px',
              backgroundColor: accentHex,
              boxShadow: `0 2px 6px ${hexWithAlpha(accentHex, 0.42)}`,
            }}
          />
          <span aria-hidden="true" style={{ color: accentHex, display: 'inline-flex', opacity: selected ? 1 : 0.84 }}>
            {selected ? (
              <CheckCircle2 size={18} />
            ) : isCustom ? (
              <Sparkles size={17} />
            ) : (
              <PaletteIcon size={17} />
            )}
          </span>
        </div>
      </div>
    </button>
  )
}
