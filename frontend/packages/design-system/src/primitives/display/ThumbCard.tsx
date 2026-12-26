import { BookOpen, Headphones, Layers, Play, User } from 'lucide-react'
import type {
  ComponentPropsWithRef,
  ComponentPropsWithoutRef,
  MouseEvent,
  MouseEventHandler,
  ReactNode,
  Ref,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  renderDesignSystemLink,
  resolveTestId,
  useDesignSystemLinkRenderer,
} from '../control-contract.ts'
import { Tag } from './Tag.tsx'

export interface ThumbCardCreatorActionProps
  extends Omit<ComponentPropsWithRef<'button'>, 'type'> {
  readonly href?: string
  readonly target?: string
  readonly rel?: string
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Isolated sub-hotzone pill for creator attribution inside `ThumbCard`:
 * - Participates in pointer `:hover` and keyboard `:focus-visible` focus deference while keeping
 *   its own O(1) capsule water ripple strictly isolated from the outer `<article>` card surface.
 * - Composes directly as a Base UI `HoverCard` `trigger` element (`ref` + event prop forwarding).
 */
export function ThumbCardCreatorAction({
  ref,
  href,
  target,
  rel,
  testId,
  className,
  onClick,
  children,
  ...rest
}: ThumbCardCreatorActionProps) {
  const linkRenderer = useDesignSystemLinkRenderer()
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)
  const classes = ['dkf-thumb-card__creator-btn', className].filter(Boolean).join(' ')
  const rippleAttrs = rippleProps({ disabled: Boolean(rest.disabled), tone: 'tinted' })

  if (href && !rest.disabled) {
    return renderDesignSystemLink(linkRenderer, {
      ...rippleAttrs,
      ref: ref as Ref<HTMLAnchorElement>,
      id: rest.id,
      title: rest.title,
      href,
      target,
      rel,
      'aria-label': rest['aria-label'],
      'data-testid': resolvedTestId,
      className: classes,
      style: rest.style,
      onClick: onClick as unknown as MouseEventHandler<HTMLAnchorElement>,
      children,
    })
  }

  return (
    <button
      {...rest}
      {...rippleAttrs}
      ref={ref}
      type="button"
      data-testid={resolvedTestId}
      className={classes}
      onClick={onClick}
    >
      {children}
    </button>
  )
}

export type ThumbCardLayout = 'grid' | 'list' | 'tile'
export type ThumbCardGenre = 'video' | 'illustration' | 'article' | 'audio'

export interface ThumbCardProps extends Omit<ComponentPropsWithoutRef<'article'>, 'title' | 'onClick'> {
  readonly layout?: ThumbCardLayout
  /** Multi-genre visual metadata slot (`video | illustration | article | audio`). Defaults to `'video'`. */
  readonly genre?: ThumbCardGenre
  readonly cover: ReactNode
  readonly title: string
  readonly creator: string
  readonly creatorNode?: ReactNode
  readonly viewsText: string
  /** Video duration (`"04:18"`), illustration count (`"18P"`), article read time (`"6 分钟"`), or audio length. */
  readonly duration?: string
  /** Optional illustration page count shorthand (renders `18P` pill when `genre === 'illustration'`). */
  readonly pageCount?: number
  /** Optional article reading time label (e.g. `"6 分钟阅读"`). */
  readonly readTimeText?: string
  /** Optional audio stem / lossless spec badge (e.g. `"Lossless · 03:52"`). */
  readonly audioSpecText?: string
  /** Optional `[0..1]` watch/listen progress bar rendered along the bottom edge of the cover. */
  readonly resumeProgress?: number
  readonly badge?: string
  readonly description?: string
  readonly tags?: readonly string[]
  /** Optional SPA route href for primary stretched link navigation. */
  readonly href?: string
  /** Primary card activation handler bound cleanly to the stretched heading link/button (zero nested buttons). */
  readonly onClick?: (event: MouseEvent<HTMLElement>) => void
  readonly topRightAction?: ReactNode
  readonly footerAction?: ReactNode
  readonly testId?: string
}

function resolveCornerMeta(props: {
  readonly genre: ThumbCardGenre
  readonly duration?: string
  readonly pageCount?: number
  readonly readTimeText?: string
  readonly audioSpecText?: string
}): { readonly icon: ReactNode; readonly label: string } | null {
  if (props.genre === 'illustration') {
    const label = props.pageCount ? `${props.pageCount}P` : props.duration
    return label ? { icon: <Layers size={11} aria-hidden="true" />, label } : null
  }
  if (props.genre === 'article') {
    const label = props.readTimeText ?? props.duration
    return label ? { icon: <BookOpen size={11} aria-hidden="true" />, label } : null
  }
  if (props.genre === 'audio') {
    const label = props.audioSpecText ?? props.duration
    return label ? { icon: <Headphones size={11} aria-hidden="true" />, label } : null
  }
  return props.duration ? { icon: null, label: props.duration } : null
}

/**
 * Borderless multi-mode, multi-genre creation card (`grid | list | tile` × `video | illustration | article | audio`):
 * - Uses the WAI-ARIA compliant Stretched Primary Action pattern: outer `<article>` carries zero `role="button"`,
 *   the primary title `<a / button>` stretches its `::after` hit area over the card, and secondary actions
 *   (`topRightAction`, `creatorNode`, `footerAction`) sit cleanly as elevated sibling controls (`z-index: 4`).
 * - Responds autonomously to parent track width via `@container` inline-size queries with zero `isMobile` prop drilling.
 */
