'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  Ban,
  FolderX,
  Lock,
  Save,
  Search,
  ShieldAlert,
  SlidersHorizontal,
  Upload,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { authAPI, mapApiError, nodesAPI, spacesAPI, type Space } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { cn, formatBytes } from '@/lib/utils'
import { FileSuiteIcon } from '@/components/shell/FileSuiteIcon'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { hasCapability } from '../types'
import {
  appendPatternToRulesText,
  buildUploadIgnoreMatcher,
  detectSecretRisk,
  normalizeUploadIgnoreConfig,
  suggestIgnorePatternsForPath,
  toSettingsUploadIgnore,
  type IgnoreMatchResult,
  type UploadIgnorePresetId,
  type UploadIgnoreUserConfig,
} from './ignoreRules'
import { IgnoreRulesEditor } from './IgnoreRulesEditor'
import type {
  DroppedFileEntry,
  LocalIgnoreFileEntry,
  PrunedDirectoryEntry,
} from './uploadManager'

export interface UploadPreflightPayload {
  entries: DroppedFileEntry[]
  prunedDirs: PrunedDirectoryEntry[]
  localIgnoreFiles: LocalIgnoreFileEntry[]
  spaceIgnoreFileText?: string
  hasDirectory: boolean
}

export interface UploadPreflightDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  space: Space
  payload: UploadPreflightPayload | null
  onConfirmUpload: (selectedEntries: DroppedFileEntry[]) => void
}

type PreflightFilterTab = 'all' | 'upload' | 'ignored' | 'secrets'

interface EvaluatedRow {
  index: number
  relPath: string
  entry: DroppedFileEntry
  match: IgnoreMatchResult
  secretRisk: boolean
  effectiveIncluded: boolean
  lockedExcluded: boolean
}

