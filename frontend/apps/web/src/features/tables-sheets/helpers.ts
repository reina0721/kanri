'use client'

import type {
  BitableAggregationFn,
  BitableAttachmentItem,
  BitableField,
  BitableFieldType,
  BitableFilterOperator,
  BitableRecord,
  BitableRowHeight,
  BitableSelectOption,
  BitableView,
  BitableViewFilterGroup,
  BitableViewSortRule,
  BitableViewType,
  DirectoryUserCard,
} from './api'

// ── Field Type Registry (All 21 Types) ───────────────────────────────────────

export type FieldGroupKey = 'basic' | 'rich' | 'computed' | 'system'

export interface FieldTypeMeta {
  type: BitableFieldType
  group: FieldGroupKey
  computed: boolean
  defaultWidth: number
  numeric?: boolean
}

export const ALL_FIELD_TYPES: FieldTypeMeta[] = [
  { type: 'text', group: 'basic', computed: false, defaultWidth: 200 },
  { type: 'number', group: 'basic', computed: false, defaultWidth: 130, numeric: true },
  { type: 'single_select', group: 'basic', computed: false, defaultWidth: 150 },
  { type: 'multi_select', group: 'basic', computed: false, defaultWidth: 180 },
  { type: 'date', group: 'basic', computed: false, defaultWidth: 145 },
  { type: 'checkbox', group: 'basic', computed: false, defaultWidth: 92 },
  { type: 'person', group: 'rich', computed: false, defaultWidth: 160 },
  { type: 'url', group: 'rich', computed: false, defaultWidth: 190 },
  { type: 'email', group: 'rich', computed: false, defaultWidth: 185 },
  { type: 'phone', group: 'rich', computed: false, defaultWidth: 150 },
  { type: 'attachment', group: 'rich', computed: false, defaultWidth: 190 },
  { type: 'rating', group: 'rich', computed: false, defaultWidth: 135, numeric: true },
  { type: 'progress', group: 'rich', computed: false, defaultWidth: 155, numeric: true },
  { type: 'formula', group: 'computed', computed: true, defaultWidth: 160 },
  { type: 'relation', group: 'computed', computed: false, defaultWidth: 180 },
  { type: 'rollup', group: 'computed', computed: true, defaultWidth: 150 },
  { type: 'lookup', group: 'computed', computed: true, defaultWidth: 165 },
  { type: 'created_at', group: 'system', computed: true, defaultWidth: 165 },
  { type: 'updated_at', group: 'system', computed: true, defaultWidth: 165 },
  { type: 'created_by', group: 'system', computed: true, defaultWidth: 150 },
  { type: 'auto_number', group: 'system', computed: true, defaultWidth: 110, numeric: true },
]

export const ALL_VIEW_TYPES: BitableViewType[] = [
  'grid',
  'kanban',
  'timeline',
  'calendar',
  'gallery',
  'list',
  'form',
  'dashboard',
]

export const ALL_FILTER_OPERATORS: BitableFilterOperator[] = [
  'eq',
  'neq',
  'contains',
  'not_contains',
  'starts_with',
  'is_empty',
  'is_not_empty',
  'gt',
  'gte',
  'lt',
  'lte',
  'before_today',
  'after_today',
  'contains_me',
]

export const UNARY_FILTER_OPERATORS = new Set<BitableFilterOperator>([
  'is_empty',
  'is_not_empty',
  'before_today',
  'after_today',
  'contains_me',
])

export const ROW_HEIGHT_PX: Record<BitableRowHeight, number> = {
  compact: 36,
  normal: 44,
  tall: 68,
  extra: 96,
}

export function isComputedFieldType(type: BitableFieldType): boolean {
  return (
    type === 'formula' ||
    type === 'rollup' ||
    type === 'lookup' ||
    type === 'created_at' ||
    type === 'updated_at' ||
    type === 'created_by' ||
    type === 'auto_number'
  )
}

export function isNumericFieldType(type: BitableFieldType): boolean {
  return type === 'number' || type === 'rating' || type === 'progress' || type === 'auto_number'
}

// ── Select Option Color Palette (Clean High-Contrast Pills) ──────────────────

export const OPTION_COLOR_KEYS = [
  'blue',
  'emerald',
  'amber',
  'rose',
  'violet',
  'cyan',
  'indigo',
  'orange',
  'slate',
] as const

