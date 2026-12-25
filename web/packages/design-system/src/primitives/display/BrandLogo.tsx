export interface BrandLogoProps {
  readonly title?: string
  readonly collapsed?: boolean
  readonly showStripes?: boolean
  readonly size?: 'sm' | 'md' | 'lg'
  readonly testId?: string
}

/**
 * KIRAKIRA `LogoText` + diagonal sakura ribbon (`items 90–92`)-inspired animated BrandLogo:
 * - Renders a luminous shooting-star vector emblem paired with a smoothly collapsible wordmark.
 * - Adapts seamlessly between TopBar expanded mode, narrow-screen compact mode, and sidebar collapsed state.
 */
export function BrandLogo({
  title = 'DokiDoki',
  collapsed = false,
  showStripes = false,
  size = 'md',
  testId = 'brand-logo',
}: BrandLogoProps) {
  const emblemPx = size === 'sm' ? 24 : size === 'lg' ? 34 : 28

  return (
    <span
      data-testid={testId}
      data-collapsed={collapsed ? 'true' : 'false'}
      className={[
        'dkf-brand-logo',
        size === 'sm' ? 'dkf-brand-logo--sm' : size === 'lg' ? 'dkf-brand-logo--lg' : null,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <span aria-hidden="true" className="dkf-brand-logo__emblem">
        <svg
          width={emblemPx}
          height={emblemPx}
          viewBox="0 0 32 32"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
        >
          <rect width="32" height="32" rx="10" fill="var(--dkf-accent-soft)" />
          <path
            d="M6.5 23.5C10.5 19.2 15.2 15.8 22.8 11.2"
            stroke="var(--dkf-accent)"
            strokeWidth="2.2"
            strokeLinecap="round"
            opacity="0.52"
          />
          <path
            d="M20.5 6.8L22.1 10.6L26.2 11.1L23.1 13.8L23.9 17.8L20.5 15.7L17.1 17.8L17.9 13.8L14.8 11.1L18.9 10.6L20.5 6.8Z"
            fill="var(--dkf-accent)"
          />
          <circle cx="10.2" cy="11.4" r="1.7" fill="var(--dkf-accent)" opacity="0.72" />
        </svg>
      </span>

      <span className="dkf-brand-logo__wordmark-clip" aria-hidden={collapsed || undefined}>
        <span className="dkf-brand-logo__wordmark">{title}</span>
      </span>

      {showStripes ? (
        <span aria-hidden="true" className="dkf-brand-logo__stripes">
          <i />
          <i />
        </span>
      ) : null}
    </span>
  )
}
