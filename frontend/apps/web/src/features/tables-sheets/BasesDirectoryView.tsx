'use client'

import './i18n'

import { useMemo, useState, type FormEvent } from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpDown,
  Bug,
  Calendar,
  FolderKanban,
  Handshake,
  Loader2,
  Plus,
  Search,
  Sparkles,
  Table2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, spacesAPI, workspaceAPI } from '@/lib/api'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn, formatRelativeTime, validateWindowsFilename } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { createBitableField, createBitableView, getBitableSnapshot } from './api'
import { BASE_TEMPLATES, type BaseTemplateId } from './helpers'

export interface BasesDirectoryViewProps {
  initialSpaceId?: string
}

function TemplateIcon({ id, className = 'size-4' }: { id: BaseTemplateId; className?: string }) {
  switch (id) {
    case 'project_tracker':
      return <FolderKanban className={className} />
    case 'crm_pipeline':
      return <Handshake className={className} />
    case 'bug_triage':
      return <Bug className={className} />
    case 'content_calendar':
      return <Calendar className={className} />
    default:
      return <Table2 className={className} />
  }
}

export function BasesDirectoryView({ initialSpaceId }: BasesDirectoryViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)

  const [searchText, setSearchText] = useState('')
  const [spaceFilter, setSpaceFilter] = useState<string>(initialSpaceId || 'all')
  const [sortMode, setSortMode] = useState<'updated' | 'name'>('updated')

  // Create Base Dialog state
  const [createOpen, setCreateOpen] = useState(false)
  const [baseName, setBaseName] = useState('')
  const [targetSpaceId, setTargetSpaceId] = useState('')
  const [templateId, setTemplateId] = useState<BaseTemplateId>('project_tracker')
  const [creating, setCreating] = useState(false)

  const spacesQuery = useQuery({
    queryKey: ['spaces', 'bases-dir'],
    queryFn: ({ signal }) => spacesAPI.listSpaces({ pageSize: 100, signal }),
  })

  const basesQuery = useQuery({
    queryKey: ['search', 'bases', spaceFilter],
    queryFn: ({ signal }) =>
      workspaceAPI.searchLibraryNodes({
        q: '.kbase',
        spaceId: spaceFilter === 'all' ? undefined : spaceFilter,
        kind: 'file',
        pageSize: 100,
        signal,
      }),
  })

  const spaces = useMemo(() => spacesQuery.data?.items ?? [], [spacesQuery.data])
  const spaceNameMap = useMemo(
    () => new Map(spaces.map((sp) => [sp.spaceId, sp.name])),
    [spaces],
  )

  const bases = useMemo(() => {
    const raw = (basesQuery.data?.items ?? []).filter((n) =>
      n.name.toLowerCase().endsWith('.kbase'),
    )
    const q = searchText.trim().toLowerCase()
    const filtered = q
      ? raw.filter(
          (n) =>
            n.name.toLowerCase().includes(q) ||
            (spaceNameMap.get(n.spaceId) || n.spaceName || '').toLowerCase().includes(q),
        )
      : raw

    return [...filtered].sort((a, b) => {
      if (sortMode === 'name') {
        return a.name.localeCompare(b.name, i18n.language)
      }
      const ta = a.updatedAt ? new Date(a.updatedAt).getTime() : 0
      const tb = b.updatedAt ? new Date(b.updatedAt).getTime() : 0
      return tb - ta
    })
  }, [basesQuery.data, searchText, sortMode, spaceNameMap, i18n.language])

  const openCreateDialog = () => {
    const preferredSpace =
      (spaceFilter !== 'all' ? spaceFilter : null) ||
      activeSpaceId ||
      spaces.find((s) => s.spaceKind === 'personal')?.spaceId ||
      spaces[0]?.spaceId ||
      ''
    setTargetSpaceId(preferredSpace)
    setBaseName('')
    setTemplateId('project_tracker')
    setCreateOpen(true)
  }

  const handleCreateSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (creating) return
    const rawName = baseName.trim()
    const errKey = validateWindowsFilename(rawName)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }

    setCreating(true)
    try {
      let resolvedSpaceId = targetSpaceId
      if (!resolvedSpaceId) {
        const personal = await spacesAPI.getPersonalSpace()
        resolvedSpaceId = personal.spaceId
      }

      const finalName = rawName.toLowerCase().endsWith('.kbase') ? rawName : `${rawName}.kbase`
      const created = await nodesAPI.createFile(resolvedSpaceId, {
        name: finalName,
        content: JSON.stringify({ version: 1, tables: [] }),
        mimeType: 'application/vnd.kanri.bitable+json',
        changeNote: `Created Kanri Base (${templateId})`,
      })

      // Apply selected template schema (fields & views) if non-blank
      const tpl = BASE_TEMPLATES.find((x) => x.id === templateId)
      if (tpl && (tpl.fields.length > 0 || tpl.views.length > 0)) {
        try {
          const snap = await getBitableSnapshot(resolvedSpaceId, created.nodeId)
          const firstTableId = snap.tables[0]?.tableId
          if (firstTableId) {
            for (const f of tpl.fields) {
              await createBitableField(resolvedSpaceId, created.nodeId, firstTableId, {
                name: f.name,
                type: f.type,
                config: f.config,
              })
            }
            for (const v of tpl.views) {
              await createBitableView(resolvedSpaceId, created.nodeId, firstTableId, {
                name: v.name,
                type: v.type,
              })
            }
          }
        } catch {
          // Base node already created; proceed to open it even if template seeding partially fails
        }
      }

      setActiveSpaceId(resolvedSpaceId)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['search', 'bases'] }),
        queryClient.invalidateQueries({ queryKey: ['tree', resolvedSpaceId] }),
      ])
      toast.success(t('tablesSheets.directory.createdToast'))
      setCreateOpen(false)
      router.push(`/s/${resolvedSpaceId}/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <div
      className="mx-auto w-full max-w-6xl space-y-6 px-4 py-6 sm:px-8"
      data-testid="bases-directory-view"
    >
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-5">
        <div className="space-y-1">
          <h1 className="flex items-center gap-2.5 text-2xl font-semibold tracking-tight text-foreground">
            <span className="flex size-9 items-center justify-center rounded-xl bg-indigo-500/12 text-indigo-600 dark:text-indigo-400">
              <Table2 className="size-5" />
            </span>
            <span>{t('tablesSheets.directory.title')}</span>
          </h1>
          <p className="text-sm text-muted-foreground">{t('tablesSheets.directory.subtitle')}</p>
        </div>

        <Button
          type="button"
          onClick={openCreateDialog}
          className="h-9 gap-1.5"
          data-testid="create-new-base-btn"
        >
          <Plus className="size-4" />
          <span>{t('tablesSheets.directory.newBase')}</span>
        </Button>
      </div>

      {/* Filter & Search Bar (Equal h-9 baseline) */}
      <div className="flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-[220px] flex-1 sm:max-w-sm">
          <Search className="pointer-events-none absolute left-3 top-2.5 size-4 text-muted-foreground" />
          <Input
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
            placeholder={t('tablesSheets.directory.searchPlaceholder')}
            className="h-9 pl-9 pr-8 text-sm"
          />
          {searchText && (
            <button
              type="button"
              onClick={() => setSearchText('')}
              className="absolute right-2.5 top-2.5 text-muted-foreground hover:text-foreground"
            >
              <X className="size-4" />
            </button>
          )}
        </div>

        <Select value={spaceFilter} onValueChange={setSpaceFilter}>
          <SelectTrigger className="h-9 w-48 text-sm" data-testid="bases-space-filter">
            <SelectValue placeholder={t('tablesSheets.directory.allSpaces')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('tablesSheets.directory.allSpaces')}</SelectItem>
            {spaces.map((sp) => (
              <SelectItem key={sp.spaceId} value={sp.spaceId}>
                {sp.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => setSortMode((m) => (m === 'updated' ? 'name' : 'updated'))}
          className="h-9 gap-1.5 text-xs"
        >
          <ArrowUpDown className="size-3.5" />
          <span>
            {sortMode === 'updated'
              ? t('tablesSheets.directory.sortUpdated')
              : t('tablesSheets.directory.sortName')}
          </span>
        </Button>
      </div>

      {/* Directory Grid */}
      {basesQuery.isLoading ? (
        <div className="grid gap-3.5 sm:grid-cols-2 lg:grid-cols-3">
          {Array.from({ length: 6 }, (_, idx) => (
            <div key={idx} className="h-28 animate-pulse rounded-xl border bg-muted/40" />
          ))}
        </div>
      ) : bases.length === 0 ? (
        <Card className="border-dashed">
          <CardContent className="flex flex-col items-center justify-center gap-3 py-16 text-center">
            <span className="flex size-12 items-center justify-center rounded-2xl bg-indigo-500/10 text-indigo-500">
              <Table2 className="size-6" />
            </span>
            <div className="space-y-1">
              <p className="text-sm font-semibold text-foreground">
                {t('tablesSheets.directory.emptyTitle')}
              </p>
              <p className="max-w-md text-xs text-muted-foreground">
                {t('tablesSheets.directory.emptyDesc')}
              </p>
            </div>
            <Button type="button" size="sm" onClick={openCreateDialog} className="mt-1 gap-1.5">
              <Plus className="size-3.5" />
              {t('tablesSheets.directory.newBase')}
            </Button>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-3.5 sm:grid-cols-2 lg:grid-cols-3">
          {bases.map((node) => {
            const spaceLabel =
              spaceNameMap.get(node.spaceId) || node.spaceName || node.spaceId
            return (
              <article
                key={`${node.spaceId}:${node.nodeId}`}
                className="group relative flex flex-col justify-between gap-3 rounded-xl border bg-card p-4 transition-all hover:border-indigo-500/50 hover:shadow-xs"
              >
                <div className="flex items-start gap-3">
                  <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-indigo-500/12 text-indigo-600 dark:text-indigo-400">
                    <Table2 className="size-4" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <Link
                      href={`/s/${node.spaceId}/${node.nodeId}`}
                      className="block truncate text-sm font-semibold text-foreground after:absolute after:inset-0 group-hover:text-indigo-600 dark:group-hover:text-indigo-400"
                    >
                      {node.name.replace(/\.kbase$/i, '')}
                    </Link>
                    {node.path && (
                      <p className="mt-0.5 truncate text-[11px] text-muted-foreground">
                        {node.path}
                      </p>
                    )}
                  </div>
                </div>

                <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                  <Badge variant="secondary" className="max-w-[60%] truncate font-normal">
                    {spaceLabel}
                  </Badge>
                  <span className="shrink-0 tabular-nums">
                    {formatRelativeTime(node.updatedAt, i18n.language)}
                  </span>
                </div>
              </article>
            )
          })}
        </div>
      )}

      {/* 1-Click Create New Base Dialog with Space & Schema Template Selector */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-lg" data-testid="create-base-dialog">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Sparkles className="size-4 text-indigo-500" />
              <span>{t('tablesSheets.directory.createDialogTitle')}</span>
            </DialogTitle>
          </DialogHeader>

          <form onSubmit={(e) => void handleCreateSubmit(e)} className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="new-base-name">{t('tablesSheets.directory.baseNameLabel')}</Label>
                <Input
                  id="new-base-name"
                  value={baseName}
                  onChange={(e) => setBaseName(e.target.value)}
                  placeholder={t('tablesSheets.directory.baseNamePlaceholder')}
                  autoFocus
                  required
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('tablesSheets.directory.targetSpaceLabel')}</Label>
                <Select value={targetSpaceId} onValueChange={setTargetSpaceId}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {spaces.map((sp) => (
                      <SelectItem key={sp.spaceId} value={sp.spaceId}>
                        {sp.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="space-y-2">
              <Label>{t('tablesSheets.directory.templateLabel')}</Label>
              <div className="grid gap-2 sm:grid-cols-2">
                {BASE_TEMPLATES.map((tpl) => {
                  const selected = templateId === tpl.id
                  return (
                    <button
                      key={tpl.id}
                      type="button"
                      onClick={() => setTemplateId(tpl.id)}
                      className={cn(
                        'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-all',
                        selected
                          ? 'border-primary bg-accent/60 ring-1 ring-primary'
                          : 'bg-card hover:border-primary/40 hover:bg-muted/30',
                      )}
                    >
                      <span
                        className={cn(
                          'flex size-8 shrink-0 items-center justify-center rounded-lg',
                          tpl.accent,
                        )}
                      >
                        <TemplateIcon id={tpl.id} className="size-4" />
                      </span>
                      <div className="min-w-0">
                        <p className="text-xs font-semibold text-foreground">
                          {t(`tablesSheets.directory.templates.${tpl.id}.name`)}
                        </p>
                        <p className="mt-0.5 line-clamp-2 text-[11px] leading-snug text-muted-foreground">
                          {t(`tablesSheets.directory.templates.${tpl.id}.desc`)}
                        </p>
                      </div>
                    </button>
                  )
                })}
              </div>
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                {t('tablesSheets.common.cancel')}
              </Button>
              <Button type="submit" disabled={creating || !baseName.trim()}>
                {creating && <Loader2 className="size-4 animate-spin" />}
                {creating ? t('tablesSheets.common.creating') : t('tablesSheets.common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
