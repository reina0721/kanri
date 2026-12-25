import { useEffect, useLayoutEffect, useRef, type CSSProperties } from 'react'
import { getSynchronizedShimmerDelayMs } from '../../motion/async-timing.ts'
import type { ThumbCardLayout } from '../display/ThumbCard.tsx'

const useIsomorphicLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect

export interface SkeletonProps {
  readonly width?: number | string
  readonly height?: number | string
  readonly radius?: number | string
  readonly circle?: boolean
  /** Optional subtle spatial wave index (`0..12`) synchronized on the shared document shimmer clock. */
  readonly waveIndex?: number
  readonly className?: string
  readonly style?: CSSProperties
  readonly testId?: string
}

/**
 * Pure neutral composited shimmer Skeleton (`--dkf-shimmer-base` → `--dkf-shimmer-peak`, zero muddy accent tint):
 * - Animates via GPU-composited `::after` `transform: translate3d(...)` instead of repainting `background-position`.
 * - Locks newly mounted blocks onto one shared monotonic viewport clock phase before paint so multi-card grids
 *   sweep calmly in unison, and degrades gracefully to in-place `dkf-reduced-pulse` breathing under `reduced-motion`.
 */
export function Skeleton({
  width = '100%',
  height = 16,
  radius,
  circle = false,
  waveIndex = 0,
  className,
  style,
  testId,
}: SkeletonProps) {
  const ref = useRef<HTMLDivElement | null>(null)

  useIsomorphicLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    el.style.setProperty('--dkf-skeleton-phase-delay', `${getSynchronizedShimmerDelayMs(waveIndex)}ms`)
  }, [waveIndex])

  return (
    <div
      ref={ref}
      aria-hidden="true"
      data-testid={testId}
      data-dkf-skeleton-synced="true"
      className={['dkf-skeleton', className].filter(Boolean).join(' ')}
      style={{
        width,
        height,
        borderRadius: circle ? '50%' : radius,
        ...style,
      }}
    />
  )
}

export function SkeletonAvatar({
  size = 40,
  waveIndex = 0,
}: {
  readonly size?: number
  readonly waveIndex?: number
}) {
  return <Skeleton width={size} height={size} circle waveIndex={waveIndex} />
}

export function SkeletonText({
  lines = 3,
  lastLineWidth = '64%',
  waveIndex = 0,
}: {
  readonly lines?: number
  readonly lastLineWidth?: string
  readonly waveIndex?: number
}) {
  return (
    <div aria-hidden="true" style={{ display: 'flex', flexDirection: 'column', gap: '8px', width: '100%' }}>
      {Array.from({ length: Math.max(1, lines) }, (_, idx) => (
        <Skeleton
          key={idx}
          height={13}
          waveIndex={waveIndex}
          width={idx === lines - 1 && lines > 1 ? lastLineWidth : '100%'}
        />
      ))}
    </div>
  )
}

/**
 * Geometry-locked 3-mode (`grid | list | tile`) `ThumbCard` skeleton placeholder sharing the exact
 * `.dkf-thumb-card` box model tokens (`padding`, `margin`, cover width/aspect-ratio, title & meta heights)
 * so swapping Skeleton -> ThumbCard keeps layout shift within `<= 1px` across every layout mode.
 */
