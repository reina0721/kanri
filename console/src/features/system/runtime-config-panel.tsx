import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Check,
  ChevronLeft,
  ChevronRight,
  Code2,
  Eye,
  EyeOff,
  History,
  Loader2,
  Mail,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  Send,
  ShieldAlert,
  SlidersHorizontal,
  Undo2,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { publicSiteConfigQuery } from '@/lib/site-config'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import type { DiagnosticsSection } from './diagnostics-panel'
import { OfficePreviewPolicyCard } from './office-preview-policy-card'

const OFFICE_PREVIEW_CARD_FIELDS = new Set([
  'disabledFormats',
  'conversionStrategy',
  'gotenbergApiVersion',
  'maxSourceSizeMb',
  'maxConcurrentConversions',
  'gotenbergImageMaxDpi',
  'gotenbergImageQuality',
  'libreofficeBinPath',
  'failoverToBuiltin',
  'gotenbergLandscapeSpreadsheets',
  'gotenbergSinglePageSheets',
  'gotenbergNativeBookmarks',
  'officeClientViewerMode',
  'officeClientMaxFileMb',
  'officeClientPrefer',
  'watermarkDeliveryMode',
  'rasterizerDriver',
  'secureRasterMode',
  'secureRasterFallbackPolicy',
  'emailBlockRemoteImages',
  'defaultSpreadsheetView',
  'defaultPresentationView',
  'spreadsheetMaxRowsPerSheet',
  'spreadsheetPageSize',
  'hideHiddenSheetsOnPreviewOnly',
  'hideFormulasOnPreviewOnly',
])

const NS_GROUP_ORDER = [
  'site',
  'security',
  'identity',
  'library',
  'collab',
  'storage',
  'mail',
  'search',
  'preview',
  'ai',
  'realtime',
  'notifications',
  'push',
  'sync',
  'audit',
  'integrations',
  'system',
  'other',
] as const

function namespaceGroupKey(ns: string): string {
  const prefix = ns.split('.')[0] || 'other'
  if (prefix === 'pats' || prefix === 'access') return 'security'
  if (prefix === 'accounts' || prefix === 'invitations' || prefix === 'org') return 'identity'
  if (prefix === 'auditquery') return 'audit'
  if ((NS_GROUP_ORDER as readonly string[]).includes(prefix)) return prefix
  return 'other'
}

function isMultilineSecretKey(key: string): boolean {
  return /(p8|pem|cert|privatekey|serviceaccountjson|json)$/i.test(key)
}

function valuesEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true
  try {
    return JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
  } catch {
    return false
  }
}