export type OptionColorKey = (typeof OPTION_COLOR_KEYS)[number]

const OPTION_COLOR_CLASSES: Record<string, string> = {
  blue: 'bg-blue-500/12 text-blue-700 dark:bg-blue-400/18 dark:text-blue-300',
  emerald: 'bg-emerald-500/12 text-emerald-700 dark:bg-emerald-400/18 dark:text-emerald-300',
  green: 'bg-emerald-500/12 text-emerald-700 dark:bg-emerald-400/18 dark:text-emerald-300',
  amber: 'bg-amber-500/15 text-amber-800 dark:bg-amber-400/18 dark:text-amber-300',
  yellow: 'bg-amber-500/15 text-amber-800 dark:bg-amber-400/18 dark:text-amber-300',
  rose: 'bg-rose-500/12 text-rose-700 dark:bg-rose-400/18 dark:text-rose-300',
  red: 'bg-rose-500/12 text-rose-700 dark:bg-rose-400/18 dark:text-rose-300',
  pink: 'bg-pink-500/12 text-pink-700 dark:bg-pink-400/18 dark:text-pink-300',
  violet: 'bg-violet-500/12 text-violet-700 dark:bg-violet-400/18 dark:text-violet-300',
  purple: 'bg-violet-500/12 text-violet-700 dark:bg-violet-400/18 dark:text-violet-300',
  cyan: 'bg-cyan-500/12 text-cyan-800 dark:bg-cyan-400/18 dark:text-cyan-300',
  indigo: 'bg-indigo-500/12 text-indigo-700 dark:bg-indigo-400/18 dark:text-indigo-300',
  orange: 'bg-orange-500/15 text-orange-800 dark:bg-orange-400/18 dark:text-orange-300',
  slate: 'bg-slate-500/12 text-slate-700 dark:bg-slate-400/18 dark:text-slate-300',
  gray: 'bg-slate-500/12 text-slate-700 dark:bg-slate-400/18 dark:text-slate-300',
}

const OPTION_DOT_HEX: Record<string, string> = {
  blue: '#3b82f6',
  emerald: '#10b981',
  green: '#10b981',
  amber: '#f59e0b',
  yellow: '#f59e0b',
  rose: '#f43f5e',
  red: '#ef4444',
  pink: '#ec4899',
  violet: '#8b5cf6',
  purple: '#8b5cf6',
  cyan: '#06b6d4',
  indigo: '#6366f1',
  orange: '#f97316',
  slate: '#64748b',
  gray: '#64748b',
}

export function getOptionPillClass(color?: string): string {
  return OPTION_COLOR_CLASSES[(color || 'blue').toLowerCase()] ?? OPTION_COLOR_CLASSES.blue!
}

export function getOptionDotHex(color?: string, fallbackIdx = 0): string {
  if (color && OPTION_DOT_HEX[color.toLowerCase()]) {
    return OPTION_DOT_HEX[color.toLowerCase()]!
  }
  const palette = ['#3370ff', '#10b981', '#f59e0b', '#f43f5e', '#8b5cf6', '#06b6d4', '#6366f1']
  return palette[fallbackIdx % palette.length]!
}

// ── Field & Record Accessors ─────────────────────────────────────────────────

export function getFieldOptions(field: BitableField): BitableSelectOption[] {
  const raw = field.config?.options
  if (!Array.isArray(raw)) return []
  return raw
    .filter((o): o is Record<string, unknown> => Boolean(o && typeof o === 'object'))
    .map((o, idx) => ({
      id: String(o.id ?? o.label ?? ''),
      label: String(o.label ?? o.id ?? ''),
      color:
        typeof o.color === 'string'
          ? o.color
          : OPTION_COLOR_KEYS[idx % OPTION_COLOR_KEYS.length],
    }))
    .filter((o) => o.id !== '')
}

export function getRecordFieldValue(rec: BitableRecord, field: BitableField): unknown {
  if (rec.computed && field.fieldId in rec.computed) {
    return rec.computed[field.fieldId]
  }
  return rec.cells?.[field.fieldId]
}

export function getRecordTitle(
  rec: BitableRecord,
  fields: BitableField[],
  fallback = 'Untitled',
): string {
  const primary = fields.find((f) => f.primary) ?? fields[0]
  if (!primary) return fallback
  const val = getRecordFieldValue(rec, primary)
  if (val === undefined || val === null || String(val).trim() === '') return fallback
  return String(val)
}

