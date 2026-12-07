import {
  Database,
  FileText,
  FolderKanban,
  KeyRound,
  Laptop,
  LayoutDashboard,
  Network,
  Settings2,
  ShieldCheck,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { type NavGroup } from '../types'

export function useKanriNavGroups(): NavGroup[] {
  const { t } = useTranslation()

  return [
    {
      title: t('nav.overview'),
      items: [
        { title: t('nav.dashboard'), url: '/', icon: LayoutDashboard },
        { title: t('nav.users'), url: '/users', icon: Users },
        { title: t('nav.teams'), url: '/teams', icon: Network },
        { title: t('nav.spaces'), url: '/spaces', icon: FolderKanban },
        { title: t('nav.acl'), url: '/acl', icon: ShieldCheck },
        { title: t('nav.syncClients'), url: '/sync-clients', icon: Laptop },
      ],
    },
    {
      title: t('nav.security'),
      items: [
        { title: t('nav.rbac'), url: '/rbac', icon: KeyRound },
        { title: t('nav.auditLogs'), url: '/audit-logs', icon: FileText },
        { title: t('nav.storage'), url: '/storage', icon: Database },
        { title: t('nav.system'), url: '/system', icon: Settings2 },
      ],
    },
  ]
}

export const sidebarData = {
  navGroups: [
    {
      title: 'Governance',
      items: [
        { title: 'Dashboard', url: '/' as const, icon: LayoutDashboard },
        { title: 'Employees', url: '/users' as const, icon: Users },
        { title: 'Teams', url: '/teams' as const, icon: Network },
        { title: 'Spaces', url: '/spaces' as const, icon: FolderKanban },
        { title: 'ACL Center', url: '/acl' as const, icon: ShieldCheck },
        { title: 'Sync Clients', url: '/sync-clients' as const, icon: Laptop },
      ],
    },
    {
      title: 'Security & Ops',
      items: [
        { title: 'RBAC', url: '/rbac' as const, icon: KeyRound },
        { title: 'Audit Logs', url: '/audit-logs' as const, icon: FileText },
        { title: 'Storage Topology', url: '/storage' as const, icon: Database },
        { title: 'System Ops', url: '/system' as const, icon: Settings2 },
      ],
    },
  ],
}
