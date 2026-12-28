'use client'

import './i18n'
import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  AlertCircle,
  Calendar,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Loader2,
  Plus,
  Save,
  SlidersHorizontal,
  Tag,
  User,
  X,
} from 'lucide-react'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { formatDateTime } from '@/lib/utils'
import { getSpacePropertySchema, markNodeReviewed, patchNodeMetadata } from './api'
import { EmployeePicker } from './EmployeePicker'
import { useResolvedUsers } from './userCache'
import type {
  DirectoryUserCard,
  DocLifecycleStatus,
  ExtendedSpaceNode,
  PropertyFieldDef,
  SpaceNode,
} from './types'

const LIFECYCLE_OPTIONS: DocLifecycleStatus[] = ['draft', 'in_review', 'published', 'archived']

function normalizeLifecycle(raw?: string): DocLifecycleStatus {
  if (raw === 'in_review' || raw === 'published' || raw === 'archived') return raw
  return 'draft'
}

function lifecyclePillClass(status: string): string {
  switch (status) {
    case 'published':
      return 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
    case 'in_review':
      return 'bg-blue-500/15 text-blue-700 dark:text-blue-300'
    case 'archived':
      return 'bg-muted text-muted-foreground'
    default:
      return 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
  }
}

function formatDateInputValue(iso?: string | null): string {
  if (!iso) return ''
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return ''
  return new Date(ms).toISOString().slice(0, 10)
}

function dateInputToRfc3339(dateStr: string): string | null {
  const trimmed = dateStr.trim()
  if (!trimmed) return null
  if (!/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) return null
  return `${trimmed}T00:00:00Z`
}

function isReviewOverdue(iso?: string | null): boolean {
  if (!iso) return false
  const ms = Date.parse(iso)
  return Number.isFinite(ms) && ms < Date.now()
}

function isReviewDueSoon(iso?: string | null, withinDays = 7): boolean {
  if (!iso) return false
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return false
  const now = Date.now()
  return ms >= now && ms <= now + withinDays * 86_400_000
}

function coercePropertyValue(field: PropertyFieldDef, raw: unknown): unknown {
  if (raw === undefined || raw === null || raw === '') return undefined
  switch (field.type) {
    case 'number': {
      const n = Number(raw)
      return Number.isFinite(n) ? n : undefined
    }
    case 'boolean':
      return Boolean(raw)
    case 'multi_enum':
      return Array.isArray(raw) ? raw.map(String).filter(Boolean) : [String(raw)]
    default:
      return String(raw)
  }
}

export interface DocumentMetadataBarProps {
  spaceId: string
  node: SpaceNode
  canEdit: boolean
  onNodeUpdated?: (updated: SpaceNode) => void
}

