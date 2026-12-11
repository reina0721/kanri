import { parseKanriNodeUri } from '@/lib/nodeUri'
import { MarkdownNodeAttachment } from './MarkdownNodeAttachment'
import { FilePlus2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { AnchorHTMLAttributes } from 'react'

type Props = AnchorHTMLAttributes<HTMLAnchorElement> & {
  path?: string
  resolveAssetUrl?: (src: string) => string
  onCreateMissingPage?: (title: string) => void
}

function isWebHref(href: string): boolean {
  return /^(https?:|mailto:|tel:|\/\/)/i.test(href)
}

export function MarkdownLink({
  href = '',
  children,
  resolveAssetUrl,
  onCreateMissingPage,
  ...rest
}: Props) {
  const { t } = useTranslation('kanri')
  const node = parseKanriNodeUri(href)
  if (node) return <MarkdownNodeAttachment {...node} label={children} />
  if (!href) {
    return <span {...rest}>{children}</span>
  }
  if (href.startsWith('#')) {
    return (
      <a href={href} {...rest}>
        {children}
      </a>
    )
  }
  if (href.startsWith('wikilink-notfound:')) {
    const rawTarget = href.slice('wikilink-notfound:'.length)
    let decoded = rawTarget
    try {
      decoded = decodeURIComponent(rawTarget)
    } catch {
      // Keep rawTarget if malformed percent-encoding
    }
    if (onCreateMissingPage && decoded) {
      return (
        <button
          type="button"
          onClick={() => onCreateMissingPage(decoded)}
          className="inline-flex cursor-pointer items-center gap-1 rounded px-0.5 text-amber-700 underline decoration-dashed hover:bg-amber-500/10 dark:text-amber-300"
          title={t('links.createMissingTooltip', { title: decoded })}
          data-testid={`wikilink-missing-${decoded}`}
        >
          <span>{children}</span>
          <FilePlus2 className="size-3 shrink-0 opacity-75" />
        </button>
      )
    }
    return (
      <span
        className="text-muted-foreground underline decoration-dashed"
        title={t('links.missingPageHint', { title: decoded })}
      >
        {children}
      </span>
    )
  }
  if (href.startsWith('wikilink-ambiguous:')) {
    const rawTarget = href.slice('wikilink-ambiguous:'.length)
    let decoded = rawTarget
    try {
      decoded = decodeURIComponent(rawTarget)
    } catch {
      // Ignore decode errors
    }
    return (
      <span
        className="text-amber-700 underline decoration-dotted dark:text-amber-300"
        title={t('links.ambiguousLinkHint', { title: decoded })}
      >
        {children}
      </span>
    )
  }
  if (isWebHref(href)) {
    return (
      <a href={href} target="_blank" rel="noopener noreferrer" {...rest}>
        {children}
      </a>
    )
  }
  const resolved = resolveAssetUrl ? resolveAssetUrl(href) : href
  if (resolved.startsWith('/api/')) {
    return (
      <a href={resolved} target="_blank" rel="noopener noreferrer" {...rest}>
        {children}
      </a>
    )
  }
  return (
    <Link to={resolved.startsWith('/') ? resolved : `/${resolved}`} {...rest}>
      {children}
    </Link>
  )
}
