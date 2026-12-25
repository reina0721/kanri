import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useDesignSystemMessages } from '../control-contract.ts'
import { BrandLogo } from '../display/BrandLogo.tsx'
import { ProgressBar } from './Progress.tsx'

export type StageBootVeilScope = 'viewport' | 'container'

export interface StageBootVeilProps {
  /** Whether the heavy client stage has completed initialization and is ready to reveal. */
  readonly ready: boolean
  /** `'viewport'` covers the entire window; `'container'` scopes neatly inside a positioned parent stage. */
  readonly scope?: StageBootVeilScope
  /** Minimum visible dwell (ms) once shown so fast cold boots never strobe. Default `220ms`. */
  readonly minDwellMs?: number
  /** Exit transition duration (ms) matching `.dkf-boot-veil[data-ending-style]`. Default `190ms`. */
  readonly exitDurationMs?: number
  /** Optional calm initialization caption rendered beneath the progress hairline. */
  readonly label?: string
  /** Optional deterministic progress `[0..100]`, or `null` for calm indeterminate wave. */
  readonly progress?: number | null
  /** Optional custom emblem overriding default `<BrandLogo />`. */
  readonly emblem?: ReactNode
  /** Optional callback fired once the optical exit transition finishes and the veil unmounts. */
  readonly onRevealComplete?: () => void
  readonly testId?: string
}

/**
 * Opt-in luminous Stage Boot Veil for heavy client-only workbenches & cold initialization stages:
 * - Never blocks regular SSR community browsing routes (renders `null` immediately when `ready` starts `true`).
 * - Once shown, dwells calmly for at least `minDwellMs` before lifting away.
 * - Immediately sets `[data-ending-style]` (`pointer-events: none`) on ready commit so underlying
 *   controls are clickable on frame 1 while the translucent veil dissolves cleanly via `--dkf-ease-in-fast`.
 */
export function StageBootVeil({
  ready,
  scope = 'viewport',
  minDwellMs = 220,
  exitDurationMs = 190,
  label,
  progress = null,
  emblem,
  onRevealComplete,
  testId = 'stage-boot-veil',
}: StageBootVeilProps) {
  const messages = useDesignSystemMessages()
  const [phase, setPhase] = useState<'visible' | 'exiting' | 'unmounted'>(() =>
    ready ? 'unmounted' : 'visible',
  )
  const shownAtRef = useRef<number | null>(ready ? null : Date.now())
  const onRevealCompleteRef = useRef(onRevealComplete)
  onRevealCompleteRef.current = onRevealComplete

  useEffect(() => {
    if (!ready) {
      if (shownAtRef.current === null) {
        shownAtRef.current = Date.now()
      }
      if (phase !== 'visible') {
        setPhase('visible')
      }
      return undefined
    }

    if (phase === 'unmounted') {
      return undefined
    }

    if (phase === 'exiting') {
      const exitTimer = setTimeout(() => {
        shownAtRef.current = null
        setPhase('unmounted')
        onRevealCompleteRef.current?.()
      }, exitDurationMs)
      return () => clearTimeout(exitTimer)
    }

    const elapsed = shownAtRef.current !== null ? Date.now() - shownAtRef.current : minDwellMs
    const remaining = Math.max(0, minDwellMs - elapsed)
    if (remaining === 0) {
      setPhase('exiting')
      return undefined
    }

    const dwellTimer = setTimeout(() => {
      setPhase('exiting')
    }, remaining)
    return () => clearTimeout(dwellTimer)
  }, [exitDurationMs, minDwellMs, phase, ready])

  if (phase === 'unmounted') {
    return null
  }

  const exiting = phase === 'exiting'

  return (
    <div
      role="status"
      aria-live="polite"
      aria-busy={!exiting}
      data-testid={testId}
      data-scope={scope}
      data-ending-style={exiting ? '' : undefined}
      className={['dkf-boot-veil', scope === 'container' ? 'dkf-boot-veil--container' : null]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="dkf-boot-veil__card">
        <div className="dkf-boot-veil__emblem">{emblem ?? <BrandLogo size="lg" />}</div>
        <div className="dkf-boot-veil__bar">
          <ProgressBar value={progress} height={3} ariaLabel={label ?? messages.stageBooting} />
        </div>
        <div className="dkf-boot-veil__label">{label ?? messages.stageBooting}</div>
      </div>
    </div>
  )
}
