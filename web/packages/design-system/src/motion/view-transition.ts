import { isReducedMotionPreferred } from './ripple.ts'

export interface ThemeTransitionOrigin {
  readonly x: number
  readonly y: number
}

export interface TransitionOriginEventLike {
  readonly clientX: number
  readonly clientY: number
  readonly detail?: number
  readonly currentTarget?: EventTarget | null
}

interface ViewTransitionHandle {
  readonly ready: Promise<void>
  readonly finished: Promise<void>
  skipTransition?: () => void
}

const SPREAD_DURATION_MS = 420
const SHRINK_DURATION_MS = 400

function resolveRootEasing(root: HTMLElement, tokenName: string, fallback: string): string {
  if (typeof getComputedStyle !== 'function') return fallback
  const value = getComputedStyle(root).getPropertyValue(tokenName).trim()
  return value.length > 0 ? value : fallback
}

let lastPointerOrigin: ThemeTransitionOrigin | undefined
let pointerTrackerInstalled = false
let activeTransition: ViewTransitionHandle | null = null
let transitionEpoch = 0

function ensurePointerOriginTracker(doc: Document): void {
  if (pointerTrackerInstalled || typeof window === 'undefined') return
  pointerTrackerInstalled = true
  doc.addEventListener(
    'pointerdown',
    event => {
      if (event.clientX !== 0 || event.clientY !== 0) {
        lastPointerOrigin = { x: event.clientX, y: event.clientY }
      }
    },
    { capture: true, passive: true },
  )
}

function getElementCenter(el: Element | null | undefined): ThemeTransitionOrigin | undefined {
  if (!el || typeof el.getBoundingClientRect !== 'function') return undefined
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 && rect.height <= 0) return undefined
  return {
    x: rect.left + rect.width / 2,
    y: rect.top + rect.height / 2,
  }
}

/**
 * Resolves exact circular transition origin from pointer click coordinates,
 * falling back cleanly to the activated button center on keyboard Enter/Space (`detail === 0`).
 */
export function resolveTransitionOriginFromEvent(
  event?: TransitionOriginEventLike | null,
): ThemeTransitionOrigin | undefined {
  if (!event) return undefined
  const isKeyboardActivation = event.detail === 0 && event.clientX === 0 && event.clientY === 0
  if (!isKeyboardActivation && (event.clientX !== 0 || event.clientY !== 0)) {
    return { x: event.clientX, y: event.clientY }
  }
  if (event.currentTarget instanceof Element) {
    return getElementCenter(event.currentTarget)
  }
  return undefined
}

function resolveEffectiveOrigin(
  doc: Document,
  explicitOrigin?: ThemeTransitionOrigin,
): ThemeTransitionOrigin {
  if (
    explicitOrigin &&
    Number.isFinite(explicitOrigin.x) &&
    Number.isFinite(explicitOrigin.y) &&
    (explicitOrigin.x !== 0 || explicitOrigin.y !== 0)
  ) {
    return explicitOrigin
  }
  const activeCenter = getElementCenter(doc.activeElement)
  if (lastPointerOrigin) {
    return lastPointerOrigin
  }
  if (activeCenter) {
    return activeCenter
  }
  return {
    x: window.innerWidth / 2,
    y: window.innerHeight / 2,
  }
}

/**
 * Zero-residue, zero-dead-zone circular Day/Night ViewTransition (KIRAKIRA-Cerasus inspired):
 * 1. Uses precompiled static `[data-vt-running='true']` CSS rules instead of dynamically mutating
 *    `adoptedStyleSheets`, eliminating pre/post full-tree stylesheet cascade stalls and pausing
 *    background infinite `@keyframes` during the sweep.
 * 2. Never uses `fill: 'forwards'` on `::view-transition-*(root)` pseudo-elements and explicitly
 *    pins `bottomPseudo` to `clipPath: ['none', 'none']` + cancels all WAAPI instances in `finally`,
 *    preventing Click #1 (`Light -> Dark`) from leaving a zombie `circle(0px)` clip on
 *    `::view-transition-old(root)` that would blank the screen on Click #2 (`Dark -> Light`).
 * 3. Uses immediate-launch asymmetric deceleration curves (`420ms` spread / `400ms` shrink) with
 *    zero perceptual dead-zone and full concurrency safety via `transitionEpoch` + `skipTransition()`.
 */
