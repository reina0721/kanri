import { Switch as BaseSwitch } from '@base-ui/react/switch'
import { useCallback, useId, useRef, type MouseEvent, type PointerEvent } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  isElementRtl,
  useDesignSystemMessages,
  useFieldControl,
  usePointerDragCapture,
  type ControlSize,
} from '../control-contract.ts'

export interface SwitchProps {
  readonly id?: string
  readonly checked: boolean
  readonly onCheckedChange: (checked: boolean) => void
  readonly label?: string
  readonly description?: string
  readonly ariaLabel?: string
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly testId?: string
}

const DRAG_ACTIVATION_PX = 3

function getSwitchDragTravelPx(size: ControlSize): number {
  if (size === 'sm') return 12
  if (size === 'lg') return 18
  return 14
}

/**
 * KIRAKIRA-inspired borderless floating-ball switch:
 * - Supports `setPointerCapture` `1:1` horizontal drag-follow with position + flick-velocity magnetic snap,
 *   while preserving single-click toggling and native `Space / Enter` keyboard control.
 * - Supports standalone compact inline toggle when `label` is omitted, and full settings row with O(1)
 *   delegated feathered neutral ripple when `label` is provided.
 */
export function Switch({
  id: propId,
  checked,
  onCheckedChange,
  label,
  description,
  ariaLabel,
  size = 'md',
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  testId,
}: SwitchProps) {
  const messages = useDesignSystemMessages()
  const fallbackId = useId()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const resolvedId = fieldCtrl.id ?? fallbackId
  const dragTravelPx = getSwitchDragTravelPx(size)
  const rootRef = useRef<HTMLSpanElement>(null)
  const suppressClickRef = useRef(false)
  const dragRef = useRef<{
    pointerId: number
    startX: number
    lastX: number
    lastTime: number
    vx: number
    startChecked: boolean
    rtl: boolean
    dragging: boolean
    ratio: number
  } | null>(null)

  const clearDragVisuals = useCallback(() => {
    const root = rootRef.current
    if (!root) return
    delete root.dataset.dragging
    delete root.dataset.dragChecked
    root.style.removeProperty('--dkf-switch-drag-x')
  }, [])

  const abortDrag = useCallback(() => {
    if (!dragRef.current) return
    dragRef.current = null
    clearDragVisuals()
  }, [clearDragVisuals])

  const dragCapture = usePointerDragCapture(abortDrag)

  const handlePointerDown = useCallback(
    (event: PointerEvent<HTMLSpanElement>) => {
      if (isDisabled || event.button !== 0) return
      dragRef.current = {
        pointerId: event.pointerId,
        startX: event.clientX,
        lastX: event.clientX,
        lastTime: performance.now(),
        vx: 0,
        startChecked: checked,
        rtl: isElementRtl(rootRef.current),
        dragging: false,
        ratio: checked ? 1 : 0,
      }
    },
    [checked, isDisabled],
  )

  const handlePointerMove = useCallback(
    (event: PointerEvent<HTMLSpanElement>) => {
      const session = dragRef.current
      const root = rootRef.current
      if (!session || session.pointerId !== event.pointerId || !root) return

      const rawDelta = event.clientX - session.startX
      if (!session.dragging) {
        if (Math.abs(rawDelta) <= DRAG_ACTIVATION_PX) return
        session.dragging = true
        root.dataset.dragging = 'true'
        dragCapture.acquire(event.currentTarget, event.pointerId)
      }

      const now = performance.now()
      const dt = Math.max(1, now - session.lastTime)
      session.vx = (event.clientX - session.lastX) / dt
      session.lastX = event.clientX
      session.lastTime = now

      const basePx = session.startChecked ? dragTravelPx : 0
      const directionalDelta = session.rtl ? -rawDelta : rawDelta
      const clampedPx = Math.max(0, Math.min(dragTravelPx, basePx + directionalDelta))
      session.ratio = clampedPx / dragTravelPx
      const physicalX = session.rtl ? -clampedPx : clampedPx

      root.style.setProperty('--dkf-switch-drag-x', `${physicalX.toFixed(1)}px`)
      root.dataset.dragChecked = session.ratio >= 0.5 ? 'true' : 'false'
    },
    [dragCapture, dragTravelPx],
  )

  const finishDrag = useCallback(
    (event: PointerEvent<HTMLSpanElement>, cancelled: boolean) => {
      const session = dragRef.current
      if (!session || session.pointerId !== event.pointerId) return
      dragRef.current = null

      const wasDragging = session.dragging
      clearDragVisuals()
      dragCapture.release(event.currentTarget, event.pointerId)

      if (!wasDragging) return

      suppressClickRef.current = true
      setTimeout(() => {
        suppressClickRef.current = false
      }, 80)

      if (cancelled) return

      const directionalVelocity = session.rtl ? -session.vx : session.vx
      const projectedRatio = session.ratio + directionalVelocity * 0.25
      const nextChecked = projectedRatio >= 0.5
      if (nextChecked !== checked) {
        onCheckedChange(nextChecked)
      }
    },
    [checked, clearDragVisuals, dragCapture, onCheckedChange],
  )

  const suppressDraggedClick = useCallback((event: MouseEvent<HTMLElement>) => {
    if (!suppressClickRef.current) return
    event.preventDefault()
    event.stopPropagation()
    suppressClickRef.current = false
  }, [])

  const control = (
    <BaseSwitch.Root
      ref={node => {
        rootRef.current = node
        fieldCtrl.bindFocusTarget(node)
      }}
      id={label || fieldCtrl.id ? resolvedId : undefined}
      aria-label={!label ? (ariaLabel ?? messages.toggleSwitchLabel) : undefined}
      aria-invalid={fieldCtrl.invalid || undefined}
      aria-describedby={fieldCtrl.ariaDescribedBy}
      checked={checked}
      onCheckedChange={next => {
        if (suppressClickRef.current) return
        onCheckedChange(next)
      }}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={e => finishDrag(e, false)}
      onPointerCancel={e => finishDrag(e, true)}
      onLostPointerCapture={e => finishDrag(e, true)}
      onClickCapture={suppressDraggedClick}
      disabled={isDisabled}
      required={fieldCtrl.required || undefined}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-testid={testId}
      data-dkf-ripple-passthrough={label ? 'true' : undefined}
      className={[
        'dkf-switch',
        size === 'sm' ? 'dkf-switch--sm' : size === 'lg' ? 'dkf-switch--lg' : null,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <BaseSwitch.Thumb className="dkf-switch__thumb" />
    </BaseSwitch.Root>
  )

  if (!label) {
    return control
  }

  return (
    <label
      {...rippleProps({ disabled: isDisabled, tone: 'neutral' })}
      className="dkf-switch-row"
      htmlFor={resolvedId}
      data-disabled={isDisabled ? 'true' : undefined}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      onClickCapture={suppressDraggedClick}
    >
      <span className="dkf-switch-row__text">
        <span className="dkf-switch-row__title">{label}</span>
        {description ? <span className="dkf-switch-row__desc">{description}</span> : null}
      </span>
      {control}
    </label>
  )
}
