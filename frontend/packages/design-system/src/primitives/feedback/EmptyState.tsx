import { AlertTriangle, Compass, Inbox, Lock, RefreshCw, RotateCcw, Search, ShieldAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'
import { ShadingIcon, type ShadingIconPreset } from '../display/ShadingIcon.tsx'

export type EmptyStateVariant = 'empty' | 'search' | 'auth' | 'restricted' | 'unavailable'

export interface EmptyStateProps {
  readonly variant?: EmptyStateVariant
  readonly icon?: ReactNode
  readonly title: string
  readonly description?: ReactNode
  readonly action?: ReactNode
  /** Optional convenience handler for `variant="search"` rendering a one-click clear-filters capsule CTA. */
  readonly onClearFilters?: () => void
  readonly clearFiltersLabel?: string
  readonly testId?: string
}

function resolveEmptyWatermark(variant: EmptyStateVariant): ShadingIconPreset {
  switch (variant) {
    case 'search':
      return 'compass'
    case 'auth':
    case 'restricted':
      return 'settings'
    case 'unavailable':
      return 'compass'
    default:
      return 'sparkles'
  }
}

/**
 * KIRAKIRA `ContentUnavailable.vue`-inspired borderless EmptyState cleanly distinguishing:
 * - `empty`: initial empty collection guidance
 * - `search`: zero-match filter results (with optional one-click `onClearFilters`)
 * - `auth`: sign-in-required continuation prompt
 * - `restricted`: creator/permission-restricted access explanation
 * - `unavailable`: removed or expired creation notice
 */
export function EmptyState({
  variant = 'empty',
  icon,
  title,
  description,
  action,
  onClearFilters,
  clearFiltersLabel,
  testId = 'empty-state',
}: EmptyStateProps) {
  const messages = useDesignSystemMessages()

  const defaultIcon =
    variant === 'search' ? (
      <Search size={24} />
    ) : variant === 'auth' ? (
      <Lock size={24} />
    ) : variant === 'restricted' ? (
      <ShieldAlert size={24} />
    ) : variant === 'unavailable' ? (
      <Compass size={24} />
    ) : (
      <Inbox size={24} />
    )

  const resolvedAction =
    action ??
    (onClearFilters ? (
      <Button
        size="sm"
        variant="secondary"
        shape="capsule"
        leadingIcon={<RotateCcw size={14} />}
        testId={`${testId}-clear-filters`}
        onClick={onClearFilters}
      >
        {clearFiltersLabel ?? messages.emptyClearFilters}
      </Button>
    ) : null)

  return (
    <div data-testid={testId} data-variant={variant} className="dkf-empty-state">
      <ShadingIcon
        preset={resolveEmptyWatermark(variant)}
        position="bottom-right"
        size={112}
        motion="static"
      />
      <div aria-hidden="true" className="dkf-empty-state__icon">
        {icon ?? defaultIcon}
      </div>
      <div style={{ fontSize: '15.5px', fontWeight: 750, color: 'var(--dkf-text-1)' }}>
        {title}
      </div>
      {description ? (
        <div style={{ maxWidth: '380px', fontSize: '13px', lineHeight: 1.55, color: 'var(--dkf-text-2)' }}>
          {description}
        </div>
      ) : null}
      {resolvedAction ? <div style={{ marginTop: '6px' }}>{resolvedAction}</div> : null}
    </div>
  )
}

export interface ErrorStateProps {
  readonly title: string
  readonly description?: ReactNode
  readonly retryLabel?: string
  readonly onRetry?: () => Promise<unknown> | void
  readonly compact?: boolean
  readonly testId?: string
}

/**
 * Friendly in-place ErrorState card (zero raw stack traces) with width-locked async retry button.
 */
export function ErrorState({
  title,
  description,
  retryLabel,
  onRetry,
  compact = false,
  testId = 'error-state',
}: ErrorStateProps) {
  const messages = useDesignSystemMessages()
  return (
    <div
      role="alert"
      data-testid={testId}
      className={[
        'dkf-empty-state',
        'dkf-empty-state--error',
        compact ? 'dkf-empty-state--compact' : null,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <ShadingIcon preset="flame" position="bottom-right" size={compact ? 84 : 112} motion="static" />
      <div aria-hidden="true" className="dkf-empty-state__icon">
        <AlertTriangle size={compact ? 20 : 24} />
      </div>
      <div style={{ fontSize: compact ? '14.5px' : '15.5px', fontWeight: 750, color: 'var(--dkf-text-1)' }}>
        {title}
      </div>
      {description ? (
        <div style={{ maxWidth: '380px', fontSize: '13px', lineHeight: 1.55, color: 'var(--dkf-text-2)' }}>
          {description}
        </div>
      ) : null}
      {onRetry ? (
        <div style={{ marginTop: '6px' }}>
          <Button
            size={compact ? 'sm' : 'md'}
            variant="secondary"
            severity="danger"
            shape="capsule"
            leadingIcon={<RefreshCw size={15} />}
            data-testid={`${testId}-retry`}
            onAsyncClick={async () => {
              await onRetry()
            }}
          >
            {retryLabel ?? messages.retry}
          </Button>
        </div>
      ) : null}
    </div>
  )
}
