import { resolveApiUrl } from '@/lib/api/client'
import { SiteFooter } from '@/components/SiteFooter'
import { HotKeyHandler } from '@/components/HotKeyHandler'
import { KanriDrawerHost } from '@/components/KanriDrawerHost'
import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { PwaInstallPrompt } from '@/components/PwaInstallPrompt'
import { RealtimeBanner } from '@/components/RealtimeBanner'
import { StepUpDialogHost } from '@/components/StepUpDialog'
import { Button } from '@kanri/design-system/office'
import UserMenu from '@/components/UserMenu'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import { usePendingApprovalsCount } from '@/features/approvals/usePendingApprovalsCount'
import { ImagePreviewDialog } from '@/features/imagepreview/ImagePreviewDialog'
import type { LightboxGalleryItem } from '@/features/preview/ImageLightbox'
import Progressbar from '@/features/progressbar/Progressbar'
import { CommandPalette } from '@/features/search/CommandPalette'
import Sidebar from '@/features/sidebar/Sidebar'
import { UploadQueuePanel } from '@/features/workspace/UploadQueuePanel'
import { RealtimeClient } from '@/lib/realtime/realtimeClient'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { useAppMode } from '@/lib/useAppMode'
import { useAutoCloseSidebarOnMobile } from '@/lib/useAutoCloseSidebarOnMobile'
import { useIsMobile } from '@/lib/useIsMobile'
import { cn } from '@/lib/utils'
import { useDialogsStore } from '@/stores/dialogs'
import { useDrawersStore } from '@/stores/drawers'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import { bindLocksRealtime } from '@/stores/locks'
import { bindNotificationsRealtime, useNotificationsStore } from '@/stores/notifications'
import { useSessionStore } from '@/stores/session'
import {
  MAX_SIDEBAR_WIDTH,
  MIN_SIDEBAR_WIDTH,
  useSidebarStore,
} from '@/stores/sidebar'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useTocPanelStore } from '@/stores/tocPanel'
import {
  Bell,
  BookOpenCheck,
  CheckSquare,
  Megaphone,
  MenuIcon,
  MessageSquarePlus,
  Search,
  Sparkles,
  X,
} from 'lucide-react'
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate } from 'react-router'
import { WorkspaceTabStrip, SplitWorkspaceStage } from '@kanri/app-shell'

export const MOBILE_SIDEBAR_WIDTH = 320

