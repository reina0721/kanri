import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import type { ContentWidth } from '@/lib/contentWidth'
import { cn } from '@/lib/utils'
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Image as ImageIcon,
  Lock,
  Plus,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  isSafeFrontmatterCover,
  type EditableFrontmatter,
  type FrontmatterCustomField,
  type FrontmatterUpdatePatch,
} from './frontmatterModel'

const QUICK_EMOJIS = ['📄', '📘', '🧭', '🚀', '✨', '📋', '🧩', '⚙️', '💡', '🔒'] as const

const COVER_PRESETS = [
  {
    id: 'mist',
    labelKey: 'frontmatter.coverPresetMist',
    value: 'linear-gradient(120deg, #e0f2fe 0%, #f5f3ff 55%, #ecfeff 100%)',
  },
  {
    id: 'sage',
    labelKey: 'frontmatter.coverPresetSage',
    value: 'linear-gradient(120deg, #dcfce7 0%, #ecfdf5 55%, #f0f9ff 100%)',
  },
  {
    id: 'sunset',
    labelKey: 'frontmatter.coverPresetSunset',
    value: 'linear-gradient(120deg, #ffedd5 0%, #fce7f3 55%, #ede9fe 100%)',
  },
  {
    id: 'slate',
    labelKey: 'frontmatter.coverPresetSlate',
    value: 'linear-gradient(120deg, #1e293b 0%, #334155 55%, #0f172a 100%)',
  },
] as const

interface FrontmatterPropertiesCardProps {
  meta: EditableFrontmatter
  onPatch: (patch: FrontmatterUpdatePatch) => void
  onPickCoverNode?: () => void
  readOnly?: boolean
}