export function SkeletonThumbCard({
  layout = 'grid',
  waveIndex = 0,
  testId,
}: {
  readonly layout?: ThumbCardLayout
  readonly waveIndex?: number
  readonly testId?: string
}) {
  const classes = [
    'dkf-thumb-card',
    'dkf-thumb-card--skeleton',
    layout !== 'grid' ? `dkf-thumb-card--${layout}` : null,
  ]
    .filter(Boolean)
    .join(' ')

  if (layout === 'tile') {
    return (
      <div aria-hidden="true" data-testid={testId} data-layout="tile" className={classes}>
        <div className="dkf-thumb-card__cover">
          <Skeleton width="100%" height="100%" radius="var(--dkf-radius-card)" waveIndex={waveIndex} />
        </div>
      </div>
    )
  }

  if (layout === 'list') {
    return (
      <div aria-hidden="true" data-testid={testId} data-layout="list" className={classes}>
        <div className="dkf-thumb-card__cover">
          <Skeleton width="100%" height="100%" radius="var(--dkf-radius-card)" waveIndex={waveIndex} />
        </div>
        <div className="dkf-thumb-card__body">
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            <Skeleton height={20} width="72%" waveIndex={waveIndex} />
            <Skeleton height={14} width="92%" waveIndex={waveIndex} />
            <Skeleton height={14} width="64%" waveIndex={waveIndex} />
          </div>
          <div className="dkf-thumb-card__meta">
            <Skeleton height={14} width="24%" waveIndex={waveIndex} />
            <Skeleton height={14} width="16%" waveIndex={waveIndex} />
          </div>
        </div>
      </div>
    )
  }

  return (
    <div aria-hidden="true" data-testid={testId} data-layout="grid" className={classes}>
      <div className="dkf-thumb-card__cover">
        <Skeleton width="100%" height="100%" radius="var(--dkf-radius-card)" waveIndex={waveIndex} />
      </div>
      <div className="dkf-thumb-card__body">
        <div
          className="dkf-thumb-card__title"
          style={{ display: 'flex', flexDirection: 'column', justifyContent: 'center', gap: '7px' }}
        >
          <Skeleton height={15} width="92%" waveIndex={waveIndex} />
          <Skeleton height={14} width="66%" waveIndex={waveIndex} />
        </div>
        <div className="dkf-thumb-card__meta">
          <Skeleton height={13} width="38%" waveIndex={waveIndex} />
          <Skeleton height={13} width="24%" waveIndex={waveIndex} />
        </div>
      </div>
    </div>
  )
}

/**
 * 1:1 geometry skeleton matching the community Featured Spotlight stage (1.25fr : 1fr responsive hero).
 */
export function SkeletonSpotlightStage({
  waveIndex = 0,
  testId,
}: {
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div aria-hidden="true" data-testid={testId} className="dkf-skel-spotlight">
      <div className="dkf-skel-spotlight__media">
        <Skeleton width="100%" height="100%" radius="var(--dkf-radius-card)" waveIndex={waveIndex} />
      </div>
      <div className="dkf-skel-spotlight__content">
        <Skeleton width={96} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        <Skeleton width="88%" height={24} radius="var(--dkf-radius-sm)" waveIndex={waveIndex} />
        <Skeleton width="66%" height={22} radius="var(--dkf-radius-sm)" waveIndex={waveIndex} />
        <SkeletonText lines={2} lastLineWidth="78%" waveIndex={waveIndex} />
        <div className="dkf-skel-row">
          <Skeleton width={96} height={14} waveIndex={waveIndex} />
          <Skeleton width={68} height={14} waveIndex={waveIndex} />
        </div>
        <div className="dkf-skel-row" style={{ marginTop: '4px' }}>
          <Skeleton width={116} height={38} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
          <Skeleton width={92} height={38} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        </div>
      </div>
    </div>
  )
}

/**
 * 1:1 geometry skeleton matching a work detail / video theater stage with player, action strip,
 * creator strip, and responsive side recommendation rail.
 */