export default function AppLayout({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation('kanri')
  const appMode = useAppMode()
  const isEditor = appMode === 'edit'

  const resizeHandlerRef = useRef<{
    onMouseMove: (e: MouseEvent) => void
    onMouseUp: (e: MouseEvent) => void
  } | null>(null)

  const [resizing, setResizing] = useState(false)
  const [hoveringResize, setHoveringResize] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [dismissedAnnouncement, setDismissedAnnouncement] = useState<string | null>(null)

  const sidebarVisible = useSidebarStore((s) => s.sidebarVisible)
  const setSidebarVisible = useSidebarStore((s) => s.setSidebarVisible)
  const tocPanelCollapsed = useTocPanelStore((s) => s.collapsed)
  const setSubheaderRoot = useLayoutPortalsStore((s) => s.setSubheaderRoot)
  const setTocPaneRoot = useLayoutPortalsStore((s) => s.setTocPaneRoot)
  const editorLayoutKind = useLayoutPortalsStore((s) => s.editorLayoutKind)
  const sidebarWidth = useSidebarStore((s) => s.sidebarWidth)
  const setSidebarWidth = useSidebarStore((s) => s.setSidebarWidth)
  const isMobile = useIsMobile()

  const location = useLocation()
  const navigate = useNavigate()
  const profileAccountId = useSessionStore((s) => s.profile?.accountId)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)

  // Keep sidebar SpaceSwitcher & TreePanel strictly synchronized with any /s/:spaceId/* route
  // (including /s/:spaceId/settings and /s/:spaceId/trash) so sidebar actions never target a stale space.
  useEffect(() => {
    const match = /^\/s\/([^/]+)/.exec(location.pathname)
    if (!match) return
    const routeSpaceId = decodeURIComponent(match[1])
    if (routeSpaceId && routeSpaceId !== activeSpaceId) {
      setActiveSpaceId(routeSpaceId)
    }
  }, [location.pathname, activeSpaceId, setActiveSpaceId])
  const openApprovals = useDrawersStore((s) => s.openApprovals)
  const openNotifications = useDrawersStore((s) => s.openNotifications)
  const openAi = useDrawersStore((s) => s.openAi)
  const openFeedback = useDrawersStore((s) => s.openFeedback)
  const branding = useSiteConfigStore((s) => s.config)
  const aiEnabled = useSiteConfigStore((s) => Boolean(s.config.ai?.enabled))
  const feedbackEnabled = useSiteConfigStore((s) =>
    Boolean(s.config.features.feedbackEnabled ?? s.config.feedback?.enabled),
  )
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)
  const notificationsEnabled = useSiteConfigStore((s) => s.config.features.notificationsEnabled)
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const unreadNotifications = useNotificationsStore((s) => s.unreadCount)
  const fetchUnreadCount = useNotificationsStore((s) => s.fetchUnreadCount)
  const pendingApprovalsCount = usePendingApprovalsCount()
  const realtimeEnabled = useSiteConfigStore(
    (s) => s.config.portal.realtimeEnabled,
  )

  const dialogType = useDialogsStore((s) => s.dialogType)
  const dialogProps = useDialogsStore((s) => s.dialogProps) as {
    src?: string
    alt?: string
    protected?: boolean
    disableDownload?: boolean
    watermarkText?: string
    gallery?: LightboxGalleryItem[]
    initialIndex?: number
  } | null

  useAutoCloseSidebarOnMobile()

  useEffect(() => {
    if (!profileAccountId || !realtimeEnabled) return
    const client = new RealtimeClient()
    client.start()
    return () => {
      client.stop()
    }
  }, [profileAccountId, realtimeEnabled])

  useEffect(() => {
    if (!profileAccountId || !locksEnabled) return
    return bindLocksRealtime()
  }, [profileAccountId, locksEnabled])

  useEffect(() => {
    if (!profileAccountId || !notificationsEnabled) return
    void fetchUnreadCount()
    return bindNotificationsRealtime()
  }, [profileAccountId, notificationsEnabled, fetchUnreadCount])

  const sidebarContainerRef = useRef<HTMLDivElement | null>(null)
  const sidebarPanelRef = useRef<HTMLDivElement | null>(null)
  const scrollContainerRef = useRef<HTMLDivElement | null>(null)
  const liveSidebarWidthRef = useRef(sidebarWidth)

  const handleSidebarResize = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!sidebarVisible || isMobile) return
    e.preventDefault()
    e.stopPropagation()
    const startX = e.clientX
    const startWidth = sidebarWidth

    const onMouseMove = (moveEvent: MouseEvent) => {
      const delta = moveEvent.clientX - startX
      const maxWidth = Math.min(window.innerWidth - 320, MAX_SIDEBAR_WIDTH)
      const nextWidth = Math.min(maxWidth, Math.max(MIN_SIDEBAR_WIDTH, startWidth + delta))
      liveSidebarWidthRef.current = nextWidth
      if (sidebarContainerRef.current) sidebarContainerRef.current.style.width = `${nextWidth}px`
      if (sidebarPanelRef.current) sidebarPanelRef.current.style.width = `${nextWidth}px`
    }

    const onMouseUp = () => {
      setSidebarWidth(liveSidebarWidthRef.current)
      setResizing(false)
      setHoveringResize(false)
      resizeHandlerRef.current = null
    }

    resizeHandlerRef.current = { onMouseMove, onMouseUp }
    setResizing(true)
  }

  useLayoutEffect(() => {
    if (isMobile) setSidebarVisible(false)
  }, [isMobile, setSidebarVisible])

  useEffect(() => {
    if (!resizing || !resizeHandlerRef.current) return
    const { onMouseMove, onMouseUp } = resizeHandlerRef.current
    document.addEventListener('mousemove', onMouseMove)
    document.addEventListener('mouseup', onMouseUp)
    return () => {
      document.removeEventListener('mousemove', onMouseMove)
      document.removeEventListener('mouseup', onMouseUp)
    }
  }, [resizing])

  useEffect(() => {
    liveSidebarWidthRef.current = sidebarWidth
  }, [sidebarWidth])

  useLayoutEffect(() => {
    const el = scrollContainerRef.current
    if (!el) return
    const syncScrollbarWidth = () => {
      const scrollbarWidth = el.offsetWidth - el.clientWidth
      document.documentElement.style.setProperty('--content-scrollbar-width', `${scrollbarWidth}px`)
    }
    syncScrollbarWidth()
    const observer =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(syncScrollbarWidth)
    observer?.observe(el)
    return () => {
      observer?.disconnect()
      document.documentElement.style.removeProperty('--content-scrollbar-width')
    }
  }, [])

  const isViewportEditor = isEditor && editorLayoutKind !== 'stage'
  const mainContainerStyle = isViewportEditor
    ? 'app-layout__main-content-area-editor'
    : 'app-layout__main-content-area-viewer'

  const effectiveSidebarWidth = !sidebarVisible
    ? 0
    : isMobile
      ? MOBILE_SIDEBAR_WIDTH
      : sidebarWidth

  const siteName = branding.siteName?.trim() || t('brand')
  const logoUrl = branding.logoUrl?.trim() || ''
  const announcementText =
    branding.announcementEnabled && branding.announcementText?.trim()
      ? branding.announcementText.trim()
      : ''
  const showAnnouncement = Boolean(announcementText) && dismissedAnnouncement !== announcementText

  return (
    <>
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-3 focus:z-[100] focus:rounded-md focus:bg-primary focus:px-3 focus:py-1.5 focus:text-xs focus:font-medium focus:text-primary-foreground focus:shadow-md"
        data-testid="skip-to-main-link"
      >
        {t('a11y.skipToMain')}
      </a>
      <Progressbar />
      <HotKeyHandler />
      <KanriDrawerHost />
      <StepUpDialogHost />
      <UploadQueuePanel />
      <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
      {dialogType === DIALOG_IMAGE_PREVIEW && dialogProps?.src && (
        <ImagePreviewDialog
          src={dialogProps.src}
          alt={dialogProps.alt}
          protected={dialogProps.protected}
          disableDownload={dialogProps.disableDownload}
          watermarkText={dialogProps.watermarkText}
          gallery={dialogProps.gallery}
          initialIndex={dialogProps.initialIndex}
        />
      )}
      <header className="app-layout__header">
        <div className="app-layout__header-inner">
          <div className="app-layout__sidebar-toggle-container">
            <Button
              variant="outline"
              className="app-layout__sidebar-toggle-button"
              onClick={() => setSidebarVisible(!sidebarVisible)}
              aria-label={t('a11y.toggleSidebar')}
              aria-expanded={sidebarVisible}
              data-testid="sidebar-toggle-button"
            >
              <MenuIcon className="app-layout__sidebar-toggle-button-icon" />
            </Button>
          </div>
          <div className="app-layout__logo-n-title">
            <h2>
              <Link to="/" className="flex items-center gap-2">
                {logoUrl ? (
                  <img
                    src={resolveApiUrl(logoUrl)}
                    alt={siteName}
                    className="h-7 w-7 rounded-lg object-contain"
                  />
                ) : (
                  <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-primary/15 text-primary">
                    <BookOpenCheck className="size-4" />
                  </span>
                )}
                <span className="app-layout__site-name max-md:hidden font-semibold">
                  {siteName}
                </span>
              </Link>
            </h2>
          </div>
          <div className="flex-1" />
          <div className="app-layout__editor-toolbar-container flex items-center gap-1.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-2 px-2.5 text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setPaletteOpen(true)}
              data-testid="command-palette-trigger"
            >
              <Search className="size-3.5" />
              <span className="hidden sm:inline">{t('commandPalette.trigger')}</span>
              <kbd className="hidden md:inline-flex items-center rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono text-muted-foreground">
                Ctrl K
              </kbd>
            </Button>
            {aiEnabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 px-2.5 text-xs"
                onClick={() => openAi(activeSpaceId)}
                aria-label={t('ai.drawerTitle')}
                data-testid="header-ai-trigger"
              >
                <Sparkles className="size-3.5 text-primary" />
                <span className="hidden md:inline">{t('ai.triggerLabel')}</span>
              </Button>
            )}
            <PwaInstallPrompt />
            {notificationsEnabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="relative h-8 gap-1.5 px-2.5 text-xs"
                onClick={() => openNotifications()}
                aria-label={t('notifications.drawerTitle')}
                data-testid="header-notifications-trigger"
              >
                <Bell className="size-3.5" />
                {unreadNotifications > 0 && (
                  <span
                    className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground"
                    data-testid="header-notifications-badge"
                  >
                    {unreadNotifications > 99 ? '99+' : unreadNotifications}
                  </span>
                )}
              </Button>
            )}
            {approvalsEnabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="relative h-8 gap-1.5 px-2.5 text-xs"
                onClick={() => openApprovals(activeSpaceId, 'pending_my_review')}
                data-testid="header-approvals-trigger"
              >
                <CheckSquare className="size-3.5" />
                <span className="hidden sm:inline">{t('nav.approvals')}</span>
                {pendingApprovalsCount > 0 && (
                  <span
                    className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground"
                    data-testid="header-approvals-badge"
                  >
                    {pendingApprovalsCount > 99 ? '99+' : pendingApprovalsCount}
                  </span>
                )}
              </Button>
            )}
            {feedbackEnabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 px-2.5 text-xs"
                onClick={() => openFeedback('submit')}
                aria-label={t('feedback.drawerTitle')}
                title={t('feedback.drawerTitle')}
                data-testid="header-feedback-trigger"
              >
                <MessageSquarePlus className="size-3.5" />
                <span className="hidden lg:inline">{t('feedback.navLabel')}</span>
              </Button>
            )}
            <LanguageSwitcher />
            <DesignToggle />
            <UserMenu />
          </div>
        </div>
      </header>
      <div className="app-layout__header-spacer" />
      <div className="app-layout__content-wrapper">
        <div
          ref={sidebarContainerRef}
          id="sidebar-container"
          className={
            'app-layout__sidebar-container ' +
            (resizing ? '' : ' transition-[width] duration-200')
          }
          style={{
            width: effectiveSidebarWidth,
            pointerEvents: sidebarVisible ? 'auto' : 'none',
            marginLeft: isMobile && !sidebarVisible ? '-4px' : '',
          }}
        >
          {!isMobile && sidebarVisible && (
            <div
              className="app-layout__sidebar-resizer"
              onMouseDown={handleSidebarResize}
              onMouseEnter={() => setHoveringResize(true)}
              onMouseLeave={() => {
                if (!resizeHandlerRef.current) setHoveringResize(false)
              }}
              role="separator"
              aria-orientation="vertical"
            >
              <div
                className={
                  'app-layout__sidebar-resize-handle ' +
                  (hoveringResize || resizing
                    ? 'app-layout__sidebar-resize-handle-hover'
                    : 'app-layout__sidebar-resize-handle-default')
                }
              />
            </div>
          )}
          <div
            ref={sidebarPanelRef}
            className="app-layout__sidebar-panel transition-transform duration-200"
            style={{
              width: isMobile ? MOBILE_SIDEBAR_WIDTH : sidebarWidth,
              transform: sidebarVisible ? 'translateX(0)' : 'translateX(-100%)',
            }}
          >
            <Sidebar />
          </div>
        </div>

        {isMobile && sidebarVisible && (
          <button
            type="button"
            className="app-layout__sidebar-overlay-mobile"
            onClick={() => setSidebarVisible(false)}
            aria-label={t('a11y.closeSidebar')}
          />
        )}

        <div className="app-layout__main-column">
          {showAnnouncement && (
            <div
              className="flex items-center justify-between gap-3 border-b bg-amber-500/10 px-4 py-2 text-xs text-amber-900 dark:text-amber-200"
              role="status"
              data-testid="site-announcement-banner"
            >
              <div className="flex items-center gap-2 min-w-0">
                <Megaphone className="size-3.5 shrink-0" />
                <span className="truncate font-medium">{announcementText}</span>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6 shrink-0"
                onClick={() => setDismissedAnnouncement(announcementText)}
                aria-label={t('common.close')}
              >
                <X className="size-3.5" />
              </Button>
            </div>
          )}
          <RealtimeBanner />
          <WorkspaceTabStrip
            onNavigateTab={(tab) => navigate(tab.routePath)}
            labels={{
              newDocTooltip: t('appShell.newDocTooltip'),
              pinTab: t('appShell.pinTab'),
              unpinTab: t('appShell.unpinTab'),
              openInSplit: t('appShell.openInSplit'),
              closeTab: t('appShell.closeTab'),
            }}
          />
          <div
            id="app-subheader-root"
            ref={setSubheaderRoot}
            className="app-layout__subheader-root"
          />
          <SplitWorkspaceStage
            labels={{
              swapPanes: t('appShell.swapPanes'),
              closeSplit: t('appShell.closeSplit'),
              pinToSplit: t('appShell.pinToSplit'),
              openFullTab: t('appShell.openFullTab'),
              closePeek: t('appShell.closePeek'),
            }}
            primaryContent={
              <div
                id="scroll-container"
                ref={scrollContainerRef}
                className={`app-layout__content-row custom-scrollbar ${isMobile && sidebarVisible ? 'overflow-hidden' : ''}`}
              >
                <main
                  id="main-content"
                  tabIndex={-1}
                  className={`${mainContainerStyle} app-layout__main-content-area focus:outline-none`}
                >
                  {children}
                </main>
                <div
                  id="app-toc-pane-root"
                  ref={setTocPaneRoot}
                  className={cn(
                    'app-layout__toc-pane',
                    (tocPanelCollapsed || isViewportEditor) && 'app-layout__toc-pane--collapsed',
                    isViewportEditor && 'hidden',
                  )}
                />
              </div>
            }
          />
          <SiteFooter />
        </div>
      </div>
    </>
  )
}
