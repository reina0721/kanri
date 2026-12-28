'use client'

import type { TFunction } from 'i18next'
import { stripSuiteExtension } from '@/components/shell/FileSuiteIcon'

export type SystemRouteId =
  | 'home'
  | 'inbox'
  | 'spaces'
  | 'drive'
  | 'bases'
  | 'tasks'
  | 'calendar'
  | 'templates'
  | 'ai'
  | 'recent'
  | 'shares'
  | 'tags'
  | 'settings'

export type WorkspaceTabKind =
  | 'system'
  | 'space'
  | 'space-settings'
  | 'space-trash'
  | 'node'

export interface ParsedWorkspaceRoute {
  canonicalPath: string
  tabId: string
  kind: WorkspaceTabKind
  systemRouteId?: SystemRouteId
  spaceId?: string
  nodeId?: string
}

export const SYSTEM_ROUTE_LABEL_KEYS: Record<SystemRouteId, string> = {
  home: 'shell.rail.home',
  inbox: 'shell.rail.inbox',
  spaces: 'shell.rail.spaces',
  drive: 'shell.rail.drive',
  bases: 'shell.rail.bases',
  tasks: 'shell.rail.tasks',
  calendar: 'shell.rail.calendar',
  templates: 'shell.rail.templates',
  ai: 'shell.rail.ai',
  recent: 'shell.quickLinks.recent',
  shares: 'shell.quickLinks.shares',
  tags: 'shell.quickLinks.tags',
  settings: 'shell.rail.settings',
}

const SYSTEM_PATH_TO_ID: Record<string, SystemRouteId> = {
  '/': 'home',
  '/inbox': 'inbox',
  '/spaces': 'spaces',
  '/drive': 'drive',
  '/bases': 'bases',
  '/tasks': 'tasks',
  '/calendar': 'calendar',
  '/templates': 'templates',
  '/ai': 'ai',
  '/recent': 'recent',
  '/shares': 'shares',
  '/tags': 'tags',
  '/settings': 'settings',
}

const NON_WORKSPACE_PREFIXES = [
  '/login',
  '/register',
  '/forgot-password',
  '/auth',
  '/share',
  '/form',
  '/api',
  '/healthz',
  '/readyz',
  '/_next',
]

/**
 * Strips origin, query string, hash, duplicate slashes, and trailing slashes
 * so `/` / `//` / `/?foo=1` / `/#bar` all normalize identically to `/`.
 */
export function normalizeWorkspacePath(rawHref: string): string {
  const trimmed = (rawHref || '').trim()
  if (!trimmed) return '/'

  let path = trimmed
  if (/^https?:\/\//i.test(path)) {
    try {
      path = new URL(path).pathname
    } catch {
      return '/'
    }
  } else {
    const hashIdx = path.indexOf('#')
    if (hashIdx >= 0) path = path.slice(0, hashIdx)
    const queryIdx = path.indexOf('?')
    if (queryIdx >= 0) path = path.slice(0, queryIdx)
  }

  if (!path.startsWith('/')) {
    path = `/${path}`
  }
  path = path.replace(/\/{2,}/g, '/')
  if (path.length > 1 && path.endsWith('/')) {
    path = path.replace(/\/+$/, '')
  }
  return path || '/'
}

export function isWorkspaceTrackablePath(rawHref: string): boolean {
  const path = normalizeWorkspacePath(rawHref)
  for (const prefix of NON_WORKSPACE_PREFIXES) {
    if (path === prefix || path.startsWith(`${prefix}/`)) {
      return false
    }
  }
  if (path in SYSTEM_PATH_TO_ID) return true
  if (path.startsWith('/s/')) {
    const segs = path.split('/').filter(Boolean)
    return segs.length >= 2 && segs[0] === 's' && Boolean(segs[1])
  }
  // Sub-paths under system routes (e.g. /settings/security) map to their parent system tab
  for (const sysPath of Object.keys(SYSTEM_PATH_TO_ID)) {
    if (sysPath !== '/' && path.startsWith(`${sysPath}/`)) {
      return true
    }
  }
  return false
}

