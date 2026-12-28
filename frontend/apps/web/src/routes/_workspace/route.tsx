import { useEffect, useState } from 'react'
import {
  Outlet,
  createFileRoute,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  ExternalLink,
  FileQuestion,
  Home,
  Menu,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
} from 'lucide-react'
import { lazyClient } from '@/lib/lazy'
import { Link, useAppRouter as useRouter, useParams, usePathname } from '@/lib/navigation'
import { isValidLocaleCode, type SupportedLocaleCode } from '@/lib/theme-storage'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { AppRail } from '@/components/shell/AppRail'
import { SecondarySidebar } from '@/components/shell/SecondarySidebar'
import { AnnouncementBanner } from '@/components/shell/AnnouncementBanner'
import { WorkspaceTabAndSplitHost } from '@/features/shell-power/WorkspaceTabAndSplitHost'
import { useWorkspaceTabsStore } from '@/features/shell-power/tabsStore'
import {
  isEditableEventTarget,
  useKeyboardShortcutsModalStore,
} from '@/features/shell-power/KeyboardShortcutsModal'
import { Button } from '@/components/ui/button'
import { MobileDrawer } from '@/components/ui/mobile-drawer'
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from '@/components/ui/resizable'
import { Skeleton } from '@/components/ui/skeleton'

const CommandPalette = lazyClient(
  () => import('@/components/shell/CommandPalette').then((m) => m.CommandPalette),
)
const NotificationsDrawer = lazyClient(
  () => import('@/components/shell/NotificationsDrawer').then((m) => m.NotificationsDrawer),
)
const FeedbackDrawer = lazyClient(
  () => import('@/components/shell/FeedbackDrawer').then((m) => m.FeedbackDrawer),
)
const KeyboardShortcutsDialog = lazyClient(
  () =>
    import('@/features/shell-power/KeyboardShortcutsModal').then(
      (m) => m.KeyboardShortcutsDialog,
    ),
)
const UploadQueuePanel = lazyClient(
  () => import('@/features/spaces-drive/upload/UploadQueuePanel').then((m) => m.UploadQueuePanel),
)

const WORKSPACE_ERROR_COPY: Record<
  SupportedLocaleCode,
  { badge: string; title: string; desc: string; retry: string; home: string; details: string }
> = {
  'zh-Hans': {
    badge: '工作区视图异常',
    title: '当前视图加载失败',
    desc: '侧边栏导航仍可正常使用。你可以重试加载此页面，或返回工作台首页。',
    retry: '重试',
    home: '返回工作台首页',
    details: '错误详情',
  },
  'zh-Hant': {
    badge: '工作區檢視異常',
    title: '目前檢視載入失敗',
    desc: '側邊欄導覽仍可正常使用。你可以重試載入此頁面，或返回工作台首頁。',
    retry: '重試',
    home: '返回工作台首頁',
    details: '錯誤詳情',
  },
  en: {
    badge: 'Workspace View Error',
    title: 'Unable to render this view',
    desc: 'Sidebar navigation remains available. You can retry loading this view or return to the workspace home.',
    retry: 'Retry',
    home: 'Back to Workspace Home',
    details: 'Error details',
  },
  ja: {
    badge: 'ワークスペース表示エラー',
    title: 'このビューを表示できませんでした',
    desc: 'サイドバーナビゲーションは引き続き利用できます。再試行するかホームへ戻ってください。',
    retry: '再試行',
    home: 'ワークスペースホームへ戻る',
    details: 'エラー詳細',
  },
  ko: {
    badge: '워크스페이스 뷰 오류',
    title: '현재 화면을 불러오지 못했습니다',
    desc: '사이드바 탐색은 계속 사용할 수 있습니다. 다시 시도하거나 워크스페이스 홈으로 이동하세요.',
    retry: '다시 시도',
    home: '워크스페이스 홈으로 돌아가기',
    details: '오류 세부 정보',
  },
}

const WORKSPACE_404_COPY: Record<
  SupportedLocaleCode,
  { badge: string; title: string; desc: string; home: string }
