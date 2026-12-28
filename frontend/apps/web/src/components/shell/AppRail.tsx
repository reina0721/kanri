'use client'

import { m } from 'motion/react'
import { Link, useAppRouter as useRouter, usePathname } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import {
  Bell,
  BookOpenCheck,
  Calendar,
  Check,
  CheckSquare,
  ExternalLink,
  FolderKanban,
  Globe,
  HardDrive,
  Home,
  Inbox,
  LayoutTemplate,
  LogOut,
  MessageSquarePlus,
  Monitor,
  Moon,
  Search,
  Settings,
  Shield,
  Sparkles,
  Sun,
  Table2,
} from 'lucide-react'
import { APP_RAIL_NAV_ITEMS, isRailItemActive, type AppRailNavItem } from '@/config/navigation'
import { SUPPORTED_LOCALES, switchLocale } from '@/i18n'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore, type ThemeMode } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { NavigationProgressBar } from './NavigationProgressBar'

const RAIL_PILL_SPRING = {
  type: 'spring' as const,
  stiffness: 520,
  damping: 38,
  mass: 0.7,
}

const RAIL_ICONS: Record<AppRailNavItem['id'], React.ComponentType<{ className?: string }>> = {
  home: Home,
  inbox: Inbox,
  spaces: FolderKanban,
  drive: HardDrive,
  bases: Table2,
  tasks: CheckSquare,
  calendar: Calendar,
  templates: LayoutTemplate,
  ai: Sparkles,
}

