import { Dialog as BaseDialog } from '@base-ui/react/dialog'
import { ChevronLeft, ChevronRight, RotateCcw, X, ZoomIn, ZoomOut } from 'lucide-react'
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
  type WheelEvent,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  usePointerDragCapture,
  useRetainedOverlayValue,
} from '../control-contract.ts'

export interface LightboxItem {
  readonly id: string
  readonly title: string
  readonly subtitle?: string
  readonly renderMedia: () => ReactNode
  readonly renderThumbnail?: () => ReactNode
}

export interface LightboxProps {
  readonly open: boolean
  readonly onOpenChange: (open: boolean) => void
  readonly onOpenChangeComplete?: (open: boolean) => void
  readonly items: readonly LightboxItem[]
  readonly activeIndex: number
  readonly onActiveIndexChange: (nextIndex: number) => void
  readonly actions?: ReactNode
  readonly closeLabel?: string
  readonly prevLabel?: string
  readonly nextLabel?: string
  readonly zoomInLabel?: string
  readonly zoomOutLabel?: string
  readonly resetZoomLabel?: string
  readonly testId?: string
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

interface TransformSnapshot {
  scale: number
  x: number
  y: number
}

/**
 * 60fps Compositor-Driven Full-Viewport Lightbox:
 * - Ref-driven direct `style.transform` during pan, focal-point wheel/double-click zoom,
 *   and 2-pointer touch pinch-to-zoom (zero React `useState` per pointermove frame).
 * - Clamps pan offsets against live stage & media dimensions so images can never be dragged off-screen.
 * - At `1x` resting scale, supports velocity-aware horizontal flick swipe with directional entrance
 *   glide and `1:1` vertical pull-down-to-dismiss with dynamic backdrop dimming.
 * - Renders a bottom thumbnail filmstrip rail when `items.length > 1` and optional top `actions`.
 */
export function Lightbox({
  open,
  onOpenChange,
  onOpenChangeComplete,
  items,
  activeIndex,
  onActiveIndexChange,
  actions,
  closeLabel,
  prevLabel,
  nextLabel,
  zoomInLabel,
  zoomOutLabel,
  resetZoomLabel,
  testId = 'lightbox',
}: LightboxProps) {
  const messages = useDesignSystemMessages()
  const { value: frozenMedia, clearRetained: clearFrozenMedia } = useRetainedOverlayValue(open, {
    items,
    activeIndex,
  })
  const displayedItems = frozenMedia.items
  const safeCount = Math.max(1, displayedItems.length)
  const clampedIdx = clamp(frozenMedia.activeIndex, 0, safeCount - 1)
  const current = displayedItems[clampedIdx]

  const popupRef = useRef<HTMLDivElement>(null)
  const stageRef = useRef<HTMLDivElement>(null)
  const mediaRef = useRef<HTMLDivElement>(null)
  const navDirRef = useRef<'prev' | 'next' | null>(null)
  const tfRef = useRef<TransformSnapshot>({ scale: 1, x: 0, y: 0 })
  const pointersRef = useRef<Map<number, { x: number; y: number }>>(new Map())
  const gestureRef = useRef<{
    mode: 'idle' | 'pan' | 'undecided' | 'swipe' | 'pull-dismiss' | 'pinch'
    startX: number
    startY: number
    lastX: number
    lastY: number
    lastTime: number
    vx: number
    vy: number
    baseX: number
    baseY: number
    initialPinchDist: number
    initialScale: number
  }>({
    mode: 'idle',
    startX: 0,
    startY: 0,
    lastX: 0,
    lastY: 0,
    lastTime: 0,
    vx: 0,
    vy: 0,
    baseX: 0,
    baseY: 0,
    initialPinchDist: 1,
    initialScale: 1,
  })

  // Only updated on discrete zoom steps / settle so topbar tabular readout renders without 60fps churn
  const [zoomPct, setZoomPct] = useState(100)

  const clampPan = useCallback((x: number, y: number, scale: number): { x: number; y: number } => {
    if (scale <= 1.01) return { x: 0, y: 0 }
    const stageRect = stageRef.current?.getBoundingClientRect()
    const mediaEl = mediaRef.current
    const baseW = mediaEl ? mediaEl.offsetWidth : (stageRect?.width ?? 800) * 0.8
    const baseH = mediaEl ? mediaEl.offsetHeight : (stageRect?.height ?? 600) * 0.72
    const stageW = stageRect?.width ?? baseW
    const stageH = stageRect?.height ?? baseH

    const maxX = Math.max((baseW * scale - stageW * 0.55) / 2, baseW * (scale - 1) * 0.5)
    const maxY = Math.max((baseH * scale - stageH * 0.55) / 2, baseH * (scale - 1) * 0.5)
    return {
      x: clamp(x, -maxX, maxX),
      y: clamp(y, -maxY, maxY),
    }
  }, [])

  const applyTransformToDom = useCallback((next: TransformSnapshot, animated: boolean) => {
    tfRef.current = next
    const el = mediaRef.current
    if (!el) return
    el.style.transition = animated
      ? 'transform 190ms var(--dkf-ease-out-smooth), opacity 180ms var(--dkf-ease-out-max)'
      : 'none'
    el.style.transform = `translate3d(${next.x.toFixed(1)}px, ${next.y.toFixed(1)}px, 0) scale(${next.scale.toFixed(3)})`
  }, [])

  const restoreBackdropOpacity = useCallback((animated: boolean) => {
    const popup = popupRef.current
    if (!popup) return
    popup.style.transition = animated
      ? 'opacity 200ms var(--dkf-ease-out-max), background-color 180ms var(--dkf-ease-out-damped)'
      : ''
    popup.style.backgroundColor = ''
  }, [])

  const resetView = useCallback(
    (animated = false) => {
      restoreBackdropOpacity(animated)
      if (mediaRef.current) {
        mediaRef.current.style.opacity = ''
      }
      applyTransformToDom({ scale: 1, x: 0, y: 0 }, animated)
      setZoomPct(100)
    },
    [applyTransformToDom, restoreBackdropOpacity],
  )

  useEffect(() => {
    pointersRef.current.clear()
    gestureRef.current.mode = 'idle'
    if (!open) return undefined
    const dir = navDirRef.current
    navDirRef.current = null
    const reduced =
      typeof document !== 'undefined' && document.documentElement.dataset.reducedMotion === 'true'
    if (dir && mediaRef.current && !reduced) {
      restoreBackdropOpacity(false)
      const offsetX = dir === 'next' ? 24 : -24
      const el = mediaRef.current
      tfRef.current = { scale: 1, x: 0, y: 0 }
      setZoomPct(100)
      el.style.transition = 'none'
      el.style.opacity = '0.35'
      el.style.transform = `translate3d(${offsetX}px, 0, 0) scale(1)`
      const rafId = requestAnimationFrame(() => {
        el.style.transition =
          'transform 180ms var(--dkf-ease-out-damped), opacity 160ms var(--dkf-ease-out-max)'
        el.style.opacity = '1'
        el.style.transform = 'translate3d(0px, 0px, 0) scale(1)'
      })
      return () => cancelAnimationFrame(rafId)
    }
    resetView(false)
    return undefined
  }, [clampedIdx, open, resetView, restoreBackdropOpacity])

  const zoomAtFocalPoint = useCallback(
    (targetScaleRaw: number, focalClientX?: number, focalClientY?: number, animated = true) => {
      const prev = tfRef.current
      const nextScale = Number(clamp(targetScaleRaw, 1, 4).toFixed(3))
      if (nextScale <= 1.01) {
        resetView(animated)
        return
      }

      let nextX = prev.x
      let nextY = prev.y
      const stageRect = stageRef.current?.getBoundingClientRect()
      if (
        stageRect &&
        stageRect.width > 0 &&
        stageRect.height > 0 &&
        typeof focalClientX === 'number' &&
        typeof focalClientY === 'number'
      ) {
        const cx = stageRect.left + stageRect.width / 2
        const cy = stageRect.top + stageRect.height / 2
        const relX = focalClientX - cx
        const relY = focalClientY - cy
        const ratio = nextScale / Math.max(1, prev.scale)
        nextX = relX - (relX - prev.x) * ratio
        nextY = relY - (relY - prev.y) * ratio
      }

      const clamped = clampPan(nextX, nextY, nextScale)
      applyTransformToDom({ scale: nextScale, x: clamped.x, y: clamped.y }, animated)
      setZoomPct(Math.round(nextScale * 100))
    },
    [applyTransformToDom, clampPan, resetView],
  )

  const goPrev = useCallback(() => {
    if (safeCount <= 1) return
    navDirRef.current = 'prev'
    onActiveIndexChange((clampedIdx - 1 + safeCount) % safeCount)
  }, [clampedIdx, onActiveIndexChange, safeCount])

  const goNext = useCallback(() => {
    if (safeCount <= 1) return
    navDirRef.current = 'next'
    onActiveIndexChange((clampedIdx + 1) % safeCount)
  }, [clampedIdx, onActiveIndexChange, safeCount])

  const handleWheel = (e: WheelEvent<HTMLDivElement>) => {
    e.preventDefault()
    const delta = e.deltaY < 0 ? 0.25 : -0.25
    zoomAtFocalPoint(tfRef.current.scale + delta, e.clientX, e.clientY, true)
  }

  const dragCapture = usePointerDragCapture(() => {
    pointersRef.current.clear()
    if (gestureRef.current.mode === 'swipe' || gestureRef.current.mode === 'pull-dismiss') {
      resetView(true)
    }
    gestureRef.current.mode = 'idle'
  })

  const handlePointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 && e.pointerType === 'mouse') return
    if ((e.target as HTMLElement | null)?.closest('button')) return
    dragCapture.acquire(e.currentTarget, e.pointerId)
    pointersRef.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    const now = performance.now()

