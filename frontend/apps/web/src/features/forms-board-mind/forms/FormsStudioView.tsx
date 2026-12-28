'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  arrayMove,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  AlignLeft,
  ArrowDown,
  ArrowUp,
  BarChart3,
  CalendarClock,
  Check,
  CheckSquare,
  ChevronDownSquare,
  CircleDot,
  Copy,
  Eye,
  Gauge,
  GitBranch,
  Grid2x2,
  GripVertical,
  Hash,
  Link2,
  ListChecks,
  ListTree,
  Loader2,
  Mail,
  Minus,
  Monitor,
  Palette,
  Paperclip,
  Pause,
  PenTool,
  Phone,
  Play,
  Plus,
  RefreshCw,
  Rocket,
  Save,
  Share2,
  SlidersHorizontal,
  Smartphone,
  Sparkles,
  Star,
  Table2,
  Trash2,
  Type,
  Users,
  Wand2,
} from 'lucide-react'
import { toast } from 'sonner'
import { KanriApiError, mapApiError, type SpaceNode } from '@/lib/api'
import { isVersionConflictError } from '@/lib/api/errors'
import type { EditorConflictPolicy } from '@/lib/sync/saveCoordinator'
import { mergeFormDefinition3Way } from '@/lib/sync/suiteMergers'
import { usePaneSaveShortcut } from '@/lib/sync/usePaneSaveShortcut'
import { useBootstrap } from '@/providers/AppProviders'
import {
  useHasNodeShellHeaderSlot,
  useRegisterNodeShellHeaderSlot,
} from '@/features/collaboration/NodeShellHeaderSlotContext'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import {
  callAiEditorAssist,
  getFormDefinition,
  getFormSharePolicy,
  saveFormDefinition,
  updateFormSharePolicy,
} from '../api'
import '../i18n'
import { FormRespondentStage } from './FormRespondentStage'
import { FormsAnalyticsTab } from './FormsAnalyticsTab'
import { FormsPublishTab } from './FormsPublishTab'
import { QuestionControl } from './QuestionControl'
import {
  ALL_QUESTION_TYPES,
  COVER_GRADIENT_PRESETS,
  buildMatrixOptions,
  createDefaultQuestion,
  extractMatrixAxes,
  makeId,
  type FormDefinition,
  type FormLogicRule,
  type FormMode,
  type FormPage,
  type FormQuestion,
  type LogicActionType,
  type LogicOperator,
  type QuestionType,
} from './types'

export interface FormsStudioViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
}

const QUESTION_TYPE_ICONS: Record<QuestionType, React.ReactNode> = {
  short_text: <Type className="size-3.5" />,
  long_text: <AlignLeft className="size-3.5" />,
  number: <Hash className="size-3.5" />,
  email: <Mail className="size-3.5" />,
  phone: <Phone className="size-3.5" />,
  url: <Link2 className="size-3.5" />,
  single_choice: <CircleDot className="size-3.5" />,
  multi_choice: <CheckSquare className="size-3.5" />,
  dropdown: <ChevronDownSquare className="size-3.5" />,
  cascade: <ListTree className="size-3.5" />,
  rating: <Star className="size-3.5" />,
  nps: <Gauge className="size-3.5" />,
  matrix_single: <Grid2x2 className="size-3.5" />,
  matrix_scale: <Table2 className="size-3.5" />,
  datetime: <CalendarClock className="size-3.5" />,
  person_dept: <Users className="size-3.5" />,
  attachment: <Paperclip className="size-3.5" />,
  signature: <PenTool className="size-3.5" />,
  section_divider: <Minus className="size-3.5" />,
}

function buildSmartPresetPack(
  packId: 'csat' | 'bugIntake' | 'eventRsvp' | 'teamPulse',
  pageId: string,
  startIdx: number,
  isZh: boolean,
): FormQuestion[] {
  switch (packId) {
    case 'csat':
      return [
        {
          ...createDefaultQuestion('nps', pageId, startIdx, isZh ? '您向同行推荐我们产品的可能性有多大？' : 'How likely are you to recommend our product?'),
          required: true,
        },
        {
          ...createDefaultQuestion('rating', pageId, startIdx + 1, isZh ? '整体使用满意度评分' : 'Overall product satisfaction'),
          required: true,
        },
        {
          ...createDefaultQuestion('multi_choice', pageId, startIdx + 2, isZh ? '您最常使用的核心模块有哪些？' : 'Which modules do you use most?'),
          options: [
            { optionId: makeId('opt'), label: isZh ? '云文档协作' : 'Cloud Docs' },
            { optionId: makeId('opt'), label: isZh ? '多维表格' : 'Bitable' },
            { optionId: makeId('opt'), label: isZh ? '独立表单' : 'Forms Studio' },
            { optionId: makeId('opt'), label: isZh ? '画板与思维笔记' : 'Whiteboard & MindNotes' },
          ],
        },
        {
          ...createDefaultQuestion('long_text', pageId, startIdx + 3, isZh ? '最希望我们在下个版本改进什么？' : 'What should we improve next?'),
        },
      ]
    case 'bugIntake':
      return [
        {
          ...createDefaultQuestion('short_text', pageId, startIdx, isZh ? '问题简述' : 'Issue Summary'),
          required: true,
          defaultPrefillKey: 'summary',
        },
        {
          ...createDefaultQuestion('single_choice', pageId, startIdx + 1, isZh ? '严重级别' : 'Severity'),
          required: true,
          options: [
            { optionId: makeId('opt'), label: 'P0 · Blocker' },
            { optionId: makeId('opt'), label: 'P1 · Critical' },
            { optionId: makeId('opt'), label: 'P2 · Normal' },
            { optionId: makeId('opt'), label: 'P3 · Minor' },
          ],
        },
        {
          ...createDefaultQuestion('cascade', pageId, startIdx + 2, isZh ? '所属模块 / 端' : 'Affected Module / Surface'),
          options: [
            { optionId: makeId('cas'), label: 'Web / Cloud Docs' },
            { optionId: makeId('cas'), label: 'Web / Forms & Bitable' },
            { optionId: makeId('cas'), label: 'Desktop / Sync Engine' },
            { optionId: makeId('cas'), label: 'Backend / API & Auth' },
          ],
        },
        {
          ...createDefaultQuestion('long_text', pageId, startIdx + 3, isZh ? '复现步骤与预期表现' : 'Steps to reproduce & expected behavior'),
          required: true,
        },
        {
          ...createDefaultQuestion('attachment', pageId, startIdx + 4, isZh ? '截图或日志附件' : 'Screenshots or Logs'),
        },
      ]
    case 'eventRsvp':
      return [
        {
          ...createDefaultQuestion('short_text', pageId, startIdx, isZh ? '您的姓名' : 'Full Name'),
          required: true,
          defaultPrefillKey: 'name',
        },
        {
          ...createDefaultQuestion('email', pageId, startIdx + 1, isZh ? '工作邮箱' : 'Work Email'),
          required: true,
          defaultPrefillKey: 'email',
        },
        {
          ...createDefaultQuestion('single_choice', pageId, startIdx + 2, isZh ? '参与方式' : 'Attendance Mode'),
          required: true,
          options: [
            { optionId: makeId('opt'), label: isZh ? '现场参会' : 'In-person' },
            { optionId: makeId('opt'), label: isZh ? '线上直播' : 'Virtual Livestream' },
          ],
        },
        {
          ...createDefaultQuestion('datetime', pageId, startIdx + 3, isZh ? '预计抵达时间' : 'Estimated Arrival Time'),
        },
      ]
    case 'teamPulse':
      return [
        {
          ...createDefaultQuestion('matrix_scale', pageId, startIdx, isZh ? '本周工作状态自评 (1-5)' : 'Weekly Team Pulse (1-5)'),
          options: buildMatrixOptions(
            isZh ? ['目标清晰度', '跨组协作顺畅度', '工作负荷健康度'] : ['Goal Clarity', 'Team Collaboration', 'Workload Balance'],
            ['1', '2', '3', '4', '5'],
          ),
        },
        {
          ...createDefaultQuestion('long_text', pageId, startIdx + 1, isZh ? '本周最大的卡点或需要协助的事项' : 'Top blockers or support needed'),
        },
      ]
  }
}

function serializeFormForDiff(def: FormDefinition): string {
  return JSON.stringify({
    title: def.title,
    mode: def.mode,
    headerConfig: def.headerConfig,
    pages: def.pages,
    linkedBitable: def.linkedBitable ?? null,
    questions: def.questions,
    logicRules: def.logicRules,
  })
}

function SortableQuestionCard({
  question,
  index,
  total,
  selected,
  hasLogic,
  readOnly,
  viewport,
  accentHex,
  value,
  onSelect,
  onMove,
  onDuplicate,
  onDelete,
  onSimChange,
}: {
  question: FormQuestion
  index: number
  total: number
  selected: boolean
  hasLogic: boolean
  readOnly: boolean
  viewport: 'desktop' | 'mobile'
  accentHex: string
  value: unknown
  onSelect: () => void
  onMove: (dir: -1 | 1) => void
  onDuplicate: () => void
  onDelete: () => void
  onSimChange: (val: unknown) => void
}) {
  const { t } = useTranslation('kanri')
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: question.questionId,
    disabled: readOnly,
  })

  const style: React.CSSProperties = {
    transform: CSS.Transform.toString(transform),
    transition,
  }

  return (
    <div
      ref={setNodeRef}
      style={style}
      onClick={onSelect}
      className={cn(
        'group relative rounded-2xl border bg-card p-5 transition-shadow cursor-pointer',
        selected
          ? 'border-primary ring-2 ring-primary/15 shadow-sm'
          : 'border-border hover:border-primary/40',
        isDragging && 'z-20 opacity-90 shadow-xl ring-2 ring-primary/30',
      )}
    >
      {/* Quick Actions Toolbar */}
      {!readOnly && (
        <div
          className={cn(
            'absolute right-3 top-3 flex items-center gap-0.5 rounded-lg border bg-background/95 p-0.5 shadow-xs transition-opacity',
            selected ? 'opacity-100' : 'opacity-0 group-hover:opacity-100',
          )}
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className="flex size-7 cursor-grab items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground active:cursor-grabbing"
            aria-label={t('fbmForms.stage.dragHandle')}
            {...attributes}
            {...listeners}
          >
            <GripVertical className="size-3.5" />
          </button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            disabled={index === 0}
            onClick={() => onMove(-1)}
            aria-label={t('fbmForms.stage.moveUp')}
          >
            <ArrowUp className="size-3.5" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            disabled={index === total - 1}
            onClick={() => onMove(1)}
            aria-label={t('fbmForms.stage.moveDown')}
          >
            <ArrowDown className="size-3.5" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            onClick={onDuplicate}
            aria-label={t('fbmForms.stage.duplicate')}
          >
            <Copy className="size-3.5" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 text-muted-foreground hover:text-destructive"
            onClick={onDelete}
            aria-label={t('fbmForms.stage.delete')}
          >
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      )}

      {/* Question Title & Badges */}
      {question.type !== 'section_divider' && (
        <div className="mb-3 pr-36">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="tabular-nums text-xs font-semibold text-muted-foreground">
              {index + 1}.
            </span>
            <span className="text-sm font-semibold text-foreground">
              {question.title}
            </span>
            {question.required && (
              <span className="text-sm font-bold text-destructive">*</span>
            )}
            {hasLogic && (
              <Badge variant="secondary" className="h-5 gap-1 px-1.5 text-[10px]">
                <GitBranch className="size-2.5" />
                {t('fbmForms.stage.logicTag')}
              </Badge>
            )}
            {question.defaultPrefillKey && (
              <Badge variant="outline" className="h-5 px-1.5 font-mono text-[10px]">
                ?prefill_{question.defaultPrefillKey}
              </Badge>
            )}
          </div>
          {question.description && (
            <p className="mt-1 text-xs text-muted-foreground">
              {question.description}
            </p>
          )}
        </div>
      )}

      <QuestionControl
        question={question}
        value={value}
        onChange={onSimChange}
        compact={viewport === 'mobile'}
        dryRun
        accentHex={accentHex}
      />
    </div>
  )
}

