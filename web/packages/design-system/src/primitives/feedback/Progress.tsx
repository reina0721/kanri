import type { ReactNode } from 'react'
import { useDesignSystemMessages } from '../control-contract.ts'

export type ProgressTone = 'accent' | 'success' | 'warning' | 'danger'

export interface ProgressBarProps {
  /** Pass `null` or `undefined` (or `NaN`) for KIRAKIRA dual-wave indeterminate mode. */
  readonly value?: number | null
  readonly max?: number
  readonly height?: number
  readonly tone?: ProgressTone
  readonly showValueLabel?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

/**
 * KIRAKIRA-Cerasus `ProgressBar.vue`-inspired linear indicator supporting determinate
 * percentage tracking and dual-wave indeterminate animation.
 */
export function ProgressBar({
  value,
  max = 100,
  height = 4,
  tone = 'accent',
  showValueLabel = false,
  ariaLabel,
  testId = 'progress-bar',
}: ProgressBarProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.progressLabel
  const safeMax = Math.max(1, max)
  const indeterminate = value === undefined || value === null || Number.isNaN(value)
  const clamped = indeterminate ? 0 : clamp(value, 0, safeMax)
  const pct = (clamped / safeMax) * 100

  const barClass = [
    'dkf-progress-bar',
    tone !== 'accent' ? `dkf-progress-bar--${tone}` : null,
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: '10px', width: '100%' }}>
      <div
        role="progressbar"
        aria-label={resolvedAriaLabel}
        aria-valuemin={0}
        aria-valuemax={safeMax}
        aria-valuenow={indeterminate ? undefined : Math.round(clamped)}
        data-indeterminate={indeterminate ? 'true' : undefined}
        data-testid={testId}
        className={barClass}
        style={{ height: `${height}px` }}
      >
        {indeterminate ? (
          <>
            <span aria-hidden="true" className="dkf-progress-bar__wave-wrap dkf-progress-bar__wave-wrap--1">
              <span className="dkf-progress-bar__wave dkf-progress-bar__wave--1" />
            </span>
            <span aria-hidden="true" className="dkf-progress-bar__wave-wrap dkf-progress-bar__wave-wrap--2">
              <span className="dkf-progress-bar__wave dkf-progress-bar__wave--2" />
            </span>
          </>
        ) : (
          <div
            className="dkf-progress-bar__fill"
            style={{ width: `${pct.toFixed(2)}%` }}
          />
        )}
      </div>
      {showValueLabel && !indeterminate ? (
        <span
          className="dkf-tabular"
          style={{ fontSize: '12px', fontWeight: 700, color: 'var(--dkf-text-2)', flexShrink: 0 }}
        >
          {Math.round(pct)}%
        </span>
      ) : null}
    </div>
  )
}

export interface ProgressRingProps {
  /** Pass `null` or `undefined` (or `NaN`) for indeterminate spinning/expanding arc mode. */
  readonly value?: number | null
  readonly max?: number
  readonly size?: number
  readonly thickness?: number
  readonly tone?: ProgressTone
  readonly showTrack?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
  readonly children?: ReactNode
}

function getToneStroke(tone: ProgressTone): string {
  switch (tone) {
    case 'success':
      return 'var(--dkf-success)'
    case 'warning':
      return 'var(--dkf-warning)'
    case 'danger':
      return 'var(--dkf-danger)'
    default:
      return 'var(--dkf-accent)'
  }
}

/**
 * KIRAKIRA-Cerasus `ProgressRing.vue`-inspired SVG circular progress ring supporting
 * real-time size/thickness tuning, determinate fill, and indeterminate arc sweep.
 */
export function ProgressRing({
  value,
  max = 100,
  size = 40,
  thickness = 4,
  tone = 'accent',
  showTrack = true,
  ariaLabel,
  testId = 'progress-ring',
  children,
}: ProgressRingProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.progressLabel
  const safeSize = Math.max(16, size)
  const safeThickness = Math.max(1.5, Math.min(safeSize / 2.4, thickness))
  const safeMax = Math.max(1, max)
  const indeterminate = value === undefined || value === null || Number.isNaN(value)
  const clamped = indeterminate ? 0 : clamp(value, 0, safeMax)
  const ratio = clamped / safeMax

  const radius = (safeSize - safeThickness) / 2
  const circumference = 2 * Math.PI * radius
  const dashOffset = circumference * (1 - ratio)

  return (
    <div
      role="progressbar"
      aria-label={resolvedAriaLabel}
      aria-valuemin={0}
      aria-valuemax={safeMax}
      aria-valuenow={indeterminate ? undefined : Math.round(clamped)}
      data-indeterminate={indeterminate ? 'true' : undefined}
      data-testid={testId}
      className={[
        'dkf-progress-ring',
        indeterminate ? 'dkf-progress-ring--indeterminate' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      style={{
        width: `${safeSize}px`,
        height: `${safeSize}px`,
        color: getToneStroke(tone),
        ['--dkf-ring-circ' as string]: `${circumference.toFixed(2)}px`,
      }}
    >
      <svg
        width={safeSize}
        height={safeSize}
        viewBox={`0 0 ${safeSize} ${safeSize}`}
        aria-hidden="true"
        style={{ display: 'block' }}
      >
        {showTrack ? (
          <circle
            cx={safeSize / 2}
            cy={safeSize / 2}
            r={radius}
            fill="none"
            stroke="var(--dkf-inset-bg)"
            strokeWidth={safeThickness}
          />
        ) : null}
        <circle
          cx={safeSize / 2}
          cy={safeSize / 2}
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth={safeThickness}
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={indeterminate ? circumference * 0.66 : dashOffset}
          transform={indeterminate ? undefined : `rotate(-90 ${safeSize / 2} ${safeSize / 2})`}
          className="dkf-progress-ring__arc"
          style={
            indeterminate
              ? undefined
              : { transition: 'stroke-dashoffset 240ms var(--dkf-ease-out-smooth)' }
          }
        />
      </svg>
      {children ? (
        <span
          style={{
            position: 'absolute',
            inset: 0,
            display: 'grid',
            placeItems: 'center',
            fontSize: '11.5px',
            fontWeight: 700,
            color: 'var(--dkf-text-1)',
          }}
        >
          {children}
        </span>
      ) : null}
    </div>
  )
}
