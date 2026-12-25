import type { ComponentPropsWithRef, ReactNode, Ref } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { resolveTestId, type ControlSize } from '../control-contract.ts'

export type SoftIconButtonSize = 'xs' | ControlSize

export interface SoftIconButtonProps extends Omit<ComponentPropsWithRef<'button'>, 'ref'> {
  readonly ref?: Ref<HTMLButtonElement>
  readonly label: string
  readonly size?: SoftIconButtonSize
  readonly severity?: 'default' | 'danger'
  readonly active?: boolean
  readonly onTinted?: boolean
  readonly dockIndicator?: 'left' | 'bottom'
  readonly badgeDot?: boolean
  readonly badgeCount?: number
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * KIRAKIRA-inspired circular soft icon button (`xs 26px + expanded hit slop / sm 32px / md 38px / lg 44px`)
 * powered by O(1) document-delegated centered water ripples, nested card click isolation,
 * unread badge/dot slot, and optional Dock 3px capsule indicator.
 */
export function SoftIconButton({
  ref: externalRef,
  label,
  size = 'md',
  severity = 'default',
  active = false,
  onTinted = false,
  dockIndicator,
  badgeDot = false,
  badgeCount,
  testId,
  disabled,
  type = 'button',
  className,
  children,
  ...rest
}: SoftIconButtonProps) {
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)
  const showCount = typeof badgeCount === 'number' && badgeCount > 0
  const rippleAttrs = rippleProps({
    disabled: Boolean(disabled),
    centered: true,
    tone: onTinted ? 'on-accent' : severity === 'danger' ? 'danger' : active ? 'tinted' : 'neutral',
  })

  return (
    <button
      {...rest}
      {...rippleAttrs}
      ref={externalRef}
      type={type}
      disabled={disabled}
      aria-label={label}
      data-testid={resolvedTestId}
      data-dkf-nested-action="true"
      data-active={active ? 'true' : undefined}
      data-on-tinted={onTinted ? 'true' : undefined}
      className={[
        'dkf-soft-icon-btn',
        size === 'xs'
          ? 'dkf-soft-icon-btn--xs'
          : size === 'sm'
            ? 'dkf-soft-icon-btn--sm'
            : size === 'lg'
              ? 'dkf-soft-icon-btn--lg'
              : null,
        severity === 'danger' ? 'dkf-soft-icon-btn--danger' : null,
        className,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      {dockIndicator ? (
        <span
          aria-hidden="true"
          className={`dkf-dock-indicator dkf-dock-indicator--${dockIndicator}`}
        />
      ) : null}
      <span className="dkf-soft-icon-btn__glyph">{children}</span>
      {showCount ? (
        <span aria-hidden="true" className="dkf-soft-icon-btn__badge dkf-tabular">
          {badgeCount > 99 ? '99+' : badgeCount}
        </span>
      ) : badgeDot ? (
        <span aria-hidden="true" className="dkf-soft-icon-btn__dot" />
      ) : null}
    </button>
  )
}
