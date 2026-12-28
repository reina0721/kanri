'use client'

import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronDown,
  Columns3,
  Download,
  FileSpreadsheet,
  Filter,
  Group,
  History,
  Loader2,
  Plus,
  Rows2,
  Search,
  Trash2,
  Upload,
  X,
  Zap,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import {
  createBitableAutomation,
  deleteBitableAutomation,
  listBitableAutomationRuns,
  listBitableAutomations,
  type BitableAutomationRule,
  type BitableAutomationRun,
  type BitableField,
  type BitableFilterOperator,
  type BitableRowHeight,
  type BitableViewFilterGroup,
  type BitableViewSortRule,
  type BitableViewType,
} from './api'
import { ALL_FILTER_OPERATORS, UNARY_FILTER_OPERATORS, type ParsedViewConfig } from './helpers'
import { FieldTypeIcon } from './BitableCells'

// ── View Control Toolbar ─────────────────────────────────────────────────────

export interface BitableViewToolbarProps {
  activeViewType: BitableViewType
  fields: BitableField[]
  viewConfig: ParsedViewConfig
  searchQuery: string
  totalRecords: number
  shownRecords: number
  canEdit: boolean
  convertingSheet: boolean
  onSearchChange: (q: string) => void
  onUpdateFilterGroup: (next: BitableViewFilterGroup) => void
  onUpdateSorts: (next: BitableViewSortRule[]) => void
  onUpdateGroupBy: (next: string[]) => void
  onUpdateHiddenFields: (hiddenIds: string[]) => void
  onUpdateFieldOrder: (orderIds: string[]) => void
  onUpdateRowHeight: (height: BitableRowHeight) => void
  onOpenAutomations: () => void
  onTriggerImportFile: () => void
  onExportXlsx: () => void
  onExportCsv: () => void
  onConvertToSheet: () => void
  onCreateRecord: () => void
}

const ROW_HEIGHTS: BitableRowHeight[] = ['compact', 'normal', 'tall', 'extra']

