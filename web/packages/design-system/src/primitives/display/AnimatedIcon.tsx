import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react'
import { MorphSwap } from '../choreography/MorphSwap.tsx'

export type AnimatedIconName =
  | 'compass'
  | 'flame'
  | 'layers'
  | 'folder-heart'
  | 'upload'
  | 'download'
  | 'bell'
  | 'sparkles'
  | 'trash'
  | 'refresh'
  | 'settings'
  | 'heart'
  | 'bookmark'
  | 'volume'
  | 'play-pause'
  | 'sun-moon'
  | 'custom'

export type AnimatedIconTrigger = 'hover' | 'click' | 'active' | 'state' | 'manual'

export type CustomIconMotionPreset =
  | 'pendulum'
  | 'orbit'
  | 'lift'
  | 'tilt-lid'
  | 'twinkle'
  | 'pulse-ring'
  | 'stroke-draw'

export interface CustomIconMotionVars {
  readonly rotateDeg?: number
  readonly txPx?: number
  readonly tyPx?: number
  readonly scale?: number
  readonly durationMs?: number
  readonly origin?: string
}

export interface AnimatedIconProps {
  /** Built-in multi-part semantic icon name, or `'custom'` paired with custom SVG `children`. */
  readonly name: AnimatedIconName
  /** Active / toggled state (used by stateful icons like `heart`, `bookmark`, `volume`, `play-pause`, `sun-moon`, `settings`). */
  readonly active?: boolean
  /** Even integer pixel size recommended (`16`, `18`, `20`, `22`, `24`) for zero subpixel rotation jitter. */
  readonly size?: number
  /** Interaction trigger channel; `'hover'` also responds to parent `button:hover` / `a:hover`. */
  readonly trigger?: AnimatedIconTrigger
  /** Increment to replay the icon's characteristic motion imperatively (works with any `trigger`). */
  readonly pulse?: number
  /** Open custom motion preset applied to `[data-part="primary" | "secondary" | "accent"]` inside custom SVG `children`. */
  readonly customMotion?: CustomIconMotionPreset
  /** Optional fine-grained CSS custom property overrides for custom SVG motion trajectories. */
  readonly motionVars?: CustomIconMotionVars
  /** Custom SVG artwork (when `name="custom"`); tag sub-paths with `data-part="primary" | "secondary" | "accent"`. */
  readonly children?: ReactNode
  readonly className?: string
  readonly testId?: string
}