export function normalizeAttachments(raw: unknown): BitableAttachmentItem[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((x): x is Record<string, unknown> => Boolean(x && typeof x === 'object'))
    .map((x) => ({
      blobHash: String(x.blobHash ?? x.sha256 ?? ''),
      name: String(x.name ?? x.filename ?? 'file'),
      mimeType: typeof x.mimeType === 'string' ? x.mimeType : undefined,
      sizeBytes: typeof x.sizeBytes === 'number' ? x.sizeBytes : undefined,
      url: typeof x.url === 'string' ? x.url : undefined,
    }))
    .filter((x) => Boolean(x.blobHash || x.url || x.name))
}

export function parseStringArray(raw: unknown): string[] {
  if (Array.isArray(raw)) {
    return raw.map((v) => String(v ?? '').trim()).filter(Boolean)
  }
  if (typeof raw === 'string' && raw.trim()) {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
  }
  return []
}

export function getUserDisplayName(
  accountId: string,
  usersById: Record<string, DirectoryUserCard>,
): string {
  const card = usersById[accountId]
  if (!card) return accountId
  return card.nickname || card.displayName || card.username || accountId
}

export function formatNumberCell(raw: unknown, field: BitableField): string {
  if (raw === null || raw === undefined || raw === '') return ''
  const num = typeof raw === 'number' ? raw : Number(raw)
  if (!Number.isFinite(num)) return String(raw)
  const format = typeof field.config?.format === 'string' ? field.config.format : 'plain'
  const precision =
    typeof field.config?.precision === 'number' && field.config.precision >= 0
      ? Math.min(6, Math.floor(field.config.precision))
      : undefined
  const formatted =
    precision !== undefined
      ? num.toLocaleString(undefined, {
          minimumFractionDigits: precision,
          maximumFractionDigits: precision,
        })
      : num.toLocaleString()
  if (format === 'percent') {
    return `${formatted}%`
  }
  if (format === 'currency') {
    const sym = typeof field.config?.currencySymbol === 'string' ? field.config.currencySymbol : '¥'
    return `${sym}${formatted}`
  }
  return formatted
}

export function formatCellAsPlainText(
  rec: BitableRecord,
  field: BitableField,
  usersById: Record<string, DirectoryUserCard> = {},
): string {
  const val = getRecordFieldValue(rec, field)
  if (val === null || val === undefined) return ''
  switch (field.type) {
    case 'checkbox':
      return val ? 'true' : 'false'
    case 'single_select': {
      const opt = getFieldOptions(field).find((o) => o.id === String(val) || o.label === String(val))
      return opt ? opt.label : String(val)
    }
    case 'multi_select': {
      const opts = getFieldOptions(field)
      return parseStringArray(val)
        .map((id) => opts.find((o) => o.id === id || o.label === id)?.label ?? id)
        .join(', ')
    }
    case 'person':
      return parseStringArray(val)
        .map((id) => getUserDisplayName(id, usersById))
        .join(', ')
    case 'created_by':
      return getUserDisplayName(String(val), usersById)
    case 'attachment':
      return normalizeAttachments(val)
        .map((a) => a.name)
        .join(', ')
    case 'progress':
      return `${Math.max(0, Math.min(100, Number(val) || 0))}%`
    case 'rollup':
    case 'lookup':
      if (Array.isArray(val)) return val.map((x) => String(x ?? '')).join(', ')
      if (typeof val === 'object' && val !== null && 'redacted' in val) return ''
      return String(val)
    default:
      if (Array.isArray(val)) return val.map((x) => String(x ?? '')).join(', ')
      if (typeof val === 'object') return JSON.stringify(val)
      return String(val)
  }
}