export function BitableViewToolbar({
  activeViewType,
  fields,
  viewConfig,
  searchQuery,
  totalRecords,
  shownRecords,
  canEdit,
  convertingSheet,
  onSearchChange,
  onUpdateFilterGroup,
  onUpdateSorts,
  onUpdateGroupBy,
  onUpdateHiddenFields,
  onUpdateFieldOrder,
  onUpdateRowHeight,
  onOpenAutomations,
  onTriggerImportFile,
  onExportXlsx,
  onExportCsv,
  onConvertToSheet,
  onCreateRecord,
}: BitableViewToolbarProps) {
  const { t } = useTranslation('kanri')
  const filterCount = viewConfig.filterGroup.conditions.length
  const sortCount = viewConfig.sorts.length
  const groupFieldId = viewConfig.groupBy[0] ?? ''
  const hiddenCount = viewConfig.hiddenFieldIds.length

  const orderedAllFields = [...fields].sort((a, b) => {
    if (a.primary && !b.primary) return -1
    if (!a.primary && b.primary) return 1
    const ia = viewConfig.fieldOrder.indexOf(a.fieldId)
    const ib = viewConfig.fieldOrder.indexOf(b.fieldId)
    return (ia === -1 ? 10_000 + a.orderIndex : ia) - (ib === -1 ? 10_000 + b.orderIndex : ib)
  })

  const moveField = (fieldId: string, delta: -1 | 1) => {
    const ids = orderedAllFields.map((f) => f.fieldId)
    const idx = ids.indexOf(fieldId)
    if (idx < 0) return
    const nextIdx = idx + delta
    if (nextIdx < 1 || nextIdx >= ids.length) return
    const swapped = [...ids]
    const tmp = swapped[idx]!
    swapped[idx] = swapped[nextIdx]!
    swapped[nextIdx] = tmp
    onUpdateFieldOrder(swapped)
  }

  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 border-b bg-background/95 px-3 py-2"
      data-testid="bitable-view-toolbar"
    >
      {/* Left: View Query Controls */}
      <div className="flex flex-wrap items-center gap-1.5">
        {/* Filter Popover */}
        <Popover>
          <PopoverTrigger asChild>
            <Button
              type="button"
              size="sm"
              variant={filterCount > 0 ? 'secondary' : 'outline'}
              className={cn(
                'h-8 gap-1.5 text-xs',
                filterCount > 0 && 'border-primary/40 bg-accent text-accent-foreground',
              )}
              data-testid="bitable-filter-trigger"
            >
              <Filter className="size-3.5" />
              <span>{t('tablesSheets.toolbar.filter')}</span>
              {filterCount > 0 && (
                <Badge variant="default" className="h-4 min-w-4 px-1 font-mono tabular-nums text-[10px]">
                  {filterCount}
                </Badge>
              )}
            </Button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-[420px] max-w-[92vw] space-y-3 p-3.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">{t('tablesSheets.filter.title')}</span>
              {filterCount > 0 && (
                <button
                  type="button"
                  onClick={() => onUpdateFilterGroup({ conjunction: 'and', conditions: [] })}
                  className="text-xs text-muted-foreground hover:text-destructive"
                >
                  {t('tablesSheets.filter.clearAll')}
                </button>
              )}
            </div>

            {filterCount > 1 && (
              <div className="flex items-center gap-2 text-xs">
                <span className="text-muted-foreground">
                  {t('tablesSheets.filter.conjunctionLabel')}
                </span>
                <Select
                  value={viewConfig.filterGroup.conjunction}
                  onValueChange={(v) =>
                    onUpdateFilterGroup({
                      ...viewConfig.filterGroup,
                      conjunction: v === 'or' ? 'or' : 'and',
                    })
                  }
                >
                  <SelectTrigger className="h-7 w-40 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="and">{t('tablesSheets.filter.and')}</SelectItem>
                    <SelectItem value="or">{t('tablesSheets.filter.or')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            )}

            {filterCount === 0 ? (
              <p className="py-3 text-center text-xs text-muted-foreground">
                {t('tablesSheets.filter.emptyHint')}
              </p>
            ) : (
              <div className="max-h-56 space-y-2 overflow-y-auto">
                {viewConfig.filterGroup.conditions.map((cond, idx) => {
                  const isUnary = UNARY_FILTER_OPERATORS.has(cond.operator)
                  return (
                    <div key={cond.id ?? idx} className="flex items-center gap-1.5">
                      <Select
                        value={cond.fieldId}
                        onValueChange={(fid) => {
                          const next = viewConfig.filterGroup.conditions.map((c, i) =>
                            i === idx ? { ...c, fieldId: fid } : c,
                          )
                          onUpdateFilterGroup({ ...viewConfig.filterGroup, conditions: next })
                        }}
                      >
                        <SelectTrigger className="h-7 w-32 shrink-0 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {fields.map((f) => (
                            <SelectItem key={f.fieldId} value={f.fieldId}>
                              {f.name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>

                      <Select
                        value={cond.operator}
                        onValueChange={(op) => {
                          const next = viewConfig.filterGroup.conditions.map((c, i) =>
                            i === idx ? { ...c, operator: op as BitableFilterOperator } : c,
                          )
                          onUpdateFilterGroup({ ...viewConfig.filterGroup, conditions: next })
                        }}
                      >
                        <SelectTrigger className="h-7 w-32 shrink-0 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {ALL_FILTER_OPERATORS.map((op) => (
                            <SelectItem key={op} value={op}>
                              {t(`tablesSheets.filter.ops.${op}`)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>

                      {!isUnary && (
                        <Input
                          value={String(cond.value ?? '')}
                          onChange={(e) => {
                            const next = viewConfig.filterGroup.conditions.map((c, i) =>
                              i === idx ? { ...c, value: e.target.value } : c,
                            )
                            onUpdateFilterGroup({ ...viewConfig.filterGroup, conditions: next })
                          }}
                          placeholder={t('tablesSheets.filter.valuePlaceholder')}
                          className="h-7 min-w-0 flex-1 text-xs"
                        />
                      )}

                      <button
                        type="button"
                        onClick={() => {
                          const next = viewConfig.filterGroup.conditions.filter((_, i) => i !== idx)
                          onUpdateFilterGroup({ ...viewConfig.filterGroup, conditions: next })
                        }}
                        className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-destructive"
                      >
                        <X className="size-3.5" />
                      </button>
                    </div>
                  )
                })}
              </div>
            )}

            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={fields.length === 0}
              onClick={() => {
                const defaultField = fields[0]
                if (!defaultField) return
                onUpdateFilterGroup({
                  ...viewConfig.filterGroup,
                  conditions: [
                    ...viewConfig.filterGroup.conditions,
                    {
                      id: `flt-${Date.now().toString(36)}`,
                      fieldId: defaultField.fieldId,
                      operator: 'contains',
                      value: '',
                    },
                  ],
                })
              }}
              className="h-7 w-full gap-1 text-xs"
            >
              <Plus className="size-3.5" />
              {t('tablesSheets.filter.addCondition')}
            </Button>
          </PopoverContent>
        </Popover>

        {/* Multi-column Sort Popover */}
        <Popover>
          <PopoverTrigger asChild>
            <Button
              type="button"
              size="sm"
              variant={sortCount > 0 ? 'secondary' : 'outline'}
              className={cn(
                'h-8 gap-1.5 text-xs',
                sortCount > 0 && 'border-primary/40 bg-accent text-accent-foreground',
              )}
              data-testid="bitable-sort-trigger"
            >
              <ArrowUpDown className="size-3.5" />
              <span>{t('tablesSheets.toolbar.sort')}</span>
              {sortCount > 0 && (
                <Badge variant="default" className="h-4 min-w-4 px-1 font-mono tabular-nums text-[10px]">
                  {sortCount}
                </Badge>
              )}
            </Button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-80 space-y-3 p-3.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">{t('tablesSheets.sort.title')}</span>
              {sortCount > 0 && (
                <button
                  type="button"
                  onClick={() => onUpdateSorts([])}
                  className="text-xs text-muted-foreground hover:text-destructive"
                >
                  {t('tablesSheets.sort.clearAll')}
                </button>
              )}
            </div>

            {sortCount === 0 ? (
              <p className="py-3 text-center text-xs text-muted-foreground">
                {t('tablesSheets.sort.emptyHint')}
              </p>
            ) : (
              <div className="space-y-2">
                {viewConfig.sorts.map((rule, idx) => (
                  <div key={`${rule.fieldId}-${idx}`} className="flex items-center gap-1.5">
                    <Select
                      value={rule.fieldId}
                      onValueChange={(fid) => {
                        const next = viewConfig.sorts.map((s, i) =>
                          i === idx ? { ...s, fieldId: fid } : s,
                        )
                        onUpdateSorts(next)
                      }}
                    >
                      <SelectTrigger className="h-7 flex-1 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {fields.map((f) => (
                          <SelectItem key={f.fieldId} value={f.fieldId}>
                            {f.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>

                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 shrink-0 px-2 text-xs"
                      onClick={() => {
                        const next = viewConfig.sorts.map((s, i) =>
                          i === idx ? { ...s, desc: !s.desc } : s,
                        )
                        onUpdateSorts(next)
                      }}
                    >
                      {rule.desc ? t('tablesSheets.sort.desc') : t('tablesSheets.sort.asc')}
                    </Button>

                    <button
                      type="button"
                      onClick={() => onUpdateSorts(viewConfig.sorts.filter((_, i) => i !== idx))}
                      className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-destructive"
                    >
                      <X className="size-3.5" />
                    </button>
                  </div>
                ))}
              </div>
            )}

            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={fields.length === 0}
              onClick={() => {
                const unused =
                  fields.find((f) => !viewConfig.sorts.some((s) => s.fieldId === f.fieldId)) ??
                  fields[0]
                if (!unused) return
                onUpdateSorts([...viewConfig.sorts, { fieldId: unused.fieldId, desc: false }])
              }}
              className="h-7 w-full gap-1 text-xs"
            >
              <Plus className="size-3.5" />
              {t('tablesSheets.sort.addSort')}
            </Button>
          </PopoverContent>
        </Popover>

        {/* Group By Popover */}
        {activeViewType === 'grid' && (
          <Popover>
            <PopoverTrigger asChild>
              <Button
                type="button"
                size="sm"
                variant={groupFieldId ? 'secondary' : 'outline'}
                className={cn(
                  'h-8 gap-1.5 text-xs',
                  groupFieldId && 'border-primary/40 bg-accent text-accent-foreground',
                )}
              >
                <Group className="size-3.5" />
                <span>{t('tablesSheets.toolbar.group')}</span>
              </Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-56 p-1.5">
              <button
                type="button"
                onClick={() => onUpdateGroupBy([])}
                className={cn(
                  'flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-muted',
                  !groupFieldId && 'bg-accent font-medium text-accent-foreground',
                )}
              >
                {t('tablesSheets.toolbar.noGroup')}
              </button>
              {fields.map((f) => (
                <button
                  key={f.fieldId}
                  type="button"
                  onClick={() => onUpdateGroupBy([f.fieldId])}
                  className={cn(
                    'flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-xs hover:bg-muted',
                    groupFieldId === f.fieldId && 'bg-accent font-medium text-accent-foreground',
                  )}
                >
                  <FieldTypeIcon type={f.type} className="size-3.5 text-muted-foreground" />
                  <span className="truncate">{f.name}</span>
                </button>
              ))}
            </PopoverContent>
          </Popover>
        )}

        {/* Fields Hide / Order Popover */}
        <Popover>
          <PopoverTrigger asChild>
            <Button
              type="button"
              size="sm"
              variant={hiddenCount > 0 ? 'secondary' : 'outline'}
              className={cn(
                'h-8 gap-1.5 text-xs',
                hiddenCount > 0 && 'border-primary/40 bg-accent text-accent-foreground',
              )}
            >
              <Columns3 className="size-3.5" />
              <span>{t('tablesSheets.toolbar.fields')}</span>
              {hiddenCount > 0 && (
                <Badge variant="default" className="h-4 min-w-4 px-1 font-mono tabular-nums text-[10px]">
                  -{hiddenCount}
                </Badge>
              )}
            </Button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-72 space-y-2.5 p-3">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">{t('tablesSheets.fieldsPanel.title')}</span>
              <div className="flex gap-2 text-[11px]">
                <button
                  type="button"
                  onClick={() => onUpdateHiddenFields([])}
                  className="text-primary hover:underline"
                >
                  {t('tablesSheets.fieldsPanel.showAll')}
                </button>
                <button
                  type="button"
                  onClick={() =>
                    onUpdateHiddenFields(fields.filter((f) => !f.primary).map((f) => f.fieldId))
                  }
                  className="text-muted-foreground hover:text-foreground"
                >
                  {t('tablesSheets.fieldsPanel.hideAll')}
                </button>
              </div>
            </div>

            <div className="max-h-64 space-y-1 overflow-y-auto">
              {orderedAllFields.map((f, idx) => {
                const isHidden = !f.primary && viewConfig.hiddenFieldIds.includes(f.fieldId)
                return (
                  <div
                    key={f.fieldId}
                    className="flex items-center justify-between gap-2 rounded-md px-1.5 py-1 hover:bg-muted/50"
                  >
                    <div className="flex min-w-0 items-center gap-2 text-xs">
                      <Switch
                        checked={!isHidden}
                        disabled={Boolean(f.primary)}
                        onCheckedChange={(checked) => {
                          if (f.primary) return
                          const next = checked
                            ? viewConfig.hiddenFieldIds.filter((id) => id !== f.fieldId)
                            : Array.from(new Set([...viewConfig.hiddenFieldIds, f.fieldId]))
                          onUpdateHiddenFields(next)
                        }}
                      />
                      <FieldTypeIcon type={f.type} className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="truncate">{f.name}</span>
                    </div>
                    {!f.primary && (
                      <div className="flex shrink-0 items-center gap-0.5">
                        <button
                          type="button"
                          disabled={idx <= 1}
                          onClick={() => moveField(f.fieldId, -1)}
                          className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-30"
                          title={t('tablesSheets.fieldsPanel.moveUp')}
                        >
                          <ArrowUp className="size-3" />
                        </button>
                        <button
                          type="button"
                          disabled={idx >= orderedAllFields.length - 1}
                          onClick={() => moveField(f.fieldId, 1)}
                          className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-30"
                          title={t('tablesSheets.fieldsPanel.moveDown')}
                        >
                          <ArrowDown className="size-3" />
                        </button>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          </PopoverContent>
        </Popover>

        {/* Row Height Switcher */}
        {activeViewType === 'grid' && (
          <Popover>
            <PopoverTrigger asChild>
              <Button type="button" size="sm" variant="outline" className="h-8 gap-1.5 text-xs">
                <Rows2 className="size-3.5" />
                <span className="hidden sm:inline">
                  {t(`tablesSheets.rowHeights.${viewConfig.rowHeight}`)}
                </span>
              </Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-40 p-1">
              {ROW_HEIGHTS.map((rh) => (
                <button
                  key={rh}
                  type="button"
                  onClick={() => onUpdateRowHeight(rh)}
                  className={cn(
                    'flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-xs hover:bg-muted',
                    viewConfig.rowHeight === rh && 'bg-accent font-medium text-accent-foreground',
                  )}
                >
                  <span>{t(`tablesSheets.rowHeights.${rh}`)}</span>
                </button>
              ))}
            </PopoverContent>
          </Popover>
        )}
      </div>

      {/* Right: Search, Automations, Import/Export, Convert, Add Record */}
      <div className="flex flex-wrap items-center gap-1.5">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
          <Input
            value={searchQuery}
            onChange={(e) => onSearchChange(e.target.value)}
            placeholder={t('tablesSheets.toolbar.searchRecords')}
            className="h-8 w-40 pl-7 text-xs sm:w-48"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => onSearchChange('')}
              className="absolute right-2 top-2 text-muted-foreground hover:text-foreground"
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>

        <span className="hidden px-1 font-mono tabular-nums text-[11px] text-muted-foreground xl:inline">
          {shownRecords !== totalRecords
            ? t('tablesSheets.toolbar.filteredCount', { shown: shownRecords, total: totalRecords })
            : t('tablesSheets.toolbar.recordsCount', { count: totalRecords })}
        </span>

        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={onOpenAutomations}
          className="h-8 gap-1.5 text-xs"
          data-testid="bitable-automations-btn"
        >
          <Zap className="size-3.5 text-amber-500" />
          <span className="hidden md:inline">{t('tablesSheets.toolbar.automations')}</span>
        </Button>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button type="button" size="sm" variant="outline" className="h-8 gap-1 text-xs">
              <Download className="size-3.5" />
              <span className="hidden lg:inline">{t('tablesSheets.toolbar.importExport')}</span>
              <ChevronDown className="size-3 opacity-60" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-60">
            {canEdit && (
              <DropdownMenuItem onClick={onTriggerImportFile}>
                <Upload className="size-4 text-primary" />
                <span>{t('tablesSheets.toolbar.importFile')}</span>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onClick={onExportXlsx}>
              <Download className="size-4 text-emerald-600" />
              <span>{t('tablesSheets.toolbar.exportXlsx')}</span>
            </DropdownMenuItem>
            <DropdownMenuItem onClick={onExportCsv}>
              <Download className="size-4 text-muted-foreground" />
              <span>{t('tablesSheets.toolbar.exportCsv')}</span>
            </DropdownMenuItem>
            {canEdit && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem disabled={convertingSheet} onClick={onConvertToSheet}>
                  {convertingSheet ? (
                    <Loader2 className="size-4 animate-spin text-emerald-600" />
                  ) : (
                    <FileSpreadsheet className="size-4 text-emerald-600" />
                  )}
                  <span>{t('tablesSheets.toolbar.convertToSheet')}</span>
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>

        {canEdit && (
          <Button
            type="button"
            size="sm"
            onClick={onCreateRecord}
            className="h-8 gap-1 text-xs"
            data-testid="bitable-add-record-btn"
          >
            <Plus className="size-3.5" />
            <span>{t('tablesSheets.toolbar.addRecord')}</span>
          </Button>
        )}
      </div>
    </div>
  )
}

// ── Automations Drawer ───────────────────────────────────────────────────────

export interface BitableAutomationsDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  tableId: string
  fields: BitableField[]
  canEdit: boolean
}

export function BitableAutomationsDrawer({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  tableId,
  fields,
  canEdit,
}: BitableAutomationsDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const [rules, setRules] = useState<BitableAutomationRule[]>([])
  const [loading, setLoading] = useState(false)
  const [creating, setCreating] = useState(false)
  const [expandedRuleId, setExpandedRuleId] = useState<string | null>(null)
  const [runsByRule, setRunsByRule] = useState<Record<string, BitableAutomationRun[]>>({})
  const [loadingRunsId, setLoadingRunsId] = useState<string | null>(null)

  const [name, setName] = useState('')
  const [triggerType, setTriggerType] = useState<'record.created' | 'record.updated' | 'field.equals'>('field.equals')
  const [triggerFieldId, setTriggerFieldId] = useState('')
  const [triggerEquals, setTriggerEquals] = useState('')
  const [actionType, setActionType] = useState<'update_field' | 'notify_assignee' | 'create_record'>('update_field')
  const [actionFieldId, setActionFieldId] = useState('')
  const [actionValue, setActionValue] = useState('')
  const [notifyMsg, setNotifyMsg] = useState('')

  useEffect(() => {
    if (!open || !tableId) return
    const ctrl = new AbortController()
    setLoading(true)
    setExpandedRuleId(null)
    setRunsByRule({})
    listBitableAutomations(spaceId, nodeId, tableId, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) setRules(list)
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) {
          setRules([])
          toast.error(mapApiError(err).message)
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, spaceId, nodeId, tableId])

  useEffect(() => {
    if (fields.length === 0) {
      setTriggerFieldId('')
      setActionFieldId('')
      return
    }
    if (!fields.some((f) => f.fieldId === triggerFieldId)) {
      setTriggerFieldId(fields[0]!.fieldId)
    }
    if (!fields.some((f) => f.fieldId === actionFieldId)) {
      setActionFieldId((fields[1] ?? fields[0])!.fieldId)
    }
  }, [fields, triggerFieldId, actionFieldId])

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim() || creating) return
    setCreating(true)
    try {
      const created = await createBitableAutomation(spaceId, nodeId, tableId, {
        name: name.trim(),
        enabled: true,
        triggerType,
        triggerConfig:
          triggerType === 'field.equals'
            ? { fieldId: triggerFieldId, equals: triggerEquals }
            : {},
        actionType,
        actionConfig:
          actionType === 'update_field'
            ? { fieldId: actionFieldId, value: actionValue }
            : actionType === 'notify_assignee'
              ? { message: notifyMsg || name.trim() }
              : {},
      })
      setRules((prev) => [...prev, created])
      setName('')
      setTriggerEquals('')
      setActionValue('')
      setNotifyMsg('')
      toast.success(t('tablesSheets.automations.createdToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setCreating(false)
    }
  }

  const handleDelete = async (ruleId: string) => {
    try {
      await deleteBitableAutomation(spaceId, nodeId, ruleId)
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
      toast.success(t('tablesSheets.automations.deletedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const toggleRuns = async (ruleId: string) => {
    if (expandedRuleId === ruleId) {
      setExpandedRuleId(null)
      return
    }
    setExpandedRuleId(ruleId)
    setLoadingRunsId(ruleId)
    try {
      const runs = await listBitableAutomationRuns(spaceId, nodeId, ruleId)
      setRunsByRule((prev) => ({ ...prev, [ruleId]: runs }))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setLoadingRunsId(null)
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="w-[92vw] max-w-lg p-0" data-testid="bitable-automations-drawer">
        <div className="flex h-full flex-col overflow-hidden">
          <SheetHeader className="shrink-0">
            <SheetTitle className="flex items-center gap-2">
              <Zap className="size-4 text-amber-500" />
              <span>{t('tablesSheets.automations.title')}</span>
            </SheetTitle>
            <SheetDescription>{t('tablesSheets.automations.subtitle')}</SheetDescription>
          </SheetHeader>

          <div className="min-h-0 flex-1 space-y-5 overflow-y-auto p-5">
            {canEdit && (
              <form
                onSubmit={(e) => void handleCreate(e)}
                className="space-y-3 rounded-xl border bg-muted/25 p-4"
              >
                <h3 className="text-xs font-semibold text-foreground">
                  {t('tablesSheets.automations.createRule')}
                </h3>
                <div className="space-y-1">
                  <Label className="text-xs">{t('tablesSheets.automations.ruleName')}</Label>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={t('tablesSheets.automations.ruleNamePlaceholder')}
                    className="h-8 text-xs"
                    required
                  />
                </div>

                <div className="space-y-1">
                  <Label className="text-xs">{t('tablesSheets.automations.trigger')}</Label>
                  <Select
                    value={triggerType}
                    onValueChange={(v) =>
                      setTriggerType(v as 'record.created' | 'record.updated' | 'field.equals')
                    }
                  >
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="record.created">
                        {t('tablesSheets.automations.triggerCreated')}
                      </SelectItem>
                      <SelectItem value="record.updated">
                        {t('tablesSheets.automations.triggerUpdated')}
                      </SelectItem>
                      <SelectItem value="field.equals">
                        {t('tablesSheets.automations.triggerFieldEquals')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                {triggerType === 'field.equals' && (
                  <div className="grid grid-cols-2 gap-2">
                    <Select value={triggerFieldId} onValueChange={setTriggerFieldId}>
                      <SelectTrigger className="h-8 text-xs">
                        <SelectValue placeholder={t('tablesSheets.automations.triggerField')} />
                      </SelectTrigger>
                      <SelectContent>
                        {fields.map((f) => (
                          <SelectItem key={f.fieldId} value={f.fieldId}>
                            {f.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <Input
                      value={triggerEquals}
                      onChange={(e) => setTriggerEquals(e.target.value)}
                      placeholder={t('tablesSheets.automations.triggerEqualsValue')}
                      className="h-8 text-xs"
                    />
                  </div>
                )}

                <div className="space-y-1">
                  <Label className="text-xs">{t('tablesSheets.automations.action')}</Label>
                  <Select
                    value={actionType}
                    onValueChange={(v) =>
                      setActionType(v as 'update_field' | 'notify_assignee' | 'create_record')
                    }
                  >
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="update_field">
                        {t('tablesSheets.automations.actionUpdateField')}
                      </SelectItem>
                      <SelectItem value="notify_assignee">
                        {t('tablesSheets.automations.actionNotify')}
                      </SelectItem>
                      <SelectItem value="create_record">
                        {t('tablesSheets.automations.actionCreateRecord')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                {actionType === 'update_field' && (
                  <div className="grid grid-cols-2 gap-2">
                    <Select value={actionFieldId} onValueChange={setActionFieldId}>
                      <SelectTrigger className="h-8 text-xs">
                        <SelectValue placeholder={t('tablesSheets.automations.actionTargetField')} />
                      </SelectTrigger>
                      <SelectContent>
                        {fields.map((f) => (
                          <SelectItem key={f.fieldId} value={f.fieldId}>
                            {f.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <Input
                      value={actionValue}
                      onChange={(e) => setActionValue(e.target.value)}
                      placeholder={t('tablesSheets.automations.actionTargetValue')}
                      className="h-8 text-xs"
                    />
                  </div>
                )}

                {actionType === 'notify_assignee' && (
                  <Input
                    value={notifyMsg}
                    onChange={(e) => setNotifyMsg(e.target.value)}
                    placeholder={t('tablesSheets.automations.actionNotifyPlaceholder')}
                    className="h-8 text-xs"
                  />
                )}

                <Button type="submit" size="sm" disabled={creating || !name.trim()} className="h-8 w-full gap-1.5 text-xs">
                  {creating ? <Loader2 className="size-3.5 animate-spin" /> : <Plus className="size-3.5" />}
                  {t('tablesSheets.common.create')}
                </Button>
              </form>
            )}

            {loading ? (
              <div className="flex justify-center py-8">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : rules.length === 0 ? (
              <p className="rounded-xl border border-dashed py-10 text-center text-xs text-muted-foreground">
                {t('tablesSheets.automations.noRules')}
              </p>
            ) : (
              <div className="space-y-2.5">
                {rules.map((rule) => {
                  const isOpen = expandedRuleId === rule.ruleId
                  const runs = runsByRule[rule.ruleId] ?? []
                  return (
                    <div key={rule.ruleId} className="rounded-xl border bg-card p-3.5">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <p className="truncate text-sm font-semibold text-foreground">{rule.name}</p>
                          <p className="mt-0.5 text-[11px] text-muted-foreground">
                            {rule.triggerType === 'record.created'
                              ? t('tablesSheets.automations.triggerCreated')
                              : rule.triggerType === 'record.updated'
                                ? t('tablesSheets.automations.triggerUpdated')
                                : t('tablesSheets.automations.triggerFieldEquals')}{' '}
                            →{' '}
                            {rule.actionType === 'update_field'
                              ? t('tablesSheets.automations.actionUpdateField')
                              : rule.actionType === 'notify_assignee'
                                ? t('tablesSheets.automations.actionNotify')
                                : t('tablesSheets.automations.actionCreateRecord')}
                          </p>
                        </div>
                        {canEdit && (
                          <button
                            type="button"
                            onClick={() => void handleDelete(rule.ruleId)}
                            className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                            aria-label={t('tablesSheets.common.delete')}
                          >
                            <Trash2 className="size-3.5" />
                          </button>
                        )}
                      </div>

                      <div className="mt-2.5 flex items-center justify-between text-[11px] text-muted-foreground">
                        <span className="tabular-nums">
                          {t('tablesSheets.automations.runCount', { count: rule.runCount ?? 0 })}
                          {rule.lastRunAt ? ` · ${formatRelativeTime(rule.lastRunAt, i18n.language)}` : ''}
                        </span>
                        <button
                          type="button"
                          onClick={() => void toggleRuns(rule.ruleId)}
                          className="inline-flex items-center gap-1 font-medium text-primary hover:underline"
                        >
                          <History className="size-3" />
                          {isOpen
                            ? t('tablesSheets.automations.hideRuns')
                            : t('tablesSheets.automations.viewRuns')}
                        </button>
                      </div>

                      {isOpen && (
                        <div className="mt-3 space-y-1.5 border-t pt-2.5">
                          {loadingRunsId === rule.ruleId ? (
                            <div className="flex justify-center py-3">
                              <Loader2 className="size-4 animate-spin text-muted-foreground" />
                            </div>
                          ) : runs.length === 0 ? (
                            <p className="py-2 text-center text-[11px] text-muted-foreground">
                              {t('tablesSheets.automations.noRuns')}
                            </p>
                          ) : (
                            runs.map((run) => (
                              <div
                                key={run.runId}
                                className="flex items-start justify-between gap-2 rounded-lg bg-muted/40 px-2.5 py-1.5 text-[11px]"
                              >
                                <div className="min-w-0">
                                  <span
                                    className={cn(
                                      'mr-1.5 inline-flex rounded px-1.5 py-0.5 text-[10px] font-medium',
                                      run.status === 'succeeded'
                                        ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                                        : run.status === 'skipped_cycle'
                                          ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                                          : 'bg-rose-500/15 text-rose-700 dark:text-rose-300',
                                    )}
                                  >
                                    {run.status === 'succeeded'
                                      ? t('tablesSheets.automations.status.succeeded')
                                      : run.status === 'skipped_cycle'
                                        ? t('tablesSheets.automations.status.skipped_cycle')
                                        : t('tablesSheets.automations.status.failed')}
                                  </span>
                                  <span className="text-foreground/90">{run.summary}</span>
                                </div>
                                <span className="shrink-0 tabular-nums text-[10px] text-muted-foreground">
                                  {formatDateTime(run.createdAt, i18n.language)}
                                </span>
                              </div>
                            ))
                          )}
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </SheetContent>
    </Sheet>
  )
}
