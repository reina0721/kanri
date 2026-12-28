'use client'

import React, { useEffect, useMemo, useState } from 'react'
import { useAppRouter as useRouter, useSearchParams } from '@/lib/navigation'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Eye,
  FileSpreadsheet,
  FileText,
  GitFork,
  LayoutTemplate,
  ListChecks,
  Loader2,
  PenTool,
  Pencil,
  Plus,
  Search,
  Settings2,
  Sparkles,
  Table2,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, spacesAPI } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn, validateWindowsFilename } from '@/lib/utils'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import {
  createBitableField,
  createBitableRecord,
  createBitableTable,
  createGlobalTemplate,
  createNodeFromBackendTemplate,
  createSpaceTemplate,
  deleteGlobalTemplate,
  deleteSpaceTemplate,
  getBitableSnapshot,
  getFormDefinition,
  listGlobalTemplates,
  listSpaceTemplates,
  saveFormDefinition,
  updateGlobalTemplate,
  updateSpaceTemplate,
  type ExtendedDocTemplate,
  type SaveTemplatePayload,
} from '../api'
import '../i18n'
import {
  STARTER_TEMPLATES,
  interpolateTemplateVars,
  pickLocalized,
  type StarterTemplateItem,
  type TemplateSuite,
  type TemplateVars,
} from './starterCatalog'

export interface TemplatesCenterViewProps {
  initialSpaceId?: string
}

type SuiteFilter = 'all' | TemplateSuite | 'custom'

type UnifiedTemplateEntry =
  | {
      kind: 'starter'
      id: string
      suite: TemplateSuite
      name: string
      description: string
      category: string
      tags: string[]
      scopeBadge: 'builtin'
      starter: StarterTemplateItem
    }
  | {
      kind: 'backend'
      id: string
      suite: TemplateSuite
      name: string
      description: string
      category: string
      tags: string[]
      scopeBadge: 'global' | 'space'
      backend: ExtendedDocTemplate
    }

function inferSuiteFromFilename(filename?: string): TemplateSuite {
  const lower = (filename || '').toLowerCase()
  if (lower.endsWith('.kform')) return 'form'
  if (lower.endsWith('.kbase')) return 'bitable'
  if (lower.endsWith('.ksheet')) return 'sheet'
  if (lower.endsWith('.kboard') || lower.endsWith('.excalidraw')) return 'whiteboard'
  if (lower.endsWith('.kmind')) return 'mindnote'
  return 'doc'
}

const SUITE_META: Record<
  TemplateSuite,
  { icon: React.ReactNode; ext: string; mimeType: string; chipClass: string }
> = {
  doc: {
    icon: <FileText className="size-4 text-blue-500" />,
    ext: '.md',
    mimeType: 'text/markdown',
    chipClass: 'bg-blue-500/10 text-blue-600 dark:text-blue-400',
  },
  form: {
    icon: <ListChecks className="size-4 text-violet-500" />,
    ext: '.kform',
    mimeType: 'application/vnd.kanri.form+json',
    chipClass: 'bg-violet-500/10 text-violet-600 dark:text-violet-400',
  },
  bitable: {
    icon: <Table2 className="size-4 text-indigo-500" />,
    ext: '.kbase',
    mimeType: 'application/vnd.kanri.bitable+json',
    chipClass: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400',
  },
  sheet: {
    icon: <FileSpreadsheet className="size-4 text-emerald-600" />,
    ext: '.ksheet',
    mimeType: 'application/vnd.kanri.sheet+json',
    chipClass: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
  },
  whiteboard: {
    icon: <PenTool className="size-4 text-pink-500" />,
    ext: '.kboard',
    mimeType: 'application/vnd.kanri.whiteboard+json',
    chipClass: 'bg-pink-500/10 text-pink-600 dark:text-pink-400',
  },
  mindnote: {
    icon: <GitFork className="size-4 text-cyan-600" />,
    ext: '.kmind',
    mimeType: 'application/vnd.kanri.mindnote+json',
    chipClass: 'bg-cyan-500/10 text-cyan-600 dark:text-cyan-400',
  },
}

