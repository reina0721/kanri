import { AlertDialog as BaseAlertDialog } from '@base-ui/react/alert-dialog'
import { Dialog as BaseDialog } from '@base-ui/react/dialog'
import { AlertTriangle, Check, Info, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import {
  useRetainedOverlayValue,
  useVisualViewportOffset,
} from '../control-contract.ts'

export { useRetainedOverlayValue }
import { ScrollArea } from '../navigation/ScrollArea.tsx'

export type BlockingModalSeverity = 'info' | 'success' | 'warning' | 'danger'

const activeTopAlertCount = new WeakMap<Document, number>()
const activeWindowFocusListeners = new WeakMap<
  Document,
  { count: number; onBlur: () => void; onFocus: () => void }
>()

/**
 * Tracks active top-layer `BlockingAlertShell` instances on `document.documentElement`
 * so any open background `Dialog` smoothly enters optical deference without requiring
 * shared React context across imperative queues and declarative portals.
 */
function useTopAlertLayerFlag(open: boolean) {
  useEffect(() => {
    if (!open || typeof document === 'undefined') return
    const doc = document
    const next = (activeTopAlertCount.get(doc) ?? 0) + 1
    activeTopAlertCount.set(doc, next)
    doc.documentElement.dataset.hasTopAlert = 'true'
    return () => {
      const remaining = Math.max(0, (activeTopAlertCount.get(doc) ?? 1) - 1)
      if (remaining === 0) {
        activeTopAlertCount.delete(doc)
        delete doc.documentElement.dataset.hasTopAlert
      } else {
        activeTopAlertCount.set(doc, remaining)
      }
    }
  }, [open])
}

/**
 * Ref-counted host window blur/focus flag (`data-window-inactive="true"`) attached only
 * while a `Dialog` is open so unfocused desktop windows relax dialog contrast gently.
 */
export function useWindowInactiveFlag(open: boolean) {
  useEffect(() => {
    if (!open || typeof window === 'undefined' || typeof document === 'undefined') return
    const doc = document
    let entry = activeWindowFocusListeners.get(doc)
    if (!entry) {
      const onBlur = () => {
        doc.documentElement.dataset.windowInactive = 'true'
      }
      const onFocus = () => {
        delete doc.documentElement.dataset.windowInactive
      }
      window.addEventListener('blur', onBlur)
      window.addEventListener('focus', onFocus)
      entry = { count: 0, onBlur, onFocus }
      activeWindowFocusListeners.set(doc, entry)
    }
    entry.count += 1
    return () => {
      const current = activeWindowFocusListeners.get(doc)
      if (!current) return
      current.count -= 1
      if (current.count <= 0) {
        window.removeEventListener('blur', current.onBlur)
        window.removeEventListener('focus', current.onFocus)
        activeWindowFocusListeners.delete(doc)
        delete doc.documentElement.dataset.windowInactive
      }
    }
  }, [open])
}

/**
 * Shared zero-reflow dual-parity pulse state machine powering both center-top pendulum swing
 * (`Dialog`, `AlertDialog`, blocking `AlertModal`) and directional axial rubber-band nudges (`Drawer`).
 * Alternates `'odd' | 'even'` keyframe aliases so rapid blocked attempts re-trigger cleanly.
 */
function useDualParityFeedback(open: boolean, activeWindowMs: number) {
  const [count, setCount] = useState(0)
  const [isActive, setIsActive] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    if (!open) {
      setCount(0)
      setIsActive(false)
      if (timerRef.current) {
        clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [open])

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current)
    }
  }, [])

  const trigger = useCallback(() => {
    setCount(c => c + 1)
    setIsActive(true)
    if (timerRef.current) clearTimeout(timerRef.current)
    timerRef.current = setTimeout(() => {
      setIsActive(false)
      timerRef.current = null
    }, activeWindowMs)
  }, [activeWindowMs])

  const parity = count > 0 ? (count % 2 === 1 ? 'odd' : 'even') : undefined

  return { count, isActive, parity, trigger }
}

