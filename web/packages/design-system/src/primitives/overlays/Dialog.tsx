import { Dialog as BaseDialog } from '@base-ui/react/dialog'
import { X } from 'lucide-react'
import { useCallback, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  useDesignSystemRuntime,
  useVisualViewportOffset,
} from '../control-contract.ts'
import { ScrollArea } from '../navigation/ScrollArea.tsx'
import { AlertDialog } from './AlertDialog.tsx'
import { usePendulumSwing, useWindowInactiveFlag } from './ModalShell.tsx'

export type DialogSize = 'sm' | 'md' | 'lg' | 'xl'

export interface DialogProps {
  readonly open: boolean
  readonly onOpenChange: (open: boolean) => void
  readonly onOpenChangeComplete?: (open: boolean) => void
  readonly title: string
  readonly description?: string
  readonly closeLabel?: string
  readonly size?: DialogSize
  readonly compact?: boolean
  readonly dismissible?: boolean
  /**
   * Guards unsaved form edits inside the dialog: blocks accidental backdrop click or Escape
   * dismissal, triggering `onBeforeDismiss` (if provided) or the signature pendulum swing.
   */
  readonly unsavedChanges?: boolean
  readonly onBeforeDismiss?: () => boolean | Promise<boolean>
  readonly noBodyPadding?: boolean
  /**
   * Defaults to `true` (wraps body inside flex-aware `ScrollArea`). Set to `false` when a
   * split-pane workspace (e.g. `SettingsCenterModal`) manages its own pinned nav & right-pane `ScrollArea`.
   */
  readonly scrollBody?: boolean
  /**
   * Enables `1:1` desktop title-bar pointer-capture dragging (`>= 760px` viewports).
   * Offset writes directly to standalone CSS `translate` custom properties so `[data-ending-style]`
   * and deference `transform` transitions never snap the dialog back to screen center mid-exit.
   */
  readonly draggable?: boolean
  readonly footer?: ReactNode
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Borderless Tier 2 specular acrylic Modal Dialog with non-swallowing exit backdrop,
 * KIRAKIRA 90° rotating coral-red close button, optional non-dismissible / dirty-form guard swing,
 * mobile soft-keyboard viewport lift, fixed header/footer chrome, and internal `ScrollArea` body.
 */
export function Dialog({
  open,
  onOpenChange,
  onOpenChangeComplete,
  title,
  description,
  closeLabel,
  size,
  compact = false,
  dismissible = true,
  unsavedChanges = false,
  onBeforeDismiss,
  noBodyPadding = false,
  scrollBody = true,
  draggable = true,
  footer,
  testId,
  children,
}: DialogProps) {
  const messages = useDesignSystemMessages()
  const runtime = useDesignSystemRuntime()
  const resolvedSize: DialogSize = size ?? (compact ? 'sm' : 'md')
  const { swingCount, isSwinging, swingParity, triggerSwing } = usePendulumSwing(open)
  const [discardPromptOpen, setDiscardPromptOpen] = useState(false)
  const popupRef = useRef<HTMLDivElement>(null)
  const dragOffsetRef = useRef({ x: 0, y: 0 })
  const dragSessionRef = useRef<{
    pointerId: number
    startX: number
    startY: number
    baseX: number
    baseY: number
    minX: number
    maxX: number
    minY: number
    maxY: number
  } | null>(null)
  useVisualViewportOffset(open)
  useWindowInactiveFlag(open)

  const handleOpenChangeComplete = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen) {
        dragSessionRef.current = null
        dragOffsetRef.current = { x: 0, y: 0 }
        if (popupRef.current) {
          delete popupRef.current.dataset.dragging
          popupRef.current.style.removeProperty('--dkf-dialog-drag-x')
          popupRef.current.style.removeProperty('--dkf-dialog-drag-y')
        }
      }
      onOpenChangeComplete?.(nextOpen)
    },
    [onOpenChangeComplete],
  )

  const handleHeaderPointerDown = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      if (!draggable || event.button !== 0 || typeof window === 'undefined') return
      if (window.innerWidth < 760) return
      const target = event.target as HTMLElement | null
      const closestRole = target?.closest('[role]')?.getAttribute('role')
      if (
        target?.closest('button, a, input, textarea, select, [data-no-dialog-drag="true"]') ||
        closestRole === 'button' ||
        closestRole === 'link'
      ) {
        return
      }
      const popup = popupRef.current
      if (!popup) return

      const rect = popup.getBoundingClientRect()
      const baseX = dragOffsetRef.current.x
      const baseY = dragOffsetRef.current.y
      const baseLeft = rect.left - baseX
      const baseRight = rect.right - baseX
      const baseTop = rect.top - baseY
      const marginX = 24
      const marginTop = 16
      const minVisibleHeader = 64

      let minX = -(baseLeft - marginX)
      let maxX = window.innerWidth - marginX - baseRight
      if (minX > maxX) {
        minX = 0
        maxX = 0
      }

      const minY = -(baseTop - marginTop)
      const maxY = Math.max(0, window.innerHeight - minVisibleHeader - baseTop)

      dragSessionRef.current = {
        pointerId: event.pointerId,
        startX: event.clientX,
        startY: event.clientY,
        baseX,
        baseY,
        minX,
        maxX,
        minY,
        maxY,
      }
      popup.dataset.dragging = 'true'
      try {
        event.currentTarget.setPointerCapture?.(event.pointerId)
      } catch {
        // Ignore synthetic test pointers that do not register an active pointer id
      }
    },
    [draggable],
  )

  const handleHeaderPointerMove = useCallback((event: PointerEvent<HTMLDivElement>) => {
    const session = dragSessionRef.current
    const popup = popupRef.current
    if (!session || session.pointerId !== event.pointerId || !popup) return
    const nextX = Math.max(
      session.minX,
      Math.min(session.maxX, session.baseX + (event.clientX - session.startX)),
    )
    const nextY = Math.max(
      session.minY,
      Math.min(session.maxY, session.baseY + (event.clientY - session.startY)),
    )
    dragOffsetRef.current = { x: nextX, y: nextY }
    popup.style.setProperty('--dkf-dialog-drag-x', `${Math.round(nextX)}px`)
    popup.style.setProperty('--dkf-dialog-drag-y', `${Math.round(nextY)}px`)
  }, [])

  const finishHeaderDrag = useCallback((event: PointerEvent<HTMLDivElement>) => {
    const session = dragSessionRef.current
    if (!session || session.pointerId !== event.pointerId) return
    dragSessionRef.current = null
    if (popupRef.current) {
      delete popupRef.current.dataset.dragging
    }
    try {
      if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
        event.currentTarget.releasePointerCapture?.(event.pointerId)
      }
    } catch {
      // Safe cleanup for synthetic pointer tests
    }
  }, [])

  const blockOutside = !dismissible || unsavedChanges

  const attemptDismiss = (reason?: string) => {
    if (!dismissible && (reason === 'outside-press' || reason === 'escape-key')) {
      triggerSwing()
      return
    }
    if (unsavedChanges) {
      if (onBeforeDismiss) {
        void Promise.resolve(onBeforeDismiss()).then(allowed => {
          if (allowed) {
            onOpenChange(false)
          } else {
            triggerSwing()
          }
        })
        return
      }
      if (reason === 'close-press') {
        if (runtime.confirmDiscardChanges) {
          void runtime
            .confirmDiscardChanges({
              title: messages.discardChangesTitle,
              description: messages.discardChangesDesc,
              confirmLabel: messages.discardChangesConfirm,
              cancelLabel: messages.keepEditing,
            })
            .then(confirmed => {
              if (confirmed) onOpenChange(false)
            })
        } else {
          setDiscardPromptOpen(true)
        }
        return
      }
      triggerSwing()
      return
    }
    onOpenChange(false)
  }

  const sizeClass =
    resolvedSize === 'sm'
      ? 'dkf-dialog-popup--sm'
      : resolvedSize === 'lg'
        ? 'dkf-dialog-popup--lg'
        : resolvedSize === 'xl'
          ? 'dkf-dialog-popup--xl'
          : null

  return (
    <>
      <BaseDialog.Root
        open={open}
        disablePointerDismissal={blockOutside}
        onOpenChange={(nextOpen, details) => {
          if (!nextOpen) {
            attemptDismiss(details.reason)
            return
          }
          onOpenChange(true)
        }}
        onOpenChangeComplete={handleOpenChangeComplete}
      >
      <BaseDialog.Portal>
        <BaseDialog.Backdrop
          data-testid={testId ? `${testId}-backdrop` : undefined}
          className={dismissible ? 'dkf-overlay-backdrop' : 'dkf-alert-backdrop'}
          onPointerDown={e => {
            if (blockOutside && e.button === 0) {
              attemptDismiss('outside-press')
            }
          }}
        />
        <BaseDialog.Popup
          ref={popupRef}
          data-testid={testId}
          data-draggable={draggable ? 'true' : undefined}
          data-unsaved={unsavedChanges ? 'true' : undefined}
          data-swinging={isSwinging ? 'true' : undefined}
          data-swing-count={blockOutside ? String(swingCount) : undefined}
          data-swing-parity={swingParity}
          className={[
            'dkf-acrylic',
            'dkf-acrylic--modal',
            'dkf-acrylic--radius-lg',
            'dkf-dialog-popup',
            blockOutside ? 'dkf-dialog-popup--swingable' : null,
            compact ? 'dkf-dialog-popup--compact' : null,
            sizeClass,
          ]
            .filter(Boolean)
            .join(' ')}
        >
          <div
            className="dkf-dialog-popup__header"
            data-testid={testId ? `${testId}-header` : undefined}
            onPointerDown={handleHeaderPointerDown}
            onPointerMove={handleHeaderPointerMove}
            onPointerUp={finishHeaderDrag}
            onPointerCancel={finishHeaderDrag}
            onLostPointerCapture={finishHeaderDrag}
          >
            <div style={{ minWidth: 0 }}>
              <BaseDialog.Title style={{ margin: 0, fontSize: '18px', fontWeight: 750, letterSpacing: '-0.01em' }}>
                {title}
              </BaseDialog.Title>
              {description ? (
                <BaseDialog.Description style={{ margin: '4px 0 0', fontSize: '13px', color: 'var(--dkf-text-2)' }}>
                  {description}
                </BaseDialog.Description>
              ) : null}
            </div>
            <BaseDialog.Close
              render={
                <SoftIconButton
                  size="sm"
                  label={closeLabel ?? messages.close}
                  testId={testId ? `${testId}-close` : undefined}
                  className="dkf-dialog-close-btn"
                >
                  <X size={18} />
                </SoftIconButton>
              }
            />
          </div>

          {scrollBody ? (
            <ScrollArea
              bleed={noBodyPadding ? 'none' : 'md'}
              className="dkf-dialog-popup__body"
              viewportTestId={testId ? `${testId}-scroll-viewport` : undefined}
            >
              <div>{children}</div>
            </ScrollArea>
          ) : (
            <div className="dkf-dialog-popup__body--static">{children}</div>
          )}

          {footer ? <div className="dkf-dialog-popup__footer">{footer}</div> : null}
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
    {!runtime.confirmDiscardChanges ? (
      <AlertDialog
        open={discardPromptOpen}
        onOpenChange={setDiscardPromptOpen}
        severity="warning"
        title={messages.discardChangesTitle}
        description={messages.discardChangesDesc}
        cancelLabel={messages.keepEditing}
        confirmLabel={messages.discardChangesConfirm}
        testId={testId ? `${testId}-discard-confirm` : 'dialog-discard-confirm'}
        onConfirm={() => {
          setDiscardPromptOpen(false)
          onOpenChange(false)
        }}
      />
    ) : null}
    </>
  )
}