export function UploadPreflightDialog({
  open,
  onOpenChange,
  space,
  payload,
  onConfirmUpload,
}: UploadPreflightDialogProps) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { settings, setSettingsLocal } = useBootstrap()

  const uploadIgnore = useMemo(
    () => normalizeUploadIgnoreConfig(settings?.uploadIgnore),
    [settings?.uploadIgnore],
  )

  const canManageSpace = hasCapability(space.effectiveCapabilities, 'manage_acl')
  const canCreateAtRoot = hasCapability(space.effectiveCapabilities, 'create')

  const [filterTab, setFilterTab] = useState<PreflightFilterTab>('all')
  const [searchQuery, setSearchQuery] = useState('')
  const [rulesDrawerOpen, setRulesDrawerOpen] = useState(false)

  const [sessionPresets, setSessionPresets] = useState<UploadIgnorePresetId[]>(
    () => uploadIgnore.enabledPresets,
  )
  const [sessionExtraPatterns, setSessionExtraPatterns] = useState('')
  const [respectLocal, setRespectLocal] = useState(uploadIgnore.respectLocalGitignore)
  const [respectSpace, setRespectSpace] = useState(uploadIgnore.respectSpaceIgnore)
  const [manualOverrides, setManualOverrides] = useState<Record<string, boolean>>({})
  const [savingScope, setSavingScope] = useState<string | null>(null)

  const listParentRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!open) return
    setSessionPresets(uploadIgnore.enabledPresets)
    setSessionExtraPatterns('')
    setRespectLocal(uploadIgnore.respectLocalGitignore)
    setRespectSpace(uploadIgnore.respectSpaceIgnore)
    setManualOverrides({})
    setFilterTab('all')
    setSearchQuery('')
  }, [open, uploadIgnore, payload])

  const persistUserIgnore = async (next: UploadIgnoreUserConfig) => {
    const updated = await authAPI.patchMySettings({
      uploadIgnore: toSettingsUploadIgnore(next),
    })
    setSettingsLocal(updated)
  }

  const matcher = useMemo(() => {
    const mergedGlobal = [uploadIgnore.globalPatterns, sessionExtraPatterns]
      .filter((s) => s.trim())
      .join('\n')
    return buildUploadIgnoreMatcher({
      userConfig: {
        ...uploadIgnore,
        enabledPresets: sessionPresets,
        globalPatterns: mergedGlobal,
        respectLocalGitignore: respectLocal,
        respectSpaceIgnore: respectSpace,
      },
      spaceId: space.spaceId,
      spaceSharedPatterns: space.uploadIgnorePatterns,
      spaceSharedPresets: space.uploadIgnorePresets,
      spaceEnforced: Boolean(space.uploadIgnoreEnforced),
      spaceIgnoreFileText: payload?.spaceIgnoreFileText,
      localIgnoreFiles: payload?.localIgnoreFiles,
      labels: {
        preset: (id) => t(`uploadRules.presets.${id}.title`),
        global: t('uploadRules.layerGlobal'),
        spaceShared: t('uploadRules.layerSpaceShared'),
        spacePersonal: t('uploadRules.layerSpacePersonal'),
        spaceFile: '.kanriignore',
        localFile: (p) => t('uploadRules.layerLocalFile', { path: p }),
      },
    })
  }, [
    uploadIgnore,
    sessionPresets,
    sessionExtraPatterns,
    respectLocal,
    respectSpace,
    space.spaceId,
    space.uploadIgnorePatterns,
    space.uploadIgnorePresets,
    space.uploadIgnoreEnforced,
    payload?.spaceIgnoreFileText,
    payload?.localIgnoreFiles,
    t,
  ])

  const evaluatedRows = useMemo<EvaluatedRow[]>(() => {
    if (!payload) return []
    return payload.entries.map((entry, index) => {
      const relPath = entry.relativeDir
        ? `${entry.relativeDir}/${entry.file.name}`
        : entry.file.name
      const match = matcher.evaluate(relPath, false)
      const secretRisk = match.riskLevel === 'secret' || detectSecretRisk(relPath)
      const lockedExcluded = Boolean(match.ignored && match.enforced && !canManageSpace)
      const override = manualOverrides[relPath]
      const effectiveIncluded = lockedExcluded
        ? false
        : override !== undefined
          ? override
          : !match.ignored
      return {
        index,
        relPath,
        entry,
        match,
        secretRisk,
        effectiveIncluded,
        lockedExcluded,
      }
    })
  }, [payload, matcher, manualOverrides, canManageSpace])

  const stats = useMemo(() => {
    let uploadCount = 0
    let uploadBytes = 0
    let ignoredCount = 0
    let ignoredBytes = 0
    let secretCount = 0
    for (const row of evaluatedRows) {
      if (row.secretRisk) secretCount += 1
      if (row.effectiveIncluded) {
        uploadCount += 1
        uploadBytes += row.entry.file.size
      } else {
        ignoredCount += 1
        ignoredBytes += row.entry.file.size
      }
    }
    return {
      totalCount: evaluatedRows.length,
      uploadCount,
      uploadBytes,
      ignoredCount,
      ignoredBytes,
      secretCount,
      prunedCount: payload?.prunedDirs.length ?? 0,
    }
  }, [evaluatedRows, payload?.prunedDirs.length])

  const filteredRows = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return evaluatedRows.filter((row) => {
      if (filterTab === 'upload' && !row.effectiveIncluded) return false
      if (filterTab === 'ignored' && row.effectiveIncluded) return false
      if (filterTab === 'secrets' && !row.secretRisk) return false
      if (q && !row.relPath.toLowerCase().includes(q)) return false
      return true
    })
  }, [evaluatedRows, filterTab, searchQuery])

  const rowVirtualizer = useVirtualizer({
    count: filteredRows.length,
    getScrollElement: () => listParentRef.current,
    estimateSize: () => 50,
    overscan: 12,
    initialRect: { width: 640, height: 360 },
  })

  const virtualItems = rowVirtualizer.getVirtualItems()
  const renderedVirtualItems =
    virtualItems.length > 0
      ? virtualItems
      : filteredRows.slice(0, 40).map((_, idx) => ({
          index: idx,
          start: idx * 50,
          size: 50,
        }))

  const handleToggleRow = (row: EvaluatedRow) => {
    if (row.lockedExcluded) return
    setManualOverrides((prev) => ({
      ...prev,
      [row.relPath]: !row.effectiveIncluded,
    }))
  }

  const handleQuickAddPattern = async (
    pattern: string,
    target: 'once' | 'space_personal' | 'space_shared' | 'global',
  ) => {
    if (target === 'once') {
      setSessionExtraPatterns((prev) => appendPatternToRulesText(prev, pattern))
      toast.success(t('uploadRules.patternAppliedOnce', { pattern }))
      return
    }
    setSavingScope(target)
    try {
      if (target === 'global') {
        const nextGlobal = appendPatternToRulesText(uploadIgnore.globalPatterns, pattern)
        await persistUserIgnore({ ...uploadIgnore, globalPatterns: nextGlobal })
        toast.success(t('uploadRules.savedToGlobalToast', { pattern }))
      } else if (target === 'space_personal') {
        const current = uploadIgnore.spacePatterns[space.spaceId] ?? ''
        const nextSpace = appendPatternToRulesText(current, pattern)
        await persistUserIgnore({
          ...uploadIgnore,
          spacePatterns: { ...uploadIgnore.spacePatterns, [space.spaceId]: nextSpace },
        })
        toast.success(t('uploadRules.savedToSpacePersonalToast', { pattern }))
      } else if (target === 'space_shared' && canManageSpace) {
        const nextShared = appendPatternToRulesText(space.uploadIgnorePatterns ?? '', pattern)
        await spacesAPI.updateSpace(space.spaceId, { uploadIgnorePatterns: nextShared })
        await queryClient.invalidateQueries({ queryKey: ['space', space.spaceId] })
        toast.success(t('uploadRules.savedToSpaceSharedToast', { pattern }))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingScope(null)
    }
  }

  const handleSaveSessionToScope = async (
    target: 'space_personal' | 'global' | 'kanriignore_file',
  ) => {
    setSavingScope(target)
    try {
      if (target === 'global') {
        const merged = [uploadIgnore.globalPatterns, sessionExtraPatterns]
          .filter((s) => s.trim())
          .join('\n')
        await persistUserIgnore({
          ...uploadIgnore,
          enabledPresets: sessionPresets,
          globalPatterns: merged,
          respectLocalGitignore: respectLocal,
          respectSpaceIgnore: respectSpace,
        })
        setSessionExtraPatterns('')
        toast.success(t('uploadRules.rulesSavedToast'))
      } else if (target === 'space_personal') {
        const existing = uploadIgnore.spacePatterns[space.spaceId] ?? ''
        const merged = [existing, sessionExtraPatterns].filter((s) => s.trim()).join('\n')
        await persistUserIgnore({
          ...uploadIgnore,
          enabledPresets: sessionPresets,
          spacePatterns: { ...uploadIgnore.spacePatterns, [space.spaceId]: merged },
          respectLocalGitignore: respectLocal,
          respectSpaceIgnore: respectSpace,
        })
        setSessionExtraPatterns('')
        toast.success(t('uploadRules.rulesSavedToast'))
      } else if (target === 'kanriignore_file' && canCreateAtRoot) {
        const content = [
          '# Kanri upload ignore rules (.gitignore syntax)',
          space.uploadIgnorePatterns ?? '',
          uploadIgnore.spacePatterns[space.spaceId] ?? '',
          sessionExtraPatterns,
        ]
          .map((s) => s.trim())
          .filter(Boolean)
          .join('\n\n')
        await nodesAPI.createFile(space.spaceId, {
          name: '.kanriignore',
          content: `${content}\n`,
          mimeType: 'text/plain',
          changeNote: 'Created .kanriignore upload rules',
        })
        await queryClient.invalidateQueries({ queryKey: ['tree', space.spaceId] })
        toast.success(t('uploadRules.kanriignoreFileCreatedToast'))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingScope(null)
    }
  }

  const handleConfirm = () => {
    const selected = evaluatedRows.filter((r) => r.effectiveIncluded).map((r) => r.entry)
    onOpenChange(false)
    if (selected.length > 0) onConfirmUpload(selected)
  }

  if (!payload) return null

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="flex max-h-[88vh] w-[min(95vw,980px)] max-w-none flex-col gap-4 overflow-hidden p-5"
        data-testid="upload-preflight-dialog"
      >
        <DialogHeader className="space-y-1">
          <div className="flex flex-wrap items-center justify-between gap-2 pr-6">
            <DialogTitle className="flex items-center gap-2 text-lg">
              <Upload className="size-4 text-primary" />
              <span>{t('uploadRules.preflightTitle')}</span>
            </DialogTitle>
            <Button
              type="button"
              size="sm"
              variant={rulesDrawerOpen ? 'secondary' : 'outline'}
              onClick={() => setRulesDrawerOpen((v) => !v)}
              className="h-8 gap-1.5 text-xs"
              data-testid="preflight-toggle-rules-btn"
            >
              <SlidersHorizontal className="size-3.5" />
              <span>{t('uploadRules.editAndLearnRules')}</span>
            </Button>
          </div>
          <p className="text-xs text-muted-foreground">
            {t('uploadRules.preflightSubtitle', { spaceName: space.name })}
          </p>
        </DialogHeader>

        {/* Summary KPI Strip */}
        <div className="grid grid-cols-2 gap-2 text-xs tabular-nums sm:grid-cols-4">
          <div className="rounded-lg border border-emerald-500/20 bg-emerald-500/5 px-3 py-2">
            <p className="text-[11px] text-muted-foreground">{t('uploadRules.summaryToUpload')}</p>
            <p
              className="mt-0.5 text-sm font-semibold text-emerald-700 dark:text-emerald-300"
              data-testid="preflight-upload-count"
            >
              {stats.uploadCount} · {formatBytes(stats.uploadBytes)}
            </p>
          </div>
          <div className="rounded-lg border bg-muted/40 px-3 py-2">
            <p className="text-[11px] text-muted-foreground">{t('uploadRules.summaryIgnored')}</p>
            <p
              className="mt-0.5 text-sm font-semibold text-foreground"
              data-testid="preflight-ignored-count"
            >
              {stats.ignoredCount} · {formatBytes(stats.ignoredBytes)}
            </p>
          </div>
          <div
            className={cn(
              'rounded-lg border px-3 py-2',
              stats.secretCount > 0 ? 'border-amber-500/40 bg-amber-500/10' : 'bg-muted/30',
            )}
          >
            <p className="text-[11px] text-muted-foreground">{t('uploadRules.summarySecrets')}</p>
            <p
              className={cn(
                'mt-0.5 text-sm font-semibold',
                stats.secretCount > 0 ? 'text-amber-800 dark:text-amber-300' : 'text-foreground',
              )}
              data-testid="preflight-secret-count"
            >
              {stats.secretCount}
            </p>
          </div>
          <div className="rounded-lg border bg-muted/30 px-3 py-2">
            <p className="text-[11px] text-muted-foreground">
              {t('uploadRules.summaryPrunedDirs')}
            </p>
            <p className="mt-0.5 text-sm font-semibold text-foreground">{stats.prunedCount}</p>
          </div>
        </div>

        {/* Fast-pruned directories pill strip */}
        {payload.prunedDirs.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border/70 bg-muted/25 px-3 py-2 text-xs">
            <FolderX className="size-3.5 shrink-0 text-muted-foreground" />
            <span className="font-medium text-muted-foreground">
              {t('uploadRules.prunedDirsLabel')}
            </span>
            {payload.prunedDirs.map((dir) => (
              <span
                key={dir.relativeDir}
                className="inline-flex items-center gap-1 rounded-md border bg-background px-2 py-0.5 font-mono text-[11px]"
                title={dir.match.reason?.sourceLabel}
              >
                {dir.relativeDir}/
              </span>
            ))}
          </div>
        )}

        {/* Main split body */}
        <div
          className={cn(
            'grid min-h-0 flex-1 gap-4 overflow-hidden',
            rulesDrawerOpen ? 'grid-cols-1 lg:grid-cols-12' : 'grid-cols-1',
          )}
        >
          <div
            className={cn(
              'flex min-h-0 flex-col gap-2.5 overflow-hidden',
              rulesDrawerOpen && 'lg:col-span-7',
            )}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex rounded-lg border bg-muted/30 p-0.5 text-xs">
                {(
                  [
                    { id: 'all', label: `${t('uploadRules.tabAll')} (${stats.totalCount})` },
                    { id: 'upload', label: `${t('uploadRules.tabUpload')} (${stats.uploadCount})` },
                    {
                      id: 'ignored',
                      label: `${t('uploadRules.tabIgnored')} (${stats.ignoredCount})`,
                    },
                    ...(stats.secretCount > 0
                      ? [
                          {
                            id: 'secrets' as const,
                            label: `${t('uploadRules.tabSecrets')} (${stats.secretCount})`,
                          },
                        ]
                      : []),
                  ] as Array<{ id: PreflightFilterTab; label: string }>
                ).map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    onClick={() => setFilterTab(tab.id)}
                    data-testid={`preflight-tab-${tab.id}`}
                    className={cn(
                      'rounded-md px-2.5 py-1 font-medium tabular-nums transition-colors cursor-pointer',
                      filterTab === tab.id
                        ? 'bg-background text-foreground shadow-2xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>

              <div className="relative w-full sm:w-52">
                <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
                <Input
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder={t('folder.quickFilterPlaceholder')}
                  className="h-8 pl-8 pr-7 text-xs"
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
            </div>

            <div
              ref={listParentRef}
              className="min-h-[260px] flex-1 overflow-y-auto rounded-xl border border-border/70 bg-background"
              data-testid="preflight-file-list"
            >
              {filteredRows.length === 0 ? (
                <div className="flex h-full min-h-[200px] items-center justify-center text-xs text-muted-foreground">
                  {t('folder.filterNoMatches')}
                </div>
              ) : (
                <div
                  style={{
                    height: `${Math.max(rowVirtualizer.getTotalSize(), renderedVirtualItems.length * 50)}px`,
                    position: 'relative',
                    width: '100%',
                  }}
                >
                  {renderedVirtualItems.map((vRow) => {
                    const row = filteredRows[vRow.index]
                    if (!row) return null
                    const suggestions = suggestIgnorePatternsForPath(row.relPath)
                    return (
                      <div
                        key={row.relPath}
                        style={{
                          position: 'absolute',
                          top: 0,
                          left: 0,
                          width: '100%',
                          height: '50px',
                          transform: `translateY(${vRow.start}px)`,
                        }}
                        data-testid={`preflight-row-${row.relPath}`}
                        className={cn(
                          'flex items-center gap-2.5 border-b border-border/50 px-3 text-xs transition-colors hover:bg-muted/30',
                          !row.effectiveIncluded && 'bg-muted/20 text-muted-foreground',
                        )}
                      >
                        <Checkbox
                          checked={row.effectiveIncluded}
                          disabled={row.lockedExcluded}
                          onCheckedChange={() => handleToggleRow(row)}
                          aria-label={row.relPath}
                          data-testid={`preflight-check-${row.relPath}`}
                        />
                        <FileSuiteIcon name={row.entry.file.name} kind="file" className="size-4" />
                        <div className="min-w-0 flex-1">
                          <p
                            className={cn(
                              'truncate font-mono text-xs',
                              !row.effectiveIncluded && 'line-through opacity-75',
                            )}
                            title={row.relPath}
                          >
                            {row.relPath}
                          </p>
                          <div className="flex items-center gap-1.5 text-[10px] tabular-nums text-muted-foreground">
                            <span>{formatBytes(row.entry.file.size)}</span>
                            {row.secretRisk && (
                              <span className="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.5 font-medium text-amber-800 dark:text-amber-300">
                                <ShieldAlert className="size-2.5" />
                                {t('uploadRules.secretRiskBadge')}
                              </span>
                            )}
                            {row.match.reason && (
                              <span
                                className="truncate rounded bg-muted px-1.5 py-0.5"
                                title={`${row.match.reason.sourceLabel}: ${row.match.reason.pattern}`}
                              >
                                {row.match.reason.sourceLabel} ·{' '}
                                <code>{row.match.reason.pattern}</code>
                              </span>
                            )}
                            {row.lockedExcluded && (
                              <span className="inline-flex items-center gap-0.5 text-destructive">
                                <Lock className="size-2.5" />
                                {t('uploadRules.enforcedLockedBadge')}
                              </span>
                            )}
                          </div>
                        </div>

                        {row.effectiveIncluded && suggestions.length > 0 && (
                          <DropdownMenu>
                            <DropdownMenuTrigger asChild>
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                className="h-7 shrink-0 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                                data-testid={`preflight-ignore-menu-${row.relPath}`}
                              >
                                <Ban className="size-3" />
                                <span className="hidden sm:inline">
                                  {t('uploadRules.ignoreAction')}
                                </span>
                              </Button>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="end" className="w-64">
                              <DropdownMenuLabel className="text-[11px]">
                                {t('uploadRules.quickAddRuleTitle')}
                              </DropdownMenuLabel>
                              {suggestions.map((sug) => (
                                <DropdownMenuItem
                                  key={`once-${sug.pattern}`}
                                  className="cursor-pointer justify-between font-mono text-xs"
                                  onClick={() => void handleQuickAddPattern(sug.pattern, 'once')}
                                >
                                  <span className="truncate">{sug.pattern}</span>
                                  <span className="font-sans text-[10px] text-muted-foreground">
                                    {t('uploadRules.scopeOnce')}
                                  </span>
                                </DropdownMenuItem>
                              ))}
                              <DropdownMenuSeparator />
                              {suggestions.slice(0, 2).map((sug) => (
                                <DropdownMenuItem
                                  key={`sp-${sug.pattern}`}
                                  className="cursor-pointer justify-between font-mono text-xs"
                                  onClick={() =>
                                    void handleQuickAddPattern(sug.pattern, 'space_personal')
                                  }
                                >
                                  <span className="truncate">{sug.pattern}</span>
                                  <span className="font-sans text-[10px] text-primary">
                                    {t('uploadRules.scopeSpace')}
                                  </span>
                                </DropdownMenuItem>
                              ))}
                              {suggestions[suggestions.length - 1] && (
                                <DropdownMenuItem
                                  className="cursor-pointer justify-between font-mono text-xs"
                                  onClick={() =>
                                    void handleQuickAddPattern(
                                      suggestions[suggestions.length - 1]!.pattern,
                                      'global',
                                    )
                                  }
                                >
                                  <span className="truncate">
                                    {suggestions[suggestions.length - 1]!.pattern}
                                  </span>
                                  <span className="font-sans text-[10px] text-primary">
                                    {t('uploadRules.scopeGlobal')}
                                  </span>
                                </DropdownMenuItem>
                              )}
                            </DropdownMenuContent>
                          </DropdownMenu>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          </div>

          {rulesDrawerOpen && (
            <div className="flex min-h-0 flex-col gap-3 overflow-y-auto rounded-xl border border-border/70 bg-muted/15 p-3.5 lg:col-span-5">
              <div className="space-y-2 border-b border-border/60 pb-3">
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span>{t('uploadRules.respectLocalGitignore')}</span>
                  <Switch checked={respectLocal} onCheckedChange={setRespectLocal} />
                </div>
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span>{t('uploadRules.respectSpaceIgnore')}</span>
                  <Switch checked={respectSpace} onCheckedChange={setRespectSpace} />
                </div>
                {payload.localIgnoreFiles.length > 0 && (
                  <p className="text-[11px] text-primary">
                    {t('uploadRules.localIgnoreDetected', {
                      count: payload.localIgnoreFiles.length,
                    })}
                  </p>
                )}
              </div>

              <IgnoreRulesEditor
                compact
                showPresets
                showGuideDefaultOpen
                showTester={false}
                presets={sessionPresets}
                onPresetsChange={setSessionPresets}
                patterns={sessionExtraPatterns}
                onPatternsChange={setSessionExtraPatterns}
                label={t('uploadRules.sessionExtraPatternsLabel')}
                testIdPrefix="preflight-rules"
              />

              <div className="flex flex-wrap gap-1.5 border-t border-border/60 pt-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 text-[11px]"
                  disabled={savingScope !== null}
                  onClick={() => void handleSaveSessionToScope('space_personal')}
                  data-testid="preflight-save-space-btn"
                >
                  <Save className="size-3" />
                  <span>{t('uploadRules.saveToSpacePersonal')}</span>
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 text-[11px]"
                  disabled={savingScope !== null}
                  onClick={() => void handleSaveSessionToScope('global')}
                  data-testid="preflight-save-global-btn"
                >
                  <Save className="size-3" />
                  <span>{t('uploadRules.saveToGlobal')}</span>
                </Button>
                {canCreateAtRoot && !payload.spaceIgnoreFileText && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 gap-1 text-[11px] text-primary"
                    disabled={savingScope !== null}
                    onClick={() => void handleSaveSessionToScope('kanriignore_file')}
                  >
                    <span>{t('uploadRules.createKanriignoreFile')}</span>
                  </Button>
                )}
              </div>
            </div>
          )}
        </div>

        {evaluatedRows.some((r) => r.effectiveIncluded && r.secretRisk) && (
          <div
            role="alert"
            className="flex items-center gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200"
          >
            <AlertTriangle className="size-4 shrink-0" />
            <span>{t('uploadRules.secretIncludedWarning')}</span>
          </div>
        )}

        <DialogFooter className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3">
          <p className="tabular-nums text-xs text-muted-foreground">
            {t('uploadRules.preflightFooterHint', {
              upload: stats.uploadCount,
              ignored: stats.ignoredCount,
            })}
          </p>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={stats.uploadCount === 0}
              onClick={handleConfirm}
              className="gap-1.5"
              data-testid="preflight-confirm-upload-btn"
            >
              <Upload className="size-3.5" />
              <span>
                {t('uploadRules.confirmUploadBtn', {
                  count: stats.uploadCount,
                  size: formatBytes(stats.uploadBytes),
                })}
              </span>
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
