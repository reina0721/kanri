import { useEffect, useRef } from 'react'

export type RippleTone = 'neutral' | 'tinted' | 'success' | 'warning' | 'danger' | 'on-accent'
export type RippleLayer = 'underlay' | 'overlay'

export interface RippleOptions {
  readonly disabled?: boolean
  readonly tone?: RippleTone
  readonly centered?: boolean
  /**
   * Controls where `.dkf-ripple-layer` paints relative to children of the ripple surface:
   * - `'underlay'` (default, `z-index: 1`): sits above the host's own background and below crisp text/icons.
   * - `'overlay'` (`z-index: 3`): shimmers over opaque media children (`<svg>`, `<img>`, `<CoverSceneArt>`)
   *   while staying beneath crisp typography, interactive sub-actions/badges (`z-index: 4`), and inset selection rings (`z-index: 5`).
   */
  readonly layer?: RippleLayer
}

export interface RippleDataAttributes {
  readonly 'data-dkf-ripple'?: RippleTone
  readonly 'data-dkf-ripple-host'?: ''
  readonly 'data-dkf-ripple-tone'?: RippleTone
  readonly 'data-dkf-ripple-centered'?: 'true'
  readonly 'data-dkf-ripple-layer'?: RippleLayer
}

export interface RippleTelemetryEvent {
  readonly pointerType: string
  readonly tone: RippleTone
  readonly radiusPx: number
  readonly cancelledByScroll: boolean
  readonly timestamp: number
}

const telemetryListeners = new Set<(event: RippleTelemetryEvent) => void>()

export function subscribeRippleTelemetry(listener: (event: RippleTelemetryEvent) => void): () => void {
  telemetryListeners.add(listener)
  return () => {
    telemetryListeners.delete(listener)
  }
}

function emitRippleTelemetry(event: RippleTelemetryEvent): void {
  if (telemetryListeners.size === 0) return
  for (const listener of telemetryListeners) {
    listener(event)
  }
}

const EASE_OUT_MAX = 'cubic-bezier(0, 0, 0, 1)'
const SPREAD_DURATION_MS = 920
const FADE_DURATION_MS = 460
const TOUCH_HOLD_DELAY_MS = 70
const TOUCH_SCROLL_CANCEL_PX = 8
const RIPPLE_HOST_SELECTOR = '[data-dkf-ripple], [data-dkf-ripple-host]'
const NESTED_INTERACTIVE_SELECTOR =
  'button, a, input, select, textarea, [role="button"], [role="switch"], [role="tab"], [data-dkf-nested-action="true"]'

interface DelegatedPointerSession {
  readonly host: HTMLElement
  readonly tone: RippleTone
  readonly centered: boolean
  readonly layer: RippleLayer
  readonly pointerType: string
  readonly downX: number
  readonly downY: number
  pendingTouchTimer: ReturnType<typeof setTimeout> | null
  pendingTouchOrigin: { x: number; y: number } | null
  spawned: boolean
}

interface DelegatedDocumentState {
  readonly activePointers: Map<number, DelegatedPointerSession>
  readonly hostWaves: WeakMap<HTMLElement, Set<HTMLElement>>
}

const delegatedDocuments = new WeakMap<Document, DelegatedDocumentState>()
let delegatedDocumentCount = 0

export function getDelegatedRippleDocumentCount(): number {
  return delegatedDocumentCount
}

export function isReducedMotionPreferred(doc?: Document): boolean {
  const targetDoc = doc ?? (typeof document !== 'undefined' ? document : undefined)
  if (!targetDoc) return false
  if (targetDoc.documentElement.dataset.reducedMotion === 'true') return true
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  }
  return false
}

function isHostDisabled(host: HTMLElement): boolean {
  return (
    host.getAttribute('data-dkf-ripple') === 'off' ||
    host.matches(':disabled, [disabled], [aria-disabled="true"], [data-disabled="true"]')
  )
}

