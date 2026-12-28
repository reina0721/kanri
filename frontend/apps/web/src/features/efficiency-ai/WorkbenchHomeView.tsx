'use client'

import { useMemo, useState } from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Building2,
  CalendarClock,
  CheckCircle2,
  CheckSquare,
  Clock,
  FileSpreadsheet,
  FileText,
  FolderKanban,
  GitFork,
  Globe,
  Inbox,
  ListChecks,
  Loader2,
  PanelRightOpen,
  PenTool,
  Plus,
  RotateCcw,
  Search,
  Shield,
  SlidersHorizontal,
  Star,
  Table2,
  Trash2,
  User,
  Users,
} from 'lucide-react'
import { toast } from 'sonner'
import { authAPI, mapApiError, spacesAPI, workspaceAPI, type UserSettings } from '@/lib/api'
import {
  createSuiteNodeInstant,
  getDefaultSuiteTitle,
  isSuiteEnabled,
  type SuiteKind,
} from '@/lib/creation/zeroModalCreate'
import { cn, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import {
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
} from '@/features/shell-power/sidePeekStore'
import { FileSuiteIcon } from '@/components/shell/FileSuiteIcon'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import './i18n'
import {
  fetchAccessRequestsInbox,
  fetchEnrichedSpaces,
  fetchMyActivityFeed,
  fetchMyDueReviews,
  fetchMyRecentDocs,
  fetchMyTasks,
  fetchNotifications,
  fetchPendingApprovals,
  markDocumentReviewed,
  resolveDirectoryUsers,
  type EnrichedSpace,
  type ReviewDueItem,
} from './api'

type LaunchSuiteKey = SuiteKind

type HomeModuleKey = 'quick_launch' | 'spaces' | 'bookmarks' | 'recent' | 'reviews' | 'activity'

const ALL_HOME_MODULES: readonly HomeModuleKey[] = [
  'quick_launch',
  'spaces',
  'bookmarks',
  'recent',
  'reviews',
  'activity',
] as const

const HOME_MODULE_LABELS: Record<HomeModuleKey, { key: string; fallback: string }> = {
  quick_launch: { key: 'effAi.workbench.quickLaunchTitle', fallback: 'Quick Launch' },
  spaces: { key: 'effAi.workbench.spacesTitle', fallback: 'Spaces' },
  bookmarks: { key: 'effAi.workbench.starredTitle', fallback: 'Bookmarks' },
  recent: { key: 'effAi.workbench.recentTitle', fallback: 'Recent' },
  reviews: { key: 'effAi.workbench.reviewsTitle', fallback: 'Due Reviews' },
  activity: { key: 'effAi.workbench.activityTitle', fallback: 'Activity' },
}

type ExtendedUserSettings = UserSettings & {
  homeModules?: HomeModuleKey[]
}

function normalizeHomeModules(raw?: ReadonlyArray<string> | null): HomeModuleKey[] {
  if (!raw || raw.length === 0) return [...ALL_HOME_MODULES]
  const seen = new Set<HomeModuleKey>()
  const result: HomeModuleKey[] = []
  for (const item of raw) {
    if (
      (ALL_HOME_MODULES as readonly string[]).includes(item) &&
      !seen.has(item as HomeModuleKey)
    ) {
      seen.add(item as HomeModuleKey)
      result.push(item as HomeModuleKey)
    }
  }
  return result.length > 0 ? result : [...ALL_HOME_MODULES]
}

const LAUNCH_SUITES: Array<{
  key: LaunchSuiteKey
  labelKey: string
  hintKey: string
  iconBg: string
  icon: typeof FileText
}> = [
  {
    key: 'doc',
    labelKey: 'effAi.workbench.suiteDoc',
    hintKey: 'effAi.workbench.suiteDocHint',
    iconBg: 'bg-blue-500/12 text-blue-600 dark:text-blue-400',
    icon: FileText,
  },
  {
    key: 'form',
    labelKey: 'effAi.workbench.suiteForm',
    hintKey: 'effAi.workbench.suiteFormHint',
    iconBg: 'bg-violet-500/12 text-violet-600 dark:text-violet-400',
    icon: ListChecks,
  },
  {
    key: 'bitable',
    labelKey: 'effAi.workbench.suiteBitable',
    hintKey: 'effAi.workbench.suiteBitableHint',
    iconBg: 'bg-indigo-500/12 text-indigo-600 dark:text-indigo-400',
    icon: Table2,
  },
  {
    key: 'sheet',
    labelKey: 'effAi.workbench.suiteSheet',
    hintKey: 'effAi.workbench.suiteSheetHint',
    iconBg: 'bg-emerald-500/12 text-emerald-600 dark:text-emerald-400',
    icon: FileSpreadsheet,
  },
  {
    key: 'whiteboard',
    labelKey: 'effAi.workbench.suiteWhiteboard',
    hintKey: 'effAi.workbench.suiteWhiteboardHint',
    iconBg: 'bg-pink-500/12 text-pink-600 dark:text-pink-400',
    icon: PenTool,
  },
  {
    key: 'mindnote',
    labelKey: 'effAi.workbench.suiteMindnote',
    hintKey: 'effAi.workbench.suiteMindnoteHint',
    iconBg: 'bg-cyan-500/12 text-cyan-600 dark:text-cyan-400',
    icon: GitFork,
  },
]

function resolveGreetingKey(): string {
  const hour = new Date().getHours()
  if (hour < 12) return 'effAi.workbench.greetingMorning'
  if (hour < 18) return 'effAi.workbench.greetingAfternoon'
  return 'effAi.workbench.greetingEvening'
}

export function WorkbenchHomeView() {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { profile, settings, siteConfig, canCreateSpace, setSettingsLocal } = useBootstrap()

  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)
  const setCreateSpaceOpen = useWorkspaceUiStore((s) => s.setCreateSpaceDialogOpen)
  const setCommandPaletteOpen = useWorkspaceUiStore((s) => s.setCommandPaletteOpen)

  const [selectedCreateSpace, setSelectedCreateSpace] = useState<string>('auto')
  const [launchingSuite, setLaunchingSuite] = useState<LaunchSuiteKey | null>(null)
  const [namedCreateSuite, setNamedCreateSuite] = useState<LaunchSuiteKey | null>(null)
  const [namedCreateTitle, setNamedCreateTitle] = useState('')
  const [localHomeModules, setLocalHomeModules] = useState<HomeModuleKey[] | null>(null)
  const [savingHomeModules, setSavingHomeModules] = useState(false)

  const sidePeekEnabled = isSidePeekEnabled(siteConfig)
  const zeroModalEnabled = siteConfig?.portal?.workspaceZeroModalCreation !== false

  const enabledLaunchSuites = useMemo(
    () =>
      LAUNCH_SUITES.filter((suite) =>
        isSuiteEnabled(suite.key, siteConfig?.portal?.workspaceEnabledSuites),
      ),
    [siteConfig?.portal?.workspaceEnabledSuites],
  )

  const defaultHomeModules = useMemo(
    () => normalizeHomeModules(siteConfig?.portal?.workspaceDefaultHomeModules),
    [siteConfig?.portal?.workspaceDefaultHomeModules],
  )

  const activeHomeModules = useMemo(() => {
    if (localHomeModules) return localHomeModules
    const userModules = (settings as ExtendedUserSettings | null)?.homeModules
    if (userModules && userModules.length > 0) {
      return normalizeHomeModules(userModules)
    }
    return defaultHomeModules
  }, [localHomeModules, settings, defaultHomeModules])

  const orderedAllModules = useMemo(() => {
    const enabledSet = new Set(activeHomeModules)
    const disabled = ALL_HOME_MODULES.filter((m) => !enabledSet.has(m))
    return [...activeHomeModules, ...disabled]
  }, [activeHomeModules])

  const persistHomeModules = async (nextModules: HomeModuleKey[]) => {
    const safeNext = nextModules.length > 0 ? nextModules : [...defaultHomeModules]
    setLocalHomeModules(safeNext)
    setSavingHomeModules(true)
    try {
      const updated = await authAPI.patchMySettings({
        homeModules: safeNext,
      } as Partial<UserSettings>)
      setSettingsLocal(updated)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSavingHomeModules(false)
    }
  }

  const handleToggleHomeModule = (mod: HomeModuleKey, enabled: boolean) => {
    if (enabled) {
      if (activeHomeModules.includes(mod)) return
      void persistHomeModules([...activeHomeModules, mod])
    } else {
      const next = activeHomeModules.filter((m) => m !== mod)
      if (next.length === 0) return
      void persistHomeModules(next)
    }
  }

  const handleMoveHomeModule = (mod: HomeModuleKey, direction: -1 | 1) => {
    const idx = activeHomeModules.indexOf(mod)
    if (idx < 0) return
    const nextIdx = idx + direction
    if (nextIdx < 0 || nextIdx >= activeHomeModules.length) return
    const next = [...activeHomeModules]
    const [moved] = next.splice(idx, 1)
    if (!moved) return
    next.splice(nextIdx, 0, moved)
    void persistHomeModules(next)
  }

  // Core data streams
  const spacesQ = useQuery({
    queryKey: ['spaces', 'enriched'],
    queryFn: ({ signal }) => fetchEnrichedSpaces(signal),
  })

  const bookmarksQ = useQuery({
    queryKey: ['bookmarks'],
    queryFn: ({ signal }) => workspaceAPI.listBookmarks(signal),
  })

  const recentQ = useQuery({
    queryKey: ['me', 'recent', 10],
    queryFn: ({ signal }) => fetchMyRecentDocs(10, signal),
  })

  const reviewsQ = useQuery({
    queryKey: ['me', 'reviews-due', 14],
    queryFn: ({ signal }) => fetchMyDueReviews(14, signal),
    retry: false,
  })

  const activityQ = useQuery({
    queryKey: ['me', 'activity', 12],
    queryFn: ({ signal }) => fetchMyActivityFeed(12, signal),
    retry: false,
  })

  // Summary badge counts (Inbox + Tasks)
  const openTasksQ = useQuery({
    queryKey: ['me', 'tasks', 'open-summary'],
    queryFn: ({ signal }) => fetchMyTasks({ scope: 'all', status: 'open', signal }),
    staleTime: 30_000,
    retry: false,
  })

  const notifSummaryQ = useQuery({
    queryKey: ['notifications', 'summary-pill'],
    queryFn: ({ signal }) => fetchNotifications({ unreadOnly: true, pageSize: 1, signal }),
    staleTime: 30_000,
    retry: false,
  })

  const approvalsSummaryQ = useQuery({
    queryKey: ['approvals', 'summary-pill'],
    queryFn: ({ signal }) =>
      fetchPendingApprovals({ role: 'pending_my_review', status: 'pending', pageSize: 20, signal }),
    staleTime: 30_000,
    retry: false,
  })

  const accessSummaryQ = useQuery({
    queryKey: ['access-requests', 'summary-pill'],
    queryFn: ({ signal }) =>
      fetchAccessRequestsInbox({ scope: 'review', status: 'pending', pageSize: 20, signal }),
    staleTime: 30_000,
    retry: false,
  })

  const spaces = spacesQ.data ?? []
  const bookmarks = bookmarksQ.data ?? []
  const recent = recentQ.data ?? []
  const reviewsDue = reviewsQ.data ?? []
  const activity = activityQ.data ?? []

  // Resolve actor names for activity feed
  const activityActorIds = useMemo(() => {
    const ids = new Set<string>()
    for (const a of activity) {
      if (a.actorAccountId) ids.add(a.actorAccountId)
    }
    return Array.from(ids).sort()
  }, [activity])

  const actorsQ = useQuery({
    queryKey: ['users', 'resolve', activityActorIds],
    queryFn: ({ signal }) => resolveDirectoryUsers(activityActorIds, signal),
    enabled: activityActorIds.length > 0,
    staleTime: 120_000,
  })
  const actorsMap = actorsQ.data ?? {}

  const inboxCount =
    (notifSummaryQ.data?.unreadCount ?? 0) +
    (approvalsSummaryQ.data?.items.length ?? 0) +
    (accessSummaryQ.data?.items.length ?? 0)
  const openTasksCount = openTasksQ.data?.length ?? 0

  // Quick-launch mutation for enabled suites
  const executeSuiteCreate = async (suiteKey: LaunchSuiteKey, explicitTitle?: string) => {
    if (launchingSuite) return
    setLaunchingSuite(suiteKey)
    try {
      let targetSpaceId =
        selectedCreateSpace !== 'auto'
          ? selectedCreateSpace
          : activeSpaceId ||
            spaces.find((sp) => sp.spaceKind === 'personal')?.spaceId ||
            spaces[0]?.spaceId ||
            ''

      if (!targetSpaceId) {
        const personal = await spacesAPI.getPersonalSpace()
        targetSpaceId = personal.spaceId
      }

      const created = await createSuiteNodeInstant({
        spaceId: targetSpaceId,
        suiteKind: suiteKey,
        locale: i18n.language,
        ...(explicitTitle?.trim() ? { title: explicitTitle.trim() } : {}),
      })

      setActiveSpaceId(targetSpaceId)
      void queryClient.invalidateQueries({ queryKey: ['tree', targetSpaceId] })
      void queryClient.invalidateQueries({ queryKey: ['me', 'recent'] })
      toast.success(t('shell.createMenu.createSuccess', { name: created.name }))
      const focusQuery = explicitTitle?.trim() ? '' : '?focusTitle=1'
      router.push(
        `/s/${encodeURIComponent(created.spaceId)}/${encodeURIComponent(created.nodeId)}${focusQuery}`,
      )
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setLaunchingSuite(null)
    }
  }

  const handleQuickLaunch = async (suiteKey: LaunchSuiteKey) => {
    if (launchingSuite) return
    if (!zeroModalEnabled) {
      setNamedCreateSuite(suiteKey)
      setNamedCreateTitle(getDefaultSuiteTitle(suiteKey, i18n.language))
      return
    }
    await executeSuiteCreate(suiteKey)
  }

  const unstarMut = useMutation({
    mutationFn: (vars: { spaceId: string; nodeId: string }) =>
      workspaceAPI.removeBookmark(vars.spaceId, vars.nodeId),
    onSuccess: () => {
      toast.success(t('effAi.workbench.unstarredToast'))
      void queryClient.invalidateQueries({ queryKey: ['bookmarks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const markReviewedMut = useMutation({
    mutationFn: (item: ReviewDueItem) => markDocumentReviewed(item.spaceId, item.nodeId),
    onSuccess: () => {
      toast.success(t('effAi.calendar.reviewedToast'))
      void queryClient.invalidateQueries({ queryKey: ['me', 'reviews-due'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const greetingName = profile?.nickname || profile?.username || ''
  const greetingText = t(resolveGreetingKey())
  const greetingSeparator = i18n.language.startsWith('zh')
    ? '，'
    : i18n.language.startsWith('ja')
      ? '、'
      : ', '

  const renderSpaceBadges = (sp: EnrichedSpace) => {
    const badges: React.ReactNode[] = []
    if (sp.spaceKind === 'personal') {
      badges.push(
        <Badge key="personal" variant="secondary" className="gap-1 text-[10px]">
          <User className="size-2.5" />
          {t('effAi.workbench.personalBadge')}
        </Badge>,
      )
    } else if (sp.coOwnerTeamIds && sp.coOwnerTeamIds.length > 0) {
      badges.push(
        <Badge key="cogov" variant="secondary" className="gap-1 text-[10px]">
          <Users className="size-2.5" />
          {t('effAi.workbench.coGovBadge')}
        </Badge>,
      )
    } else if (sp.ownerTeamId || sp.ownerTeamName) {
      badges.push(
        <Badge key="dept" variant="secondary" className="gap-1 text-[10px]">
          <Building2 className="size-2.5" />
          {sp.ownerTeamName || t('effAi.workbench.deptBadge')}
        </Badge>,
      )
    }

    if (sp.publicAccessLevel && sp.publicAccessLevel !== 'none') {
      badges.push(
        <Badge key="pub" variant="outline" className="gap-1 text-[10px]">
          <Globe className="size-2.5" />
          {t('effAi.workbench.publicBadge')}
        </Badge>,
      )
    }
    if (sp.watermarkEnabled) {
      badges.push(
        <Badge key="wm" variant="outline" className="gap-1 text-[10px] text-primary">
          <Shield className="size-2.5" />
          {t('effAi.workbench.watermarkBadge')}
        </Badge>,
      )
    }
    if (sp.governanceHealth && sp.governanceHealth.status !== 'healthy') {
      badges.push(
        <Badge key="health" variant="warning" className="gap-1 text-[10px]">
          <AlertTriangle className="size-2.5" />
          {t('effAi.workbench.healthWarningBadge')}
        </Badge>,
      )
    }
    return badges
  }

  return (
    <div
      className="mx-auto max-w-6xl space-y-7 px-4 py-6 sm:px-8"
      data-testid="workbench-home-page"
    >
      {/* Greeting Header + Search Trigger + Status Pills */}
      <header className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-2xl font-semibold tracking-tight text-foreground">
              {greetingName ? `${greetingText}${greetingSeparator}${greetingName}` : greetingText}
            </h1>
            <p className="text-sm text-muted-foreground">{t('effAi.workbench.subtitle')}</p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Popover>
              <PopoverTrigger asChild>
                <Button
                  variant="outline"
                  size="sm"
                  className="h-9 gap-1.5 text-xs"
                  data-testid="workbench-customize-home-btn"
                >
                  <SlidersHorizontal className="size-3.5" />
                  <span>
                    {t('effAi.workbench.customizeHome', { defaultValue: 'Customize Home' })}
                  </span>
                </Button>
              </PopoverTrigger>
              <PopoverContent align="end" className="w-72 p-3" data-testid="workbench-customize-popover">
                <div className="mb-2.5 flex items-center justify-between gap-2">
                  <div>
                    <p className="text-xs font-semibold text-foreground">
                      {t('effAi.workbench.customizeHome', { defaultValue: 'Customize Home' })}
                    </p>
                    <p className="text-[11px] text-muted-foreground">
                      {t('effAi.workbench.customizeHomeHint', {
                        defaultValue: 'Toggle and reorder workbench sections.',
                      })}
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    className="size-7"
                    disabled={savingHomeModules}
                    title={t('common.reset', { defaultValue: 'Reset' })}
                    aria-label={t('common.reset', { defaultValue: 'Reset' })}
                    onClick={() => void persistHomeModules([...defaultHomeModules])}
                  >
                    <RotateCcw className="size-3.5" />
                  </Button>
                </div>
                <div className="space-y-1">
                  {orderedAllModules.map((mod) => {
                    const enabled = activeHomeModules.includes(mod)
                    const activeIdx = activeHomeModules.indexOf(mod)
                    const meta = HOME_MODULE_LABELS[mod]
                    return (
                      <div
                        key={mod}
                        className="flex items-center justify-between gap-2 rounded-lg px-2 py-1.5 hover:bg-muted/60"
                      >
                        <div className="flex min-w-0 items-center gap-2">
                          <Switch
                            checked={enabled}
                            disabled={
                              savingHomeModules || (enabled && activeHomeModules.length <= 1)
                            }
                            onCheckedChange={(checked) => handleToggleHomeModule(mod, checked)}
                            aria-label={t(meta.key, { defaultValue: meta.fallback })}
                          />
                          <span className="truncate text-xs font-medium text-foreground">
                            {t(meta.key, { defaultValue: meta.fallback })}
                          </span>
                        </div>
                        {enabled && (
                          <div className="flex shrink-0 items-center gap-0.5">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className="size-6"
                              disabled={savingHomeModules || activeIdx <= 0}
                              onClick={() => handleMoveHomeModule(mod, -1)}
                              title={t('effAi.workbench.moveModuleUp')}
                              aria-label={t('effAi.workbench.moveModuleUp')}
                            >
                              <ArrowUp className="size-3" />
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className="size-6"
                              disabled={
                                savingHomeModules || activeIdx >= activeHomeModules.length - 1
                              }
                              onClick={() => handleMoveHomeModule(mod, 1)}
                              title={t('effAi.workbench.moveModuleDown')}
                              aria-label={t('effAi.workbench.moveModuleDown')}
                            >
                              <ArrowDown className="size-3" />
                            </Button>
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              </PopoverContent>
            </Popover>

            <Button
              variant="outline"
              size="sm"
              className="h-9 min-w-[200px] justify-between gap-3 text-muted-foreground"
              onClick={() => setCommandPaletteOpen(true)}
              data-testid="workbench-quick-search-btn"
            >
              <span className="inline-flex items-center gap-2">
                <Search className="size-3.5" />
                <span>{t('effAi.workbench.quickSearchBtn')}</span>
              </span>
              <kbd className="rounded border bg-muted px-1.5 py-0.5 font-mono text-[10px]">
                ⌘K
              </kbd>
            </Button>

            {canCreateSpace && (
              <Button
                size="sm"
                className="h-9"
                onClick={() => setCreateSpaceOpen(true)}
                data-testid="workbench-create-space-btn"
              >
                <Plus className="size-4" />
                <span>{t('nav.createSpace')}</span>
              </Button>
            )}
          </div>
        </div>

        {/* Actionable Summary Pills */}
        <div className="flex flex-wrap items-center gap-2">
          <Link
            href="/inbox"
            className="inline-flex items-center gap-1.5 rounded-full border bg-card px-3 py-1 text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5"
          >
            <Inbox className="size-3.5 text-primary" />
            <span className="tabular-nums">
              {t('effAi.workbench.pillInbox', { count: inboxCount })}
            </span>
          </Link>
          <Link
            href="/tasks"
            className="inline-flex items-center gap-1.5 rounded-full border bg-card px-3 py-1 text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5"
          >
            <CheckSquare className="size-3.5 text-amber-600 dark:text-amber-400" />
            <span className="tabular-nums">
              {t('effAi.workbench.pillTasks', { count: openTasksCount })}
            </span>
          </Link>
          <Link
            href="/calendar"
            className="inline-flex items-center gap-1.5 rounded-full border bg-card px-3 py-1 text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5"
          >
            <CalendarClock className="size-3.5 text-violet-600 dark:text-violet-400" />
            <span className="tabular-nums">
              {t('effAi.workbench.pillReviews', { count: reviewsDue.length })}
            </span>
          </Link>
        </div>
      </header>

      {/* Dynamic Workbench Home Modules */}
      {(() => {
        const renderModule = (mod: HomeModuleKey): React.ReactNode => {
          switch (mod) {
            case 'quick_launch':
              if (enabledLaunchSuites.length === 0) return null
              return (
                <section key="quick_launch" className="space-y-3" data-testid="workbench-quick-launch">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="text-sm font-semibold text-foreground">
                      {t('effAi.workbench.quickLaunchTitle')}
                    </h2>
                    {spaces.length > 0 && (
                      <div className="flex items-center gap-2">
                        <span className="text-xs text-muted-foreground">
                          {t('effAi.workbench.quickLaunchTarget')}
                        </span>
                        <Select value={selectedCreateSpace} onValueChange={setSelectedCreateSpace}>
                          <SelectTrigger className="h-7 w-44 text-xs">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="auto">
                              {activeSpaceId
                                ? spaces.find((s) => s.spaceId === activeSpaceId)?.name ||
                                  t('effAi.workbench.personalSpaceLabel')
                                : t('effAi.workbench.personalSpaceLabel')}
                            </SelectItem>
                            {spaces.map((sp) => (
                              <SelectItem key={sp.spaceId} value={sp.spaceId}>
                                {sp.name}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                    )}
                  </div>

                  <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
                    {enabledLaunchSuites.map((suite) => {
                      const Icon = suite.icon
                      const busy = launchingSuite === suite.key
                      return (
                        <button
                          key={suite.key}
                          type="button"
                          disabled={launchingSuite !== null}
                          onClick={() => void handleQuickLaunch(suite.key)}
                          data-testid={`workbench-launch-${suite.key}`}
                          className="group flex flex-col items-start gap-2 rounded-xl border bg-card p-3.5 text-left transition-all hover:border-primary/40 hover:shadow-xs disabled:opacity-60 cursor-pointer"
                        >
                          <span
                            className={cn(
                              'flex size-9 items-center justify-center rounded-lg transition-transform group-hover:scale-105',
                              suite.iconBg,
                            )}
                          >
                            {busy ? (
                              <Loader2 className="size-4 animate-spin" />
                            ) : (
                              <Icon className="size-4.5" />
                            )}
                          </span>
                          <div className="min-w-0">
                            <p className="truncate text-xs font-semibold text-foreground group-hover:text-primary">
                              {t(suite.labelKey)}
                            </p>
                            <p className="mt-0.5 line-clamp-1 text-[11px] text-muted-foreground">
                              {t(suite.hintKey)}
                            </p>
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </section>
              )

            case 'spaces':
              return (
                <section key="spaces" className="space-y-3" data-testid="workbench-spaces-section">
                  <div className="flex items-center justify-between">
                    <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
                      <FolderKanban className="size-4 text-primary" />
                      <span>{t('effAi.workbench.spacesTitle')}</span>
                    </h2>
                    <Link href="/spaces" className="text-xs font-medium text-primary hover:underline">
                      {t('effAi.workbench.viewAllSpaces')}
                    </Link>
                  </div>

                  {spacesQ.isLoading ? (
                    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                      <Skeleton className="h-28 rounded-xl" />
                      <Skeleton className="h-28 rounded-xl" />
                      <Skeleton className="h-28 rounded-xl" />
                    </div>
                  ) : spaces.length === 0 ? (
                    <Card>
                      <CardContent className="py-10 text-center text-sm text-muted-foreground">
                        {t('nav.noSpaces')}
                      </CardContent>
                    </Card>
                  ) : (
                    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                      {spaces.slice(0, 6).map((sp) => (
                        <Link
                          key={sp.spaceId}
                          href={
                            sp.spaceKind === 'personal'
                              ? '/drive'
                              : `/s/${encodeURIComponent(sp.spaceId)}`
                          }
                          onClick={() => setActiveSpaceId(sp.spaceId)}
                          className="group flex flex-col justify-between gap-3 rounded-xl border bg-card p-4 transition-all hover:border-primary/40 hover:shadow-xs"
                        >
                          <div className="flex items-start gap-3">
                            <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                              <FolderKanban className="size-4.5" />
                            </span>
                            <div className="min-w-0 flex-1">
                              <p className="truncate font-semibold text-foreground group-hover:text-primary">
                                {sp.name}
                              </p>
                              <p className="mt-0.5 line-clamp-1 text-xs text-muted-foreground">
                                {sp.description || sp.slug}
                              </p>
                            </div>
                          </div>

                          <div className="space-y-2">
                            <div className="flex flex-wrap gap-1">{renderSpaceBadges(sp)}</div>
                            <div className="flex items-center justify-between text-[11px] text-muted-foreground tabular-nums">
                              <span>
                                {t('effAi.workbench.statsFiles', { count: sp.fileCount ?? 0 })}
                                {typeof sp.folderCount === 'number' && sp.folderCount > 0
                                  ? ` · ${t('effAi.workbench.statsFolders', { count: sp.folderCount })}`
                                  : ''}
                              </span>
                              {typeof sp.trashRetentionDays === 'number' &&
                                sp.trashRetentionDays > 0 && (
                                  <span>
                                    {t('effAi.workbench.retentionBadge', {
                                      days: sp.trashRetentionDays,
                                    })}
                                  </span>
                                )}
                            </div>
                          </div>
                        </Link>
                      ))}
                    </div>
                  )}
                </section>
              )

            case 'bookmarks':
              return (
                <Card key="bookmarks" data-testid="workbench-bookmarks-card">
                  <CardHeader className="pb-3">
                    <CardTitle className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2">
                        <Star className="size-4 text-amber-500" />
                        <span>{t('effAi.workbench.starredTitle')}</span>
                      </span>
                      {bookmarks.length > 0 && (
                        <Badge variant="secondary" className="tabular-nums">
                          {bookmarks.length}
                        </Badge>
                      )}
                    </CardTitle>
                  </CardHeader>
                  <CardContent className="space-y-1">
                    {bookmarksQ.isLoading ? (
                      <div className="space-y-2">
                        <Skeleton className="h-9 w-full rounded-lg" />
                        <Skeleton className="h-9 w-full rounded-lg" />
                      </div>
                    ) : bookmarks.length === 0 ? (
                      <p className="py-6 text-center text-xs text-muted-foreground">
                        {t('effAi.workbench.starredEmpty')}
                      </p>
                    ) : (
                      bookmarks.slice(0, 8).map((fav) => (
                        <div
                          key={`${fav.spaceId}:${fav.nodeId}`}
                          className="group flex items-center gap-1.5 rounded-lg px-2.5 py-2 transition-colors hover:bg-muted/60"
                        >
                          <Link
                            href={`/s/${encodeURIComponent(fav.spaceId)}/${encodeURIComponent(fav.nodeId)}`}
                            className="flex min-w-0 flex-1 items-center gap-2 text-sm"
                          >
                            <FileSuiteIcon name={fav.nodeName} kind={fav.nodeKind} />
                            <span className="min-w-0 flex-1 truncate font-medium">
                              {fav.nodeName}
                            </span>
                            {fav.spaceName && (
                              <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">
                                {fav.spaceName}
                              </span>
                            )}
                          </Link>
                          {sidePeekEnabled && fav.nodeKind !== 'folder' && (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="size-6 text-muted-foreground opacity-0 transition-opacity hover:text-primary group-hover:opacity-100 focus-visible:opacity-100"
                              title={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                              aria-label={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                              onClick={(e) => {
                                e.preventDefault()
                                e.stopPropagation()
                                openInSidePeekIfEnabled({
                                  spaceId: fav.spaceId,
                                  nodeId: fav.nodeId,
                                  title: fav.nodeName,
                                  siteConfig,
                                })
                              }}
                            >
                              <PanelRightOpen className="size-3.5" />
                            </Button>
                          )}
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className="size-6 text-muted-foreground opacity-0 transition-opacity hover:text-destructive group-hover:opacity-100 focus-visible:opacity-100"
                            title={t('effAi.workbench.unstarTooltip')}
                            aria-label={t('effAi.workbench.unstarTooltip')}
                            onClick={() =>
                              unstarMut.mutate({ spaceId: fav.spaceId, nodeId: fav.nodeId })
                            }
                          >
                            <Trash2 className="size-3" />
                          </Button>
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
              )

            case 'recent':
              return (
                <Card key="recent" data-testid="workbench-recent-card">
                  <CardHeader className="pb-3">
                    <CardTitle className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2">
                        <Clock className="size-4 text-primary" />
                        <span>{t('effAi.workbench.recentTitle')}</span>
                      </span>
                      <Link
                        href="/recent"
                        className="text-xs font-normal text-primary hover:underline"
                      >
                        {t('common.open')}
                      </Link>
                    </CardTitle>
                  </CardHeader>
                  <CardContent className="space-y-1">
                    {recentQ.isLoading ? (
                      <div className="space-y-2">
                        <Skeleton className="h-9 w-full rounded-lg" />
                        <Skeleton className="h-9 w-full rounded-lg" />
                      </div>
                    ) : recent.length === 0 ? (
                      <p className="py-6 text-center text-xs text-muted-foreground">
                        {t('effAi.workbench.recentEmpty')}
                      </p>
                    ) : (
                      recent.slice(0, 8).map((node) => (
                        <div
                          key={`${node.spaceId}:${node.nodeId}`}
                          className="group flex items-center gap-1.5 rounded-lg px-2.5 py-2 text-sm transition-colors hover:bg-muted/60"
                        >
                          <Link
                            href={`/s/${encodeURIComponent(node.spaceId)}/${encodeURIComponent(node.nodeId)}`}
                            className="flex min-w-0 flex-1 items-center gap-2"
                          >
                            <FileSuiteIcon
                              name={node.name}
                              kind={node.kind}
                              mimeType={node.mimeType}
                            />
                            <div className="min-w-0 flex-1">
                              <p className="truncate font-medium">{node.name}</p>
                              {node.spaceName && (
                                <p className="truncate text-[11px] text-muted-foreground">
                                  {node.spaceName}
                                </p>
                              )}
                            </div>
                            {node.action && (
                              <Badge variant="outline" className="hidden text-[10px] sm:inline-flex">
                                {node.action === 'edit'
                                  ? t('effAi.workbench.actionEdited')
                                  : t('effAi.workbench.actionViewed')}
                              </Badge>
                            )}
                            <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                              {formatRelativeTime(node.accessedAt || node.updatedAt, i18n.language)}
                            </span>
                          </Link>
                          {sidePeekEnabled && node.kind !== 'folder' && (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="size-6 shrink-0 text-muted-foreground opacity-0 transition-opacity hover:text-primary group-hover:opacity-100 focus-visible:opacity-100"
                              title={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                              aria-label={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                              onClick={(e) => {
                                e.preventDefault()
                                e.stopPropagation()
                                openInSidePeekIfEnabled({
                                  spaceId: node.spaceId,
                                  nodeId: node.nodeId,
                                  title: node.name,
                                  siteConfig,
                                })
                              }}
                            >
                              <PanelRightOpen className="size-3.5" />
                            </Button>
                          )}
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
              )

            case 'reviews':
              return (
                <Card key="reviews" data-testid="workbench-reviews-due-card">
                  <CardHeader className="pb-3">
                    <CardTitle className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2">
                        <CalendarClock className="size-4 text-violet-600 dark:text-violet-400" />
                        <span>{t('effAi.workbench.reviewsTitle')}</span>
                      </span>
                      {reviewsDue.length > 0 && (
                        <Badge variant="warning" className="tabular-nums">
                          {reviewsDue.length}
                        </Badge>
                      )}
                    </CardTitle>
                  </CardHeader>
                  <CardContent className="divide-y">
                    {reviewsQ.isLoading ? (
                      <div className="space-y-2 py-2">
                        <Skeleton className="h-10 w-full rounded-lg" />
                        <Skeleton className="h-10 w-full rounded-lg" />
                      </div>
                    ) : reviewsDue.length === 0 ? (
                      <p className="py-6 text-center text-xs text-muted-foreground">
                        {t('effAi.workbench.reviewsEmpty')}
                      </p>
                    ) : (
                      reviewsDue.slice(0, 6).map((rev) => (
                        <div
                          key={`${rev.spaceId}:${rev.nodeId}`}
                          className="group flex items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
                        >
                          <Link
                            href={`/s/${encodeURIComponent(rev.spaceId)}/${encodeURIComponent(rev.nodeId)}`}
                            className="flex min-w-0 flex-1 items-start gap-2.5 hover:text-primary"
                          >
                            <FileText className="mt-0.5 size-4 shrink-0 text-primary" />
                            <div className="min-w-0 flex-1">
                              <p className="truncate text-sm font-medium">{rev.name}</p>
                              <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                                {rev.spaceName && (
                                  <span className="rounded bg-muted px-1.5">{rev.spaceName}</span>
                                )}
                                <span
                                  className={cn(
                                    'inline-flex items-center gap-0.5 tabular-nums',
                                    rev.overdue && 'font-medium text-destructive',
                                  )}
                                >
                                  {rev.overdue && <AlertCircle className="size-3" />}
                                  {rev.overdue
                                    ? t('effAi.workbench.reviewOverdue', {
                                        date: rev.nextReviewAt.slice(0, 10),
                                      })
                                    : t('effAi.workbench.reviewDueDate', {
                                        date: rev.nextReviewAt.slice(0, 10),
                                      })}
                                </span>
                              </div>
                            </div>
                          </Link>
                          <div className="flex shrink-0 items-center gap-1">
                            {sidePeekEnabled && (
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                className="size-7 text-muted-foreground hover:text-primary"
                                title={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                                aria-label={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                                onClick={() =>
                                  openInSidePeekIfEnabled({
                                    spaceId: rev.spaceId,
                                    nodeId: rev.nodeId,
                                    title: rev.name,
                                    siteConfig,
                                  })
                                }
                              >
                                <PanelRightOpen className="size-3.5" />
                              </Button>
                            )}
                            <Button
                              variant="outline"
                              size="sm"
                              className="h-7 shrink-0 gap-1 px-2 text-xs"
                              disabled={markReviewedMut.isPending}
                              onClick={() => markReviewedMut.mutate(rev)}
                            >
                              <CheckCircle2 className="size-3.5 text-emerald-600" />
                              <span className="hidden sm:inline">
                                {t('effAi.workbench.markReviewedBtn')}
                              </span>
                            </Button>
                          </div>
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
              )

            case 'activity':
              return (
                <Card key="activity" data-testid="workbench-activity-card">
                  <CardHeader className="pb-3">
                    <CardTitle className="flex items-center gap-2 text-sm">
                      <Activity className="size-4 text-primary" />
                      <span>{t('effAi.workbench.activityTitle')}</span>
                    </CardTitle>
                  </CardHeader>
                  <CardContent className="divide-y">
                    {activityQ.isLoading ? (
                      <div className="space-y-2 py-2">
                        <Skeleton className="h-10 w-full rounded-lg" />
                        <Skeleton className="h-10 w-full rounded-lg" />
                      </div>
                    ) : activity.length === 0 ? (
                      <p className="py-6 text-center text-xs text-muted-foreground">
                        {t('effAi.workbench.activityEmpty')}
                      </p>
                    ) : (
                      activity.slice(0, 8).map((act, idx) => {
                        const actor = act.actorAccountId ? actorsMap[act.actorAccountId] : undefined
                        const actorName =
                          actor?.nickname ||
                          actor?.username ||
                          act.actorName ||
                          t('effAi.common.unknownUser')
                        const targetTitle = act.nodeName || act.targetName || act.spaceName || ''
                        const href =
                          act.spaceId && act.nodeId
                            ? `/s/${encodeURIComponent(act.spaceId)}/${encodeURIComponent(act.nodeId)}`
                            : act.spaceId
                              ? `/s/${encodeURIComponent(act.spaceId)}`
                              : null

                        return (
                          <div
                            key={`${act.spaceId}-${act.revisionNo ?? idx}-${idx}`}
                            className="flex items-start gap-2.5 py-2.5 first:pt-0 last:pb-0"
                          >
                            <Avatar className="mt-0.5 size-6 shrink-0">
                              {actor?.avatar && (
                                <AvatarImage src={actor.avatar} alt={actorName} />
                              )}
                              <AvatarFallback className="text-[10px]">
                                {actorName.slice(0, 2).toUpperCase()}
                              </AvatarFallback>
                            </Avatar>
                            <div className="min-w-0 flex-1 text-xs">
                              <p className="leading-snug text-foreground">
                                <span className="font-semibold">{actorName}</span>{' '}
                                <span className="text-muted-foreground">
                                  {act.summary || act.op || act.action || ''}
                                </span>{' '}
                                {href && targetTitle ? (
                                  <Link
                                    href={href}
                                    className="font-medium text-primary hover:underline"
                                  >
                                    {targetTitle}
                                  </Link>
                                ) : (
                                  targetTitle && <span className="font-medium">{targetTitle}</span>
                                )}
                              </p>
                              <p className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">
                                {act.spaceName ? `${act.spaceName} · ` : ''}
                                {formatRelativeTime(act.createdAt, i18n.language)}
                              </p>
                            </div>
                          </div>
                        )
                      })
                    )}
                  </CardContent>
                </Card>
              )
          }
        }

        const isCardModule = (m: HomeModuleKey) =>
          m === 'bookmarks' || m === 'recent' || m === 'reviews' || m === 'activity'

        const blocks: React.ReactNode[] = []
        let i = 0
        while (i < activeHomeModules.length) {
          const current = activeHomeModules[i]!
          const next = activeHomeModules[i + 1]
          if (isCardModule(current) && next && isCardModule(next)) {
            blocks.push(
              <div key={`pair-${current}-${next}`} className="grid gap-6 lg:grid-cols-2">
                {renderModule(current)}
                {renderModule(next)}
              </div>,
            )
            i += 2
          } else {
            blocks.push(renderModule(current))
            i += 1
          }
        }
        return blocks
      })()}

      {/* Named Creation Fallback Dialog (when workspaceZeroModalCreation === false) */}
      <Dialog
        open={namedCreateSuite !== null}
        onOpenChange={(open) => {
          if (!open) setNamedCreateSuite(null)
        }}
      >
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('common.create')}</DialogTitle>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (!namedCreateSuite || !namedCreateTitle.trim()) return
              const suite = namedCreateSuite
              const title = namedCreateTitle.trim()
              setNamedCreateSuite(null)
              void executeSuiteCreate(suite, title)
            }}
            className="space-y-4"
          >
            <div className="space-y-1.5">
              <Label htmlFor="workbench-named-create-input">
                {t('effAi.tasks.fieldTitle', { defaultValue: 'Title' })}
              </Label>
              <Input
                id="workbench-named-create-input"
                value={namedCreateTitle}
                onChange={(e) => setNamedCreateTitle(e.target.value)}
                autoFocus
                required
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setNamedCreateSuite(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={!namedCreateTitle.trim() || launchingSuite !== null}>
                {t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
