'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  AlignLeft,
  Calculator,
  Calendar,
  Check,
  CheckSquare,
  ChevronDown,
  Clock,
  ExternalLink,
  File as FileIcon,
  Gauge,
  Hash,
  Image as ImageIcon,
  Link2,
  ListChecks,
  ListFilter,
  Loader2,
  Mail,
  Paperclip,
  Phone,
  Plus,
  Search,
  Sigma,
  Star,
  Tag,
  Trash2,
  Upload,
  User,
  UserCheck,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, formatBytes, formatDateTime } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  searchUserDirectory,
  uploadBitableAttachment,
  type BitableAttachmentItem,
  type BitableField,
  type BitableFieldType,
  type BitableRecord,
  type BitableSelectOption,
  type DirectoryUserCard,
} from './api'
import {
  formatNumberCell,
  getFieldOptions,
  getOptionDotHex,
  getOptionPillClass,
  getRecordFieldValue,
  getRecordTitle,
  getUserDisplayName,
  isComputedFieldType,
  normalizeAttachments,
  OPTION_COLOR_KEYS,
  parseStringArray,
} from './helpers'

// ── Field Type Icon (All 21 Types) ───────────────────────────────────────────

export function FieldTypeIcon({
  type,
  className = 'size-3.5 text-muted-foreground',
}: {
  type: BitableFieldType
  className?: string
}) {
  switch (type) {
    case 'text':
      return <AlignLeft className={className} />
    case 'number':
      return <Hash className={className} />
    case 'single_select':
      return <Tag className={className} />
    case 'multi_select':
      return <ListChecks className={className} />
    case 'date':
      return <Calendar className={className} />
    case 'checkbox':
      return <CheckSquare className={className} />
    case 'person':
      return <User className={className} />
    case 'url':
      return <Link2 className={className} />
    case 'email':
      return <Mail className={className} />
    case 'phone':
      return <Phone className={className} />
    case 'attachment':
      return <Paperclip className={className} />
    case 'rating':
      return <Star className={className} />
    case 'progress':
      return <Gauge className={className} />
    case 'formula':
      return <Calculator className={className} />
    case 'relation':
      return <Link2 className={cn(className, 'text-indigo-500')} />
    case 'rollup':
      return <Sigma className={className} />
    case 'lookup':
      return <ListFilter className={className} />
    case 'created_at':
    case 'updated_at':
      return <Clock className={className} />
    case 'created_by':
      return <UserCheck className={className} />
    case 'auto_number':
      return <Hash className={cn(className, 'text-violet-500')} />
    default:
      return <AlignLeft className={className} />
  }
}

// ── Cell Component Props ─────────────────────────────────────────────────────

export interface BitableCellProps {
  field: BitableField
  record: BitableRecord
  canEdit: boolean
  compact?: boolean
  forceEdit?: boolean
  onStopEdit?: () => void
  usersById: Record<string, DirectoryUserCard>
  onRegisterUsers?: (users: DirectoryUserCard[]) => void
  relationRecords?: BitableRecord[]
  relationFields?: BitableField[]
  onLoadRelationRecords?: (targetTableId: string) => void
  onCommit: (value: unknown) => Promise<void> | void
  onAppendSelectOption?: (field: BitableField, option: BitableSelectOption) => Promise<void>
}

function isImeEvent(e: React.KeyboardEvent): boolean {
  return Boolean(e.nativeEvent.isComposing || e.keyCode === 229)
}

function userInitials(name: string): string {
  const trimmed = name.trim()
  if (!trimmed) return '?'
  return trimmed.slice(0, 2).toUpperCase()
}

// ── Single & Multi Select Popover Cell (Zero Clutter at Rest!) ───────────────

