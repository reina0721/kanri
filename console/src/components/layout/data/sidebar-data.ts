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
  UserCog,
  Users,
  Webhook,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { type NavGroup, type NavItem } from '../types'

interface GuardedNavItem {
  item: NavItem
  anyOf?: string[]
}

export function useKanriNavGroups(): NavGroup[] {
  const { t } = useTranslation()
  const permissions = useAuthStore((s) => s.permissions)
  const isSuperAdmin = useAuthStore((s) => s.isSuperAdmin)

  const canSee = (anyOf?: string[]) => {
    if (!anyOf || anyOf.length === 0) return true
    if (isSuperAdmin || permissions.includes('*')) return true
    return anyOf.some((code) => permissions.includes(code))
  }

  const overviewItems: GuardedNavItem[] = [
    { item: { title: t('nav.dashboard'), url: '/', icon: LayoutDashboard } },
    {
      item: { title: t('nav.users'), url: '/users', icon: Users },
      anyOf: ['admin.users.read', 'admin.users.write', 'admin.users.create', 'admin.accounts.moderate'],
    },
    {
      item: { title: t('nav.teams'), url: '/teams', icon: Network },
      anyOf: ['admin.teams.read', 'admin.teams.write'],
    },
    {
      item: { title: t('nav.rbac'), url: '/rbac', icon: KeyRound },
      anyOf: [
        'admin.rbac.read',
        'admin.rbac.write',
        'admin.rbac.roles.read',
        'admin.rbac.permissions.read',
      ],
    },
    {
      item: { title: t('nav.spaces'), url: '/spaces', icon: FolderKanban },
      anyOf: ['admin.spaces.read', 'admin.spaces.write'],
    },
    {
      item: { title: t('nav.acl'), url: '/acl', icon: ShieldCheck },
      anyOf: ['admin.spaces.read', 'admin.spaces.write', 'admin.acl.presets.write'],
    },
    {
      item: { title: t('nav.shares'), url: '/shares', icon: Link2 },
      anyOf: ['admin.spaces.read', 'admin.spaces.write'],
    },
    {
      item: { title: t('nav.governance'), url: '/governance', icon: ClipboardCheck },
      anyOf: ['admin.spaces.read', 'admin.spaces.write'],
    },
    {
      item: { title: t('nav.feedback'), url: '/feedback', icon: MessageSquarePlus },
      anyOf: ['admin.feedback.read', 'admin.feedback.write'],
    },
    {
      item: { title: t('nav.syncClients'), url: '/sync-clients', icon: Laptop },
      anyOf: ['admin.sync.clients.read', 'admin.sync.clients.write'],
    },
  ]

  const securityItems: GuardedNavItem[] = [
    {
      item: { title: t('nav.dlp'), url: '/dlp', icon: ShieldAlert },
      anyOf: ['admin.dlp.read', 'admin.dlp.write'],
    },
    {
      item: { title: t('nav.identity'), url: '/identity', icon: UserCog },
      anyOf: ['admin.identity.read', 'admin.identity.write'],
    },
    {
      item: { title: t('nav.ai'), url: '/ai', icon: Sparkles },
      anyOf: ['admin.ai.read', 'admin.ai.write'],
    },
    {
      item: { title: t('nav.webhooks'), url: '/webhooks', icon: Webhook },
      anyOf: ['admin.webhooks.read', 'admin.webhooks.write'],
    },
    {
      item: { title: t('nav.auditLogs'), url: '/audit-logs', icon: FileText },
      anyOf: ['admin.audit.read'],
    },
    {
      item: { title: t('nav.compliance'), url: '/compliance', icon: Scale },
      anyOf: ['admin.retention.read', 'admin.retention.write'],
    },
    {
      item: { title: t('nav.storage'), url: '/storage', icon: Database },
      anyOf: ['admin.storage.read', 'admin.storage.write', 'admin.jobs.read'],
    },
    {
      item: { title: t('nav.system'), url: '/system', icon: Settings2 },
      anyOf: [
        'admin.runtimeconfig.read',
        'admin.featureflags.read',
        'admin.invitations.read',
        'admin.secrets.read',
        'admin.cluster.read',
        'admin.maintenance.read',
        'admin.system_update.read',
      ],
    },
  ]

  const groups: NavGroup[] = [
    {
      title: t('nav.overview'),
      items: overviewItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
    {
      title: t('nav.security'),
      items: securityItems.filter((g) => canSee(g.anyOf)).map((g) => g.item),
    },
  ]

  return groups.filter((g) => g.items.length > 0)
}

export const sidebarData = {
  navGroups: [
    {
      title: 'Governance',
      items: [
        { title: 'Dashboard', url: '/' as const, icon: LayoutDashboard },
        { title: 'Employees', url: '/users' as const, icon: Users },
        { title: 'Teams', url: '/teams' as const, icon: Network },
        { title: 'RBAC', url: '/rbac' as const, icon: KeyRound },
        { title: 'Spaces', url: '/spaces' as const, icon: FolderKanban },
        { title: 'ACL Center', url: '/acl' as const, icon: ShieldCheck },
        { title: 'Share Links', url: '/shares' as const, icon: Link2 },
        { title: 'Approvals & Locks', url: '/governance' as const, icon: ClipboardCheck },
        { title: 'User Feedback', url: '/feedback' as const, icon: MessageSquarePlus },
        { title: 'Sync Clients', url: '/sync-clients' as const, icon: Laptop },
      ],
    },
    {
      title: 'Security & Ops',
      items: [
        { title: 'DLP Policy Center', url: '/dlp' as const, icon: ShieldAlert },
        { title: 'Identity & SSO', url: '/identity' as const, icon: UserCog },
        { title: 'AI Knowledge Engine', url: '/ai' as const, icon: Sparkles },
        { title: 'Webhooks', url: '/webhooks' as const, icon: Webhook },
        { title: 'Audit Logs', url: '/audit-logs' as const, icon: FileText },
        { title: 'Compliance & Retention', url: '/compliance' as const, icon: Scale },
        { title: 'Storage Topology', url: '/storage' as const, icon: Database },
        { title: 'System Ops', url: '/system' as const, icon: Settings2 },
      ],
    },
  ],
}