export function FrontmatterPropertiesCard({
  meta,
  onPatch,
  onPickCoverNode,
  readOnly = false,
}: FrontmatterPropertiesCardProps) {
  const { t } = useTranslation('editor')
  const { t: tKanri } = useTranslation('kanri')
  const [expanded, setExpanded] = useState(false)
  const [newKey, setNewKey] = useState('')
  const [newVal, setNewVal] = useState('')

  const emitPatch = (patch: FrontmatterUpdatePatch) => {
    if (readOnly) return
    onPatch(patch)
  }

  if (!meta.hasFrontmatter && readOnly) {
    return null
  }

  if (!meta.hasFrontmatter && !expanded) {
    return (
      <div className="mb-3 flex items-center" data-testid="frontmatter-collapsed-empty">
        <button
          type="button"
          onClick={() => setExpanded(true)}
          className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground"
          data-testid="frontmatter-add-btn"
        >
          <Plus className="size-3.5" />
          <span>{t('frontmatter.addProperties')}</span>
        </button>
      </div>
    )
  }

  if (meta.parseError) {
    return (
      <div
        className="mb-4 flex items-start gap-2.5 rounded-xl border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200"
        data-testid="frontmatter-parse-error"
      >
        <AlertTriangle className="mt-0.5 size-4 shrink-0" />
        <div className="min-w-0 space-y-0.5">
          <p className="font-medium">{t('frontmatter.invalidYamlTitle')}</p>
          <p className="text-[11px] opacity-85">{meta.parseError}</p>
        </div>
      </div>
    )
  }

  const fieldCount =
    (meta.title ? 1 : 0) +
    (meta.subtitle ? 1 : 0) +
    (meta.icon ? 1 : 0) +
    (meta.cover ? 1 : 0) +
    (meta.width ? 1 : 0) +
    meta.customFields.length +
    meta.protectedKeys.length

  const coverValid = isSafeFrontmatterCover(meta.cover)

  const handleAddCustomField = () => {
    if (readOnly) return
    const cleanKey = newKey.trim()
    if (!cleanKey) return
    emitPatch({
      setCustom: {
        key: cleanKey,
        valueType: 'string',
        value: newVal,
      },
    })
    setNewKey('')
    setNewVal('')
  }

  const handleUpdateCustom = (field: FrontmatterCustomField, rawValue: string) => {
    if (readOnly) return
    if (field.valueType === 'list') {
      const list = rawValue
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      emitPatch({ setCustom: { ...field, value: list } })
      return
    }
    if (field.valueType === 'number') {
      const n = Number(rawValue)
      emitPatch({ setCustom: { ...field, value: Number.isFinite(n) ? n : rawValue, valueType: Number.isFinite(n) ? 'number' : 'string' } })
      return
    }
    emitPatch({ setCustom: { ...field, value: rawValue } })
  }

  return (
    <section
      className="mb-5 rounded-xl border border-border/70 bg-muted/20 transition-colors"
      aria-label={t('frontmatter.sectionTitle')}
      data-testid="frontmatter-properties-card"
    >
      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        aria-expanded={expanded}
        data-testid="frontmatter-toggle-btn"
        className="flex w-full flex-wrap items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-left text-xs transition-colors hover:bg-muted/40"
      >
        <span className="flex min-w-0 items-center gap-2 font-medium text-foreground">
          {expanded ? (
            <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
          )}
          <SlidersHorizontal className="size-3.5 shrink-0 text-primary" />
          <span>{t('frontmatter.sectionTitle')}</span>
          {meta.icon && <span className="text-sm leading-none">{meta.icon}</span>}
          {meta.title && (
            <span className="max-w-[240px] truncate text-muted-foreground font-normal">
              {meta.title}
            </span>
          )}
        </span>
        <span className="flex items-center gap-2 text-[11px] text-muted-foreground tabular-nums">
          {meta.width && (
            <span className="rounded bg-background/80 px-1.5 py-0.5 border border-border/60">
              {meta.width === 'reading'
                ? tKanri('viewer.widthReading')
                : meta.width === 'wide'
                  ? tKanri('viewer.widthWide')
                  : tKanri('viewer.widthFull')}
            </span>
          )}
          <span>{t('frontmatter.propertyCount', { count: fieldCount })}</span>
        </span>
      </button>

      {expanded && (
        <div className="space-y-3.5 border-t border-border/60 px-3.5 py-3.5">
          {/* Core page display properties */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.titleLabel')}
              </label>
              <Input
                value={meta.title}
                onChange={(e) => emitPatch({ title: e.target.value })}
                disabled={readOnly}
                placeholder={t('frontmatter.titlePlaceholder')}
                className="h-8 bg-background text-xs"
                data-testid="frontmatter-title-input"
              />
            </div>

            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.subtitleLabel')}
              </label>
              <Input
                value={meta.subtitle}
                onChange={(e) => emitPatch({ subtitle: e.target.value })}
                disabled={readOnly}
                placeholder={t('frontmatter.subtitlePlaceholder')}
                className="h-8 bg-background text-xs"
                data-testid="frontmatter-subtitle-input"
              />
            </div>

            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.iconLabel')}
              </label>
              <div className="flex items-center gap-1.5">
                <Input
                  value={meta.icon}
                  onChange={(e) => emitPatch({ icon: e.target.value })}
                  disabled={readOnly}
                  placeholder="📄"
                  className="h-8 w-20 bg-background text-center text-sm"
                  data-testid="frontmatter-icon-input"
                />
                <div className="flex flex-wrap items-center gap-0.5">
                  {QUICK_EMOJIS.map((em) => (
                    <button
                      key={em}
                      type="button"
                      disabled={readOnly}
                      onClick={() => emitPatch({ icon: em })}
                      className={cn(
                        'flex size-6 items-center justify-center rounded text-sm transition-colors hover:bg-muted disabled:cursor-not-allowed disabled:opacity-50',
                        meta.icon === em && 'bg-primary/15 ring-1 ring-primary/40',
                      )}
                      aria-label={em}
                    >
                      {em}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.widthLabel')}
              </label>
              <div className="inline-flex h-8 w-full items-center rounded-md border border-border/70 bg-background p-0.5 text-xs">
                {(
                  [
                    { id: '', label: t('frontmatter.widthDefault') },
                    { id: 'reading', label: tKanri('viewer.widthReading') },
                    { id: 'wide', label: tKanri('viewer.widthWide') },
                    { id: 'full', label: tKanri('viewer.widthFull') },
                  ] as Array<{ id: ContentWidth | ''; label: string }>
                ).map((opt) => (
                  <button
                    key={opt.id || 'default'}
                    type="button"
                    disabled={readOnly}
                    aria-pressed={meta.width === opt.id}
                    onClick={() => emitPatch({ width: opt.id })}
                    className={cn(
                      'flex-1 rounded px-2 py-1 text-[11px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50',
                      meta.width === opt.id
                        ? 'bg-primary/15 text-primary'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {/* Cover image or gradient */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <label className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.coverLabel')}
              </label>
              <div className="flex items-center gap-1">
                {COVER_PRESETS.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    disabled={readOnly}
                    onClick={() => emitPatch({ cover: preset.value })}
                    title={t(preset.labelKey)}
                    aria-label={t(preset.labelKey)}
                    className="h-4 w-7 rounded border border-border/70 transition-transform hover:scale-105 disabled:cursor-not-allowed disabled:opacity-50"
                    style={{ background: preset.value }}
                  />
                ))}
                {onPickCoverNode && !readOnly && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6 gap-1 px-2 text-[11px]"
                    onClick={onPickCoverNode}
                  >
                    <ImageIcon className="size-3" />
                    <span>{t('frontmatter.pickSpaceImage')}</span>
                  </Button>
                )}
              </div>
            </div>
            <Input
              value={meta.cover}
              onChange={(e) => emitPatch({ cover: e.target.value })}
              disabled={readOnly}
              placeholder={t('frontmatter.coverPlaceholder')}
              className={cn(
                'h-8 bg-background text-xs font-mono',
                !coverValid && 'border-destructive focus-visible:ring-destructive',
              )}
              data-testid="frontmatter-cover-input"
            />
            {!coverValid && (
              <p className="text-[11px] text-destructive">{t('frontmatter.coverUnsafeHint')}</p>
            )}
          </div>

          {/* Custom flat fields */}
          {meta.customFields.length > 0 && (
            <div className="space-y-1.5 border-t border-border/60 pt-2.5">
              <p className="text-[11px] font-medium text-muted-foreground">
                {t('frontmatter.customFieldsTitle')}
              </p>
              <div className="space-y-1.5">
                {meta.customFields.map((field) => (
                  <div key={field.key} className="flex items-center gap-2">
                    <span className="w-32 shrink-0 truncate font-mono text-xs text-muted-foreground" title={field.key}>
                      {field.key}
                    </span>
                    {field.valueType === 'boolean' ? (
                      <button
                        type="button"
                        disabled={readOnly}
                        onClick={() =>
                          emitPatch({
                            setCustom: { ...field, value: !field.value },
                          })
                        }
                        className={cn(
                          'h-7 rounded-md border px-2.5 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50',
                          field.value
                            ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                            : 'border-border bg-background text-muted-foreground',
                        )}
                      >
                        {String(field.value)}
                      </button>
                    ) : (
                      <Input
                        value={
                          Array.isArray(field.value) ? field.value.join(', ') : String(field.value)
                        }
                        disabled={readOnly}
                        onChange={(e) => handleUpdateCustom(field, e.target.value)}
                        className="h-7 flex-1 bg-background text-xs"
                      />
                    )}
                    {!readOnly && (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="h-7 w-7 shrink-0 text-muted-foreground hover:text-destructive"
                        onClick={() => emitPatch({ deleteKey: field.key })}
                        aria-label={t('frontmatter.removeField')}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Protected complex keys */}
          {meta.protectedKeys.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border/60 bg-background/60 px-2.5 py-1.5 text-[11px] text-muted-foreground">
              <Lock className="size-3 shrink-0" />
              <span>{t('frontmatter.protectedComplexKeys')}</span>
              {meta.protectedKeys.map((k) => (
                <span key={k} className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                  {k}
                </span>
              ))}
            </div>
          )}

          {/* Add new custom property */}
          {!readOnly && (
            <div className="flex flex-wrap items-center gap-2 border-t border-border/60 pt-2.5">
              <Input
                value={newKey}
                onChange={(e) => setNewKey(e.target.value)}
                placeholder={t('frontmatter.newKeyPlaceholder')}
                className="h-7 w-36 bg-background font-mono text-xs"
                data-testid="frontmatter-new-key-input"
              />
              <Input
                value={newVal}
                onChange={(e) => setNewVal(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    handleAddCustomField()
                  }
                }}
                placeholder={t('frontmatter.newValuePlaceholder')}
                className="h-7 flex-1 min-w-[140px] bg-background text-xs"
                data-testid="frontmatter-new-value-input"
              />
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-7 gap-1 px-2.5 text-xs"
                disabled={!newKey.trim()}
                onClick={handleAddCustomField}
                data-testid="frontmatter-add-field-btn"
              >
                <Plus className="size-3.5" />
                <span>{t('frontmatter.addField')}</span>
              </Button>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
