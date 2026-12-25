import { ChevronRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  renderDesignSystemLink,
  useDesignSystemLinkRenderer,
  useDesignSystemMessages,
} from '../control-contract.ts'

export interface BreadcrumbItem {
  readonly id?: string
  readonly label: ReactNode
  readonly href?: string
  readonly onClick?: () => void
}

export interface BreadcrumbProps {
  readonly items: readonly BreadcrumbItem[]
  readonly ariaLabel?: string
  readonly testId?: string
}

/**
 * Lightweight borderless Breadcrumb trail with bold accent terminal crumb,
 * O(1) delegated water ripples, and SPA-bridged soft navigation for internal `href`s.
 */
export function Breadcrumb({
  items,
  ariaLabel,
  testId,
}: BreadcrumbProps) {
  const messages = useDesignSystemMessages()
  const linkRenderer = useDesignSystemLinkRenderer()

  return (
    <nav aria-label={ariaLabel ?? messages.breadcrumbLabel} data-testid={testId}>
      <ol className="dkf-breadcrumb" style={{ listStyle: 'none', margin: 0, padding: 0 }}>
        {items.map((item, idx) => {
          const isLast = idx === items.length - 1
          const key = item.id ?? String(idx)
          return (
            <li
              key={key}
              style={{ display: 'inline-flex', alignItems: 'center', gap: '4px' }}
            >
              {idx > 0 ? (
                <ChevronRight size={13} aria-hidden="true" style={{ color: 'var(--dkf-text-3)' }} />
              ) : null}
              {isLast ? (
                <span aria-current="page" className="dkf-breadcrumb__current">
                  {item.label}
                </span>
              ) : item.href ? (
                renderDesignSystemLink(linkRenderer, {
                  ...rippleProps({ tone: 'neutral' }),
                  href: item.href,
                  onClick: item.onClick,
                  className: 'dkf-breadcrumb__link',
                  'data-testid': testId ? `${testId}-item-${key}` : undefined,
                  children: item.label,
                })
              ) : (
                <button
                  {...rippleProps({ tone: 'neutral' })}
                  type="button"
                  onClick={item.onClick}
                  data-testid={testId ? `${testId}-item-${key}` : undefined}
                  className="dkf-breadcrumb__link"
                >
                  {item.label}
                </button>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