export function ThumbCard({
  layout = 'grid',
  genre = 'video',
  cover,
  title,
  creator,
  creatorNode,
  viewsText,
  duration,
  pageCount,
  readTimeText,
  audioSpecText,
  resumeProgress,
  badge,
  description,
  tags,
  href,
  onClick,
  topRightAction,
  footerAction,
  testId,
  className,
  ...rest
}: ThumbCardProps) {
  const linkRenderer = useDesignSystemLinkRenderer()
  const resolvedTestId =
    testId ?? (rest as Record<string, string | undefined>)['data-testid']
  const isInteractive = Boolean(href || onClick)
  const cornerMeta = resolveCornerMeta({ genre, duration, pageCount, readTimeText, audioSpecText })
  const clampedResume =
    typeof resumeProgress === 'number' && Number.isFinite(resumeProgress) && resumeProgress > 0
      ? Math.max(0.02, Math.min(1, resumeProgress))
      : null

  const classes = [
    'dkf-thumb-card',
    layout !== 'grid' ? `dkf-thumb-card--${layout}` : null,
    isInteractive ? 'dkf-thumb-card--interactive' : null,
    className,
  ]
    .filter(Boolean)
    .join(' ')

  const primaryTitleTrigger = href ? (
    renderDesignSystemLink(linkRenderer, {
      href,
      'data-dkf-ripple-passthrough': 'true',
      className: 'dkf-thumb-card__primary',
      onClick: onClick
        ? e => {
            onClick(e)
          }
        : undefined,
      children: (
        <span className={layout === 'tile' ? 'dkf-thumb-card__tile-clamp' : 'dkf-thumb-card__title-clamp'}>
          {title}
        </span>
      ),
    })
  ) : onClick ? (
    <button
      type="button"
      data-dkf-ripple-passthrough="true"
      className="dkf-thumb-card__primary"
      onClick={onClick}
    >
      <span className={layout === 'tile' ? 'dkf-thumb-card__tile-clamp' : 'dkf-thumb-card__title-clamp'}>
        {title}
      </span>
    </button>
  ) : (
    <span className={layout === 'tile' ? 'dkf-thumb-card__tile-clamp' : 'dkf-thumb-card__title-clamp'}>
      {title}
    </span>
  )

  return (
    <article
      {...rippleProps({ disabled: !isInteractive, tone: 'tinted', layer: 'overlay' })}
      {...rest}
      data-testid={resolvedTestId}
      data-layout={layout}
      data-genre={genre}
      className={classes}
    >
      <div className="dkf-thumb-card__cover">
        {cover}
        {badge ? <span className="dkf-thumb-card__badge">{badge}</span> : null}
        {cornerMeta ? (
          <span className="dkf-thumb-card__duration dkf-tabular">
            {cornerMeta.icon}
            <span>{cornerMeta.label}</span>
          </span>
        ) : null}
        {clampedResume !== null ? (
          <span className="dkf-thumb-card__resume-track" aria-hidden="true">
            <span
              className="dkf-thumb-card__resume-fill"
              style={{ transform: `scaleX(${clampedResume.toFixed(3)})` }}
            />
          </span>
        ) : null}
        {topRightAction ? (
          <div className="dkf-thumb-card__action">
            {topRightAction}
          </div>
        ) : null}

        {layout === 'tile' ? (
          <div className="dkf-thumb-card__tile-overlay">
            <h3 className="dkf-thumb-card__tile-title">{primaryTitleTrigger}</h3>
            <div className="dkf-thumb-card__tile-meta">
              <span>{creator}</span>
              <span className="dkf-tabular">
                <Play size={11} aria-hidden="true" />
                <span>{viewsText}</span>
              </span>
            </div>
          </div>
        ) : null}
      </div>

      {layout !== 'tile' ? (
        <div className="dkf-thumb-card__body">
          <div className="dkf-thumb-card__title-row">
            <h3 className="dkf-thumb-card__title">{primaryTitleTrigger}</h3>
            {footerAction ? (
              <span className="dkf-thumb-card__more">
                {footerAction}
              </span>
            ) : null}
          </div>

          {(layout === 'list' || genre === 'article') && description ? (
            <p className="dkf-thumb-card__desc">{description}</p>
          ) : null}

          {layout === 'list' && tags && tags.length > 0 ? (
            <div className="dkf-thumb-card__tags">
              {tags.slice(0, 4).map(tag => (
                <Tag key={tag}>{tag}</Tag>
              ))}
            </div>
          ) : null}

          <div className="dkf-thumb-card__meta">
            {creatorNode ? (
              <span
                data-dkf-nested-action="true"
                className="dkf-thumb-card__meta-item dkf-thumb-card__meta-interactive"
              >
                {creatorNode}
              </span>
            ) : (
              <span className="dkf-thumb-card__meta-item">
                <User size={13} aria-hidden="true" />
                <span>{creator}</span>
              </span>
            )}
            <span className="dkf-thumb-card__meta-item dkf-tabular">
              {genre === 'audio' ? (
                <Headphones size={12} aria-hidden="true" />
              ) : genre === 'article' ? (
                <BookOpen size={12} aria-hidden="true" />
              ) : genre === 'illustration' ? (
                <Layers size={12} aria-hidden="true" />
              ) : (
                <Play size={12} aria-hidden="true" />
              )}
              <span>{viewsText}</span>
            </span>
          </div>
        </div>
      ) : null}
    </article>
  )
}
