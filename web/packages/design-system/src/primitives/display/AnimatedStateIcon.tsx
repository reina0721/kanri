import { useState } from 'react'
import { MorphSwap } from '../choreography/MorphSwap.tsx'

export type AnimatedStateIconKind = 'play-pause' | 'sun-moon' | 'heart' | 'bookmark' | 'volume'

export interface AnimatedStateIconProps {
  readonly kind: AnimatedStateIconKind
  readonly active: boolean
  readonly size?: number
  readonly testId?: string
}

interface TransitionSnapshot {
  readonly prevActive: boolean
  readonly seq: number
  readonly mode: 'idle' | 'activate' | 'deactivate'
  readonly parity: 'odd' | 'even' | undefined
}

/**
 * Lightweight vector state-transition icon (`play/pause`, `sun/moon`, `heart`, `bookmark`, `volume/mute`):
 * - Initial mount renders statically in `0ms` (`data-transition="idle"`) with zero ambient bounce.
 * - Multi-shape icons (`play-pause`, `sun-moon`, `volume`) cross-morph smoothly via `<MorphSwap>`
 *   (optical micro-blur fusion with `filter: none` at rest); `heart` & `bookmark` pop with spring bloom
 *   on activation and settle cleanly with zero overshoot on deactivation.
 */
export function AnimatedStateIcon({
  kind,
  active,
  size = 18,
  testId,
}: AnimatedStateIconProps) {
  const [transition, setTransition] = useState<TransitionSnapshot>(() => ({
    prevActive: active,
    seq: 0,
    mode: 'idle',
    parity: undefined,
  }))

  if (transition.prevActive !== active) {
    const nextSeq = transition.seq + 1
    setTransition({
      prevActive: active,
      seq: nextSeq,
      mode: active ? 'activate' : 'deactivate',
      parity: nextSeq % 2 === 1 ? 'odd' : 'even',
    })
  }

  return (
    <span
      aria-hidden="true"
      data-testid={testId}
      data-kind={kind}
      data-active={active ? 'true' : 'false'}
      data-transition={transition.mode}
      data-anim-parity={transition.parity}
      className="dkf-anim-icon"
      style={{ width: `${size}px`, height: `${size}px` }}
    >
      <span
        className="dkf-anim-icon__glyph"
        data-anim-mode={transition.mode !== 'idle' ? transition.mode : undefined}
        data-anim-parity={transition.parity}
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          width: `${size}px`,
          height: `${size}px`,
          lineHeight: 0,
        }}
      >
        {kind === 'play-pause' ? (
          <MorphSwap stateKey={active ? 'pause' : 'play'}>
            <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
              {active ? (
                <g>
                  <rect x="6.5" y="5" width="4" height="14" rx="1.6" fill="currentColor" />
                  <rect x="13.5" y="5" width="4" height="14" rx="1.6" fill="currentColor" />
                </g>
              ) : (
                <path
                  d="M7.5 5.4C7.5 4.5 8.5 4 9.2 4.5L19.1 11.1C19.8 11.5 19.8 12.5 19.1 12.9L9.2 19.5C8.5 20 7.5 19.5 7.5 18.6V5.4Z"
                  fill="currentColor"
                />
              )}
            </svg>
          </MorphSwap>
        ) : kind === 'sun-moon' ? (
          <MorphSwap stateKey={active ? 'moon' : 'sun'}>
            <svg
              width={size}
              height={size}
              viewBox="0 0 24 24"
              fill="none"
              className="dkf-anim-icon__spin"
            >
              {active ? (
                <path
                  d="M20.4 14.8A8.5 8.5 0 0 1 9.2 3.6a8.5 8.5 0 1 0 11.2 11.2Z"
                  fill="currentColor"
                />
              ) : (
                <g stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                  <circle cx="12" cy="12" r="4.2" fill="currentColor" stroke="none" />
                  <line x1="12" y1="2.5" x2="12" y2="4.8" />
                  <line x1="12" y1="19.2" x2="12" y2="21.5" />
                  <line x1="2.5" y1="12" x2="4.8" y2="12" />
                  <line x1="19.2" y1="12" x2="21.5" y2="12" />
                  <line x1="5.3" y1="5.3" x2="6.9" y2="6.9" />
                  <line x1="17.1" y1="17.1" x2="18.7" y2="18.7" />
                  <line x1="18.7" y1="5.3" x2="17.1" y2="6.9" />
                  <line x1="6.9" y1="17.1" x2="5.3" y2="18.7" />
                </g>
              )}
            </svg>
          </MorphSwap>
        ) : kind === 'heart' ? (
          <svg
            width={size}
            height={size}
            viewBox="0 0 24 24"
            fill="none"
            className="dkf-anim-icon__pop"
          >
            <path
              d="M12 20.4L4.9 13.6A5.2 5.2 0 0 1 12 6.3a5.2 5.2 0 0 1 7.1 7.3L12 20.4Z"
              fill={active ? 'currentColor' : 'transparent'}
              stroke="currentColor"
              strokeWidth="2"
              strokeLinejoin="round"
            />
          </svg>
        ) : kind === 'bookmark' ? (
          <svg
            width={size}
            height={size}
            viewBox="0 0 24 24"
            fill="none"
            className="dkf-anim-icon__pop"
          >
            <path
              d="M6.5 4.5H17.5C18.1 4.5 18.5 4.9 18.5 5.5V20L12 15.8L5.5 20V5.5C5.5 4.9 5.9 4.5 6.5 4.5Z"
              fill={active ? 'currentColor' : 'transparent'}
              stroke="currentColor"
              strokeWidth="2"
              strokeLinejoin="round"
            />
          </svg>
        ) : (
          <MorphSwap stateKey={active ? 'sound' : 'mute'}>
            <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
              <path
                d="M4.5 9.5H8.5L13.5 5V19L8.5 14.5H4.5V9.5Z"
                fill="currentColor"
              />
              {active ? (
                <g stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                  <path d="M16.5 9.2C17.7 10.6 17.7 13.4 16.5 14.8" />
                  <path d="M19.2 6.8C21.2 9.5 21.2 14.5 19.2 17.2" />
                </g>
              ) : (
                <g stroke="var(--dkf-danger-text)" strokeWidth="2" strokeLinecap="round">
                  <line x1="16.5" y1="9.5" x2="21" y2="14.5" />
                  <line x1="21" y1="9.5" x2="16.5" y2="14.5" />
                </g>
              )}
            </svg>
          </MorphSwap>
        )}
      </span>
    </span>
  )
}
