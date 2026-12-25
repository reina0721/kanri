import type { ReactNode } from 'react'
import { useAsyncStageState } from '../../motion/async-timing.ts'
import { useDesignSystemMessages } from '../control-contract.ts'
import { ProgressBar } from '../feedback/Progress.tsx'

export type AsyncRevealMotion = 'optical' | 'stagger' | 'none'

export interface AsyncStageProps {
  /** Whether a fetch or view update is currently in flight. */
  readonly loading: boolean
  /**
   * Whether a usable data snapshot is already available on screen:
   * - `false` + `loading`: cold load (spin-delayed skeleton with >=260ms calm dwell -> optical handoff).
   * - `true` + `loading`: SWR keep-alive refresh (preserves on-screen items, shows subtle top bar).
   */
  readonly hasData: boolean
  readonly isEmpty?: boolean
  readonly error?: unknown
  /** Geometry-locked 1:1 skeleton rendered during slow cold loads and cross-dissolved on handoff. */
  readonly skeleton: ReactNode
  /** Semantic empty state rendered when settled with no items. */
  readonly empty?: ReactNode
  /** Cold error fallback rendered when initial load fails with no cached data. */
  readonly errorFallback?: ReactNode
  /** Optional non-destructive banner rendered above live content if an SWR refresh fails. */
  readonly refreshErrorBanner?: ReactNode
  /** Frame-0 entrance choreography when handing off from skeleton to real content. Default `'optical'`. */
  readonly revealMotion?: AsyncRevealMotion
  /** Fast request suppression threshold (ms). Default `120ms`. */
  readonly delayMs?: number
  /** Minimum skeleton dwell (ms) once revealed. Default `260ms`. */
  readonly minDwellMs?: number
  /** Optional explicit handoff overlap duration (ms); defaults to CSS reveal duration (`240ms` optical / `480ms` stagger / `160ms` none). */
  readonly handoffMs?: number
  /** Optional accessible label announced during SWR in-place refresh. */
  readonly refreshLabel?: string
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Declarative temporal handoff container bridging `useSpinDelay`, geometry-locked skeletons,
 * frame-0 optical reveal (`--dkf-ease-out-max`), and SWR keep-alive refreshes:
 * - Overlaps outgoing skeleton (`grid-area: 1 / 1`, `pointer-events: none`) with incoming content
 *   during the 220ms handoff so loading settles organically with 0px layout shift.
 * - Never destroys loaded content back to a skeleton when filtering, sorting, or paginating.
 */
export function AsyncStage({
  loading,
  hasData,
  isEmpty = false,
  error,
  skeleton,
  empty,
  errorFallback,
  refreshErrorBanner,
  revealMotion = 'optical',
  delayMs = 120,
  minDwellMs = 260,
  handoffMs,
  refreshLabel,
  className,
  testId,
  children,
}: AsyncStageProps) {
  const messages = useDesignSystemMessages()
  const hasError = Boolean(error)
  const resolvedHandoffMs =
    handoffMs ?? (revealMotion === 'stagger' ? 480 : revealMotion === 'optical' ? 240 : 160)
  const { phase, refreshing, handingOff } = useAsyncStageState({
    loading,
    hasData,
    isEmpty,
    hasError,
    delayMs,
    minDwellMs,
    handoffMs: resolvedHandoffMs,
  })

  return (
    <div
      data-testid={testId}
      data-async-phase={phase}
      data-refreshing={refreshing ? 'true' : undefined}
      aria-busy={loading || undefined}
      className={['dkf-async-stage', className].filter(Boolean).join(' ')}
    >
      {refreshing ? (
        <div
          className="dkf-async-stage__refresh-bar"
          role="status"
          aria-live="polite"
          data-testid={testId ? `${testId}-refresh-bar` : undefined}
        >
          <ProgressBar value={null} height={2.5} ariaLabel={refreshLabel ?? messages.stageRefreshing} />
        </div>
      ) : null}

      {hasError && hasData && refreshErrorBanner ? (
        <div className="dkf-async-stage__refresh-error">{refreshErrorBanner}</div>
      ) : null}

      <div className="dkf-async-stage__stack">
        {phase === 'skeleton' ? (
          <div
            className="dkf-async-stage__layer dkf-async-stage__layer--skeleton"
            data-testid={testId ? `${testId}-skeleton` : undefined}
          >
            {skeleton}
          </div>
        ) : null}

        {handingOff ? (
          <div
            aria-hidden="true"
            className="dkf-async-stage__layer dkf-async-stage__layer--skeleton-out"
            data-testid={testId ? `${testId}-skeleton-exiting` : undefined}
          >
            {skeleton}
          </div>
        ) : null}

        {phase === 'ready' || phase === 'handoff' ? (
          <div
            data-reveal={handingOff ? revealMotion : undefined}
            className={[
              'dkf-async-stage__layer',
              'dkf-async-stage__layer--content',
              handingOff && revealMotion !== 'none'
                ? `dkf-async-stage__layer--reveal-${revealMotion}`
                : null,
              refreshing ? 'dkf-async-stage__layer--refreshing' : null,
            ]
              .filter(Boolean)
              .join(' ')}
            data-testid={testId ? `${testId}-content` : undefined}
          >
            {children}
          </div>
        ) : null}

        {phase === 'empty' && empty ? (
          <div className="dkf-async-stage__layer dkf-async-stage__layer--reveal-optical">{empty}</div>
        ) : null}

        {phase === 'error' && errorFallback ? (
          <div className="dkf-async-stage__layer dkf-async-stage__layer--reveal-optical">
            {errorFallback}
          </div>
        ) : null}
      </div>
    </div>
  )
}