> = {
  'zh-Hans': {
    badge: '404 · 内容未找到',
    title: '未找到该空间或文档',
    desc: '它可能已被移入回收站、删除，或你当前没有访问权限。',
    home: '返回工作台首页',
  },
  'zh-Hant': {
    badge: '404 · 找不到內容',
    title: '找不到該空間或文件',
    desc: '它可能已被移至資源回收筒、刪除，或你目前沒有存取權限。',
    home: '返回工作台首頁',
  },
  en: {
    badge: '404 · Not Found',
    title: 'Space or document not found',
    desc: 'It may have been moved to trash, deleted, or you may not have access to it.',
    home: 'Back to Workspace Home',
  },
  ja: {
    badge: '404 · 見つかりません',
    title: 'スペースまたはドキュメントが見つかりません',
    desc: 'ゴミ箱に移動・削除されたか、閲覧権限がない可能性があります。',
    home: 'ワークスペースホームへ戻る',
  },
  ko: {
    badge: '404 · 찾을 수 없음',
    title: '스페이스 또는 문서를 찾을 수 없습니다',
    desc: '휴지통으로 이동되었거나 삭제되었으며, 접근 권한이 없을 수 있습니다.',
    home: '워크스페이스 홈으로 돌아가기',
  },
}

function WorkspaceError({ error, reset }: ErrorComponentProps) {
  const { t, i18n } = useTranslation('common')
  const locale: SupportedLocaleCode = isValidLocaleCode(i18n.language) ? i18n.language : 'zh-Hans'
  const copy = WORKSPACE_ERROR_COPY[locale]
  const errObj: Error & { digest?: string } =
    error instanceof Error ? (error as Error & { digest?: string }) : new Error(String(error))

  useEffect(() => {
    console.error('[Kanri WorkspaceError]', errObj)
  }, [errObj])

  return (
    <div className="flex min-h-[60vh] flex-1 items-center justify-center px-6 py-12">
      <section className="w-full max-w-lg rounded-2xl bg-card p-8 text-center shadow-(--dkf-shadow-air)">
        <div className="mx-auto mb-5 flex h-12 w-12 items-center justify-center rounded-2xl bg-(--dkf-danger-soft) text-(--dkf-danger-text)">
          <AlertTriangle className="h-6 w-6" aria-hidden="true" />
        </div>
        <p className="mb-2 inline-flex items-center rounded-full bg-muted px-3 py-1 text-xs font-medium text-muted-foreground">
          {copy.badge}
        </p>
        <h1 className="text-lg font-semibold tracking-tight text-foreground">
          {t('errorBoundary.heading', { defaultValue: copy.title })}
        </h1>
        <p className="mt-2 text-sm leading-relaxed text-muted-foreground">{copy.desc}</p>

        <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
          <Button type="button" size="sm" onClick={() => reset()}>
            <RotateCcw className="h-4 w-4" aria-hidden="true" />
            <span>{t('errorBoundary.tryRecoverButton', { defaultValue: copy.retry })}</span>
          </Button>
          <Button asChild variant="secondary" size="sm">
            <Link href="/">
              <Home className="h-4 w-4" aria-hidden="true" />
              <span>{copy.home}</span>
            </Link>
          </Button>
        </div>

        {(errObj.message || errObj.digest) && (
          <details className="mt-6 rounded-xl bg-muted/70 px-4 py-3 text-left text-xs text-muted-foreground">
            <summary className="cursor-pointer select-none font-medium text-foreground/80">
              {t('errorBoundary.detailsSummary', { defaultValue: copy.details })}
            </summary>
            <div className="mt-2 space-y-1 break-all font-mono">
              {errObj.message ? <p>{errObj.message}</p> : null}
              {errObj.digest ? <p className="tabular-nums opacity-75">digest: {errObj.digest}</p> : null}
            </div>
          </details>
        )}
      </section>
    </div>
  )
}

