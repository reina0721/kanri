import {
  lazy,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ComponentType,
  type LazyExoticComponent,
} from 'react'

const useIsomorphicLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect

export interface SpinDelayOptions {
  /** Wait duration before showing a visual spinner so fast operations never flash. Default `120ms`. */
  readonly delayMs?: number
  /** Minimum time a visible spinner remains shown once revealed to prevent sub-100ms strobe. Default `260ms`. */
  readonly minDwellMs?: number
}

/**
 * Prevents loading indicator flicker on fast operations while guaranteeing calm dwell on slower ones:
 * - Operations finishing within `delayMs` keep click-locking intact without ever flashing a spinner.
 * - Once the spinner appears, it remains visible for at least `minDwellMs` before settling.
 */
export function useSpinDelay(loading: boolean, options: SpinDelayOptions = {}): boolean {
  const delayMs = options.delayMs ?? 120
  const minDwellMs = options.minDwellMs ?? 260

  const [visible, setVisible] = useState(() => Boolean(loading && delayMs <= 0))
  const shownAtRef = useRef<number | null>(loading && delayMs <= 0 ? Date.now() : null)
  const delayTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const dwellTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const clearTimers = useCallback(() => {
    if (delayTimerRef.current !== null) {
      clearTimeout(delayTimerRef.current)
      delayTimerRef.current = null
    }
    if (dwellTimerRef.current !== null) {
      clearTimeout(dwellTimerRef.current)
      dwellTimerRef.current = null
    }
  }, [])

  useEffect(() => {
    clearTimers()

    if (loading) {
      if (shownAtRef.current !== null) {
        setVisible(true)
        return undefined
      }
      if (delayMs <= 0) {
        shownAtRef.current = Date.now()
        setVisible(true)
        return undefined
      }
      delayTimerRef.current = setTimeout(() => {
        delayTimerRef.current = null
        shownAtRef.current = Date.now()
        setVisible(true)
      }, delayMs)
      return () => clearTimers()
    }

    if (shownAtRef.current === null) {
      setVisible(false)
      return undefined
    }

    const elapsed = Date.now() - shownAtRef.current
    const remaining = Math.max(0, minDwellMs - elapsed)
    if (remaining === 0) {
      shownAtRef.current = null
      setVisible(false)
      return undefined
    }

    dwellTimerRef.current = setTimeout(() => {
      dwellTimerRef.current = null
      shownAtRef.current = null
      setVisible(false)
    }, remaining)

    return () => clearTimers()
  }, [clearTimers, delayMs, loading, minDwellMs])

  useEffect(() => () => clearTimers(), [clearTimers])

  return visible
}

/** Shared monotonic shimmer cycle length (`1680ms`) synchronized across all visible skeletons. */
export const SHIMMER_CYCLE_MS = 1680

/**
 * Computes a negative CSS `animation-delay` anchored to the document's monotonic clock
 * so skeletons mounted at staggered timestamps share one calm viewport shimmer phase.
 */
export function getSynchronizedShimmerDelayMs(waveIndex = 0): number {
  const safeWave = Math.max(0, Math.min(12, Math.trunc(waveIndex))) * 45
  if (typeof performance === 'undefined') {
    return -safeWave
  }
  const phase = Math.floor(performance.now() % SHIMMER_CYCLE_MS)
  return -(phase + safeWave)
}

export type AsyncStagePhase = 'idle' | 'skeleton' | 'handoff' | 'ready' | 'empty' | 'error'

export interface UseAsyncStageStateOptions extends SpinDelayOptions {
  /** Whether an async fetch or transition is currently in flight. */
  readonly loading: boolean
  /** Whether a usable data snapshot is already present on screen (separates cold load vs SWR refresh). */
  readonly hasData: boolean
  /** Marks a settled dataset as empty (renders EmptyState rather than children). */
  readonly isEmpty?: boolean
  /** Marks a failed load (cold load renders ErrorState; SWR refresh keeps existing data alive). */
  readonly hasError?: boolean
  /** Overlap duration (ms) when cross-dissolving Skeleton -> Content on frame 0. Default `220ms`. */
  readonly handoffMs?: number
}

