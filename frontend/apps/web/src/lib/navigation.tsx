import {
  forwardRef,
  useMemo,
  type AnchorHTMLAttributes,
  type ReactNode,
} from 'react'
import {
  Link as RouterLink,
  useParams as useTanStackParams,
  useRouter,
  useRouterState,
} from '@tanstack/react-router'

const EXTERNAL_PROTOCOL_RE = /^(?:[a-z][a-z0-9+.-]*:|\/\/)/i

function isExternalHref(href: string): boolean {
  return EXTERNAL_PROTOCOL_RE.test(href) || href.startsWith('#')
}

interface ParsedInternalHref {
  pathname: string
  search?: Record<string, string>
  hash?: string
}

function parseInternalHref(href: string): ParsedInternalHref {
  const hashIndex = href.indexOf('#')
  const beforeHash = hashIndex >= 0 ? href.slice(0, hashIndex) : href
  const hash = hashIndex >= 0 ? href.slice(hashIndex + 1) : undefined

  const queryIndex = beforeHash.indexOf('?')
  const pathname = (queryIndex >= 0 ? beforeHash.slice(0, queryIndex) : beforeHash) || '/'
  const searchStr = queryIndex >= 0 ? beforeHash.slice(queryIndex + 1) : ''

  let search: Record<string, string> | undefined
  if (searchStr) {
    const params = new URLSearchParams(searchStr)
    const record: Record<string, string> = {}
    params.forEach((value, key) => {
      record[key] = value
    })
    if (Object.keys(record).length > 0) {
      search = record
    }
  }

  return {
    pathname,
    ...(search ? { search } : {}),
    ...(hash !== undefined ? { hash } : {}),
  }
}

export interface LinkProps
  extends Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> {
  href: string
  prefetch?: boolean
  replace?: boolean
  children?: ReactNode
}

export const Link = forwardRef<HTMLAnchorElement, LinkProps>(function Link(
  { href, prefetch, replace, target, rel, children, ...rest },
  ref,
) {
  if (!href || isExternalHref(href) || target === '_blank') {
    const safeRel =
      target === '_blank' && !rel ? 'noopener noreferrer' : rel
    return (
      <a ref={ref} href={href} target={target} rel={safeRel} {...rest}>
        {children}
      </a>
    )
  }

  const parsed = parseInternalHref(href)

  return (
    <RouterLink
      ref={ref}
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      to={parsed.pathname as any}
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      search={parsed.search as any}
      hash={parsed.hash}
      preload={prefetch === false ? false : 'intent'}
      replace={replace}
      target={target}
      rel={rel}
      {...rest}
    >
      {children}
    </RouterLink>
  )
})

export interface NavigateOptions {
  scroll?: boolean
}

export interface AppRouter {
  push: (href: string, options?: NavigateOptions) => void
  replace: (href: string, options?: NavigateOptions) => void
  back: () => void
  forward: () => void
  prefetch: (href: string) => void
}

export function useAppRouter(): AppRouter {
  const router = useRouter()

  return useMemo<AppRouter>(
    () => ({
      push(href: string, options?: NavigateOptions) {
        if (isExternalHref(href)) {
          window.location.assign(href)
          return
        }
        const parsed = parseInternalHref(href)
        void router.navigate({
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          to: parsed.pathname as any,
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          search: parsed.search as any,
          hash: parsed.hash,
          replace: false,
          ...(options?.scroll !== undefined ? { resetScroll: options.scroll } : {}),
        })
      },
      replace(href: string, options?: NavigateOptions) {
        if (isExternalHref(href)) {
          window.location.replace(href)
          return
        }
        const parsed = parseInternalHref(href)
        void router.navigate({
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          to: parsed.pathname as any,
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          search: parsed.search as any,
          hash: parsed.hash,
          replace: true,
          ...(options?.scroll !== undefined ? { resetScroll: options.scroll } : {}),
        })
      },
      back() {
        router.history.back()
      },
      forward() {
        router.history.forward()
      },
      prefetch(href: string) {
        if (!href || isExternalHref(href)) return
        const parsed = parseInternalHref(href)
        void router.preloadRoute({
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          to: parsed.pathname as any,
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          search: parsed.search as any,
          hash: parsed.hash,
        }).catch(() => {
          // ignore speculative preload failures
        })
      },
    }),
    [router],
  )
}

export function usePathname(): string {
  return useRouterState({
    select: (state) => state.location.pathname,
  })
}

export function useSearchParams(): URLSearchParams {
  const searchStr = useRouterState({
    select: (state) => state.location.searchStr,
  })
  return useMemo(() => new URLSearchParams(searchStr), [searchStr])
}

export function useParams<T = Record<string, string>>(): T {
  return useTanStackParams({ strict: false } as never) as T
}