function SelectCell({
  field,
  value,
  multiple,
  canEdit,
  onCommit,
  onAppendSelectOption,
}: {
  field: BitableField
  value: unknown
  multiple: boolean
  canEdit: boolean
  onCommit: (v: unknown) => Promise<void> | void
  onAppendSelectOption?: (field: BitableField, opt: BitableSelectOption) => Promise<void>
}) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [creatingOption, setCreatingOption] = useState(false)

  const options = useMemo(() => getFieldOptions(field), [field])
  const selectedIds = useMemo(() => {
    if (multiple) return parseStringArray(value)
    const str = value === null || value === undefined ? '' : String(value).trim()
    return str ? [str] : []
  }, [multiple, value])

  const selectedOptions = useMemo(() => {
    return selectedIds.map((id) => {
      const found = options.find((o) => o.id === id || o.label === id)
      return found ?? { id, label: id, color: 'slate' }
    })
  }, [selectedIds, options])

  const filteredOptions = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter(
      (o) => o.label.toLowerCase().includes(q) || o.id.toLowerCase().includes(q),
    )
  }, [options, query])

  const exactExists = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return true
    return options.some((o) => o.label.toLowerCase() === q || o.id.toLowerCase() === q)
  }, [options, query])

  const handleToggle = (optId: string) => {
    if (!canEdit) return
    if (multiple) {
      const next = selectedIds.includes(optId)
        ? selectedIds.filter((id) => id !== optId)
        : [...selectedIds, optId]
      void onCommit(next)
    } else {
      const next = selectedIds[0] === optId ? null : optId
      void onCommit(next)
      setOpen(false)
    }
  }

  const handleCreateOption = async () => {
    const label = query.trim()
    if (!label || !onAppendSelectOption || creatingOption) return
    setCreatingOption(true)
    try {
      const id = label
        .toLowerCase()
        .replace(/[^a-z0-9\u4e00-\u9fa5_-]+/gi, '_')
        .replace(/^_+|_+$/g, '') || `opt_${Date.now().toString(36)}`
      const color = OPTION_COLOR_KEYS[options.length % OPTION_COLOR_KEYS.length]
      const newOpt: BitableSelectOption = { id, label, color }
      await onAppendSelectOption(field, newOpt)
      if (multiple) {
        void onCommit([...selectedIds, newOpt.id])
      } else {
        void onCommit(newOpt.id)
        setOpen(false)
      }
      setQuery('')
    } finally {
      setCreatingOption(false)
    }
  }

  const pills = (
    <div className="flex min-h-[24px] w-full flex-wrap items-center gap-1 overflow-hidden">
      {selectedOptions.map((opt) => (
        <span
          key={opt.id}
          className={cn(
            'inline-flex max-w-full items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium leading-tight',
            getOptionPillClass(opt.color),
          )}
        >
          <span
            className="size-1.5 shrink-0 rounded-full"
            style={{ backgroundColor: getOptionDotHex(opt.color) }}
          />
          <span className="truncate">{opt.label}</span>
        </span>
      ))}
    </div>
  )

  if (!canEdit) {
    return <div className="flex h-full w-full items-center px-2 py-1">{pills}</div>
  }

  return (
    <Popover open={open} onOpenChange={(v) => { setOpen(v); if (!v) setQuery('') }}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="group flex h-full w-full items-center justify-between gap-1 px-2 py-1 text-left focus:outline-none"
        >
          {pills}
          <ChevronDown className="size-3 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-70" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-60 p-2">
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !isImeEvent(e) && !exactExists && onAppendSelectOption) {
                e.preventDefault()
                void handleCreateOption()
              }
            }}
            placeholder={t('tablesSheets.cells.selectPlaceholder')}
            className="h-7 pl-7 text-xs"
            autoFocus
          />
        </div>
        <div className="max-h-52 space-y-0.5 overflow-y-auto">
          {filteredOptions.map((opt, idx) => {
            const checked = selectedIds.includes(opt.id) || selectedIds.includes(opt.label)
            return (
              <button
                key={opt.id}
                type="button"
                onClick={() => handleToggle(opt.id)}
                className={cn(
                  'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted',
                  checked && 'bg-muted/70',
                )}
              >
                <span
                  className={cn(
                    'inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 font-medium',
                    getOptionPillClass(opt.color),
                  )}
                >
                  <span
                    className="size-1.5 rounded-full"
                    style={{ backgroundColor: getOptionDotHex(opt.color, idx) }}
                  />
                  <span className="truncate">{opt.label}</span>
                </span>
                {checked && <Check className="size-3.5 shrink-0 text-primary" />}
              </button>
            )
          })}
          {!exactExists && query.trim() && onAppendSelectOption && (
            <button
              type="button"
              disabled={creatingOption}
              onClick={() => void handleCreateOption()}
              className="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs font-medium text-primary hover:bg-accent"
            >
              {creatingOption ? <Loader2 className="size-3 animate-spin" /> : <Plus className="size-3.5" />}
              <span className="truncate">
                {t('tablesSheets.cells.createOption', { label: query.trim() })}
              </span>
            </button>
          )}
          {filteredOptions.length === 0 && exactExists && (
            <p className="py-3 text-center text-xs text-muted-foreground">
              {t('tablesSheets.common.noResults')}
            </p>
          )}
        </div>
        {selectedIds.length > 0 && (
          <div className="mt-1.5 border-t pt-1.5">
            <button
              type="button"
              onClick={() => {
                void onCommit(multiple ? [] : null)
                if (!multiple) setOpen(false)
              }}
              className="flex w-full items-center justify-center gap-1 rounded-md py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
            >
              <X className="size-3" />
              {t('tablesSheets.cells.clearSelection')}
            </button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}

// ── Person Picker Cell ───────────────────────────────────────────────────────

function PersonCell({
  value,
  canEdit,
  usersById,
  onRegisterUsers,
  onCommit,
}: {
  value: unknown
  canEdit: boolean
  usersById: Record<string, DirectoryUserCard>
  onRegisterUsers?: (users: DirectoryUserCard[]) => void
  onCommit: (v: unknown) => Promise<void> | void
}) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<DirectoryUserCard[]>([])
  const [loading, setLoading] = useState(false)

  const selectedIds = useMemo(() => parseStringArray(value), [value])

  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    const timer = setTimeout(async () => {
      setLoading(true)
      try {
        const res = await searchUserDirectory({ q: query.trim(), pageSize: 20, signal: ctrl.signal })
        setResults(res.items)
        onRegisterUsers?.(res.items)
      } catch {
        if (!ctrl.signal.aborted) setResults([])
      } finally {
        if (!ctrl.signal.aborted) setLoading(false)
      }
    }, 180)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [open, query, onRegisterUsers])

  const toggleUser = (accountId: string) => {
    if (!canEdit) return
    const next = selectedIds.includes(accountId)
      ? selectedIds.filter((id) => id !== accountId)
      : [...selectedIds, accountId]
    void onCommit(next)
  }

  const chips = (
    <div className="flex min-h-[24px] w-full flex-wrap items-center gap-1 overflow-hidden">
      {selectedIds.map((id) => {
        const card = usersById[id]
        const name = getUserDisplayName(id, usersById)
        return (
          <span
            key={id}
            className="inline-flex max-w-full items-center gap-1 rounded-full bg-muted px-1.5 py-0.5 text-xs text-foreground"
          >
            <Avatar className="size-4">
              {card?.avatar && <AvatarImage src={card.avatar} alt={name} />}
              <AvatarFallback className="text-[9px]">{userInitials(name)}</AvatarFallback>
            </Avatar>
            <span className="truncate">{name}</span>
          </span>
        )
      })}
    </div>
  )

  if (!canEdit) {
    return <div className="flex h-full w-full items-center px-2 py-1">{chips}</div>
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex h-full w-full items-center px-2 py-1 text-left focus:outline-none"
        >
          {chips}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-2">
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('tablesSheets.cells.searchPerson')}
            className="h-7 pl-7 text-xs"
            autoFocus
          />
        </div>
        <div className="max-h-52 space-y-0.5 overflow-y-auto">
          {loading ? (
            <div className="flex justify-center py-4">
              <Loader2 className="size-4 animate-spin text-muted-foreground" />
            </div>
          ) : results.length === 0 ? (
            <p className="py-4 text-center text-xs text-muted-foreground">
              {t('tablesSheets.cells.noMembersFound')}
            </p>
          ) : (
            results.map((u) => {
              const name = u.nickname || u.displayName || u.username || u.accountId
              const selected = selectedIds.includes(u.accountId)
              return (
                <button
                  key={u.accountId}
                  type="button"
                  onClick={() => toggleUser(u.accountId)}
                  className={cn(
                    'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-muted',
                    selected && 'bg-muted/80',
                  )}
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <Avatar className="size-5 shrink-0">
                      {u.avatar && <AvatarImage src={u.avatar} alt={name} />}
                      <AvatarFallback className="text-[10px]">{userInitials(name)}</AvatarFallback>
                    </Avatar>
                    <div className="min-w-0">
                      <p className="truncate font-medium text-foreground">{name}</p>
                      {u.department && (
                        <p className="truncate text-[10px] text-muted-foreground">{u.department}</p>
                      )}
                    </div>
                  </div>
                  {selected && <Check className="size-3.5 shrink-0 text-primary" />}
                </button>
              )
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

// ── Attachment CAS Upload Cell ───────────────────────────────────────────────

function AttachmentCell({
  value,
  canEdit,
  onCommit,
}: {
  value: unknown
  canEdit: boolean
  onCommit: (v: unknown) => Promise<void> | void
}) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [uploading, setUploading] = useState(false)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const items = useMemo(() => normalizeAttachments(value), [value])

  const handleFiles = async (files: FileList | null) => {
    if (!files || files.length === 0 || !canEdit) return
    setUploading(true)
    try {
      const uploaded: BitableAttachmentItem[] = []
      for (const file of Array.from(files)) {
        const item = await uploadBitableAttachment(file)
        uploaded.push(item)
      }
      await onCommit([...items, ...uploaded])
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUploading(false)
    }
  }

  const removeAt = (idx: number) => {
    if (!canEdit) return
    const next = items.filter((_, i) => i !== idx)
    void onCommit(next)
  }

  const preview = (
    <div className="flex min-h-[24px] w-full flex-wrap items-center gap-1 overflow-hidden">
      {items.slice(0, 3).map((att, idx) => {
        const isImg = Boolean(att.mimeType?.startsWith('image/'))
        return (
          <span
            key={`${att.blobHash || att.name}-${idx}`}
            className="inline-flex max-w-[130px] items-center gap-1 rounded-md border bg-muted/50 px-1.5 py-0.5 text-[11px] text-foreground"
          >
            {isImg ? (
              <ImageIcon className="size-3 shrink-0 text-indigo-500" />
            ) : (
              <FileIcon className="size-3 shrink-0 text-muted-foreground" />
            )}
            <span className="truncate">{att.name}</span>
          </span>
        )
      })}
      {items.length > 3 && (
        <span className="rounded-md bg-muted px-1.5 py-0.5 tabular-nums text-[10px] text-muted-foreground">
          +{items.length - 3}
        </span>
      )}
    </div>
  )

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex h-full w-full items-center px-2 py-1 text-left focus:outline-none"
        >
          {preview}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-3">
        <input
          ref={inputRef}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            void handleFiles(e.target.files)
            e.target.value = ''
          }}
        />
        <div className="space-y-2">
          {items.length === 0 ? (
            <p className="py-3 text-center text-xs text-muted-foreground">
              {t('tablesSheets.cells.noAttachments')}
            </p>
          ) : (
            <div className="max-h-52 space-y-1.5 overflow-y-auto">
              {items.map((att, idx) => (
                <div
                  key={`${att.blobHash || att.name}-${idx}`}
                  className="flex items-center justify-between gap-2 rounded-lg border bg-muted/30 px-2.5 py-1.5 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium text-foreground">{att.name}</p>
                    <p className="tabular-nums text-[10px] text-muted-foreground">
                      {att.sizeBytes ? formatBytes(att.sizeBytes) : att.mimeType || 'CAS'}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    {att.url && (
                      <a
                        href={att.url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                        title={t('tablesSheets.common.openInNewTab')}
                      >
                        <ExternalLink className="size-3.5" />
                      </a>
                    )}
                    {canEdit && (
                      <button
                        type="button"
                        onClick={() => removeAt(idx)}
                        className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        aria-label={t('tablesSheets.common.delete')}
                      >
                        <Trash2 className="size-3.5" />
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
          {canEdit && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={uploading}
              onClick={() => inputRef.current?.click()}
              className="h-8 w-full gap-1.5 text-xs"
            >
              {uploading ? <Loader2 className="size-3.5 animate-spin" /> : <Upload className="size-3.5" />}
              {uploading ? t('tablesSheets.cells.uploading') : t('tablesSheets.cells.uploadAttachment')}
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

// ── Relation Picker Cell ─────────────────────────────────────────────────────

function RelationCell({
  field,
  value,
  canEdit,
  relationRecords = [],
  relationFields = [],
  onLoadRelationRecords,
  onCommit,
}: {
  field: BitableField
  value: unknown
  canEdit: boolean
  relationRecords?: BitableRecord[]
  relationFields?: BitableField[]
  onLoadRelationRecords?: (targetTableId: string) => void
  onCommit: (v: unknown) => Promise<void> | void
}) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')

  const targetTableId = typeof field.config?.targetTableId === 'string' ? field.config.targetTableId : ''
  const selectedIds = useMemo(() => parseStringArray(value), [value])

  useEffect(() => {
    if (open && targetTableId) {
      onLoadRelationRecords?.(targetTableId)
    }
  }, [open, targetTableId, onLoadRelationRecords])

  const recordMap = useMemo(
    () => new Map(relationRecords.map((r) => [r.recordId, r])),
    [relationRecords],
  )

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return relationRecords
    return relationRecords.filter((r) =>
      getRecordTitle(r, relationFields, r.recordId).toLowerCase().includes(q),
    )
  }, [relationRecords, relationFields, query])

  const toggle = (recId: string) => {
    if (!canEdit) return
    const next = selectedIds.includes(recId)
      ? selectedIds.filter((id) => id !== recId)
      : [...selectedIds, recId]
    void onCommit(next)
  }

  const chips = (
    <div className="flex min-h-[24px] w-full flex-wrap items-center gap-1 overflow-hidden">
      {selectedIds.map((id) => {
        const linked = recordMap.get(id)
        const label = linked ? getRecordTitle(linked, relationFields, id.slice(0, 8)) : id.slice(0, 10)
        return (
          <span
            key={id}
            className="inline-flex max-w-full items-center gap-1 rounded-md border border-indigo-500/25 bg-indigo-500/10 px-1.5 py-0.5 text-xs font-medium text-indigo-700 dark:text-indigo-300"
          >
            <Link2 className="size-3 shrink-0" />
            <span className="truncate">{label}</span>
          </span>
        )
      })}
    </div>
  )

  if (!canEdit) return <div className="flex h-full w-full items-center px-2 py-1">{chips}</div>

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button type="button" className="flex h-full w-full items-center px-2 py-1 text-left focus:outline-none">
          {chips}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-2">
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('tablesSheets.cells.selectRelation')}
            className="h-7 pl-7 text-xs"
            autoFocus
          />
        </div>
        <div className="max-h-52 space-y-0.5 overflow-y-auto">
          {filtered.length === 0 ? (
            <p className="py-4 text-center text-xs text-muted-foreground">
              {t('tablesSheets.cells.noRelatedRecords')}
            </p>
          ) : (
            filtered.map((rec) => {
              const selected = selectedIds.includes(rec.recordId)
              const label = getRecordTitle(rec, relationFields, rec.recordId.slice(0, 8))
              return (
                <button
                  key={rec.recordId}
                  type="button"
                  onClick={() => toggle(rec.recordId)}
                  className={cn(
                    'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-muted',
                    selected && 'bg-muted/80',
                  )}
                >
                  <span className="truncate">{label}</span>
                  {selected && <Check className="size-3.5 shrink-0 text-primary" />}
                </button>
              )
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

// ── Progress Cell (Visual Bar + Tabular-Nums + Slider Popover) ───────────────

function ProgressCell({
  value,
  canEdit,
  onCommit,
}: {
  value: unknown
  canEdit: boolean
  onCommit: (v: unknown) => Promise<void> | void
}) {
  const numeric = Math.max(0, Math.min(100, Math.round(Number(value) || 0)))
  const [draft, setDraft] = useState(numeric)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    setDraft(numeric)
  }, [numeric])

  const barColor =
    numeric >= 100
      ? 'bg-emerald-500'
      : numeric >= 60
        ? 'bg-primary'
        : numeric >= 30
          ? 'bg-amber-500'
          : 'bg-slate-400'

  const content = (
    <div className="flex w-full items-center gap-2">
      <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
        <div
          className={cn('h-full rounded-full transition-all', barColor)}
          style={{ width: `${numeric}%` }}
        />
      </div>
      <span className="w-9 shrink-0 text-right tabular-nums text-xs text-muted-foreground">
        {numeric}%
      </span>
    </div>
  )

  if (!canEdit) return <div className="flex h-full w-full items-center px-2.5">{content}</div>

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next && draft !== numeric) {
          void onCommit(draft)
        }
      }}
    >
      <PopoverTrigger asChild>
        <button type="button" className="flex h-full w-full items-center px-2.5 focus:outline-none">
          {content}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-56 p-3">
        <div className="space-y-2.5">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium tabular-nums">{draft}%</span>
            <div className="flex gap-1">
              {[0, 25, 50, 75, 100].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => {
                    setDraft(preset)
                    void onCommit(preset)
                    setOpen(false)
                  }}
                  className={cn(
                    'rounded px-1.5 py-0.5 tabular-nums text-[10px] hover:bg-muted',
                    draft === preset && 'bg-primary text-primary-foreground hover:bg-primary',
                  )}
                >
                  {preset}
                </button>
              ))}
            </div>
          </div>
          <input
            type="range"
            min={0}
            max={100}
            step={5}
            value={draft}
            onChange={(e) => setDraft(Number(e.target.value))}
            onMouseUp={() => void onCommit(draft)}
            onTouchEnd={() => void onCommit(draft)}
            className="w-full accent-primary"
          />
        </div>
      </PopoverContent>
    </Popover>
  )
}

// ── Inline Text / Number / URL / Email / Phone Cell ──────────────────────────

function InlineScalarCell({
  field,
  value,
  canEdit,
  forceEdit,
  onStopEdit,
  onCommit,
}: {
  field: BitableField
  value: unknown
  canEdit: boolean
  forceEdit?: boolean
  onStopEdit?: () => void
  onCommit: (v: unknown) => Promise<void> | void
}) {
  const { t } = useTranslation('kanri')
  const [editing, setEditing] = useState(false)
  const rawStr = value === null || value === undefined ? '' : String(value)
  const [draft, setDraft] = useState(rawStr)

  useEffect(() => {
    if (forceEdit && canEdit) {
      setDraft(rawStr)
      setEditing(true)
    }
  }, [forceEdit, canEdit, rawStr])

  const commit = () => {
    setEditing(false)
    onStopEdit?.()
    if (field.type === 'number') {
      const trimmed = draft.trim()
      const next = trimmed === '' ? null : Number(trimmed)
      if (trimmed !== '' && !Number.isFinite(next)) return
      if (next !== value) void onCommit(next)
      return
    }
    if (draft !== rawStr) {
      void onCommit(draft === '' ? null : draft)
    }
  }

  if (editing && canEdit) {
    return (
      <input
        type={
          field.type === 'number'
            ? 'number'
            : field.type === 'email'
              ? 'email'
              : field.type === 'url'
                ? 'url'
                : 'text'
        }
        step={field.type === 'number' ? 'any' : undefined}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (isImeEvent(e)) return
          if (e.key === 'Enter') {
            e.preventDefault()
            commit()
          } else if (e.key === 'Escape') {
            e.preventDefault()
            setDraft(rawStr)
            setEditing(false)
            onStopEdit?.()
          }
        }}
        autoFocus
        className={cn(
          'h-full w-full bg-background px-2.5 text-sm outline-none ring-2 ring-inset ring-primary',
          field.type === 'number' && 'text-right tabular-nums',
        )}
      />
    )
  }

  const startEdit = () => {
    if (!canEdit) return
    setDraft(rawStr)
    setEditing(true)
  }

  if (field.type === 'number') {
    return (
      <div
        onDoubleClick={startEdit}
        onClick={canEdit ? startEdit : undefined}
        className={cn(
          'flex h-full w-full items-center justify-end px-2.5 tabular-nums text-sm',
          canEdit && 'cursor-text',
        )}
      >
        <span className="truncate">{formatNumberCell(value, field)}</span>
      </div>
    )
  }

  if (field.type === 'url' || field.type === 'email' || field.type === 'phone') {
    const href =
      !rawStr
        ? ''
        : field.type === 'email'
          ? `mailto:${rawStr}`
          : field.type === 'phone'
            ? `tel:${rawStr}`
            : /^https?:\/\//i.test(rawStr)
              ? rawStr
              : `https://${rawStr}`
    return (
      <div
        onDoubleClick={startEdit}
        className="group flex h-full w-full items-center justify-between gap-1.5 px-2.5 text-sm"
      >
        {rawStr ? (
          <a
            href={href}
            target={field.type === 'url' ? '_blank' : undefined}
            rel={field.type === 'url' ? 'noopener noreferrer' : undefined}
            onClick={(e) => e.stopPropagation()}
            className="truncate text-primary underline-offset-2 hover:underline"
          >
            {rawStr}
          </a>
        ) : (
          <span
            onClick={startEdit}
            className={cn('flex-1 truncate text-muted-foreground/40', canEdit && 'cursor-text')}
          >
            &nbsp;
          </span>
        )}
        {canEdit && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              startEdit()
            }}
            className="shrink-0 rounded px-1 py-0.5 text-[10px] text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100"
          >
            {t('tablesSheets.cells.editValue')}
          </button>
        )}
      </div>
    )
  }

  return (
    <div
      onDoubleClick={startEdit}
      className={cn(
        'flex h-full w-full items-center px-2.5 text-sm',
        field.primary && 'font-medium text-foreground',
        canEdit && 'cursor-text',
      )}
    >
      <span className="truncate">{rawStr}</span>
    </div>
  )
}