function isNestedInteractiveTarget(target: EventTarget | null, host: HTMLElement): boolean {
  if (!(target instanceof Element)) return false
  const interactive = target.closest(NESTED_INTERACTIVE_SELECTOR)
  if (!interactive || interactive === host || !host.contains(interactive)) return false
  if (interactive.getAttribute('data-dkf-ripple-passthrough') === 'true') return false
  return true
}

function resolveRippleSurface(host: HTMLElement): HTMLElement {
  const candidates = host.querySelectorAll<HTMLElement>('[data-dkf-ripple-surface]')
  for (const candidate of candidates) {
    if (candidate.closest(RIPPLE_HOST_SELECTOR) === host) {
      return candidate
    }
  }
  return host
}

function resolveLayer(host: HTMLElement, surface: HTMLElement): RippleLayer {
  const attr = surface.getAttribute('data-dkf-ripple-layer') ?? host.getAttribute('data-dkf-ripple-layer')
  return attr === 'overlay' ? 'overlay' : 'underlay'
}

function ensureRippleLayer(surface: HTMLElement, layerMode: RippleLayer, tone: RippleTone): HTMLElement {
  for (const child of surface.children) {
    if (child instanceof HTMLElement && child.classList.contains('dkf-ripple-layer')) {
      child.classList.toggle('dkf-ripple-layer--overlay', layerMode === 'overlay')
      child.setAttribute('data-dkf-ripple-layer', layerMode)
      child.setAttribute('data-dkf-ripple-tone', tone)
      return child
    }
  }
  const layer = surface.ownerDocument.createElement('span')
  layer.className = layerMode === 'overlay' ? 'dkf-ripple-layer dkf-ripple-layer--overlay' : 'dkf-ripple-layer'
  layer.setAttribute('aria-hidden', 'true')
  layer.setAttribute('data-dkf-ripple-layer', layerMode)
  layer.setAttribute('data-dkf-ripple-tone', tone)
  if (layerMode === 'overlay') {
    surface.append(layer)
  } else {
    surface.prepend(layer)
  }
  return layer
}

function computeEnvelopeRadius(rect: DOMRect, clientX: number, clientY: number): number {
  const d1 = Math.hypot(clientX - rect.left, clientY - rect.top)
  const d2 = Math.hypot(rect.right - clientX, clientY - rect.top)
  const d3 = Math.hypot(clientX - rect.left, rect.bottom - clientY)
  const d4 = Math.hypot(rect.right - clientX, rect.bottom - clientY)
  return Math.max(d1, d2, d3, d4) + 2
}

function resolveTone(host: HTMLElement): RippleTone {
  const attr = host.getAttribute('data-dkf-ripple') || host.getAttribute('data-dkf-ripple-tone')
  if (
    attr === 'neutral' ||
    attr === 'tinted' ||
    attr === 'success' ||
    attr === 'warning' ||
    attr === 'danger' ||
    attr === 'on-accent'
  ) {
    return attr
  }
  return 'tinted'
}

function getHostWaveSet(state: DelegatedDocumentState, host: HTMLElement): Set<HTMLElement> {
  let waves = state.hostWaves.get(host)
  if (!waves) {
    waves = new Set<HTMLElement>()
    state.hostWaves.set(host, waves)
  }
  return waves
}

