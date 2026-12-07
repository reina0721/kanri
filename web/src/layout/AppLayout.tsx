import { HotKeyHandler } from '@/components/HotKeyHandler'
import { KanriDrawerHost } from '@/components/KanriDrawerHost'
import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@/components/ui/button'
import { TooltipProvider } from '@/components/ui/tooltip'
import UserMenu from '@/components/UserMenu'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import { ImagePreviewDialog } from '@/features/imagepreview/ImagePreviewDialog'
import Progressbar from '@/features/progressbar/Progressbar'
import Sidebar from '@/features/sidebar/Sidebar'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { useAppMode } from '@/lib/useAppMode'
import { useAutoCloseSidebarOnMobile } from '@/lib/useAutoCloseSidebarOnMobile'
import { useIsMobile } from '@/lib/useIsMobile'
import { cn } from '@/lib/utils'
import { useDialogsStore } from '@/stores/dialogs'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import {
  MAX_SIDEBAR_WIDTH,
  MIN_SIDEBAR_WIDTH,
  useSidebarStore,
} from '@/stores/sidebar'
import { useTocPanelStore } from '@/stores/tocPanel'
import { BookOpenCheck, MenuIcon } from 'lucide-react'
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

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

  const sidebarVisible = useSidebarStore((s) => s.sidebarVisible)
  const setSidebarVisible = useSidebarStore((s) => s.setSidebarVisible)
  const tocPanelCollapsed = useTocPanelStore((s) => s.collapsed)
  const setSubheaderRoot = useLayoutPortalsStore((s) => s.setSubheaderRoot)
  const setTocPaneRoot = useLayoutPortalsStore((s) => s.setTocPaneRoot)
  const sidebarWidth = useSidebarStore((s) => s.sidebarWidth)
  const setSidebarWidth = useSidebarStore((s) => s.setSidebarWidth)
  const isMobile = useIsMobile()

  const dialogType = useDialogsStore((s) => s.dialogType)
  const dialogProps = useDialogsStore((s) => s.dialogProps) as {
    src?: string
    alt?: string
  } | null

  useAutoCloseSidebarOnMobile()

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

  const mainContainerStyle = !isEditor
    ? 'app-layout__main-content-area-viewer'
    : 'app-layout__main-content-area-editor'

  const effectiveSidebarWidth = !sidebarVisible
    ? 0
    : isMobile
      ? MOBILE_SIDEBAR_WIDTH
      : sidebarWidth

  return (
    <TooltipProvider delayDuration={300}>
      <Progressbar />
      <HotKeyHandler />
      <KanriDrawerHost />
      {dialogType === DIALOG_IMAGE_PREVIEW && dialogProps?.src && (
        <ImagePreviewDialog src={dialogProps.src} alt={dialogProps.alt} />
      )}
      <header className="app-layout__header">
        <div className="app-layout__header-inner">
          <div className="app-layout__sidebar-toggle-container">
            <Button
              variant="outline"
              className="app-layout__sidebar-toggle-button"
              onClick={() => setSidebarVisible(!sidebarVisible)}
              aria-label="Toggle sidebar"
              aria-expanded={sidebarVisible}
              data-testid="sidebar-toggle-button"
            >
              <MenuIcon className="app-layout__sidebar-toggle-button-icon" />
            </Button>
          </div>
          <div className="app-layout__logo-n-title">
            <h2>
              <Link to="/" className="flex items-center gap-2">
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-primary/15 text-primary">
                  <BookOpenCheck className="size-4" />
                </span>
                <span className="app-layout__site-name max-md:hidden font-semibold">
                  {t('brand')}
                </span>
              </Link>
            </h2>
          </div>
          <div className="flex-1" />
          <div className="app-layout__editor-toolbar-container flex items-center gap-1.5">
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
            aria-label="Close sidebar"
          />
        )}

        <div className="app-layout__main-column">
          <div
            id="app-subheader-root"
            ref={setSubheaderRoot}
            className="app-layout__subheader-root"
          />
          <div
            id="scroll-container"
            ref={scrollContainerRef}
            className={`app-layout__content-row custom-scrollbar ${isMobile && sidebarVisible ? 'overflow-hidden' : ''}`}
          >
            <main className={`${mainContainerStyle} app-layout__main-content-area`}>
              {children}
            </main>
            <div
              id="app-toc-pane-root"
              ref={setTocPaneRoot}
              className={cn(
                'app-layout__toc-pane',
                tocPanelCollapsed && 'app-layout__toc-pane--collapsed',
              )}
            />
          </div>
        </div>
      </div>
    </TooltipProvider>
  )
}
