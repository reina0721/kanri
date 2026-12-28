export interface AppRailNavItem {
  id:
    | 'home'
    | 'inbox'
    | 'spaces'
    | 'drive'
    | 'bases'
    | 'tasks'
    | 'calendar'
    | 'templates'
    | 'ai'
  href: string
  labelKey: string
  matchPrefixes?: string[]
  exact?: boolean
}

export const APP_RAIL_NAV_ITEMS: readonly AppRailNavItem[] = [
  { id: 'home', href: '/', labelKey: 'shell.rail.home', exact: true },
  { id: 'inbox', href: '/inbox', labelKey: 'shell.rail.inbox' },
  {
    id: 'spaces',
    href: '/spaces',
    labelKey: 'shell.rail.spaces',
    matchPrefixes: ['/spaces', '/s/'],
  },
  { id: 'drive', href: '/drive', labelKey: 'shell.rail.drive' },
  { id: 'bases', href: '/bases', labelKey: 'shell.rail.bases' },
  { id: 'tasks', href: '/tasks', labelKey: 'shell.rail.tasks' },
  { id: 'calendar', href: '/calendar', labelKey: 'shell.rail.calendar' },
  { id: 'templates', href: '/templates', labelKey: 'shell.rail.templates' },
  { id: 'ai', href: '/ai', labelKey: 'shell.rail.ai' },
] as const

export const WORKSPACE_STATIC_ROUTES: readonly string[] = [
  '/',
  '/inbox',
  '/spaces',
  '/drive',
  '/bases',
  '/tasks',
  '/calendar',
  '/templates',
  '/ai',
  '/recent',
  '/shares',
  '/tags',
  '/settings',
] as const

export function isRailItemActive(pathname: string, item: AppRailNavItem): boolean {
  const clean = pathname === '/' ? '/' : pathname.replace(/\/+$/, '')
  if (item.exact) {
    return clean === item.href
  }
  if (item.matchPrefixes && item.matchPrefixes.length > 0) {
    return item.matchPrefixes.some((prefix) => {
      if (prefix.endsWith('/')) return clean.startsWith(prefix)
      return clean === prefix || clean.startsWith(`${prefix}/`)
    })
  }
  return clean === item.href || clean.startsWith(`${item.href}/`)
}
