import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import * as approvalsAPI from '@/lib/api/approvals'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import type { ApprovalRequest } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { QueryClient, QueryClientContext, useQuery } from '@tanstack/react-query'
import { AlertTriangle, CheckSquare, Clock, FileText, Loader2, RefreshCw } from 'lucide-react'
import { useContext, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ApprovalDetailModal } from './ApprovalDetailModal'
import { getActiveStage, getStageProgress, isStageOverdue } from './approvalUtils'

export type ApprovalsTab = 'pending_my_review' | 'submitted' | 'space'

interface ApprovalsDrawerProps {
  open: boolean
  spaceId?: string | null
  initialTab?: ApprovalsTab
  onClose: () => void
}

export function ApprovalsDrawer({
  open,
  spaceId,
  initialTab = 'pending_my_review',
  onClose,
}: ApprovalsDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const [tab, setTab] = useState<ApprovalsTab>(initialTab)
  const [statusFilter, setStatusFilter] = useState<string>('')
  const [selected, setSelected] = useState<ApprovalRequest | null>(null)
  const defaultPageSize = useSiteConfigStore((s) => s.config.portal.defaultPageSize || 50)
  const appQueryClient = useContext(QueryClientContext)
  const fallbackQueryClient = useMemo(
    () =>
      appQueryClient
        ? undefined
        : new QueryClient({ defaultOptions: { queries: { retry: false } } }),
    [appQueryClient],
  )
  const activeQueryClient = appQueryClient ?? fallbackQueryClient

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  useEffect(() => {
    if (open) {
      setTab(initialTab === 'space' && !spaceId ? 'pending_my_review' : initialTab)
    }
  }, [open, initialTab, spaceId])

  const approvalsQ = useQuery(
    {
      queryKey: ['approvals-list', tab, spaceId ?? '', statusFilter, defaultPageSize],
      enabled: open,
      queryFn: async ({ signal }) => {
        if (tab === 'space' && spaceId) {
          return approvalsAPI.listSpaceApprovals(spaceId, {
            status: statusFilter || undefined,
            page: 1,
            pageSize: defaultPageSize,
            signal,
          })
        }
        return approvalsAPI.listMyApprovals({
          role: tab === 'submitted' ? 'submitted' : 'pending_my_review',
          status: statusFilter || (tab === 'pending_my_review' ? 'pending' : undefined),
          page: 1,
          pageSize: defaultPageSize,
          signal,
        })
      },
      retry: false,
    },
    activeQueryClient,
  )

  useEffect(() => {
    if (approvalsQ.isError && approvalsQ.error) {
      toast.error(mapApiError(approvalsQ.error, t('common.unknownError')).message)
    }
  }, [approvalsQ.isError, approvalsQ.error, t])

  const items = useMemo(() => approvalsQ.data?.items ?? [], [approvalsQ.data])
  const loading = approvalsQ.isFetching

  useEffect(() => {
    if (items.length > 0) {
      void resolveIds(items.map((it) => it.submitterAccountId))
    }
  }, [items, resolveIds])

  const loadList = () => approvalsQ.refetch()

  const renderList = () => {
    if (loading && items.length === 0) {
      return (
        <div className="flex justify-center py-12">
          <Loader2 className="size-5 animate-spin text-muted-foreground" />
        </div>
      )
    }
    if (items.length === 0) {
      return (
        <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
          {t('approvals.emptyList')}
        </div>
      )
    }
    return (
      <div className="space-y-2">
        {items.map((req) => {
          const submitter = usersById[req.submitterAccountId]
          const submitterName =
            submitter?.nickname || submitter?.username || req.submitterAccountId.slice(0, 8)
          const progress = getStageProgress(req)
          const activeStage = getActiveStage(req)
          const overdue = activeStage ? isStageOverdue(activeStage) : false

          return (
            <button
              key={req.requestId}
              type="button"
              onClick={() => setSelected(req)}
              className="flex w-full items-start justify-between gap-3 rounded-xl border bg-card p-3.5 text-left transition-colors hover:border-primary/40 hover:bg-muted/30"
              data-testid={`approval-row-${req.requestId}`}
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <FileText className="size-4 shrink-0 text-primary" />
                  <span className="truncate text-sm font-medium">
                    {req.title || req.targetName || req.requestId}
                  </span>
                  <span className="rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium">
                    {t(`approvals.status.${req.status}`, { defaultValue: req.status })}
                  </span>
                  {progress.isMultiStage && (
                    <span className="rounded-full bg-primary/10 px-2 py-0.5 text-[10px] font-medium text-primary">
                      {t('approvals.stageCounter', {
                        current: Math.min(progress.activeIndex + 1, progress.total),
                        total: progress.total,
                      })}
                    </span>
                  )}
                  {(overdue || req.escalationCount > 0) && req.status === 'pending' && (
                    <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300">
                      <AlertTriangle className="size-2.5" />
                      {t('approvals.slaAlertBadge')}
                    </span>
                  )}
                </div>
                {req.changeNote && (
                  <p className="line-clamp-1 text-xs text-muted-foreground">{req.changeNote}</p>
                )}
                <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                  <span className="inline-flex items-center gap-1">
                    <Avatar className="h-4 w-4">
                      {submitter?.avatar && (
                        <AvatarImage src={resolveApiUrl(submitter.avatar)} alt={submitterName} />
                      )}
                      <AvatarFallback className="text-[9px]">
                        {submitterName[0]?.toUpperCase()}
                      </AvatarFallback>
                    </Avatar>
                    <span>{submitterName}</span>
                  </span>
                  {spacesById[req.spaceId] && (
                    <span className="rounded bg-muted px-1.5 py-0.5">
                      {spacesById[req.spaceId]}
                    </span>
                  )}
                  <span className="inline-flex items-center gap-1">
                    <Clock className="size-3" />
                    {formatRelativeTime(req.createdAt, i18n.language)}
                  </span>
                </div>
              </div>
            </button>
          )
        })}
      </div>
    )
  }

  return (
    <>
      <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
        <DialogContent
          className="max-h-[85vh] overflow-y-auto sm:max-w-3xl"
          data-testid="approvals-drawer"
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <CheckSquare className="size-4 text-primary" />
              <span>{t('approvals.workbenchTitle')}</span>
            </DialogTitle>
          </DialogHeader>

          <Tabs value={tab} onValueChange={(v) => setTab(v as ApprovalsTab)} className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <TabsList>
                <TabsTrigger value="pending_my_review" data-testid="approvals-tab-pending">
                  {t('approvals.tabPendingReview')}
                </TabsTrigger>
                <TabsTrigger value="submitted" data-testid="approvals-tab-submitted">
                  {t('approvals.tabMySubmissions')}
                </TabsTrigger>
                {spaceId && (
                  <TabsTrigger value="space" data-testid="approvals-tab-space">
                    {t('approvals.tabSpaceApprovals')}
                  </TabsTrigger>
                )}
              </TabsList>

              <div className="flex items-center gap-2">
                <select
                  value={statusFilter}
                  onChange={(e) => setStatusFilter(e.target.value)}
                  className="h-8 rounded-md border border-input bg-background px-2 text-xs"
                  aria-label={t('approvals.statusFilterLabel')}
                  data-testid="approvals-status-filter"
                >
                  <option value="">{t('approvals.statusAll')}</option>
                  <option value="pending">{t('approvals.status.pending')}</option>
                  <option value="approved">{t('approvals.status.approved')}</option>
                  <option value="rejected">{t('approvals.status.rejected')}</option>
                  <option value="withdrawn">{t('approvals.status.withdrawn')}</option>
                  <option value="expired">{t('approvals.status.expired')}</option>
                </select>
                <Button
                  type="button"
                  size="icon"
                  variant="outline"
                  className="h-8 w-8"
                  onClick={() => void loadList()}
                  aria-label={t('common.refresh')}
                >
                  <RefreshCw className={`size-3.5 ${loading ? 'animate-spin' : ''}`} />
                </Button>
              </div>
            </div>

            <TabsContent value="pending_my_review">{renderList()}</TabsContent>
            <TabsContent value="submitted">{renderList()}</TabsContent>
            {spaceId && <TabsContent value="space">{renderList()}</TabsContent>}
          </Tabs>
        </DialogContent>
      </Dialog>

      {selected && (
        <ApprovalDetailModal
          open
          onOpenChange={(o) => !o && setSelected(null)}
          spaceId={selected.spaceId}
          requestId={selected.requestId}
          initialRequest={selected}
          onUpdated={(updated) => {
            activeQueryClient?.setQueryData<{ items?: ApprovalRequest[]; total?: number }>(
              ['approvals-list', tab, spaceId ?? '', statusFilter, defaultPageSize],
              (prev) =>
                prev?.items
                  ? {
                      ...prev,
                      items: prev.items.map((it) =>
                        it.requestId === updated.requestId ? updated : it,
                      ),
                    }
                  : prev,
            )
            void activeQueryClient?.invalidateQueries({ queryKey: ['approvals-list'] })
            setSelected(updated)
          }}
        />
      )}
    </>
  )
}
