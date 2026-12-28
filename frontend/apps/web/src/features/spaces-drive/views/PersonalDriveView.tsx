'use client'

import '../i18n'
import { useState } from 'react'
import { Link } from '@/lib/navigation'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { HardDrive, Settings2, Trash2 } from 'lucide-react'
import { spacesAPI, type SpaceNode } from '@/lib/api'
import { AclPermissionsDrawer, ShareModal } from '@/features/collaboration'
import { formatBytes } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { getSpaceUsageDetailed } from '../api'
import { FolderWorkspaceView } from '../FolderWorkspaceView'
import { ProgressBar } from '../components/ProgressBar'

export function PersonalDriveView() {
  const { t } = useTranslation('kanri')
  const [shareTarget, setShareTarget] = useState<SpaceNode | null>(null)
  const [aclTarget, setAclTarget] = useState<{ nodeId?: string; name?: string } | null>(null)

  const personalQuery = useQuery({
    queryKey: ['spaces', 'personal'],
    queryFn: ({ signal }) => spacesAPI.getPersonalSpace(signal),
  })

  const space = personalQuery.data ?? null

  const usageQuery = useQuery({
    queryKey: ['space', space?.spaceId, 'usage'],
    queryFn: ({ signal }) => getSpaceUsageDetailed(space!.spaceId, signal),
    enabled: Boolean(space?.spaceId),
  })

  const usage = usageQuery.data
  const usedBytes = usage?.totalLogicalBytes ?? usage?.logicalUsedBytes ?? usage?.usedBytes ?? 0
  const quotaBytes = usage?.effectiveQuotaBytes ?? usage?.quotaBytes ?? 0
  const pct =
    usage?.usagePercent ??
    (quotaBytes > 0 ? Math.min(100, Math.round((usedBytes / quotaBytes) * 100)) : 0)

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-4 py-6 sm:px-8" data-testid="drive-page">
      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div className="flex items-center gap-3">
          <span className="flex size-11 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <HardDrive className="size-5" />
          </span>
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">{t('shell.rail.drive')}</h1>
            <p className="mt-0.5 text-sm text-muted-foreground">
              {space?.description || t('spacesDrive.personalDriveSubtitle')}
            </p>
          </div>
        </div>

        {space && (
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" asChild>
              <Link href={`/s/${space.spaceId}/trash`}>
                <Trash2 className="size-3.5" />
                <span>{t('shell.quickLinks.trash')}</span>
              </Link>
            </Button>
            <Button variant="outline" size="sm" asChild>
              <Link href={`/s/${space.spaceId}/settings`}>
                <Settings2 className="size-3.5" />
                <span>{t('shell.quickLinks.settings')}</span>
              </Link>
            </Button>
          </div>
        )}
      </div>

      {usage && (
        <div className="grid gap-3 sm:grid-cols-3">
          <Card>
            <CardContent className="p-4">
              <p className="text-xs text-muted-foreground">{t('spacesDrive.usageFilesLabel')}</p>
              <p className="mt-1 tabular-nums text-xl font-semibold">{usage.fileCount ?? 0}</p>
            </CardContent>
          </Card>
          <Card>
            <CardContent className="p-4">
              <p className="text-xs text-muted-foreground">{t('spacesDrive.usageFoldersLabel')}</p>
              <p className="mt-1 tabular-nums text-xl font-semibold">{usage.folderCount ?? 0}</p>
            </CardContent>
          </Card>
          <Card>
            <CardContent className="space-y-1.5 p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>{t('spacesDrive.usageUsedLabel')}</span>
                {quotaBytes > 0 && <span className="tabular-nums font-medium">{Math.round(pct)}%</span>}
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

      {personalQuery.isLoading ? (
        <div className="space-y-3">
          <Skeleton className="h-10 w-full rounded-xl" />
          <Skeleton className="h-48 w-full rounded-xl" />
        </div>
      ) : space ? (
        <>
          <FolderWorkspaceView
            spaceId={space.spaceId}
            space={space}
            isPersonalDrive
            onOpenShare={(target) => setShareTarget(target)}
            onOpenAcl={(target) =>
              setAclTarget({
                nodeId: target?.nodeId,
                name: target?.name ?? space.name,
              })
            }
          />
          {shareTarget && (
            <ShareModal
              spaceId={space.spaceId}
              node={shareTarget}
              open={Boolean(shareTarget)}
              onOpenChange={(open) => !open && setShareTarget(null)}
            />
          )}
          {aclTarget && (
            <AclPermissionsDrawer
              spaceId={space.spaceId}
              nodeId={aclTarget.nodeId}
              targetName={aclTarget.name}
              open={Boolean(aclTarget)}
              onOpenChange={(open) => !open && setAclTarget(null)}
            />
          )}
        </>
      ) : (
        <Card>
          <CardContent className="py-12 text-center text-sm text-muted-foreground">
            {t('common.empty')}
          </CardContent>
        </Card>
      )}
    </div>
  )
}