function spawnWaveOnHost(
  state: DelegatedDocumentState,
  host: HTMLElement,
  clientX: number,
  clientY: number,
  pointerType: string,
  tone: RippleTone,
  centered: boolean,
  layerMode: RippleLayer,
): void {
  if (isReducedMotionPreferred(host.ownerDocument)) return
  const surface = resolveRippleSurface(host)
  const rect = surface.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return

  const clampedX = Math.max(rect.left, Math.min(rect.right, clientX))
  const clampedY = Math.max(rect.top, Math.min(rect.bottom, clientY))
  const cx = centered ? rect.left + rect.width / 2 : clampedX
  const cy = centered ? rect.top + rect.height / 2 : clampedY
  const radius = computeEnvelopeRadius(rect, cx, cy)
  const size = radius * 2
  const left = cx - rect.left - radius
  const top = cy - rect.top - radius

  emitRippleTelemetry({
    pointerType,
    tone,
    radiusPx: Math.round(radius),
    cancelledByScroll: false,
    timestamp: Date.now(),
  })

  const layer = ensureRippleLayer(surface, layerMode, tone)
  const wave = surface.ownerDocument.createElement('span')
  wave.className = 'dkf-ripple-wave'
  wave.style.width = `${size}px`
  wave.style.height = `${size}px`
  wave.style.left = `${left}px`
  wave.style.top = `${top}px`
  layer.appendChild(wave)
  getHostWaveSet(state, host).add(wave)

  if (typeof wave.animate === 'function') {
    wave.animate([{ transform: 'scale(0)' }, { transform: 'scale(1)' }], {
      duration: SPREAD_DURATION_MS,
      easing: EASE_OUT_MAX,
      fill: 'forwards',
    })
  }
}

function fadeHostWaves(state: DelegatedDocumentState, host: HTMLElement): void {
  delete host.dataset.dkfPressed
  const waves = state.hostWaves.get(host)
  if (!waves || waves.size === 0) return
  for (const wave of waves) {
    if (wave.dataset.fading === 'true') continue
    wave.dataset.fading = 'true'
    waves.delete(wave)
    if (typeof wave.animate === 'function') {
      const fade = wave.animate([{ opacity: 1 }, { opacity: 0 }], {
        duration: FADE_DURATION_MS,
        easing: EASE_OUT_MAX,
        fill: 'forwards',
      })
      fade.finished.then(
        () => wave.remove(),
        () => wave.remove(),
      )
    } else {
      wave.remove()
    }
  }
}

function cancelSessionTimer(session: DelegatedPointerSession): void {
  if (session.pendingTouchTimer !== null) {
    clearTimeout(session.pendingTouchTimer)
    session.pendingTouchTimer = null
  }
  session.pendingTouchOrigin = null
}

/**
 * Installs a single O(1) document-level delegated pointer engine for feathered water ripples:
 * - Zero per-element `useEffect` / `addEventListener` overhead regardless of list size (50 or 10,000 items).
 * - Resolves the innermost `[data-dkf-ripple]` / `[data-dkf-ripple-host]` ancestor cleanly so nested
 *   actions (e.g. `SoftIconButton` inside `ThumbCard`, or `.dkf-tag__action` + `.dkf-tag__remove` inside `Tag`)
 *   each ripple independently with zero bubble leakage or swallowed ripples.
 * - Preserves the `70ms` / `> 8px` touch scroll guard, release fade without jump, and live telemetry.
 */
