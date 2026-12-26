import { Toast as BaseToast } from '@base-ui/react/toast'
import { AlertCircle, AlertTriangle, CheckCircle2, Info, Loader2, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Button } from '../actions/Button.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'

export type ToastTone = 'info' | 'success' | 'warning' | 'danger' | 'loading'
export type ToastLifecyclePhase = 'entering' | 'open' | 'exiting'

export interface ToastAction {
  readonly label: string
  readonly onClick: () => void
}

export interface ToastPushOptions {
  readonly id?: string
  readonly title?: string
  readonly durationMs?: number
  readonly action?: ToastAction
}

export interface ToastDataPayload {
  readonly tone: ToastTone
  readonly durationMs: number
  readonly action?: ToastAction
}

export type DkfToastManager = ReturnType<typeof BaseToast.createToastManager<ToastDataPayload>>

export interface ToastItem {
  readonly id: string
  readonly title?: string
  readonly message: string
  readonly tone: ToastTone
  readonly durationMs: number
  readonly action?: ToastAction
  readonly phase: ToastLifecyclePhase
}

const MANAGER_SYMBOL = Symbol.for('dokidoki.toast.manager')

type TaggedItemsArray = readonly ToastItem[] & {
  [MANAGER_SYMBOL]?: DkfToastManager
}

function attachManagerTag(list: readonly ToastItem[], manager: DkfToastManager): readonly ToastItem[] {
  const copy = [...list] as ToastItem[] & { [MANAGER_SYMBOL]?: DkfToastManager }
  Object.defineProperty(copy, MANAGER_SYMBOL, {
    value: manager,
    enumerable: false,
  })
  return copy
}

function extractManagerTag(list?: readonly ToastItem[]): DkfToastManager | undefined {
  if (!list) return undefined
  return (list as TaggedItemsArray)[MANAGER_SYMBOL]
}

/**
 * Headless-backed Toast queue powered by `@base-ui/react/toast` (`createToastManager`):
 * - Hovering or keyboard-focusing the viewport automatically pauses all countdown timers & progress bars.
 * - Supports variable-height multi-line cards (`--toast-height` / `--toast-offset-y`) with zero overlap,
 *   swipe-to-dismiss, `id` deduplication/upsert, synchronized `items` snapshots across `updateToast` /
 *   `promiseToast` / auto-close, and plain controlled `items` arrays in `ToastStack`.
 */
export function useToastQueue() {
  const [manager] = useState<DkfToastManager>(() => BaseToast.createToastManager<ToastDataPayload>())
  const [items, setItems] = useState<readonly ToastItem[]>(() => attachManagerTag([], manager))

  const removeItemById = useCallback(
    (id: string) => {
      setItems(prev => attachManagerTag(prev.filter(i => i.id !== id), manager))
    },
    [manager],
  )

  const dismissToast = useCallback(
    (id: string) => {
      manager.close(id)
      removeItemById(id)
    },
    [manager, removeItemById],
  )

  const pushToast = useCallback(
    (
      message: string,
      tone: ToastTone = 'info',
      durationOrOptions?: number | ToastPushOptions,
    ) => {
      const opts: ToastPushOptions =
        typeof durationOrOptions === 'number'
          ? { durationMs: durationOrOptions }
          : (durationOrOptions ?? {})
      const durationMs = opts.durationMs ?? (tone === 'loading' ? 0 : 3800)

      let assignedId = opts.id ?? ''
      const id = manager.add({
        id: opts.id,
        title: opts.title,
        description: message,
        type: tone,
        timeout: durationMs,
        priority: tone === 'danger' ? 'high' : 'low',
        onClose: () => {
          if (assignedId) removeItemById(assignedId)
        },
        data: {
          tone,
          durationMs,
          action: opts.action,
        },
      })
      assignedId = id

      setItems(prev => {
        const entry: ToastItem = {
          id,
          title: opts.title,
          message,
          tone,
          durationMs,
          action: opts.action,
          phase: 'open',
        }
        const filtered = prev.filter(x => x.id !== id)
        return attachManagerTag([...filtered.slice(-2), entry], manager)
      })

      return id
    },
    [manager, removeItemById],
  )

  const updateToast = useCallback(
    (id: string, message: string, tone: ToastTone = 'info', options?: Omit<ToastPushOptions, 'id'>) => {
      const durationMs = options?.durationMs ?? 3800
      manager.update(id, {
        title: options?.title,
        description: message,
        type: tone,
        timeout: durationMs,
        priority: tone === 'danger' ? 'high' : 'low',
        data: {
          tone,
          durationMs,
          action: options?.action,
        },
      })
      setItems(prev =>
        attachManagerTag(
          prev.map(item =>
            item.id === id
              ? {
                  ...item,
                  title: options?.title ?? item.title,
                  message,
                  tone,
                  durationMs,
                  action: options?.action ?? item.action,
                }
              : item,
          ),
          manager,
        ),
      )
    },
    [manager],
  )

  const promiseToast = useCallback(
    <V,>(
      promise: Promise<V>,
      messages: {
        readonly loading: string
        readonly success: string | ((val: V) => string)
        readonly error: string | ((err: unknown) => string)
      },
    ): Promise<V> => {
      const id = pushToast(messages.loading, 'loading', { durationMs: 0 })
      return promise.then(
        val => {
          const text = typeof messages.success === 'function' ? messages.success(val) : messages.success
          updateToast(id, text, 'success', { durationMs: 3600 })
          return val
        },
        err => {
          const text = typeof messages.error === 'function' ? messages.error(err) : messages.error
          updateToast(id, text, 'danger', { durationMs: 4600 })
          throw err
        },
      )
    },
    [pushToast, updateToast],
  )

  return { manager, items, pushToast, dismissToast, updateToast, promiseToast }
}