function renderIntrinsicSvg(name: Exclude<AnimatedIconName, 'custom'>, size: number, active: boolean): ReactNode {
  switch (name) {
    case 'compass':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <circle data-part="frame" cx="12" cy="12" r="9.5" />
          <polygon
            data-part="needle"
            points="16.2 7.8 14.1 14.1 7.8 16.2 9.9 9.9 16.2 7.8"
            fill={active ? 'currentColor' : 'none'}
          />
        </svg>
      )

    case 'flame':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path
            data-part="outer"
            d="M12 2.8c.6 3.2-1.8 4.9-3.2 6.6-1.5 1.8-2.3 3.4-2.3 5.3a5.5 5.5 0 0 0 11 0c0-3.3-2-5.9-3.3-7.6-.4 1.3-1.2 2.1-2.2 2.3.5-2.1.6-4.5 0-6.6Z"
          />
          <path
            data-part="core"
            d="M12 12.6c-.8 1.2-1.7 2.1-1.7 3.4a1.9 1.9 0 0 0 3.8 0c0-1.3-.9-2.2-2.1-3.4Z"
            fill={active ? 'currentColor' : 'none'}
          />
        </svg>
      )

    case 'layers':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <polygon data-part="top" points="12 3.5 21 8.2 12 12.9 3 8.2 12 3.5" fill={active ? 'currentColor' : 'none'} />
          <polyline data-part="mid" points="3 12.8 12 17.5 21 12.8" />
          <polyline data-part="bottom" points="3 17.2 12 21.5 21 17.2" />
        </svg>
      )

    case 'folder-heart':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path
            data-part="shell"
            d="M3.5 6.5a2 2 0 0 1 2-2h4.2l2 2.4h6.8a2 2 0 0 1 2 2v8.6a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-11Z"
          />
          <path
            data-part="heart"
            d="M12 16.4l-2.6-2.4a1.95 1.95 0 0 1 2.6-2.9 1.95 1.95 0 0 1 2.6 2.9L12 16.4Z"
            fill={active ? 'currentColor' : 'none'}
          />
        </svg>
      )

    case 'upload':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path data-part="tray" d="M4 15.5v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3" />
          <g data-part="arrow">
            <polyline points="7.5 9.2 12 4.7 16.5 9.2" />
            <line x1="12" y1="4.7" x2="12" y2="15.2" />
          </g>
        </svg>
      )

    case 'download':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path data-part="tray" d="M4 15.5v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3" />
          <g data-part="arrow">
            <polyline points="7.5 10.6 12 15.1 16.5 10.6" />
            <line x1="12" y1="4.5" x2="12" y2="15.1" />
          </g>
        </svg>
      )

    case 'bell':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path
            data-part="dome"
            d="M6.2 9a5.8 5.8 0 0 1 11.6 0c0 5.8 2.4 7.6 2.4 7.6H3.8S6.2 14.8 6.2 9Z"
            fill={active ? 'currentColor' : 'none'}
          />
          <path data-part="clapper" d="M10.1 20a2.1 2.1 0 0 0 3.8 0" />
        </svg>
      )

    case 'sparkles':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.85" strokeLinecap="round" strokeLinejoin="round">
          <path
            data-part="star-main"
            d="M11 3.4 12.7 9l5.6 1.7-5.6 1.7L11 18l-1.7-5.6-5.6-1.7 5.6-1.7L11 3.4Z"
            fill={active ? 'currentColor' : 'none'}
          />
          <g data-part="star-sub">
            <path d="M19 3.2v3.6M17.2 5h3.6" />
            <path d="M5.2 16.4v2.8M3.8 17.8h2.8" />
          </g>
        </svg>
      )

    case 'trash':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <g data-part="lid">
            <path d="M3.8 6.4h16.4" />
            <path d="M8.5 6.4V4.5a1.5 1.5 0 0 1 1.5-1.5h4a1.5 1.5 0 0 1 1.5 1.5v1.9" />
          </g>
          <g data-part="body">
            <path d="M18.4 8.2v10.8a2 2 0 0 1-2 2H7.6a2 2 0 0 1-2-2V8.2" />
            <line x1="10" y1="11.5" x2="10" y2="17" />
            <line x1="14" y1="11.5" x2="14" y2="17" />
          </g>
        </svg>
      )

    case 'refresh':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <g data-part="rotor">
            <path d="M20.2 11a8.2 8.2 0 0 0-14.3-5.2L3.8 8" />
            <polyline points="3.8 3.6 3.8 8 8.2 8" />
            <path d="M3.8 13a8.2 8.2 0 0 0 14.3 5.2L20.2 16" />
            <polyline points="20.2 20.4 20.2 16 15.8 16" />
          </g>
        </svg>
      )

    case 'settings':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <g data-part="gear">
            <circle cx="12" cy="12" r="3.1" />
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" />
          </g>
        </svg>
      )

    case 'heart':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
          <path
            data-part="chamber"
            d="M12 20.4L4.9 13.6A5.2 5.2 0 0 1 12 6.3a5.2 5.2 0 0 1 7.1 7.3L12 20.4Z"
            fill={active ? 'currentColor' : 'transparent'}
            stroke="currentColor"
            strokeWidth="2"
            strokeLinejoin="round"
          />
        </svg>
      )

    case 'bookmark':
      return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
          <path
            data-part="ribbon"
            d="M6.5 4.5H17.5C18.1 4.5 18.5 4.9 18.5 5.5V20L12 15.8L5.5 20V5.5C5.5 4.9 5.9 4.5 6.5 4.5Z"
            fill={active ? 'currentColor' : 'transparent'}
            stroke="currentColor"
            strokeWidth="2"
            strokeLinejoin="round"
          />
        </svg>
      )

    case 'volume':
      return (
        <MorphSwap stateKey={active ? 'sound' : 'mute'}>
          <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
            <path data-part="speaker" d="M4.5 9.5H8.5L13.5 5V19L8.5 14.5H4.5V9.5Z" fill="currentColor" />
            {active ? (
              <g stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                <path data-part="wave-1" d="M16.5 9.2C17.7 10.6 17.7 13.4 16.5 14.8" />
                <path data-part="wave-2" d="M19.2 6.8C21.2 9.5 21.2 14.5 19.2 17.2" />
              </g>
            ) : (
              <g data-part="mute-x" stroke="var(--dkf-danger-text)" strokeWidth="2" strokeLinecap="round">
                <line x1="16.5" y1="9.5" x2="21" y2="14.5" />
                <line x1="21" y1="9.5" x2="16.5" y2="14.5" />
              </g>
            )}
          </svg>
        </MorphSwap>
      )

    case 'play-pause':
      return (
        <MorphSwap stateKey={active ? 'pause' : 'play'}>
          <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
            {active ? (
              <g data-part="bars">
                <rect x="6.5" y="5" width="4" height="14" rx="1.6" fill="currentColor" />
                <rect x="13.5" y="5" width="4" height="14" rx="1.6" fill="currentColor" />
              </g>
            ) : (
              <path
                data-part="triangle"
                d="M7.5 5.4C7.5 4.5 8.5 4 9.2 4.5L19.1 11.1C19.8 11.5 19.8 12.5 19.1 12.9L9.2 19.5C8.5 20 7.5 19.5 7.5 18.6V5.4Z"
                fill="currentColor"
              />
            )}
          </svg>
        </MorphSwap>
      )

    case 'sun-moon':
      return (
        <MorphSwap stateKey={active ? 'moon' : 'sun'}>
          <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
            {active ? (
              <path
                data-part="moon"
                d="M20.4 14.8A8.5 8.5 0 0 1 9.2 3.6a8.5 8.5 0 1 0 11.2 11.2Z"
                fill="currentColor"
              />
            ) : (
              <g data-part="sun" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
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
      )
  }
}