export interface AsyncStageStateSnapshot {
  readonly phase: AsyncStagePhase
  /** True only when `loading && hasData` surpasses spin-delay (calm in-place SWR indicator). */
  readonly refreshing: boolean
  /** True while the outgoing skeleton is cross-dissolving underneath incoming content. */
  readonly handingOff: boolean
}

/**
 * Coordinates the full temporal lifecycle of async data stages:
 * - Fast cold requests (`< delayMs`) skip skeleton display entirely.
 * - Slow cold requests reveal geometry-locked skeletons and dwell `>= minDwellMs`.
 * - Settling from `skeleton -> ready` enters a brief `handoff` overlap (`grid-area: 1 / 1`)
 *   so skeletons optically dissolve while real content glides in on `--dkf-ease-out-max`.
 * - Subsequent refreshes while `hasData === true` NEVER revert to skeleton; they preserve
 *   on-screen content and expose spin-delayed `refreshing` state for subtle SWR feedback.
 */
export function useAsyncStageState({
  loading,
  hasData,
  isEmpty = false,
  hasError = false,
  delayMs = 120,
  minDwellMs = 260,
  handoffMs = 240,
}: UseAsyncStageStateOptions): AsyncStageStateSnapshot {
  const coldLoading = loading && !hasData
  const swrLoading = loading && hasData

  const skeletonVisible = useSpinDelay(coldLoading, { delayMs, minDwellMs })
  const refreshing = useSpinDelay(swrLoading, { delayMs, minDwellMs })

  const [handingOff, setHandingOff] = useState(false)
  const prevSkeletonVisibleRef = useRef(skeletonVisible)
  const handoffTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useIsomorphicLayoutEffect(() => {
    const wasSkeleton = prevSkeletonVisibleRef.current
    prevSkeletonVisibleRef.current = skeletonVisible

    if (handoffTimerRef.current !== null) {
      clearTimeout(handoffTimerRef.current)
      handoffTimerRef.current = null
    }

    if (wasSkeleton && !skeletonVisible && hasData && !isEmpty && !hasError && handoffMs > 0) {
      setHandingOff(true)
      handoffTimerRef.current = setTimeout(() => {
        handoffTimerRef.current = null
        setHandingOff(false)
      }, handoffMs)
      return () => {
        if (handoffTimerRef.current !== null) {
          clearTimeout(handoffTimerRef.current)
          handoffTimerRef.current = null
        }
      }
    }

    if (skeletonVisible || !hasData) {
      setHandingOff(false)
    }
    return undefined
  }, [handoffMs, hasData, hasError, isEmpty, skeletonVisible])

  useEffect(() => {
    return () => {
      if (handoffTimerRef.current !== null) {
        clearTimeout(handoffTimerRef.current)
        handoffTimerRef.current = null
      }
    }
  }, [])

  let phase: AsyncStagePhase
  if (skeletonVisible) {
    phase = 'skeleton'
  } else if (coldLoading) {
    phase = 'idle'
  } else if (hasError && !hasData) {
    phase = 'error'
  } else if (!hasData || isEmpty) {
    phase = 'empty'
  } else if (handingOff) {
    phase = 'handoff'
  } else {
    phase = 'ready'
  }

  return {
    phase,
    refreshing,
    handingOff: phase === 'handoff',
  }
}

export type PreloadStatus = 'idle' | 'warming' | 'ready' | 'error'

export interface LazyPreloadableComponent<T extends ComponentType<any>>
  extends LazyExoticComponent<T> {
  readonly preload: () => Promise<void>
  readonly isLoaded: () => boolean
  readonly getStatus: () => PreloadStatus
}