export type ToastPlacement = 'bottom-right' | 'top-center'

export interface ToastStackProps {
  readonly manager?: DkfToastManager
  readonly items?: readonly ToastItem[]
  readonly onDismiss?: (id: string) => void
  readonly closeLabel?: string
  readonly placement?: ToastPlacement
}

export function ToastStack({
  manager,
  items,
  onDismiss,
  closeLabel,
  placement = 'bottom-right',
}: ToastStackProps) {
  const messages = useDesignSystemMessages()
  const externalManager = manager ?? extractManagerTag(items)
  const [fallbackManager] = useState<DkfToastManager>(() =>
    BaseToast.createToastManager<ToastDataPayload>(),
  )
  const syncedPlainIdsRef = useRef<Map<string, ToastItem>>(new Map())

  useEffect(() => {
    if (externalManager) return
    const nextList = items ?? []
    const nextById = new Map(nextList.map(item => [item.id, item]))
    const prevById = syncedPlainIdsRef.current

    for (const prevId of prevById.keys()) {
      if (!nextById.has(prevId)) {
        fallbackManager.close(prevId)
      }
    }

    for (const item of nextList) {
      const prev = prevById.get(item.id)
      if (!prev) {
        fallbackManager.add({
          id: item.id,
          title: item.title,
          description: item.message,
          type: item.tone,
          timeout: item.durationMs,
          priority: item.tone === 'danger' ? 'high' : 'low',
          data: {
            tone: item.tone,
            durationMs: item.durationMs,
            action: item.action,
          },
        })
      } else if (
        prev.message !== item.message ||
        prev.tone !== item.tone ||
        prev.title !== item.title ||
        prev.durationMs !== item.durationMs ||
        prev.action !== item.action
      ) {
        fallbackManager.update(item.id, {
          title: item.title,
          description: item.message,
          type: item.tone,
          timeout: item.durationMs,
          priority: item.tone === 'danger' ? 'high' : 'low',
          data: {
            tone: item.tone,
            durationMs: item.durationMs,
            action: item.action,
          },
        })
      }
    }

    syncedPlainIdsRef.current = nextById
  }, [externalManager, fallbackManager, items])

  const resolvedManager = externalManager ?? (items ? fallbackManager : undefined)
  const resolvedClose = closeLabel ?? messages.close

  if (resolvedManager) {
    return (
      <BaseToast.Provider limit={3} timeout={3800} toastManager={resolvedManager}>
        <ToastViewportInner
          closeLabel={resolvedClose}
          placement={placement}
          onDismiss={onDismiss}
        />
      </BaseToast.Provider>
    )
  }

  return null
}