export async function runThemeCircleViewTransition(
  toDark: boolean,
  applyDomChange: () => void,
  origin?: ThemeTransitionOrigin,
): Promise<void> {
  if (typeof document === 'undefined' || typeof window === 'undefined') {
    applyDomChange()
    return
  }

  const doc = document
  const root = doc.documentElement
  ensurePointerOriginTracker(doc)

  const epoch = ++transitionEpoch
  if (activeTransition) {
    try {
      activeTransition.skipTransition?.()
    } catch {
      // Ignore already-finished transition skip errors
    }
    activeTransition = null
  }

  let applied = false
  const applyOnce = () => {
    if (applied) return
    applied = true
    applyDomChange()
    // Force synchronous style resolution before the browser snapshots ::view-transition-new(root)
    void root.offsetHeight
  }

  const releaseLock = () => {
    if (transitionEpoch !== epoch) return
    requestAnimationFrame(() => {
      if (transitionEpoch === epoch) {
        delete root.dataset.vtRunning
      }
    })
  }

  const startVT = (doc as Document & {
    startViewTransition?: (cb: () => void) => ViewTransitionHandle
  }).startViewTransition

  if (!startVT || isReducedMotionPreferred(doc) || doc.visibilityState === 'hidden') {
    root.dataset.vtRunning = 'true'
    applyOnce()
    releaseLock()
    return
  }

  const vw = window.innerWidth
  const vh = window.innerHeight
  const { x, y } = resolveEffectiveOrigin(doc, origin)
  const endRadius = Math.hypot(Math.max(x, vw - x), Math.max(y, vh - y))

  root.dataset.vtRunning = 'true'

  let vt: ViewTransitionHandle | null = null
  let bottomPin: Animation | null = null
  let clipAnim: Animation | null = null

  try {
    vt = startVT.call(doc, applyOnce)
    activeTransition = vt

    await vt.ready
    if (transitionEpoch !== epoch) {
      return
    }

    const isSpread = !toDark
    const duration = isSpread ? SPREAD_DURATION_MS : SHRINK_DURATION_MS
    const easing = isSpread
      ? resolveRootEasing(root, '--dkf-ease-out-damped', 'ease-out')
      : resolveRootEasing(root, '--dkf-ease-in-out-smooth', 'ease-in-out')
    const circleFrames = isSpread
      ? [`circle(0px at ${x}px ${y}px)`, `circle(${endRadius}px at ${x}px ${y}px)`]
      : [`circle(${endRadius}px at ${x}px ${y}px)`, `circle(0px at ${x}px ${y}px)`]

    const topPseudo = isSpread ? '::view-transition-new(root)' : '::view-transition-old(root)'
    const bottomPseudo = isSpread ? '::view-transition-old(root)' : '::view-transition-new(root)'

    bottomPin = root.animate(
      {
        clipPath: ['none', 'none'],
        zIndex: ['1', '1'],
      },
      {
        duration,
        pseudoElement: bottomPseudo,
      },
    )

    clipAnim = root.animate(
      {
        clipPath: circleFrames,
        zIndex: ['2147483647', '2147483647'],
      },
      {
        duration,
        easing,
        pseudoElement: topPseudo,
      },
    )

    await Promise.allSettled([clipAnim.finished, bottomPin.finished, vt.finished])
  } catch {
    // Gracefully absorb aborted transition on rapid multi-click or hidden tab
  } finally {
    if (transitionEpoch === epoch) {
      applyOnce()
    }
    try {
      clipAnim?.cancel()
      bottomPin?.cancel()
    } catch {
      // Ignore already-cancelled animations
    }
    if (activeTransition === vt) {
      activeTransition = null
    }
    releaseLock()
  }
}