export function TemplatesCenterView({ initialSpaceId }: TemplatesCenterViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const searchParams = useSearchParams()
  const queryClient = useQueryClient()
  const { profile, isAdmin } = useBootstrap()
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)

  const [suiteFilter, setSuiteFilter] = useState<SuiteFilter>('all')
  const [search, setSearch] = useState('')
  const [selectedSpaceId, setSelectedSpaceId] = useState<string>(
    initialSpaceId || searchParams.get('spaceId') || activeSpaceId || '',
  )

  // Preview / Use Template dialog state
  const [activeEntry, setActiveEntry] = useState<UnifiedTemplateEntry | null>(null)
  const [useTitle, setUseTitle] = useState('')
  const [instantiating, setInstantiating] = useState(false)

  // Manage Custom Templates dialog state
  const [manageOpen, setManageOpen] = useState(false)
  const [manageScope, setManageScope] = useState<'space' | 'global'>('space')
  const [editingTpl, setEditingTpl] = useState<ExtendedDocTemplate | null>(null)
  const [editorMode, setEditorMode] = useState<'list' | 'form'>('list')
  const [tplName, setTplName] = useState('')
  const [tplCategory, setTplCategory] = useState('')
  const [tplDesc, setTplDesc] = useState('')
  const [tplFilename, setTplFilename] = useState('{{title}}-{{date}}.md')
  const [tplTags, setTplTags] = useState('')
  const [tplContent, setTplContent] = useState('# {{title}}\n\n> {{date}} · {{author}} · {{space}}\n\n')
  const [deleteTarget, setDeleteTarget] = useState<ExtendedDocTemplate | null>(null)

  const spacesQuery = useQuery({
    queryKey: ['spaces', 'for-templates'],
    queryFn: ({ signal }) => spacesAPI.listSpaces({ pageSize: 100, signal }),
  })

  const spaces = spacesQuery.data?.items ?? []

  useEffect(() => {
    const firstSpace = spaces[0]
    if (!selectedSpaceId && firstSpace) {
      setSelectedSpaceId(activeSpaceId || firstSpace.spaceId)
    }
  }, [activeSpaceId, selectedSpaceId, spaces])

  const globalTemplatesQuery = useQuery({
    queryKey: ['templates', 'global'],
    queryFn: ({ signal }) => listGlobalTemplates(signal),
  })

  const spaceTemplatesQuery = useQuery({
    queryKey: ['templates', 'space', selectedSpaceId],
    queryFn: ({ signal }) => listSpaceTemplates(selectedSpaceId, 'space', signal),
    enabled: Boolean(selectedSpaceId),
  })

  const activeSpaceName = useMemo(
    () => spaces.find((s) => s.spaceId === selectedSpaceId)?.name || 'Workspace',
    [selectedSpaceId, spaces],
  )

  const todayStr = useMemo(() => new Date().toISOString().slice(0, 10), [])
  const authorName = profile?.nickname || profile?.username || profile?.email || 'Member'

  // Unified catalog combining backend space/global templates + 18 starter templates
  const allEntries = useMemo<UnifiedTemplateEntry[]>(() => {
    const lang = i18n.language || 'zh-Hans'
    const starterItems: UnifiedTemplateEntry[] = STARTER_TEMPLATES.map((tpl) => ({
      kind: 'starter',
      id: tpl.id,
      suite: tpl.suite,
      name: pickLocalized(tpl.name, lang),
      description: pickLocalized(tpl.description, lang),
      category: pickLocalized(tpl.category, lang),
      tags: tpl.tags,
      scopeBadge: 'builtin',
      starter: tpl,
    }))

    const seenBackendIds = new Set<string>()
    const backendItems: UnifiedTemplateEntry[] = []

    for (const tpl of spaceTemplatesQuery.data ?? []) {
      if (seenBackendIds.has(tpl.templateId)) continue
      seenBackendIds.add(tpl.templateId)
      backendItems.push({
        kind: 'backend',
        id: tpl.templateId,
        suite: inferSuiteFromFilename(tpl.defaultFilename),
        name: tpl.name,
        description: tpl.description || tpl.defaultFilename || '',
        category: tpl.category || t('fbmTemplates.badges.space'),
        tags: tpl.defaultTags ?? [],
        scopeBadge: 'space',
        backend: tpl,
      })
    }

    for (const tpl of globalTemplatesQuery.data ?? []) {
      if (seenBackendIds.has(tpl.templateId)) continue
      seenBackendIds.add(tpl.templateId)
      backendItems.push({
        kind: 'backend',
        id: tpl.templateId,
        suite: inferSuiteFromFilename(tpl.defaultFilename),
        name: tpl.name,
        description: tpl.description || tpl.defaultFilename || '',
        category: tpl.category || t('fbmTemplates.badges.global'),
        tags: tpl.defaultTags ?? [],
        scopeBadge: 'global',
        backend: tpl,
      })
    }

    return [...backendItems, ...starterItems]
  }, [globalTemplatesQuery.data, i18n.language, spaceTemplatesQuery.data, t])

  const filteredEntries = useMemo(() => {
    const kw = search.trim().toLowerCase()
    return allEntries.filter((entry) => {
      if (suiteFilter === 'custom' && entry.kind !== 'backend') return false
      if (suiteFilter !== 'all' && suiteFilter !== 'custom' && entry.suite !== suiteFilter) {
        return false
      }
      if (!kw) return true
      return (
        entry.name.toLowerCase().includes(kw) ||
        entry.description.toLowerCase().includes(kw) ||
        entry.category.toLowerCase().includes(kw) ||
        entry.tags.some((tg) => tg.toLowerCase().includes(kw))
      )
    })
  }, [allEntries, search, suiteFilter])

  const openUseDialog = (entry: UnifiedTemplateEntry) => {
    setActiveEntry(entry)
    setUseTitle(entry.name)
  }

  const previewText = useMemo(() => {
    if (!activeEntry) return ''
    const vars: TemplateVars = {
      title: useTitle.trim() || activeEntry.name,
      date: todayStr,
      author: authorName,
      space: activeSpaceName,
    }
    if (activeEntry.kind === 'backend') {
      return interpolateTemplateVars(activeEntry.backend.content || '', vars)
    }
    const rawPreview = pickLocalized(activeEntry.starter.previewMarkdown, i18n.language)
    return interpolateTemplateVars(rawPreview, vars)
  }, [activeEntry, activeSpaceName, authorName, i18n.language, todayStr, useTitle])

  const handleInstantiateTemplate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!activeEntry) return
    if (!selectedSpaceId) {
      toast.error(t('fbmTemplates.useDialog.noSpaceHint'))
      return
    }
    const cleanTitle = useTitle.trim() || activeEntry.name
    const fnErr = validateWindowsFilename(cleanTitle)
    if (fnErr) {
      toast.error(t(`tree.filenameError.${fnErr}`))
      return
    }

    const vars: TemplateVars = {
      title: cleanTitle,
      date: todayStr,
      author: authorName,
      space: activeSpaceName,
    }

    setInstantiating(true)
    try {
      let createdNodeId = ''
      let createdName = cleanTitle

      if (activeEntry.kind === 'backend') {
        const created = await createNodeFromBackendTemplate(selectedSpaceId, {
          templateId: activeEntry.backend.templateId,
          title: cleanTitle,
          variables: {
            title: vars.title,
            date: vars.date,
            author: vars.author,
            space: vars.space,
          },
        })
        createdNodeId = created.nodeId
        createdName = created.name
      } else {
        const tpl = activeEntry.starter
        const suiteMeta = SUITE_META[tpl.suite]
        const finalName = cleanTitle.toLowerCase().endsWith(suiteMeta.ext)
          ? cleanTitle
          : `${cleanTitle}${suiteMeta.ext}`
        const initialContent = tpl.buildContent(vars, i18n.language)

        const created = await nodesAPI.createFile(selectedSpaceId, {
          name: finalName,
          content: initialContent,
          mimeType: suiteMeta.mimeType,
          tags: tpl.tags,
          changeNote: `Created from starter template: ${activeEntry.name}`,
        })
        createdNodeId = created.nodeId
        createdName = created.name

        // Hydrate real backend domain schemas for .kform and .kbase templates
        if (tpl.suite === 'form' && tpl.buildFormDef) {
          try {
            const baseDef = await getFormDefinition(selectedSpaceId, created.nodeId)
            const seed = tpl.buildFormDef(vars, i18n.language)
            await saveFormDefinition(selectedSpaceId, created.nodeId, {
              ...baseDef,
              ...seed,
              formId: baseDef.formId,
              spaceId: selectedSpaceId,
              nodeId: created.nodeId,
            })
          } catch {
            // Form node still created cleanly even if schema init fails
          }
        } else if (tpl.suite === 'bitable' && tpl.buildBitableSeed) {
          try {
            const seed = tpl.buildBitableSeed(vars, i18n.language)
            const snapshot = await getBitableSnapshot(selectedSpaceId, created.nodeId)
            let tableId = snapshot.tables[0]?.tableId
            let primaryFieldId = snapshot.fields.find(
              (f) => f.tableId === tableId && f.primary,
            )?.fieldId

            if (!tableId) {
              const tbl = await createBitableTable(selectedSpaceId, created.nodeId, {
                name: seed.tableName,
                description: seed.description,
              })
              tableId = tbl.tableId
              const after = await getBitableSnapshot(selectedSpaceId, created.nodeId)
              primaryFieldId = after.fields.find((f) => f.tableId === tableId && f.primary)?.fieldId
            }

            const fieldIdsByName: Record<string, string> = {}
            for (const f of seed.fields) {
              const createdField = await createBitableField(selectedSpaceId, created.nodeId, tableId, {
                name: f.name,
                type: f.type,
                width: f.width ?? 160,
                config: f.config,
              })
              fieldIdsByName[f.name] = createdField.fieldId
            }

            for (const row of seed.sampleRows) {
              const cells: Record<string, unknown> = {}
              for (const [k, v] of Object.entries(row)) {
                if (k === '__primary' && primaryFieldId) {
                  cells[primaryFieldId] = v
                } else if (fieldIdsByName[k]) {
                  cells[fieldIdsByName[k]] = v
                }
              }
              await createBitableRecord(selectedSpaceId, created.nodeId, tableId, cells)
            }
          } catch {
            // Bitable node still exists and opens cleanly
          }
        }
      }

      await queryClient.invalidateQueries({ queryKey: ['tree', selectedSpaceId] })
      toast.success(t('fbmTemplates.useDialog.createdToast', { name: createdName }))
      setActiveEntry(null)
      router.push(`/s/${selectedSpaceId}/${createdNodeId}`)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setInstantiating(false)
    }
  }

  // ---- Custom Template CRUD ----
  const saveTemplateMutation = useMutation({
    mutationFn: async (payload: SaveTemplatePayload) => {
      if (editingTpl) {
        if (manageScope === 'global') {
          return updateGlobalTemplate(editingTpl.templateId, payload)
        }
        return updateSpaceTemplate(selectedSpaceId, editingTpl.templateId, payload)
      }
      if (manageScope === 'global') {
        return createGlobalTemplate(payload)
      }
      return createSpaceTemplate(selectedSpaceId, payload)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['templates'] })
      toast.success(editingTpl ? t('templates.updatedToast') : t('templates.createdToast'))
      setEditorMode('list')
      setEditingTpl(null)
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const deleteTemplateMutation = useMutation({
    mutationFn: async (tpl: ExtendedDocTemplate) => {
      if (tpl.scope === 'global' || manageScope === 'global') {
        return deleteGlobalTemplate(tpl.templateId)
      }
      return deleteSpaceTemplate(selectedSpaceId, tpl.templateId)
    },
    onSuccess: () => {
      setDeleteTarget(null)
      void queryClient.invalidateQueries({ queryKey: ['templates'] })
      toast.success(t('templates.deletedToast'))
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const openNewTemplateEditor = () => {
    setEditingTpl(null)
    setTplName('')
    setTplCategory('')
    setTplDesc('')
    setTplFilename('{{title}}-{{date}}.md')
    setTplTags('')
    setTplContent('# {{title}}\n\n> {{date}} · {{author}} · {{space}}\n\n')
    setEditorMode('form')
  }

  const openEditTemplateEditor = (tpl: ExtendedDocTemplate) => {
    setEditingTpl(tpl)
    setTplName(tpl.name)
    setTplCategory(tpl.category || '')
    setTplDesc(tpl.description || '')
    setTplFilename(tpl.defaultFilename || '{{title}}.md')
    setTplTags((tpl.defaultTags ?? []).join(', '))
    setTplContent(tpl.content || '')
    setEditorMode('form')
  }

  const handleSaveCustomTemplate = (e: React.FormEvent) => {
    e.preventDefault()
    if (!tplName.trim()) return
    const tags = tplTags
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
    saveTemplateMutation.mutate({
      name: tplName.trim(),
      category: tplCategory.trim() || undefined,
      description: tplDesc.trim() || undefined,
      defaultFilename: tplFilename.trim() || undefined,
      defaultTags: tags,
      content: tplContent,
    })
  }

  const managedTemplatesList =
    manageScope === 'global' ? globalTemplatesQuery.data ?? [] : spaceTemplatesQuery.data ?? []

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-4 py-6 sm:px-8" data-testid="templates-page">
      {/* Page Hero Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="space-y-1">
          <h1 className="flex items-center gap-2.5 text-2xl font-bold tracking-tight">
            <LayoutTemplate className="size-6 text-primary" />
            <span>{t('fbmTemplates.title')}</span>
          </h1>
          <p className="max-w-2xl text-sm text-muted-foreground">{t('fbmTemplates.subtitle')}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {spaces.length > 0 && (
            <Select value={selectedSpaceId} onValueChange={setSelectedSpaceId}>
              <SelectTrigger className="h-9 w-[200px] text-xs">
                <SelectValue placeholder={t('fbmTemplates.useDialog.spaceLabel')} />
              </SelectTrigger>
              <SelectContent>
                {spaces.map((sp) => (
                  <SelectItem key={sp.spaceId} value={sp.spaceId}>
                    {sp.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-9 gap-1.5 text-xs"
            onClick={() => {
              setEditorMode('list')
              setManageOpen(true)
            }}
          >
            <Settings2 className="size-3.5" />
            {t('fbmTemplates.manageCustomBtn')}
          </Button>
        </div>
      </div>

      {/* Filter Bar: Suite Tabs + Search */}
      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <Tabs
          value={suiteFilter}
          onValueChange={(v) => setSuiteFilter(v as SuiteFilter)}
          className="w-full overflow-x-auto md:w-auto"
        >
          <TabsList className="h-9">
            {(['all', 'doc', 'form', 'bitable', 'sheet', 'whiteboard', 'mindnote', 'custom'] as const).map(
              (tab) => (
                <TabsTrigger key={tab} value={tab} className="text-xs">
                  {t(`fbmTemplates.suites.${tab}`)}
                </TabsTrigger>
              ),
            )}
          </TabsList>
        </Tabs>

        <div className="relative w-full md:w-72">
          <Search className="pointer-events-none absolute left-3 top-2.5 size-4 text-muted-foreground" />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('fbmTemplates.searchPlaceholder')}
            className="h-9 pl-9 text-sm"
          />
        </div>
      </div>

      {/* Template Grid */}
      {globalTemplatesQuery.isLoading && spacesQuery.isLoading ? (
        <div className="flex justify-center py-16">
          <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
      ) : filteredEntries.length === 0 ? (
        <Card>
          <CardContent className="py-14 text-center text-sm text-muted-foreground">
            {t('fbmTemplates.emptyResult')}
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {filteredEntries.map((entry) => {
            const meta = SUITE_META[entry.suite]
            return (
              <Card
                key={entry.id}
                className="group flex flex-col justify-between transition-all hover:border-primary/40 hover:shadow-sm"
              >
                <CardHeader className="space-y-2.5 pb-3">
                  <div className="flex items-center justify-between gap-2">
                    <span
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium',
                        meta.chipClass,
                      )}
                    >
                      {meta.icon}
                      <span>{t(`fbmTemplates.suites.${entry.suite}`)}</span>
                    </span>
                    <div className="flex items-center gap-1.5">
                      <Badge variant="outline" className="text-[10px]">
                        {entry.category}
                      </Badge>
                      <Badge
                        variant={entry.scopeBadge === 'builtin' ? 'secondary' : 'default'}
                        className="text-[10px]"
                      >
                        {t(`fbmTemplates.badges.${entry.scopeBadge}`)}
                      </Badge>
                    </div>
                  </div>

                  <div>
                    <CardTitle className="line-clamp-1 text-base">{entry.name}</CardTitle>
                    <CardDescription className="mt-1 line-clamp-2 text-xs leading-relaxed">
                      {entry.description}
                    </CardDescription>
                  </div>
                </CardHeader>

                <CardFooter className="flex items-center justify-between gap-2 border-t bg-muted/15 px-5 py-3">
                  <div className="flex flex-wrap gap-1">
                    {entry.tags.slice(0, 2).map((tg) => (
                      <span
                        key={tg}
                        className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                      >
                        #{tg}
                      </span>
                    ))}
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-7 gap-1 px-2 text-xs"
                      onClick={() => openUseDialog(entry)}
                    >
                      <Eye className="size-3.5" />
                      {t('fbmTemplates.previewBtn')}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      className="h-7 gap-1 px-2.5 text-xs"
                      onClick={() => openUseDialog(entry)}
                    >
                      <Sparkles className="size-3.5" />
                      {t('fbmTemplates.useBtn')}
                    </Button>
                  </div>
                </CardFooter>
              </Card>
            )
          })}
        </div>
      )}

      {/* Template Preview & Instantiate Dialog */}
      <Dialog open={activeEntry !== null} onOpenChange={(o) => !o && setActiveEntry(null)}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {activeEntry && SUITE_META[activeEntry.suite].icon}
              <span>{t('fbmTemplates.useDialog.title')}</span>
            </DialogTitle>
            <DialogDescription>{t('fbmTemplates.useDialog.desc')}</DialogDescription>
          </DialogHeader>

          {activeEntry && (
            <form onSubmit={(e) => void handleInstantiateTemplate(e)} className="space-y-4">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label>{t('fbmTemplates.useDialog.spaceLabel')}</Label>
                  <Select value={selectedSpaceId} onValueChange={setSelectedSpaceId}>
                    <SelectTrigger>
                      <SelectValue placeholder={t('fbmTemplates.useDialog.noSpaceHint')} />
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

                <div className="space-y-1.5">
                  <Label>{t('fbmTemplates.useDialog.titleLabel')}</Label>
                  <Input
                    value={useTitle}
                    onChange={(e) => setUseTitle(e.target.value)}
                    placeholder={t('fbmTemplates.useDialog.titlePlaceholder')}
                    required
                    autoFocus
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium text-foreground">
                    {t('fbmTemplates.useDialog.previewHeading')}
                  </span>
                  <span className="font-mono text-[11px] text-muted-foreground">
                    {t('fbmTemplates.useDialog.varsHint')}
                  </span>
                </div>
                <ScrollArea className="max-h-56 rounded-xl border bg-muted/25 p-3.5">
                  <pre className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-foreground">
                    {previewText}
                  </pre>
                </ScrollArea>
              </div>

              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setActiveEntry(null)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type="submit"
                  disabled={instantiating || !selectedSpaceId || !useTitle.trim()}
                  className="gap-1.5"
                >
                  {instantiating ? (
                    <Loader2 className="size-4 animate-spin" />
                  ) : (
                    <Sparkles className="size-4" />
                  )}
                  {instantiating
                    ? t('fbmTemplates.useDialog.creating')
                    : t('fbmTemplates.useDialog.createBtn')}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      {/* Manage Custom Templates Dialog */}
      <Dialog open={manageOpen} onOpenChange={setManageOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t('fbmTemplates.manageDialog.title')}</DialogTitle>
            <DialogDescription>{t('fbmTemplates.manageDialog.desc')}</DialogDescription>
          </DialogHeader>

          {editorMode === 'list' ? (
            <div className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="inline-flex rounded-lg border bg-muted/40 p-0.5">
                  <button
                    type="button"
                    onClick={() => setManageScope('space')}
                    className={cn(
                      'rounded-md px-3 py-1 text-xs font-medium transition-colors cursor-pointer',
                      manageScope === 'space'
                        ? 'bg-background text-foreground shadow-2xs'
                        : 'text-muted-foreground',
                    )}
                  >
                    {t('fbmTemplates.manageDialog.scopeSpace')}
                  </button>
                  {isAdmin && (
                    <button
                      type="button"
                      onClick={() => setManageScope('global')}
                      className={cn(
                        'rounded-md px-3 py-1 text-xs font-medium transition-colors cursor-pointer',
                        manageScope === 'global'
                          ? 'bg-background text-foreground shadow-2xs'
                          : 'text-muted-foreground',
                      )}
                    >
                      {t('fbmTemplates.manageDialog.scopeGlobal')}
                    </button>
                  )}
                </div>

                <Button
                  type="button"
                  size="sm"
                  className="h-8 gap-1.5 text-xs"
                  disabled={manageScope === 'space' && !selectedSpaceId}
                  onClick={openNewTemplateEditor}
                >
                  <Plus className="size-3.5" />
                  {t('fbmTemplates.manageDialog.newTemplate')}
                </Button>
              </div>

              <ScrollArea className="max-h-80 rounded-xl border">
                {managedTemplatesList.length === 0 ? (
                  <div className="py-12 text-center text-xs text-muted-foreground">
                    {t('fbmTemplates.manageDialog.empty')}
                  </div>
                ) : (
                  <div className="divide-y">
                    {managedTemplatesList.map((tpl) => (
                      <div
                        key={tpl.templateId}
                        className="flex items-center justify-between gap-3 px-4 py-3"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2">
                            <span className="truncate text-sm font-medium">{tpl.name}</span>
                            {tpl.category && (
                              <Badge variant="secondary" className="text-[10px]">
                                {tpl.category}
                              </Badge>
                            )}
                          </div>
                          <p className="truncate text-xs text-muted-foreground">
                            {tpl.description || tpl.defaultFilename}
                          </p>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7"
                            aria-label={t('fbmTemplates.manageDialog.editTemplate')}
                            onClick={() => openEditTemplateEditor(tpl)}
                          >
                            <Pencil className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7 text-muted-foreground hover:text-destructive"
                            aria-label={t('common.delete')}
                            onClick={() => setDeleteTarget(tpl)}
                          >
                            <Trash2 className="size-3.5" />
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </ScrollArea>
            </div>
          ) : (
            <form onSubmit={handleSaveCustomTemplate} className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label className="text-xs">{t('fbmTemplates.manageDialog.nameLabel')}</Label>
                  <Input
                    value={tplName}
                    onChange={(e) => setTplName(e.target.value)}
                    placeholder={t('fbmTemplates.manageDialog.namePlaceholder')}
                    required
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-xs">{t('fbmTemplates.manageDialog.categoryLabel')}</Label>
                  <Input
                    value={tplCategory}
                    onChange={(e) => setTplCategory(e.target.value)}
                    placeholder={t('fbmTemplates.manageDialog.categoryPlaceholder')}
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label className="text-xs">{t('fbmTemplates.manageDialog.filenameLabel')}</Label>
                  <Input
                    value={tplFilename}
                    onChange={(e) => setTplFilename(e.target.value)}
                    placeholder={t('fbmTemplates.manageDialog.filenamePlaceholder')}
                    className="font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-xs">{t('fbmTemplates.manageDialog.tagsLabel')}</Label>
                  <Input value={tplTags} onChange={(e) => setTplTags(e.target.value)} />
                </div>
              </div>

              <div className="space-y-1">
                <Label className="text-xs">{t('fbmTemplates.manageDialog.descLabel')}</Label>
                <Input
                  value={tplDesc}
                  onChange={(e) => setTplDesc(e.target.value)}
                  placeholder={t('fbmTemplates.manageDialog.descPlaceholder')}
                />
              </div>

              <div className="space-y-1">
                <Label className="text-xs">{t('fbmTemplates.manageDialog.contentLabel')}</Label>
                <Textarea
                  value={tplContent}
                  onChange={(e) => setTplContent(e.target.value)}
                  rows={7}
                  className="font-mono text-xs"
                />
              </div>

              <DialogFooter>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setEditorMode('list')
                    setEditingTpl(null)
                  }}
                >
                  {t('common.cancel')}
                </Button>
                <Button
                  type="submit"
                  disabled={saveTemplateMutation.isPending || !tplName.trim()}
                >
                  {saveTemplateMutation.isPending && <Loader2 className="size-4 animate-spin" />}
                  {t('fbmTemplates.manageDialog.saveBtn')}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      {/* Delete Template Confirmation */}
      <AlertDialog open={deleteTarget !== null} onOpenChange={(o) => !o && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('fbmTemplates.manageDialog.deleteConfirmTitle', {
                name: deleteTarget?.name ?? '',
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('fbmTemplates.manageDialog.deleteConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => deleteTarget && deleteTemplateMutation.mutate(deleteTarget)}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {deleteTemplateMutation.isPending && <Loader2 className="size-4 animate-spin" />}
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