export function parseCellValueForField(rawText: string, field: BitableField): unknown {
  const trimmed = rawText.trim()
  if (trimmed === '') return null
  switch (field.type) {
    case 'number': {
      const cleaned = trimmed.replace(/[,¥$€£%\s]/g, '')
      const num = Number(cleaned)
      return Number.isFinite(num) ? num : null
    }
    case 'progress': {
      const num = Number(trimmed.replace(/%/g, ''))
      return Number.isFinite(num) ? Math.max(0, Math.min(100, Math.round(num))) : 0
    }
    case 'rating': {
      const maxStars = typeof field.config?.max === 'number' ? field.config.max : 5
      const num = Number(trimmed)
      return Number.isFinite(num) ? Math.max(0, Math.min(maxStars, Math.round(num))) : 0
    }
    case 'checkbox': {
      const lower = trimmed.toLowerCase()
      return lower === 'true' || lower === '1' || lower === 'yes' || lower === 'y' || lower === '✓' || lower === '是'
    }
    case 'single_select': {
      const opts = getFieldOptions(field)
      const matched = opts.find(
        (o) =>
          o.id.toLowerCase() === trimmed.toLowerCase() ||
          o.label.toLowerCase() === trimmed.toLowerCase(),
      )
      return matched ? matched.id : trimmed
    }
    case 'multi_select': {
      const opts = getFieldOptions(field)
      return trimmed
        .split(/[,，;]/)
        .map((s) => s.trim())
        .filter(Boolean)
        .map((tok) => {
          const matched = opts.find(
            (o) =>
              o.id.toLowerCase() === tok.toLowerCase() ||
              o.label.toLowerCase() === tok.toLowerCase(),
          )
          return matched ? matched.id : tok
        })
    }
    case 'date': {
      return trimmed.slice(0, 10)
    }
    default:
      return trimmed
  }
}

// ── View Config Extraction & Persistence ─────────────────────────────────────

export interface ParsedViewConfig {
  filterGroup: BitableViewFilterGroup
  sorts: BitableViewSortRule[]
  groupBy: string[]
  hiddenFieldIds: string[]
  fieldOrder: string[]
  rowHeight: BitableRowHeight
  aggregations: Record<string, BitableAggregationFn>
  kanbanGroupFieldId?: string
  dateStartFieldId?: string
  dateEndFieldId?: string
  calendarDateFieldId?: string
  galleryCoverFieldId?: string
}

export function parseViewConfig(view?: BitableView | null): ParsedViewConfig {
  const cfg = (view?.config ?? {}) as Record<string, unknown>

  const rawFilter = cfg.filterGroup as Record<string, unknown> | undefined
  const filterGroup: BitableViewFilterGroup = {
    conjunction: rawFilter?.conjunction === 'or' ? 'or' : 'and',
    conditions: Array.isArray(rawFilter?.conditions)
      ? rawFilter.conditions
          .filter((c): c is Record<string, unknown> => Boolean(c && typeof c === 'object'))
          .map((c, idx) => ({
            id: typeof c.id === 'string' ? c.id : `flt-${idx}`,
            fieldId: String(c.fieldId ?? ''),
            operator: (typeof c.operator === 'string' ? c.operator : 'contains') as BitableFilterOperator,
            value: c.value,
          }))
          .filter((c) => Boolean(c.fieldId))
      : [],
  }

  const sorts: BitableViewSortRule[] = Array.isArray(cfg.sorts)
    ? cfg.sorts
        .filter((s): s is Record<string, unknown> => Boolean(s && typeof s === 'object'))
        .map((s) => ({ fieldId: String(s.fieldId ?? ''), desc: Boolean(s.desc) }))
        .filter((s) => Boolean(s.fieldId))
    : []

  const groupBy: string[] = Array.isArray(cfg.groupBy)
    ? cfg.groupBy.map((g) => String(g ?? '')).filter(Boolean)
    : []

  const hiddenFieldIds: string[] = Array.isArray(cfg.hiddenFieldIds)
    ? cfg.hiddenFieldIds.map((id) => String(id ?? '')).filter(Boolean)
    : []

  const fieldOrder: string[] = Array.isArray(cfg.fieldOrder)
    ? cfg.fieldOrder.map((id) => String(id ?? '')).filter(Boolean)
    : []

  const rawHeight = String(cfg.rowHeight ?? 'normal')
  const rowHeight: BitableRowHeight =
    rawHeight === 'compact' || rawHeight === 'tall' || rawHeight === 'extra' ? rawHeight : 'normal'

  const aggregations: Record<string, BitableAggregationFn> = {}
  if (cfg.aggregations && typeof cfg.aggregations === 'object') {
    for (const [k, v] of Object.entries(cfg.aggregations as Record<string, unknown>)) {
      if (typeof v === 'string') {
        aggregations[k] = v as BitableAggregationFn
      }
    }
  }

  return {
    filterGroup,
    sorts,
    groupBy,
    hiddenFieldIds,
    fieldOrder,
    rowHeight,
    aggregations,
    kanbanGroupFieldId:
      typeof cfg.kanbanGroupFieldId === 'string' ? cfg.kanbanGroupFieldId : undefined,
    dateStartFieldId: typeof cfg.dateStartFieldId === 'string' ? cfg.dateStartFieldId : undefined,
    dateEndFieldId: typeof cfg.dateEndFieldId === 'string' ? cfg.dateEndFieldId : undefined,
    calendarDateFieldId:
      typeof cfg.calendarDateFieldId === 'string' ? cfg.calendarDateFieldId : undefined,
    galleryCoverFieldId:
      typeof cfg.galleryCoverFieldId === 'string' ? cfg.galleryCoverFieldId : undefined,
  }
}

