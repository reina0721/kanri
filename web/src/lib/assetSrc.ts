import { API_BASE_URL } from './config'
import { withBasePath } from './routePath'

function isLegacyMutableAssetSrc(src: string): boolean {
  return src.startsWith('/assets/') || src.startsWith('assets/')
}

/**
 * Returns true when `src` targets Kanri's own backend API or same-origin asset path
 * (including cross-origin deployments configured via `VITE_API_BASE_URL`), and false
 * for external third-party URLs, `blob:`, or `data:` URIs.
 */
export function isKanriApiUrl(src?: string): boolean {
  if (!src) return false
  if (src.startsWith('blob:') || src.startsWith('data:')) return false
  if (src.startsWith('/') && !src.startsWith('//')) {
    return true
  }
  if (src.startsWith('assets/')) {
    return true
  }
  try {
    const parsed = new URL(src, typeof location !== 'undefined' ? location.origin : 'http://localhost')
    if (typeof location !== 'undefined' && parsed.origin === location.origin) {
      return true
    }
    if (API_BASE_URL) {
      const apiOrigin = new URL(API_BASE_URL, typeof location !== 'undefined' ? location.origin : 'http://localhost').origin
      if (parsed.origin === apiOrigin) {
        return true
      }
    }
  } catch {
    return false
  }
  return false
}

/**
 * Normalizes a markdown-referenced asset `src` (an uploaded page attachment)
 * to a router-correct URL, applying the configured base path. Non-asset
 * sources (external URLs, data URIs) are returned unchanged.
 */
export function normalizeAssetSrc(src: string): string {
  if (src.startsWith('/assets/') || src.startsWith('/api/')) {
    return withBasePath(src)
  }

  if (src.startsWith('assets/')) {
    return withBasePath(`/${src}`)
  }

  return src
}

/**
 * Normalizes an asset `src`. Legacy mutable `/assets/` paths receive a `?v=`
 * cache-busting param, whereas signed `/api/` preview/download streams keep
 * their canonical URL intact so browser HTTP / ETag caching works and signed
 * query parameters are never mutated.
 */
export function versionAssetSrc(src: string): string {
  const normalized = normalizeAssetSrc(src)

  if (!isLegacyMutableAssetSrc(src)) {
    return normalized
  }

  try {
    const url = new URL(normalized, location.origin)
    if (!url.searchParams.has('v')) {
      url.searchParams.set('v', Date.now().toString())
    }
    return url.toString()
  } catch {
    return normalized
  }
}
