import { useCallback, useRef, useState, type ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'
import { BlockingAlertShell, useRetainedOverlayValue } from './ModalShell.tsx'

export type AlertDialogSeverity = 'info' | 'warning' | 'danger'

export interface AlertDialogProps {
  readonly open: boolean
  readonly onOpenChange: (open: boolean) => void
  readonly onOpenChangeComplete?: (open: boolean) => void
  readonly severity?: AlertDialogSeverity
  readonly title: string
  readonly description: ReactNode
  readonly cancelLabel?: string
  readonly confirmLabel?: string
  readonly onConfirm: () => Promise<unknown> | void
  readonly testId?: string
}

export interface ConfirmDialogOptions {
  readonly severity?: AlertDialogSeverity
  readonly title: string
  readonly description: ReactNode
  readonly cancelLabel?: string
  readonly confirmLabel?: string
}

interface QueuedConfirmEntry extends ConfirmDialogOptions {
  readonly id: number
  readonly resolve: (accepted: boolean) => void
}

interface ConfirmQueueState {
  readonly queue: readonly QueuedConfirmEntry[]
  readonly active: QueuedConfirmEntry | null
  readonly open: boolean
}

/**
 * KIRAKIRA-inspired high-safety AlertDialog built on the shared `BlockingAlertShell`:
 * - Unified two-tone visual surface, circular semantic badge, `center top` pendulum swing,
 *   and internal `ScrollArea` body so Cancel/Confirm buttons never clip off-screen on short viewports.
 * - Always places initial focus on the safe `Cancel` button (`initialFocusRef={cancelRef}`).
 * - Pairs semantic icon badge with width-locked async confirm button (`onAsyncClick`).
 * - Retains its open payload intact through `[data-ending-style]` and releases it on `onOpenChangeComplete(false)`.
 */
export function AlertDialog({
  open,
  onOpenChange,
  onOpenChangeComplete,
  severity = 'danger',
  title,
  description,
  cancelLabel,
  confirmLabel,
  onConfirm,
  testId = 'alert-dialog',
}: AlertDialogProps) {
  const messages = useDesignSystemMessages()
  const cancelRef = useRef<HTMLButtonElement>(null)
  const resolvedCancelLabel = cancelLabel ?? messages.cancel
  const resolvedConfirmLabel = confirmLabel ?? messages.confirm
  const { value: display, clearRetained } = useRetainedOverlayValue(open, {
    severity,
    title,
    description,
    cancelLabel: resolvedCancelLabel,
    confirmLabel: resolvedConfirmLabel,
  })

  const buttonSeverity =
    display.severity === 'danger' ? 'danger' : display.severity === 'warning' ? 'warning' : 'default'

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
      onOpenChange={onOpenChange}
      onOpenChangeComplete={handleOpenChangeComplete}
      variant="confirm"
      severity={display.severity}
      title={display.title}
      description={display.description}
      initialFocusRef={cancelRef}
      testId={testId}
      footerEnd={
        <>
          <Button
            ref={cancelRef}
            variant="tertiary"
            data-testid={`${testId}-cancel`}
            onClick={() => onOpenChange(false)}
          >
            {display.cancelLabel}
          </Button>
          <Button
            variant="primary"
            severity={buttonSeverity}
            data-testid={`${testId}-confirm`}
            onAsyncClick={async () => {
              await onConfirm()
              onOpenChange(false)
            }}
          >
            {display.confirmLabel}
          </Button>
        </>
      }
    />
  )
}

/**
 * Imperative FIFO confirmation queue (`confirm(...) -> Promise<boolean>`) with exit payload retention.
 */
export function useConfirmQueue() {
  const nextIdRef = useRef(1)
  const [state, setState] = useState<ConfirmQueueState>({
    queue: [],
    active: null,
    open: false,
  })

  const confirm = useCallback((options: ConfirmDialogOptions): Promise<boolean> => {
    return new Promise<boolean>(resolve => {
      const id = nextIdRef.current++
      const entry: QueuedConfirmEntry = { ...options, id, resolve }
      setState(prev => {
        if (!prev.open) {
          return { queue: prev.queue, active: entry, open: true }
        }
        return { ...prev, queue: [...prev.queue, entry] }
      })
    })
  }, [])

  const settleCurrent = useCallback((accepted: boolean, expectedId?: number) => {
    setState(prev => {
      if (!prev.open || !prev.active) return prev
      if (expectedId !== undefined && prev.active.id !== expectedId) return prev
      prev.active.resolve(accepted)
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
    currentConfirm: state.active,
    confirm,
    settleCurrent,
    onExitComplete,
  }
}