/**
 * Wraps `React.lazy` with idempotent single-flight `.preload()` and automatic error cache reset
 * so transient network drops never permanently poison lazy modals, editors, or dev panels.
 */
export function createLazyPreloadable<T extends ComponentType<any>>(
  factory: () => Promise<{ readonly default: T }>,
): LazyPreloadableComponent<T> {
  let inflight: Promise<{ readonly default: T }> | null = null
  let status: PreloadStatus = 'idle'

  const load = (): Promise<{ readonly default: T }> => {
    if (!inflight) {
      status = 'warming'
      inflight = factory()
        .then(mod => {
          status = 'ready'
          return mod
        })
        .catch(err => {
          status = 'error'
          inflight = null
          throw err
        })
    }
    return inflight
  }

  const LazyComp = lazy(load) as LazyPreloadableComponent<T>
  Object.defineProperties(LazyComp, {
    preload: {
      value: () => load().then(() => undefined),
      enumerable: true,
    },
    isLoaded: {
      value: () => status === 'ready',
      enumerable: true,
    },
    getStatus: {
      value: () => status,
      enumerable: true,
    },
  })
  return LazyComp
}

export interface UseIntentPreloadOptions {
  /** Skip speculative preheating (e.g. Data Saver mode or already mounted). */
  readonly disabled?: boolean
}

export interface UseIntentPreloadResult {
  readonly status: PreloadStatus
  readonly trigger: () => void
  readonly handlers: {
    readonly onPointerEnter: () => void
    readonly onFocus: () => void
    readonly onTouchStart: () => void
  }
}

/**
 * Pre-warms on-demand chunked UI (Lightbox, EmojiKaomojiPicker, ImageCropper, RichCommentBox,
 * SettingsCenterModal) on pointer hover, keyboard focus, or touch start so clicking launches
 * the opening animation immediately on frame 1 without Suspense stalls.
 */
export function useIntentPreload(
  preload: () => Promise<unknown> | void,
  options: UseIntentPreloadOptions = {},
): UseIntentPreloadResult {
  const disabled = Boolean(options.disabled)
  const [status, setStatus] = useState<PreloadStatus>('idle')
  const preloadRef = useRef(preload)
  const statusRef = useRef<PreloadStatus>('idle')
  preloadRef.current = preload

  const trigger = useCallback(() => {
    if (disabled || statusRef.current === 'warming' || statusRef.current === 'ready') return
    statusRef.current = 'warming'
    setStatus('warming')
    void Promise.resolve()
      .then(() => preloadRef.current())
      .then(() => {
        statusRef.current = 'ready'
        setStatus('ready')
      })
      .catch(() => {
        statusRef.current = 'error'
        setStatus('error')
      })
  }, [disabled])

  return {
    status,
    trigger,
    handlers: {
      onPointerEnter: trigger,
      onFocus: trigger,
      onTouchStart: trigger,
    },
  }
}

export interface UseViewportPreloadOptions {
  /** Lookahead viewport margin before element enters screen. Default `'320px 0px'`. */
  readonly rootMargin?: string
  /** Disable speculative viewport preloading (automatically respects `navigator.connection.saveData`). */
  readonly disabled?: boolean
}

function isHostSaveDataEnabled(): boolean {
  if (typeof navigator === 'undefined') return false
  const nav = navigator as Navigator & { readonly connection?: { readonly saveData?: boolean } }
  return Boolean(nav.connection?.saveData)
}

/**
 * Quietly pre-warms heavy below-the-fold modules once their trigger region approaches the viewport,
 * disconnecting the IntersectionObserver immediately after first warm-up and respecting Save-Data.
 */
