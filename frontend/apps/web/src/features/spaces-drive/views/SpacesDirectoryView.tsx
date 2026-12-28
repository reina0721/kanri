'use client'

import '../i18n'
import { useMemo, useState } from 'react'
import { Link } from '@/lib/navigation'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  Archive,
  CheckCircle2,
  FolderKanban,
  HardDrive,
  Plus,
  Search,
  Shield,
  ShieldAlert,
  Users,
  X,
} from 'lucide-react'
import { spacesAPI } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { SpaceExtended } from '../types'
import { RetentionBadges, useSpaceRetentionStatus } from '../components/RetentionBadges'

type SpaceFilterTab = 'all' | 'team' | 'co_governed' | 'personal'

function SpaceRetentionChip({ spaceId }: { spaceId: string }) {
  const { status } = useSpaceRetentionStatus(spaceId)
  return <RetentionBadges status={status} />
}

export function SpacesDirectoryView() {
  const { t } = useTranslation('kanri')
  const { canCreateSpace: permCanCreate } = useBootstrap()
  const setCreateOpen = useWorkspaceUiStore((s) => s.setCreateSpaceDialogOpen)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)

  const [includeArchived, setIncludeArchived] = useState(false)
  const [filterTab, setFilterTab] = useState<SpaceFilterTab>('all')
  const [searchQuery, setSearchQuery] = useState('')

  const spacesQuery = useQuery({
    queryKey: ['spaces', { includeArchived }],
    queryFn: ({ signal }) => spacesAPI.listSpaces({ pageSize: 200, includeArchived, signal }),
  })

  const policyQuery = useQuery({
    queryKey: ['spaces', 'create-policy'],
    queryFn: ({ signal }) => spacesAPI.getSpaceCreatePolicy(signal),
    staleTime: 60_000,
  })

  const canCreateSpace = permCanCreate || Boolean(policyQuery.data?.canCreateSpace)
  const allSpaces = (spacesQuery.data?.items ?? []) as SpaceExtended[]

  const counts = useMemo(() => {
    let team = 0
    let coGoverned = 0
    let personal = 0
    for (const sp of allSpaces) {
      if (sp.spaceKind === 'personal') {
        personal += 1
      } else {
        team += 1
        if ((sp.coOwnerTeamIds?.length ?? 0) > 0) coGoverned += 1
      }
    }
    return { all: allSpaces.length, team, coGoverned, personal }
  }, [allSpaces])

  const filteredSpaces = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return allSpaces.filter((sp) => {
      if (filterTab === 'personal' && sp.spaceKind !== 'personal') return false
      if (filterTab === 'team' && sp.spaceKind === 'personal') return false
      if (
        filterTab === 'co_governed' &&
        (sp.spaceKind === 'personal' || (sp.coOwnerTeamIds?.length ?? 0) === 0)
      ) {
        return false
      }
      if (!q) return true
      const hay = [
        sp.name,
        sp.slug,
        sp.description,
        sp.ownerTeamName,
        ...(sp.coOwnerTeamNames ?? []),
        sp.ownerAccountName,
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      return hay.includes(q)
    })
  }, [allSpaces, filterTab, searchQuery])

  const renderHealthBadge = (sp: SpaceExtended) => {
    if (sp.spaceKind === 'personal') return null
    const health = sp.governanceHealth
    if (!health) return null
    if (health.status === 'healthy') {
      return (
        <Badge variant="success" className="gap-1 text-[10px]">
          <CheckCircle2 className="size-2.5" />
          <span>{t('spacesDrive.healthHealthy')}</span>
        </Badge>
      )
    }
    const isOrphan = health.status === 'orphan'
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <Badge variant={isOrphan ? 'destructive' : 'warning'} className="gap-1 text-[10px]">
            {isOrphan ? (
              <ShieldAlert className="size-2.5" />
            ) : (
              <AlertTriangle className="size-2.5" />
            )}
            <span>
              {isOrphan ? t('spacesDrive.healthOrphan') : t('spacesDrive.healthWarning')}
            </span>
          </Badge>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs space-y-1">
          <p className="font-semibold">
            {isOrphan ? t('space.health.orphanTitle') : t('space.health.warningTitle')}
          </p>
          <ul className="list-disc pl-3.5 text-[11px]">
            {health.issues.map((issue) => (
              <li key={issue}>{t(`space.health.issues.${issue}`, { defaultValue: issue })}</li>
            ))}
          </ul>
        </TooltipContent>
      </Tooltip>
    )
  }

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-4 py-6 sm:px-8" data-testid="spaces-page">
      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div>
          <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
            <FolderKanban className="size-6 text-primary" />
            <span>{t('shell.rail.spaces')}</span>
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">
            {t('spacesDrive.directorySubtitle')}
          </p>
        </div>
        {canCreateSpace && (
          <Button size="sm" onClick={() => setCreateOpen(true)} data-testid="spaces-create-btn">
            <Plus className="size-4" />
            <span>{t('nav.createSpace')}</span>
          </Button>
        )}
      </div>

      {/* Filter & Search Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1 rounded-lg border bg-muted/30 p-0.5 text-xs">
          {(
            [
              { id: 'all', label: t('spacesDrive.filterAll'), count: counts.all },
              { id: 'team', label: t('spacesDrive.filterTeam'), count: counts.team },
              {
                id: 'co_governed',
                label: t('spacesDrive.filterCoGoverned'),
                count: counts.coGoverned,
              },
              { id: 'personal', label: t('spacesDrive.filterPersonal'), count: counts.personal },
            ] as Array<{ id: SpaceFilterTab; label: string; count: number }>
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setFilterTab(tab.id)}
              data-testid={`spaces-filter-${tab.id}`}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 font-medium transition-colors cursor-pointer',
                filterTab === tab.id
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <span>{tab.label}</span>
              <span className="tabular-nums opacity-70">{tab.count}</span>
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <div className="relative w-60 sm:w-72">
            <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('spacesDrive.searchSpacesPlaceholder')}
              className="h-8 pl-8 pr-7 text-xs"
              data-testid="spaces-search-input"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                aria-label={t('search.clearFilters')}
                className="absolute right-2 top-2 text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <Switch
              checked={includeArchived}
              onCheckedChange={setIncludeArchived}
              data-testid="spaces-archived-switch"
            />
            <span>{t('spaceSettings.showArchivedToggle')}</span>
          </label>
        </div>
      </div>

      {spacesQuery.isLoading ? (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <Skeleton className="h-40 rounded-xl" />
          <Skeleton className="h-40 rounded-xl" />
          <Skeleton className="h-40 rounded-xl" />
        </div>
      ) : allSpaces.length === 0 ? (
        <Card>
          <CardContent className="space-y-3 py-14 text-center">
            <FolderKanban className="mx-auto size-10 text-muted-foreground/50" />
            <p className="text-sm font-medium">{t('nav.noSpaces')}</p>
            <p className="text-xs text-muted-foreground">
              {canCreateSpace ? t('nav.noSpacesDesc') : t('nav.noSpacesDescNoCreate')}
            </p>
            {canCreateSpace && (
              <Button size="sm" onClick={() => setCreateOpen(true)}>
                <Plus className="size-4" />
                <span>{t('shell.workspace.createFirstSpace')}</span>
              </Button>
            )}
          </CardContent>
        </Card>
      ) : filteredSpaces.length === 0 ? (
        <Card>
          <CardContent className="space-y-2 py-12 text-center text-sm text-muted-foreground">
            <p>{t('spacesDrive.noResultsForFilter')}</p>
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setSearchQuery('')
                setFilterTab('all')
              }}
            >
              {t('search.clearFilters')}
            </Button>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {filteredSpaces.map((sp) => {
            const isArchived = Boolean(sp.archived || sp.archivedAt)
            const isPersonal = sp.spaceKind === 'personal'
            const isCoGoverned = (sp.coOwnerTeamIds?.length ?? 0) > 0
            return (
              <article
                key={sp.spaceId}
                className={cn(
                  'group relative flex flex-col justify-between rounded-xl border bg-card p-5 transition-all hover:border-primary/40 hover:shadow-sm',
                  isArchived && 'opacity-75',
                )}
                data-testid={`space-card-${sp.spaceId}`}
              >
                <div className="space-y-2.5">
                  <div className="flex items-start justify-between gap-2">
                    <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
                      {isPersonal ? (
                        <HardDrive className="size-5" />
                      ) : (
                        <FolderKanban className="size-5" />
                      )}
                    </span>
                    <div className="relative z-10 flex flex-wrap justify-end gap-1">
                      {isArchived && (
                        <Badge variant="secondary" className="gap-1 text-[10px]">
                          <Archive className="size-2.5" />
                          <span>{t('spaceSettings.archivedBadge')}</span>
                        </Badge>
                      )}
                      {isPersonal && (
                        <Badge variant="secondary" className="text-[10px]">
                          {t('shell.quickLinks.personalSpace')}
                        </Badge>
                      )}
                      {isCoGoverned && (
                        <Badge variant="outline" className="gap-1 text-[10px]">
                          <Users className="size-2.5" />
                          <span>{t('space.coGovernedShort')}</span>
                        </Badge>
                      )}
                      {sp.watermarkEnabled && (
                        <Badge variant="warning" className="gap-1 text-[10px]">
                          <Shield className="size-2.5" />
                          <span>{t('space.watermarkBadge')}</span>
                        </Badge>
                      )}
                      {renderHealthBadge(sp)}
                      <SpaceRetentionChip spaceId={sp.spaceId} />
                    </div>
                  </div>

                  <div>
                    <h2 className="truncate font-semibold group-hover:text-primary">
                      <Link
                        href={isPersonal ? '/drive' : `/s/${sp.spaceId}`}
                        onClick={() => setActiveSpaceId(sp.spaceId)}
                        className="after:absolute after:inset-0 after:z-0"
                      >
                        {sp.name}
                      </Link>
                    </h2>
                    <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                      {sp.description || sp.slug}
                    </p>
                  </div>
                </div>

                <div className="mt-4 flex items-center justify-between gap-2 border-t pt-3 text-xs text-muted-foreground">
                  <span className="truncate">
                    {[sp.ownerTeamName, ...(sp.coOwnerTeamNames ?? [])]
                      .filter(Boolean)
                      .join(' · ') ||
                      sp.ownerAccountName ||
                      sp.slug}
                  </span>
                  <span className="shrink-0 font-medium text-primary">
                    {t('workbench.openSpace')}
                  </span>
                </div>
              </article>
            )
          })}
        </div>
      )}
    </div>
  )
}