export function ensureDocumentRippleDelegation(doc?: Document): void {
  const targetDoc = doc ?? (typeof document !== 'undefined' ? document : undefined)
  if (!targetDoc || delegatedDocuments.has(targetDoc)) return

  const state: DelegatedDocumentState = {
    activePointers: new Map(),
    hostWaves: new WeakMap(),
  }
  delegatedDocuments.set(targetDoc, state)
  delegatedDocumentCount += 1

  const settlePointer = (pointerId: number, isPointerUp: boolean) => {
    const session = state.activePointers.get(pointerId)
    if (!session) return
    state.activePointers.delete(pointerId)

    if (session.pendingTouchOrigin) {
      const { x, y } = session.pendingTouchOrigin
      cancelSessionTimer(session)
      if (isPointerUp && !isHostDisabled(session.host)) {
        spawnWaveOnHost(
          state,
          session.host,
          x,
          y,
          session.pointerType,
          session.tone,
          session.centered,
          session.layer,
        )
      }
    } else {
      cancelSessionTimer(session)
    }
    fadeHostWaves(state, session.host)
  }

  targetDoc.addEventListener(
    'pointerdown',
    (event: PointerEvent) => {
      if (event.button !== 0) return
      if (!(event.target instanceof Element)) return

      const host = event.target.closest<HTMLElement>(RIPPLE_HOST_SELECTOR)
      if (!host || isHostDisabled(host)) return
      if (isNestedInteractiveTarget(event.target, host)) return

      // Ensure attribute consistency if host only declared data-dkf-ripple
      const tone = resolveTone(host)
      const surface = resolveRippleSurface(host)
      const layerMode = resolveLayer(host, surface)
      if (!host.hasAttribute('data-dkf-ripple-host')) {
        host.setAttribute('data-dkf-ripple-host', '')
      }
      if (!host.hasAttribute('data-dkf-ripple-tone')) {
        host.setAttribute('data-dkf-ripple-tone', tone)
      }

      const centered = host.getAttribute('data-dkf-ripple-centered') === 'true'
      const pointerType = event.pointerType || 'mouse'

      // Clear any stale session for the same pointerId
      settlePointer(event.pointerId, false)

      const session: DelegatedPointerSession = {
        host,
        tone,
        centered,
        layer: layerMode,
        pointerType,
        downX: event.clientX,
        downY: event.clientY,
        pendingTouchTimer: null,
        pendingTouchOrigin: null,
        spawned: false,
      }
      state.activePointers.set(event.pointerId, session)

      if (pointerType === 'touch') {
        session.pendingTouchOrigin = { x: event.clientX, y: event.clientY }
        session.pendingTouchTimer = setTimeout(() => {
          if (!session.pendingTouchOrigin) return
          const { x, y } = session.pendingTouchOrigin
          session.pendingTouchTimer = null
          session.pendingTouchOrigin = null
          if (isHostDisabled(host)) return
          host.dataset.dkfPressed = 'true'
          session.spawned = true
          spawnWaveOnHost(state, host, x, y, 'touch', tone, centered, layerMode)
        }, TOUCH_HOLD_DELAY_MS)
        return
      }

      host.dataset.dkfPressed = 'true'
      session.spawned = true
      spawnWaveOnHost(state, host, event.clientX, event.clientY, pointerType, tone, centered, layerMode)
    },
    true,
  )

  targetDoc.addEventListener(
    'pointermove',
    (event: PointerEvent) => {
      const session = state.activePointers.get(event.pointerId)
      if (!session || !session.pendingTouchOrigin) return
      const dist = Math.hypot(
        event.clientX - session.pendingTouchOrigin.x,
        event.clientY - session.pendingTouchOrigin.y,
      )
      if (dist > TOUCH_SCROLL_CANCEL_PX) {
        emitRippleTelemetry({
          pointerType: 'touch',
          tone: session.tone,
          radiusPx: 0,
          cancelledByScroll: true,
          timestamp: Date.now(),
        })
        cancelSessionTimer(session)
        state.activePointers.delete(event.pointerId)
        fadeHostWaves(state, session.host)
      }
    },
    { passive: true, capture: true },
  )

  targetDoc.addEventListener(
    'pointerout',
    (event: PointerEvent) => {
      const session = state.activePointers.get(event.pointerId)
      if (!session || session.pointerType === 'touch') return
      const related = event.relatedTarget as Node | null
      if (related && session.host.contains(related)) return
      // Ignore synthetic pointerout emitted when prepending/appending the ripple layer
      // or when a hover-lifted card/button (-6px / -2px) sinks down under a stationary cursor on press.
      if (Math.hypot(event.clientX - session.downX, event.clientY - session.downY) <= 4) {
        return
      }
      const rect = session.host.getBoundingClientRect()
      if (
        rect.width > 0 &&
        rect.height > 0 &&
        event.clientX >= rect.left - 1 &&
        event.clientX <= rect.right + 1 &&
        event.clientY >= rect.top - 1 &&
        event.clientY <= rect.bottom + 1
      ) {
        return
      }
      settlePointer(event.pointerId, false)
    },
    true,
  )

  targetDoc.addEventListener('pointerup', (event: PointerEvent) => settlePointer(event.pointerId, true), true)
  targetDoc.addEventListener(
    'pointercancel',
    (event: PointerEvent) => settlePointer(event.pointerId, false),
    true,
  )

  targetDoc.defaultView?.addEventListener('blur', () => {
    for (const pointerId of Array.from(state.activePointers.keys())) {
      settlePointer(pointerId, false)
    }
  })
}