export function DocumentMetadataBar({
  spaceId,
  node,
  canEdit,
  onNodeUpdated,
}: DocumentMetadataBarProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const extNode = node as ExtendedSpaceNode

  const [expanded, setExpanded] = useState(false)
  const [lifecycle, setLifecycle] = useState<DocLifecycleStatus>(() =>
    normalizeLifecycle(extNode.lifecycleStatus),
  )
  const [ownerId, setOwnerId] = useState<string>(extNode.ownerAccountId || '')
  const [effectiveDate, setEffectiveDate] = useState<string>(() =>
    formatDateInputValue(extNode.effectiveAt),
  )
  const [reviewCycleDays, setReviewCycleDays] = useState<string>(() =>
    extNode.reviewCycleDays ? String(extNode.reviewCycleDays) : '',
  )
  const [tags, setTags] = useState<string[]>(() => extNode.tags ?? [])
  const [tagInput, setTagInput] = useState('')
  const [addingTag, setAddingTag] = useState(false)
  const [customProps, setCustomProps] = useState<Record<string, unknown>>(() => ({
    ...(extNode.customProperties ?? {}),
  }))
  const [saving, setSaving] = useState(false)
  const [reviewing, setReviewing] = useState(false)

  const schemaQ = useQuery({
    queryKey: ['space-property-schema', spaceId],
    queryFn: ({ signal }) => getSpacePropertySchema(spaceId, signal),
    enabled: Boolean(spaceId),
    staleTime: 60_000,
    retry: false,
  })

  const schemaFields: PropertyFieldDef[] = useMemo(
    () => schemaQ.data?.fields ?? [],
    [schemaQ.data?.fields],
  )

  useEffect(() => {
    setLifecycle(normalizeLifecycle(extNode.lifecycleStatus))
    setOwnerId(extNode.ownerAccountId || '')
    setEffectiveDate(formatDateInputValue(extNode.effectiveAt))
    setReviewCycleDays(extNode.reviewCycleDays ? String(extNode.reviewCycleDays) : '')
    setTags(extNode.tags ?? [])
    setCustomProps({ ...(extNode.customProperties ?? {}) })
  }, [
    extNode.nodeId,
    extNode.lifecycleStatus,
    extNode.ownerAccountId,
    extNode.effectiveAt,
    extNode.reviewCycleDays,
    extNode.tags,
    extNode.customProperties,
  ])

  const userIdsToResolve = useMemo(() => {
    const ids: Array<string | undefined> = [
      extNode.ownerAccountId,
      extNode.lastReviewedBy,
      ownerId || undefined,
    ]
    for (const f of schemaFields) {
      if (f.type === 'user' && typeof customProps[f.key] === 'string') {
        ids.push(customProps[f.key] as string)
      }
    }
    return ids
  }, [extNode.ownerAccountId, extNode.lastReviewedBy, ownerId, schemaFields, customProps])

  const { getUser } = useResolvedUsers(userIdsToResolve)

  const ownerUser: DirectoryUserCard | null = ownerId
    ? (getUser(ownerId) ?? { accountId: ownerId, uid: 0, username: ownerId.slice(0, 8) })
    : null

  const overdue = isReviewOverdue(extNode.nextReviewAt)
  const dueSoon = isReviewDueSoon(extNode.nextReviewAt, 7)

  const propagateUpdate = (updated: ExtendedSpaceNode) => {
    void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] })
    onNodeUpdated?.(updated)
  }

  const handleQuickLifecycleChange = async (nextStatus: DocLifecycleStatus) => {
    setLifecycle(nextStatus)
    setSaving(true)
    try {
      const updated = await patchNodeMetadata(spaceId, node.nodeId, {
        lifecycleStatus: nextStatus,
      })
      propagateUpdate(updated)
      toast.success(t('metadata.savedToast'))
    } catch (err) {
      setLifecycle(normalizeLifecycle(extNode.lifecycleStatus))
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const handleMarkReviewed = async () => {
    setReviewing(true)
    try {
      const updated = await markNodeReviewed(spaceId, node.nodeId)
      propagateUpdate(updated)
      void queryClient.invalidateQueries({ queryKey: ['my-reviews-due'] })
      toast.success(t('metadata.reviewedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setReviewing(false)
    }
  }

  const persistTags = async (nextTags: string[]) => {
    setTags(nextTags)
    setSaving(true)
    try {
      const updated = await patchNodeMetadata(spaceId, node.nodeId, { tags: nextTags })
      propagateUpdate(updated)
      toast.success(t('viewer.tagsSaved'))
    } catch (err) {
      setTags(extNode.tags ?? [])
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const handleAddTag = () => {
    const clean = tagInput.trim()
    if (!clean) {
      setAddingTag(false)
      return
    }
    if (!tags.includes(clean)) {
      void persistTags([...tags, clean])
    }
    setTagInput('')
    setAddingTag(false)
  }

  const handleSaveDetails = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const parsedDays = reviewCycleDays.trim()
        ? Math.max(0, Number.parseInt(reviewCycleDays, 10) || 0)
        : 0
      const cleanedProps: Record<string, unknown> = {}
      for (const field of schemaFields) {
        const coerced = coercePropertyValue(field, customProps[field.key])
        if (coerced !== undefined) {
          cleanedProps[field.key] = coerced
        }
      }
      for (const [k, v] of Object.entries(customProps)) {
        if (
          !(k in cleanedProps) &&
          !schemaFields.some((f) => f.key === k) &&
          v !== undefined &&
          v !== ''
        ) {
          cleanedProps[k] = v
        }
      }
      const updated = await patchNodeMetadata(spaceId, node.nodeId, {
        lifecycleStatus: lifecycle,
        ownerAccountId: ownerId,
        effectiveAt: dateInputToRfc3339(effectiveDate),
        reviewCycleDays: parsedDays,
        tags,
        customProperties: cleanedProps,
      })
      propagateUpdate(updated)
      void queryClient.invalidateQueries({ queryKey: ['my-reviews-due'] })
      toast.success(t('metadata.savedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const setProp = (key: string, val: unknown) => {
    setCustomProps((prev) => ({ ...prev, [key]: val }))
  }

  const filledPropsCount = Object.values(customProps).filter(
    (v) => v !== undefined && v !== null && v !== '' && !(Array.isArray(v) && v.length === 0),
  ).length

  const renderSchemaField = (field: PropertyFieldDef) => {
    const val = customProps[field.key]
    const disabled = !canEdit || saving

    if (field.type === 'boolean') {
      return (
        <div
          key={field.key}
          className="flex items-center justify-between rounded-md border bg-background px-2.5 py-1.5"
        >
          <span className="text-xs">{field.label}</span>
          <Switch
            checked={Boolean(val)}
            disabled={disabled}
            onCheckedChange={(checked) => setProp(field.key, checked)}
            aria-label={field.label}
          />
        </div>
      )
    }

    if (field.type === 'select' || field.type === 'enum') {
      return (
        <div key={field.key} className="space-y-1">
          <Label className="text-[11px]">{field.label}</Label>
          <select
            value={typeof val === 'string' ? val : ''}
            disabled={disabled}
            onChange={(e) => setProp(field.key, e.target.value)}
            className="h-8 w-full rounded-md border border-input bg-background px-2 text-xs disabled:opacity-60"
            aria-label={field.label}
          >
            <option value="">—</option>
            {(field.options ?? []).map((opt) => (
              <option key={opt} value={opt}>
                {opt}
              </option>
            ))}
          </select>
        </div>
      )
    }

    if (field.type === 'multi_enum') {
      const selectedList = Array.isArray(val) ? val.map(String) : []
      return (
        <div key={field.key} className="space-y-1">
          <Label className="text-[11px]">{field.label}</Label>
          <div className="flex flex-wrap gap-1 rounded-md border bg-background p-1.5">
            {(field.options ?? []).map((opt) => {
              const active = selectedList.includes(opt)
              return (
                <button
                  key={opt}
                  type="button"
                  disabled={disabled}
                  onClick={() => {
                    const next = active
                      ? selectedList.filter((x) => x !== opt)
                      : [...selectedList, opt]
                    setProp(field.key, next)
                  }}
                  className={`rounded-full px-2 py-0.5 text-[11px] transition-colors ${
                    active
                      ? 'bg-primary text-primary-foreground'
                      : 'bg-muted text-muted-foreground hover:bg-muted/80'
                  }`}
                >
                  {opt}
                </button>
              )
            })}
          </div>
        </div>
      )
    }

    if (field.type === 'user') {
      const uid = typeof val === 'string' ? val : ''
      const card: DirectoryUserCard | null = uid
        ? (getUser(uid) ?? { accountId: uid, uid: 0, username: uid.slice(0, 8) })
        : null
      return (
        <div key={field.key} className="space-y-1">
          <Label className="text-[11px]">{field.label}</Label>
          {canEdit ? (
            <EmployeePicker
              value={card}
              onChange={(picked) => setProp(field.key, picked?.accountId ?? '')}
            />
          ) : (
            <p className="rounded-md border bg-background px-2.5 py-1.5 text-xs">
              {card ? card.nickname || card.username : '—'}
            </p>
          )}
        </div>
      )
    }

    return (
      <div key={field.key} className="space-y-1">
        <Label className="text-[11px]">{field.label}</Label>
        <Input
          type={field.type === 'number' ? 'number' : field.type === 'date' ? 'date' : 'text'}
          value={
            field.type === 'date'
              ? formatDateInputValue(typeof val === 'string' ? val : '')
              : val !== undefined && val !== null
                ? String(val)
                : ''
          }
          disabled={disabled}
          onChange={(e) => setProp(field.key, e.target.value)}
          className="h-8 text-xs"
        />
      </div>
    )
  }

  return (
    <div
      className="rounded-xl border border-border/80 bg-card/60 text-xs"
      data-testid="document-metadata-bar"
    >
      {/* Compact summary strip */}
      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
        <div className="flex flex-wrap items-center gap-2">
          {/* Lifecycle */}
          {canEdit ? (
            <select
              value={lifecycle}
              disabled={saving}
              onChange={(e) => void handleQuickLifecycleChange(e.target.value as DocLifecycleStatus)}
              className={`h-6 cursor-pointer rounded-full border-0 px-2.5 text-[11px] font-medium outline-none ${lifecyclePillClass(lifecycle)}`}
              aria-label={t('metadata.lifecycleLabel')}
              data-testid="metadata-lifecycle-select"
            >
              {LIFECYCLE_OPTIONS.map((st) => (
                <option key={st} value={st} className="bg-background text-foreground">
                  {t(`metadata.lifecycle.${st}`)}
                </option>
              ))}
            </select>
          ) : (
            <span
              className={`inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium ${lifecyclePillClass(lifecycle)}`}
              data-testid="metadata-lifecycle-badge"
            >
              {t(`metadata.lifecycle.${lifecycle}`)}
            </span>
          )}

          {/* Owner */}
          <span className="inline-flex items-center gap-1 text-muted-foreground">
            {ownerUser ? (
              <>
                <Avatar className="size-4">
                  {ownerUser.avatar && (
                    <AvatarImage
                      src={resolveApiUrl(ownerUser.avatar)}
                      alt={ownerUser.nickname || ownerUser.username}
                    />
                  )}
                  <AvatarFallback className="text-[9px]">
                    {(ownerUser.nickname || ownerUser.username)[0]?.toUpperCase()}
                  </AvatarFallback>
                </Avatar>
                <span className="font-medium text-foreground">
                  {ownerUser.nickname || ownerUser.username}
                </span>
              </>
            ) : (
              <>
                <User className="size-3" />
                <span>{t('metadata.noOwner')}</span>
              </>
            )}
          </span>

          {/* Next review */}
          {extNode.nextReviewAt && (
            <span
              className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] ${
                overdue
                  ? 'bg-red-500/15 font-medium text-red-700 dark:text-red-300'
                  : dueSoon
                    ? 'bg-amber-500/15 font-medium text-amber-800 dark:text-amber-300'
                    : 'bg-muted text-muted-foreground'
              }`}
              data-testid="metadata-review-due-badge"
            >
              {overdue ? <AlertCircle className="size-3" /> : <Clock className="size-3" />}
              <span>
                {overdue
                  ? t('metadata.reviewOverdue', {
                      date: formatDateInputValue(extNode.nextReviewAt),
                    })
                  : t('metadata.nextReview', {
                      date: formatDateInputValue(extNode.nextReviewAt),
                    })}
              </span>
            </span>
          )}

          {/* Effective date */}
          {extNode.effectiveAt && (
            <span className="hidden items-center gap-1 text-muted-foreground sm:inline-flex">
              <Calendar className="size-3" />
              <span>
                {t('metadata.effectiveDateShort', {
                  date: formatDateInputValue(extNode.effectiveAt),
                })}
              </span>
            </span>
          )}

          {/* Inline Tags */}
          <div className="flex flex-wrap items-center gap-1">
            {tags.map((tg) => (
              <span
                key={tg}
                className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[11px] text-secondary-foreground"
              >
                <Tag className="size-2.5 opacity-70" />
                <span>{tg}</span>
                {canEdit && (
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => void persistTags(tags.filter((x) => x !== tg))}
                    className="rounded-full p-0.5 hover:bg-muted-foreground/20"
                    aria-label={t('common.remove')}
                  >
                    <X className="size-2.5" />
                  </button>
                )}
              </span>
            ))}
            {canEdit &&
              (addingTag ? (
                <Input
                  value={tagInput}
                  onChange={(e) => setTagInput(e.target.value)}
                  onBlur={handleAddTag}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      handleAddTag()
                    } else if (e.key === 'Escape') {
                      setTagInput('')
                      setAddingTag(false)
                    }
                  }}
                  placeholder={t('collabShell.tagInputPlaceholder')}
                  className="h-6 w-32 px-2 text-[11px]"
                  autoFocus
                />
              ) : (
                <button
                  type="button"
                  onClick={() => setAddingTag(true)}
                  className="inline-flex h-5 items-center gap-0.5 rounded-full border border-dashed border-border px-2 text-[11px] text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
                  data-testid="metadata-add-tag-btn"
                >
                  <Plus className="size-2.5" />
                  <span>{t('collabShell.addTag')}</span>
                </button>
              ))}
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {canEdit && (extNode.reviewCycleDays || extNode.nextReviewAt || expanded) && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={reviewing}
              onClick={() => void handleMarkReviewed()}
              className="h-6 gap-1 px-2 text-[11px]"
              data-testid="metadata-mark-reviewed-btn"
            >
              {reviewing ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <CheckCircle2 className="size-3 text-emerald-600" />
              )}
              <span>{t('metadata.markReviewed')}</span>
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setExpanded((v) => !v)}
            className="h-6 gap-1 px-2 text-[11px] text-muted-foreground"
            data-testid="metadata-expand-btn"
          >
            <SlidersHorizontal className="size-3" />
            <span>
              {expanded ? t('collabShell.collapseMetadata') : t('collabShell.expandMetadata')}
              {filledPropsCount > 0 && !expanded ? ` (${filledPropsCount})` : ''}
            </span>
            {expanded ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}
          </Button>
        </div>
      </div>

      {/* Collapsible Full Metadata & Custom Properties Form */}
      {expanded && (
        <form
          onSubmit={(e) => void handleSaveDetails(e)}
          className="space-y-4 border-t border-border/70 bg-muted/20 p-3.5"
        >
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label className="text-[11px]">{t('metadata.ownerLabel')}</Label>
              {canEdit ? (
                <EmployeePicker
                  value={ownerUser}
                  onChange={(picked) => setOwnerId(picked?.accountId ?? '')}
                />
              ) : (
                <p className="rounded-md border bg-background px-2.5 py-2 text-xs">
                  {ownerUser ? ownerUser.nickname || ownerUser.username : t('metadata.noOwner')}
                </p>
              )}
            </div>

            <div className="space-y-1">
              <Label htmlFor="meta-effective-date" className="text-[11px]">
                {t('metadata.effectiveDateLabel')}
              </Label>
              <Input
                id="meta-effective-date"
                type="date"
                disabled={!canEdit || saving}
                value={effectiveDate}
                onChange={(e) => setEffectiveDate(e.target.value)}
                className="h-9 text-xs"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="meta-review-cycle" className="text-[11px]">
                {t('metadata.reviewCycleLabel')}
              </Label>
              <Input
                id="meta-review-cycle"
                type="number"
                min={0}
                max={3650}
                disabled={!canEdit || saving}
                value={reviewCycleDays}
                onChange={(e) => setReviewCycleDays(e.target.value)}
                placeholder="90"
                className="h-9 text-xs tabular-nums"
              />
            </div>
          </div>

          {schemaFields.length > 0 && (
            <div className="space-y-2 border-t border-border/60 pt-3">
              <p className="text-[11px] font-semibold text-muted-foreground">
                {t('collabShell.customPropertiesCount', { count: schemaFields.length })}
              </p>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {schemaFields.map(renderSchemaField)}
              </div>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2.5">
            <span className="text-[11px] text-muted-foreground">
              {extNode.lastReviewedAt
                ? `${t('metadata.lastReviewedLabel')}: ${formatDateTime(extNode.lastReviewedAt, i18n.language)}`
                : ''}
            </span>
            {canEdit && (
              <Button
                type="submit"
                size="sm"
                disabled={saving}
                className="h-7 gap-1.5 text-xs"
                data-testid="metadata-save-btn"
              >
                {saving ? (
                  <Loader2 className="size-3 animate-spin" />
                ) : (
                  <Save className="size-3" />
                )}
                <span>{t('common.save')}</span>
              </Button>
            )}
          </div>
        </form>
      )}
    </div>
  )
}