export function getOrderedVisibleFields(
  fields: BitableField[],
  cfg: ParsedViewConfig,
): BitableField[] {
  const orderMap = new Map(cfg.fieldOrder.map((id, idx) => [id, idx]))
  const hiddenSet = new Set(cfg.hiddenFieldIds)
  return [...fields]
    .sort((a, b) => {
      if (a.primary && !b.primary) return -1
      if (!a.primary && b.primary) return 1
      const oa = orderMap.get(a.fieldId) ?? 10_000 + a.orderIndex
      const ob = orderMap.get(b.fieldId) ?? 10_000 + b.orderIndex
      return oa - ob
    })
    .filter((f) => f.primary || !hiddenSet.has(f.fieldId))
}

export function computeLocalAggregation(
  records: BitableRecord[],
  field: BitableField,
  fn: BitableAggregationFn,
): string {
  if (fn === 'none') return ''
  const total = records.length
  if (fn === 'count') return String(total)

  const vals = records.map((r) => getRecordFieldValue(r, field))
  const isEmpty = (v: unknown): boolean => {
    if (v === null || v === undefined) return true
    if (typeof v === 'string') return v.trim() === ''
    if (Array.isArray(v)) return v.length === 0
    return false
  }

  if (fn === 'filled') {
    return String(vals.filter((v) => !isEmpty(v)).length)
  }
  if (fn === 'empty_ratio') {
    if (total === 0) return '0%'
    const empty = vals.filter(isEmpty).length
    return `${Math.round((empty / total) * 1000) / 10}%`
  }

  const nums: number[] = []
  for (const v of vals) {
    if (typeof v === 'number' && Number.isFinite(v)) nums.push(v)
    else if (typeof v === 'string' && v.trim() !== '') {
      const n = Number(v)
      if (Number.isFinite(n)) nums.push(n)
    }
  }
  if (nums.length === 0) return '—'
  if (fn === 'sum') return formatAggNumber(nums.reduce((a, b) => a + b, 0))
  if (fn === 'avg') return formatAggNumber(nums.reduce((a, b) => a + b, 0) / nums.length)
  if (fn === 'min') return formatAggNumber(Math.min(...nums))
  if (fn === 'max') return formatAggNumber(Math.max(...nums))
  return ''
}

export function formatAggNumber(val: unknown): string {
  if (val === null || val === undefined) return '—'
  if (typeof val === 'number' && Number.isFinite(val)) {
    return Number.isInteger(val)
      ? val.toLocaleString()
      : val.toLocaleString(undefined, { maximumFractionDigits: 2 })
  }
  return String(val)
}

// ── Starter Base Templates (for BasesDirectoryView) ──────────────────────────

export type BaseTemplateId =
  | 'blank'
  | 'project_tracker'
  | 'crm_pipeline'
  | 'bug_triage'
  | 'content_calendar'

export interface BaseTemplateFieldSpec {
  name: string
  type: BitableFieldType
  config?: Record<string, unknown>
}

export interface BaseTemplateViewSpec {
  name: string
  type: BitableViewType
}

export interface BaseTemplateSpec {
  id: BaseTemplateId
  accent: string
  fields: BaseTemplateFieldSpec[]
  views: BaseTemplateViewSpec[]
}