function WorkspaceNotFound() {
  const { t, i18n } = useTranslation('common')
  const locale: SupportedLocaleCode = isValidLocaleCode(i18n.language) ? i18n.language : 'zh-Hans'
  const copy = WORKSPACE_404_COPY[locale]

  return (
    <div className="flex min-h-[60vh] flex-1 items-center justify-center px-6 py-12">
      <section className="w-full max-w-md rounded-2xl bg-card p-8 text-center shadow-(--dkf-shadow-air)">
        <div className="mx-auto mb-5 flex h-12 w-12 items-center justify-center rounded-2xl bg-(--dkf-accent-soft) text-(--dkf-accent-text)">
          <FileQuestion className="h-6 w-6" aria-hidden="true" />
        </div>
        <p className="mb-2 inline-flex items-center rounded-full bg-muted px-3 py-1 text-xs font-medium text-muted-foreground tabular-nums">
          {copy.badge}
        </p>
        <h1 className="text-lg font-semibold tracking-tight text-foreground">
          {t('page404.heading', { defaultValue: copy.title })}
        </h1>
        <p className="mt-2 text-sm leading-relaxed text-muted-foreground">{copy.desc}</p>
        <div className="mt-6 flex items-center justify-center">
          <Button asChild size="sm">
            <Link href="/">
              <Home className="h-4 w-4" aria-hidden="true" />
              <span>{copy.home}</span>
            </Link>
          </Button>
        </div>
      </section>
    </div>
  )
}