export function parseWorkspaceRoute(rawHref: string): ParsedWorkspaceRoute | null {
  if (!isWorkspaceTrackablePath(rawHref)) return null
  const path = normalizeWorkspacePath(rawHref)

  if (path in SYSTEM_PATH_TO_ID) {
    const sysId = SYSTEM_PATH_TO_ID[path]!
    return {
      canonicalPath: path,
      tabId: `tab:${path}`,
      kind: 'system',
      systemRouteId: sysId,
    }
  }

  // Handle sub-routes under static system routes (e.g. /settings/*)
  for (const [sysPath, sysId] of Object.entries(SYSTEM_PATH_TO_ID)) {
    if (sysPath !== '/' && path.startsWith(`${sysPath}/`)) {
      return {
        canonicalPath: sysPath,
        tabId: `tab:${sysPath}`,
        kind: 'system',
        systemRouteId: sysId,
      }
    }
  }

  if (path.startsWith('/s/')) {
    const segs = path.split('/').filter(Boolean)
    const spaceId = decodeURIComponent(segs[1] || '')
    if (!spaceId) return null

    if (segs.length === 2) {
      const canonical = `/s/${encodeURIComponent(spaceId)}`
      return {
        canonicalPath: canonical,
        tabId: `tab:space:${spaceId}`,
        kind: 'space',
        spaceId,
      }
    }

    const third = decodeURIComponent(segs[2] || '')
    if (third === 'settings') {
      const canonical = `/s/${encodeURIComponent(spaceId)}/settings`
      return {
        canonicalPath: canonical,
        tabId: `tab:space-settings:${spaceId}`,
        kind: 'space-settings',
        spaceId,
      }
    }

    if (third === 'trash') {
      const canonical = `/s/${encodeURIComponent(spaceId)}/trash`
      return {
        canonicalPath: canonical,
        tabId: `tab:space-trash:${spaceId}`,
        kind: 'space-trash',
        spaceId,
      }
    }

    const nodeId = third
    const canonical = `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`
    return {
      canonicalPath: canonical,
      tabId: `tab:node:${spaceId}:${nodeId}`,
      kind: 'node',
      spaceId,
      nodeId,
    }
  }

  return null
}

/**
 * Dynamically resolves a live localized display label for any tab so switching
 * i18n languages NEVER leaves system tabs frozen in a previous language.
 */
export function resolveTabDisplayTitle(
  tab: {
    kind: WorkspaceTabKind
    systemRouteId?: SystemRouteId
    title?: string
    spaceName?: string
    nodeName?: string
  },
  t: TFunction,
): string {
  if (tab.kind === 'system' && tab.systemRouteId) {
    const key = SYSTEM_ROUTE_LABEL_KEYS[tab.systemRouteId]
    return t(key)
  }

  if (tab.kind === 'space-settings') {
    const base = tab.spaceName?.trim() || t('shellPower.tabs.spaceFallback')
    return `${base} · ${t('shellPower.tabs.spaceSettingsSuffix')}`
  }

  if (tab.kind === 'space-trash') {
    const base = tab.spaceName?.trim() || t('shellPower.tabs.spaceFallback')
    return `${base} · ${t('shellPower.tabs.spaceTrashSuffix')}`
  }

  if (tab.kind === 'space') {
    return tab.spaceName?.trim() || tab.title?.trim() || t('shellPower.tabs.spaceFallback')
  }

  if (tab.kind === 'node') {
    const raw = tab.nodeName?.trim() || tab.title?.trim()
    return raw ? stripSuiteExtension(raw) : t('shellPower.tabs.nodeFallback')
  }

  return tab.title?.trim() || t('shell.rail.home')
}