export const BASE_TEMPLATES: BaseTemplateSpec[] = [
  {
    id: 'blank',
    accent: 'bg-slate-500/12 text-slate-600 dark:text-slate-300',
    fields: [],
    views: [],
  },
  {
    id: 'project_tracker',
    accent: 'bg-indigo-500/12 text-indigo-600 dark:text-indigo-300',
    fields: [
      {
        name: 'Status',
        type: 'single_select',
        config: {
          options: [
            { id: 'backlog', label: 'Backlog', color: 'slate' },
            { id: 'in_progress', label: 'In Progress', color: 'blue' },
            { id: 'review', label: 'Review', color: 'amber' },
            { id: 'done', label: 'Done', color: 'emerald' },
          ],
        },
      },
      {
        name: 'Priority',
        type: 'single_select',
        config: {
          options: [
            { id: 'p0', label: 'P0', color: 'rose' },
            { id: 'p1', label: 'P1', color: 'amber' },
            { id: 'p2', label: 'P2', color: 'blue' },
          ],
        },
      },
      { name: 'Owner', type: 'person' },
      { name: 'Progress', type: 'progress' },
      { name: 'Start Date', type: 'date' },
      { name: 'Due Date', type: 'date' },
    ],
    views: [
      { name: 'Kanban', type: 'kanban' },
      { name: 'Timeline', type: 'timeline' },
      { name: 'Dashboard', type: 'dashboard' },
    ],
  },
  {
    id: 'crm_pipeline',
    accent: 'bg-emerald-500/12 text-emerald-600 dark:text-emerald-300',
    fields: [
      {
        name: 'Stage',
        type: 'single_select',
        config: {
          options: [
            { id: 'lead', label: 'Lead', color: 'slate' },
            { id: 'qualified', label: 'Qualified', color: 'blue' },
            { id: 'proposal', label: 'Proposal', color: 'violet' },
            { id: 'won', label: 'Closed Won', color: 'emerald' },
          ],
        },
      },
      { name: 'Deal Value', type: 'number', config: { format: 'currency', currencySymbol: '$' } },
      { name: 'Owner', type: 'person' },
      { name: 'Contact Email', type: 'email' },
      { name: 'Close Date', type: 'date' },
      { name: 'Confidence', type: 'rating', config: { max: 5 } },
    ],
    views: [
      { name: 'Pipeline Board', type: 'kanban' },
      { name: 'Revenue Dashboard', type: 'dashboard' },
    ],
  },
  {
    id: 'bug_triage',
    accent: 'bg-rose-500/12 text-rose-600 dark:text-rose-300',
    fields: [
      {
        name: 'Severity',
        type: 'single_select',
        config: {
          options: [
            { id: 'critical', label: 'Critical', color: 'rose' },
            { id: 'high', label: 'High', color: 'orange' },
            { id: 'medium', label: 'Medium', color: 'amber' },
            { id: 'low', label: 'Low', color: 'slate' },
          ],
        },
      },
      {
        name: 'State',
        type: 'single_select',
        config: {
          options: [
            { id: 'open', label: 'Open', color: 'blue' },
            { id: 'fixing', label: 'Fixing', color: 'violet' },
            { id: 'verified', label: 'Verified', color: 'emerald' },
          ],
        },
      },
      { name: 'Assignee', type: 'person' },
      { name: 'Resolved', type: 'checkbox' },
      { name: 'Attachments', type: 'attachment' },
    ],
    views: [
      { name: 'Triage Board', type: 'kanban' },
      { name: 'Submit Bug Form', type: 'form' },
    ],
  },
  {
    id: 'content_calendar',
    accent: 'bg-amber-500/12 text-amber-600 dark:text-amber-300',
    fields: [
      {
        name: 'Channel',
        type: 'multi_select',
        config: {
          options: [
            { id: 'blog', label: 'Blog', color: 'blue' },
            { id: 'newsletter', label: 'Newsletter', color: 'violet' },
            { id: 'social', label: 'Social', color: 'rose' },
            { id: 'docs', label: 'Docs', color: 'emerald' },
          ],
        },
      },
      {
        name: 'Status',
        type: 'single_select',
        config: {
          options: [
            { id: 'idea', label: 'Idea', color: 'slate' },
            { id: 'drafting', label: 'Drafting', color: 'amber' },
            { id: 'scheduled', label: 'Scheduled', color: 'blue' },
            { id: 'published', label: 'Published', color: 'emerald' },
          ],
        },
      },
      { name: 'Publish Date', type: 'date' },
      { name: 'Author', type: 'person' },
      { name: 'Cover', type: 'attachment' },
    ],
    views: [
      { name: 'Calendar', type: 'calendar' },
      { name: 'Gallery', type: 'gallery' },
    ],
  },
]