export function FormsStudioView({ spaceId, node, readOnly = false }: FormsStudioViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const queryClient = useQueryClient()
  const hasHeaderSlot = useHasNodeShellHeaderSlot()

  const autoSaveDebounceMs = siteConfig?.portal?.editorAutoSaveDebounceMs ?? 1500
  const conflictPolicy =
    (siteConfig?.portal?.editorConflictPolicy as EditorConflictPolicy | undefined) ??
    'auto_merge_clean'

  const [activeTab, setActiveTab] = useState<'design' | 'publish' | 'analytics'>('design')
  const [viewport, setViewport] = useState<'desktop' | 'mobile'>('desktop')
  const [inspectorTab, setInspectorTab] = useState<'properties' | 'logic'>('properties')
  const [draft, setDraft] = useState<FormDefinition | null>(null)
  const [selectedPageId, setSelectedPageId] = useState<string>('page_1')
  const [selectedQuestionId, setSelectedQuestionId] = useState<string | null>(null)
  const [simAnswers, setSimAnswers] = useState<Record<string, unknown>>({})
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [formConflict, setFormConflict] = useState<{
    remoteDef: FormDefinition
    remoteSchemaVersion: number
  } | null>(null)
  const formConflictRef = useRef<{
    remoteDef: FormDefinition
    remoteSchemaVersion: number
  } | null>(null)
  formConflictRef.current = formConflict
  const [aiDialogOpen, setAiDialogOpen] = useState(false)
  const [aiPrompt, setAiPrompt] = useState('')
  const [aiGenerating, setAiGenerating] = useState(false)
  const [previewOpen, setPreviewOpen] = useState(false)

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  const containerRef = useRef<HTMLDivElement | null>(null)
  const autoSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const mountedRef = useRef(true)
  const nodeRef = useRef<SpaceNode>(node)
  nodeRef.current = node
  const hydratedNodeIdRef = useRef<string | null>(null)
  const draftRef = useRef<FormDefinition | null>(null)
  const baseDefRef = useRef<FormDefinition | null>(null)
  const schemaVersionRef = useRef<number | undefined>(undefined)
  const lastSavedPayloadRef = useRef<string>('')
  const editSeqRef = useRef(0)
  const savingRef = useRef(false)
  const pendingSaveRef = useRef<{ showToast: boolean } | null>(null)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
    }
  }, [])

  useEffect(() => {
    hydratedNodeIdRef.current = null
    draftRef.current = null
    baseDefRef.current = null
    schemaVersionRef.current = undefined
    lastSavedPayloadRef.current = ''
    pendingSaveRef.current = null
    setFormConflict(null)
    if (autoSaveTimerRef.current) {
      clearTimeout(autoSaveTimerRef.current)
      autoSaveTimerRef.current = null
    }
  }, [node.nodeId])

  const formQuery = useQuery({
    queryKey: ['form-definition', spaceId, node.nodeId],
    queryFn: ({ signal }) => getFormDefinition(spaceId, node.nodeId, signal),
    enabled: Boolean(spaceId && node.nodeId),
  })

  const policyQuery = useQuery({
    queryKey: ['form-policy', spaceId, node.nodeId],
    queryFn: ({ signal }) => getFormSharePolicy(spaceId, node.nodeId, signal),
    enabled: Boolean(spaceId && node.nodeId),
  })

  useEffect(() => {
    const loaded = formQuery.data
    if (!loaded) return
    if (hydratedNodeIdRef.current === node.nodeId) return
    hydratedNodeIdRef.current = node.nodeId
    const cleanTitle =
      loaded.title && loaded.title !== 'Untitled Form'
        ? loaded.title
        : nodeRef.current.name.replace(/\.kform$/i, '') || loaded.title
    const pages: FormPage[] =
      loaded.pages && loaded.pages.length > 0
        ? loaded.pages
        : [{ pageId: 'page_1', title: t('fbmForms.palette.pageDefault', { index: 1 }), orderIndex: 0 }]
    const defaultCover = COVER_GRADIENT_PRESETS[0]!
    const firstPage = pages[0]!
    const hydrated: FormDefinition = {
      ...loaded,
      title: cleanTitle,
      pages,
      headerConfig: {
        coverSource: loaded.headerConfig?.coverSource || 'gradient',
        coverValue: loaded.headerConfig?.coverValue || defaultCover.gradient,
        accentHex: loaded.headerConfig?.accentHex || defaultCover.accent,
        intro: loaded.headerConfig?.intro ?? '',
        ...loaded.headerConfig,
      },
      questions: loaded.questions ?? [],
      logicRules: loaded.logicRules ?? [],
    }
    draftRef.current = hydrated
    baseDefRef.current = hydrated
    schemaVersionRef.current = hydrated.schemaVersion
    lastSavedPayloadRef.current = serializeFormForDiff(hydrated)
    setDraft(hydrated)
    setFormConflict(null)
    setSelectedPageId((prev) =>
      pages.some((p) => p.pageId === prev) ? prev : firstPage.pageId,
    )
    setSelectedQuestionId((prev) =>
      prev && hydrated.questions.some((q) => q.questionId === prev)
        ? prev
        : hydrated.questions[0]?.questionId ?? null,
    )
    setDirty(false)
  }, [formQuery.data, node.nodeId, t])

  // Serialized save with OCC baseSchemaVersion + 3-way auto-merge on forms.version_conflict
  const persistForm = useCallback(
    async (
      showToast: boolean,
      options?: { forceBaseSchemaVersion?: number; overrideDraft?: FormDefinition },
    ): Promise<boolean> => {
      if (readOnly) return false
      if (autoSaveTimerRef.current) {
        clearTimeout(autoSaveTimerRef.current)
        autoSaveTimerRef.current = null
      }
      if (!showToast && formConflictRef.current && options?.forceBaseSchemaVersion === undefined) {
        return false
      }
      if (savingRef.current) {
        pendingSaveRef.current = {
          showToast: Boolean(pendingSaveRef.current?.showToast || showToast),
        }
        return false
      }
      const snapshot = options?.overrideDraft ?? draftRef.current
      if (!snapshot) return false

      const serialized = serializeFormForDiff(snapshot)
      // Deduplicate saves: never burn a new schemaVersion when form definition is unchanged
      if (
        options?.forceBaseSchemaVersion === undefined &&
        !options?.overrideDraft &&
        serialized === lastSavedPayloadRef.current
      ) {
        if (mountedRef.current) {
          setDirty(false)
        }
        if (showToast) {
          toast.success(t('fbmForms.save.savedToast'))
        }
        return true
      }

      const seqAtStart = editSeqRef.current
      const baseSchemaVersion =
        options?.forceBaseSchemaVersion ?? schemaVersionRef.current ?? snapshot.schemaVersion
      savingRef.current = true
      setSaving(true)
      let succeeded = false
      try {
        const saved = await saveFormDefinition(spaceId, node.nodeId, snapshot, {
          baseSchemaVersion,
        })
        lastSavedPayloadRef.current = serialized
        baseDefRef.current = { ...snapshot, schemaVersion: saved.schemaVersion, updatedAt: saved.updatedAt }
        schemaVersionRef.current = saved.schemaVersion
        succeeded = true
        queryClient.setQueryData(['form-definition', spaceId, node.nodeId], saved)
        // Sync server-assigned schemaVersion & updatedAt without clobbering newer local edits
        if (draftRef.current) {
          draftRef.current = {
            ...draftRef.current,
            schemaVersion: saved.schemaVersion,
            updatedAt: saved.updatedAt,
          }
        }
        if (mountedRef.current) {
          setFormConflict(null)
          setDraft((prev) =>
            prev
              ? {
                  ...prev,
                  schemaVersion: saved.schemaVersion,
                  updatedAt: saved.updatedAt,
                }
              : prev,
          )
          if (editSeqRef.current === seqAtStart && !pendingSaveRef.current) {
            setDirty(false)
          }
        }
        if (options?.forceBaseSchemaVersion !== undefined) {
          toast.success(t('occ.overwrittenToast'))
        } else if (showToast) {
          toast.success(t('fbmForms.save.savedToast'))
        }
        return true
      } catch (err) {
        pendingSaveRef.current = null
        if (isVersionConflictError(err)) {
          const params =
            err instanceof KanriApiError && err.params && typeof err.params === 'object'
              ? err.params
              : {}
          let remoteDef = params.currentDefinition as FormDefinition | undefined
          let remoteSchemaVersion =
            typeof params.currentSchemaVersion === 'number'
              ? params.currentSchemaVersion
              : remoteDef?.schemaVersion
          if (!remoteDef) {
            try {
              remoteDef = await getFormDefinition(spaceId, node.nodeId)
              remoteSchemaVersion = remoteDef.schemaVersion
            } catch {
              // fall through to error toast
            }
          }
          if (remoteDef) {
            const targetRemoteVer = remoteSchemaVersion ?? remoteDef.schemaVersion
            const baseDef = baseDefRef.current
            if (
              baseDef &&
              conflictPolicy === 'auto_merge_clean' &&
              options?.forceBaseSchemaVersion === undefined
            ) {
              const mergeRes = mergeFormDefinition3Way(
                baseDef as unknown as Record<string, unknown>,
                snapshot as unknown as Record<string, unknown>,
                remoteDef as unknown as Record<string, unknown>,
              )
              if (!mergeRes.hasConflicts) {
                const mergedDef = mergeRes.merged as unknown as FormDefinition
                try {
                  const savedMerged = await saveFormDefinition(spaceId, node.nodeId, mergedDef, {
                    baseSchemaVersion: targetRemoteVer,
                  })
                  const finalDef: FormDefinition = {
                    ...mergedDef,
                    schemaVersion: savedMerged.schemaVersion,
                    updatedAt: savedMerged.updatedAt,
                  }
                  const finalSerialized = serializeFormForDiff(finalDef)
                  draftRef.current = finalDef
                  baseDefRef.current = finalDef
                  schemaVersionRef.current = savedMerged.schemaVersion
                  lastSavedPayloadRef.current = finalSerialized
                  succeeded = true
                  queryClient.setQueryData(['form-definition', spaceId, node.nodeId], savedMerged)
                  if (mountedRef.current) {
                    setFormConflict(null)
                    setDraft(finalDef)
                    setDirty(false)
                  }
                  toast.info(
                    t('occ.autoMerged', { count: Math.max(1, mergeRes.autoMergedCount) }),
                  )
                  return true
                } catch {
                  // If auto-merged save also collided, fall through to conflict banner
                }
              }
            }
            if (mountedRef.current) {
              setFormConflict({
                remoteDef,
                remoteSchemaVersion: targetRemoteVer,
              })
            }
            return false
          }
        }
        toast.error(mapApiError(err).message)
        return false
      } finally {
        savingRef.current = false
        if (mountedRef.current) {
          setSaving(false)
        }
        const queued = pendingSaveRef.current
        if (succeeded && queued && mountedRef.current) {
          pendingSaveRef.current = null
          void persistForm(queued.showToast)
        }
      }
    },
    [conflictPolicy, node.nodeId, queryClient, readOnly, spaceId, t],
  )

  const handleReloadLatestForm = useCallback(async () => {
    try {
      const latest = formConflict?.remoteDef ?? (await getFormDefinition(spaceId, node.nodeId))
      const pages: FormPage[] =
        latest.pages && latest.pages.length > 0
          ? latest.pages
          : [{ pageId: 'page_1', title: t('fbmForms.palette.pageDefault', { index: 1 }), orderIndex: 0 }]
      const hydrated: FormDefinition = {
        ...latest,
        pages,
        questions: latest.questions ?? [],
        logicRules: latest.logicRules ?? [],
      }
      draftRef.current = hydrated
      baseDefRef.current = hydrated
      schemaVersionRef.current = hydrated.schemaVersion
      lastSavedPayloadRef.current = serializeFormForDiff(hydrated)
      queryClient.setQueryData(['form-definition', spaceId, node.nodeId], hydrated)
      if (mountedRef.current) {
        setDraft(hydrated)
        setFormConflict(null)
        setDirty(false)
      }
      toast.success(t('occ.reloadedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }, [formConflict?.remoteDef, node.nodeId, queryClient, spaceId, t])

  const handleForceOverwriteForm = useCallback(async () => {
    if (!formConflict) return
    await persistForm(true, { forceBaseSchemaVersion: formConflict.remoteSchemaVersion })
  }, [formConflict, persistForm])

  const mutateDraft = useCallback(
    (updater: (prev: FormDefinition) => FormDefinition) => {
      const current = draftRef.current
      if (!current) return
      const next = updater(current)
      draftRef.current = next
      setDraft(next)
      if (!readOnly) {
        editSeqRef.current += 1
        setDirty(true)
        if (!formConflictRef.current) {
          if (autoSaveTimerRef.current) clearTimeout(autoSaveTimerRef.current)
          autoSaveTimerRef.current = setTimeout(() => {
            void persistForm(false)
          }, autoSaveDebounceMs)
        }
      }
    },
    [autoSaveDebounceMs, persistForm, readOnly],
  )

  const handleManualSave = useCallback(async () => {
    if (!draftRef.current || readOnly) return
    await persistForm(true)
  }, [persistForm, readOnly])

  // Focus-scoped Ctrl+S / Cmd+S manual save shortcut
  usePaneSaveShortcut(
    containerRef,
    () => {
      void handleManualSave()
    },
    !readOnly,
  )

  // Warn before closing/reloading tab with unsaved form edits
  useEffect(() => {
    if (readOnly || (!dirty && !saving)) return
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [dirty, saving, readOnly])

  const pageQuestions = useMemo(() => {
    if (!draft) return []
    return draft.questions
      .filter((q) => (q.pageId || draft.pages[0]?.pageId) === selectedPageId)
      .sort((a, b) => a.orderIndex - b.orderIndex)
  }, [draft, selectedPageId])

  const selectedQuestion = useMemo(
    () => draft?.questions.find((q) => q.questionId === selectedQuestionId) ?? null,
    [draft, selectedQuestionId],
  )

  const addQuestion = (type: QuestionType) => {
    if (!draft || readOnly) return
    const nextQ = createDefaultQuestion(
      type,
      selectedPageId,
      draft.questions.length,
      t(`fbmForms.palette.types.${type}`),
    )
    mutateDraft((prev) => ({
      ...prev,
      questions: [...prev.questions, nextQ],
    }))
    setSelectedQuestionId(nextQ.questionId)
    setInspectorTab('properties')
  }

  const updateQuestion = (questionId: string, patch: Partial<FormQuestion>) => {
    if (readOnly) return
    mutateDraft((prev) => ({
      ...prev,
      questions: prev.questions.map((q) =>
        q.questionId === questionId ? { ...q, ...patch } : q,
      ),
    }))
  }

  const duplicateQuestion = (question: FormQuestion) => {
    if (readOnly) return
    const clone: FormQuestion = {
      ...question,
      questionId: makeId('q'),
      title: `${question.title} (Copy)`,
      options: (question.options ?? []).map((o) => ({ ...o, optionId: makeId('opt') })),
      validation: question.validation ? { ...question.validation } : undefined,
    }
    mutateDraft((prev) => {
      const idx = prev.questions.findIndex((q) => q.questionId === question.questionId)
      const list = [...prev.questions]
      list.splice(idx + 1, 0, clone)
      return {
        ...prev,
        questions: list.map((q, i) => ({ ...q, orderIndex: i })),
      }
    })
    setSelectedQuestionId(clone.questionId)
  }

  const deleteQuestion = (questionId: string) => {
    if (readOnly) return
    mutateDraft((prev) => ({
      ...prev,
      questions: prev.questions
        .filter((q) => q.questionId !== questionId)
        .map((q, i) => ({ ...q, orderIndex: i })),
      logicRules: prev.logicRules
        .map((r) => ({
          ...r,
          conditions: r.conditions.filter((c) => c.questionId !== questionId),
          actions: r.actions.filter((a) => a.targetId !== questionId),
        }))
        .filter((r) => r.conditions.length > 0 || r.actions.length > 0),
    }))
    if (selectedQuestionId === questionId) {
      setSelectedQuestionId(null)
    }
  }

  const moveQuestionInPage = (questionId: string, dir: -1 | 1) => {
    if (!draft || readOnly) return
    const currentIdx = pageQuestions.findIndex((q) => q.questionId === questionId)
    const swapIdx = currentIdx + dir
    const swapTarget = pageQuestions[swapIdx]
    if (currentIdx < 0 || !swapTarget) return
    const targetId = swapTarget.questionId
    mutateDraft((prev) => {
      const list = [...prev.questions]
      const idxA = list.findIndex((q) => q.questionId === questionId)
      const idxB = list.findIndex((q) => q.questionId === targetId)
      const itemA = list[idxA]
      const itemB = list[idxB]
      if (idxA < 0 || idxB < 0 || !itemA || !itemB) return prev
      list[idxA] = itemB
      list[idxB] = itemA
      return {
        ...prev,
        questions: list.map((q, i) => ({ ...q, orderIndex: i })),
      }
    })
  }

  const addPage = () => {
    if (!draft || readOnly) return
    const nextIdx = draft.pages.length + 1
    const newPage: FormPage = {
      pageId: makeId('page'),
      title: t('fbmForms.palette.pageDefault', { index: nextIdx }),
      orderIndex: draft.pages.length,
    }
    mutateDraft((prev) => ({
      ...prev,
      pages: [...prev.pages, newPage],
    }))
    setSelectedPageId(newPage.pageId)
  }

  const deletePage = (pageId: string) => {
    if (!draft || readOnly || draft.pages.length <= 1) return
    const remaining = draft.pages.filter((p) => p.pageId !== pageId)
    const fallbackPage = remaining[0]
    if (!fallbackPage) return
    const fallbackPageId = fallbackPage.pageId
    mutateDraft((prev) => ({
      ...prev,
      pages: remaining.map((p, i) => ({ ...p, orderIndex: i })),
      questions: prev.questions.map((q) =>
        q.pageId === pageId ? { ...q, pageId: fallbackPageId } : q,
      ),
    }))
    if (selectedPageId === pageId) {
      setSelectedPageId(fallbackPageId)
    }
  }

  const handleInsertPresetPack = (packId: 'csat' | 'bugIntake' | 'eventRsvp' | 'teamPulse') => {
    if (!draft) return
    const isZh = i18n.language.startsWith('zh')
    const generated = buildSmartPresetPack(packId, selectedPageId, draft.questions.length, isZh)
    mutateDraft((prev) => ({
      ...prev,
      questions: [...prev.questions, ...generated],
    }))
    setSelectedQuestionId(generated[0]?.questionId ?? null)
    setAiDialogOpen(false)
    toast.success(t('fbmForms.palette.aiAddedToast', { count: generated.length }))
  }

  const handleAiGenerateQuestions = async () => {
    if (!draft || !aiPrompt.trim()) return
    setAiGenerating(true)
    const isZh = i18n.language.startsWith('zh')
    try {
      let generated: FormQuestion[] = []
      if (siteConfig.ai.enabled) {
        const res = await callAiEditorAssist({
          action: 'polish',
          content: `Generate 4 concise form questions (one per line, no numbering) for this survey topic: ${aiPrompt.trim()}`,
        })
        const lines = (res.result || '')
          .split(/\r?\n/)
          .map((l) => l.replace(/^[\d\-*•.\s]+/, '').trim())
          .filter((l) => l.length > 3)
          .slice(0, 6)
        generated = lines.map((line, i) => {
          const inferredType: QuestionType =
            /rating|score|评分|满意|評価|만족/i.test(line)
              ? 'rating'
              : /recommend|nps|推荐|推奨|추천/i.test(line)
                ? 'nps'
                : /email|邮箱|メール|이메일/i.test(line)
                  ? 'email'
                  : /suggest|feedback|comment|建议|反馈|意见|要望|의견/i.test(line)
                    ? 'long_text'
                    : i === 1
                      ? 'single_choice'
                      : 'short_text'
          return createDefaultQuestion(
            inferredType,
            selectedPageId,
            draft.questions.length + i,
            line,
          )
        })
      }
      if (generated.length === 0) {
        // Deterministic smart synthesis when AI backend is disabled or returns prose
        const topic = aiPrompt.trim()
        generated = [
          {
            ...createDefaultQuestion(
              'rating',
              selectedPageId,
              draft.questions.length,
              isZh ? `关于「${topic}」的整体体验评分` : `Overall rating for: ${topic}`,
            ),
            required: true,
          },
          {
            ...createDefaultQuestion(
              'single_choice',
              selectedPageId,
              draft.questions.length + 1,
              isZh ? `您最关注「${topic}」的哪个方面？` : `Primary focus area for ${topic}`,
            ),
            options: [
              { optionId: makeId('opt'), label: isZh ? '核心功能与效率' : 'Core Functionality' },
              { optionId: makeId('opt'), label: isZh ? '稳定性与性能' : 'Reliability & Speed' },
              { optionId: makeId('opt'), label: isZh ? '文档与支持' : 'Docs & Support' },
              { optionId: makeId('opt'), label: isZh ? '其他' : 'Other', isOther: true },
            ],
          },
          createDefaultQuestion(
            'long_text',
            selectedPageId,
            draft.questions.length + 2,
            isZh ? `请补充关于「${topic}」的具体建议` : `Detailed feedback regarding ${topic}`,
          ),
        ]
      }

      mutateDraft((prev) => ({
        ...prev,
        questions: [...prev.questions, ...generated],
      }))
      setSelectedQuestionId(generated[0]?.questionId ?? null)
      setAiPrompt('')
      setAiDialogOpen(false)
      toast.success(t('fbmForms.palette.aiAddedToast', { count: generated.length }))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setAiGenerating(false)
    }
  }

  // Logic Rule Builders
  const addLogicRule = () => {
    if (!draft || readOnly) return
    const firstQ = draft.questions[0]?.questionId ?? ''
    const targetQ = draft.questions[1]?.questionId ?? firstQ
    const rule: FormLogicRule = {
      ruleId: makeId('rule'),
      matchMode: 'all',
      conditions: [{ questionId: firstQ, operator: 'eq', value: '' }],
      actions: [{ type: 'show_question', targetId: targetQ }],
    }
    mutateDraft((prev) => ({
      ...prev,
      logicRules: [...prev.logicRules, rule],
    }))
  }

  const updateLogicRule = (ruleId: string, updater: (r: FormLogicRule) => FormLogicRule) => {
    if (readOnly) return
    mutateDraft((prev) => ({
      ...prev,
      logicRules: prev.logicRules.map((r) => (r.ruleId === ruleId ? updater(r) : r)),
    }))
  }

  const deleteLogicRule = (ruleId: string) => {
    if (readOnly) return
    mutateDraft((prev) => ({
      ...prev,
      logicRules: prev.logicRules.filter((r) => r.ruleId !== ruleId),
    }))
  }

  const logicLinkedQuestionIds = useMemo(() => {
    const set = new Set<string>()
    for (const r of draft?.logicRules ?? []) {
      r.conditions.forEach((c) => c.questionId && set.add(c.questionId))
      r.actions.forEach((a) => a.targetId && set.add(a.targetId))
    }
    return set
  }, [draft?.logicRules])

  const handleQuestionDragEnd = useCallback(
    (event: DragEndEvent) => {
      if (readOnly) return
      const { active, over } = event
      if (!over || active.id === over.id) return
      const oldIndex = pageQuestions.findIndex((q) => q.questionId === String(active.id))
      const newIndex = pageQuestions.findIndex((q) => q.questionId === String(over.id))
      if (oldIndex < 0 || newIndex < 0 || oldIndex === newIndex) return

      const reorderedPage = arrayMove(pageQuestions, oldIndex, newIndex)
      const reorderedIds = new Set(reorderedPage.map((q) => q.questionId))

      mutateDraft((prev) => {
        const nextList: FormQuestion[] = []
        let inserted = false
        for (const q of prev.questions) {
          if (reorderedIds.has(q.questionId)) {
            if (!inserted) {
              nextList.push(...reorderedPage)
              inserted = true
            }
          } else {
            nextList.push(q)
          }
        }
        if (!inserted) {
          nextList.push(...reorderedPage)
        }
        return {
          ...prev,
          questions: nextList.map((q, i) => ({ ...q, orderIndex: i })),
        }
      })
    },
    [mutateDraft, pageQuestions, readOnly],
  )

  const policyStatusMutation = useMutation({
    mutationFn: (nextStatus: 'collecting' | 'paused') =>
      updateFormSharePolicy(spaceId, node.nodeId, { status: nextStatus }),
    onSuccess: (updated, nextStatus) => {
      queryClient.setQueryData(['form-policy', spaceId, node.nodeId], updated)
      const shareUrl =
        updated.shareToken && typeof window !== 'undefined'
          ? `${window.location.origin}/form/${updated.shareToken}`
          : ''
      if (nextStatus === 'collecting') {
        toast.success(t('fbmForms.topbar.publishedToast'), {
          action: shareUrl
            ? {
                label: t('fbmForms.publish.copyLink'),
                onClick: () => {
                  copyTextToClipboard(shareUrl)
                  toast.success(t('fbmForms.publish.copiedToast'))
                },
              }
            : undefined,
        })
      } else {
        toast.success(t('fbmForms.topbar.pausedToast'))
      }
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const handleLifecycleAction = useCallback(
    async (nextStatus: 'collecting' | 'paused') => {
      if (readOnly || policyStatusMutation.isPending) return
      if (nextStatus === 'collecting' && dirty) {
        const savedOk = await persistForm(false)
        if (!savedOk) return
      }
      policyStatusMutation.mutate(nextStatus)
    },
    [dirty, persistForm, policyStatusMutation, readOnly],
  )

  const handleTabSwitch = useCallback(
    (nextTab: 'design' | 'publish' | 'analytics') => {
      if (activeTab === 'design' && nextTab !== 'design' && dirty && !readOnly) {
        void persistForm(false)
      }
      setActiveTab(nextTab)
    },
    [activeTab, dirty, persistForm, readOnly],
  )

  const handleOpenNewTabPreview = useCallback(async () => {
    const shareToken = policyQuery.data?.shareToken
    if (!shareToken) return
    if (dirty && !readOnly) {
      await persistForm(false)
    }
    window.open(`/form/${shareToken}?preview=1`, '_blank', 'noopener,noreferrer')
  }, [dirty, persistForm, policyQuery.data?.shareToken, readOnly])

  const livePolicyStatus = policyQuery.data?.status ?? 'draft'
  const isScheduled =
    livePolicyStatus === 'collecting' &&
    Boolean(policyQuery.data?.opensAt && policyQuery.data.opensAt > Date.now())
  const displayStatusKey = isScheduled ? 'scheduled' : livePolicyStatus
  const publicShareToken = policyQuery.data?.shareToken

  const handleCopyPublicLink = useCallback(() => {
    if (!publicShareToken || typeof window === 'undefined') return
    copyTextToClipboard(`${window.location.origin}/form/${publicShareToken}`)
    toast.success(t('fbmForms.publish.copiedToast'))
  }, [publicShareToken, t])

  const projectedStageStatus = useMemo(() => {
    if (!hasHeaderSlot || formQuery.isLoading || !draft) return null
    const statusToneClass =
      displayStatusKey === 'collecting'
        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
        : displayStatusKey === 'scheduled'
          ? 'border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300'
          : displayStatusKey === 'paused'
            ? 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
            : 'border-border bg-muted/60 text-muted-foreground'

    return (
      <div className="flex items-center gap-2">
        <Badge
          variant="outline"
          className={cn('h-5 px-2 text-[11px] font-medium', statusToneClass)}
          data-testid="forms-topbar-status"
        >
          {t(`fbmForms.status.${displayStatusKey}`)}
        </Badge>
        <span className="hidden text-xs text-muted-foreground sm:inline-flex sm:items-center sm:gap-1">
          {saving ? (
            <>
              <Loader2 className="size-3 animate-spin" />
              {t('fbmForms.save.saving')}
            </>
          ) : dirty ? (
            t('fbmForms.save.unsaved')
          ) : (
            <>
              <Check className="size-3 text-emerald-600" />
              {t('fbmForms.save.saved')}
            </>
          )}
        </span>
      </div>
    )
  }, [dirty, displayStatusKey, draft, formQuery.isLoading, hasHeaderSlot, saving, t])

  const projectedStageActions = useMemo(() => {
    if (!hasHeaderSlot || formQuery.isLoading || !draft) return null
    return (
      <div className="flex items-center gap-1.5">
        {/* Compact Tab Switcher */}
        <div
          className="inline-flex h-7 items-center rounded-lg border bg-muted/40 p-0.5"
          role="tablist"
        >
          {(
            [
              { id: 'design', label: t('fbmForms.topbar.tabDesign') },
              { id: 'publish', label: t('fbmForms.topbar.tabPublish') },
              { id: 'analytics', label: t('fbmForms.topbar.tabAnalytics') },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={activeTab === tab.id}
              onClick={() => handleTabSwitch(tab.id)}
              className={cn(
                'h-6 rounded-md px-2.5 text-xs font-medium transition-colors cursor-pointer whitespace-nowrap',
                activeTab === tab.id
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>

        {/* In-Studio Dry-Run Preview Button */}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 gap-1 px-2.5 text-xs"
          onClick={() => setPreviewOpen(true)}
          data-testid="forms-studio-preview-btn"
        >
          <Eye className="size-3.5" />
          <span className="hidden sm:inline">{t('fbmForms.topbar.previewBtn')}</span>
        </Button>

        {/* Save Button when dirty */}
        {!readOnly && dirty && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 gap-1 px-2.5 text-xs"
            disabled={saving}
            onClick={() => void handleManualSave()}
            data-testid="forms-studio-save-btn"
          >
            {saving ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : (
              <Save className="size-3.5" />
            )}
            <span>{t('fbmForms.topbar.saveBtn')}</span>
          </Button>
        )}

        {/* 1-Click Lifecycle CTA */}
        {livePolicyStatus === 'collecting' ? (
          <>
            {publicShareToken && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={handleCopyPublicLink}
              >
                <Copy className="size-3.5" />
                <span className="hidden md:inline">{t('fbmForms.publish.copyLink')}</span>
              </Button>
            )}
            {!readOnly && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={policyStatusMutation.isPending}
                className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-amber-600"
                onClick={() => void handleLifecycleAction('paused')}
              >
                <Pause className="size-3.5" />
                <span className="hidden lg:inline">{t('fbmForms.topbar.pauseBtn')}</span>
              </Button>
            )}
          </>
        ) : (
          !readOnly && (
            <Button
              type="button"
              size="sm"
              disabled={policyStatusMutation.isPending || saving}
              className="h-7 gap-1 px-2.5 text-xs"
              onClick={() => void handleLifecycleAction('collecting')}
              data-testid="forms-studio-publish-btn"
            >
              {policyStatusMutation.isPending ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : livePolicyStatus === 'paused' ? (
                <Play className="size-3.5" />
              ) : (
                <Rocket className="size-3.5" />
              )}
              <span>
                {livePolicyStatus === 'paused'
                  ? t('fbmForms.topbar.resumeBtn')
                  : t('fbmForms.topbar.publishBtn')}
              </span>
            </Button>
          )
        )}
      </div>
    )
  }, [
    activeTab,
    dirty,
    draft,
    formQuery.isLoading,
    handleCopyPublicLink,
    handleLifecycleAction,
    handleManualSave,
    handleTabSwitch,
    hasHeaderSlot,
    livePolicyStatus,
    policyStatusMutation.isPending,
    publicShareToken,
    readOnly,
    saving,
    t,
  ])

  useRegisterNodeShellHeaderSlot(projectedStageActions, projectedStageStatus)

  if (formQuery.isLoading || !draft) {
    return (
      <div className="flex h-[68vh] items-center justify-center">
        <Loader2 className="size-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const accentHex = draft.headerConfig.accentHex || '#3370ff'
  const coverGradient =
    draft.headerConfig.coverValue ||
    COVER_GRADIENT_PRESETS[0]?.gradient ||
    'linear-gradient(135deg, #3370ff 0%, #06b6d4 100%)'

  return (
    <div
      ref={containerRef}
      className={cn(
        'flex flex-col bg-background',
        hasHeaderSlot
          ? 'h-[calc(100dvh-3rem)] min-h-0 overflow-hidden'
          : 'min-h-[calc(100dvh-7rem)] rounded-2xl border shadow-xs',
      )}
      data-testid="forms-studio-view"
    >
      {/* Top Studio Header (only when NOT mounted inside NodeCollaborationShell 48px topbar) */}
      <Tabs
        value={activeTab}
        onValueChange={(v) => handleTabSwitch(v as 'design' | 'publish' | 'analytics')}
        className="flex min-h-0 flex-1 flex-col"
      >
        {!hasHeaderSlot && (
          <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 border-b bg-card/60 px-4 py-2.5 xl:grid-cols-[minmax(0,1fr)_auto_auto]">
            <div className="flex min-w-0 items-center gap-2">
              <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-violet-500/15 text-violet-600 dark:text-violet-400">
                <ListChecks className="size-4" />
              </div>
              <Input
                value={draft.title}
                disabled={readOnly}
                onChange={(e) =>
                  mutateDraft((prev) => ({ ...prev, title: e.target.value }))
                }
                className="h-8 min-w-0 flex-1 truncate border-transparent bg-transparent px-1.5 text-sm font-semibold hover:border-border focus:border-input focus:bg-background"
                placeholder={t('fbmForms.untitled')}
              />
              <Select
                value={draft.mode}
                disabled={readOnly}
                onValueChange={(v) => mutateDraft((prev) => ({ ...prev, mode: v as FormMode }))}
              >
                <SelectTrigger className="h-8 w-[112px] shrink-0 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="survey">{t('fbmForms.modeSurvey')}</SelectItem>
                  <SelectItem value="intake">{t('fbmForms.modeIntake')}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <TabsList className="order-3 col-span-2 h-9 w-fit shrink-0 justify-self-start xl:order-2 xl:col-span-1 xl:justify-self-center">
              <TabsTrigger value="design" className="shrink-0 gap-1.5 whitespace-nowrap text-xs">
                <SlidersHorizontal className="size-3.5" />
                {t('fbmForms.tabs.design')}
              </TabsTrigger>
              <TabsTrigger value="publish" className="shrink-0 gap-1.5 whitespace-nowrap text-xs">
                <Share2 className="size-3.5" />
                {t('fbmForms.tabs.publish')}
              </TabsTrigger>
              <TabsTrigger value="analytics" className="shrink-0 gap-1.5 whitespace-nowrap text-xs">
                <BarChart3 className="size-3.5" />
                {t('fbmForms.tabs.analytics')}
              </TabsTrigger>
            </TabsList>

            <div className="order-2 flex shrink-0 items-center justify-end gap-2 xl:order-3">
              <span className="hidden text-xs text-muted-foreground sm:inline-flex sm:items-center sm:gap-1">
                {saving ? (
                  <>
                    <Loader2 className="size-3 animate-spin" />
                    {t('fbmForms.save.saving')}
                  </>
                ) : dirty ? (
                  t('fbmForms.save.unsaved')
                ) : (
                  <>
                    <Check className="size-3 text-emerald-600" />
                    {t('fbmForms.save.saved')}
                  </>
                )}
              </span>

              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 text-xs"
                onClick={() => setPreviewOpen(true)}
              >
                <Eye className="size-3.5" />
                <span className="hidden md:inline">{t('fbmForms.topbar.previewBtn')}</span>
              </Button>

              {!readOnly && (
                <Button
                  type="button"
                  size="sm"
                  className="h-8 gap-1.5 text-xs"
                  disabled={saving}
                  onClick={() => void handleManualSave()}
                >
                  {saving ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : (
                    <Save className="size-3.5" />
                  )}
                  {t('fbmForms.save.saveNow')}
                </Button>
              )}
            </div>
          </div>
        )}

        {/* Inline Version Conflict Banner */}
        {formConflict && (
          <div
            className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-destructive/30 bg-destructive/5 px-4 py-2 text-xs"
            data-testid="forms-conflict-banner"
          >
            <div className="flex min-w-0 items-center gap-2 text-destructive">
              <AlertTriangle className="size-4 shrink-0" />
              <div className="min-w-0">
                <span className="font-semibold">
                  {t('occ.conflictBannerTitle', {
                    version: formConflict.remoteSchemaVersion,
                  })}
                </span>
                <span className="ml-2 text-muted-foreground">{t('occ.conflictBannerDesc')}</span>
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 text-xs"
                onClick={() => void handleReloadLatestForm()}
              >
                <RefreshCw className="size-3" />
                {t('occ.reloadLatest')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="destructive"
                className="h-7 gap-1 text-xs"
                onClick={() => void handleForceOverwriteForm()}
              >
                <Save className="size-3" />
                {t('occ.keepMine')}
              </Button>
            </div>
          </div>
        )}

        {/* ============================================================
            TAB 1: VISUAL DESIGNER
           ============================================================ */}
        <TabsContent value="design" className="mt-0 flex min-h-0 flex-1 flex-col">
          <div className="grid min-h-0 flex-1 grid-cols-1 lg:grid-cols-[256px_minmax(0,1fr)_320px]">
            {/* Left Palette & Page Manager */}
            <div className="flex min-h-0 flex-col border-b bg-muted/15 lg:border-b-0 lg:border-r">
              <ScrollArea className="min-h-0 flex-1">
                <div className="space-y-4 p-3.5">
                  {!readOnly && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="w-full justify-center gap-1.5 border-primary/30 bg-primary/5 text-xs font-medium text-primary hover:bg-primary/10"
                      onClick={() => setAiDialogOpen(true)}
                    >
                      <Sparkles className="size-3.5" />
                      {t('fbmForms.palette.aiGenerator')}
                    </Button>
                  )}

                  {/* Multi-page section manager */}
                  <div className="space-y-2">
                    <div className="flex items-center justify-between">
                      <span className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                        {t('fbmForms.palette.pagesTitle')}
                      </span>
                      {!readOnly && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="h-6 gap-1 px-1.5 text-[11px]"
                          onClick={addPage}
                        >
                          <Plus className="size-3" />
                          {t('fbmForms.palette.addPage')}
                        </Button>
                      )}
                    </div>
                    <div className="space-y-1">
                      {draft.pages.map((pg, idx) => {
                        const active = pg.pageId === selectedPageId
                        const qCount = draft.questions.filter((q) => q.pageId === pg.pageId).length
                        return (
                          <div
                            key={pg.pageId}
                            className={cn(
                              'group flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs transition-colors',
                              active
                                ? 'border-primary/40 bg-primary/8 font-medium text-foreground'
                                : 'border-transparent hover:bg-muted/60 text-muted-foreground',
                            )}
                          >
                            <button
                              type="button"
                              onClick={() => setSelectedPageId(pg.pageId)}
                              className="min-w-0 flex-1 truncate text-left cursor-pointer"
                            >
                              {pg.title || t('fbmForms.palette.pageDefault', { index: idx + 1 })}
                            </button>
                            <Badge variant="secondary" className="tabular-nums h-4 px-1 text-[10px]">
                              {qCount}
                            </Badge>
                            {!readOnly && draft.pages.length > 1 && (
                              <button
                                type="button"
                                onClick={() => deletePage(pg.pageId)}
                                className="opacity-0 transition-opacity group-hover:opacity-100 text-muted-foreground hover:text-destructive cursor-pointer"
                                aria-label={t('fbmForms.palette.deletePage')}
                              >
                                <Trash2 className="size-3" />
                              </button>
                            )}
                          </div>
                        )
                      })}
                    </div>
                  </div>

                  <Separator />

                  {/* All 18 Question Types + Divider */}
                  <div className="space-y-3">
                    <span className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                      {t('fbmForms.palette.title')}
                    </span>
                    {(['input', 'choice', 'scale', 'advanced'] as const).map((group) => (
                      <div key={group} className="space-y-1.5">
                        <div className="text-[11px] font-medium text-muted-foreground/80">
                          {t(`fbmForms.palette.groups.${group}`)}
                        </div>
                        <div className="grid grid-cols-2 gap-1.5">
                          {ALL_QUESTION_TYPES.filter((item) => item.group === group).map((item) => (
                            <button
                              key={item.type}
                              type="button"
                              disabled={readOnly}
                              onClick={() => addQuestion(item.type)}
                              className={cn(
                                'flex items-center gap-1.5 rounded-lg border bg-card px-2 py-2 text-left text-[11px] font-medium text-foreground shadow-2xs transition-all cursor-pointer',
                                !readOnly && 'hover:border-primary/50 hover:bg-primary/5 active:scale-[0.98]',
                                readOnly && 'cursor-not-allowed opacity-60',
                              )}
                            >
                              <span className="shrink-0 text-primary">
                                {QUESTION_TYPE_ICONS[item.type]}
                              </span>
                              <span className="truncate">
                                {t(`fbmForms.palette.types.${item.type}`)}
                              </span>
                            </button>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              </ScrollArea>
            </div>

            {/* Center Live Simulation Stage */}
            <div className="flex min-h-0 flex-col bg-muted/25">
              {/* Stage Sub-toolbar */}
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b bg-background/80 px-4 py-2">
                <div className="flex items-center gap-2">
                  <div className="flex items-center gap-1 rounded-lg border bg-muted/40 p-0.5">
                    <button
                      type="button"
                      onClick={() => setViewport('desktop')}
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                        viewport === 'desktop'
                          ? 'bg-background text-foreground shadow-2xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Monitor className="size-3.5" />
                      {t('fbmForms.stage.desktop')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setViewport('mobile')}
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                        viewport === 'mobile'
                          ? 'bg-background text-foreground shadow-2xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Smartphone className="size-3.5" />
                      {t('fbmForms.stage.mobile')}
                    </button>
                  </div>
                  {hasHeaderSlot && (
                    <Select
                      value={draft.mode}
                      disabled={readOnly}
                      onValueChange={(v) =>
                        mutateDraft((prev) => ({ ...prev, mode: v as FormMode }))
                      }
                    >
                      <SelectTrigger className="h-7 w-[112px] text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="survey">{t('fbmForms.modeSurvey')}</SelectItem>
                        <SelectItem value="intake">{t('fbmForms.modeIntake')}</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                </div>

                {!readOnly && (
                  <Popover>
                    <PopoverTrigger asChild>
                      <Button type="button" variant="outline" size="sm" className="h-7 gap-1.5 text-xs">
                        <Palette className="size-3.5" />
                        {t('fbmForms.stage.coverSettings')}
                      </Button>
                    </PopoverTrigger>
                    <PopoverContent align="end" className="w-72 space-y-3">
                      <div className="space-y-1.5">
                        <Label className="text-xs">{t('fbmForms.stage.coverGradient')}</Label>
                        <div className="grid grid-cols-5 gap-2">
                          {COVER_GRADIENT_PRESETS.map((preset) => (
                            <button
                              key={preset.id}
                              type="button"
                              title={preset.label}
                              onClick={() =>
                                mutateDraft((prev) => ({
                                  ...prev,
                                  headerConfig: {
                                    ...prev.headerConfig,
                                    coverSource: 'gradient',
                                    coverValue: preset.gradient,
                                    accentHex: preset.accent,
                                  },
                                }))
                              }
                              className={cn(
                                'h-8 w-full rounded-lg border-2 transition-transform hover:scale-105 cursor-pointer',
                                draft.headerConfig.coverValue === preset.gradient
                                  ? 'border-foreground'
                                  : 'border-transparent',
                              )}
                              style={{ background: preset.gradient }}
                            />
                          ))}
                        </div>
                      </div>
                      <div className="space-y-1.5">
                        <Label className="text-xs">{t('fbmForms.stage.coverAccent')}</Label>
                        <div className="flex items-center gap-2">
                          <input
                            type="color"
                            value={accentHex}
                            onChange={(e) =>
                              mutateDraft((prev) => ({
                                ...prev,
                                headerConfig: { ...prev.headerConfig, accentHex: e.target.value },
                              }))
                            }
                            className="h-8 w-10 cursor-pointer rounded border bg-transparent"
                          />
                          <Input
                            value={accentHex}
                            onChange={(e) =>
                              mutateDraft((prev) => ({
                                ...prev,
                                headerConfig: { ...prev.headerConfig, accentHex: e.target.value },
                              }))
                            }
                            className="h-8 font-mono text-xs"
                          />
                        </div>
                      </div>
                    </PopoverContent>
                  </Popover>
                )}
              </div>

              {/* Simulated Canvas Scroll */}
              <ScrollArea className="min-h-0 flex-1">
                <div className="flex justify-center p-4 sm:p-6">
                  <div
                    className={cn(
                      'w-full space-y-4 transition-all duration-200',
                      viewport === 'mobile'
                        ? 'max-w-[375px] rounded-[28px] border-4 border-foreground/15 bg-background p-3.5 shadow-xl'
                        : 'max-w-2xl',
                    )}
                  >
                    {/* Form Cover Header Card */}
                    <div className="overflow-hidden rounded-2xl border bg-card shadow-xs">
                      <div
                        className="h-24 w-full"
                        style={{ background: coverGradient }}
                      />
                      <div className="space-y-2 p-5">
                        <Input
                          value={draft.title}
                          disabled={readOnly}
                          onChange={(e) =>
                            mutateDraft((prev) => ({ ...prev, title: e.target.value }))
                          }
                          className="h-auto border-transparent bg-transparent px-0 text-xl font-bold shadow-none focus-visible:ring-0"
                          placeholder={t('fbmForms.untitled')}
                        />
                        <Textarea
                          value={draft.headerConfig.intro ?? ''}
                          disabled={readOnly}
                          onChange={(e) =>
                            mutateDraft((prev) => ({
                              ...prev,
                              headerConfig: { ...prev.headerConfig, intro: e.target.value },
                            }))
                          }
                          placeholder={t('fbmForms.stage.coverIntroPlaceholder')}
                          rows={2}
                          className="min-h-[48px] resize-none border-transparent bg-transparent px-0 text-sm text-muted-foreground shadow-none focus-visible:ring-0"
                        />
                      </div>
                    </div>

                    {/* Active Page Header when multi-page */}
                    {draft.pages.length > 1 && (
                      <div className="flex items-center gap-2 rounded-xl border bg-card/80 px-4 py-2.5">
                        <Badge variant="secondary">
                          {draft.pages.findIndex((p) => p.pageId === selectedPageId) + 1} /{' '}
                          {draft.pages.length}
                        </Badge>
                        <Input
                          value={
                            draft.pages.find((p) => p.pageId === selectedPageId)?.title ?? ''
                          }
                          disabled={readOnly}
                          onChange={(e) =>
                            mutateDraft((prev) => ({
                              ...prev,
                              pages: prev.pages.map((p) =>
                                p.pageId === selectedPageId ? { ...p, title: e.target.value } : p,
                              ),
                            }))
                          }
                          className="h-7 border-transparent bg-transparent px-1 text-sm font-medium focus:border-input"
                        />
                      </div>
                    )}

                    {/* Question Cards (Sortable via @dnd-kit) */}
                    {pageQuestions.length === 0 ? (
                      <div className="rounded-2xl border border-dashed bg-card/60 px-6 py-14 text-center text-sm text-muted-foreground">
                        {t('fbmForms.stage.emptyPage')}
                      </div>
                    ) : (
                      <DndContext
                        sensors={sensors}
                        collisionDetection={closestCenter}
                        onDragEnd={handleQuestionDragEnd}
                      >
                        <SortableContext
                          items={pageQuestions.map((q) => q.questionId)}
                          strategy={verticalListSortingStrategy}
                        >
                          <div className="space-y-4">
                            {pageQuestions.map((q, idx) => (
                              <SortableQuestionCard
                                key={q.questionId}
                                question={q}
                                index={idx}
                                total={pageQuestions.length}
                                selected={q.questionId === selectedQuestionId}
                                hasLogic={logicLinkedQuestionIds.has(q.questionId)}
                                readOnly={readOnly}
                                viewport={viewport}
                                accentHex={accentHex}
                                value={simAnswers[q.questionId]}
                                onSelect={() => setSelectedQuestionId(q.questionId)}
                                onMove={(dir) => moveQuestionInPage(q.questionId, dir)}
                                onDuplicate={() => duplicateQuestion(q)}
                                onDelete={() => deleteQuestion(q.questionId)}
                                onSimChange={(val) =>
                                  setSimAnswers((prev) => ({ ...prev, [q.questionId]: val }))
                                }
                              />
                            ))}
                          </div>
                        </SortableContext>
                      </DndContext>
                    )}
                  </div>
                </div>
              </ScrollArea>
            </div>

            {/* Right Inspector: Question Properties & Conditional Logic */}
            <div className="flex min-h-0 flex-col border-t bg-card lg:border-l lg:border-t-0">
              <div className="shrink-0 border-b px-3 py-2">
                <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-0.5">
                  <button
                    type="button"
                    onClick={() => setInspectorTab('properties')}
                    className={cn(
                      'rounded-md py-1.5 text-xs font-medium transition-colors cursor-pointer',
                      inspectorTab === 'properties'
                        ? 'bg-background text-foreground shadow-2xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {t('fbmForms.inspector.questionTab')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setInspectorTab('logic')}
                    className={cn(
                      'rounded-md py-1.5 text-xs font-medium transition-colors cursor-pointer',
                      inspectorTab === 'logic'
                        ? 'bg-background text-foreground shadow-2xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {t('fbmForms.inspector.logicTab', { count: draft.logicRules.length })}
                  </button>
                </div>
              </div>

              <ScrollArea className="min-h-0 flex-1">
                {inspectorTab === 'properties' ? (
                  !selectedQuestion ? (
                    <div className="p-6 text-center text-xs text-muted-foreground">
                      {t('fbmForms.inspector.noSelection')}
                    </div>
                  ) : (
                    <div className="space-y-4 p-4">
                      <div className="flex items-center gap-2">
                        <Badge variant="secondary" className="gap-1">
                          {QUESTION_TYPE_ICONS[selectedQuestion.type]}
                          {t(`fbmForms.palette.types.${selectedQuestion.type}`)}
                        </Badge>
                      </div>

                      <div className="space-y-1.5">
                        <Label className="text-xs">{t('fbmForms.inspector.titleLabel')}</Label>
                        <Input
                          value={selectedQuestion.title}
                          disabled={readOnly}
                          onChange={(e) =>
                            updateQuestion(selectedQuestion.questionId, { title: e.target.value })
                          }
                        />
                      </div>

                      <div className="space-y-1.5">
                        <Label className="text-xs">{t('fbmForms.inspector.descLabel')}</Label>
                        <Textarea
                          value={selectedQuestion.description ?? ''}
                          disabled={readOnly}
                          rows={2}
                          onChange={(e) =>
                            updateQuestion(selectedQuestion.questionId, {
                              description: e.target.value,
                            })
                          }
                        />
                      </div>

                      {selectedQuestion.type !== 'section_divider' && (
                        <>
                          <div className="space-y-1.5">
                            <Label className="text-xs">
                              {t('fbmForms.inspector.placeholderLabel')}
                            </Label>
                            <Input
                              value={selectedQuestion.placeholder ?? ''}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateQuestion(selectedQuestion.questionId, {
                                  placeholder: e.target.value,
                                })
                              }
                            />
                          </div>

                          <div className="flex items-center justify-between rounded-lg border px-3 py-2.5">
                            <Label className="cursor-pointer text-xs">
                              {t('fbmForms.inspector.requiredLabel')}
                            </Label>
                            <Switch
                              checked={selectedQuestion.required}
                              disabled={readOnly}
                              onCheckedChange={(checked) =>
                                updateQuestion(selectedQuestion.questionId, { required: checked })
                              }
                            />
                          </div>
                        </>
                      )}

                      {draft.pages.length > 1 && (
                        <div className="space-y-1.5">
                          <Label className="text-xs">{t('fbmForms.inspector.pageLabel')}</Label>
                          <Select
                            value={selectedQuestion.pageId}
                            disabled={readOnly}
                            onValueChange={(pg) =>
                              updateQuestion(selectedQuestion.questionId, { pageId: pg })
                            }
                          >
                            <SelectTrigger className="h-8 text-xs">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              {draft.pages.map((p) => (
                                <SelectItem key={p.pageId} value={p.pageId}>
                                  {p.title}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </div>
                      )}

                      {/* Options Editor for choice / dropdown / person_dept */}
                      {(selectedQuestion.type === 'single_choice' ||
                        selectedQuestion.type === 'multi_choice' ||
                        selectedQuestion.type === 'dropdown' ||
                        selectedQuestion.type === 'person_dept') && (
                        <div className="space-y-2 border-t pt-3">
                          <div className="flex items-center justify-between">
                            <Label className="text-xs">{t('fbmForms.inspector.optionsLabel')}</Label>
                            {!readOnly && (
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                className="h-6 gap-1 px-2 text-xs"
                                onClick={() => {
                                  const nextOpts = [
                                    ...(selectedQuestion.options ?? []),
                                    {
                                      optionId: makeId('opt'),
                                      label: `Option ${(selectedQuestion.options?.length ?? 0) + 1}`,
                                    },
                                  ]
                                  updateQuestion(selectedQuestion.questionId, { options: nextOpts })
                                }}
                              >
                                <Plus className="size-3" />
                                {t('fbmForms.inspector.addOption')}
                              </Button>
                            )}
                          </div>

                          <div className="space-y-1.5">
                            {(selectedQuestion.options ?? []).map((opt, idx) => (
                              <div key={opt.optionId} className="flex items-center gap-1.5">
                                <Input
                                  value={opt.label}
                                  disabled={readOnly}
                                  className="h-8 text-xs"
                                  onChange={(e) => {
                                    const nextOpts = (selectedQuestion.options ?? []).map((o) =>
                                      o.optionId === opt.optionId
                                        ? { ...o, label: e.target.value }
                                        : o,
                                    )
                                    updateQuestion(selectedQuestion.questionId, {
                                      options: nextOpts,
                                    })
                                  }}
                                />
                                {!readOnly && (
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon"
                                    className="size-7 shrink-0 text-muted-foreground hover:text-destructive"
                                    aria-label={t('common.delete')}
                                    disabled={(selectedQuestion.options?.length ?? 0) <= 1 && !opt.isOther}
                                    onClick={() => {
                                      const nextOpts = (selectedQuestion.options ?? []).filter(
                                        (_, i) => i !== idx,
                                      )
                                      updateQuestion(selectedQuestion.questionId, {
                                        options: nextOpts,
                                      })
                                    }}
                                  >
                                    <Trash2 className="size-3" />
                                  </Button>
                                )}
                              </div>
                            ))}
                          </div>

                          {(selectedQuestion.type === 'single_choice' ||
                            selectedQuestion.type === 'multi_choice') && (
                            <div className="flex items-center justify-between pt-1">
                              <Label className="text-xs font-normal">
                                {t('fbmForms.inspector.allowOther')}
                              </Label>
                              <Switch
                                checked={(selectedQuestion.options ?? []).some((o) => o.isOther)}
                                disabled={readOnly}
                                onCheckedChange={(checked) => {
                                  const withoutOther = (selectedQuestion.options ?? []).filter(
                                    (o) => !o.isOther,
                                  )
                                  const nextOpts = checked
                                    ? [
                                        ...withoutOther,
                                        {
                                          optionId: makeId('other'),
                                          label: t('fbmForms.stage.otherOption'),
                                          isOther: true,
                                        },
                                      ]
                                    : withoutOther
                                  updateQuestion(selectedQuestion.questionId, {
                                    options: nextOpts,
                                  })
                                }}
                              />
                            </div>
                          )}
                        </div>
                      )}

                      {/* Cascade Paths Editor */}
                      {selectedQuestion.type === 'cascade' && (
                        <div className="space-y-1.5 border-t pt-3">
                          <Label className="text-xs">{t('fbmForms.inspector.optionsLabel')}</Label>
                          <Textarea
                            rows={5}
                            disabled={readOnly}
                            value={(selectedQuestion.options ?? []).map((o) => o.label).join('\n')}
                            onChange={(e) => {
                              const nextOpts = e.target.value
                                .split('\n')
                                .map((line, i) => ({
                                  optionId: `cas_${i + 1}`,
                                  label: line,
                                }))
                              updateQuestion(selectedQuestion.questionId, { options: nextOpts })
                            }}
                            className="font-mono text-xs"
                          />
                          <p className="text-[11px] text-muted-foreground">
                            {t('fbmForms.inspector.cascadeHint')}
                          </p>
                        </div>
                      )}

                      {/* Matrix Rows & Columns Editor */}
                      {(selectedQuestion.type === 'matrix_single' ||
                        selectedQuestion.type === 'matrix_scale') && (
                        <div className="space-y-3 border-t pt-3">
                          <div className="space-y-1.5">
                            <Label className="text-xs">
                              {t('fbmForms.inspector.matrixRowsLabel')}
                            </Label>
                            <Textarea
                              rows={3}
                              disabled={readOnly}
                              value={extractMatrixAxes(selectedQuestion)
                                .rows.map((r) => r.label)
                                .join('\n')}
                              onChange={(e) => {
                                const cols = extractMatrixAxes(selectedQuestion).cols.map(
                                  (c) => c.label,
                                )
                                updateQuestion(selectedQuestion.questionId, {
                                  options: buildMatrixOptions(e.target.value.split('\n'), cols),
                                })
                              }}
                              className="text-xs"
                            />
                          </div>
                          <div className="space-y-1.5">
                            <Label className="text-xs">
                              {t('fbmForms.inspector.matrixColsLabel')}
                            </Label>
                            <Textarea
                              rows={3}
                              disabled={readOnly}
                              value={extractMatrixAxes(selectedQuestion)
                                .cols.map((c) => c.label)
                                .join('\n')}
                              onChange={(e) => {
                                const rows = extractMatrixAxes(selectedQuestion).rows.map(
                                  (r) => r.label,
                                )
                                updateQuestion(selectedQuestion.questionId, {
                                  options: buildMatrixOptions(rows, e.target.value.split('\n')),
                                })
                              }}
                              className="text-xs"
                            />
                          </div>
                        </div>
                      )}

                      {/* Rating Max Stars */}
                      {selectedQuestion.type === 'rating' && (
                        <div className="space-y-1.5 border-t pt-3">
                          <Label className="text-xs">
                            {t('fbmForms.inspector.ratingMaxLabel')}
                          </Label>
                          <Input
                            type="number"
                            min={3}
                            max={10}
                            disabled={readOnly}
                            value={selectedQuestion.validation?.maxValue ?? 5}
                            onChange={(e) =>
                              updateQuestion(selectedQuestion.questionId, {
                                validation: {
                                  ...selectedQuestion.validation,
                                  minValue: 1,
                                  maxValue: Math.min(10, Math.max(3, Number(e.target.value) || 5)),
                                },
                              })
                            }
                            className="tabular-nums h-8 text-xs"
                          />
                        </div>
                      )}

                      {/* Validation Section */}
                      {selectedQuestion.type !== 'section_divider' && (
                        <div className="space-y-2.5 border-t pt-3">
                          <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                            {t('fbmForms.inspector.validationHeading')}
                          </div>

                          {(selectedQuestion.type === 'short_text' ||
                            selectedQuestion.type === 'long_text') && (
                            <div className="grid grid-cols-2 gap-2">
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.minLength')}
                                </Label>
                                <Input
                                  type="number"
                                  min={0}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.minLength ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        minLength:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.maxLength')}
                                </Label>
                                <Input
                                  type="number"
                                  min={0}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.maxLength ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        maxLength:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                            </div>
                          )}

                          {selectedQuestion.type === 'number' && (
                            <div className="grid grid-cols-2 gap-2">
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.minValue')}
                                </Label>
                                <Input
                                  type="number"
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.minValue ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        minValue:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.maxValue')}
                                </Label>
                                <Input
                                  type="number"
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.maxValue ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        maxValue:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                            </div>
                          )}

                          {selectedQuestion.type === 'multi_choice' && (
                            <div className="grid grid-cols-2 gap-2">
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.minSelect')}
                                </Label>
                                <Input
                                  type="number"
                                  min={0}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.minSelect ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        minSelect:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.maxSelect')}
                                </Label>
                                <Input
                                  type="number"
                                  min={1}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.maxSelect ?? ''}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        maxSelect:
                                          e.target.value === ''
                                            ? undefined
                                            : Number(e.target.value),
                                      },
                                    })
                                  }
                                />
                              </div>
                            </div>
                          )}

                          {selectedQuestion.type === 'attachment' && (
                            <div className="grid grid-cols-2 gap-2">
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.maxFiles')}
                                </Label>
                                <Input
                                  type="number"
                                  min={1}
                                  max={20}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={selectedQuestion.validation?.maxFilesCount ?? 3}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        maxFilesCount: Math.max(1, Number(e.target.value) || 1),
                                      },
                                    })
                                  }
                                />
                              </div>
                              <div className="space-y-1">
                                <Label className="text-[11px]">
                                  {t('fbmForms.inspector.maxFileMb')}
                                </Label>
                                <Input
                                  type="number"
                                  min={1}
                                  max={100}
                                  disabled={readOnly}
                                  className="tabular-nums h-8 text-xs"
                                  value={Math.round(
                                    (selectedQuestion.validation?.maxFileBytes ??
                                      10 * 1024 * 1024) /
                                      (1024 * 1024),
                                  )}
                                  onChange={(e) =>
                                    updateQuestion(selectedQuestion.questionId, {
                                      validation: {
                                        ...selectedQuestion.validation,
                                        maxFileBytes:
                                          Math.max(1, Number(e.target.value) || 1) * 1024 * 1024,
                                      },
                                    })
                                  }
                                />
                              </div>
                            </div>
                          )}

                          {(selectedQuestion.type === 'short_text' ||
                            selectedQuestion.type === 'long_text' ||
                            selectedQuestion.type === 'phone' ||
                            selectedQuestion.type === 'email' ||
                            selectedQuestion.type === 'url') && (
                            <div className="space-y-1">
                              <Label className="text-[11px]">
                                {t('fbmForms.inspector.regexPattern')}
                              </Label>
                              <Input
                                value={selectedQuestion.validation?.pattern ?? ''}
                                disabled={readOnly}
                                placeholder="^[A-Z0-9-]+$"
                                className="h-8 font-mono text-xs"
                                onChange={(e) =>
                                  updateQuestion(selectedQuestion.questionId, {
                                    validation: {
                                      ...selectedQuestion.validation,
                                      pattern: e.target.value || undefined,
                                    },
                                  })
                                }
                              />
                            </div>
                          )}

                          {/* URL Prefill Key */}
                          <div className="space-y-1 pt-1">
                            <Label className="text-[11px]">
                              {t('fbmForms.inspector.prefillLabel')}
                            </Label>
                            <Input
                              value={selectedQuestion.defaultPrefillKey ?? ''}
                              disabled={readOnly}
                              placeholder="email"
                              className="h-8 font-mono text-xs"
                              onChange={(e) =>
                                updateQuestion(selectedQuestion.questionId, {
                                  defaultPrefillKey: e.target.value.replace(/[^a-zA-Z0-9_-]/g, ''),
                                })
                              }
                            />
                            {selectedQuestion.defaultPrefillKey && (
                              <p className="text-[11px] text-muted-foreground">
                                {t('fbmForms.inspector.prefillHint', {
                                  key: selectedQuestion.defaultPrefillKey,
                                })}
                              </p>
                            )}
                          </div>
                        </div>
                      )}
                    </div>
                  )
                ) : (
                  /* Visual AND/OR Conditional Logic Jump Builder */
                  <div className="space-y-3 p-4">
                    {!readOnly && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="w-full gap-1.5 text-xs"
                        disabled={draft.questions.length === 0}
                        onClick={addLogicRule}
                      >
                        <Plus className="size-3.5" />
                        {t('fbmForms.inspector.addRule')}
                      </Button>
                    )}

                    {draft.logicRules.length === 0 ? (
                      <p className="py-6 text-center text-xs leading-relaxed text-muted-foreground">
                        {t('fbmForms.inspector.logicEmpty')}
                      </p>
                    ) : (
                      draft.logicRules.map((rule, rIdx) => (
                        <div
                          key={rule.ruleId}
                          className="space-y-3 rounded-xl border bg-muted/20 p-3"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span className="flex items-center gap-1.5 text-xs font-semibold">
                              <GitBranch className="size-3.5 text-primary" />
                              {t('fbmForms.inspector.ruleTitle', { index: rIdx + 1 })}
                            </span>
                            {!readOnly && (
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon"
                                className="size-6 text-muted-foreground hover:text-destructive"
                                aria-label={t('common.delete')}
                                onClick={() => deleteLogicRule(rule.ruleId)}
                              >
                                <Trash2 className="size-3" />
                              </Button>
                            )}
                          </div>

                          {/* AND / OR Match Mode */}
                          <div className="flex items-center gap-2">
                            <span className="text-[11px] text-muted-foreground">
                              {t('fbmForms.inspector.matchModeLabel')}
                            </span>
                            <Select
                              value={rule.matchMode}
                              disabled={readOnly}
                              onValueChange={(v) =>
                                updateLogicRule(rule.ruleId, (r) => ({
                                  ...r,
                                  matchMode: v as 'all' | 'any',
                                }))
                              }
                            >
                              <SelectTrigger className="h-7 flex-1 text-xs">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="all">
                                  {t('fbmForms.inspector.matchAll')}
                                </SelectItem>
                                <SelectItem value="any">
                                  {t('fbmForms.inspector.matchAny')}
                                </SelectItem>
                              </SelectContent>
                            </Select>
                          </div>

                          {/* Conditions */}
                          <div className="space-y-2">
                            <div className="flex items-center justify-between">
                              <span className="text-[11px] font-medium text-muted-foreground">
                                {t('fbmForms.inspector.conditionsLabel')}
                              </span>
                              {!readOnly && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    updateLogicRule(rule.ruleId, (r) => ({
                                      ...r,
                                      conditions: [
                                        ...r.conditions,
                                        {
                                          questionId: draft.questions[0]?.questionId ?? '',
                                          operator: 'eq',
                                          value: '',
                                        },
                                      ],
                                    }))
                                  }
                                  className="text-[11px] font-medium text-primary hover:underline cursor-pointer"
                                >
                                  + {t('fbmForms.inspector.addCondition')}
                                </button>
                              )}
                            </div>

                            {rule.conditions.map((cond, cIdx) => (
                              <div key={cIdx} className="space-y-1.5 rounded-lg border bg-card p-2">
                                <div className="flex items-center gap-1">
                                  <Select
                                    value={cond.questionId}
                                    disabled={readOnly}
                                    onValueChange={(qid) =>
                                      updateLogicRule(rule.ruleId, (r) => ({
                                        ...r,
                                        conditions: r.conditions.map((c, idx) =>
                                          idx === cIdx ? { ...c, questionId: qid } : c,
                                        ),
                                      }))
                                    }
                                  >
                                    <SelectTrigger className="h-7 flex-1 text-xs">
                                      <SelectValue
                                        placeholder={t('fbmForms.inspector.selectQuestion')}
                                      />
                                    </SelectTrigger>
                                    <SelectContent>
                                      {draft.questions
                                        .filter((q) => q.type !== 'section_divider')
                                        .map((q) => (
                                          <SelectItem key={q.questionId} value={q.questionId}>
                                            {q.title}
                                          </SelectItem>
                                        ))}
                                    </SelectContent>
                                  </Select>
                                  {!readOnly && rule.conditions.length > 1 && (
                                    <Button
                                      type="button"
                                      variant="ghost"
                                      size="icon"
                                      className="size-6 shrink-0"
                                      aria-label={t('common.delete')}
                                      onClick={() =>
                                        updateLogicRule(rule.ruleId, (r) => ({
                                          ...r,
                                          conditions: r.conditions.filter((_, idx) => idx !== cIdx),
                                        }))
                                      }
                                    >
                                      <Trash2 className="size-3" />
                                    </Button>
                                  )}
                                </div>
                                <div className="grid grid-cols-2 gap-1.5">
                                  <Select
                                    value={cond.operator}
                                    disabled={readOnly}
                                    onValueChange={(op) =>
                                      updateLogicRule(rule.ruleId, (r) => ({
                                        ...r,
                                        conditions: r.conditions.map((c, idx) =>
                                          idx === cIdx
                                            ? { ...c, operator: op as LogicOperator }
                                            : c,
                                        ),
                                      }))
                                    }
                                  >
                                    <SelectTrigger className="h-7 text-xs">
                                      <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                      {(['eq', 'neq', 'contains', 'empty', 'not_empty', 'gt', 'lt'] as const).map(
                                        (op) => (
                                          <SelectItem key={op} value={op}>
                                            {t(`fbmForms.inspector.operators.${op}`)}
                                          </SelectItem>
                                        ),
                                      )}
                                    </SelectContent>
                                  </Select>
                                  {cond.operator !== 'empty' && cond.operator !== 'not_empty' && (
                                    <Input
                                      value={String(cond.value ?? '')}
                                      disabled={readOnly}
                                      placeholder={t('fbmForms.inspector.conditionValuePlaceholder')}
                                      className="h-7 text-xs"
                                      onChange={(e) =>
                                        updateLogicRule(rule.ruleId, (r) => ({
                                          ...r,
                                          conditions: r.conditions.map((c, idx) =>
                                            idx === cIdx ? { ...c, value: e.target.value } : c,
                                          ),
                                        }))
                                      }
                                    />
                                  )}
                                </div>
                              </div>
                            ))}
                          </div>

                          {/* Actions */}
                          <div className="space-y-2">
                            <div className="flex items-center justify-between">
                              <span className="text-[11px] font-medium text-muted-foreground">
                                {t('fbmForms.inspector.actionsLabel')}
                              </span>
                              {!readOnly && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    updateLogicRule(rule.ruleId, (r) => ({
                                      ...r,
                                      actions: [
                                        ...r.actions,
                                        {
                                          type: 'show_question',
                                          targetId: draft.questions[0]?.questionId ?? '',
                                        },
                                      ],
                                    }))
                                  }
                                  className="text-[11px] font-medium text-primary hover:underline cursor-pointer"
                                >
                                  + {t('fbmForms.inspector.addAction')}
                                </button>
                              )}
                            </div>

                            {rule.actions.map((act, aIdx) => {
                              const targetsPage =
                                act.type === 'show_page' || act.type === 'jump_page'
                              return (
                                <div key={aIdx} className="space-y-1.5 rounded-lg border bg-card p-2">
                                  <div className="flex items-center gap-1">
                                    <Select
                                      value={act.type}
                                      disabled={readOnly}
                                      onValueChange={(at) =>
                                        updateLogicRule(rule.ruleId, (r) => ({
                                          ...r,
                                          actions: r.actions.map((a, idx) =>
                                            idx === aIdx
                                              ? {
                                                  type: at as LogicActionType,
                                                  targetId:
                                                    at === 'jump_end'
                                                      ? ''
                                                      : at === 'show_page' || at === 'jump_page'
                                                        ? draft.pages[0]?.pageId ?? ''
                                                        : draft.questions[0]?.questionId ?? '',
                                                }
                                              : a,
                                          ),
                                        }))
                                      }
                                    >
                                      <SelectTrigger className="h-7 flex-1 text-xs">
                                        <SelectValue />
                                      </SelectTrigger>
                                      <SelectContent>
                                        {(
                                          [
                                            'show_question',
                                            'hide_question',
                                            'show_page',
                                            'jump_page',
                                            'jump_end',
                                          ] as const
                                        ).map((at) => (
                                          <SelectItem key={at} value={at}>
                                            {t(`fbmForms.inspector.actionTypes.${at}`)}
                                          </SelectItem>
                                        ))}
                                      </SelectContent>
                                    </Select>
                                    {!readOnly && rule.actions.length > 1 && (
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="icon"
                                        className="size-6 shrink-0"
                                        aria-label={t('common.delete')}
                                        onClick={() =>
                                          updateLogicRule(rule.ruleId, (r) => ({
                                            ...r,
                                            actions: r.actions.filter((_, idx) => idx !== aIdx),
                                          }))
                                        }
                                      >
                                        <Trash2 className="size-3" />
                                      </Button>
                                    )}
                                  </div>

                                  {act.type !== 'jump_end' && (
                                    <Select
                                      value={act.targetId}
                                      disabled={readOnly}
                                      onValueChange={(tid) =>
                                        updateLogicRule(rule.ruleId, (r) => ({
                                          ...r,
                                          actions: r.actions.map((a, idx) =>
                                            idx === aIdx ? { ...a, targetId: tid } : a,
                                          ),
                                        }))
                                      }
                                    >
                                      <SelectTrigger className="h-7 text-xs">
                                        <SelectValue
                                          placeholder={t('fbmForms.inspector.selectTarget')}
                                        />
                                      </SelectTrigger>
                                      <SelectContent>
                                        {targetsPage
                                          ? draft.pages.map((pg) => (
                                              <SelectItem key={pg.pageId} value={pg.pageId}>
                                                {pg.title}
                                              </SelectItem>
                                            ))
                                          : draft.questions.map((q) => (
                                              <SelectItem key={q.questionId} value={q.questionId}>
                                                {q.title}
                                              </SelectItem>
                                            ))}
                                      </SelectContent>
                                    </Select>
                                  )}
                                </div>
                              )
                            })}
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                )}
              </ScrollArea>
            </div>
          </div>
        </TabsContent>

        {/* ============================================================
            TAB 2: PUBLISH & SHARE
           ============================================================ */}
        <TabsContent value="publish" className="mt-0 min-h-0 flex-1 overflow-y-auto">
          <FormsPublishTab
            spaceId={spaceId}
            nodeId={node.nodeId}
            formTitle={draft.title}
            readOnly={readOnly}
          />
        </TabsContent>

        {/* ============================================================
            TAB 3: ANALYTICS & SUBMISSIONS
           ============================================================ */}
        <TabsContent value="analytics" className="mt-0 min-h-0 flex-1 overflow-y-auto">
          <FormsAnalyticsTab
            spaceId={spaceId}
            nodeId={node.nodeId}
            definition={draft}
            readOnly={readOnly}
          />
        </TabsContent>
      </Tabs>

      {/* In-Studio Dry-Run Preview Overlay */}
      <Dialog open={previewOpen} onOpenChange={setPreviewOpen}>
        <DialogContent
          hideClose
          className="flex h-[90dvh] w-[min(96vw,960px)] max-w-none flex-col gap-0 overflow-hidden p-0"
        >
          <DialogHeader className="sr-only">
            <DialogTitle>{t('fbmForms.topbar.previewBtn')}</DialogTitle>
            <DialogDescription>{t('fbmForms.preview.dryRunHint')}</DialogDescription>
          </DialogHeader>
          <FormRespondentStage
            mode="studio_dry_run"
            form={{
              ...draft,
              status: livePolicyStatus,
              thankYouConfig: policyQuery.data?.thankYouConfig,
            }}
            initialViewport={viewport}
            onOpenNewTabPreview={publicShareToken ? handleOpenNewTabPreview : undefined}
            onClose={() => setPreviewOpen(false)}
          />
        </DialogContent>
      </Dialog>

      {/* AI / Smart Question Generator Dialog */}
      <Dialog open={aiDialogOpen} onOpenChange={setAiDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Wand2 className="size-4 text-primary" />
              {t('fbmForms.palette.aiDialogTitle')}
            </DialogTitle>
            <DialogDescription>{t('fbmForms.palette.aiDialogDesc')}</DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            <div className="space-y-1.5">
              <Label>{t('fbmForms.palette.aiPromptLabel')}</Label>
              <Textarea
                value={aiPrompt}
                onChange={(e) => setAiPrompt(e.target.value)}
                placeholder={t('fbmForms.palette.aiPromptPlaceholder')}
                rows={3}
              />
            </div>

            <div className="space-y-2">
              <div className="text-xs font-medium text-muted-foreground">
                {t('fbmForms.palette.aiPresetHeading')}
              </div>
              <div className="grid grid-cols-2 gap-2">
                {(['csat', 'bugIntake', 'eventRsvp', 'teamPulse'] as const).map((pack) => (
                  <button
                    key={pack}
                    type="button"
                    onClick={() => handleInsertPresetPack(pack)}
                    className="rounded-xl border bg-muted/20 px-3 py-2.5 text-left text-xs font-medium transition-colors hover:border-primary/50 hover:bg-primary/5 cursor-pointer"
                  >
                    {t(`fbmForms.palette.aiPresets.${pack}`)}
                  </button>
                ))}
              </div>
            </div>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setAiDialogOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="button"
              disabled={!aiPrompt.trim() || aiGenerating}
              onClick={() => void handleAiGenerateQuestions()}
              className="gap-1.5"
            >
              {aiGenerating ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Sparkles className="size-4" />
              )}
              {aiGenerating
                ? t('fbmForms.palette.aiGenerating')
                : t('fbmForms.palette.aiGenerateBtn')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
