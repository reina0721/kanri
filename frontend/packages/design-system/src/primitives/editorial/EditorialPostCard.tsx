import {
  BookOpen,
  Code2,
  Eye,
  Heart,
  MessageCircle,
  Paperclip,
  Pin,
  Sparkles,
  Users,
} from 'lucide-react'
import type {
  ComponentPropsWithRef,
  ComponentPropsWithoutRef,
  MouseEvent,
  MouseEventHandler,
  ReactNode,
  Ref,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { RollingNumber } from '../choreography/RollingNumber.tsx'
import {
  renderDesignSystemLink,
  resolveTestId,
  useDesignSystemLinkRenderer,
} from '../control-contract.ts'
import { Badge } from '../display/Badge.tsx'
import { Tag } from '../display/Tag.tsx'
import { Skeleton, SkeletonAvatar } from '../feedback/Skeleton.tsx'

export interface EditorialCardSubActionProps
  extends Omit<ComponentPropsWithRef<'button'>, 'type'> {
  readonly href?: string
  readonly target?: string
  readonly rel?: string
  readonly tone?: 'neutral' | 'accent'
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Isolated sub-hotzone pill inside `EditorialPostCard` (used for Circle venue jumps and
 * Author / Co-Author attribution):
 * - Participates in pointer `:hover` and keyboard `:focus-visible` Focus Deference so the outer
 *   card title yields its highlight when the user targets a Circle or Creator pill.
 * - Carries its own O(1) capsule water ripple strictly isolated from the outer `<article>` surface.
 */
export function EditorialCardSubAction({
  ref,
  href,
  target,
  rel,
  tone = 'neutral',
  testId,
  className,
  onClick,
  children,
  ...rest
}: EditorialCardSubActionProps) {
  const linkRenderer = useDesignSystemLinkRenderer()
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)
  const classes = [
    'dkf-editorial-card__sub-btn',
    tone === 'accent' ? 'dkf-editorial-card__sub-btn--accent' : null,
    className,
  ]
    .filter(Boolean)
    .join(' ')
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

export interface EditorialTemplateFieldPreview {
  readonly label: string
  readonly value: string
}

export interface EditorialPostCardProps
  extends Omit<ComponentPropsWithoutRef<'article'>, 'title' | 'onClick'> {
  readonly title: string
  readonly subtitle?: string
  readonly excerpt?: string
  readonly publicCode?: string
  readonly readTimeText?: string
  readonly wordCountText?: string
  readonly pinned?: boolean
  readonly pinnedLabel?: string
  readonly essence?: boolean
  readonly essenceLabel?: string
  readonly flairLabel?: string
  readonly hasMath?: boolean
  readonly hasCode?: boolean
  readonly attachmentCount?: number
  readonly attachmentsLabel?: string
  readonly templateFields?: readonly EditorialTemplateFieldPreview[]
  readonly tags?: readonly string[]
  readonly circleNode?: ReactNode
  readonly authorNode?: ReactNode
  readonly authorName?: string
  readonly coAuthorCount?: number
  readonly coAuthorLabel?: string
  readonly timeText?: string
  readonly replyCount?: number
  readonly likeCount?: number
  readonly viewCount?: number
  /** Optional compact thumbnail; omitted cleanly for text, formula, or code discussions (never forced 16:9). */
  readonly cover?: ReactNode
  readonly href?: string
  readonly onClick?: (event: MouseEvent<HTMLElement>) => void
  readonly topRightAction?: ReactNode
  readonly footerAction?: ReactNode
  readonly testId?: string
}

/**
 * Borderless Editorial & Circle Discussion Card (`#ffffff` L0/L1 canvas, zero forced `16:9` cover):
 * - Built on WAI-ARIA Stretched Primary Action (`<article>` root with zero `role="button"`,
 *   stretched `::after` primary link/button, and elevated sibling sub-actions).
 * - Multi-zone Focus Deference: hovering/focusing Circle pill, Author/Co-Author pill, or quick actions
 *   automatically yields the primary title highlight back to resting ink color.
 * - Container-query autonomous (`@container`) across wide feeds, circle boards, and side rails.
 */
export function EditorialPostCard({
  title,
  subtitle,
  excerpt,
  publicCode,
  readTimeText,
  wordCountText,
  pinned = false,
  pinnedLabel = '置顶',
  essence = false,
  essenceLabel = '精华',
  flairLabel,
  hasMath = false,
  hasCode = false,
  attachmentCount = 0,
  attachmentsLabel,
  templateFields,
  tags,
  circleNode,
  authorNode,
  authorName,
  coAuthorCount = 0,
  coAuthorLabel,
  timeText,
  replyCount = 0,
  likeCount = 0,
  viewCount = 0,
  cover,
  href,
  onClick,
  topRightAction,
  footerAction,
  testId,
  className,
  ...rest
}: EditorialPostCardProps) {
  const linkRenderer = useDesignSystemLinkRenderer()
  const resolvedTestId = testId ?? (rest as Record<string, string | undefined>)['data-testid']
  const isInteractive = Boolean(href || onClick)

  const classes = [
    'dkf-editorial-card',
    isInteractive ? 'dkf-editorial-card--interactive' : null,
    cover ? 'dkf-editorial-card--with-cover' : null,
    className,
  ]
    .filter(Boolean)
    .join(' ')

  const primaryTitleTrigger = href ? (
    renderDesignSystemLink(linkRenderer, {
      href,
      'data-dkf-ripple-passthrough': 'true',
      className: 'dkf-editorial-card__primary',
      onClick: onClick
        ? e => {
            onClick(e)
          }
        : undefined,
      children: <span className="dkf-editorial-card__title-clamp">{title}</span>,
    })
  ) : onClick ? (
    <button
      type="button"
      data-dkf-ripple-passthrough="true"
      className="dkf-editorial-card__primary"
      onClick={onClick}
    >
      <span className="dkf-editorial-card__title-clamp">{title}</span>
    </button>
  ) : (
    <span className="dkf-editorial-card__title-clamp">{title}</span>
  )

  return (
    <article
      {...rippleProps({ disabled: !isInteractive, tone: 'tinted', layer: 'overlay' })}
      {...rest}
      data-testid={resolvedTestId}
      className={classes}
    >
      <div className="dkf-editorial-card__main">
        <div className="dkf-editorial-card__top">
          <div className="dkf-editorial-card__badges">
            {circleNode ? (
              <span
                data-dkf-nested-action="true"
                className="dkf-editorial-card__sub-interactive"
              >
                {circleNode}
              </span>
            ) : null}
            {flairLabel ? <Badge tone="soft">{flairLabel}</Badge> : null}
            {pinned ? (
              <Badge tone="soft">
                <Pin size={11} aria-hidden="true" />
                <span>{pinnedLabel}</span>
              </Badge>
            ) : null}
            {essence ? (
              <Badge tone="warning">
                <Sparkles size={11} aria-hidden="true" />
                <span>{essenceLabel}</span>
              </Badge>
            ) : null}
            {hasMath ? <Badge tone="neutral">LaTeX</Badge> : null}
            {hasCode ? (
              <Badge tone="neutral">
                <Code2 size={11} aria-hidden="true" />
                <span>Code</span>
              </Badge>
            ) : null}
            {attachmentCount > 0 ? (
              <Badge tone="neutral">
                <Paperclip size={11} aria-hidden="true" />
                <span>{attachmentsLabel ?? `${attachmentCount}`}</span>
              </Badge>
            ) : null}
            {publicCode ? (
              <span className="dkf-editorial-card__code dkf-tabular">{publicCode}</span>
            ) : null}
          </div>

          {topRightAction ? (
            <div
              data-dkf-nested-action="true"
              className="dkf-editorial-card__top-action dkf-editorial-card__sub-interactive"
            >
              {topRightAction}
            </div>
          ) : null}
        </div>

        <h3 className="dkf-editorial-card__title">{primaryTitleTrigger}</h3>

        {subtitle ? <p className="dkf-editorial-card__subtitle">{subtitle}</p> : null}

        {templateFields && templateFields.length > 0 ? (
          <div className="dkf-editorial-card__kv-strip">
            {templateFields.slice(0, 4).map(field => (
              <span key={`${field.label}:${field.value}`} className="dkf-editorial-card__kv-pill">
                <span className="dkf-editorial-card__kv-label">{field.label}</span>
                <span className="dkf-editorial-card__kv-val">{field.value}</span>
              </span>
            ))}
          </div>
        ) : null}

        {excerpt ? <p className="dkf-editorial-card__excerpt">{excerpt}</p> : null}

        {tags && tags.length > 0 ? (
          <div className="dkf-editorial-card__tags">
            {tags.slice(0, 5).map(tag => (
              <Tag key={tag}>{tag}</Tag>
            ))}
          </div>
        ) : null}

        <div className="dkf-editorial-card__footer">
          <div className="dkf-editorial-card__author-wrap">
            {authorNode ? (
              <span
                data-dkf-nested-action="true"
                className="dkf-editorial-card__sub-interactive"
              >
                {authorNode}
              </span>
            ) : authorName ? (
              <span className="dkf-editorial-card__meta-item">
                <Users size={12} aria-hidden="true" />
                <span>{authorName}</span>
              </span>
            ) : null}

            {coAuthorCount > 0 ? (
              <span className="dkf-editorial-card__coauthors dkf-tabular">
                {coAuthorLabel ?? `+${coAuthorCount}`}
              </span>
            ) : null}

            {readTimeText || wordCountText ? (
              <span className="dkf-editorial-card__meta-item dkf-tabular">
                <BookOpen size={12} aria-hidden="true" />
                <span>{[wordCountText, readTimeText].filter(Boolean).join(' · ')}</span>
              </span>
            ) : null}

            {timeText ? (
              <span className="dkf-editorial-card__meta-item dkf-tabular">{timeText}</span>
            ) : null}
          </div>

          <div className="dkf-editorial-card__metrics dkf-tabular">
            <span className="dkf-editorial-card__metric">
              <MessageCircle size={13} aria-hidden="true" />
              <RollingNumber value={replyCount} />
            </span>
            <span className="dkf-editorial-card__metric">
              <Heart size={13} aria-hidden="true" />
              <RollingNumber value={likeCount} />
            </span>
            <span className="dkf-editorial-card__metric">
              <Eye size={13} aria-hidden="true" />
              <RollingNumber value={viewCount} />
            </span>
            {footerAction ? (
              <span
                data-dkf-nested-action="true"
                className="dkf-editorial-card__sub-interactive"
              >
                {footerAction}
              </span>
            ) : null}
          </div>
        </div>
      </div>

      {cover ? <div className="dkf-editorial-card__thumb">{cover}</div> : null}
    </article>
  )
}

/**
 * 1:1 geometry-aligned Skeleton for `EditorialPostCard` synchronized on the viewport shimmer clock.
 */
export function SkeletonEditorialPostCard({
  withCover = false,
  waveIndex = 0,
  testId,
}: {
  readonly withCover?: boolean
  readonly waveIndex?: number
  readonly testId?: string
}) {
  return (
    <div
      aria-hidden="true"
      data-testid={testId}
      className={[
        'dkf-editorial-card',
        'dkf-editorial-card--skeleton',
        withCover ? 'dkf-editorial-card--with-cover' : null,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="dkf-editorial-card__main">
        <div className="dkf-editorial-card__badges">
          <Skeleton width={88} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
          <Skeleton width={58} height={22} radius="var(--dkf-radius-pill)" waveIndex={waveIndex} />
        </div>
        <Skeleton width="82%" height={20} radius="var(--dkf-radius-sm)" waveIndex={waveIndex} />
        <Skeleton width="94%" height={14} waveIndex={waveIndex} />
        <Skeleton width="66%" height={14} waveIndex={waveIndex} />
        <div className="dkf-editorial-card__footer">
          <div className="dkf-editorial-card__author-wrap">
            <SkeletonAvatar size={22} waveIndex={waveIndex} />
            <Skeleton width={96} height={13} waveIndex={waveIndex} />
          </div>
          <div className="dkf-editorial-card__metrics">
            <Skeleton width={42} height={13} waveIndex={waveIndex} />
            <Skeleton width={42} height={13} waveIndex={waveIndex} />
            <Skeleton width={48} height={13} waveIndex={waveIndex} />
          </div>
        </div>
      </div>
      {withCover ? (
        <div className="dkf-editorial-card__thumb">
          <Skeleton width="100%" height="100%" radius="var(--dkf-radius-card)" waveIndex={waveIndex} />
        </div>
      ) : null}
    </div>
  )
}
