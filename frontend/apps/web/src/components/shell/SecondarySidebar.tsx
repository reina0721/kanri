'use client'

import { Link, usePathname } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import {
  Clock,
  LayoutGrid,
  PanelLeftClose,
  Settings2,
  Share2,
  Tag,
  Trash2,
} from 'lucide-react'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Separator } from '@/components/ui/separator'
import { SpaceSwitcher } from './SpaceSwitcher'
import { UnifiedCreateMenu } from './UnifiedCreateMenu'
import { TreePanel } from './TreePanel'

export function SecondarySidebar({
  onNavigate,
  showCollapseButton = true,
}: {
  onNavigate?: () => void
  showCollapseButton?: boolean
}) {
  const { t } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const setSidebarCollapsed = useWorkspaceUiStore((s) => s.setSidebarCollapsed)

  const quickLinks = [
    ...(activeSpaceId
      ? [
          {
            href: `/s/${activeSpaceId}`,
            label: t('shell.quickLinks.overview'),
            icon: LayoutGrid,
            exact: true,
          },
        ]
      : []),
    { href: '/recent', label: t('shell.quickLinks.recent'), icon: Clock, exact: false },
    { href: '/shares', label: t('shell.quickLinks.shares'), icon: Share2, exact: false },
    { href: '/tags', label: t('shell.quickLinks.tags'), icon: Tag, exact: false },
    ...(activeSpaceId
      ? [
          {
            href: `/s/${activeSpaceId}/trash`,
            label: t('shell.quickLinks.trash'),
            icon: Trash2,
            exact: true,
          },
          {
            href: `/s/${activeSpaceId}/settings`,
            label: t('shell.quickLinks.settings'),
            icon: Settings2,
            exact: true,
          },
        ]
      : []),
  ]

  return (
    <div
      data-testid="secondary-sidebar"
      className="flex h-full w-full min-w-0 max-w-full flex-col overflow-hidden border-r border-sidebar-border bg-sidebar"
    >
      {/* Space Switcher + Collapse Toggle */}
      <div className="flex min-w-0 max-w-full items-center gap-1 overflow-hidden px-2.5 pt-2.5 pb-2">
        <div className="min-w-0 flex-1 overflow-hidden">
          <SpaceSwitcher onSelect={onNavigate} />
        </div>
        {showCollapseButton && (
          <button
            type="button"
            onClick={() => setSidebarCollapsed(true)}
            title={t('shell.rail.collapseSidebar')}
            aria-label={t('shell.rail.collapseSidebar')}
            className="flex size-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
          >
            <PanelLeftClose className="size-4" />
          </button>
        )}
      </div>

      {/* Unified Create Menu */}
      <div className="min-w-0 max-w-full px-2.5 pb-2.5">
        <UnifiedCreateMenu onCreated={onNavigate} />
      </div>

      <ScrollArea className="min-w-0 max-w-full flex-1 overflow-hidden px-2 [&_[data-radix-scroll-area-viewport]>div]:!block [&_[data-radix-scroll-area-viewport]>div]:min-w-0 [&_[data-radix-scroll-area-viewport]>div]:max-w-full">
        {/* Quick Links */}
        <div className="min-w-0 max-w-full space-y-0.5 overflow-hidden pb-2">
          {quickLinks.map((link) => {
            const Icon = link.icon
            const active = link.exact
              ? pathname === link.href
              : pathname === link.href || pathname.startsWith(`${link.href}/`)
            return (
              <Link
                key={link.href}
                href={link.href}
                prefetch={true}
                onClick={onNavigate}
                className={cn(
                  'flex min-w-0 max-w-full items-center gap-2 overflow-hidden rounded-lg px-2.5 py-1.5 text-sm transition-[transform,background-color,color] duration-150 ease-out active:scale-[0.96]',
                  active
                    ? 'bg-primary/10 font-medium text-primary'
                    : 'text-sidebar-foreground hover:bg-sidebar-accent',
                )}
              >
                <Icon
                  className={cn(
                    'size-4 shrink-0 transition-colors duration-150',
                    active ? 'text-primary' : 'text-muted-foreground',
                  )}
                />
                <span className="block min-w-0 flex-1 truncate">{link.label}</span>
              </Link>
            )
          })}
        </div>

        <Separator className="my-2 bg-sidebar-border" />

        {/* Recursive Space Directory Tree */}
        <div className="min-w-0 max-w-full overflow-hidden pb-6">
          <TreePanel onNavigate={onNavigate} />
        </div>
      </ScrollArea>
    </div>
  )
}
