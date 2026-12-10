import { KanriApiError } from '@/lib/api/client'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  shouldWarnInsecureHttpSession,
} from '@/lib/sessionTransport'
import { describe, expect, it } from 'vitest'

describe('web session transport helpers', () => {
  it('flags non-loopback plain HTTP in insecure contexts only', () => {
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: '198.51.100.10' }, false),
    ).toBe(true)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: 'localhost' }, false),
    ).toBe(false)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'https:', hostname: 'kanri.example.test' }, true),
    ).toBe(false)
  })

  it('disables the warning when backend enables plain-HTTP compatibility mode', () => {
    const loc = { protocol: 'http:', hostname: '198.51.100.10' }
    expect(shouldWarnInsecureHttpSession(true, loc, false)).toBe(true)
    expect(shouldWarnInsecureHttpSession(false, loc, false)).toBe(false)
  })

  it('identifies post-login 401 auth.unauthenticated as rejected session cookie', () => {
    expect(
      isSessionCookieRejectedError(
        new KanriApiError(401, 'auth.unauthenticated', 'Authentication is required to access this resource.'),
      ),
    ).toBe(true)
    expect(
      isSessionCookieRejectedError(
        new KanriApiError(401, 'accounts.invalid_credentials', 'Invalid credentials'),
      ),
    ).toBe(false)
  })
})
