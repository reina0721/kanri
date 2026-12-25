import { Eye, ImageOff } from 'lucide-react'
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { deriveClampedCoverAtmosphere } from '../../tokens/palette.ts'
import { useDesignSystemMessages } from '../control-contract.ts'

const useIsomorphicLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect

const MAX_KNOWN_DECODED_SRCS = 512
const knownDecodedImageSrcs = new Set<string>()

export function rememberDecodedImageSrc(src: string): void {
  if (!src) return
  if (knownDecodedImageSrcs.size >= MAX_KNOWN_DECODED_SRCS) {
    const oldest = knownDecodedImageSrcs.values().next().value
    if (oldest) knownDecodedImageSrcs.delete(oldest)
  }
  knownDecodedImageSrcs.add(src)
}

export function isKnownDecodedImageSrc(src?: string | null): boolean {
  return Boolean(src && knownDecodedImageSrcs.has(src))
}

export function clearKnownDecodedImageCache(): void {
  knownDecodedImageSrcs.clear()
}

export interface MediaImageProps {
  readonly src?: string | null
  readonly alt: string
  readonly aspectRatio?: string
  readonly sizes?: string
  readonly srcSet?: string
  readonly priority?: boolean
  /**
   * Optional dominant cover hue (hex) clamped in OKLCH strictly inside this clipped rounded container
   * as a soft luminous placeholder tint (never mutates global `--dkf-bg`).
   */
  readonly placeholderColor?: string | null
  /** Optional tiny ThumbHash / LQIP data URL rendered softly blurred until full bitmap decode finishes. */
  readonly placeholderSrc?: string | null
  readonly spoiler?: boolean
  readonly spoilerLabel?: string
  readonly fallback?: ReactNode
  readonly onLoadStateChange?: (state: 'loading' | 'loaded' | 'error') => void
  readonly className?: string
  readonly style?: CSSProperties
  readonly testId?: string
}

/**
 * Production media image primitive engineered for real CDN feeds, avatars, and Lightbox views:
 * - Reserves intrinsic aspect ratio to prevent cumulative layout shift (CLS = 0).
 * - Eliminates cached-image SSR hydration / SPA remount flashes by checking `img.complete && naturalWidth > 0`
 *   synchronously in a callback ref + layout effect before first paint (`data-reveal="instant"`).
 * - Supports container-scoped OKLCH-clamped dominant-hue soft glow (`placeholderColor`) and blurred LQIP
 *   thumbnail (`placeholderSrc`) clipped cleanly inside the rounded media frame.
 * - Awaits off-main-thread `img.decode()` for uncached network images before fading in on `--dkf-ease-out-max`,
 *   preventing half-painted scanlines or scroll decode jank on 4K illustrations.
 */
