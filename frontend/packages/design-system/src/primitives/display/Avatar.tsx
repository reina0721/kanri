import { Avatar as BaseAvatar } from '@base-ui/react/avatar'
import { User } from 'lucide-react'
import { Children, type ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'

export type AvatarSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl'
export type AvatarIllustrationSeed = 'pink' | 'blue' | 'purple' | 'green' | 'amber'

const AVATAR_SIZE_PX: Record<AvatarSize, number> = {
  xs: 24,
  sm: 32,
  md: 42,
  lg: 56,
  xl: 74,
}

const SEED_PALETTE: Record<AvatarIllustrationSeed, readonly [bg: string, fg: string]> = {
  pink: ['#ffe0ea', '#e4587e'],
  blue: ['#dcebff', '#3b76d8'],
  purple: ['#ece0ff', '#854cd6'],
  green: ['#daf7eb', '#2a9d74'],
  amber: ['#fff0d1', '#d98307'],
}

export interface AvatarProps {
  readonly src?: string
  readonly alt?: string
  readonly fallback?: ReactNode
  readonly illustrationSeed?: AvatarIllustrationSeed
  readonly size?: AvatarSize
  readonly online?: boolean
  readonly verified?: boolean
  readonly hasFrame?: boolean
  readonly interactive?: boolean
  readonly onClick?: () => void
  readonly testId?: string
}

/**
 * KIRAKIRA `UserAvatar.vue`-inspired borderless circular Avatar:
 * - Supports 5 size steps (`24px–74px`), smooth hover zoom, online presence dot,
 *   creator `V` badge, and digital costume frame/pendant ring (`hasFrame`).
 */
export function Avatar({
  src,
  alt = '',
  fallback,
  illustrationSeed,
  size = 'md',
  online = false,
  verified = false,
  hasFrame = false,
  interactive = false,
  onClick,
  testId,
}: AvatarProps) {
  const px = AVATAR_SIZE_PX[size]
  const fontSize = Math.max(10, Math.round(px * 0.36))
  const seedColors = illustrationSeed ? SEED_PALETTE[illustrationSeed] : null

  const isClickable = Boolean(onClick)

  return (
    <span
      {...rippleProps({
        disabled: !isClickable,
        centered: true,
        tone: 'tinted',
        layer: 'overlay',
      })}
      role={isClickable ? 'button' : undefined}
      tabIndex={isClickable ? 0 : undefined}
      aria-label={isClickable && alt ? alt : undefined}
      data-interactive={interactive || isClickable ? 'true' : undefined}
      data-testid={testId}
      className="dkf-avatar-wrap"
      style={{
        width: `${px}px`,
        height: `${px}px`,
        cursor: interactive || isClickable ? 'pointer' : undefined,
      }}
      onClick={onClick}
      onKeyDown={
        isClickable
          ? e => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                onClick?.()
              }
            }
          : undefined
      }
    >
      <BaseAvatar.Root
        data-dkf-ripple-surface={isClickable ? '' : undefined}
        data-dkf-ripple-layer={isClickable ? 'overlay' : undefined}
        className="dkf-avatar"
        style={{
          width: `${px}px`,
          height: `${px}px`,
          fontSize: `${fontSize}px`,
          backgroundColor: seedColors ? seedColors[0] : undefined,
          color: seedColors ? seedColors[1] : undefined,
        }}
      >
        {src ? <BaseAvatar.Image src={src} alt={alt} className="dkf-avatar__img" /> : null}
        <BaseAvatar.Fallback
          style={{
            display: 'inline-grid',
            placeItems: 'center',
            width: '100%',
            height: '100%',
          }}
        >
          {fallback ?? <User size={Math.round(px * 0.48)} />}
        </BaseAvatar.Fallback>
      </BaseAvatar.Root>
      {hasFrame ? <span aria-hidden="true" className="dkf-avatar__frame" /> : null}
      {verified ? (
        <span aria-hidden="true" className="dkf-avatar__verified">
          V
        </span>
      ) : online ? (
        <span aria-hidden="true" className="dkf-avatar__status" />
      ) : null}
    </span>
  )
}

export interface AvatarGroupProps {
  readonly max?: number
  readonly size?: AvatarSize
  readonly testId?: string
  readonly children: ReactNode
}

export function AvatarGroup({ max = 5, size = 'sm', testId, children }: AvatarGroupProps) {
  const list = Children.toArray(children)
  const visible = list.slice(0, max)
  const overflow = list.length - visible.length
  const px = AVATAR_SIZE_PX[size]

  return (
    <div data-testid={testId} className="dkf-avatar-group">
      {visible}
      {overflow > 0 ? (
        <span
          className="dkf-avatar-wrap"
          style={{ width: `${px}px`, height: `${px}px` }}
        >
          <span
            className="dkf-avatar dkf-tabular"
            style={{
              width: `${px}px`,
              height: `${px}px`,
              fontSize: `${Math.max(10, Math.round(px * 0.34))}px`,
              backgroundColor: 'var(--dkf-surface-subtle)',
              color: 'var(--dkf-text-2)',
            }}
          >
            +{overflow}
          </span>
        </span>
      ) : null}
    </div>
  )
}
