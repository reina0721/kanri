import { useCallback, useRef, useState, type ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'
import {
  BlockingAlertShell,
  useRetainedOverlayValue,
  type BlockingModalSeverity,
} from './ModalShell.tsx'

export type AlertModalSeverity = BlockingModalSeverity

export interface AlertModalOptions {
  readonly severity?: AlertModalSeverity
  /**
   * Controls whether clicking outside or pressing Escape acknowledges the alert.
   * Defaults to `true` for zero-loss `info` / `success` notices, and `false` (blocking
   * pendulum swing + grayscale veil) for `warning` / `danger` alerts. Pass `false` explicitly
   * for mandatory-read `info` notices such as one-time recovery codes.
   */
  readonly dismissible?: boolean
  readonly title?: string
  readonly description: ReactNode
  readonly acknowledgeLabel?: string
  readonly footerStart?: ReactNode
}

export interface AlertModalProps {
  readonly open: boolean
  readonly onAcknowledge: () => void
  readonly onOpenChangeComplete?: (open: boolean) => void
  readonly severity?: AlertModalSeverity
  readonly dismissible?: boolean
  readonly title?: string
  readonly description: ReactNode
  readonly acknowledgeLabel?: string
  readonly footerStart?: ReactNode
  readonly testId?: string
}

interface QueuedAlertEntry extends AlertModalOptions {
  readonly id: number
  readonly resolve: () => void
}

interface AlertQueueState {
  readonly queue: readonly QueuedAlertEntry[]
  readonly active: QueuedAlertEntry | null
  readonly open: boolean
}

/**
 * Risk-tiered attention dialog (`提示您` / `了然`), powered by the shared `BlockingAlertShell`:
 * - `info` / `success` default to soft-dismiss (`dismissible = true`) with a clear non-grayscale
 *   backdrop and emerald glow on `success`.
 * - `warning` / `danger` (or explicit `dismissible={false}`) enforce blocking focus with a grayscale
 *   veil and center-top pendulum wobble on outside click or Escape.
 * - Retains the last open payload intact throughout `[data-ending-style]` and releases it inside
 *   `onOpenChangeComplete(false)` so exiting modals never flash back to fallback defaults.
 */
export function AlertModal({
  open,
  onAcknowledge,
  onOpenChangeComplete,
  severity = 'info',
  dismissible,
  title,
  description,
  acknowledgeLabel,
  footerStart,
  testId = 'alert-modal',
}: AlertModalProps) {
  const messages = useDesignSystemMessages()
  const ackRef = useRef<HTMLButtonElement>(null)
  const resolvedDismissible = dismissible ?? (severity === 'info' || severity === 'success')
  const resolvedTitle = title ?? messages.alertTitle

  const { value: display, clearRetained } = useRetainedOverlayValue(open, {
    severity,
    dismissible: resolvedDismissible,
    title: resolvedTitle,
    description,
    acknowledgeLabel,
    footerStart,
  })

  const buttonSeverity =
    display.severity === 'danger'
      ? 'danger'
      : display.severity === 'warning'
        ? 'warning'
        : display.severity === 'success'
          ? 'success'
          : 'default'

  const handleOpenChangeComplete = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen) {
        clearRetained()
      }
      onOpenChangeComplete?.(nextOpen)
    },
    [clearRetained, onOpenChangeComplete],
  )

  return (
    <BlockingAlertShell
      open={open}
      onOpenChange={nextOpen => {
        if (!nextOpen) onAcknowledge()
      }}
      onOpenChangeComplete={handleOpenChangeComplete}
      variant="alert"
      severity={display.severity}
      dismissible={display.dismissible}
      title={display.title}
      description={display.description}
      initialFocusRef={ackRef}
      footerStart={display.footerStart}
      testId={testId}
      footerEnd={
        <Button
          ref={ackRef}
          variant="primary"
          severity={buttonSeverity}
          data-testid={`${testId}-ack`}
          onClick={onAcknowledge}
        >
          {display.acknowledgeLabel ?? messages.confirm}
        </Button>
      }
    />
  )
}

/**
 * Imperative FIFO alert queue (`showAlert(...) -> Promise<void>`) with exit payload retention:
 * - `acknowledgeCurrent()` resolves the Promise immediately and sets `isOpen = false` while
 *   keeping `currentAlert` frozen for the closing transition.
 * - `onExitComplete()` (wired to `AlertModal`'s `onOpenChangeComplete`) promotes the next queued
 *   alert or releases `currentAlert` after unmount.
 */
export function useAlertQueue() {
  const nextIdRef = useRef(1)
  const [state, setState] = useState<AlertQueueState>({
    queue: [],
    active: null,
    open: false,
  })

  const showAlert = useCallback(
    (input: string | AlertModalOptions): Promise<void> => {
      const normalized: AlertModalOptions =
        typeof input === 'string' ? { description: input } : input
      return new Promise<void>(resolve => {
        const id = nextIdRef.current++
        const entry: QueuedAlertEntry = { ...normalized, id, resolve }
        setState(prev => {
          if (!prev.open) {
            return { queue: prev.queue, active: entry, open: true }
          }
          return { ...prev, queue: [...prev.queue, entry] }
        })
      })
    },
    [],
  )

  const acknowledgeCurrent = useCallback(() => {
    setState(prev => {
      if (!prev.open || !prev.active) return prev
      prev.active.resolve()
      return { ...prev, open: false }
    })
  }, [])

  const onExitComplete = useCallback(() => {
    setState(prev => {
      if (prev.open) return prev
      if (prev.queue.length > 0) {
        const [next, ...rest] = prev.queue
        return { queue: rest, active: next!, open: true }
      }
      if (prev.active === null) return prev
      return { queue: [], active: null, open: false }
    })
  }, [])

  return {
    isOpen: state.open,
    currentAlert: state.active,
    showAlert,
    acknowledgeCurrent,
    onExitComplete,
  }
}