export function MediaImage({
  src,
  alt,
  aspectRatio = '16 / 9',
  sizes,
  srcSet,
  priority = false,
  placeholderColor,
  placeholderSrc,
  spoiler = false,
  spoilerLabel,
  fallback,
  onLoadStateChange,
  className,
  style,
  testId,
}: MediaImageProps) {
  const messages = useDesignSystemMessages()
  const imgRef = useRef<HTMLImageElement | null>(null)
  const decodeEpochRef = useRef(0)
  const onLoadStateChangeRef = useRef(onLoadStateChange)
  onLoadStateChangeRef.current = onLoadStateChange

  // Match SSR initial status deterministically when not already in this session's decoded cache;
  // SSR-cached images still upgrade synchronously before browser paint via ref callback + useLayoutEffect.
  const [status, setStatus] = useState<'loading' | 'loaded' | 'error'>(() => {
    if (!src) return 'error'
    if (typeof window !== 'undefined' && isKnownDecodedImageSrc(src)) return 'loaded'
    return 'loading'
  })
  const [revealMode, setRevealMode] = useState<'instant' | 'smooth'>(() =>
    typeof window !== 'undefined' && isKnownDecodedImageSrc(src) ? 'instant' : 'smooth',
  )
  const [revealed, setRevealed] = useState(!spoiler)

  const commitInstantCached = useCallback((resolvedSrc: string) => {
    rememberDecodedImageSrc(resolvedSrc)
    setRevealMode('instant')
    setStatus('loaded')
  }, [])

  const bindImgRef = useCallback(
    (node: HTMLImageElement | null) => {
      imgRef.current = node
      if (node && src && node.complete && node.naturalWidth > 0) {
        commitInstantCached(src)
      }
    },
    [commitInstantCached, src],
  )

  useIsomorphicLayoutEffect(() => {
    decodeEpochRef.current += 1
    if (!src) {
      setStatus('error')
      return
    }
    const img = imgRef.current
    if ((img?.complete && img.naturalWidth > 0) || isKnownDecodedImageSrc(src)) {
      commitInstantCached(src)
      return
    }
    setRevealMode('smooth')
    setStatus('loading')
  }, [commitInstantCached, src])

  useEffect(() => {
    onLoadStateChangeRef.current?.(status)
  }, [status])

  useEffect(() => {
    setRevealed(!spoiler)
  }, [spoiler])

  const handleImageLoad = useCallback(() => {
    if (!src) return
    const img = imgRef.current
    const epoch = ++decodeEpochRef.current

    const finalize = () => {
      if (decodeEpochRef.current !== epoch) return
      rememberDecodedImageSrc(src)
      setStatus('loaded')
    }

    if (img && typeof img.decode === 'function') {
      void img.decode().then(finalize, finalize)
    } else {
      finalize()
    }
  }, [src])

  const scopedPlaceholderVars = useMemo<CSSProperties | undefined>(() => {
    if (!placeholderColor) return undefined
    const clamped = deriveClampedCoverAtmosphere(placeholderColor)
    return {
      ['--dkf-media-placeholder-bg' as string]: clamped.softTintHex,
      ['--dkf-media-placeholder-glow' as string]: clamped.glowRgba,
    } as CSSProperties
  }, [placeholderColor])

  const spoilerHidden = spoiler && !revealed

  return (
    <span
      data-testid={testId}
      data-state={status}
      data-reveal={revealMode}
      data-has-placeholder-tint={placeholderColor ? 'true' : undefined}
      data-spoiler-hidden={spoilerHidden ? 'true' : undefined}
      className={['dkf-media-image', className].filter(Boolean).join(' ')}
      style={{ aspectRatio, ...scopedPlaceholderVars, ...style }}
    >
      {status === 'loading' && placeholderSrc ? (
        <img
          src={placeholderSrc}
          alt=""
          aria-hidden="true"
          className="dkf-media-image__lqip"
        />
      ) : null}

      {status === 'loading' ? (
        <span aria-hidden="true" className="dkf-media-image__shimmer" />
      ) : null}

      {src && status !== 'error' ? (
        <img
          ref={bindImgRef}
          src={src}
          srcSet={srcSet}
          sizes={sizes}
          alt={alt}
          loading={priority ? 'eager' : 'lazy'}
          decoding={priority ? 'sync' : 'async'}
          className="dkf-media-image__img"
          onLoad={handleImageLoad}
          onError={() => {
            decodeEpochRef.current += 1
            setStatus('error')
          }}
        />
      ) : (
        <span className="dkf-media-image__fallback" role="img" aria-label={alt || messages.mediaLoadError}>
          {fallback ?? (
            <>
              <ImageOff size={20} strokeWidth={1.8} aria-hidden="true" />
              <span>{messages.mediaLoadError}</span>
            </>
          )}
        </span>
      )}

      {spoilerHidden && status !== 'error' ? (
        <button
          {...rippleProps({ tone: 'on-accent' })}
          type="button"
          data-testid={testId ? `${testId}-reveal` : undefined}
          className="dkf-media-image__spoiler-btn"
          onClick={e => {
            e.stopPropagation()
            setRevealed(true)
          }}
        >
          <Eye size={18} aria-hidden="true" />
          <span>{spoilerLabel ?? messages.mediaRevealSpoiler}</span>
        </button>
      ) : null}
    </span>
  )
}