function WorkspaceLayout() {
  const { t } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const params = useParams<{ spaceId?: string }>()
  const router = useRouter()
  const {
    systemState,
    initialized,
    session,
    profile,
    siteConfig,
    consoleUrl,
    refreshBootstrap,
  } = useBootstrap()

  const sidebarCollapsed = useWorkspaceUiStore((s) => s.sidebarCollapsed)
  const mobileNavOpen = useWorkspaceUiStore((s) => s.mobileNavOpen)
  const setMobileNavOpen = useWorkspaceUiStore((s) => s.setMobileNavOpen)
  const commandPaletteOpen = useWorkspaceUiStore((s) => s.commandPaletteOpen)
  const setCommandPaletteOpen = useWorkspaceUiStore((s) => s.setCommandPaletteOpen)
  const notificationsOpen = useWorkspaceUiStore((s) => s.notificationsOpen)
  const feedbackOpen = useWorkspaceUiStore((s) => s.feedbackOpen)
  const shortcutsOpen = useKeyboardShortcutsModalStore((s) => s.open)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)

  const [commandPaletteMounted, setCommandPaletteMounted] = useState(false)
  const [notificationsMounted, setNotificationsMounted] = useState(false)
  const [feedbackMounted, setFeedbackMounted] = useState(false)
  const [shortcutsMounted, setShortcutsMounted] = useState(false)

  useEffect(() => {
    if (commandPaletteOpen) setCommandPaletteMounted(true)
  }, [commandPaletteOpen])

  useEffect(() => {
    if (notificationsOpen) setNotificationsMounted(true)
  }, [notificationsOpen])

  useEffect(() => {
    if (feedbackOpen) setFeedbackMounted(true)
  }, [feedbackOpen])

  useEffect(() => {
    if (shortcutsOpen) setShortcutsMounted(true)
  }, [shortcutsOpen])

  // Lightweight global overlay shortcut listeners so heavy drawer/dialog chunks stay deferred until opened
  useEffect(() => {
    if (typeof window === 'undefined') return
    let lastCompositionEndAt = 0
    const onCompositionEnd = () => {
      lastCompositionEndAt = performance.now()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.isComposing ||
        event.keyCode === 229 ||
        performance.now() - lastCompositionEndAt < 20
      ) {
        return
      }

      if (!commandPaletteMounted && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setCommandPaletteOpen(true)
        return
      }

      const isModSlash =
        (event.metaKey || event.ctrlKey) &&
        !event.altKey &&
        !event.shiftKey &&
        (event.key === '/' || event.code === 'Slash')

      if (isModSlash) {
        event.preventDefault()
        useKeyboardShortcutsModalStore.getState().toggleOpen()
        return
      }

      const isQuestionMark =
        event.key === '?' && !event.metaKey && !event.ctrlKey && !event.altKey

      if (isQuestionMark && !isEditableEventTarget(event.target)) {
        event.preventDefault()
        useKeyboardShortcutsModalStore.getState().toggleOpen()
      }
    }

    window.addEventListener('compositionend', onCompositionEnd)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('compositionend', onCompositionEnd)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [commandPaletteMounted, setCommandPaletteOpen])

  const [isMobileViewport, setIsMobileViewport] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.matchMedia('(max-width: 767px)').matches : false,
  )

  useEffect(() => {
    if (typeof window === 'undefined') return
    const mql = window.matchMedia('(max-width: 767px)')
    const onChange = (ev: MediaQueryListEvent) => setIsMobileViewport(ev.matches)
    setIsMobileViewport(mql.matches)
    mql.addEventListener('change', onChange)
    return () => mql.removeEventListener('change', onChange)
  }, [])

  // Scope persisted workspace tabs & split state strictly to the active account
  const activeAccountKey = profile?.accountId ?? profile?.username ?? null
  useEffect(() => {
    useWorkspaceTabsStore.getState().setActiveAccount(activeAccountKey)
  }, [activeAccountKey])

  // Synchronize URL spaceId with activeSpaceId & RealtimeClient
  const routeSpaceId = typeof params?.spaceId === 'string' ? params.spaceId : null
  useEffect(() => {
    if (routeSpaceId) {
      setActiveSpaceId(routeSpaceId)
      realtimeClient.setSpace(routeSpaceId)
    }
  }, [routeSpaceId, setActiveSpaceId])

  // Redirect unauthenticated users cleanly to /login?redirect=<currentPath>
  useEffect(() => {
    if (!initialized || systemState !== 'ready') return
    if (!session.authenticated) {
      const target = pathname && pathname !== '/' ? `?redirect=${encodeURIComponent(pathname)}` : ''
      router.replace(`/login${target}`)
    }
  }, [initialized, systemState, session.authenticated, pathname, router])

  // System setup required state
  if (initialized && systemState === 'setup_required') {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-background p-6">
        <div className="max-w-md space-y-4 rounded-2xl border bg-card p-8 text-center shadow-sm">
          <ShieldAlert className="mx-auto size-10 text-amber-500" />
          <h1 className="text-lg font-semibold">{t('shell.workspace.setupRequiredTitle')}</h1>
          <p className="text-sm text-muted-foreground">{t('shell.workspace.setupRequiredDesc')}</p>
          <Button asChild>
            <a href={`${consoleUrl}/setup`} target="_blank" rel="noopener noreferrer">
              <span>{t('shell.workspace.openAdminSetup')}</span>
              <ExternalLink className="size-4" />
            </a>
          </Button>
        </div>
      </div>
    )
  }

  // Backend unreachable state
  if (initialized && systemState === 'unavailable') {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-background p-6">
        <div className="max-w-md space-y-4 rounded-2xl border bg-card p-8 text-center shadow-sm">
          <AlertTriangle className="mx-auto size-10 text-destructive" />
          <h1 className="text-lg font-semibold">{t('shell.workspace.backendUnavailableTitle')}</h1>
          <p className="text-sm text-muted-foreground">
            {t('shell.workspace.backendUnavailableDesc')}
          </p>
          <Button onClick={() => void refreshBootstrap()}>
            <RefreshCw className="size-4" />
            <span>{t('shell.workspace.retryConnection')}</span>
          </Button>
        </div>
      </div>
    )
  }

  // Crisp layout-matched skeleton while bootstrap loads or redirects
  if (!initialized || !session.authenticated) {
    return (
      <div className="flex h-dvh w-full overflow-hidden bg-background" data-testid="workspace-boot-skeleton">
        <div className="hidden w-14 shrink-0 border-r border-sidebar-border bg-sidebar p-2.5 md:flex md:flex-col md:items-center md:gap-3">
          <Skeleton className="size-9 rounded-xl" />
          <Skeleton className="size-8 rounded-lg" />
          <Skeleton className="size-8 rounded-lg" />
          <Skeleton className="size-8 rounded-lg" />
        </div>
        <div className="hidden w-64 shrink-0 border-r border-sidebar-border bg-sidebar p-3 md:block">
          <Skeleton className="h-9 w-full rounded-lg" />
          <Skeleton className="mt-2.5 h-8 w-full rounded-lg" />
          <div className="mt-5 space-y-2">
            <Skeleton className="h-6 w-4/5" />
            <Skeleton className="h-6 w-3/4" />
            <Skeleton className="h-6 w-5/6" />
          </div>
        </div>
        <div className="flex flex-1 flex-col p-6">
          <Skeleton className="h-8 w-56" />
          <Skeleton className="mt-2 h-4 w-80" />
          <div className="mt-6 grid gap-4 sm:grid-cols-3">
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
          </div>
        </div>
      </div>
    )
  }

  const brandName = siteConfig.siteName?.trim() || t('brand')

  const mainOutlet = (
    <main
      className={
        isMobileViewport
          ? 'min-h-0 min-w-0 flex-1 overflow-y-auto bg-background'
          : 'h-full min-w-0 overflow-y-auto bg-background'
      }
    >
      <Outlet />
    </main>
  )

  return (
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-background" data-testid="workspace-shell">
      <AnnouncementBanner />

      {/* Mobile Top Bar (< 768px): collapses both rail & secondary sidebar into MobileDrawer */}
      {isMobileViewport && (
        <header className="flex h-12 shrink-0 items-center justify-between border-b bg-sidebar px-3">
          <div className="flex min-w-0 items-center gap-2">
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => setMobileNavOpen(true)}
              aria-label={t('shell.rail.openMenu')}
              data-testid="mobile-nav-trigger"
            >
              <Menu className="size-5" />
            </Button>
            <span className="truncate text-sm font-semibold">{brandName}</span>
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => setCommandPaletteOpen(true)}
            aria-label={t('shell.rail.search')}
          >
            <Search className="size-4.5" />
          </Button>
        </header>
      )}

      {/* Mobile Drawer */}
      <MobileDrawer open={mobileNavOpen} onOpenChange={setMobileNavOpen} title={brandName}>
        <AppRail onNavigate={() => setMobileNavOpen(false)} />
        <div className="min-w-0 flex-1">
          <SecondarySidebar
            showCollapseButton={false}
            onNavigate={() => setMobileNavOpen(false)}
          />
        </div>
      </MobileDrawer>

      {/* Strictly SINGLE <Outlet /> mount across mobile & desktop viewports */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {!isMobileViewport && (
          <div className="flex h-full">
            <AppRail />
          </div>
        )}

        {isMobileViewport ? (
          mainOutlet
        ) : sidebarCollapsed ? (
          <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
            <WorkspaceTabAndSplitHost showExpandSidebarButton className="min-h-0 flex-1">
              {mainOutlet}
            </WorkspaceTabAndSplitHost>
          </div>
        ) : (
          <ResizablePanelGroup
            direction="horizontal"
            autoSaveId="kanri-workspace-split"
            className="min-h-0 min-w-0 flex-1"
          >
            <ResizablePanel defaultSize={20} minSize={15} maxSize={34} className="min-w-[220px]">
              <SecondarySidebar />
            </ResizablePanel>
            <ResizableHandle />
            <ResizablePanel defaultSize={80} minSize={50}>
              <WorkspaceTabAndSplitHost showExpandSidebarButton={false} className="h-full">
                {mainOutlet}
              </WorkspaceTabAndSplitHost>
            </ResizablePanel>
          </ResizablePanelGroup>
        )}
      </div>

      {/* Global Overlays (lazy-loaded & deferred until first opened) */}
      {(commandPaletteMounted || commandPaletteOpen) && <CommandPalette />}
      {(notificationsMounted || notificationsOpen) && <NotificationsDrawer />}
      {(feedbackMounted || feedbackOpen) && <FeedbackDrawer />}
      {(shortcutsMounted || shortcutsOpen) && (
        <KeyboardShortcutsDialog enableGlobalListener={false} />
      )}
      <UploadQueuePanel />
    </div>
  )
}

export const Route = createFileRoute('/_workspace')({
  component: WorkspaceLayout,
  notFoundComponent: WorkspaceNotFound,
  errorComponent: WorkspaceError,
})
