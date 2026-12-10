import { KanriAdminError } from './api-client'

export interface BrowserLocationLike {
  protocol: string
  hostname: string
}

export function isLoopbackHostname(hostname: string): boolean {
  const host = hostname.trim().toLowerCase()
  return host === 'localhost' || host === '127.0.0.1' || host === '[::1]' || host === '::1'
}

export function isBrowserInsecureForSecureCookie(
  loc?: BrowserLocationLike,
  secureContext?: boolean,
): boolean {
  if (typeof window === 'undefined' && !loc) return false
  const isSecure = secureContext ?? (typeof window !== 'undefined' ? window.isSecureContext : true)
  if (isSecure) return false
  const target = loc ?? window.location
  if (target.protocol !== 'http:') return false
  return !isLoopbackHostname(target.hostname)
}

export function shouldWarnInsecureHttpSession(
  sessionCookieSecure?: boolean,
  loc?: BrowserLocationLike,
  secureContext?: boolean,
): boolean {
  if (sessionCookieSecure === false) return false
  return isBrowserInsecureForSecureCookie(loc, secureContext)
}

export function isSessionCookieRejectedError(err: unknown): boolean {
  return err instanceof KanriAdminError && err.status === 401 && err.code === 'auth.unauthenticated'
}
