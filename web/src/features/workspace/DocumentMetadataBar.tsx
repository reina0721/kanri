import { EmployeePicker } from '@/components/EmployeePicker'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type {
  DirectoryUserCard,
  LifecycleStatus,
  PropertyFieldDef,
  SpaceNode,
} from '@kanri/contracts-sdk'
import { formatDateTime } from '@/lib/dateLocale'
import { useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircle,
  Calendar,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Loader2,
  Save,
  SlidersHorizontal,
  User,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  coercePropertyValue,
  dateInputToRfc3339,
  formatDateInputValue,
  isReviewDueSoon,
  isReviewOverdue,
} from './metadataUtils'

const LIFECYCLE_OPTIONS: LifecycleStatus[] = [
  'draft',
  'in_review',
  'published',
  'archived',
]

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

interface DocumentMetadataBarProps {
  spaceId: string
  node: SpaceNode
  canEdit: boolean
  onNodeUpdated: (updated: SpaceNode) => void
}

export function DocumentMetadataBar({
  spaceId,
  node,
  canEdit,
  onNodeUpdated,
}: DocumentMetadataBarProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const [expanded, setExpanded] = useState(false)
  const [lifecycle, setLifecycle] = useState<LifecycleStatus>(
    (node.lifecycleStatus as LifecycleStatus) || 'draft',
  )
  const [ownerId, setOwnerId] = useState<string>(node.ownerAccountId || '')
  const [effectiveDate, setEffectiveDate] = useState<string>(
    formatDateInputValue(node.effectiveAt),
  )
  const [reviewCycleDays, setReviewCycleDays] = useState<string>(
    node.reviewCycleDays ? String(node.reviewCycleDays) : '',
  )
  const [customProps, setCustomProps] = useState<Record<string, unknown>>(
    () => ({ ...(node.customProperties ?? {}) }),
  )
  const [saving, setSaving] = useState(false)
  const [reviewing, setReviewing] = useState(false)

  const schemaQ = useQuery({
    queryKey: ['space-property-schema', spaceId],
    queryFn: ({ signal }) => nodesAPI.getSpacePropertySchema(spaceId, signal),
    enabled: Boolean(spaceId),
    staleTime: 60_000,
    retry: false,
  })

  const schemaFields: PropertyFieldDef[] = useMemo(
    () => schemaQ.data?.fields ?? [],
    [schemaQ.data?.fields],
  )

  useEffect(() => {
    setLifecycle((node.lifecycleStatus as LifecycleStatus) || 'draft')
    setOwnerId(node.ownerAccountId || '')
    setEffectiveDate(formatDateInputValue(node.effectiveAt))
    setReviewCycleDays(node.reviewCycleDays ? String(node.reviewCycleDays) : '')
    setCustomProps({ ...(node.customProperties ?? {}) })
  }, [
    node.nodeId,
    node.lifecycleStatus,
    node.ownerAccountId,
    node.effectiveAt,
    node.reviewCycleDays,
    node.customProperties,
  ])

  useEffect(() => {
    const ids: Array<string | undefined> = [
      node.ownerAccountId,
      node.lastReviewedBy,
      ownerId || undefined,
    ]
    for (const f of schemaFields) {
      if (f.type === 'user' && typeof customProps[f.key] === 'string') {
        ids.push(customProps[f.key] as string)
      }
    }
    void resolveIds(ids)
  }, [node.ownerAccountId, node.lastReviewedBy, ownerId, schemaFields, customProps, resolveIds])

  const ownerUser: DirectoryUserCard | null = ownerId
    ? (usersById[ownerId] ?? {
        accountId: ownerId,
        uid: 0,
        username: ownerId.slice(0, 8),
      })
    : null

  const overdue = isReviewOverdue(node.nextReviewAt)
  const dueSoon = isReviewDueSoon(node.nextReviewAt, 7)

  const handleQuickLifecycleChange = async (nextStatus: LifecycleStatus) => {
    setLifecycle(nextStatus)
    setSaving(true)
    try {
      const updated = await nodesAPI.updateNode(spaceId, node.nodeId, {
        lifecycleStatus: nextStatus,
      })
      upsertNode(updated)
      onNodeUpdated(updated)
      toast.success(t('metadata.savedToast'))
    } catch (err) {
      setLifecycle((node.lifecycleStatus as LifecycleStatus) || 'draft')
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const handleMarkReviewed = async () => {
    setReviewing(true)
    try {
      const updated = await nodesAPI.markNodeReviewed(spaceId, node.nodeId)
      upsertNode(updated)
      onNodeUpdated(updated)
      void queryClient.invalidateQueries({ queryKey: ['my-reviews-due'] })
      toast.success(t('metadata.reviewedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setReviewing(false)
    }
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
      // Preserve any custom properties outside schema
      for (const [k, v] of Object.entries(customProps)) {
        if (!(k in cleanedProps) && !schemaFields.some((f) => f.key === k) && v !== undefined && v !== '') {
          cleanedProps[k] = v
        }
      }
      const updated = await nodesAPI.updateNode(spaceId, node.nodeId, {
        lifecycleStatus: lifecycle,
        ownerAccountId: ownerId,
        effectiveAt: dateInputToRfc3339(effectiveDate),
        reviewCycleDays: parsedDays,
        customProperties: cleanedProps,
      })
      upsertNode(updated)
      onNodeUpdated(updated)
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
        <div className="flex items-center justify-between rounded-md border bg-background px-2.5 py-1.5">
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
        <div className="space-y-1">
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
        <div className="space-y-1">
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
        ? (usersById[uid] ?? { accountId: uid, uid: 0, username: uid.slice(0, 8) })
        : null
      return (
        <div className="space-y-1">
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
      <div className="space-y-1">
        <Label className="text-[11px]">{field.label}</Label>
        <Input
          type={
            field.type === 'number'
              ? 'number'
              : field.type === 'date'
                ? 'date'
                : 'text'
          }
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
      className="rounded-xl border bg-card/50 text-xs"
      data-testid="document-metadata-bar"
    >
      {/* Compact summary strip */}
      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
        <div className="flex flex-wrap items-center gap-2">
          {/* Lifecycle Status */}
          {canEdit ? (
            <select
              value={lifecycle}
              disabled={saving}
              onChange={(e) =>
                void handleQuickLifecycleChange(e.target.value as LifecycleStatus)
              }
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
                <Avatar className="h-4 w-4">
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

          {/* Next Review Due */}
          {node.nextReviewAt && (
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
              {overdue ? (
                <AlertCircle className="size-3" />
              ) : (
                <Clock className="size-3" />
              )}
              <span>
                {overdue
                  ? t('metadata.reviewOverdue', {
                      date: formatDateInputValue(node.nextReviewAt),
                    })
                  : t('metadata.nextReview', {
                      date: formatDateInputValue(node.nextReviewAt),
                    })}
              </span>
            </span>
          )}

          {node.effectiveAt && (
            <span className="hidden items-center gap-1 text-muted-foreground sm:inline-flex">
              <Calendar className="size-3" />
              <span>
                {t('metadata.effectiveDateShort', {
                  date: formatDateInputValue(node.effectiveAt),
                })}
              </span>
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {canEdit && (node.reviewCycleDays || node.nextReviewAt || expanded) && (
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
              {t('metadata.propertiesToggle', {
                count: filledPropsCount || schemaFields.length,
              })}
            </span>
            {expanded ? (
              <ChevronDown className="size-3" />
            ) : (
              <ChevronRight className="size-3" />
            )}
          </Button>
        </div>
      </div>

      {/* Expanded governance & custom properties panel */}
      {expanded && (
        <form
          onSubmit={(e) => void handleSaveDetails(e)}
          className="space-y-4 border-t bg-muted/15 px-3.5 py-3"
          data-testid="metadata-expanded-form"
        >
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label className="text-[11px]">{t('metadata.ownerLabel')}</Label>
              {canEdit ? (
                <EmployeePicker
                  value={ownerUser}
                  onChange={(picked) => setOwnerId(picked?.accountId ?? '')}
                  placeholder={t('metadata.ownerPlaceholder')}
                  testId="metadata-owner-picker"
                />
              ) : (
                <p className="rounded-md border bg-background px-2.5 py-1.5 text-xs">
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
                value={effectiveDate}
                disabled={!canEdit || saving}
                onChange={(e) => setEffectiveDate(e.target.value)}
                className="h-9 text-xs"
                data-testid="metadata-effective-date"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="meta-review-cycle" className="text-[11px]">
                {t('metadata.reviewCycleDaysLabel')}
              </Label>
              <Input
                id="meta-review-cycle"
                type="number"
                min={0}
                max={3650}
                value={reviewCycleDays}
                disabled={!canEdit || saving}
                onChange={(e) => setReviewCycleDays(e.target.value)}
                placeholder="90"
                className="h-9 text-xs"
                data-testid="metadata-review-cycle"
              />
            </div>
          </div>

          {node.lastReviewedAt && (
            <p className="text-[11px] text-muted-foreground">
              {t('metadata.lastReviewedInfo', {
                time: formatDateTime(node.lastReviewedAt, i18n.language),
                reviewer:
                  (node.lastReviewedBy &&
                    (usersById[node.lastReviewedBy]?.nickname ||
                      usersById[node.lastReviewedBy]?.username)) ||
                  '—',
              })}
            </p>
          )}

          {schemaFields.length > 0 && (
            <div className="space-y-2 border-t pt-3">
              <p className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                {t('metadata.customPropertiesTitle')}
              </p>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {schemaFields.map((field) => (
                  <div key={field.key}>{renderSchemaField(field)}</div>
                ))}
              </div>
            </div>
          )}

          {canEdit && (
            <div className="flex justify-end gap-2 pt-1">
              <Button
                type="submit"
                size="sm"
                disabled={saving}
                className="h-7 gap-1.5 text-xs"
                data-testid="metadata-save-btn"
              >
                {saving ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Save className="size-3.5" />
                )}
                <span>{t('metadata.saveMetadata')}</span>
              </Button>
            </div>
          )}
        </form>
      )}
    </div>
  )
}
