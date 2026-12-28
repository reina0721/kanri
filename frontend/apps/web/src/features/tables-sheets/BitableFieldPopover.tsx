'use client'

import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, Plus, Trash2, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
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
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import type {
  BitableField,
  BitableFieldType,
  BitableSelectOption,
  BitableTable,
} from './api'
import {
  ALL_FIELD_TYPES,
  getFieldOptions,
  getOptionDotHex,
  OPTION_COLOR_KEYS,
  type FieldGroupKey,
} from './helpers'
import { FieldTypeIcon } from './BitableCells'

export interface BitableFieldDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: 'create' | 'edit'
  initialField?: BitableField | null
  tables: BitableTable[]
  allFields: BitableField[]
  currentTableId: string
  onSubmit: (payload: {
    name: string
    type: BitableFieldType
    config: Record<string, unknown>
  }) => Promise<void>
  onDelete?: (field: BitableField) => Promise<void>
}

const GROUPS: FieldGroupKey[] = ['basic', 'rich', 'computed', 'system']

export function BitableFieldDialog({
  open,
  onOpenChange,
  mode,
  initialField,
  tables,
  allFields,
  currentTableId,
  onSubmit,
  onDelete,
}: BitableFieldDialogProps) {
  const { t } = useTranslation('kanri')
  const [name, setName] = useState('')
  const [type, setType] = useState<BitableFieldType>('text')
  const [options, setOptions] = useState<BitableSelectOption[]>([])
  const [newOptionLabel, setNewOptionLabel] = useState('')
  const [numberFormat, setNumberFormat] = useState<'plain' | 'currency' | 'percent'>('plain')
  const [currencySymbol, setCurrencySymbol] = useState('¥')
  const [precision, setPrecision] = useState<string>('')
  const [maxStars, setMaxStars] = useState(5)
  const [formulaExpr, setFormulaExpr] = useState('')
  const [targetTableId, setTargetTableId] = useState('')
  const [relationFieldId, setRelationFieldId] = useState('')
  const [rollupTargetFieldId, setRollupTargetFieldId] = useState('')
  const [rollupAgg, setRollupAgg] = useState('values')
  const [submitting, setSubmitting] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const currentTableFields = useMemo(
    () => allFields.filter((f) => f.tableId === currentTableId),
    [allFields, currentTableId],
  )
  const relationFieldsInTable = useMemo(
    () => currentTableFields.filter((f) => f.type === 'relation'),
    [currentTableFields],
  )

  const selectedRelationField = useMemo(
    () => relationFieldsInTable.find((f) => f.fieldId === relationFieldId),
    [relationFieldsInTable, relationFieldId],
  )
  const rollupTargetTableId =
    typeof selectedRelationField?.config?.targetTableId === 'string'
      ? selectedRelationField.config.targetTableId
      : ''
  const targetTableFields = useMemo(
    () => allFields.filter((f) => f.tableId === rollupTargetTableId),
    [allFields, rollupTargetTableId],
  )

  useEffect(() => {
    if (!open) return
    if (mode === 'edit' && initialField) {
      setName(initialField.name)
      setType(initialField.type)
      setOptions(getFieldOptions(initialField))
      setNumberFormat(
        initialField.config?.format === 'currency' || initialField.config?.format === 'percent'
          ? initialField.config.format
          : 'plain',
      )
      setCurrencySymbol(
        typeof initialField.config?.currencySymbol === 'string'
          ? initialField.config.currencySymbol
          : '¥',
      )
      setPrecision(
        typeof initialField.config?.precision === 'number'
          ? String(initialField.config.precision)
          : '',
      )
      setMaxStars(Number(initialField.config?.max ?? 5) || 5)
      setFormulaExpr(
        typeof initialField.config?.expression === 'string' ? initialField.config.expression : '',
      )
      setTargetTableId(
        typeof initialField.config?.targetTableId === 'string'
          ? initialField.config.targetTableId
          : tables[0]?.tableId ?? '',
      )
      setRelationFieldId(
        typeof initialField.config?.relationFieldId === 'string'
          ? initialField.config.relationFieldId
          : relationFieldsInTable[0]?.fieldId ?? '',
      )
      setRollupTargetFieldId(
        typeof initialField.config?.targetFieldId === 'string'
          ? initialField.config.targetFieldId
          : '',
      )
      setRollupAgg(
        typeof initialField.config?.aggregation === 'string'
          ? initialField.config.aggregation
          : 'values',
      )
    } else {
      setName('')
      setType('text')
      setOptions([])
      setNewOptionLabel('')
      setNumberFormat('plain')
      setCurrencySymbol('¥')
      setPrecision('')
      setMaxStars(5)
      setFormulaExpr('')
      setTargetTableId(tables.find((tb) => tb.tableId !== currentTableId)?.tableId ?? tables[0]?.tableId ?? '')
      setRelationFieldId(relationFieldsInTable[0]?.fieldId ?? '')
      setRollupTargetFieldId('')
      setRollupAgg('values')
    }
  }, [open, mode, initialField, tables, currentTableId, relationFieldsInTable])

  const addOption = () => {
    const raw = newOptionLabel.trim()
    if (!raw) return
    const parts = raw
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
    setOptions((prev) => {
      const next = [...prev]
      for (const label of parts) {
        if (next.some((o) => o.label.toLowerCase() === label.toLowerCase())) continue
        const id =
          label
            .toLowerCase()
            .replace(/[^a-z0-9\u4e00-\u9fa5_-]+/gi, '_')
            .replace(/^_+|_+$/g, '') || `opt_${Date.now().toString(36)}_${next.length}`
        next.push({
          id,
          label,
          color: OPTION_COLOR_KEYS[next.length % OPTION_COLOR_KEYS.length],
        })
      }
      return next
    })
    setNewOptionLabel('')
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim() || submitting) return
    const config: Record<string, unknown> = {}
    if (type === 'single_select' || type === 'multi_select') {
      config.options = options
    } else if (type === 'number') {
      config.format = numberFormat
      if (numberFormat === 'currency') config.currencySymbol = currencySymbol || '¥'
      if (precision !== '' && Number.isFinite(Number(precision))) {
        config.precision = Math.max(0, Math.min(6, Math.floor(Number(precision))))
      }
    } else if (type === 'rating') {
      config.max = Math.max(3, Math.min(10, maxStars))
    } else if (type === 'formula') {
      config.expression = formulaExpr.trim()
    } else if (type === 'relation') {
      if (targetTableId) config.targetTableId = targetTableId
    } else if (type === 'rollup' || type === 'lookup') {
      if (relationFieldId) config.relationFieldId = relationFieldId
      if (rollupTargetFieldId) config.targetFieldId = rollupTargetFieldId
      config.aggregation = type === 'lookup' ? 'values' : rollupAgg
    }

    setSubmitting(true)
    try {
      await onSubmit({ name: name.trim(), type, config })
      onOpenChange(false)
    } finally {
      setSubmitting(false)
    }
  }

  const handleDelete = async () => {
    if (!initialField || !onDelete || initialField.primary || deleting) return
    setDeleting(true)
    try {
      await onDelete(initialField)
      onOpenChange(false)
    } finally {
      setDeleting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {mode === 'create'
              ? t('tablesSheets.fieldEditor.createTitle')
              : t('tablesSheets.fieldEditor.editTitle')}
          </DialogTitle>
        </DialogHeader>
        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="bitable-field-name">{t('tablesSheets.fieldEditor.nameLabel')}</Label>
            <Input
              id="bitable-field-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t('tablesSheets.fieldEditor.namePlaceholder')}
              autoFocus
              required
            />
          </div>

          <div className="space-y-1.5">
            <Label>{t('tablesSheets.fieldEditor.typeLabel')}</Label>
            <Select
              value={type}
              onValueChange={(v) => setType(v as BitableFieldType)}
              disabled={mode === 'edit'}
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="max-h-72">
                {GROUPS.map((group) => (
                  <SelectGroup key={group}>
                    <SelectLabel>{t(`tablesSheets.fieldGroups.${group}`)}</SelectLabel>
                    {ALL_FIELD_TYPES.filter((meta) => meta.group === group).map((meta) => (
                      <SelectItem key={meta.type} value={meta.type}>
                        <span className="inline-flex items-center gap-2">
                          <FieldTypeIcon type={meta.type} className="size-3.5 text-muted-foreground" />
                          <span>{t(`tablesSheets.fieldTypes.${meta.type}`)}</span>
                        </span>
                      </SelectItem>
                    ))}
                  </SelectGroup>
                ))}
              </SelectContent>
            </Select>
          </div>

          {/* Select Options Config */}
          {(type === 'single_select' || type === 'multi_select') && (
            <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
              <Label className="text-xs">{t('tablesSheets.fieldEditor.optionsLabel')}</Label>
              <div className="flex gap-1.5">
                <Input
                  value={newOptionLabel}
                  onChange={(e) => setNewOptionLabel(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                      e.preventDefault()
                      addOption()
                    }
                  }}
                  placeholder={t('tablesSheets.fieldEditor.optionPlaceholder')}
                  className="h-8 text-xs"
                />
                <Button type="button" size="sm" variant="outline" className="h-8 shrink-0" onClick={addOption}>
                  <Plus className="size-3.5" />
                </Button>
              </div>
              {options.length > 0 && (
                <div className="max-h-40 space-y-1 overflow-y-auto pt-1">
                  {options.map((opt, idx) => (
                    <div key={opt.id} className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => {
                          const curIdx = OPTION_COLOR_KEYS.indexOf(
                            (opt.color ?? 'blue') as (typeof OPTION_COLOR_KEYS)[number],
                          )
                          const nextColor =
                            OPTION_COLOR_KEYS[(curIdx + 1) % OPTION_COLOR_KEYS.length]
                          setOptions((prev) =>
                            prev.map((o, i) => (i === idx ? { ...o, color: nextColor } : o)),
                          )
                        }}
                        className="flex size-6 shrink-0 items-center justify-center rounded-md border bg-background"
                        title={opt.color}
                      >
                        <span
                          className="size-3 rounded-full"
                          style={{ backgroundColor: getOptionDotHex(opt.color, idx) }}
                        />
                      </button>
                      <Input
                        value={opt.label}
                        onChange={(e) =>
                          setOptions((prev) =>
                            prev.map((o, i) => (i === idx ? { ...o, label: e.target.value } : o)),
                          )
                        }
                        className="h-7 flex-1 text-xs"
                      />
                      <button
                        type="button"
                        onClick={() => setOptions((prev) => prev.filter((_, i) => i !== idx))}
                        className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                      >
                        <X className="size-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Number Config */}
          {type === 'number' && (
            <div className="grid grid-cols-2 gap-2.5 rounded-lg border bg-muted/20 p-3">
              <div className="space-y-1">
                <Label className="text-xs">{t('tablesSheets.fieldEditor.numberFormat')}</Label>
                <Select
                  value={numberFormat}
                  onValueChange={(v) => setNumberFormat(v as 'plain' | 'currency' | 'percent')}
                >
                  <SelectTrigger className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="plain">{t('tablesSheets.fieldEditor.formatPlain')}</SelectItem>
                    <SelectItem value="currency">{t('tablesSheets.fieldEditor.formatCurrency')}</SelectItem>
                    <SelectItem value="percent">{t('tablesSheets.fieldEditor.formatPercent')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label className="text-xs">{t('tablesSheets.fieldEditor.precision')}</Label>
                <Input
                  type="number"
                  min={0}
                  max={6}
                  value={precision}
                  onChange={(e) => setPrecision(e.target.value)}
                  placeholder="0–6"
                  className="h-8 text-xs"
                />
              </div>
              {numberFormat === 'currency' && (
                <div className="col-span-2 space-y-1">
                  <Label className="text-xs">{t('tablesSheets.fieldEditor.currencySymbol')}</Label>
                  <Input
                    value={currencySymbol}
                    onChange={(e) => setCurrencySymbol(e.target.value)}
                    className="h-8 w-24 text-xs"
                  />
                </div>
              )}
            </div>
          )}

          {/* Rating Config */}
          {type === 'rating' && (
            <div className="space-y-1.5 rounded-lg border bg-muted/20 p-3">
              <Label className="text-xs">{t('tablesSheets.fieldEditor.maxStars')}</Label>
              <Input
                type="number"
                min={3}
                max={10}
                value={maxStars}
                onChange={(e) => setMaxStars(Number(e.target.value) || 5)}
                className="h-8 w-24 text-xs"
              />
            </div>
          )}

          {/* Formula Config */}
          {type === 'formula' && (
            <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
              <Label className="text-xs">{t('tablesSheets.fieldEditor.formulaLabel')}</Label>
              <Input
                value={formulaExpr}
                onChange={(e) => setFormulaExpr(e.target.value)}
                placeholder={t('tablesSheets.fieldEditor.formulaPlaceholder')}
                className="h-8 font-mono text-xs"
              />
              {currentTableFields.length > 0 && (
                <div className="space-y-1">
                  <p className="text-[11px] text-muted-foreground">
                    {t('tablesSheets.fieldEditor.formulaInsertField')}
                  </p>
                  <div className="flex flex-wrap gap-1">
                    {currentTableFields
                      .filter((f) => f.fieldId !== initialField?.fieldId)
                      .map((f) => (
                        <button
                          key={f.fieldId}
                          type="button"
                          onClick={() => setFormulaExpr((prev) => `${prev}{${f.name}}`)}
                          className="rounded-md border bg-background px-1.5 py-0.5 text-[11px] hover:border-primary hover:text-primary"
                        >
                          {f.name}
                        </button>
                      ))}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Relation Config */}
          {type === 'relation' && (
            <div className="space-y-1.5 rounded-lg border bg-muted/20 p-3">
              <Label className="text-xs">{t('tablesSheets.fieldEditor.relationTable')}</Label>
              <Select value={targetTableId} onValueChange={setTargetTableId}>
                <SelectTrigger className="h-8 text-xs">
                  <SelectValue placeholder={t('tablesSheets.fieldEditor.selectTable')} />
                </SelectTrigger>
                <SelectContent>
                  {tables.map((tb) => (
                    <SelectItem key={tb.tableId} value={tb.tableId}>
                      {tb.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {/* Rollup / Lookup Config */}
          {(type === 'rollup' || type === 'lookup') && (
            <div className="space-y-2.5 rounded-lg border bg-muted/20 p-3">
              <div className="space-y-1">
                <Label className="text-xs">{t('tablesSheets.fieldEditor.rollupRelation')}</Label>
                <Select value={relationFieldId} onValueChange={setRelationFieldId}>
                  <SelectTrigger className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {relationFieldsInTable.map((rf) => (
                      <SelectItem key={rf.fieldId} value={rf.fieldId}>
                        {rf.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label className="text-xs">{t('tablesSheets.fieldEditor.rollupTargetField')}</Label>
                <Select value={rollupTargetFieldId} onValueChange={setRollupTargetFieldId}>
                  <SelectTrigger className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {targetTableFields.map((tf) => (
                      <SelectItem key={tf.fieldId} value={tf.fieldId}>
                        {tf.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {type === 'rollup' && (
                <div className="space-y-1">
                  <Label className="text-xs">{t('tablesSheets.fieldEditor.rollupAgg')}</Label>
                  <Select value={rollupAgg} onValueChange={setRollupAgg}>
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="values">{t('tablesSheets.fieldEditor.rollupValues')}</SelectItem>
                      <SelectItem value="count">{t('tablesSheets.fieldEditor.rollupCount')}</SelectItem>
                      <SelectItem value="count_visible">{t('tablesSheets.fieldEditor.rollupCountVisible')}</SelectItem>
                      <SelectItem value="sum">{t('tablesSheets.fieldEditor.rollupSum')}</SelectItem>
                      <SelectItem value="avg">{t('tablesSheets.fieldEditor.rollupAvg')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              )}
            </div>
          )}

          <DialogFooter className={cn('gap-2', mode === 'edit' && initialField && !initialField.primary && 'sm:justify-between')}>
            {mode === 'edit' && initialField && !initialField.primary && onDelete && (
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={deleting}
                onClick={() => void handleDelete()}
                className="gap-1.5"
              >
                {deleting ? <Loader2 className="size-3.5 animate-spin" /> : <Trash2 className="size-3.5" />}
                {t('tablesSheets.fieldEditor.deleteField')}
              </Button>
            )}
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                {t('tablesSheets.common.cancel')}
              </Button>
              <Button type="submit" disabled={submitting || !name.trim()}>
                {submitting && <Loader2 className="size-3.5 animate-spin" />}
                {mode === 'create' ? t('tablesSheets.common.create') : t('tablesSheets.common.save')}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