/**
 * Shared center-top pendulum swing state machine consumed by `Dialog`, `AlertDialog`, and `AlertModal`.
 */
export function usePendulumSwing(open: boolean) {
  const { count, isActive, parity, trigger } = useDualParityFeedback(open, 520)
  return {
    swingCount: count,
    isSwinging: isActive,
    swingParity: parity,
    triggerSwing: trigger,
  }
}

/**
 * Shared directional axial rubber-band nudge state machine consumed by guarded `Drawer` surfaces.
 */
export function useAxialNudge(open: boolean) {
  const { count, isActive, parity, trigger } = useDualParityFeedback(open, 220)
  return {
    nudgeCount: count,
    isNudging: isActive,
    nudgeParity: parity,
    triggerNudge: trigger,
  }
}

export interface BlockingAlertShellProps {
  readonly open: boolean
  readonly onOpenChange: (open: boolean) => void
  readonly onOpenChangeComplete?: (open: boolean) => void
  readonly variant: 'alert' | 'confirm'
  readonly severity: BlockingModalSeverity
  readonly dismissible?: boolean
  readonly title: string
  readonly description: ReactNode
  readonly initialFocusRef?: RefObject<HTMLButtonElement | null>
  readonly footerStart?: ReactNode
  readonly footerEnd: ReactNode
  readonly testId: string
}

/**
 * Unified visual shell for both `AlertModal` (soft-dismissible notice or mandatory blocking alert)
 * and `AlertDialog` (destructive confirmation):
 * - Risk-tiered dismissal: `dismissible={true}` renders a clear non-grayscale backdrop with soft
 *   outside-click & Escape dismissal (plus an emerald air halo on `success`); `dismissible={false}`
 *   renders a focused grayscale veil with center-top pendulum swing on outside clicks (and on Escape
 *   for single-button mandatory notices, while `confirm` resolves Escape safely to Cancel).
 * - Mandatory internal Flex-aware `ScrollArea` body keeps footer actions reachable on short screens.
 */
