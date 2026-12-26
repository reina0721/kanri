import { AlertTriangle, RefreshCw, Sparkles } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'
import { ProgressRing } from './Progress.tsx'
import { SkeletonThumbCard } from './Skeleton.tsx'

export type InfiniteFeedStatus = 'idle' | 'loading' | 'error' | 'end'

export interface UseInfiniteScrollSentinelOptions {
  readonly enabled: boolean
  readonly onLoadMore: () => Promise<unknown> | void
  /** Lookahead distance below viewport before requesting next page. Default `'360px 0px'`. */
  readonly rootMargin?: string
}

/**
 * Non-reentrant IntersectionObserver pagination lookahead sentinel:
 * - Fires `onLoadMore` cleanly as the reader approaches the bottom of a discovery feed.
 * - Automatically suspends when `enabled` flips to `false` (during `loading`, `error`, or `end`)
 *   so failed pages never spin in a runaway auto-retry loop.
 */
export function useInfiniteScrollSentinel<E extends Element = HTMLDivElement>({
  enabled,
  onLoadMore,
  rootMargin = '360px 0px',
}: UseInfiniteScrollSentinelOptions): (node: E | null) => void {
  const [node, setNode] = useState<E | null>(null)
  const onLoadMoreRef = useRef(onLoadMore)
  const busyRef = useRef(false)
  onLoadMoreRef.current = onLoadMore

  const ref = useCallback((el: E | null) => {
    setNode(el)
  }, [])

  useEffect(() => {
    if (!enabled || !node || typeof IntersectionObserver === 'undefined') return undefined

    const observer = new IntersectionObserver(
      entries => {
        if (!entries.some(e => e.isIntersecting) || busyRef.current) return
        busyRef.current = true
        void Promise.resolve(onLoadMoreRef.current()).finally(() => {
          busyRef.current = false
        })
      },
      { rootMargin },
    )
    observer.observe(node)
    return () => {
      observer.disconnect()
      busyRef.current = false
    }
  }, [enabled, node, rootMargin])

  return ref
}

export interface InfiniteFeedFooterProps {
  readonly status: InfiniteFeedStatus
  readonly onLoadMore?: () => Promise<unknown> | void
  readonly onRetry?: () => Promise<unknown> | void
  /** Enable IntersectionObserver automatic lookahead while `status === 'idle'`. Default `true`. */
  readonly autoLoad?: boolean
  /** Lookahead viewport margin. Default `'360px 0px'`. */
  readonly rootMargin?: string
  /** Optional custom loading continuation skeleton row (defaults to 3 compact phase-locked cards). */
  readonly loadingSkeleton?: ReactNode
  readonly loadMoreLabel?: string
  readonly loadingLabel?: string
  readonly errorMessage?: string
  readonly retryLabel?: string
  readonly endMessage?: string
  readonly testId?: string
}

/**
 * Borderless infinite-feed continuation footer:
 * - `idle`: lookahead sentinel + accessible manual "Load more" capsule button.
 * - `loading`: phase-locked bottom continuation skeletons + calm progress indicator.
 * - `error`: non-destructive in-place retry strip keeping all previously loaded cards intact above.
 * - `end`: warm, restrained community starlight coda marking the end of the feed.
 */
export function InfiniteFeedFooter({
  status,
  onLoadMore,
  onRetry,
  autoLoad = true,
  rootMargin = '360px 0px',
  loadingSkeleton,
  loadMoreLabel,
  loadingLabel,
  errorMessage,
  retryLabel,
  endMessage,
  testId = 'infinite-feed-footer',
}: InfiniteFeedFooterProps) {
  const messages = useDesignSystemMessages()

  const sentinelRef = useInfiniteScrollSentinel<HTMLDivElement>({
    enabled: Boolean(autoLoad && status === 'idle' && onLoadMore),
    onLoadMore: () => onLoadMore?.(),
    rootMargin,
  })

  return (
    <div
      ref={sentinelRef}
      data-testid={testId}
      data-feed-status={status}
      className="dkf-feed-footer"
    >
      {status === 'idle' && onLoadMore ? (
        <div className="dkf-feed-footer__idle">
          <Button
            size="sm"
            variant="secondary"
            shape="capsule"
            testId={`${testId}-load-more`}
            onAsyncClick={async () => {
              await onLoadMore()
            }}
          >
            {loadMoreLabel ?? messages.feedLoadMore}
          </Button>
        </div>
      ) : null}

      {status === 'loading' ? (
        <div
          className="dkf-feed-footer__loading"
          role="status"
          aria-live="polite"
          data-testid={`${testId}-loading`}
        >
          {loadingSkeleton ?? (
            <div className="dkf-feed-footer__skel-row">
              <SkeletonThumbCard layout="grid" waveIndex={0} />
              <SkeletonThumbCard layout="grid" waveIndex={1} />
              <SkeletonThumbCard layout="grid" waveIndex={2} />
            </div>
          )}
          <div className="dkf-feed-footer__status-pill">
            <ProgressRing value={null} size={16} thickness={2.2} ariaLabel={loadingLabel ?? messages.feedLoadingMore} />
            <span>{loadingLabel ?? messages.feedLoadingMore}</span>
          </div>
        </div>
      ) : null}

      {status === 'error' ? (
        <div
          role="status"
          aria-live="polite"
          data-testid={`${testId}-error`}
          className="dkf-feed-footer__error"
        >
          <div className="dkf-feed-footer__error-text">
            <AlertTriangle size={16} aria-hidden="true" className="dkf-feed-footer__error-icon" />
            <span>{errorMessage ?? messages.feedLoadMoreError}</span>
          </div>
          {onRetry ? (
            <Button
              size="sm"
              variant="secondary"
              severity="danger"
              shape="capsule"
              leadingIcon={<RefreshCw size={14} />}
              testId={`${testId}-retry`}
              onAsyncClick={async () => {
                await onRetry()
              }}
            >
              {retryLabel ?? messages.retry}
            </Button>
          ) : null}
        </div>
      ) : null}

      {status === 'end' ? (
        <div className="dkf-feed-footer__end" data-testid={`${testId}-end`}>
          <span className="dkf-feed-footer__end-line" aria-hidden="true" />
          <span className="dkf-feed-footer__end-text">
            <Sparkles size={13} aria-hidden="true" className="dkf-feed-footer__end-star" />
            <span>{endMessage ?? messages.feedReachedEnd}</span>
          </span>
          <span className="dkf-feed-footer__end-line" aria-hidden="true" />
        </div>
      ) : null}
    </div>
  )
}
