import { describe, expect, it } from 'vitest'
import { KanriAdminError } from './api-client'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  shouldWarnInsecureHttpSession,
} from './session-transport'

describe('session transport helpers', () => {
  it('flags non-loopback plain HTTP in insecure contexts only', () => {
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: '198.51.100.10' }, false),
    ).toBe(true)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: 'kanri.lan' }, false),
    ).toBe(true)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: 'localhost' }, false),
    ).toBe(false)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'http:', hostname: '127.0.0.1' }, false),
    ).toBe(false)
    expect(
      isBrowserInsecureForSecureCookie({ protocol: 'https:', hostname: 'console.example.test' }, true),
    ).toBe(false)
  })

  it('hides the warning when backend explicitly allows plain-HTTP compatibility cookies', () => {
    const loc = { protocol: 'http:', hostname: '198.51.100.10' }
    expect(shouldWarnInsecureHttpSession(true, loc, false)).toBe(true)
    expect(shouldWarnInsecureHttpSession(undefined, loc, false)).toBe(true)
    expect(shouldWarnInsecureHttpSession(false, loc, false)).toBe(false)
  })

  it('recognizes post-login 401 auth.unauthenticated as session cookie rejection', () => {
    expect(
      isSessionCookieRejectedError(
        new KanriAdminError(401, 'auth.unauthenticated', 'Authentication is required to access this resource.'),
      ),
    ).toBe(true)
    expect(
      isSessionCookieRejectedError(
        new KanriAdminError(401, 'accounts.invalid_credentials', 'Invalid credentials'),
      ),
    ).toBe(false)
    expect(isSessionCookieRejectedError(new Error('network'))).toBe(false)
  })
})