    if (pointersRef.current.size === 2) {
      const pts = [...pointersRef.current.values()]
      const dist = Math.max(12, Math.hypot(pts[1]!.x - pts[0]!.x, pts[1]!.y - pts[0]!.y))
      const midX = (pts[0]!.x + pts[1]!.x) / 2
      const midY = (pts[0]!.y + pts[1]!.y) / 2
      gestureRef.current = {
        mode: 'pinch',
        startX: midX,
        startY: midY,
        lastX: midX,
        lastY: midY,
        lastTime: now,
        vx: 0,
        vy: 0,
        baseX: tfRef.current.x,
        baseY: tfRef.current.y,
        initialPinchDist: dist,
        initialScale: tfRef.current.scale,
      }
      return
    }

    gestureRef.current = {
      mode: tfRef.current.scale > 1.01 ? 'pan' : 'undecided',
      startX: e.clientX,
      startY: e.clientY,
      lastX: e.clientX,
      lastY: e.clientY,
      lastTime: now,
      vx: 0,
      vy: 0,
      baseX: tfRef.current.x,
      baseY: tfRef.current.y,
      initialPinchDist: 1,
      initialScale: tfRef.current.scale,
    }
  }

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!pointersRef.current.has(e.pointerId)) return
    pointersRef.current.set(e.pointerId, { x: e.clientX, y: e.clientY })

    const g = gestureRef.current
    const now = performance.now()
    const dt = now - g.lastTime
    if (dt >= 1 && dt < 90) {
      const instVx = (e.clientX - g.lastX) / dt
      const instVy = (e.clientY - g.lastY) / dt
      g.vx = g.vx * 0.45 + instVx * 0.55
      g.vy = g.vy * 0.45 + instVy * 0.55
    }
    g.lastX = e.clientX
    g.lastY = e.clientY
    g.lastTime = now

    if (g.mode === 'pinch' && pointersRef.current.size >= 2) {
      const pts = [...pointersRef.current.values()]
      const dist = Math.max(12, Math.hypot(pts[1]!.x - pts[0]!.x, pts[1]!.y - pts[0]!.y))
      const midX = (pts[0]!.x + pts[1]!.x) / 2
      const midY = (pts[0]!.y + pts[1]!.y) / 2
      const nextScale = clamp((dist / g.initialPinchDist) * g.initialScale, 1, 4)
      const clamped = clampPan(g.baseX + (midX - g.startX), g.baseY + (midY - g.startY), nextScale)
      applyTransformToDom({ scale: nextScale, x: clamped.x, y: clamped.y }, false)
      return
    }

    const dx = e.clientX - g.startX
    const dy = e.clientY - g.startY

    if (g.mode === 'undecided') {
      if (Math.hypot(dx, dy) < 6) return
      if (dy > 0 && Math.abs(dy) > Math.abs(dx) * 1.2) {
        g.mode = 'pull-dismiss'
      } else if (safeCount > 1 && Math.abs(dx) >= Math.abs(dy)) {
        g.mode = 'swipe'
      } else {
        return
      }
    }

    if (g.mode === 'pan') {
      const rawX = g.baseX + dx
      const rawY = g.baseY + dy
      const clamped = clampPan(rawX, rawY, tfRef.current.scale)
      applyTransformToDom({ scale: tfRef.current.scale, x: clamped.x, y: clamped.y }, false)
    } else if (g.mode === 'swipe') {
      const dampedX = Math.sign(dx) * Math.min(140, Math.abs(dx) * 0.76)
      applyTransformToDom({ scale: 1, x: dampedX, y: 0 }, false)
    } else if (g.mode === 'pull-dismiss') {
      const pullY = Math.max(0, dy)
      const dampedY = pullY <= 180 ? pullY : 180 + Math.tanh((pullY - 180) / 160) * 70
      const progress = clamp(pullY / 260, 0, 1)
      const nextScale = 1 - progress * 0.1
      applyTransformToDom({ scale: nextScale, x: dx * 0.22, y: dampedY }, false)
      if (popupRef.current) {
        popupRef.current.style.transition = 'none'
        popupRef.current.style.backgroundColor = `rgb(12 13 17 / ${(0.9 * (1 - progress * 0.62)).toFixed(3)})`
      }
    }
  }

  const handlePointerEnd = (e: ReactPointerEvent<HTMLDivElement>) => {
    dragCapture.release(e.currentTarget, e.pointerId)
    if (!pointersRef.current.has(e.pointerId)) return
    pointersRef.current.delete(e.pointerId)
    const g = gestureRef.current
    const isAborted = e.type === 'pointercancel' || e.type === 'lostpointercapture'
    if (g.mode === 'pinch') {
      setZoomPct(Math.round(tfRef.current.scale * 100))
      if (tfRef.current.scale <= 1.02) resetView(true)
    } else if (g.mode === 'swipe') {
      const dx = e.clientX - g.startX
      const flickNext = dx < -68 || (g.vx < -0.42 && dx < -24)
      const flickPrev = dx > 68 || (g.vx > 0.42 && dx > 24)
      if (!isAborted && flickNext) {
        goNext()
      } else if (!isAborted && flickPrev) {
        goPrev()
      } else {
        resetView(true)
      }
    } else if (g.mode === 'pull-dismiss') {
      const pullY = Math.max(0, e.clientY - g.startY)
      const shouldDismiss =
        !isAborted && (pullY > 110 || (g.vy > 0.5 && pullY > 40))
      if (shouldDismiss) {
        if (popupRef.current) {
          // Keep the dimmed backdrop alpha frozen during [data-ending-style]; only release inline transition:none
          popupRef.current.style.transition = ''
        }
        const cur = tfRef.current
        applyTransformToDom(
          {
            scale: Math.max(0.84, cur.scale - 0.04),
            x: cur.x,
            y: cur.y + 36,
          },
          true,
        )
        onOpenChange(false)
      } else {
        resetView(true)
      }
    }
    if (pointersRef.current.size === 0) {
      gestureRef.current.mode = 'idle'
    }
  }

  const handleDoubleClick = (e: ReactMouseEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement | null)?.closest('button')) return
    if (tfRef.current.scale > 1.05) {
      resetView(true)
    } else {
      zoomAtFocalPoint(2.2, e.clientX, e.clientY, true)
    }
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'ArrowLeft') {
      e.preventDefault()
      goPrev()
    } else if (e.key === 'ArrowRight') {
      e.preventDefault()
      goNext()
    } else if (e.key === '+' || e.key === '=') {
      e.preventDefault()
      zoomAtFocalPoint(tfRef.current.scale + 0.25)
    } else if (e.key === '-') {
      e.preventDefault()
      zoomAtFocalPoint(tfRef.current.scale - 0.25)
    } else if (e.key === '0') {
      e.preventDefault()
      resetView(true)
    }
  }

  return (
    <BaseDialog.Root
      open={open}
      onOpenChange={onOpenChange}
      onOpenChangeComplete={nextOpen => {
        if (!nextOpen) {
          resetView(false)
          clearFrozenMedia()
        }
        onOpenChangeComplete?.(nextOpen)
      }}
    >
      <BaseDialog.Portal>
        <BaseDialog.Popup
          ref={popupRef}
          data-testid={testId}
          className="dkf-lightbox-popup"
          onKeyDown={handleKeyDown}
        >
          <div className="dkf-lightbox__topbar">
            <div style={{ display: 'flex', alignItems: 'center', gap: '12px', minWidth: 0 }}>
              <span
                className="dkf-tabular"
                style={{
                  padding: '4px 10px',
                  borderRadius: '99px',
                  backgroundColor: 'rgb(255 255 255 / 0.14)',
                  fontSize: '12.5px',
                  fontWeight: 700,
                }}
              >
                {clampedIdx + 1} / {safeCount}
              </span>
              <div style={{ minWidth: 0 }}>
                <BaseDialog.Title
                  style={{
                    margin: 0,
                    fontSize: '15px',
                    fontWeight: 700,
                    whiteSpace: 'nowrap',
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                  }}
                >
                  {current?.title ?? ''}
                </BaseDialog.Title>
                {current?.subtitle ? (
                  <BaseDialog.Description
                    style={{ margin: 0, fontSize: '12px', color: 'rgb(255 255 255 / 0.72)' }}
                  >
                    {current.subtitle}
                  </BaseDialog.Description>
                ) : null}
              </div>
            </div>

            <div style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', flexShrink: 0 }}>
              {actions}
              <SoftIconButton
                size="sm"
                onTinted
                label={zoomOutLabel ?? messages.zoomOut}
                disabled={zoomPct <= 101}
                data-testid={`${testId}-zoom-out`}
                onClick={() => zoomAtFocalPoint(tfRef.current.scale - 0.5)}
              >
                <ZoomOut size={17} />
              </SoftIconButton>
              <span
                className="dkf-tabular"
                style={{ minWidth: '44px', textAlign: 'center', fontSize: '12.5px', fontWeight: 700 }}
              >
                {zoomPct}%
              </span>
              <SoftIconButton
                size="sm"
                onTinted
                label={zoomInLabel ?? messages.zoomIn}
                disabled={zoomPct >= 399}
                data-testid={`${testId}-zoom-in`}
                onClick={() => zoomAtFocalPoint(tfRef.current.scale + 0.5)}
              >
                <ZoomIn size={17} />
              </SoftIconButton>
              <SoftIconButton
                size="sm"
                onTinted
                label={resetZoomLabel ?? messages.resetZoom}
                data-testid={`${testId}-zoom-reset`}
                onClick={() => resetView(true)}
              >
                <RotateCcw size={16} />
              </SoftIconButton>
              <BaseDialog.Close
                render={
                  <SoftIconButton
                    size="sm"
                    onTinted
                    label={closeLabel ?? messages.close}
                    data-testid={`${testId}-close`}
                  >
                    <X size={18} />
                  </SoftIconButton>
                }
              />
            </div>
          </div>

          <div
            ref={stageRef}
            data-testid={`${testId}-stage`}
            className="dkf-lightbox__stage"
            onWheel={handleWheel}
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={handlePointerEnd}
            onPointerCancel={handlePointerEnd}
            onLostPointerCapture={handlePointerEnd}
            onDoubleClick={handleDoubleClick}
          >
            {safeCount > 1 ? (
              <SoftIconButton
                onTinted
                label={prevLabel ?? messages.prevPage}
                data-testid={`${testId}-prev`}
                onClick={goPrev}
                style={{ position: 'absolute', left: '18px', zIndex: 4, backgroundColor: 'rgb(255 255 255 / 0.14)' }}
              >
                <ChevronLeft size={22} />
              </SoftIconButton>
            ) : null}

            <div
              ref={mediaRef}
              data-testid={`${testId}-media`}
              className="dkf-lightbox__media"
              style={{
                width: 'min(80vw, 860px)',
              }}
            >
              {current?.renderMedia()}
            </div>

            {safeCount > 1 ? (
              <SoftIconButton
                onTinted
                label={nextLabel ?? messages.nextPage}
                data-testid={`${testId}-next`}
                onClick={goNext}
                style={{ position: 'absolute', right: '18px', zIndex: 4, backgroundColor: 'rgb(255 255 255 / 0.14)' }}
              >
                <ChevronRight size={22} />
              </SoftIconButton>
            ) : null}
          </div>

          <div className="dkf-lightbox__footer">
            <span className="dkf-lightbox__hint">
              {messages.lightboxHint}
            </span>

            {safeCount > 1 ? (
              <div className="dkf-lightbox__filmstrip" data-testid={`${testId}-filmstrip`}>
                {displayedItems.map((item, idx) => {
                  const active = idx === clampedIdx
                  return (
                    <button
                      {...rippleProps({ tone: 'tinted', layer: 'overlay' })}
                      key={item.id}
                      type="button"
                      aria-label={item.title}
                      aria-current={active ? 'true' : undefined}
                      data-active={active ? 'true' : undefined}
                      data-testid={`${testId}-thumb-${idx}`}
                      className="dkf-lightbox__thumb"
                      onClick={() => {
                        if (idx !== clampedIdx) {
                          navDirRef.current = idx > clampedIdx ? 'next' : 'prev'
                          onActiveIndexChange(idx)
                        }
                      }}
                    >
                      {item.renderThumbnail ? item.renderThumbnail() : item.renderMedia()}
                    </button>
                  )
                })}
              </div>
            ) : (
              <span />
            )}

            <span aria-hidden="true" />
          </div>
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  )
}