export function useViewportPreload<E extends Element = HTMLDivElement>(
  preload: () => Promise<unknown> | void,
  options: UseViewportPreloadOptions = {},
): {
  readonly ref: (node: E | null) => void
  readonly status: PreloadStatus
} {
  const rootMargin = options.rootMargin ?? '320px 0px'
  const disabled = Boolean(options.disabled)
  const [target, setTarget] = useState<E | null>(null)
  const [status, setStatus] = useState<PreloadStatus>('idle')
  const preloadRef = useRef(preload)
  const triggeredRef = useRef(false)
  preloadRef.current = preload

  const ref = useCallback((node: E | null) => {
    setTarget(node)
  }, [])

  useEffect(() => {
    if (disabled || triggeredRef.current || !target || isHostSaveDataEnabled()) return undefined
    if (typeof IntersectionObserver === 'undefined') return undefined

    const observer = new IntersectionObserver(
      entries => {
        if (!entries.some(e => e.isIntersecting) || triggeredRef.current) return
        triggeredRef.current = true
        observer.disconnect()
        setStatus('warming')
        void Promise.resolve()
          .then(() => preloadRef.current())
          .then(() => setStatus('ready'))
          .catch(() => {
            triggeredRef.current = false
            setStatus('error')
          })
      },
      { rootMargin },
    )
    observer.observe(target)
    return () => observer.disconnect()
  }, [disabled, rootMargin, target])

  return { ref, status }
}

export interface UseOptimisticToggleOptions {
  /** Authoritative persisted boolean value. */
  readonly value: boolean
  /** Async commit callback; throw/reject to trigger a calm rollback to `value`. */
  readonly onCommit: (next: boolean, signal: AbortSignal) => Promise<void> | void
  /** Invoked when commit fails (excluding superseded rapid taps); receives a `retry` helper. */
  readonly onRollback?: (error: unknown, attempted: boolean, retry: () => void) => void
}

export interface UseOptimisticToggleResult {
  readonly active: boolean
  readonly pending: boolean
  readonly toggle: () => void
  readonly setActive: (next: boolean) => void
}

/**
 * 0ms optimistic engagement hook (likes, bookmarks, Watch Later, follows):
 * - Flips UI state synchronously on pointer/keyboard activation.
 * - Supersedes stale in-flight mutations on rapid double-taps via `AbortController` + epoch guard.
 * - Rolls back gently to authoritative state on failure and hands the caller a one-tap `retry` callback.
 */
export function useOptimisticToggle({
  value,
  onCommit,
  onRollback,
}: UseOptimisticToggleOptions): UseOptimisticToggleResult {
  const [optimisticValue, setOptimisticValue] = useState<boolean | null>(null)
  const [pending, setPending] = useState(false)

  const epochRef = useRef(0)
  const abortRef = useRef<AbortController | null>(null)
  const latestValueRef = useRef(value)
  const onCommitRef = useRef(onCommit)
  const onRollbackRef = useRef(onRollback)

  latestValueRef.current = value
  onCommitRef.current = onCommit
  onRollbackRef.current = onRollback

  const active = optimisticValue ?? value

  useEffect(() => {
    if (!pending && optimisticValue !== null && optimisticValue === value) {
      setOptimisticValue(null)
    }
  }, [optimisticValue, pending, value])

  useEffect(() => {
    return () => {
      abortRef.current?.abort()
    }
  }, [])

  const setActive = useCallback((next: boolean) => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const epoch = ++epochRef.current

    setOptimisticValue(next)
    setPending(true)

    void Promise.resolve()
      .then(() => onCommitRef.current(next, controller.signal))
      .then(() => {
        if (epochRef.current !== epoch || controller.signal.aborted) return
        setPending(false)
        setOptimisticValue(null)
      })
      .catch(error => {
        if (epochRef.current !== epoch || controller.signal.aborted) return
        setPending(false)
        setOptimisticValue(null)
        onRollbackRef.current?.(error, next, () => {
          setActive(next)
        })
      })
  }, [])

  const toggle = useCallback(() => {
    const current = optimisticValue ?? latestValueRef.current
    setActive(!current)
  }, [optimisticValue, setActive])

  return { active, pending, toggle, setActive }
}
