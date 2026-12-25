import ScrollableContainer from '@/components/ScrollableContainer'
import { usePendingApprovalsCount } from '@/features/approvals/usePendingApprovalsCount'
import { hasCapability } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useNotificationsStore } from '@/stores/notifications'
import { useSidebarStore } from '@/stores/sidebar'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { cn } from '@/lib/utils'
import {
  Calendar,
  CheckSquare,
  Clock,
  FolderClosed,
  FolderTree,
  History,
  Home,
  Inbox,
  LayoutTemplate,
  Search,
  Share2,
  Sparkles,
  Star,
  Table2,
  Tag,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate } from 'react-router'
import { FavoritesPanel } from './FavoritesPanel'
import { SearchPanel } from './SearchPanel'
import { SpaceSwitcher } from './SpaceSwitcher'
import { TreePanel } from './TreePanel'

export default function Sidebar() {
  const { t } = useTranslation('kanri')
  const sidebarMode = useSidebarStore((s) => s.sidebarMode)
  const setSidebarMode = useSidebarStore((s) => s.setSidebarMode)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const activeSpace = useSpacesStore(
    (s) => s.spaces.find((sp) => sp.spaceId === s.activeSpaceId) ?? null,
  )
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openApprovals = useDrawersStore((s) => s.openApprovals)
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)
  const pendingApprovalsCount = usePendingApprovalsCount()
  const unreadNotifications = useNotificationsStore((s) => s.unreadCount)
  const location = useLocation()
  const navigate = useNavigate()
  const inboxCount = unreadNotifications + pendingApprovalsCount

  const quickNavItems = [
    { id: 'home', to: '/', label: t('feishu.rail.home'), icon: Home, active: location.pathname === '/' },
    {
      id: 'inbox',
      to: '/inbox',
      label: t('feishu.rail.inbox'),
      icon: Inbox,
      active: location.pathname.startsWith('/inbox'),
      badge: inboxCount > 0 ? (inboxCount > 99 ? '99+' : String(inboxCount)) : undefined,
    },
    { id: 'tasks', to: '/tasks', label: t('feishu.rail.tasks'), icon: CheckSquare, active: location.pathname.startsWith('/tasks') },
    { id: 'calendar', to: '/calendar', label: t('feishu.rail.calendar'), icon: Calendar, active: location.pathname.startsWith('/calendar') },
    { id: 'drive', to: '/drive', label: t('feishu.rail.drive'), icon: FolderClosed, active: location.pathname.startsWith('/drive') },
    { id: 'bases', to: '/bases', label: t('feishu.rail.bases'), icon: Table2, active: location.pathname.startsWith('/bases') },
    { id: 'ai', to: '/ai', label: t('feishu.rail.aiMcp'), icon: Sparkles, active: location.pathname.startsWith('/ai') },
    { id: 'templates', to: '/templates', label: t('feishu.rail.templates'), icon: LayoutTemplate, active: location.pathname.startsWith('/templates') },
  ]

  const tabs = [
    { id: 'tree', label: t('nav.tree'), icon: FolderTree },
    { id: 'search', label: t('nav.search'), icon: Search },
    { id: 'favorites', label: t('nav.favorites'), icon: Star },
  ]

  const currentTab = tabs.some((tab) => tab.id === sidebarMode) ? sidebarMode : 'tree'

  return (
    <aside data-testid="sidebar" id="sidebar" className="sidebar">
      <div className="sidebar__inner flex h-full flex-col">
        <nav aria-label={t('feishu.rail.ariaLabel')} data-testid="unified-workspace-nav" className="space-y-0.5 border-b px-2 py-2">
          {quickNavItems.map((item) => {
            const Icon = item.icon
            return (
              <Link
                key={item.id}
                to={item.to}
                data-testid={`rail-item-${item.id}`}
                aria-current={item.active ? 'page' : undefined}
                className={cn(
                  'flex items-center justify-between gap-2 rounded-md px-2 py-1.5 text-xs font-medium transition-colors',
                  item.active
                    ? 'bg-primary/12 text-primary'
                    : 'text-muted-foreground hover:bg-muted-surface hover:text-foreground',
                )}
              >
                <span className="flex min-w-0 items-center gap-2">
                  <Icon className="size-3.5 shrink-0" />
                  <span className="truncate">{item.label}</span>
                </span>
                {item.badge && (
                  <span
                    data-testid={`rail-badge-${item.id}`}
                    className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 text-[10px] font-semibold leading-none text-destructive-foreground"
                  >
                    {item.badge}
                  </span>
                )}
              </Link>
            )
          })}
        </nav>

        <SpaceSwitcher />

        <div className="sidebar__tabs">
          <div className="sidebar__tabs-list">
            {tabs.map((tab) => {
              const Icon = tab.icon
              return (
                <button
                  key={tab.id}
                  type="button"
                  data-testid={`sidebar-${tab.id}-tab-button`}
                  onClick={() => setSidebarMode(tab.id)}
                  className={`sidebar__tab-button ${
                    currentTab === tab.id
                      ? 'sidebar__tab-button--active'
                      : 'sidebar__tab-button--inactive'
                  }`}
                >
                  <Icon className="size-3.5 shrink-0" />
                  <span className="truncate">{tab.label}</span>
                </button>
              )
            })}
          </div>
        </div>

        <div className="sidebar__content flex-1 overflow-hidden">
          <ScrollableContainer hidden={currentTab !== 'tree'}>
            <TreePanel />
          </ScrollableContainer>
          <ScrollableContainer hidden={currentTab !== 'search'}>
            <SearchPanel />
          </ScrollableContainer>
          <ScrollableContainer hidden={currentTab !== 'favorites'}>
            <FavoritesPanel />
          </ScrollableContainer>
        </div>

        <div className="grid grid-cols-3 gap-0.5 border-t px-1.5 py-1.5">
          <button
            type="button"
            onClick={() => navigate('/recent')}
            className="flex min-w-0 items-center justify-center gap-1 rounded-md px-1 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
            title={t('nav.recent')}
            data-testid="sidebar-recent-btn"
          >
            <Clock className="size-3.5 shrink-0" />
            <span className="truncate">{t('nav.recent')}</span>
          </button>
          <button
            type="button"
            onClick={() => navigate('/tags')}
            className="flex min-w-0 items-center justify-center gap-1 rounded-md px-1 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
            title={t('nav.tags')}
            data-testid="sidebar-tags-btn"
          >
            <Tag className="size-3.5 shrink-0" />
            <span className="truncate">{t('nav.tags')}</span>
          </button>
          <button
            type="button"
            onClick={() => navigate('/shares')}
            className="flex min-w-0 items-center justify-center gap-1 rounded-md px-1 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
            title={t('nav.shares')}
            data-testid="sidebar-shares-btn"
          >
            <Share2 className="size-3.5 shrink-0" />
            <span className="truncate">{t('nav.shares')}</span>
          </button>
        </div>

        {activeSpaceId && activeSpace && (
          <div className="flex items-center gap-1 border-t px-2 py-2">
            {approvalsEnabled && (
              <button
                type="button"
                onClick={() => openApprovals(activeSpaceId, 'space')}
                className="flex flex-1 items-center justify-center gap-1 rounded-md px-2 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
                data-testid="sidebar-approvals-btn"
              >
                <CheckSquare className="size-3.5 shrink-0" />
                <span className="truncate">{t('nav.approvals')}</span>
                {pendingApprovalsCount > 0 && (
                  <span className="rounded-full bg-primary px-1.5 text-[10px] font-semibold text-primary-foreground">
                    {pendingApprovalsCount > 99 ? '99+' : pendingApprovalsCount}
                  </span>
                )}
              </button>
            )}
            {hasCapability(activeSpace.effectiveCapabilities, 'history_view') && (
              <button
                type="button"
                onClick={() => openHistory(activeSpaceId, null, 'activity')}
                className="flex flex-1 items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
                data-testid="sidebar-activity-btn"
              >
                <History className="size-3.5" />
                <span>{t('nav.activity')}</span>
              </button>
            )}
            {(hasCapability(activeSpace.effectiveCapabilities, 'delete') ||
              hasCapability(activeSpace.effectiveCapabilities, 'history_restore')) && (
              <button
                type="button"
                onClick={() => navigate(`/s/${activeSpaceId}/trash`)}
                className="flex flex-1 items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-xs text-muted-foreground hover:bg-muted-surface hover:text-foreground"
                data-testid="sidebar-trash-btn"
              >
                <Trash2 className="size-3.5" />
                <span>{t('nav.trash')}</span>
              </button>
            )}
          </div>
        )}
      </div>
    </aside>
  )
}