export function AppRail({ onNavigate }: { onNavigate?: () => void }) {
  const { t, i18n } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const router = useRouter()
  const { profile, siteConfig, consoleUrl, isAdmin, logout } = useBootstrap()

  const unreadNotifications = useWorkspaceUiStore((s) => s.unreadNotifications)
  const setCommandPaletteOpen = useWorkspaceUiStore((s) => s.setCommandPaletteOpen)
  const setNotificationsOpen = useWorkspaceUiStore((s) => s.setNotificationsOpen)
  const openFeedback = useWorkspaceUiStore((s) => s.openFeedback)
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)

  const feedbackEnabled = Boolean(siteConfig.feedback.enabled || siteConfig.features.feedbackEnabled)
  const brandName = siteConfig.siteName?.trim() || t('brand')
  const displayName = profile?.nickname || profile?.username || profile?.email || 'User'
  const initials = displayName.slice(0, 2).toUpperCase()

  const handleLogout = async () => {
    await logout()
    router.replace('/login')
  }

  return (
    <>
      <NavigationProgressBar />
      <aside
        aria-label={t('feishu.rail.ariaLabel')}
        data-testid="app-rail"
        className="flex h-full w-14 shrink-0 flex-col items-center justify-between border-r border-sidebar-border bg-sidebar py-2.5 select-none"
      >
        {/* Top section: Brand, Search, Main nav */}
        <div className="flex flex-col items-center gap-1.5">
          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                href="/"
                prefetch={true}
                onClick={onNavigate}
                className="mb-1 flex size-9 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-xs transition-[transform,box-shadow] duration-150 ease-out hover:scale-[1.04] active:scale-[0.96]"
                aria-label={brandName}
              >
                <BookOpenCheck className="size-4.5" />
              </Link>
            </TooltipTrigger>
            <TooltipContent side="right">{brandName}</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                onClick={() => setCommandPaletteOpen(true)}
                data-testid="rail-search-btn"
                aria-label={t('shell.rail.search')}
                className="flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-sidebar-accent-foreground active:scale-[0.96] cursor-pointer"
              >
                <Search className="size-4.5" />
              </button>
            </TooltipTrigger>
            <TooltipContent side="right">{t('shell.rail.search')} (⌘K)</TooltipContent>
          </Tooltip>

          <div className="my-1 h-px w-6 bg-sidebar-border" />

          <nav className="flex flex-col items-center gap-1">
            {APP_RAIL_NAV_ITEMS.map((item) => {
              const Icon = RAIL_ICONS[item.id]
              const active = isRailItemActive(pathname, item)
              const label = t(item.labelKey)
              return (
                <Tooltip key={item.id}>
                  <TooltipTrigger asChild>
                    <Link
                      href={item.href}
                      prefetch={true}
                      onClick={onNavigate}
                      data-testid={`rail-nav-${item.id}`}
                      data-active={active ? 'true' : 'false'}
                      aria-current={active ? 'page' : undefined}
                      aria-label={label}
                      className={cn(
                        'relative flex size-9 items-center justify-center rounded-lg transition-[transform,background-color,color] duration-150 ease-out active:scale-[0.96]',
                        active
                          ? 'bg-primary/12 text-primary shadow-2xs'
                          : 'text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground',
                      )}
                    >
                      {active && (
                        <m.span
                          layoutId="rail-active-pill"
                          aria-hidden="true"
                          transition={RAIL_PILL_SPRING}
                          className="absolute -left-2.5 h-5 w-1 rounded-r-full bg-primary"
                        />
                      )}
                      <Icon className="size-4.5" />
                      {item.id === 'inbox' && unreadNotifications > 0 && (
                        <span className="tabular-nums absolute right-0.5 top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 text-[10px] font-semibold text-destructive-foreground">
                          {unreadNotifications > 99 ? '99+' : unreadNotifications}
                        </span>
                      )}
                    </Link>
                  </TooltipTrigger>
                  <TooltipContent side="right">{label}</TooltipContent>
                </Tooltip>
              )
            })}
          </nav>
        </div>

        {/* Bottom section: Feedback, Notifications, Console, Settings, Avatar */}
        <div className="flex flex-col items-center gap-1.5">
          {feedbackEnabled && (
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={() => openFeedback('submit')}
                  data-testid="rail-feedback-btn"
                  aria-label={t('shell.rail.feedback')}
                  className="flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-sidebar-accent-foreground active:scale-[0.96] cursor-pointer"
                >
                  <MessageSquarePlus className="size-4.5" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="right">{t('shell.rail.feedback')}</TooltipContent>
            </Tooltip>
          )}

          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                onClick={() => setNotificationsOpen(true)}
                data-testid="rail-notifications-btn"
                aria-label={t('shell.rail.notifications')}
                className="relative flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-sidebar-accent-foreground active:scale-[0.96] cursor-pointer"
              >
                <Bell className="size-4.5" />
                {unreadNotifications > 0 && (
                  <span className="tabular-nums absolute right-0.5 top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground">
                    {unreadNotifications > 99 ? '99+' : unreadNotifications}
                  </span>
                )}
              </button>
            </TooltipTrigger>
            <TooltipContent side="right">{t('shell.rail.notifications')}</TooltipContent>
          </Tooltip>

          {isAdmin && (
            <Tooltip>
              <TooltipTrigger asChild>
                <a
                  href={consoleUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  data-testid="rail-admin-console-link"
                  aria-label={t('shell.rail.adminConsole')}
                  className="flex size-9 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-primary active:scale-[0.96]"
                >
                  <Shield className="size-4.5" />
                </a>
              </TooltipTrigger>
              <TooltipContent side="right">
                {t('shell.rail.adminConsole')}
              </TooltipContent>
            </Tooltip>
          )}

          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                href="/settings"
                prefetch={true}
                onClick={onNavigate}
                data-testid="rail-settings-link"
                data-active={pathname.startsWith('/settings') ? 'true' : 'false'}
                aria-label={t('shell.rail.settings')}
                className={cn(
                  'flex size-9 items-center justify-center rounded-lg transition-[transform,background-color,color] duration-150 ease-out active:scale-[0.96]',
                  pathname.startsWith('/settings')
                    ? 'bg-primary/12 text-primary'
                    : 'text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground',
                )}
              >
                <Settings className="size-4.5" />
              </Link>
            </TooltipTrigger>
            <TooltipContent side="right">{t('shell.rail.settings')}</TooltipContent>
          </Tooltip>

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                data-testid="rail-user-menu-btn"
                aria-label={displayName}
                className="mt-1 rounded-full ring-2 ring-transparent transition-[transform,box-shadow] duration-150 ease-out hover:ring-primary/40 active:scale-[0.96] focus:outline-none cursor-pointer"
              >
                <Avatar className="size-8">
                  {profile?.avatar && <AvatarImage src={profile.avatar} alt={displayName} />}
                  <AvatarFallback>{initials}</AvatarFallback>
                </Avatar>
              </button>
            </DropdownMenuTrigger>
          <DropdownMenuContent side="right" align="end" className="w-60">
            <DropdownMenuLabel className="font-normal">
              <div className="flex flex-col space-y-0.5">
                <p className="truncate text-sm font-semibold text-foreground">{displayName}</p>
                <p className="truncate text-xs text-muted-foreground">{profile?.email}</p>
              </div>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />

            <DropdownMenuItem asChild>
              <Link href="/settings" onClick={onNavigate}>
                <Settings className="size-4" />
                <span>{t('shell.rail.settings')}</span>
              </Link>
            </DropdownMenuItem>

            {isAdmin && (
              <DropdownMenuItem asChild>
                <a href={consoleUrl} target="_blank" rel="noopener noreferrer">
                  <Shield className="size-4" />
                  <span className="flex-1">{t('shell.rail.adminConsole')}</span>
                  <ExternalLink className="size-3.5 text-muted-foreground" />
                </a>
              </DropdownMenuItem>
            )}

            <DropdownMenuSeparator />

            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                {themeMode === 'dark' ? (
                  <Moon className="size-4" />
                ) : themeMode === 'system' ? (
                  <Monitor className="size-4" />
                ) : (
                  <Sun className="size-4" />
                )}
                <span>{t('shell.theme.' + themeMode)}</span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                {(['light', 'dark', 'system'] as ThemeMode[]).map((mode) => (
                  <DropdownMenuItem
                    key={mode}
                    onClick={() => setThemeMode(mode)}
                    className="justify-between"
                  >
                    <span>{t('shell.theme.' + mode)}</span>
                    {themeMode === mode && <Check className="size-3.5 text-primary" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Globe className="size-4" />
                <span>
                  {SUPPORTED_LOCALES.find((l) => l.code === i18n.language)?.name ?? '简体中文'}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                {SUPPORTED_LOCALES.map((loc) => (
                  <DropdownMenuItem
                    key={loc.code}
                    onClick={() => void switchLocale(loc.code, true)}
                    className="justify-between"
                  >
                    <span>{loc.name}</span>
                    {i18n.language === loc.code && <Check className="size-3.5 text-primary" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => void handleLogout()}
              className="text-destructive focus:text-destructive"
              data-testid="user-menu-logout-btn"
            >
              <LogOut className="size-4" />
              <span>{t('auth.logout')}</span>
            </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </aside>
    </>
  )
}