// ── Unified 21-Type Bitable Cell Component ───────────────────────────────────

export function BitableCell({
  field,
  record,
  canEdit,
  forceEdit,
  onStopEdit,
  usersById,
  onRegisterUsers,
  relationRecords,
  relationFields,
  onLoadRelationRecords,
  onCommit,
  onAppendSelectOption,
}: BitableCellProps) {
  const { t, i18n } = useTranslation('kanri')
  const val = getRecordFieldValue(record, field)
  const editable = canEdit && !isComputedFieldType(field.type)

  switch (field.type) {
    case 'checkbox':
      return (
        <div
          className="flex h-full w-full items-center justify-center px-2"
          onClick={(e) => {
            e.stopPropagation()
            if (editable) void onCommit(!val)
          }}
        >
          <Checkbox
            checked={Boolean(val)}
            disabled={!editable}
            onCheckedChange={(checked) => {
              if (editable) void onCommit(Boolean(checked))
            }}
            aria-label={field.name}
          />
        </div>
      )

    case 'single_select':
      return (
        <SelectCell
          field={field}
          value={val}
          multiple={false}
          canEdit={editable}
          onCommit={onCommit}
          onAppendSelectOption={onAppendSelectOption}
        />
      )

    case 'multi_select':
      return (
        <SelectCell
          field={field}
          value={val}
          multiple={true}
          canEdit={editable}
          onCommit={onCommit}
          onAppendSelectOption={onAppendSelectOption}
        />
      )

    case 'rating': {
      const maxStars = Math.max(3, Math.min(10, Number(field.config?.max ?? 5) || 5))
      const current = Math.max(0, Math.min(maxStars, Math.round(Number(val) || 0)))
      return (
        <div className="flex h-full w-full items-center gap-0.5 px-2.5">
          {Array.from({ length: maxStars }, (_, idx) => {
            const starVal = idx + 1
            const active = starVal <= current
            return (
              <button
                key={starVal}
                type="button"
                disabled={!editable}
                onClick={(e) => {
                  e.stopPropagation()
                  if (!editable) return
                  void onCommit(starVal === current ? 0 : starVal)
                }}
                className={cn(
                  'rounded p-0.5 transition-transform focus:outline-none',
                  editable && 'hover:scale-110',
                )}
                aria-label={`${starVal}/${maxStars}`}
              >
                <Star
                  className={cn(
                    'size-3.5',
                    active ? 'fill-amber-400 text-amber-400' : 'text-muted-foreground/35',
                  )}
                />
              </button>
            )
          })}
        </div>
      )
    }

    case 'progress':
      return <ProgressCell value={val} canEdit={editable} onCommit={onCommit} />

    case 'date': {
      const str = typeof val === 'string' ? val.slice(0, 10) : ''
      if (!editable) {
        return (
          <div className="flex h-full w-full items-center px-2.5 tabular-nums text-sm text-foreground">
            {str || ''}
          </div>
        )
      }
      return (
        <div className="flex h-full w-full items-center px-1.5">
          <input
            type="date"
            value={str}
            onChange={(e) => void onCommit(e.target.value || null)}
            className="h-7 w-full rounded bg-transparent px-1 tabular-nums text-xs text-foreground outline-none focus:bg-background focus:ring-1 focus:ring-primary"
          />
        </div>
      )
    }

    case 'person':
      return (
        <PersonCell
          value={val}
          canEdit={editable}
          usersById={usersById}
          onRegisterUsers={onRegisterUsers}
          onCommit={onCommit}
        />
      )

    case 'attachment':
      return <AttachmentCell value={val} canEdit={editable} onCommit={onCommit} />

    case 'relation':
      return (
        <RelationCell
          field={field}
          value={val}
          canEdit={editable}
          relationRecords={relationRecords}
          relationFields={relationFields}
          onLoadRelationRecords={onLoadRelationRecords}
          onCommit={onCommit}
        />
      )

    case 'created_at':
    case 'updated_at': {
      const iso = typeof val === 'string' ? val : field.type === 'created_at' ? record.createdAt : record.updatedAt
      return (
        <div className="flex h-full w-full items-center px-2.5 tabular-nums text-xs text-muted-foreground">
          <span className="truncate">{formatDateTime(iso, i18n.language)}</span>
        </div>
      )
    }

    case 'created_by': {
      const uid = String(val || record.createdBy || '')
      if (!uid) return <div className="h-full w-full px-2.5" />
      const card = usersById[uid]
      const name = getUserDisplayName(uid, usersById)
      return (
        <div className="flex h-full w-full items-center px-2.5">
          <span className="inline-flex max-w-full items-center gap-1 rounded-full bg-muted/70 px-1.5 py-0.5 text-xs text-muted-foreground">
            <Avatar className="size-4">
              {card?.avatar && <AvatarImage src={card.avatar} alt={name} />}
              <AvatarFallback className="text-[9px]">{userInitials(name)}</AvatarFallback>
            </Avatar>
            <span className="truncate">{name}</span>
          </span>
        </div>
      )
    }

    case 'auto_number':
      return (
        <div className="flex h-full w-full items-center justify-end px-2.5 font-mono tabular-nums text-xs text-muted-foreground">
          {val !== undefined && val !== null ? `#${val}` : ''}
        </div>
      )

    case 'formula':
    case 'rollup':
    case 'lookup': {
      if (val && typeof val === 'object' && !Array.isArray(val) && 'redacted' in val) {
        const count = Number((val as { count?: number }).count ?? 0)
        return (
          <div className="flex h-full w-full items-center px-2.5 text-xs italic text-muted-foreground">
            {t('tablesSheets.cells.redactedCount', { count })}
          </div>
        )
      }
      if (Array.isArray(val)) {
        return (
          <div className="flex h-full w-full flex-wrap items-center gap-1 overflow-hidden px-2 py-1">
            {val.slice(0, 4).map((item, idx) => (
              <span
                key={idx}
                className="inline-flex max-w-[140px] truncate rounded bg-muted px-1.5 py-0.5 text-xs text-foreground"
              >
                {String(item ?? '')}
              </span>
            ))}
            {val.length > 4 && (
              <span className="tabular-nums text-[10px] text-muted-foreground">+{val.length - 4}</span>
            )}
          </div>
        )
      }
      const isNum = typeof val === 'number' && Number.isFinite(val)
      return (
        <div
          className={cn(
            'flex h-full w-full items-center px-2.5 text-sm text-foreground/90',
            isNum && 'justify-end font-mono tabular-nums',
          )}
        >
          <span className="truncate">
            {val === null || val === undefined
              ? ''
              : isNum
                ? Number.isInteger(val)
                  ? val.toLocaleString()
                  : val.toLocaleString(undefined, { maximumFractionDigits: 4 })
                : String(val)}
          </span>
        </div>
      )
    }

    default:
      return (
        <InlineScalarCell
          field={field}
          value={val}
          canEdit={editable}
          forceEdit={forceEdit}
          onStopEdit={onStopEdit}
          onCommit={onCommit}
        />
      )
  }
}
