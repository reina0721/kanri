'use client'

import '../i18n'
import React, { useEffect, useMemo } from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  Archive,
  FileSpreadsheet,
  FileText,
  FolderKanban,
  GitFork,
  ListChecks,
  PenTool,
  Settings2,
  Shield,
  Table2,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { KanriApiError, mapApiError, nodesAPI, spacesAPI, type SpaceNode } from '@/lib/api'
import { spaceQueries } from '@/lib/queries/workspaceQueries'
import { localSearchIndex } from '@/lib/search/localSearchIndex'
import { useBootstrap } from '@/providers/AppProviders'
import { formatBytes } from '@/lib/utils'
import {
  AccessRequestGateView,
  AclPermissionsDrawer,
  ShareModal,
} from '@/features/collaboration'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { getSpaceUsageDetailed } from '../api'
import { hasCapability, isNodePinned, type SpaceExtended, type SpaceNodeExtended } from '../types'
import { FolderWorkspaceView } from '../FolderWorkspaceView'
import { ProgressBar } from '../components/ProgressBar'
import { RetentionBadges, useSpaceRetentionStatus } from '../components/RetentionBadges'
import { SpaceOverviewPortal } from '../components/SpaceOverviewPortal'

const QUICK_SUITES = [
  {
    key: 'doc',
    ext: '.md',
    mimeType: 'text/markdown',
    icon: FileText,
    color: 'text-blue-500',
    labelKey: 'spacesDrive.suiteDoc',
    content: '# Untitled\n\n',
  },
  {
    key: 'sheet',
    ext: '.ksheet',
    mimeType: 'application/vnd.kanri.sheet+json',
    icon: FileSpreadsheet,
    color: 'text-emerald-600',
    labelKey: 'spacesDrive.suiteSheet',
    content: JSON.stringify(
      { version: 1, sheets: [{ id: 'sheet-1', name: 'Sheet 1', cellData: {} }] },
      null,
      2,
    ),
  },
  {
    key: 'bitable',
    ext: '.kbase',
    mimeType: 'application/vnd.kanri.bitable+json',
    icon: Table2,
    color: 'text-indigo-500',
    labelKey: 'spacesDrive.suiteBitable',
    content: JSON.stringify({ version: 1, tables: [] }, null, 2),
  },
  {
    key: 'form',
    ext: '.kform',
    mimeType: 'application/vnd.kanri.form+json',
    icon: ListChecks,
    color: 'text-violet-500',
    labelKey: 'spacesDrive.suiteForm',
    content: JSON.stringify({ version: 1, title: 'Untitled Form', fields: [] }, null, 2),
  },
  {
    key: 'whiteboard',
    ext: '.kboard',
    mimeType: 'application/vnd.kanri.whiteboard+json',
    icon: PenTool,
    color: 'text-pink-500',
    labelKey: 'spacesDrive.suiteWhiteboard',
    content: JSON.stringify({ type: 'excalidraw', version: 2, elements: [], appState: {} }, null, 2),
  },
  {
    key: 'mindnote',
    ext: '.kmind',
    mimeType: 'application/vnd.kanri.mindnote+json',
    icon: GitFork,
    color: 'text-cyan-600',
    labelKey: 'spacesDrive.suiteMindnote',
    content: JSON.stringify(
      { version: 1, root: { id: 'root', text: 'Central Topic', children: [] } },
      null,
      2,
    ),
  },
] as const

