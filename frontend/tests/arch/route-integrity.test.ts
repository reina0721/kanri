import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { APP_RAIL_NAV_ITEMS, WORKSPACE_STATIC_ROUTES } from '../../apps/web/src/config/navigation'
import {
  shouldProxyHttpToBackend,
  shouldProxyWsToBackend,
} from '../../apps/web/server/index'

const WEB_ROOT = path.resolve(import.meta.dirname, '../../apps/web')
const ROUTES_DIR = path.join(WEB_ROOT, 'src', 'routes')
const VITE_CONFIG_PATH = path.join(WEB_ROOT, 'vite.config.ts')
const BFF_SERVER_PATH = path.join(WEB_ROOT, 'server', 'index.ts')

function collectTanStackRoutes(dir: string, segments: string[] = []): Set<string> {
  const routes = new Set<string>()
  if (!fs.existsSync(dir)) return routes

  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      // Pathless layout directories (e.g. _auth, _workspace) do not add URL segments
      const isPathless = entry.name.startsWith('_')
      const nextSegments = isPathless ? segments : [...segments, entry.name]
      for (const r of collectTanStackRoutes(full, nextSegments)) {
        routes.add(r)
      }
      continue
    }

    if (!/\.(tsx|ts)$/.test(entry.name)) continue
    const stem = entry.name.replace(/\.(tsx|ts)$/, '')

    // Root route and layout-only route.tsx files are not leaf page routes
    if (stem === '__root' || stem === 'route') continue

    if (stem === 'index') {
      const routePath = segments.length === 0 ? '/' : `/${segments.join('/')}`
      routes.add(routePath)
      continue
    }

    // Support both nested folders and TanStack dot-separated flat route filenames
    const fileParts = stem
      .split('.')
      .filter((part) => part.length > 0 && part !== 'index' && !part.startsWith('_'))
    const allSegments = [...segments, ...fileParts]
    const routePath = allSegments.length === 0 ? '/' : `/${allSegments.join('/')}`
    routes.add(routePath)
  }

  return routes
}

describe('TanStack Router route & proxy integrity', () => {
  const discoveredRoutes = collectTanStackRoutes(ROUTES_DIR)

  it('verifies root, auth, and workspace layout routes exist under src/routes', () => {
    expect(fs.existsSync(path.join(ROUTES_DIR, '__root.tsx'))).toBe(true)
    expect(fs.existsSync(path.join(ROUTES_DIR, '_auth', 'route.tsx'))).toBe(true)
    expect(fs.existsSync(path.join(ROUTES_DIR, '_workspace', 'route.tsx'))).toBe(true)
  })

  it('verifies every App Rail navigation item resolves to an actual TanStack file route', () => {
    const missing = APP_RAIL_NAV_ITEMS.filter((item) => !discoveredRoutes.has(item.href)).map(
      (item) => `${item.id} -> ${item.href}`,
    )
    expect(missing).toEqual([])
  })

  it('verifies all static workspace, dynamic space/node, auth, and public routes exist', () => {
    const expectedRoutes = [
      ...WORKSPACE_STATIC_ROUTES,
      '/login',
      '/register',
      '/forgot-password',
      '/auth/magic-link',
      '/s/$spaceId',
      '/s/$spaceId/$nodeId',
      '/s/$spaceId/trash',
      '/s/$spaceId/settings',
      '/share/$token',
      '/form/$token',
    ]
    const missing = expectedRoutes.filter((r) => !discoveredRoutes.has(r))
    expect(missing).toEqual([])
  })

  it('verifies vite.config.ts handles /_web/healthz, /api/runtime-env, and proxies /api/, /collab/, /healthz, /readyz', () => {
    expect(fs.existsSync(VITE_CONFIG_PATH)).toBe(true)
    const viteSrc = fs.readFileSync(VITE_CONFIG_PATH, 'utf8')

    expect(viteSrc).toContain('/_web/healthz')
    expect(viteSrc).toContain('/api/runtime-env')
    expect(viteSrc).toContain('ws: true')

    // Extract the proxy pattern key and validate it matches expected backend endpoints
    const proxyKeyMatch = viteSrc.match(/['"](\^\/[^'"]+)['"]\s*:\s*\{/)
    expect(proxyKeyMatch).not.toBeNull()
    const proxyRegex = new RegExp(proxyKeyMatch![1]!)

    expect(proxyRegex.test('/api/v1/spaces')).toBe(true)
    expect(proxyRegex.test('/collab/room-1')).toBe(true)
    expect(proxyRegex.test('/healthz')).toBe(true)
    expect(proxyRegex.test('/readyz')).toBe(true)
    expect(proxyRegex.test('/api/runtime-env')).toBe(false)
    expect(proxyRegex.test('/_web/healthz')).toBe(false)
  })

  it('verifies server/index.ts handles /_web/healthz, /api/runtime-env, and proxies /api/, /collab/, /healthz, /readyz', () => {
    expect(fs.existsSync(BFF_SERVER_PATH)).toBe(true)
    const serverSrc = fs.readFileSync(BFF_SERVER_PATH, 'utf8')

    expect(serverSrc).toContain('/_web/healthz')
    expect(serverSrc).toContain('/api/runtime-env')

    expect(shouldProxyHttpToBackend('/api/v1/spaces')).toBe(true)
    expect(shouldProxyHttpToBackend('/healthz')).toBe(true)
    expect(shouldProxyHttpToBackend('/readyz')).toBe(true)
    expect(shouldProxyHttpToBackend('/api/runtime-env')).toBe(false)

    expect(shouldProxyWsToBackend('/api/v1/ws')).toBe(true)
    expect(shouldProxyWsToBackend('/collab/doc-1')).toBe(true)
  })
})