/**
 * Composable 3-layer vector icon choreography primitive:
 * 1. Orthogonally coexists with host container tactile water ripples (`SoftIconButton` / `Button` / sidebar links).
 * 2. Provides 16 built-in multi-part semantic SVG animations (`data-part` sub-element trajectories inspired by
 *    `KIRAKIRA-Cerasus` & `pqoqubbw/icons` with zero third-party animation runtime).
 * 3. Supports an open custom icon choreography contract (`name="custom"` + `customMotion` presets & `motionVars`)
 *    for arbitrary author-supplied multi-part SVG artwork.
 */
export function AnimatedIcon({
  name,
  active = false,
  size = 20,
  trigger = 'hover',
  pulse = 0,
  customMotion,
  motionVars,
  children,
  className,
  testId,
}: AnimatedIconProps) {
  const rootRef = useRef<HTMLSpanElement>(null)
  const prevActiveRef = useRef(active)
  const prevPulseRef = useRef(pulse)
  const seqRef = useRef(0)
  const [pulseParity, setPulseParity] = useState<'odd' | 'even' | undefined>(undefined)
  const [transitionMode, setTransitionMode] = useState<'idle' | 'activate' | 'deactivate'>('idle')

  useLayoutEffect(() => {
    if (prevActiveRef.current === active) return
    prevActiveRef.current = active
    seqRef.current += 1
    setTransitionMode(active ? 'activate' : 'deactivate')
    setPulseParity(seqRef.current % 2 === 1 ? 'odd' : 'even')
  }, [active])

  useEffect(() => {
    if (prevPulseRef.current === pulse) return
    prevPulseRef.current = pulse
    seqRef.current += 1
    setPulseParity(seqRef.current % 2 === 1 ? 'odd' : 'even')
  }, [pulse])

  const customStyle: CSSProperties = {
    width: `${size}px`,
    height: `${size}px`,
    ...(motionVars?.rotateDeg !== undefined ? { ['--dkf-icon-rotate' as string]: `${motionVars.rotateDeg}deg` } : null),
    ...(motionVars?.txPx !== undefined ? { ['--dkf-icon-tx' as string]: `${motionVars.txPx}px` } : null),
    ...(motionVars?.tyPx !== undefined ? { ['--dkf-icon-ty' as string]: `${motionVars.tyPx}px` } : null),
    ...(motionVars?.scale !== undefined ? { ['--dkf-icon-scale' as string]: String(motionVars.scale) } : null),
    ...(motionVars?.durationMs !== undefined ? { ['--dkf-icon-duration' as string]: `${motionVars.durationMs}ms` } : null),
    ...(motionVars?.origin !== undefined ? { ['--dkf-icon-origin' as string]: motionVars.origin } : null),
  }

  const triggerSelfPulse = () => {
    seqRef.current += 1
    setPulseParity(seqRef.current % 2 === 1 ? 'odd' : 'even')
  }

  return (
    <span
      ref={rootRef}
      aria-hidden="true"
      data-testid={testId}
      data-icon-name={name}
      data-trigger={trigger}
      data-active={active ? 'true' : 'false'}
      data-transition={transitionMode}
      data-pulse-parity={pulseParity}
      data-custom-motion={customMotion}
      className={['dkf-ico', className].filter(Boolean).join(' ')}
      style={customStyle}
      onClick={trigger === 'click' ? triggerSelfPulse : undefined}
    >
      {name === 'custom' ? children : renderIntrinsicSvg(name, size, active)}
    </span>
  )
}
