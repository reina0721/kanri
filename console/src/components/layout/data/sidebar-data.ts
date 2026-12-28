import {
  ClipboardCheck,
  Database,
  FileText,
  FolderKanban,
  KeyRound,
  Laptop,
  LayoutDashboard,
  Link2,
  MessageSquarePlus,
  Network,
  Scale,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
  UserCog,
  Users,
  Webhook,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { type NavGroup, type NavItem } from '../types'

interface GuardedNavItem {
  item: NavItem
  anyOf?: readonly string[]
}

const ROUTE_PERMISSIONS: Readonly<Record<string, readonly string[]>> = {
  '/users': ['admin.users.read', 'admin.users.write', 'admin.users.create', 'admin.accounts.moderate'],
  '/teams': ['admin.teams.read', 'admin.teams.write'],
  '/rbac': [
    'admin.rbac.read',
    'admin.rbac.write',
    'admin.rbac.roles.read',
    'admin.rbac.permissions.read',
  ],
  '/identity': ['admin.identity.read', 'admin.identity.write'],
  '/spaces': ['admin.spaces.read', 'admin.spaces.write'],
  '/acl': ['admin.spaces.read', 'admin.spaces.write', 'admin.acl.presets.write'],
  '/shares': ['admin.spaces.read', 'admin.spaces.write', 'admin.shares.read', 'admin.shares.write'],
  '/governance': ['admin.spaces.read', 'admin.spaces.write'],
  '/feedback': ['admin.feedback.read', 'admin.feedback.write'],
  '/sync-clients': ['admin.sync.clients.read', 'admin.sync.clients.write'],
  '/dlp': ['admin.dlp.read', 'admin.dlp.write'],
  '/audit-logs': ['admin.audit.read'],
  '/compliance': ['admin.retention.read', 'admin.retention.write', 'admin.dlp.read', 'admin.dlp.write'],
  '/ai': ['admin.ai.read', 'admin.ai.write'],
  '/webhooks': ['admin.webhooks.read', 'admin.webhooks.write'],
  '/storage': ['admin.storage.read', 'admin.storage.write', 'admin.jobs.read'],
  '/diagnostics': [
    'admin.diagnostics.read',
    'admin.diagnostics.logs.level',
    'admin.diagnostics.exec',
  ],
  '/system': [
    'admin.runtimeconfig.read',
    'admin.featureflags.read',
    'admin.invitations.read',
    'admin.secrets.read',
    'admin.cluster.read',
    'admin.maintenance.read',
    'admin.system_update.read',
  ],
}

export function hasRouteAccess(
  pathname: string,
  permissions: readonly string[],
  isSuperAdmin: boolean,
): boolean {
  const normalized = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname
  const required = ROUTE_PERMISSIONS[normalized]
  if (!required || required.length === 0) return true
  if (isSuperAdmin || permissions.includes('*')) return true
  return required.some((code) => permissions.includes(code))
}

export function useKanriNavGroups(): NavGroup[] {
  const { t } = useTranslation()
  const permissions = useAuthStore((s) => s.permissions)
  const isSuperAdmin = useAuthStore((s) => s.isSuperAdmin)

  const canSee = (anyOf?: readonly string[]) => {
    if (!anyOf || anyOf.length === 0) return true
    if (isSuperAdmin || permissions.includes('*')) return true
    return anyOf.some((code) => permissions.includes(code))
  }

  const directoryItems: GuardedNavItem[] = [
    { item: { title: t('nav.dashboard'), url: '/', icon: LayoutDashboard } },
    {
      item: { title: t('nav.users'), url: '/users', icon: Users },
      anyOf: ROUTE_PERMISSIONS['/users'],
    },
    {
      item: { title: t('nav.teams'), url: '/teams', icon: Network },
      anyOf: ROUTE_PERMISSIONS['/teams'],
    },
    {
      item: { title: t('nav.rbac'), url: '/rbac', icon: KeyRound },
      anyOf: ROUTE_PERMISSIONS['/rbac'],
    },
    {
      item: { title: t('nav.identity'), url: '/identity', icon: UserCog },
      anyOf: ROUTE_PERMISSIONS['/identity'],
    },
  ]

  const contentItems: GuardedNavItem[] = [
    {
      item: { title: t('nav.spaces'), url: '/spaces', icon: FolderKanban },
      anyOf: ROUTE_PERMISSIONS['/spaces'],
    },
    {
      item: { title: t('nav.acl'), url: '/acl', icon: ShieldCheck },
      anyOf: ROUTE_PERMISSIONS['/acl'],
    },
    {
      item: { title: t('nav.shares'), url: '/shares', icon: Link2 },
      anyOf: ROUTE_PERMISSIONS['/shares'],
    },
    {
      item: { title: t('nav.governance'), url: '/governance', icon: ClipboardCheck },
      anyOf: ROUTE_PERMISSIONS['/governance'],
    },
    {
      item: { title: t('nav.feedback'), url: '/feedback', icon: MessageSquarePlus },
      anyOf: ROUTE_PERMISSIONS['/feedback'],
    },
    {
      item: { title: t('nav.syncClients'), url: '/sync-clients', icon: Laptop },
      anyOf: ROUTE_PERMISSIONS['/sync-clients'],
    },
  ]

  const securityItems: GuardedNavItem[] = [
    {
      item: { title: t('nav.dlp'), url: '/dlp', icon: ShieldAlert },
      anyOf: ROUTE_PERMISSIONS['/dlp'],
    },
    {
      item: { title: t('nav.auditLogs'), url: '/audit-logs', icon: FileText },
      anyOf: ROUTE_PERMISSIONS['/audit-logs'],
    },
    {
      item: { title: t('nav.compliance'), url: '/compliance', icon: Scale },
      anyOf: ROUTE_PERMISSIONS['/compliance'],
    },
  ]

  const platformItems: GuardedNavItem[] = [
    {
      item: { title: t('nav.ai'), url: '/ai', icon: Sparkles },
      anyOf: ROUTE_PERMISSIONS['/ai'],
    },
    {
      item: { title: t('nav.webhooks'), url: '/webhooks', icon: Webhook },
      anyOf: ROUTE_PERMISSIONS['/webhooks'],
    },
    {
      item: { title: t('nav.storage'), url: '/storage', icon: Database },
      anyOf: ROUTE_PERMISSIONS['/storage'],
    },
    {
      item: { title: t('nav.diagnostics'), url: '/diagnostics', icon: Terminal },
      anyOf: ROUTE_PERMISSIONS['/diagnostics'],
    },
    {
      item: { title: t('nav.system'), url: '/system', icon: Settings2 },
      anyOf: ROUTE_PERMISSIONS['/system'],
    },
  ]

  const groups: NavGroup[] = [
    {
      title: t('nav.groupDirectory'),
      items: directoryItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
    {
      title: t('nav.groupContent'),
      items: contentItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
    {
      title: t('nav.groupSecurity'),
      items: securityItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
    {
      title: t('nav.groupPlatform'),
      items: platformItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
  ]

  return groups.filter((g) => g.items.length > 0)
}
