const AUTH_ROUTE_PREFIXES = ['/sign-in', '/setup', '/bootstrap'] as const

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f) return true
  }
  return false
}

function normalizePathname(pathname: string): string {
  const trimmed = pathname.trim()
  if (!trimmed) return ''
  const withoutQuery = trimmed.split(/[?#]/, 1)[0] ?? ''
  if (!withoutQuery) return ''
  const collapsed = withoutQuery.replace(/\/+$/, '')
  return collapsed || '/'
}

export function isAuthRoutePath(pathname: string | null | undefined): boolean {
  if (!pathname) return false
  const normalized = normalizePathname(pathname)
  if (!normalized) return false
  return AUTH_ROUTE_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(`${prefix}/`),
  )
}

export function sanitizeConsoleRedirect(raw: unknown): string | undefined {
  if (typeof raw !== 'string') return undefined
  const trimmed = raw.trim()
  if (
    !trimmed ||
    !trimmed.startsWith('/') ||
    trimmed.startsWith('//') ||
    trimmed.includes('\\') ||
    hasControlChar(trimmed)
  ) {
    return undefined
  }
  try {
    const parsed = new URL(trimmed, 'http://localhost')
    if (parsed.origin !== 'http://localhost') return undefined
    if (isAuthRoutePath(parsed.pathname)) return undefined
    const target = `${parsed.pathname}${parsed.search}${parsed.hash}`
    return target === '/' ? undefined : target
  } catch {
    return undefined
  }
}

export function buildRedirectFromLocation(
  pathname: string | null | undefined,
  searchStr?: string,
  hash?: string,
): string | undefined {
  if (!pathname || isAuthRoutePath(pathname)) return undefined
  const normalizedHash = hash ? (hash.startsWith('#') ? hash : `#${hash}`) : ''
  return sanitizeConsoleRedirect(`${pathname}${searchStr || ''}${normalizedHash}`)
}

export interface PostSignInNavigation {
  to: string
  search?: Record<string, string>
  hash?: string
}

export function resolvePostSignInNavigation(
  redirectTo?: string | null,
): PostSignInNavigation {
  const safe = sanitizeConsoleRedirect(redirectTo)
  if (!safe) return { to: '/' }
  try {
    const parsed = new URL(safe, 'http://localhost')
    const searchEntries = Array.from(parsed.searchParams.entries())
    const search =
      searchEntries.length > 0 ? Object.fromEntries(searchEntries) : undefined
    const hash = parsed.hash ? parsed.hash.slice(1) : undefined
    return {
      to: parsed.pathname || '/',
      ...(search ? { search } : {}),
      ...(hash ? { hash } : {}),
    }
  } catch {
    return { to: '/' }
  }
}
