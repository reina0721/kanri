import { CheckCircle2 } from 'lucide-react'
import { useId, type MouseEvent, type Ref } from 'react'
import { rippleProps } from '../../motion/ripple.ts'

export interface ThemeSchemeCardProps {
  readonly ref?: Ref<HTMLButtonElement>
  readonly mode: 'light' | 'dark' | 'system'
  readonly label: string
  readonly selected: boolean
  readonly tabIndex?: number
  readonly onSelect: (event: MouseEvent<HTMLButtonElement>) => void
  readonly testId?: string
}

/**
 * KIRAKIRA-inspired miniature window scheme preview card (Light / Dark / Auto)
 * with roving WAI-ARIA `radiogroup` `tabIndex` support.
 */
export function ThemeSchemeCard({
  ref,
  mode,
  label,
  selected,
  tabIndex,
  onSelect,
  testId,
}: ThemeSchemeCardProps) {
  return (
    <button
      {...rippleProps({ tone: 'tinted', layer: 'overlay' })}
      ref={ref}
      type="button"
      role="radio"
      tabIndex={tabIndex ?? (selected ? 0 : -1)}
      aria-checked={selected}
      data-testid={testId}
      className="dkf-scheme-card"
      onClick={onSelect}
    >
      <div
        data-dkf-ripple-surface=""
        data-dkf-ripple-layer="overlay"
        className="dkf-scheme-card__stage"
      >
        <svg
          viewBox="0 0 160 100"
          width="100%"
          height="100%"
          aria-hidden="true"
          style={{ display: 'block' }}
        >
          {mode === 'light' ? (
            <SchemePreviewHalf x={0} width={160} dark={false} />
          ) : mode === 'dark' ? (
            <SchemePreviewHalf x={0} width={160} dark={true} />
          ) : (
            <>
              <SchemePreviewHalf x={0} width={80} dark={false} />
              <SchemePreviewHalf x={80} width={80} dark={true} />
            </>
          )}
        </svg>
      </div>
      <div className="dkf-card-caption">
        {selected ? <CheckCircle2 size={15} style={{ color: 'var(--dkf-accent)', flexShrink: 0 }} /> : null}
        <span>{label}</span>
      </div>
    </button>
  )
}

function SchemePreviewHalf({ x, width, dark }: { readonly x: number; readonly width: number; readonly dark: boolean }) {
  const uid = useId()
  const bg = dark ? '#16171b' : '#ffffff'
  const bar = dark ? '#24262c' : '#f4f5f7'
  const card = dark ? '#22242a' : '#f7f8fa'
  const line = dark ? '#454954' : '#dfe2e7'
  const clipId = `${uid}-clip-${x}-${width}-${dark ? 'd' : 'l'}`

  return (
    <g>
      <defs>
        <clipPath id={clipId}>
          <rect x={x} y={0} width={width} height={100} />
        </clipPath>
      </defs>
      <g clipPath={`url(#${clipId})`}>
        <rect x={0} y={0} width={160} height={100} fill={bg} />
        <rect x={10} y={18} width={14} height={64} rx={7} fill={bar} />
        <circle cx={17} cy={29} r={3.5} fill="var(--dkf-accent)" />
        <circle cx={17} cy={42} r={3} fill={line} />
        <circle cx={17} cy={54} r={3} fill={line} />
        <rect x={34} y={12} width={114} height={12} rx={6} fill={bar} />
        <rect x={34} y={32} width={53} height={32} rx={6} fill={card} />
        <rect x={95} y={32} width={53} height={32} rx={6} fill={card} />
        <rect x={34} y={70} width={40} height={5} rx={2.5} fill={line} />
        <rect x={95} y={70} width={44} height={5} rx={2.5} fill={line} />
      </g>
    </g>
  )
}
