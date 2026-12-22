import { describe, expect, it } from 'vitest'
import {
  buildRedirectFromLocation,
  isAuthRoutePath,
  resolvePostSignInNavigation,
  sanitizeConsoleRedirect,
} from './auth-redirect'

describe('auth-redirect helpers', () => {
  it('identifies auth route paths including trailing slashes and subpaths', () => {
    expect(isAuthRoutePath('/sign-in')).toBe(true)
    expect(isAuthRoutePath('/sign-in/')).toBe(true)
    expect(isAuthRoutePath('/sign-in?redirect=%2Fusers')).toBe(true)
    expect(isAuthRoutePath('/setup')).toBe(true)
    expect(isAuthRoutePath('/bootstrap')).toBe(true)
    expect(isAuthRoutePath('/users')).toBe(false)
    expect(isAuthRoutePath('/')).toBe(false)
    expect(isAuthRoutePath('')).toBe(false)
  })

  it('rejects recursive sign-in redirects, auth routes, bare root, and external URLs', () => {
    expect(
      sanitizeConsoleRedirect(
        '/sign-in?redirect=%2Fsign-in%3Fredirect%3D%252Fsign-in',
      ),
    ).toBeUndefined()
    expect(sanitizeConsoleRedirect('/sign-in')).toBeUndefined()
    expect(sanitizeConsoleRedirect('/setup')).toBeUndefined()
    expect(sanitizeConsoleRedirect('/bootstrap')).toBeUndefined()
    expect(sanitizeConsoleRedirect('/')).toBeUndefined()
    expect(sanitizeConsoleRedirect('//evil.example/users')).toBeUndefined()
    expect(sanitizeConsoleRedirect('https://evil.example/users')).toBeUndefined()
    expect(sanitizeConsoleRedirect('/\\evil.example')).toBeUndefined()
    expect(sanitizeConsoleRedirect(123)).toBeUndefined()
  })

  it('preserves valid protected paths with query strings and hashes', () => {
    expect(sanitizeConsoleRedirect('/users')).toBe('/users')
    expect(sanitizeConsoleRedirect('/users?page=2&sort=asc#top')).toBe(
      '/users?page=2&sort=asc#top',
    )
    expect(buildRedirectFromLocation('/users', '?tab=active', '#list')).toBe(
      '/users?tab=active#list',
    )
    expect(buildRedirectFromLocation('/sign-in', '?redirect=%2Fusers')).toBeUndefined()
    expect(buildRedirectFromLocation('/')).toBeUndefined()
  })

  it('resolves post-sign-in navigation options with parsed search and hash', () => {
    expect(resolvePostSignInNavigation(undefined)).toEqual({ to: '/' })
    expect(
      resolvePostSignInNavigation('/sign-in?redirect=%2Fsign-in%3Fredirect%3D%252Fsign-in'),
    ).toEqual({ to: '/' })
    expect(resolvePostSignInNavigation('/users?page=2&sort=asc#active')).toEqual({
      to: '/users',
      search: { page: '2', sort: 'asc' },
      hash: 'active',
    })
  })
})
