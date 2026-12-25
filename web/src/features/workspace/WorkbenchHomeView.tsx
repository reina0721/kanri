import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Progress } from '@kanri/design-system/office'
import { listMyActivity } from '@/lib/api/activity'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { getPersonalSpace } from '@/lib/api/spaces'
import type { RecentActivityItem } from '@kanri/contracts-sdk'
import { formatBytes } from '@/lib/config'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useFavoritesStore } from '@/stores/favorites'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import {
  Activity,
  ArrowRight,
  Clock,
  FilePlus2,
  FileSpreadsheet,
  FileText,
  Folder,
  FolderClosed,
  FolderKanban,
  LayoutTemplate,
  Loader2,
  Share2,
  ShieldCheck,
  Star,
  Table2,
  Tag,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { ReviewsDueWidget } from './ReviewsDueWidget'

export function WorkbenchHomeView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()

  const spaces = useSpacesStore((s) => s.spaces)
  const loadingSpaces = useSpacesStore((s) => s.loading)
  const createPolicy = useSpacesStore((s) => s.createPolicy)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const sessionCanCreate = useSessionStore((s) => s.canCreateSpace())
  const canCreateSpace = sessionCanCreate || Boolean(createPolicy?.canCreateSpace)
  const favorites = useFavoritesStore((s) => s.items)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const [activity, setActivity] = useState<RecentActivityItem[]>([])
  const [loadingActivity, setLoadingActivity] = useState(true)
  const [quickCreating, setQuickCreating] = useState<string | null>(null)

  const handleQuickCreate = async (kind: 'doc' | 'bitable' | 'sheet') => {
    setQuickCreating(kind)
    try {
      const personal = await getPersonalSpace()
      const stamp = new Date().toISOString().slice(0, 10)
      if (kind === 'doc') {
        const created = await nodesAPI.createFile(personal.spaceId, {
          name: `Untitled-${stamp}-${Math.floor(Math.random() * 900 + 100)}.md`,
          content: `# ${t('feishu.untitledDoc')}\n\n`,
          mimeType: 'text/markdown',
          changeNote: 'Quick created cloud doc',
        })
        setActiveSpaceId(personal.spaceId)
        navigate(`/s/${personal.spaceId}/node/${created.nodeId}?mode=edit`)
      } else if (kind === 'bitable') {
        const created = await nodesAPI.createFile(personal.spaceId, {
          name: `Base-${stamp}-${Math.floor(Math.random() * 900 + 100)}.kbase`,
          content: JSON.stringify({ format: 'kanri.bitable.v1' }),
          mimeType: 'application/vnd.kanri.bitable+json',
          changeNote: 'Quick created Kanri Base',
        })
        setActiveSpaceId(personal.spaceId)
        navigate(`/s/${personal.spaceId}/node/${created.nodeId}`)
      } else {
        const created = await nodesAPI.createFile(personal.spaceId, {
          name: `Sheet-${stamp}-${Math.floor(Math.random() * 900 + 100)}.ksheet`,
          content: JSON.stringify({
            format: 'kanri.sheet.v1',
            sheets: [{ id: 'sheet1', name: 'Sheet1', rows: [['', '', '', ''], ['', '', '', ''], ['', '', '', '']] }],
          }),
          mimeType: 'application/vnd.kanri.sheet+json',
          changeNote: 'Quick created online sheet',
        })
        setActiveSpaceId(personal.spaceId)
        navigate(`/s/${personal.spaceId}/node/${created.nodeId}`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setQuickCreating(null)
    }
  }

  useEffect(() => {
    let active = true
    setLoadingActivity(true)
    listMyActivity(15)
      .then((items) => {
        if (!active) return
        setActivity(items)
        void resolveIds(items.map((it) => it.actorAccountId))
      })
      .catch(() => {
        if (active) setActivity([])
      })
      .finally(() => {
        if (active) setLoadingActivity(false)
      })
    return () => {
      active = false
    }
  }, [resolveIds])

  const openSpace = (spaceId: string) => {
    setActiveSpaceId(spaceId)
    navigate(`/s/${spaceId}`)
  }

  const openNode = (spaceId: string, nodeId: string) => {
    setActiveSpaceId(spaceId)
    navigate(`/s/${spaceId}/node/${nodeId}`)
  }

  return (
    <div className="mx-auto max-w-6xl space-y-8 py-4" data-testid="workbench-home">
      <div className="space-y-1">
        <h1 className="text-2xl font-semibold tracking-tight">{t('workbench.title')}</h1>
        <p className="text-sm text-muted-foreground">{t('workbench.subtitle')}</p>
      </div>

      {/* Feishu Quick Create Bar */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-5" data-testid="workbench-quick-create">
        <button
          type="button"
          disabled={quickCreating !== null}
          onClick={() => void handleQuickCreate('doc')}
          data-testid="quick-create-doc"
          className="group flex items-center gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-left transition-all hover:border-primary/50 hover:shadow-xs disabled:opacity-60"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
            {quickCreating === 'doc' ? <Loader2 className="size-4 animate-spin" /> : <FilePlus2 className="size-4" />}
          </span>
          <span className="truncate text-xs font-semibold text-foreground group-hover:text-primary">
            {t('tree.newDoc')}
          </span>
        </button>
        <button
          type="button"
          disabled={quickCreating !== null}
          onClick={() => void handleQuickCreate('bitable')}
          data-testid="quick-create-bitable"
          className="group flex items-center gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-left transition-all hover:border-indigo-500/50 hover:shadow-xs disabled:opacity-60"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-indigo-500/10 text-indigo-600 dark:text-indigo-400">
            {quickCreating === 'bitable' ? <Loader2 className="size-4 animate-spin" /> : <Table2 className="size-4" />}
          </span>
          <span className="truncate text-xs font-semibold text-foreground group-hover:text-indigo-600 dark:group-hover:text-indigo-400">
            {t('feishu.newBitable')}
          </span>
        </button>
        <button
          type="button"
          disabled={quickCreating !== null}
          onClick={() => void handleQuickCreate('sheet')}
          data-testid="quick-create-sheet"
          className="group flex items-center gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-left transition-all hover:border-emerald-500/50 hover:shadow-xs disabled:opacity-60"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
            {quickCreating === 'sheet' ? <Loader2 className="size-4 animate-spin" /> : <FileSpreadsheet className="size-4" />}
          </span>
          <span className="truncate text-xs font-semibold text-foreground group-hover:text-emerald-600 dark:group-hover:text-emerald-400">
            {t('feishu.newOnlineSheet')}
          </span>
        </button>
        <button
          type="button"
          onClick={() => navigate('/drive')}
          data-testid="quick-open-drive"
          className="group flex items-center gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-left transition-all hover:border-primary/50 hover:shadow-xs"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-amber-500/10 text-amber-600 dark:text-amber-400">
            <FolderClosed className="size-4" />
          </span>
          <span className="truncate text-xs font-semibold text-foreground group-hover:text-primary">
            {t('feishu.rail.drive')}
          </span>
        </button>
        <button
          type="button"
          onClick={() => navigate('/templates')}
          data-testid="quick-open-templates"
          className="group flex items-center gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-left transition-all hover:border-primary/50 hover:shadow-xs col-span-2 sm:col-span-1"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-violet-500/10 text-violet-600 dark:text-violet-400">
            <LayoutTemplate className="size-4" />
          </span>
          <span className="truncate text-xs font-semibold text-foreground group-hover:text-primary">
            {t('feishu.rail.templates')}
          </span>
        </button>
      </div>

      {/* Personal Quick Views */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <button
          type="button"
          onClick={() => navigate('/recent')}
          data-testid="workbench-quick-recent"
          className="group flex items-center justify-between gap-3 rounded-xl border bg-card px-4 py-3.5 text-left transition-all hover:border-primary/50 hover:shadow-xs"
        >
          <div className="flex items-center gap-3 min-w-0">
            <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Clock className="size-4.5" />
            </div>
            <div className="min-w-0">
              <p className="text-sm font-semibold group-hover:text-primary transition-colors">
                {t('nav.recent')}
              </p>
              <p className="truncate text-xs text-muted-foreground">{t('recentView.subtitle')}</p>
            </div>
          </div>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground group-hover:text-primary" />
        </button>

        <button
          type="button"
          onClick={() => navigate('/tags')}
          data-testid="workbench-quick-tags"
          className="group flex items-center justify-between gap-3 rounded-xl border bg-card px-4 py-3.5 text-left transition-all hover:border-primary/50 hover:shadow-xs"
        >
          <div className="flex items-center gap-3 min-w-0">
            <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Tag className="size-4.5" />
            </div>
            <div className="min-w-0">
              <p className="text-sm font-semibold group-hover:text-primary transition-colors">
                {t('nav.tags')}
              </p>
              <p className="truncate text-xs text-muted-foreground">{t('tagsView.subtitle')}</p>
            </div>
          </div>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground group-hover:text-primary" />
        </button>

        <button
          type="button"
          onClick={() => navigate('/shares')}
          data-testid="workbench-quick-shares"
          className="group flex items-center justify-between gap-3 rounded-xl border bg-card px-4 py-3.5 text-left transition-all hover:border-primary/50 hover:shadow-xs"
        >
          <div className="flex items-center gap-3 min-w-0">
            <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Share2 className="size-4.5" />
            </div>
            <div className="min-w-0">
              <p className="text-sm font-semibold group-hover:text-primary transition-colors">
                {t('nav.shares')}
              </p>
              <p className="truncate text-xs text-muted-foreground">{t('myShares.subtitle')}</p>
            </div>
          </div>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground group-hover:text-primary" />
        </button>
      </div>

      {/* Visible Spaces Grid */}
      <section className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="flex items-center gap-2 text-sm font-semibold uppercase tracking-wide text-muted-foreground">
            <FolderKanban className="size-4 text-primary" />
            {t('workbench.mySpaces')}
          </h2>
        </div>

        {loadingSpaces ? (
          <div className="flex items-center justify-center py-12 text-muted-foreground">
            <Loader2 className="size-5 animate-spin" />
          </div>
        ) : spaces.length === 0 ? (
          <div className="rounded-xl border border-dashed bg-card/50 p-10 text-center space-y-2">
            <p className="text-base font-medium">{t('nav.noSpaces')}</p>
            <p className="text-sm text-muted-foreground">
              {canCreateSpace ? t('nav.noSpacesDesc') : t('nav.noSpacesDescNoCreate')}
            </p>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {spaces.map((space) => {
              const quota = space.quotaBytes ?? 0
              const used = space.logicalUsedBytes ?? 0
              const pct = quota > 0 ? Math.min(100, Math.round((used / quota) * 100)) : 0
              const warnPct = space.quotaWarningPercent || 85
              return (
                <div
                  key={space.spaceId}
                  role="button"
                  tabIndex={0}
                  onClick={() => openSpace(space.spaceId)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      openSpace(space.spaceId)
                    }
                  }}
                  className="group flex flex-col justify-between rounded-xl border bg-card p-5 text-left transition-all hover:border-primary/50 hover:shadow-sm cursor-pointer"
                  data-testid={`workbench-space-${space.slug}`}
                >
                  <div className="space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-center gap-2.5 min-w-0">
                        <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                          <FolderKanban className="size-4.5" />
                        </div>
                        <div className="min-w-0">
                          <h3 className="truncate font-semibold text-foreground group-hover:text-primary transition-colors">
                            {space.name}
                          </h3>
                          <p className="text-xs text-muted-foreground">
                            {t('workbench.foldersCount', { count: space.folderCount ?? 0 })} ·{' '}
                            {t('workbench.filesCount', { count: space.fileCount ?? 0 })}
                          </p>
                        </div>
                      </div>
                      {space.watermarkEnabled && (
                        <span
                          title={t('space.watermarkBadge')}
                          className="inline-flex shrink-0 items-center rounded-full bg-amber-500/12 p-1 text-amber-600 dark:text-amber-400"
                        >
                          <ShieldCheck className="size-3.5" />
                        </span>
                      )}
                    </div>
                    {space.description && (
                      <p className="line-clamp-2 text-xs text-muted-foreground">
                        {space.description}
                      </p>
                    )}
                  </div>

                  <div className="mt-4 space-y-2">
                    {quota > 0 && (
                      <div className="space-y-1">
                        <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                          <span>
                            {t('workbench.quotaUsed', {
                              used: formatBytes(used),
                              total: formatBytes(quota),
                            })}
                          </span>
                          <span className={pct >= warnPct ? 'text-amber-600 font-medium' : ''}>
                            {pct}%
                          </span>
                        </div>
                        <Progress value={pct} className="h-1.5" />
                      </div>
                    )}
                    <div className="flex items-center justify-between text-xs text-muted-foreground pt-1">
                      <span>{formatRelativeTime(space.updatedAt, i18n.language)}</span>
                      <span className="inline-flex items-center gap-1 font-medium text-primary opacity-80 group-hover:opacity-100">
                        {t('workbench.openSpace')}
                        <ArrowRight className="size-3.5" />
                      </span>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </section>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
        {/* Due for Review Widget */}
        <ReviewsDueWidget />

        {/* Starred Documents */}
        <section className="rounded-xl border bg-card p-5 space-y-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Star className="size-4 text-amber-500" />
            {t('workbench.starredDocs')}
          </h2>

          {favorites.length === 0 ? (
            <p className="py-6 text-center text-xs text-muted-foreground">
              {t('workbench.noStarred')}
            </p>
          ) : (
            <div className="divide-y divide-border/60">
              {favorites.slice(0, 8).map((fav) => (
                <Button
                  key={`${fav.spaceId}:${fav.nodeId}`}
                  variant="ghost"
                  className="h-auto w-full justify-between px-2 py-2.5 text-left"
                  onClick={() => openNode(fav.spaceId, fav.nodeId)}
                >
                  <span className="flex items-center gap-2.5 min-w-0">
                    {fav.nodeKind === 'folder' ? (
                      <Folder className="size-4 shrink-0 text-amber-500" />
                    ) : (
                      <FileText className="size-4 shrink-0 text-primary" />
                    )}
                    <span className="min-w-0">
                      <span className="block truncate text-sm font-medium">{fav.nodeName}</span>
                      {fav.spaceName && (
                        <span className="block truncate text-xs text-muted-foreground">
                          {fav.spaceName}
                        </span>
                      )}
                    </span>
                  </span>
                  <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                </Button>
              ))}
            </div>
          )}
        </section>

        {/* Recent Activity Feed */}
        <section className="rounded-xl border bg-card p-5 space-y-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Activity className="size-4 text-primary" />
            {t('workbench.recentActivity')}
          </h2>

          {loadingActivity ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
            </div>
          ) : activity.length === 0 ? (
            <p className="py-6 text-center text-xs text-muted-foreground">
              {t('workbench.noActivity')}
            </p>
          ) : (
            <div className="divide-y divide-border/60">
              {activity.slice(0, 10).map((item) => {
                const actor = item.actorAccountId ? usersById[item.actorAccountId] : undefined
                const actorName = actor?.nickname || actor?.username || ''
                const initial = (actorName[0] || 'K').toUpperCase()
                return (
                  <button
                    key={`${item.spaceId}:${item.revisionNo}`}
                    type="button"
                    onClick={() => openSpace(item.spaceId)}
                    className="flex w-full items-start gap-3 py-2.5 px-1 text-left hover:bg-accent/40 rounded-md transition-colors"
                  >
                    <Avatar className="h-7 w-7 mt-0.5 shrink-0">
                      {actor?.avatar && (
                        <AvatarImage src={resolveApiUrl(actor.avatar)} alt={actorName} />
                      )}
                      <AvatarFallback className="text-[11px]">{initial}</AvatarFallback>
                    </Avatar>
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <p className="text-sm text-foreground line-clamp-1">{item.summary}</p>
                      <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                        {item.spaceName && (
                          <span className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                            {item.spaceName}
                          </span>
                        )}
                        {actorName && <span>{actorName}</span>}
                        <span>·</span>
                        <span>{formatRelativeTime(item.createdAt, i18n.language)}</span>
                      </div>
                    </div>
                  </button>
                )
              })}
            </div>
          )}
        </section>
      </div>
    </div>
  )
}
