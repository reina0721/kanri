import type { ReactNode } from 'react'
import { RollingNumber } from '../choreography/RollingNumber.tsx'

export type BadgeTone = 'accent' | 'soft' | 'neutral' | 'success' | 'warning' | 'danger'

export interface BadgeProps {
  readonly count?: number
  readonly max?: number
  readonly tone?: BadgeTone
  readonly testId?: string
  readonly children?: ReactNode
}

/**
 * KIRAKIRA `Badge.vue`-inspired borderless tabular pill badge (`99+` cap support).
 */
export function Badge({
  count,
  max = 99,
  tone = 'accent',
  testId,
  children,
}: BadgeProps) {
  const classes = ['dkf-badge', tone !== 'accent' ? `dkf-badge--${tone}` : null]
    .filter(Boolean)
    .join(' ')

  const content =
    children !== undefined ? (
      children
    ) : count !== undefined ? (
      <RollingNumber value={count} formatted={count > max ? `${max}+` : String(count)} />
    ) : null

  return (
    <span data-testid={testId} className={classes}>
      {content}
    </span>
  )
}

export interface SectionHeaderProps {
  readonly title: ReactNode
  readonly watermark?: string
  readonly eyebrow?: ReactNode
  readonly icon?: ReactNode
  readonly badge?: number | string
  readonly actions?: ReactNode
  readonly size?: 'md' | 'lg'
  readonly testId?: string
}

/**
 * KIRAKIRA `Subheader.vue` & `HeadingComments.vue`-inspired bilingual section header:
 * - Supports editorial uppercase `watermark` accent label (e.g. `评论 233` + `COMMENTS`, `STAGE`)
 *   and optional `eyebrow`, leading icon, tabular pill badge, and trailing action toolbar.
 */
export function SectionHeader({
  title,
  watermark,
  eyebrow,
  icon,
  badge,
  actions,
  size = 'md',
  testId,
}: SectionHeaderProps) {
  return (
    <div
      data-testid={testId}
      className={['dkf-section-header', size === 'lg' ? 'dkf-section-header--lg' : null]
        .filter(Boolean)
        .join(' ')}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: '2px', minWidth: 0 }}>
        {eyebrow ? <span className="dkf-section-header__eyebrow">{eyebrow}</span> : null}
        <div className="dkf-section-header__lead">
          {icon ? (
            <span style={{ color: 'var(--dkf-accent)', display: 'inline-flex', flexShrink: 0 }}>
              {icon}
            </span>
          ) : null}
          <h3 className="dkf-section-header__title">{title}</h3>
          {badge !== undefined ? (
            <Badge tone="soft">
              {typeof badge === 'number' ? <RollingNumber value={badge} /> : badge}
            </Badge>
          ) : null}
          {watermark ? (
            <span aria-hidden="true" className="dkf-section-header__watermark">
              {watermark}
            </span>
          ) : null}
        </div>
      </div>
      {actions ? (
        <div style={{ display: 'inline-flex', flexWrap: 'wrap', alignItems: 'center', gap: '8px' }}>
          {actions}
        </div>
      ) : null}
    </div>
  )
}
