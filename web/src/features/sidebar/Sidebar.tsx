import ScrollableContainer from '@/components/ScrollableContainer'
import { hasCapability } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useSidebarStore } from '@/stores/sidebar'
import { useSpacesStore } from '@/stores/spaces'
import { FolderTree, History, Search, Star, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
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
  const navigate = useNavigate()

  const tabs = [
    { id: 'tree', label: t('nav.tree'), icon: FolderTree },
    { id: 'search', label: t('nav.search'), icon: Search },
    { id: 'favorites', label: t('nav.favorites'), icon: Star },
  ]

  const currentTab = tabs.some((tab) => tab.id === sidebarMode) ? sidebarMode : 'tree'

  return (
    <aside data-testid="sidebar" id="sidebar" className="sidebar">
      <div className="sidebar__inner flex h-full flex-col">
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

        {activeSpaceId && activeSpace && (
          <div className="flex items-center gap-1 border-t px-2 py-2">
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