export function BlockingAlertShell({
  open,
  onOpenChange,
  onOpenChangeComplete,
  variant,
  severity,
  dismissible = false,
  title,
  description,
  initialFocusRef,
  footerStart,
  footerEnd,
  testId,
}: BlockingAlertShellProps) {
  const { value: frozenShell, clearRetained: clearFrozenShell } = useRetainedOverlayValue(open, {
    dismissible,
    severity,
  })
  const activeDismissible = frozenShell.dismissible
  const activeSeverity = frozenShell.severity

  const { swingCount, isSwinging, swingParity, triggerSwing } = usePendulumSwing(open)
  useVisualViewportOffset(open)
  useTopAlertLayerFlag(open)

  const handleOpenChangeComplete = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen) {
        clearFrozenShell()
      }
      onOpenChangeComplete?.(nextOpen)
    },
    [clearFrozenShell, onOpenChangeComplete],
  )

  const iconNode =
    activeSeverity === 'success' ? (
      <Check size={24} strokeWidth={2.8} />
    ) : activeSeverity === 'warning' ? (
      <AlertTriangle size={23} strokeWidth={2.4} />
    ) : activeSeverity === 'danger' ? (
      variant === 'confirm' ? (
        <Trash2 size={21} strokeWidth={2.3} />
      ) : (
        <X size={24} strokeWidth={2.8} />
      )
    ) : (
      <Info size={24} strokeWidth={2.5} />
    )

  const popupClassName = [
    'dkf-acrylic',
    'dkf-acrylic--modal',
    'dkf-acrylic--radius-lg',
    'dkf-alert-modal',
    variant === 'confirm' ? 'dkf-alert-modal--confirm' : null,
    activeDismissible && activeSeverity === 'success' ? 'dkf-alert-modal--celebrate' : null,
  ]
    .filter(Boolean)
    .join(' ')

  if (activeDismissible) {
    return (
      <BaseDialog.Root
        open={open}
        onOpenChange={nextOpen => onOpenChange(nextOpen)}
        onOpenChangeComplete={handleOpenChangeComplete}
      >
        <BaseDialog.Portal>
          <BaseDialog.Backdrop
            data-testid={`${testId}-backdrop`}
            className="dkf-overlay-backdrop dkf-alert-backdrop--soft"
          />
          <BaseDialog.Popup
            initialFocus={initialFocusRef}
            data-testid={testId}
            data-severity={activeSeverity}
            data-dismissible="true"
            data-swing-count="0"
            className={popupClassName}
          >
            <ScrollArea className="dkf-alert-modal__scroll" viewportTestId={`${testId}-scroll-viewport`}>
              <div className="dkf-alert-modal__body">
                <span
                  aria-hidden="true"
                  className={`dkf-alert-modal__icon dkf-alert-modal__icon--${activeSeverity}`}
                >
                  {iconNode}
                </span>
                <div className="dkf-alert-modal__content">
                  <BaseDialog.Title className="dkf-alert-modal__title">
                    {title}
                  </BaseDialog.Title>
                  <BaseDialog.Description
                    render={<div className="dkf-alert-modal__desc" />}
                  >
                    {description}
                  </BaseDialog.Description>
                </div>
              </div>
            </ScrollArea>

            <div className="dkf-alert-modal__footer">
              <div className="dkf-alert-modal__footer-start">{footerStart}</div>
              <div className="dkf-alert-modal__footer-end">{footerEnd}</div>
            </div>
          </BaseDialog.Popup>
        </BaseDialog.Portal>
      </BaseDialog.Root>
    )
  }

  return (
    <BaseAlertDialog.Root
      open={open}
      onOpenChange={(nextOpen, details) => {
        if (!nextOpen && variant === 'alert' && details.reason === 'escape-key') {
          triggerSwing()
          return
        }
        onOpenChange(nextOpen)
      }}
      onOpenChangeComplete={handleOpenChangeComplete}
    >
      <BaseAlertDialog.Portal>
        <BaseAlertDialog.Backdrop
          data-testid={`${testId}-backdrop`}
          className="dkf-alert-backdrop"
          onPointerDown={e => {
            if (e.button !== 0) return
            triggerSwing()
          }}
        />
        <BaseAlertDialog.Popup
          initialFocus={initialFocusRef}
          data-testid={testId}
          data-severity={activeSeverity}
          data-dismissible="false"
          data-swinging={isSwinging ? 'true' : undefined}
          data-swing-count={String(swingCount)}
          data-swing-parity={swingParity}
          className={popupClassName}
        >
          <ScrollArea className="dkf-alert-modal__scroll" viewportTestId={`${testId}-scroll-viewport`}>
            <div className="dkf-alert-modal__body">
              <span
                aria-hidden="true"
                className={`dkf-alert-modal__icon dkf-alert-modal__icon--${activeSeverity}`}
              >
                {iconNode}
              </span>
              <div className="dkf-alert-modal__content">
                <BaseAlertDialog.Title className="dkf-alert-modal__title">
                  {title}
                </BaseAlertDialog.Title>
                <BaseAlertDialog.Description
                  render={<div className="dkf-alert-modal__desc" />}
                >
                  {description}
                </BaseAlertDialog.Description>
              </div>
            </div>
          </ScrollArea>

          <div className="dkf-alert-modal__footer">
            <div className="dkf-alert-modal__footer-start">{footerStart}</div>
            <div className="dkf-alert-modal__footer-end">{footerEnd}</div>
          </div>
        </BaseAlertDialog.Popup>
      </BaseAlertDialog.Portal>
    </BaseAlertDialog.Root>
  )
}