export function SkeletonMediaTheaterStage({
  waveIndex = 0,
  testId,
}: {
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div aria-hidden="true" data-testid={testId} className="dkf-skel-theater">
      <div className="dkf-skel-theater__main">
        <div className="dkf-skel-theater__player">
          <Skeleton width="100%" height="100%" radius="var(--dkf-radius-lg)" waveIndex={waveIndex} />
        </div>
        <div className="dkf-skel-theater__meta">
          <Skeleton width="76%" height={24} radius="var(--dkf-radius-sm)" waveIndex={waveIndex} />
          <div className="dkf-skel-row" style={{ justifyContent: 'space-between' }}>
            <div className="dkf-skel-row">
              <SkeletonAvatar size={38} waveIndex={waveIndex} />
              <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                <Skeleton width={112} height={14} waveIndex={waveIndex} />
                <Skeleton width={82} height={12} waveIndex={waveIndex} />
              </div>
            </div>
            <div className="dkf-skel-row">
              <Skeleton width={86} height={32} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
              <Skeleton width={86} height={32} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
            </div>
          </div>
        </div>
      </div>
      <div className="dkf-skel-theater__rail">
        {[0, 1, 2].map(idx => (
          <div key={idx} className="dkf-skel-theater__rail-item">
            <div className="dkf-skel-theater__rail-thumb">
              <Skeleton width="100%" height="100%" radius="var(--dkf-radius-sm)" waveIndex={waveIndex + idx} />
            </div>
            <div className="dkf-skel-theater__rail-info">
              <Skeleton width="92%" height={14} waveIndex={waveIndex + idx} />
              <Skeleton width="68%" height={13} waveIndex={waveIndex + idx} />
              <Skeleton width="46%" height={11} waveIndex={waveIndex + idx} />
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}

/**
 * 1:1 geometry skeleton matching a creator profile hero banner, overlapping avatar, bio, and channel tabs.
 */
export function SkeletonCreatorHero({
  waveIndex = 0,
  testId,
}: {
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div aria-hidden="true" data-testid={testId} className="dkf-skel-creator">
      <div className="dkf-skel-creator__banner">
        <Skeleton width="100%" height="100%" radius="var(--dkf-radius-lg)" waveIndex={waveIndex} />
      </div>
      <div className="dkf-skel-creator__body">
        <div className="dkf-skel-creator__avatar">
          <SkeletonAvatar size={68} waveIndex={waveIndex} />
        </div>
        <div className="dkf-skel-creator__info">
          <div className="dkf-skel-row" style={{ justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '7px', flex: '1 1 200px' }}>
              <Skeleton width={164} height={20} waveIndex={waveIndex} />
              <Skeleton width="74%" height={13} waveIndex={waveIndex} />
            </div>
            <div className="dkf-skel-row">
              <Skeleton width={92} height={38} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
              <Skeleton width={38} height={38} circle waveIndex={waveIndex} />
            </div>
          </div>
          <div className="dkf-skel-row">
            <Skeleton width={72} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
            <Skeleton width={78} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
            <Skeleton width={88} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
          </div>
        </div>
      </div>
      <div className="dkf-skel-creator__tabs">
        <Skeleton width={64} height={28} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        <Skeleton width={74} height={28} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        <Skeleton width={68} height={28} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
      </div>
    </div>
  )
}

/**
 * 1:1 geometry skeleton matching nested discussion comment threads without nested bordered boxes.
 */
export function SkeletonCommentThread({
  replies = 2,
  waveIndex = 0,
  testId,
}: {
  readonly replies?: number
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div aria-hidden="true" data-testid={testId} className="dkf-skel-comment">
      <div className="dkf-skel-comment__item">
        <SkeletonAvatar size={36} waveIndex={waveIndex} />
        <div className="dkf-skel-comment__body">
          <div className="dkf-skel-row">
            <Skeleton width={108} height={14} waveIndex={waveIndex} />
            <Skeleton width={56} height={12} waveIndex={waveIndex} />
          </div>
          <SkeletonText lines={2} lastLineWidth="74%" waveIndex={waveIndex} />
          <div className="dkf-skel-row">
            <Skeleton width={48} height={18} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
            <Skeleton width={42} height={18} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
          </div>
        </div>
      </div>

      {replies > 0 ? (
        <div className="dkf-skel-comment__replies">
          {Array.from({ length: Math.min(4, replies) }, (_, idx) => (
            <div key={idx} className="dkf-skel-comment__item">
              <SkeletonAvatar size={28} waveIndex={waveIndex + idx + 1} />
              <div className="dkf-skel-comment__body">
                <div className="dkf-skel-row">
                  <Skeleton width={92} height={13} waveIndex={waveIndex + idx + 1} />
                  <Skeleton width={46} height={11} waveIndex={waveIndex + idx + 1} />
                </div>
                <Skeleton width={idx % 2 === 0 ? '86%' : '68%'} height={13} waveIndex={waveIndex + idx + 1} />
              </div>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}

/**
 * 1:1 geometry skeleton matching `38px` form fields & borderless settings switch rows.
 */
export function SkeletonFormPanel({
  fields = 3,
  waveIndex = 0,
  testId,
}: {
  readonly fields?: number
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div aria-hidden="true" data-testid={testId} className="dkf-skel-form">
      <div className="dkf-skel-row" style={{ justifyContent: 'space-between' }}>
        <Skeleton width={160} height={18} waveIndex={waveIndex} />
        <Skeleton width={76} height={24} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
      </div>
      {Array.from({ length: Math.max(1, fields) }, (_, idx) => (
        <div key={idx} className="dkf-skel-form__field">
          <Skeleton width={idx % 2 === 0 ? 112 : 138} height={13} waveIndex={waveIndex + idx} />
          <Skeleton width="100%" height={38} radius="var(--dkf-radius-md)" waveIndex={waveIndex + idx} />
        </div>
      ))}
      <div className="dkf-skel-row" style={{ justifyContent: 'flex-end', marginTop: '4px' }}>
        <Skeleton width={82} height={38} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        <Skeleton width={108} height={38} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
      </div>
    </div>
  )
}
