import { parseKanriNodeUri } from '@/lib/nodeUri'
import { MarkdownNodeAttachment } from './MarkdownNodeAttachment'
import { Link } from 'react-router'
import type { AnchorHTMLAttributes } from 'react'

type Props = AnchorHTMLAttributes<HTMLAnchorElement> & {
  path?: string
  resolveAssetUrl?: (src: string) => string
}

function isWebHref(href: string): boolean {
  return /^(https?:|mailto:|tel:|\/\/)/i.test(href)
}

export function MarkdownLink({
  href = '',
  children,
  resolveAssetUrl,
  ...rest
}: Props) {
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
  if (href.startsWith('wikilink-notfound:') || href.startsWith('wikilink-ambiguous:')) {
    return (
      <span className="text-muted-foreground underline decoration-dashed" title={href}>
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