export function SpaceOverviewView({ spaceId }: { spaceId: string }) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const [shareTarget, setShareTarget] = React.useState<SpaceNode | null>(null)
  const [aclTarget, setAclTarget] = React.useState<{ nodeId?: string; name?: string } | null>(null)

  const spaceQuery = useQuery({
    queryKey: ['space', spaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(spaceId, signal),
    enabled: Boolean(spaceId),
  })

  const usageQuery = useQuery({
    queryKey: ['space', spaceId, 'usage'],
    queryFn: ({ signal }) => getSpaceUsageDetailed(spaceId, signal),
    enabled: Boolean(spaceId),
  })

  const rootTreeQuery = useQuery({
    ...spaceQueries.tree(spaceId, 'root', 1),
    enabled: Boolean(spaceId),
  })

  const retention = useSpaceRetentionStatus(spaceId)

  const space = (spaceQuery.data as SpaceExtended | undefined) ?? null
  const usage = usageQuery.data

  useEffect(() => {
    const items = rootTreeQuery.data?.items
    if (!spaceId || !items || items.length === 0) return
    localSearchIndex.upsertNodes(spaceId, space?.name ?? '', items)
  }, [spaceId, space?.name, rootTreeQuery.data?.items])
  const pinnedNodes = useMemo(
    () => ((rootTreeQuery.data?.items as SpaceNodeExtended[]) ?? []).filter(isNodePinned),
    [rootTreeQuery.data?.items],
  )

  const canCreate = !space?.effectiveCapabilities || hasCapability(space.effectiveCapabilities, 'create')
  const canManage = !space?.effectiveCapabilities || hasCapability(space.effectiveCapabilities, 'manage_acl')

  const usedBytes = usage?.totalLogicalBytes ?? usage?.logicalUsedBytes ?? usage?.usedBytes ?? 0
  const quotaBytes = usage?.effectiveQuotaBytes ?? usage?.quotaBytes ?? 0
  const fileCount = usage?.fileCount ?? space?.fileCount ?? 0
  const folderCount = usage?.folderCount ?? space?.folderCount ?? 0
  const pct =
    usage?.usagePercent ??
    (quotaBytes > 0 ? Math.min(100, Math.round((usedBytes / quotaBytes) * 100)) : 0)

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const visibleQuickSuites = useMemo(() => {
    if (!enabledSuites || enabledSuites.length === 0) return QUICK_SUITES
    const allowed = new Set<string>(enabledSuites)
    return QUICK_SUITES.filter((suite) => allowed.has(suite.key))
  }, [enabledSuites])

  const handleQuickCreateSuite = async (suite: (typeof QUICK_SUITES)[number]) => {
    const stamp = new Date().toISOString().slice(0, 10)
    const label = t(suite.labelKey)
    const filename = `${label}-${stamp}-${Math.random().toString(36).slice(2, 5)}${suite.ext}`
    try {
      const created = await nodesAPI.createFile(spaceId, {
        name: filename,
        content: suite.content,
        mimeType: suite.mimeType,
        changeNote: `Created ${filename}`,
      })
      await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      toast.success(t('shell.createMenu.createSuccess', { name: created.name }))
      router.push(`/s/${spaceId}/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleUnpin = async (node: SpaceNodeExtended) => {
    try {
      await nodesAPI.pinNode(spaceId, node.nodeId, false)
      await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      toast.success(t('feishu.unpinnedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  if (spaceQuery.isLoading) {
    return (
      <div className="mx-auto max-w-6xl space-y-5 px-4 py-6 sm:px-8">
        <Skeleton className="h-14 w-72 rounded-xl" />
        <div className="grid gap-3 sm:grid-cols-3">
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
        </div>
        <Skeleton className="h-64 rounded-xl" />
      </div>
    )
  }

  if (spaceQuery.isError) {
    const err = spaceQuery.error
    const isForbidden =
      err instanceof KanriApiError &&
      (err.status === 403 || err.code.includes('forbidden') || err.code.includes('access_denied'))
    if (isForbidden) {
      return (
        <div className="mx-auto max-w-3xl px-4 py-12 sm:px-8">
          <AccessRequestGateView
            spaceId={spaceId}
            errorMessage={mapApiError(err).message}
            onApproved={() => {
              void spaceQuery.refetch()
              void rootTreeQuery.refetch()
              void queryClient.invalidateQueries({ queryKey: ['spaces'] })
            }}
          />
        </div>
      )
    }
  }

  return (
    <div
      className="mx-auto max-w-6xl space-y-6 px-4 py-6 sm:px-8"
      data-testid="space-overview-page"
    >
      {/* Space Header */}
      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div className="flex min-w-0 items-start gap-3">
          <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <FolderKanban className="size-5" />
          </span>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-2xl font-semibold tracking-tight">
                {space?.name || spaceId}
              </h1>
              {(space?.archived || space?.archivedAt) && (
                <Badge variant="secondary" className="gap-1">
                  <Archive className="size-3" />
                  <span>{t('spaceSettings.archivedBadge')}</span>
                </Badge>
              )}
              {space?.watermarkEnabled && (
                <Badge variant="warning" className="gap-1">
                  <Shield className="size-3" />
                  <span>{t('space.watermarkBadge')}</span>
                </Badge>
              )}
              {space?.governanceHealth && space.governanceHealth.status !== 'healthy' && (
                <Badge
                  variant={space.governanceHealth.status === 'orphan' ? 'destructive' : 'warning'}
                  className="gap-1"
                >
                  <AlertTriangle className="size-3" />
                  <span>
                    {space.governanceHealth.status === 'orphan'
                      ? t('spacesDrive.healthOrphan')
                      : t('spacesDrive.healthWarning')}
                  </span>
                </Badge>
              )}
              <RetentionBadges status={retention.status} />
            </div>
            {space?.description && (
              <p className="text-sm text-muted-foreground">{space.description}</p>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {canManage && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => setAclTarget({ name: space?.name || spaceId })}
            >
              <Shield className="size-3.5" />
              <span>{t('acl.title', 'Permissions')}</span>
            </Button>
          )}
          <Button variant="outline" size="sm" asChild>
            <Link href={`/s/${spaceId}/trash`}>
              <Trash2 className="size-3.5" />
              <span>{t('shell.quickLinks.trash')}</span>
            </Link>
          </Button>
          {canManage && (
            <Button variant="outline" size="sm" asChild>
              <Link href={`/s/${spaceId}/settings`}>
                <Settings2 className="size-3.5" />
                <span>{t('shell.quickLinks.settings')}</span>
              </Link>
            </Button>
          )}
        </div>
      </div>

      {/* Space Overview Portal (Cover, Announcement, Pinned Docs) */}
      {space && (
        <SpaceOverviewPortal
          space={space}
          pinnedNodes={pinnedNodes}
          onUnpin={canCreate ? (node) => void handleUnpin(node) : undefined}
        />
      )}

      {/* Storage Usage Summary Bar */}
      {usage && (
        <div className="grid gap-3 sm:grid-cols-3" data-testid="space-usage-summary-bar">
          <Card>
            <CardContent className="p-4">
              <p className="text-xs text-muted-foreground">{t('spacesDrive.usageFilesLabel')}</p>
              <p className="mt-1 tabular-nums text-xl font-semibold">{fileCount}</p>
            </CardContent>
          </Card>
          <Card>
            <CardContent className="p-4">
              <p className="text-xs text-muted-foreground">{t('spacesDrive.usageFoldersLabel')}</p>
              <p className="mt-1 tabular-nums text-xl font-semibold">{folderCount}</p>
            </CardContent>
          </Card>
          <Card>
            <CardContent className="space-y-1.5 p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>{t('spacesDrive.usageUsedLabel')}</span>
                {quotaBytes > 0 && (
                  <span
                    className={`tabular-nums font-medium ${usage.warningTriggered ? 'text-amber-600' : ''}`}
                  >
                    {Math.round(pct)}%
                  </span>
                )}
              </div>
              <p className="tabular-nums text-lg font-semibold">
                {quotaBytes > 0
                  ? `${formatBytes(usedBytes)} / ${formatBytes(quotaBytes)}`
                  : formatBytes(usedBytes)}
              </p>
              {quotaBytes > 0 && <ProgressBar value={pct} className="h-1.5" />}
            </CardContent>
          </Card>
        </div>
      )}

      {/* Quick Suite Creation Bar */}
      {canCreate && visibleQuickSuites.length > 0 && (
        <div
          className="flex flex-wrap items-center gap-2 rounded-xl border bg-muted/20 px-3.5 py-2.5"
          data-testid="space-quick-suite-bar"
        >
          <span className="mr-1 text-xs font-medium text-muted-foreground">
            {t('spacesDrive.quickCreateLabel')}:
          </span>
          {visibleQuickSuites.map((suite) => {
            const Icon = suite.icon
            return (
              <Button
                key={suite.key}
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1.5 bg-background text-xs"
                onClick={() => void handleQuickCreateSuite(suite)}
              >
                <Icon className={`size-3.5 ${suite.color}`} />
                <span>{t(suite.labelKey)}</span>
              </Button>
            )
          })}
        </div>
      )}

      {/* Root Folder Workspace */}
      <FolderWorkspaceView
        spaceId={spaceId}
        space={space ?? undefined}
        onOpenShare={(target) => setShareTarget(target)}
        onOpenAcl={(target) =>
          setAclTarget({
            nodeId: target?.nodeId,
            name: target?.name ?? space?.name,
          })
        }
      />

      {shareTarget && (
        <ShareModal
          spaceId={spaceId}
          node={shareTarget}
          open={Boolean(shareTarget)}
          onOpenChange={(open) => !open && setShareTarget(null)}
        />
      )}

      {aclTarget && (
        <AclPermissionsDrawer
          spaceId={spaceId}
          nodeId={aclTarget.nodeId}
          targetName={aclTarget.name}
          open={Boolean(aclTarget)}
          onOpenChange={(open) => !open && setAclTarget(null)}
        />
      )}
    </div>
  )
}