function EnumStringListEditor({
  fieldKey,
  options,
  items,
  onChange,
  resolveLabel,
  summaryLabel,
  orderHintLabel,
  emptyLabel,
  moveUpLabel,
  moveDownLabel,
}: {
  fieldKey: string
  options: string[]
  items: string[]
  onChange: (next: string[]) => void
  resolveLabel: (option: string) => string
  summaryLabel: string
  orderHintLabel: string
  emptyLabel: string
  moveUpLabel: string
  moveDownLabel: string
}) {
  const selectedSet = new Set(items)

  const toggleOption = (opt: string) => {
    if (selectedSet.has(opt)) {
      onChange(items.filter((x) => x !== opt))
    } else {
      onChange([...items, opt])
    }
  }

  const moveItem = (index: number, delta: -1 | 1) => {
    const target = index + delta
    if (target < 0 || target >= items.length) return
    const next = [...items]
    const [moved] = next.splice(index, 1)
    next.splice(target, 0, moved)
    onChange(next)
  }

  return (
    <div className='space-y-2.5 rounded-lg border bg-muted/15 p-3' data-testid={`rc-enum-list-${fieldKey}`}>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap gap-1.5'>
          {options.map((opt) => {
            const selected = selectedSet.has(opt)
            const optLabel = resolveLabel(opt)
            return (
              <button
                key={opt}
                type='button'
                aria-pressed={selected}
                onClick={() => toggleOption(opt)}
                data-testid={`rc-chip-${fieldKey}-${opt}`}
                className={`inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors ${
                  selected
                    ? 'border-primary bg-primary/10 text-primary shadow-2xs'
                    : 'border-border bg-background text-muted-foreground hover:bg-muted/60 hover:text-foreground'
                }`}
              >
                <span
                  className={`inline-flex size-3.5 items-center justify-center rounded-xs border ${
                    selected
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-muted-foreground/40'
                  }`}
                >
                  {selected && <Check className='size-2.5' />}
                </span>
                <span>{optLabel}</span>
              </button>
            )
          })}
        </div>
        <Badge variant='outline' className='font-mono text-[10px] tabular-nums'>
          {summaryLabel}
        </Badge>
      </div>

      {items.length === 0 ? (
        <p className='rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground'>
          {emptyLabel}
        </p>
      ) : (
        <div className='space-y-1.5'>
          <p className='text-[11px] font-medium text-muted-foreground'>{orderHintLabel}</p>
          <div className='space-y-1'>
            {items.map((item, idx) => (
              <div
                key={item}
                data-testid={`rc-order-item-${fieldKey}-${item}`}
                className='flex items-center justify-between gap-2 rounded-md border bg-background px-2.5 py-1.5 text-xs'
              >
                <div className='flex min-w-0 items-center gap-2'>
                  <span className='inline-flex size-5 shrink-0 items-center justify-center rounded bg-muted font-mono text-[10px] font-semibold text-muted-foreground tabular-nums'>
                    {idx + 1}
                  </span>
                  <span className='truncate font-medium'>{resolveLabel(item)}</span>
                  <span className='hidden font-mono text-[10px] text-muted-foreground sm:inline'>
                    {item}
                  </span>
                </div>
                <div className='flex shrink-0 items-center gap-0.5'>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='size-6'
                    disabled={idx === 0}
                    onClick={() => moveItem(idx, -1)}
                    aria-label={`${moveUpLabel} ${item}`}
                    data-testid={`rc-move-up-${fieldKey}-${item}`}
                  >
                    <ArrowUp className='size-3.5' />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='size-6'
                    disabled={idx === items.length - 1}
                    onClick={() => moveItem(idx, 1)}
                    aria-label={`${moveDownLabel} ${item}`}
                    data-testid={`rc-move-down-${fieldKey}-${item}`}
                  >
                    <ArrowDown className='size-3.5' />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='size-6 text-muted-foreground hover:text-destructive'
                    onClick={() => onChange(items.filter((x) => x !== item))}
                    aria-label={`Remove ${item}`}
                    data-testid={`rc-remove-${fieldKey}-${item}`}
                  >
                    <X className='size-3.5' />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function StringListEditor({
  items,
  onChange,
  placeholder,
}: {
  items: string[]
  onChange: (next: string[]) => void
  placeholder: string
}) {
  const [draft, setDraft] = useState('')
  const addItem = () => {
    const trimmed = draft.trim()
    if (!trimmed) return
    if (!items.includes(trimmed)) {
      onChange([...items, trimmed])
    }
    setDraft('')
  }
  return (
    <div className='space-y-2'>
      <div className='flex gap-2'>
        <Input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter') {
              e.preventDefault()
              addItem()
            }
          }}
          placeholder={placeholder}
          className='font-mono text-xs'
        />
        <Button type='button' size='sm' variant='outline' onClick={addItem}>
          <Plus className='size-3.5' />
        </Button>
      </div>
      {items.length > 0 && (
        <div className='flex flex-wrap gap-1.5'>
          {items.map((item) => (
            <Badge key={item} variant='secondary' className='gap-1 font-mono text-[11px]'>
              <span>{item}</span>
              <button
                type='button'
                onClick={() => onChange(items.filter((x) => x !== item))}
                className='rounded-full hover:text-destructive'
                aria-label={`Remove ${item}`}
              >
                <X className='size-3' />
              </button>
            </Badge>
          ))}
        </div>
      )}
    </div>
  )
}

export function RuntimeConfigPanel({
  initialNamespace,
  onNamespaceChange,
  onOpenDiagnostics,
}: {
  initialNamespace?: string
  onNamespaceChange?: (namespace: string) => void
  onOpenDiagnostics?: (section?: DiagnosticsSection) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [selectedNs, setSelectedNs] = useState(initialNamespace || '')
  const [viewMode, setViewMode] = useState<'form' | 'json'>('form')
  const [draftValues, setDraftValues] = useState<Record<string, unknown> | null>(null)
  const [draftJson, setDraftJson] = useState<string | null>(null)
  const [numericDrafts, setNumericDrafts] = useState<Record<string, string>>({})
  const [jsonFieldDrafts, setJsonFieldDrafts] = useState<Record<string, string>>({})
  const [jsonFieldErrors, setJsonFieldErrors] = useState<Record<string, string>>({})
  const [revealedSecrets, setRevealedSecrets] = useState<Record<string, boolean>>({})
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [rollingBackVersion, setRollingBackVersion] = useState<number | null>(null)
  const [rollbackConfirmVersion, setRollbackConfirmVersion] = useState<number | null>(null)
  const [revisionsPage, setRevisionsPage] = useState(1)
  const revisionsPageSize = 20
  const [prevInitialNamespace, setPrevInitialNamespace] = useState(initialNamespace)

  if (prevInitialNamespace !== initialNamespace) {
    setPrevInitialNamespace(initialNamespace)
    if (initialNamespace && initialNamespace !== selectedNs) {
      setSelectedNs(initialNamespace)
      setDraftValues(null)
      setDraftJson(null)
      setNumericDrafts({})
      setJsonFieldDrafts({})
      setJsonFieldErrors({})
      setRevealedSecrets({})
      setChangeNote('')
      setRevisionsPage(1)
    }
  }

  // Mail test widget state
  const [testMailRecipient, setTestMailRecipient] = useState('')
  const [sendingTestMail, setSendingTestMail] = useState(false)
  const [testMailResult, setTestMailResult] = useState<{
    accepted: boolean
    stage: string
    recipient: string
  } | null>(null)

  // Search reindex state
  const [reindexing, setReindexing] = useState(false)

  const schemasQ = useQuery({
    queryKey: ['rc-schemas'],
    queryFn: () => adminAPI.listRuntimeConfigSchemas(),
  })

  const nsViewQ = useQuery({
    queryKey: ['rc-namespace', selectedNs],
    queryFn: () => adminAPI.getRuntimeConfigNamespace(selectedNs),
    enabled: Boolean(selectedNs),
  })

  const revisionsQ = useQuery({
    queryKey: ['rc-revisions', selectedNs, revisionsPage, revisionsPageSize],
    queryFn: () => adminAPI.listRuntimeConfigRevisions(selectedNs, revisionsPage, revisionsPageSize),
    enabled: Boolean(selectedNs),
  })

  const patScopesQ = useQuery({
    queryKey: ['pat-scopes'],
    queryFn: () => adminAPI.listPATScopes(),
    enabled: selectedNs.includes('pat'),
    retry: false,
  })

  const searchStatusQ = useQuery({
    queryKey: ['admin-search-status'],
    queryFn: () => adminAPI.getAdminSearchStatus(),
    enabled: selectedNs === 'search.engine',
    retry: false,
  })

  const schemas = useMemo(() => schemasQ.data ?? [], [schemasQ.data])
  const groupedSchemas = useMemo(() => {
    const map = new Map<string, adminAPI.RuntimeConfigSchema[]>()
    for (const sc of schemas) {
      const gk = namespaceGroupKey(sc.namespace)
      const list = map.get(gk) ?? []
      list.push(sc)
      map.set(gk, list)
    }
    return NS_GROUP_ORDER.filter((gk) => (map.get(gk)?.length ?? 0) > 0).map((gk) => ({
      groupKey: gk,
      items: (map.get(gk) ?? []).sort((a, b) => a.namespace.localeCompare(b.namespace)),
    }))
  }, [schemas])

  const activeSchema =
    nsViewQ.data?.schema ?? schemas.find((s) => s.namespace === selectedNs) ?? null

  const savedValues = useMemo(() => nsViewQ.data?.values ?? {}, [nsViewQ.data?.values])
  const effectiveValues = draftValues ?? savedValues
  const effectiveJson = draftJson ?? JSON.stringify(effectiveValues, null, 2)

  const getFieldDefault = (field: adminAPI.RuntimeConfigFieldSchema): unknown => {
    const nsDefaults = nsViewQ.data?.defaults
    if (nsDefaults && Object.prototype.hasOwnProperty.call(nsDefaults, field.key)) {
      return nsDefaults[field.key]
    }
    return field.default
  }

  const dirtyFieldKeys = useMemo(() => {
    if (!activeSchema || !nsViewQ.data) return new Set<string>()
    const dirty = new Set<string>()
    for (const field of activeSchema.fields) {
      if (!valuesEqual(effectiveValues[field.key], savedValues[field.key])) {
        dirty.add(field.key)
      }
    }
    return dirty
  }, [activeSchema, nsViewQ.data, effectiveValues, savedValues])

  const hasUnsavedChanges = useMemo(() => {
    if (!nsViewQ.data) return false
    if (viewMode === 'json' && draftJson !== null) {
      return draftJson.trim() !== JSON.stringify(savedValues, null, 2).trim()
    }
    return dirtyFieldKeys.size > 0
  }, [nsViewQ.data, viewMode, draftJson, savedValues, dirtyFieldKeys])

  const hasNonDefaultFields = useMemo(() => {
    if (!activeSchema || !nsViewQ.data) return false
    return activeSchema.fields.some((field) => {
      const nsDefaults = nsViewQ.data?.defaults
      const defVal =
        nsDefaults && Object.prototype.hasOwnProperty.call(nsDefaults, field.key)
          ? nsDefaults[field.key]
          : field.default
      return defVal !== undefined && !valuesEqual(effectiveValues[field.key], defVal)
    })
  }, [activeSchema, nsViewQ.data, effectiveValues])

  const handleDiscardChanges = () => {
    setDraftValues(null)
    setDraftJson(null)
    setNumericDrafts({})
    setJsonFieldDrafts({})
    setJsonFieldErrors({})
  }

  const handleResetAllToDefaults = () => {
    if (!activeSchema) return
    const next: Record<string, unknown> = { ...effectiveValues }
    for (const field of activeSchema.fields) {
      const defVal = getFieldDefault(field)
      if (defVal !== undefined) {
        next[field.key] = Array.isArray(defVal) ? [...defVal] : defVal
      }
    }
    setDraftValues(next)
    setDraftJson(JSON.stringify(next, null, 2))
    setNumericDrafts({})
    setJsonFieldDrafts({})
    setJsonFieldErrors({})
  }

  const selectNamespace = (namespace: string) => {
    setSelectedNs(namespace)
    setDraftValues(null)
    setDraftJson(null)
    setNumericDrafts({})
    setJsonFieldDrafts({})
    setJsonFieldErrors({})
    setRevealedSecrets({})
    setChangeNote('')
    setTestMailResult(null)
    setRevisionsPage(1)
    onNamespaceChange?.(namespace)
  }

  const updateFieldValue = (key: string, value: unknown) => {
    const next = { ...effectiveValues, [key]: value }
    setDraftValues(next)
    setDraftJson(JSON.stringify(next, null, 2))
  }

  const hasJsonFieldErrors = viewMode === 'form' && Object.keys(jsonFieldErrors).length > 0

  const handleSave = async () => {
    if (!selectedNs || !nsViewQ.data || nsViewQ.isError) return
    if (hasJsonFieldErrors) {
      toast.error(t('system.runtime.invalidJsonFieldError'))
      return
    }
    setSaving(true)
    try {
      const payload =
        viewMode === 'json'
          ? (JSON.parse(effectiveJson) as Record<string, unknown>)
          : effectiveValues
      const saved = await adminAPI.putRuntimeConfigNamespace(
        selectedNs,
        payload,
        changeNote.trim() || t('system.runtime.defaultChangeNote'),
      )
      qc.setQueryData(['rc-namespace', selectedNs], saved)
      setDraftValues(null)
      setDraftJson(null)
      setNumericDrafts({})
      setJsonFieldDrafts({})
      setJsonFieldErrors({})
      setChangeNote('')
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['rc-namespace', selectedNs] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', selectedNs] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSaving(false)
    }
  }

  const handleRollback = async (targetVersion: number) => {
    if (!selectedNs) return
    setRollingBackVersion(targetVersion)
    try {
      const restored = await adminAPI.rollbackRuntimeConfigNamespace(
        selectedNs,
        targetVersion,
        t('system.runtime.rollbackNote', { version: targetVersion }),
      )
      qc.setQueryData(['rc-namespace', selectedNs], restored)
      setDraftValues(null)
      setDraftJson(null)
      setRollbackConfirmVersion(null)
      toast.success(t('system.runtime.rollbackDone', { version: targetVersion }))
      void qc.invalidateQueries({ queryKey: ['rc-namespace', selectedNs] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', selectedNs] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRollingBackVersion(null)
    }
  }

  const handleSendTestMail = async (e: React.FormEvent) => {
    e.preventDefault()
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    if (!testMailRecipient.trim()) return
    setSendingTestMail(true)
    setTestMailResult(null)
    try {
      const res = await adminAPI.testMailDelivery(tok, testMailRecipient.trim())
      setTestMailResult(res)
      toast.success(t('system.runtime.mailTestSuccess', { recipient: res.recipient }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSendingTestMail(false)
    }
  }

  const handleReindexSearch = async () => {
    setReindexing(true)
    try {
      await adminAPI.triggerAdminSearchReindex()
      toast.success(t('system.runtime.searchReindexQueued'))
      void searchStatusQ.refetch()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setReindexing(false)
    }
  }

  const renderFieldControl = (field: adminAPI.RuntimeConfigFieldSchema) => {
    const val = effectiveValues[field.key]
    const fieldDefault = getFieldDefault(field)
    const isDirty = dirtyFieldKeys.has(field.key)
    const canResetField = fieldDefault !== undefined && !valuesEqual(val, fieldDefault)
    const resetField = () => {
      if (fieldDefault === undefined) return
      const clonedDefault = Array.isArray(fieldDefault) ? [...fieldDefault] : fieldDefault
      updateFieldValue(field.key, clonedDefault)
      setNumericDrafts((prev) => {
        if (!(field.key in prev)) return prev
        const next = { ...prev }
        delete next[field.key]
        return next
      })
      setJsonFieldDrafts((prev) => {
        if (!(field.key in prev)) return prev
        const next = { ...prev }
        delete next[field.key]
        return next
      })
      setJsonFieldErrors((prev) => {
        if (!(field.key in prev)) return prev
        const next = { ...prev }
        delete next[field.key]
        return next
      })
    }

    const fieldType = field.type.toLowerCase()
    const nsKey = selectedNs.replace(/[.-]/g, '_')
    const fieldTitle = t(`system.runtime.fieldLabels.${nsKey}.${field.key}`, {
      defaultValue: '',
    })
    const descFromKey = field.descriptionKey ? t(field.descriptionKey, { defaultValue: '' }) : ''
    const label = fieldTitle || descFromKey || field.key
    const fieldDesc =
      t(`system.runtime.fieldDescs.${nsKey}.${field.key}`, { defaultValue: '' }) ||
      (fieldTitle ? descFromKey : '')

    const renderFieldStatusActions = () => (
      <>
        {isDirty && (
          <Badge
            variant='secondary'
            className='border-amber-500/30 bg-amber-500/15 text-[10px] text-amber-700 dark:text-amber-300'
            data-testid={`rc-dirty-${field.key}`}
          >
            {t('system.runtime.modifiedBadge')}
          </Badge>
        )}
        {canResetField && (
          <button
            type='button'
            onClick={resetField}
            data-testid={`rc-reset-field-${field.key}`}
            className='inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
          >
            <RotateCcw className='size-3' />
            <span>{t('system.runtime.resetFieldToDefault')}</span>
          </button>
        )}
      </>
    )

    if (fieldType === 'bool' || fieldType === 'boolean') {
      return (
        <div
          className={`flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5 transition-colors ${
            isDirty ? 'border-amber-500/50 bg-amber-500/[0.03]' : ''
          }`}
          data-testid={`rc-field-${field.key}`}
        >
          <div className='space-y-0.5'>
            <div className='flex flex-wrap items-center gap-2'>
              <p className='text-sm font-medium'>{label}</p>
              {fieldTitle && (
                <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
              )}
              {renderFieldStatusActions()}
            </div>
            {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
            <p className='text-[11px] text-muted-foreground'>
              {field.hotReload ? t('system.runtime.hotReloadYes') : t('system.runtime.hotReloadNo')}
            </p>
          </div>
          <Switch
            aria-label={label}
            checked={Boolean(val)}
            onCheckedChange={(checked) => updateFieldValue(field.key, checked)}
            data-testid={`rc-switch-${field.key}`}
          />
        </div>
      )
    }

    // PAT allowedScopes picker
    if (
      selectedNs.includes('pat') &&
      field.key.toLowerCase().includes('scope') &&
      (patScopesQ.data?.length ?? 0) > 0
    ) {
      const currentList = Array.isArray(val)
        ? val.map(String)
        : typeof val === 'string'
          ? val
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean)
          : []
      return (
        <div className='space-y-2 rounded-lg border p-3'>
          <Label className='flex flex-wrap items-center gap-2 text-xs'>
            <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
            {fieldTitle && (
              <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
            )}
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
          </Label>
          {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
          <div className='grid gap-1.5 sm:grid-cols-2'>
            {(patScopesQ.data ?? []).map((sc) => {
              const checked = currentList.includes(sc.scope)
              return (
                <label
                  key={sc.scope}
                  className='flex cursor-pointer items-start gap-2 rounded border px-2.5 py-1.5 text-xs hover:bg-muted/40'
                >
                  <input
                    type='checkbox'
                    checked={checked}
                    className='mt-0.5'
                    onChange={() => {
                      const next = checked
                        ? currentList.filter((x) => x !== sc.scope)
                        : [...currentList, sc.scope]
                      updateFieldValue(field.key, Array.isArray(field.default) ? next : next.join(','))
                    }}
                  />
                  <div className='min-w-0'>
                    <div className='font-mono font-medium'>{sc.scope}</div>
                    {sc.description && (
                      <div className='text-[11px] text-muted-foreground'>{sc.description}</div>
                    )}
                  </div>
                </label>
              )
            })}
          </div>
        </div>
      )
    }

    if (
      fieldType === 'string_list' ||
      fieldType === 'array' ||
      fieldType === '[]string' ||
      Array.isArray(val)
    ) {
      const list = Array.isArray(val) ? val.map(String) : []
      const hasEnumChoices = Boolean(field.enum && field.enum.length > 0)
      return (
        <div className='space-y-1.5' data-testid={`rc-field-${field.key}`}>
          <Label className='flex flex-wrap items-center gap-2 text-xs'>
            <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
            {fieldTitle && (
              <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
            )}
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
            {renderFieldStatusActions()}
          </Label>
          {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
          {hasEnumChoices && field.enum ? (
            <EnumStringListEditor
              fieldKey={field.key}
              options={field.enum}
              items={list}
              onChange={(next) => updateFieldValue(field.key, next)}
              resolveLabel={(opt) =>
                t(`system.runtime.enumOptions.${field.key}.${opt}`, { defaultValue: opt })
              }
              summaryLabel={t('system.runtime.multiSelectSummary', {
                selected: list.length,
                total: field.enum.length,
              })}
              orderHintLabel={t('system.runtime.multiSelectOrderHint')}
              emptyLabel={t('system.runtime.multiSelectEmpty')}
              moveUpLabel={t('system.runtime.moveUp')}
              moveDownLabel={t('system.runtime.moveDown')}
            />
          ) : (
            <StringListEditor
              items={list}
              onChange={(next) => updateFieldValue(field.key, next)}
              placeholder={t('system.runtime.addListItemPlaceholder')}
            />
          )}
        </div>
      )
    }

    if (field.enum && field.enum.length > 0) {
      return (
        <div className='space-y-1.5' data-testid={`rc-field-${field.key}`}>
          <Label className='flex flex-wrap items-center gap-2 text-xs'>
            <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
            {fieldTitle && (
              <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
            )}
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
            {renderFieldStatusActions()}
          </Label>
          {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
          <select
            aria-label={label}
            value={String(val ?? '')}
            onChange={(e) => updateFieldValue(field.key, e.target.value)}
            data-testid={`rc-select-${field.key}`}
            className={`flex h-9 w-full rounded-md border bg-background px-3 text-sm ${
              isDirty ? 'border-amber-500/60' : 'border-input'
            }`}
          >
            {field.enum.map((opt) => (
              <option key={opt} value={opt}>
                {opt
                  ? t(`system.runtime.enumOptions.${field.key}.${opt}`, { defaultValue: opt })
                  : t('system.runtime.emptyOption')}
              </option>
            ))}
          </select>
        </div>
      )
    }

    if (
      fieldType === 'int' ||
      fieldType === 'int64' ||
      fieldType === 'number' ||
      fieldType === 'float'
    ) {
      return (
        <div className='space-y-1.5'>
          <Label className='flex flex-wrap items-center gap-2 text-xs'>
            <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
            {fieldTitle && (
              <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
            )}
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
            {(field.min !== undefined || field.max !== undefined) && (
              <span className='text-[10px] text-muted-foreground'>
                [{field.min ?? '−∞'} .. {field.max ?? '+∞'}]
              </span>
            )}
          </Label>
          {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
          <Input
            type='number'
            step={fieldType === 'float' ? 'any' : '1'}
            min={field.min}
            max={field.max}
            value={
              field.key in numericDrafts
                ? numericDrafts[field.key]
                : val === undefined || val === null
                  ? ''
                  : String(val)
            }
            onChange={(e) => {
              const raw = e.target.value
              setNumericDrafts((prev) => ({ ...prev, [field.key]: raw }))
              if (raw !== '' && raw !== '-' && raw !== '.') {
                const parsed = Number(raw)
                if (Number.isFinite(parsed)) {
                  updateFieldValue(field.key, parsed)
                }
              }
            }}
            onBlur={() => {
              const raw = numericDrafts[field.key]
              if (raw === undefined) return
              setNumericDrafts((prev) => {
                const next = { ...prev }
                delete next[field.key]
                return next
              })
              if (raw === '' || !Number.isFinite(Number(raw))) {
                const fallbackNum = typeof field.default === 'number' ? field.default : 0
                updateFieldValue(field.key, fallbackNum)
              }
            }}
            className='font-mono text-sm'
          />
        </div>
      )
    }

    if (fieldType === 'json') {
      const jsonText =
        field.key in jsonFieldDrafts
          ? jsonFieldDrafts[field.key]
          : typeof val === 'string'
            ? val
            : JSON.stringify(val ?? field.default ?? {}, null, 2)
      const jsonErr = jsonFieldErrors[field.key]
      return (
        <div className='space-y-1.5'>
          <Label className='flex flex-wrap items-center gap-2 text-xs'>
            <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
            {fieldTitle && (
              <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
            )}
            {field.hotReload && (
              <Badge variant='outline' className='text-[10px]'>
                {t('system.runtime.hotReloadBadge')}
              </Badge>
            )}
          </Label>
          {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
          <Textarea
            aria-label={label}
            aria-invalid={Boolean(jsonErr)}
            rows={4}
            value={jsonText}
            onChange={(e) => {
              const raw = e.target.value
              setJsonFieldDrafts((prev) => ({ ...prev, [field.key]: raw }))
              try {
                const parsed = JSON.parse(raw)
                updateFieldValue(field.key, parsed)
                setJsonFieldErrors((prev) => {
                  if (!(field.key in prev)) return prev
                  const next = { ...prev }
                  delete next[field.key]
                  return next
                })
              } catch (err) {
                setJsonFieldErrors((prev) => ({
                  ...prev,
                  [field.key]: err instanceof Error ? err.message : t('system.runtime.invalidJsonFieldError'),
                }))
              }
            }}
            className={`font-mono text-xs ${jsonErr ? 'border-destructive focus-visible:ring-destructive' : ''}`}
          />
          {jsonErr && (
            <p className='text-xs text-destructive' data-testid={`rc-json-error-${field.key}`}>
              {t('system.runtime.invalidJsonFieldError')}: {jsonErr}
            </p>
          )}
        </div>
      )
    }

    const isMultilineSecret = Boolean(field.sensitive && isMultilineSecretKey(field.key))
    const isSecretRevealed = Boolean(revealedSecrets[field.key])

    return (
      <div className='space-y-1.5'>
        <Label className='flex flex-wrap items-center gap-2 text-xs'>
          <span className={fieldTitle ? 'font-medium' : 'font-mono'}>{label}</span>
          {fieldTitle && (
            <span className='font-mono text-[11px] text-muted-foreground'>{field.key}</span>
          )}
          {field.hotReload && (
            <Badge variant='outline' className='text-[10px]'>
              {t('system.runtime.hotReloadBadge')}
            </Badge>
          )}
          {isMultilineSecret && (
            <button
              type='button'
              onClick={() =>
                setRevealedSecrets((prev) => ({ ...prev, [field.key]: !prev[field.key] }))
              }
              className='ml-auto inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground'
              aria-label={label}
            >
              {isSecretRevealed ? <EyeOff className='size-3' /> : <Eye className='size-3' />}
            </button>
          )}
        </Label>
        {fieldDesc && <p className='text-xs text-muted-foreground'>{fieldDesc}</p>}
        {isMultilineSecret ? (
          <Textarea
            aria-label={label}
            rows={4}
            value={typeof val === 'string' ? val : val == null ? '' : JSON.stringify(val)}
            onChange={(e) => updateFieldValue(field.key, e.target.value)}
            className='font-mono text-xs'
            style={
              isSecretRevealed
                ? undefined
                : ({ WebkitTextSecurity: 'disc' } as React.CSSProperties)
            }
          />
        ) : (
          <Input
            aria-label={label}
            aria-describedby={selectedNs === 'site.branding' && field.key === 'publicBaseUrl' ? 'public-base-url-hint' : undefined}
            type={field.sensitive ? 'password' : 'text'}
            value={typeof val === 'string' ? val : val == null ? '' : JSON.stringify(val)}
            onChange={(e) => updateFieldValue(field.key, e.target.value)}
            className='font-mono text-sm'
          />
        )}
        {selectedNs === 'site.branding' && field.key === 'publicBaseUrl' && (
          <p id='public-base-url-hint' className='text-xs text-muted-foreground'>{t('auth.brandingPublicUrlHelp')}</p>
        )}
      </div>
    )
  }

  return (
    <div className='grid gap-4 lg:grid-cols-12'>
      <Card className='lg:col-span-4'>
        <CardHeader>
          <CardTitle className='text-base'>{t('system.runtime.namespacesTitle')}</CardTitle>
          <CardDescription className='text-xs'>
            {t('system.runtime.namespacesDesc')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          {schemasQ.isError && (
            <div className='space-y-2 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-xs text-destructive'>
              <p>{parseAdminError(schemasQ.error).message}</p>
              <Button size='sm' variant='outline' className='h-7 text-xs' onClick={() => void schemasQ.refetch()}>
                <RefreshCw className='mr-1.5 size-3' />
                {t('common.refresh')}
              </Button>
            </div>
          )}
          {groupedSchemas.map((grp) => (
            <div key={grp.groupKey} className='space-y-1'>
              <p className='px-2 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase'>
                {t(`system.runtime.groups.${grp.groupKey}`, { defaultValue: grp.groupKey })}
              </p>
              {grp.items.map((sc) => (
                <button
                  key={sc.namespace}
                  type='button'
                  onClick={() => selectNamespace(sc.namespace)}
                  className={`flex w-full items-center justify-between rounded-md px-3 py-1.5 text-left text-xs ${
                    selectedNs === sc.namespace
                      ? 'bg-primary/10 font-medium text-primary'
                      : 'hover:bg-muted'
                  }`}
                  data-testid={`rc-ns-${sc.namespace}`}
                >
                  <span className='font-mono'>{sc.namespace}</span>
                  <Badge variant='outline' className='text-[10px]'>
                    {sc.fields.length}
                  </Badge>
                </button>
              ))}
            </div>
          ))}
        </CardContent>
      </Card>

      <div className='space-y-4 lg:col-span-8'>
        <Card>
          <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2'>
            <div>
              <div className='flex flex-wrap items-center gap-2'>
                <CardTitle className='font-mono text-base'>
                  {selectedNs || t('system.runtime.selectNamespace')}
                </CardTitle>
                {hasUnsavedChanges && (
                  <Badge
                    variant='secondary'
                    className='border-amber-500/30 bg-amber-500/15 text-[11px] text-amber-700 tabular-nums dark:text-amber-300'
                    data-testid='rc-dirty-indicator'
                  >
                    {t('system.runtime.unsavedChangesBadge', {
                      count: Math.max(1, dirtyFieldKeys.size),
                    })}
                  </Badge>
                )}
              </div>
              {nsViewQ.data && (
                <CardDescription className='text-xs'>
                  {t('system.runtime.currentVersion', {
                    version: nsViewQ.data.version,
                  })}
                </CardDescription>
              )}
            </div>
            {selectedNs && (
              <div className='flex gap-1.5'>
                <Button
                  type='button'
                  size='sm'
                  variant={viewMode === 'form' ? 'default' : 'outline'}
                  onClick={() => {
                    if (viewMode === 'json') {
                      try {
                        const parsed = JSON.parse(effectiveJson) as Record<string, unknown>
                        setDraftValues(parsed)
                        setNumericDrafts({})
                        setJsonFieldDrafts({})
                      } catch (err) {
                        toast.error(parseAdminError(err).message)
                        return
                      }
                    }
                    setViewMode('form')
                  }}
                >
                  <SlidersHorizontal className='mr-1.5 size-3.5' />
                  {t('system.runtime.formView')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={viewMode === 'json' ? 'default' : 'outline'}
                  onClick={() => {
                    setDraftJson(JSON.stringify(effectiveValues, null, 2))
                    setViewMode('json')
                  }}
                >
                  <Code2 className='mr-1.5 size-3.5' />
                  {t('system.runtime.jsonView')}
                </Button>
              </div>
            )}
          </CardHeader>

          <CardContent className='space-y-4'>
            {!selectedNs ? (
              <p className='py-6 text-center text-xs text-muted-foreground'>
                {t('system.runtime.selectNamespaceHint')}
              </p>
            ) : nsViewQ.isLoading ? (
              <div className='flex justify-center py-8'>
                <Loader2 className='size-5 animate-spin text-muted-foreground' />
              </div>
            ) : nsViewQ.isError || !nsViewQ.data ? (
              <div className='flex flex-col items-center gap-3 rounded-lg border border-destructive/40 bg-destructive/10 p-6 text-center text-xs text-destructive'>
                <p>{nsViewQ.isError ? parseAdminError(nsViewQ.error).message : t('common.empty')}</p>
                <Button size='sm' variant='outline' onClick={() => void nsViewQ.refetch()}>
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
              </div>
            ) : (
              <>
                {viewMode === 'form' && activeSchema ? (
                  <div className='space-y-4'>
                    {selectedNs === 'preview.renderer' && (
                      <OfficePreviewPolicyCard
                        values={effectiveValues}
                        onChange={updateFieldValue}
                      />
                    )}
                    <div className='space-y-3'>
                      {activeSchema.fields
                        .filter(
                          (field) =>
                            selectedNs !== 'preview.renderer' ||
                            !OFFICE_PREVIEW_CARD_FIELDS.has(field.key),
                        )
                        .map((field) => (
                          <div key={field.key}>{renderFieldControl(field)}</div>
                        ))}
                    </div>
                  </div>
                ) : (
                  <Textarea
                    value={effectiveJson}
                    onChange={(e) => setDraftJson(e.target.value)}
                    rows={12}
                    className='font-mono text-xs'
                  />
                )}

                <div className='flex flex-wrap items-center gap-2 pt-2'>
                  <Input
                    value={changeNote}
                    onChange={(e) => setChangeNote(e.target.value)}
                    placeholder={t('system.changeNote')}
                    className='min-w-[180px] flex-1'
                  />
                  {hasUnsavedChanges && (
                    <Button
                      type='button'
                      variant='outline'
                      onClick={handleDiscardChanges}
                      disabled={saving}
                      data-testid='rc-discard-btn'
                    >
                      <Undo2 className='mr-1.5 size-4' />
                      {t('system.runtime.discardChanges')}
                    </Button>
                  )}
                  {hasNonDefaultFields && (
                    <Button
                      type='button'
                      variant='outline'
                      onClick={handleResetAllToDefaults}
                      disabled={saving}
                      data-testid='rc-reset-defaults-btn'
                    >
                      <RotateCcw className='mr-1.5 size-4' />
                      {t('system.runtime.resetAllToDefaults')}
                    </Button>
                  )}
                  <Button
                    onClick={() => void handleSave()}
                    disabled={saving || !nsViewQ.data || nsViewQ.isError || hasJsonFieldErrors}
                  >
                    {saving ? (
                      <Loader2 className='mr-1.5 size-4 animate-spin' />
                    ) : (
                      <Save className='mr-1.5 size-4' />
                    )}
                    {t('system.saveNamespace')}
                  </Button>
                </div>
              </>
            )}
          </CardContent>
        </Card>

        {selectedNs === 'security.dlp' && (
          <Card
            className='border-primary/30 bg-primary/5'
            data-testid='rc-dlp-center-banner'
          >
            <CardContent className='flex flex-wrap items-center justify-between gap-3 py-4'>
              <div className='flex items-start gap-2.5'>
                <ShieldAlert className='mt-0.5 size-5 shrink-0 text-primary' />
                <div>
                  <p className='text-sm font-semibold'>{t('system.runtime.dlpBannerTitle')}</p>
                  <p className='text-xs text-muted-foreground'>
                    {t('system.runtime.dlpBannerDesc')}
                  </p>
                </div>
              </div>
              <Button size='sm' asChild data-testid='rc-open-dlp-center-btn'>
                <Link to='/dlp'>
                  <span>{t('system.runtime.dlpBannerBtn')}</span>
                  <ArrowRight className='ml-1.5 size-3.5' />
                </Link>
              </Button>
            </CardContent>
          </Card>
        )}

        {(selectedNs === 'preview.renderer' ||
          selectedNs === 'preview.ocr' ||
          selectedNs === 'notifications' ||
          selectedNs === 'push.delivery') &&
          onOpenDiagnostics && (
            <Card
              className='border-primary/30 bg-primary/5'
              data-testid='rc-diagnostics-jump-banner'
            >
              <CardContent className='flex flex-wrap items-center justify-between gap-3 py-4'>
                <div className='flex items-start gap-2.5'>
                  <Activity className='mt-0.5 size-5 shrink-0 text-primary' />
                  <div>
                    <p className='text-sm font-semibold'>
                      {t('system.runtime.diagnosticsBannerTitle')}
                    </p>
                    <p className='text-xs text-muted-foreground'>
                      {t('system.runtime.diagnosticsBannerDesc', { namespace: selectedNs })}
                    </p>
                  </div>
                </div>
                <Button
                  type='button'
                  size='sm'
                  onClick={() =>
                    onOpenDiagnostics(
                      selectedNs.startsWith('preview.') ? 'preview' : 'notifications',
                    )
                  }
                  data-testid='rc-open-diagnostics-btn'
                >
                  <span>{t('system.runtime.diagnosticsBannerBtn')}</span>
                  <ArrowRight className='ml-1.5 size-3.5' />
                </Button>
              </CardContent>
            </Card>
          )}

        {selectedNs === 'mail.delivery' && (
          <Card data-testid='rc-mail-test-card'>
            <CardHeader className='pb-3'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <Mail className='size-4 text-primary' />
                <span>{t('system.runtime.mailTestTitle')}</span>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.runtime.mailTestDesc')}
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-3'>
              <ElevatedBearerBar description={t('system.runtime.mailTestElevatedDesc')} />
              <form onSubmit={(e) => void handleSendTestMail(e)} className='flex flex-wrap gap-2'>
                <Input
                  type='email'
                  value={testMailRecipient}
                  onChange={(e) => setTestMailRecipient(e.target.value)}
                  placeholder='admin@example.com'
                  className='max-w-sm'
                  required
                  data-testid='mail-test-recipient-input'
                />
                <Button
                  type='submit'
                  size='sm'
                  disabled={sendingTestMail || !bearerToken.trim()}
                  data-testid='mail-test-send-btn'
                >
                  {sendingTestMail ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <Send className='mr-1.5 size-3.5' />
                  )}
                  {t('system.runtime.mailTestSendBtn')}
                </Button>
              </form>
              {testMailResult && (
                <div className='rounded-md border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 font-mono text-xs text-emerald-700 dark:text-emerald-300'>
                  accepted={String(testMailResult.accepted)} · stage={testMailResult.stage} ·
                  recipient={testMailResult.recipient}
                </div>
              )}
            </CardContent>
          </Card>
        )}

        {selectedNs === 'search.engine' && (
          <Card data-testid='rc-search-status-card'>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
              <div>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <Search className='size-4 text-primary' />
                  <span>{t('system.runtime.searchStatusTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.runtime.searchStatusDesc')}
                </CardDescription>
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                {onOpenDiagnostics && (
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => onOpenDiagnostics('search')}
                    data-testid='rc-search-open-diagnostics-btn'
                  >
                    <Activity className='mr-1.5 size-3.5' />
                    {t('system.runtime.diagnosticsBannerBtn')}
                  </Button>
                )}
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => void searchStatusQ.refetch()}
                  disabled={searchStatusQ.isFetching}
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
                <Button
                  size='sm'
                  onClick={() => void handleReindexSearch()}
                  disabled={reindexing}
                  data-testid='search-reindex-btn'
                >
                  {reindexing && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
                  {t('system.runtime.searchReindexBtn')}
                </Button>
              </div>
            </CardHeader>
            <CardContent>
              {searchStatusQ.isLoading ? (
                <Loader2 className='mx-auto my-4 size-4 animate-spin text-muted-foreground' />
              ) : searchStatusQ.data ? (
                <div className='grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4'>
                  <div className='rounded-lg border px-3 py-2'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.search.driverLabel')}
                    </div>
                    <div className='mt-0.5 flex items-center gap-1.5 font-mono text-xs font-semibold'>
                      <span>{searchStatusQ.data.driver || 'disabled'}</span>
                      <Badge variant={searchStatusQ.data.ready ? 'secondary' : 'destructive'}>
                        {searchStatusQ.data.ready
                          ? t('system.diagnostics.readyBadge')
                          : t('system.diagnostics.notReadyBadge')}
                      </Badge>
                    </div>
                  </div>
                  <div className='rounded-lg border px-3 py-2'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.search.versionLatencyLabel')}
                    </div>
                    <div className='mt-0.5 font-mono text-xs font-semibold'>
                      {searchStatusQ.data.serverVersion || '—'} ·{' '}
                      {searchStatusQ.data.latencyMs !== undefined
                        ? `${searchStatusQ.data.latencyMs} ms`
                        : '—'}
                    </div>
                  </div>
                  <div className='rounded-lg border px-3 py-2'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.search.indexDocsLabel')}
                    </div>
                    <div className='mt-0.5 font-mono text-xs font-semibold'>
                      {searchStatusQ.data.docCount ?? 0}
                    </div>
                  </div>
                  <div className='rounded-lg border px-3 py-2'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.search.lastReindexLabel')}
                    </div>
                    <div className='mt-0.5 truncate font-mono text-xs'>
                      {searchStatusQ.data.lastReindexJob || '—'}
                    </div>
                  </div>
                </div>
              ) : (
                <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
              )}
            </CardContent>
          </Card>
        )}

        {selectedNs && (
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <History className='size-4 text-primary' />
                <span>{t('system.runtime.revisionsTitle')}</span>
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-2'>
              {(revisionsQ.data?.items ?? []).length === 0 ? (
                <p className='py-4 text-center text-xs text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                (revisionsQ.data?.items ?? []).map((rev) => {
                  const isCurrent = nsViewQ.data?.version === rev.version
                  return (
                    <div
                      key={rev.version}
                      className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
                    >
                      <div className='space-y-0.5'>
                        <div className='flex items-center gap-2'>
                          <Badge variant={isCurrent ? 'default' : 'secondary'} className='font-mono'>
                            v{rev.version}
                          </Badge>
                          <span className='font-medium'>{rev.changeNote || rev.action}</span>
                          {rev.restoredFrom && (
                            <Badge variant='outline'>
                              {t('system.runtime.restoredFromBadge', { version: rev.restoredFrom })}
                            </Badge>
                          )}
                        </div>
                        <p className='text-muted-foreground'>
                          {new Date(rev.createdAt).toLocaleString()}
                        </p>
                      </div>
                      {!isCurrent && (
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          disabled={rollingBackVersion === rev.version}
                          onClick={() => setRollbackConfirmVersion(rev.version)}
                          data-testid={`rc-rollback-v${rev.version}`}
                        >
                          {rollingBackVersion === rev.version ? (
                            <Loader2 className='size-3.5 animate-spin' />
                          ) : (
                            <RotateCcw className='size-3.5' />
                          )}
                          <span>{t('system.runtime.rollbackBtn')}</span>
                        </Button>
                      )}
                    </div>
                  )
                })
              )}
              {revisionsQ.data?.page && revisionsQ.data.page.total > revisionsPageSize && (
                <div
                  className='flex items-center justify-between pt-2 text-xs text-muted-foreground'
                  data-testid='rc-revisions-pagination'
                >
                  <span>
                    {t('common.paginationSummary', {
                      page: revisionsQ.data.page.page,
                      total: revisionsQ.data.page.total,
                    })}
                  </span>
                  <div className='flex items-center gap-2'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={revisionsPage <= 1}
                      onClick={() => setRevisionsPage((p) => Math.max(1, p - 1))}
                    >
                      <ChevronLeft className='mr-1 size-3.5' />
                      {t('common.prevPage')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={
                        !revisionsQ.data.page.hasMore &&
                        revisionsPage * revisionsPageSize >= revisionsQ.data.page.total
                      }
                      onClick={() => setRevisionsPage((p) => p + 1)}
                    >
                      {t('common.nextPage')}
                      <ChevronRight className='ml-1 size-3.5' />
                    </Button>
                  </div>
                </div>
              )}
            </CardContent>
          </Card>
        )}
      </div>

      <ConfirmDialog
        open={rollbackConfirmVersion !== null}
        onOpenChange={(o) => !o && setRollbackConfirmVersion(null)}
        destructive
        title={t('system.runtime.rollbackConfirmTitle')}
        desc={t('system.runtime.rollbackConfirmDesc', {
          namespace: selectedNs,
          version: rollbackConfirmVersion ?? 0,
        })}
        confirmText={t('system.runtime.rollbackBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={rollingBackVersion !== null}
        handleConfirm={() =>
          rollbackConfirmVersion !== null && void handleRollback(rollbackConfirmVersion)
        }
      />
    </div>
  )
}
