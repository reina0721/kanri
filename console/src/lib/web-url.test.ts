import { afterEach, describe, expect, it } from 'vitest'
import { resolveWebWorkspaceUrl } from './web-url'

describe('resolveWebWorkspaceUrl', () => {
  afterEach(() => {
    document.querySelector('meta[name="kanri-web-url"]')?.remove()
  })

  it('prefers deployment-injected <meta name="kanri-web-url"> over publicBaseUrl', () => {
    const meta = document.createElement('meta')
    meta.name = 'kanri-web-url'
    meta.content = 'https://docs.example.com'
    document.head.appendChild(meta)

    expect(resolveWebWorkspaceUrl('https://other.example.com')).toBe('https://docs.example.com')
  })

  it('uses site publicBaseUrl when no meta override exists', () => {
    expect(resolveWebWorkspaceUrl('https://wiki.acme.internal')).toBe('https://wiki.acme.internal')
  })

  it('falls back to current hostname on port 5173 when unconfigured', () => {
    const expected = `${window.location.protocol}//${window.location.hostname}:5173`
    expect(resolveWebWorkspaceUrl('')).toBe(expected)
    expect(resolveWebWorkspaceUrl(undefined)).toBe(expected)
  })
})