function ToastViewportInner({
  closeLabel,
  placement,
  onDismiss,
}: {
  readonly closeLabel: string
  readonly placement: ToastPlacement
  readonly onDismiss?: (id: string) => void
}) {
  const { toasts, close } = BaseToast.useToastManager<ToastDataPayload>()
  const prevToastIdsRef = useRef<Set<string>>(new Set())

  // Immediately close overflowed (`limited`) toasts once so the DOM never accumulates stale >3 nodes
  useEffect(() => {
    for (const t of toasts) {
      if (t.limited && t.transitionStatus !== 'ending') {
        close(t.id)
      }
    }
  }, [close, toasts])

  useEffect(() => {
    const nextIds = new Set(toasts.map(t => t.id))
    if (onDismiss) {
      for (const prevId of prevToastIdsRef.current) {
        if (!nextIds.has(prevId)) {
          onDismiss(prevId)
        }
      }
    }
    prevToastIdsRef.current = nextIds
  }, [onDismiss, toasts])

  if (toasts.length === 0) return null

  return (
    <BaseToast.Portal>
      <BaseToast.Viewport
        data-testid="toast-stack-region"
        data-placement={placement}
        className={[
          'dkf-toast-region',
          placement === 'top-center' ? 'dkf-toast-region--top-center' : null,
        ]
          .filter(Boolean)
          .join(' ')}
      >
        {toasts.map(toast => {
          const tone: ToastTone = toast.data?.tone ?? ((toast.type as ToastTone | undefined) ?? 'info')
          const durationMs = toast.data?.durationMs ?? toast.timeout ?? 3800
          const action = toast.data?.action
          const phase: ToastLifecyclePhase =
            toast.transitionStatus === 'ending' || toast.limited
              ? 'exiting'
              : toast.transitionStatus === 'starting'
                ? 'entering'
                : 'open'

          return (
            <BaseToast.Root
              key={toast.id}
              toast={toast}
              swipeDirection={placement === 'top-center' ? ['up', 'right'] : ['down', 'right']}
              data-testid="toast-card"
              data-tone={tone}
              data-phase={phase}
              className="dkf-acrylic dkf-acrylic--radius-md dkf-toast-card"
              style={{
                ['--dkf-toast-duration' as string]: `${durationMs}ms`,
              }}
            >
              <BaseToast.Content className="dkf-toast-card__inner">
                <span
                  key={tone}
                  aria-hidden="true"
                  className="dkf-toast-card__icon dkf-icon-spring-pop"
                >
                  {tone === 'loading' ? (
                    <Loader2 size={15} style={{ animation: 'dkf-spin 0.75s linear infinite' }} />
                  ) : tone === 'success' ? (
                    <CheckCircle2 size={16} strokeWidth={2.4} />
                  ) : tone === 'warning' ? (
                    <AlertTriangle size={16} strokeWidth={2.4} />
                  ) : tone === 'danger' ? (
                    <AlertCircle size={16} strokeWidth={2.4} />
                  ) : (
                    <Info size={16} strokeWidth={2.4} />
                  )}
                </span>

                <div className="dkf-toast-card__body">
                  {toast.title ? (
                    <BaseToast.Title className="dkf-toast-card__title">
                      {toast.title}
                    </BaseToast.Title>
                  ) : null}
                  <BaseToast.Description className="dkf-toast-card__desc">
                    {toast.description}
                  </BaseToast.Description>
                </div>

                {action ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    severity={
                      tone === 'danger'
                        ? 'danger'
                        : tone === 'warning'
                          ? 'warning'
                          : tone === 'success'
                            ? 'success'
                            : 'default'
                    }
                    data-testid="toast-action-btn"
                    onClick={() => {
                      action.onClick()
                      close(toast.id)
                    }}
                  >
                    {action.label}
                  </Button>
                ) : null}

                <BaseToast.Close
                  render={
                    <SoftIconButton
                      size="xs"
                      label={closeLabel}
                      className="dkf-toast-card__close"
                    >
                      <X size={13} />
                    </SoftIconButton>
                  }
                />
              </BaseToast.Content>

              {durationMs > 0 ? (
                <span
                  key={toast.updateKey ?? 0}
                  aria-hidden="true"
                  className="dkf-toast-card__progress"
                />
              ) : null}
            </BaseToast.Root>
          )
        })}
      </BaseToast.Viewport>
    </BaseToast.Portal>
  )
}