if (typeof document !== 'undefined') {
  ensureDocumentRippleDelegation(document)
}

/**
 * Zero-hook declarative attribute helper for O(1) document-delegated ripples.
 * Sets both `data-dkf-ripple` and `data-dkf-ripple-host` / `data-dkf-ripple-tone` so CSS layers,
 * architecture guards, and telemetry work with zero per-element `useEffect` listeners.
 */
export function rippleProps(options: RippleOptions = {}): RippleDataAttributes {
  if (typeof document !== 'undefined') {
    ensureDocumentRippleDelegation(document)
  }
  if (options.disabled) {
    return {}
  }
  const tone: RippleTone = options.tone ?? 'tinted'
  const layer = options.layer
  return {
    'data-dkf-ripple': tone,
    'data-dkf-ripple-host': '',
    'data-dkf-ripple-tone': tone,
    ...(options.centered ? { 'data-dkf-ripple-centered': 'true' as const } : {}),
    ...(layer === 'overlay' ? { 'data-dkf-ripple-layer': 'overlay' as const } : {}),
  }
}

/**
 * Imperative compatibility helper delegating through the O(1) document ripple engine
 * without registering per-element DOM listeners.
 */
export function attachRipple(host: HTMLElement, options: RippleOptions = {}): () => void {
  ensureDocumentRippleDelegation(host.ownerDocument)

  if (options.disabled) {
    host.removeAttribute('data-dkf-ripple')
    host.removeAttribute('data-dkf-ripple-host')
    host.removeAttribute('data-dkf-ripple-tone')
    host.removeAttribute('data-dkf-ripple-centered')
    host.removeAttribute('data-dkf-ripple-layer')
    delete host.dataset.dkfPressed
    return () => {}
  }

  const resolvedTone: RippleTone = options.tone ?? 'tinted'
  host.setAttribute('data-dkf-ripple', resolvedTone)
  host.setAttribute('data-dkf-ripple-host', '')
  host.setAttribute('data-dkf-ripple-tone', resolvedTone)
  if (options.centered) {
    host.setAttribute('data-dkf-ripple-centered', 'true')
  } else {
    host.removeAttribute('data-dkf-ripple-centered')
  }
  if (options.layer === 'overlay') {
    host.setAttribute('data-dkf-ripple-layer', 'overlay')
  } else {
    host.removeAttribute('data-dkf-ripple-layer')
  }

  return () => {
    delete host.dataset.dkfPressed
    const state = delegatedDocuments.get(host.ownerDocument)
    if (state) {
      const waves = state.hostWaves.get(host)
      if (waves) {
        for (const wave of waves) wave.remove()
        waves.clear()
      }
    }
  }
}

/**
 * Convenience hook binding `attachRipple` to any interactive HTML element ref cleanly.
 */
export function useRippleRef<T extends HTMLElement = HTMLElement>(options: RippleOptions = {}) {
  const ref = useRef<T | null>(null)
  const { disabled, tone, centered, layer } = options

  useEffect(() => {
    if (!ref.current) return
    return attachRipple(ref.current, { disabled, tone, centered, layer })
  }, [centered, disabled, layer, tone])

  return ref
}
