'use client'

import { useQuery } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  Columns3,
  ImagePlus,
  Loader2,
  Maximize2,
  Plus,
  SmilePlus,
  Sparkles,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn, formatDateTime } from '@/lib/utils'
import { parseKanriNodeUri, resolveKanriNodeAttachment } from '../api'
import {
  COVER_GRADIENT_PRESETS,
  PAGE_ICON_PRESETS,
  type DocStageWidth,
  type EditableFrontmatter,
  type FrontmatterUpdatePatch,
  type ReadingStats,
} from '../utils/frontmatter'

export interface PageHeaderBarHandle {
  flushTitle: () => string | null
}

export interface PageHeaderBarProps {
  title: string
  frontmatter: EditableFrontmatter
  stats: ReadingStats
  versionNo?: number
  updatedAt?: string
  stageWidth: DocStageWidth
  editable: boolean
  canUploadCover?: boolean
  hideCover?: boolean
  compact?: boolean
  onTitleCommit: (nextTitle: string) => void
  onPatchFrontmatter: (patch: FrontmatterUpdatePatch) => void
  onStageWidthChange: (width: DocStageWidth) => void
  onUploadCoverImage?: (file: File) => Promise<string | null>
  onEnterToBody?: () => void
}

export const PageHeaderBar = forwardRef<PageHeaderBarHandle, PageHeaderBarProps>(
  function PageHeaderBar(
    {
      title,
      frontmatter,
      stats,
      versionNo,
      updatedAt,
      stageWidth,
      editable,
      canUploadCover = true,
      hideCover = false,
      compact = false,
      onTitleCommit,
      onPatchFrontmatter,
      onStageWidthChange,
      onUploadCoverImage,
      onEnterToBody,
    },
    ref,
  ) {
  const { t, i18n } = useTranslation('kanri')
  const displayTitle = frontmatter.title || title.replace(/\.(md|markdown|kdoc)$/i, '')
  const [titleDraft, setTitleDraft] = useState(displayTitle)
  const [editingTitle, setEditingTitle] = useState(false)
  const [propsOpen, setPropsOpen] = useState(false)
  const [coverPopoverOpen, setCoverPopoverOpen] = useState(false)
  const [iconPopoverOpen, setIconPopoverOpen] = useState(false)
  const [uploadingCover, setUploadingCover] = useState(false)
  const [newKey, setNewKey] = useState('')
  const [newVal, setNewVal] = useState('')
  const coverInputRef = useRef<HTMLInputElement | null>(null)
  const titleInputRef = useRef<HTMLInputElement | null>(null)
  const focusTitleHandledRef = useRef(false)
  const pendingSelectTitleRef = useRef(false)
  const editingTitleRef = useRef(editingTitle)
  editingTitleRef.current = editingTitle
  const titleDraftRef = useRef(titleDraft)
  titleDraftRef.current = titleDraft
  const displayTitleRef = useRef(displayTitle)
  displayTitleRef.current = displayTitle
  const onTitleCommitRef = useRef(onTitleCommit)
  onTitleCommitRef.current = onTitleCommit

  useImperativeHandle(
    ref,
    () => ({
      flushTitle: () => {
        if (!editingTitleRef.current) return null
        editingTitleRef.current = false
        setEditingTitle(false)
        const cleaned = titleDraftRef.current.trim()
        if (cleaned && cleaned !== displayTitleRef.current) {
          onTitleCommitRef.current(cleaned)
          return cleaned
        }
        return null
      },
    }),
    [],
  )

  useEffect(() => {
    if (!editingTitle && (typeof document === 'undefined' || document.activeElement !== titleInputRef.current)) {
      setTitleDraft(displayTitle)
    }
  }, [displayTitle, editingTitle])

  useEffect(() => {
    if (!editable || focusTitleHandledRef.current || typeof window === 'undefined') return
    const params = new URLSearchParams(window.location.search)
    if (params.get('focusTitle') !== '1') return

    focusTitleHandledRef.current = true
    pendingSelectTitleRef.current = true
    setTitleDraft(displayTitle)
    setEditingTitle(true)

    try {
      const url = new URL(window.location.href)
      url.searchParams.delete('focusTitle')
      const nextUrl = `${url.pathname}${url.search}${url.hash}`
      window.history.replaceState(window.history.state, '', nextUrl)
    } catch {
      // ignore history API failures in restricted contexts
    }
  }, [editable, displayTitle])

  useEffect(() => {
    if (!editingTitle || !pendingSelectTitleRef.current) return
    const input = titleInputRef.current
    if (!input) return
    pendingSelectTitleRef.current = false
    input.focus()
    input.select()
  }, [editingTitle])

  const coverVal = frontmatter.cover.trim()
  const isGradientCover = coverVal.startsWith('linear-gradient(')
  const coverNodeRef = parseKanriNodeUri(coverVal)

  const coverResolveQ = useQuery({
    queryKey: ['cloud-doc-cover', coverNodeRef?.spaceId, coverNodeRef?.nodeId],
    queryFn: ({ signal }) => resolveKanriNodeAttachment(coverNodeRef!, signal),
    enabled: Boolean(coverNodeRef),
    staleTime: 60_000,
  })

  const resolvedCoverUrl = coverNodeRef
    ? coverResolveQ.data?.previewUrl || coverResolveQ.data?.rawStreamUrl || ''
    : !isGradientCover && (coverVal.startsWith('http://') || coverVal.startsWith('https://'))
      ? coverVal
      : ''

  const handleCoverFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file || !onUploadCoverImage) return
    setUploadingCover(true)
    try {
      const uri = await onUploadCoverImage(file)
      if (uri) {
        onPatchFrontmatter({ cover: uri })
        setCoverPopoverOpen(false)
      }
    } finally {
      setUploadingCover(false)
    }
  }

  const commitTitle = () => {
    editingTitleRef.current = false
    setEditingTitle(false)
    const cleaned = titleDraftRef.current.trim()
    if (cleaned && cleaned !== displayTitleRef.current) {
      onTitleCommitRef.current(cleaned)
    }
  }

  const cycleWidth = () => {
    const next: DocStageWidth =
      stageWidth === 'reading' ? 'wide' : stageWidth === 'wide' ? 'full' : 'reading'
    onStageWidthChange(next)
    if (editable) onPatchFrontmatter({ width: next })
  }

  const widthLabel =
    stageWidth === 'full'
      ? t('cloudDocs.header.widthFull')
      : stageWidth === 'wide'
        ? t('cloudDocs.header.widthWide')
        : t('cloudDocs.header.widthReading')

  const trimmedSubtitle = frontmatter.subtitle.trim()
  const hasCustomProps = frontmatter.customFields.length > 0
  const showCover = Boolean(coverVal && !hideCover)

  if (compact) {
    return (
      <header
        className="flex flex-wrap items-center justify-between gap-3 border-b border-border/50 pb-2.5"
        data-testid="cloud-doc-page-header"
      >
        <div className="flex min-w-0 flex-1 items-center gap-2">
          {frontmatter.icon && (
            <span className="shrink-0 text-xl leading-none select-none">{frontmatter.icon}</span>
          )}
          {editable && editingTitle ? (
            <input
              ref={titleInputRef}
              type="text"
              value={titleDraft}
              onChange={(e) => {
                titleDraftRef.current = e.target.value
                setTitleDraft(e.target.value)
              }}
              onBlur={commitTitle}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter' || e.key === 'ArrowDown') {
                  e.preventDefault()
                  commitTitle()
                  onEnterToBody?.()
                }
                if (e.key === 'Escape') {
                  setTitleDraft(displayTitle)
                  setEditingTitle(false)
                }
              }}
              placeholder={t('cloudDocs.header.untitled')}
              autoFocus
              className="w-full min-w-0 bg-transparent text-lg font-bold tracking-tight text-foreground focus:outline-none sm:text-xl"
            />
          ) : (
            <h1
              onClick={() => {
                if (!editable) return
                setTitleDraft(displayTitle)
                setEditingTitle(true)
              }}
              className={cn(
                'truncate text-lg font-bold tracking-tight text-foreground sm:text-xl',
                editable && 'cursor-text rounded-md px-1 -mx-1 transition-colors hover:bg-muted/40',
              )}
            >
              {displayTitle || t('cloudDocs.header.untitled')}
            </h1>
          )}
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2 tabular-nums text-[11px] text-muted-foreground">
          <span>{t('cloudDocs.header.words', { count: stats.words })}</span>
          <span>·</span>
          <span>{t('cloudDocs.header.readTime', { minutes: stats.minutes })}</span>
          {versionNo !== undefined && (
            <Badge variant="outline" className="h-5 px-1.5 text-[10px] font-medium">
              {t('cloudDocs.header.version', { version: versionNo })}
            </Badge>
          )}
        </div>
      </header>
    )
  }

  return (
    <header
      className={cn(
        'group/header',
        editable ? 'space-y-3.5 border-b border-border/45 pb-5' : 'space-y-4 pb-6',
      )}
      data-testid="cloud-doc-page-header"
    >
      {/* Hidden cover upload input */}
      <input
        ref={coverInputRef}
        type="file"
        accept="image/*"
        className="hidden"
        onChange={(e) => void handleCoverFile(e)}
      />

      {/* Cover Banner */}
      {showCover && (
        <div
          className="group/cover relative h-44 w-full overflow-hidden rounded-2xl border border-border/50 bg-muted/40 sm:h-52"
          style={isGradientCover ? { background: coverVal } : undefined}
        >
          {resolvedCoverUrl && (
            <img
              src={resolvedCoverUrl}
              alt=""
              className="h-full w-full object-cover"
            />
          )}
          {editable && (
            <div className="absolute right-3 bottom-3 flex items-center gap-1.5 opacity-0 transition-opacity group-hover/cover:opacity-100 group-focus-within/cover:opacity-100">
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-7 gap-1 bg-background/85 text-xs backdrop-blur-sm"
                onClick={() => setCoverPopoverOpen(true)}
              >
                <ImagePlus className="size-3.5" />
                {t('cloudDocs.header.changeCover')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-7 bg-background/85 px-2 text-xs text-destructive backdrop-blur-sm hover:text-destructive"
                onClick={() => onPatchFrontmatter({ cover: '' })}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          )}
        </div>
      )}

      {/* Hover quick actions row (Edit mode only — hidden in calm read mode) */}
      {editable && (
        <div className="flex flex-wrap items-center justify-between gap-2 print:hidden">
          <div className="flex flex-wrap items-center gap-1 opacity-70 transition-opacity group-hover/header:opacity-100 group-focus-within/header:opacity-100">
            <Popover open={iconPopoverOpen} onOpenChange={setIconPopoverOpen}>
              <PopoverTrigger asChild>
                <button
                  type="button"
                  className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                >
                  <SmilePlus className="size-3.5" />
                  <span>
                    {frontmatter.icon
                      ? t('cloudDocs.header.changeIcon')
                      : t('cloudDocs.header.addIcon')}
                  </span>
                </button>
              </PopoverTrigger>
              <PopoverContent align="start" className="w-64 p-2.5">
                <div className="grid grid-cols-8 gap-1">
                  {PAGE_ICON_PRESETS.map((emoji) => (
                    <button
                      key={emoji}
                      type="button"
                      onClick={() => {
                        onPatchFrontmatter({ icon: emoji })
                        setIconPopoverOpen(false)
                      }}
                      className="flex size-7 items-center justify-center rounded-md text-base transition-colors hover:bg-muted"
                    >
                      {emoji}
                    </button>
                  ))}
                </div>
                {frontmatter.icon && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="mt-2 h-7 w-full text-xs text-muted-foreground"
                    onClick={() => {
                      onPatchFrontmatter({ icon: '' })
                      setIconPopoverOpen(false)
                    }}
                  >
                    {t('cloudDocs.header.removeIcon')}
                  </Button>
                )}
              </PopoverContent>
            </Popover>

            <Popover open={coverPopoverOpen} onOpenChange={setCoverPopoverOpen}>
              <PopoverTrigger asChild>
                <button
                  type="button"
                  className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                >
                  <ImagePlus className="size-3.5" />
                  <span>
                    {coverVal
                      ? t('cloudDocs.header.changeCover')
                      : t('cloudDocs.header.addCover')}
                  </span>
                </button>
              </PopoverTrigger>
              <PopoverContent align="start" className="w-72 space-y-3 p-3">
                <div className="space-y-1.5">
                  <p className="text-[11px] font-medium text-muted-foreground">
                    {t('cloudDocs.header.gradientPresets')}
                  </p>
                  <div className="grid grid-cols-3 gap-1.5">
                    {COVER_GRADIENT_PRESETS.map((preset) => (
                      <button
                        key={preset.id}
                        type="button"
                        style={{ background: preset.value }}
                        onClick={() => {
                          onPatchFrontmatter({ cover: preset.value })
                          setCoverPopoverOpen(false)
                        }}
                        className="h-10 rounded-lg border border-black/10 transition-transform hover:scale-[1.03]"
                        title={preset.label}
                      />
                    ))}
                  </div>
                </div>

                {canUploadCover && onUploadCoverImage && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={uploadingCover}
                    className="h-8 w-full gap-1.5 text-xs"
                    onClick={() => coverInputRef.current?.click()}
                  >
                    {uploadingCover ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Upload className="size-3.5" />
                    )}
                    {t('cloudDocs.header.uploadCover')}
                  </Button>
                )}

                {coverVal && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 w-full text-xs text-destructive hover:text-destructive"
                    onClick={() => {
                      onPatchFrontmatter({ cover: '' })
                      setCoverPopoverOpen(false)
                    }}
                  >
                    {t('cloudDocs.header.removeCover')}
                  </Button>
                )}
              </PopoverContent>
            </Popover>

            <button
              type="button"
              onClick={cycleWidth}
              className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              title={widthLabel}
            >
              {stageWidth === 'full' ? (
                <Maximize2 className="size-3.5" />
              ) : (
                <Columns3 className="size-3.5" />
              )}
              <span>{widthLabel}</span>
            </button>

            <button
              type="button"
              onClick={() => setPropsOpen((o) => !o)}
              className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              {propsOpen ? (
                <ChevronDown className="size-3.5" />
              ) : (
                <ChevronRight className="size-3.5" />
              )}
              <span>{t('cloudDocs.header.properties')}</span>
              {hasCustomProps && (
                <span className="tabular-nums text-[10px] opacity-75">
                  ({frontmatter.customFields.length})
                </span>
              )}
            </button>
          </div>

          {/* Reading stats & version */}
          <div className="flex flex-wrap items-center gap-2 tabular-nums text-[11px] text-muted-foreground">
            <span>{t('cloudDocs.header.words', { count: stats.words })}</span>
            <span>·</span>
            <span>{t('cloudDocs.header.readTime', { minutes: stats.minutes })}</span>
            {versionNo !== undefined && (
              <Badge variant="outline" className="h-5 px-1.5 text-[10px] font-medium">
                {t('cloudDocs.header.version', { version: versionNo })}
              </Badge>
            )}
            {updatedAt && (
              <span className="hidden sm:inline">{formatDateTime(updatedAt, i18n.language)}</span>
            )}
          </div>
        </div>
      )}

      {/* Icon + Inline Editable Title */}
      <div className="flex items-start gap-3">
        {frontmatter.icon && (
          <button
            type="button"
            disabled={!editable}
            onClick={() => editable && setIconPopoverOpen(true)}
            className="mt-1 text-4xl leading-none select-none transition-transform hover:scale-105 disabled:cursor-default disabled:hover:scale-100"
          >
            {frontmatter.icon}
          </button>
        )}

        <div className="min-w-0 flex-1 space-y-2">
          {editable && editingTitle ? (
            <input
              ref={titleInputRef}
              type="text"
              value={titleDraft}
              onChange={(e) => {
                titleDraftRef.current = e.target.value
                setTitleDraft(e.target.value)
              }}
              onBlur={commitTitle}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter' || e.key === 'ArrowDown') {
                  e.preventDefault()
                  commitTitle()
                  onEnterToBody?.()
                }
                if (e.key === 'Escape') {
                  setTitleDraft(displayTitle)
                  setEditingTitle(false)
                }
              }}
              placeholder={t('cloudDocs.header.untitled')}
              autoFocus
              className="w-full bg-transparent text-3xl leading-[1.2] font-bold tracking-tight text-foreground focus:outline-none sm:text-[34px]"
            />
          ) : (
            <h1
              onClick={() => {
                if (!editable) return
                setTitleDraft(displayTitle)
                setEditingTitle(true)
              }}
              className={cn(
                'text-3xl leading-[1.2] font-bold tracking-tight text-foreground [text-wrap:balance] sm:text-[34px]',
                editable && 'cursor-text rounded-md transition-colors hover:bg-muted/40',
              )}
            >
              {displayTitle || t('cloudDocs.header.untitled')}
            </h1>
          )}

          {editable ? (
            <input
              type="text"
              value={frontmatter.subtitle}
              onChange={(e) => onPatchFrontmatter({ subtitle: e.target.value })}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter' || e.key === 'ArrowDown') {
                  e.preventDefault()
                  onEnterToBody?.()
                }
              }}
              placeholder={t('cloudDocs.header.subtitlePlaceholder')}
              className="w-full bg-transparent text-[15px] leading-relaxed text-muted-foreground placeholder:text-muted-foreground/45 focus:outline-none"
            />
          ) : (
            trimmedSubtitle && (
              <p className="text-[15px] leading-relaxed text-muted-foreground">
                {frontmatter.subtitle}
              </p>
            )
          )}
        </div>
      </div>

      {/* Quiet Editorial Metadata Strip (Read mode only) */}
      {!editable && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/50 pt-1 pb-4 text-xs text-muted-foreground">
          <div className="flex flex-wrap items-center gap-2 tabular-nums">
            <span>{t('cloudDocs.header.words', { count: stats.words })}</span>
            <span aria-hidden="true">·</span>
            <span>{t('cloudDocs.header.readTime', { minutes: stats.minutes })}</span>
            {versionNo !== undefined && (
              <Badge variant="outline" className="h-5 px-1.5 text-[10px] font-medium">
                {t('cloudDocs.header.version', { version: versionNo })}
              </Badge>
            )}
            {updatedAt && (
              <>
                <span aria-hidden="true" className="hidden sm:inline">
                  ·
                </span>
                <span className="hidden sm:inline">{formatDateTime(updatedAt, i18n.language)}</span>
              </>
            )}
          </div>

          <div className="flex items-center gap-1 print:hidden">
            <button
              type="button"
              onClick={cycleWidth}
              className="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              title={widthLabel}
            >
              {stageWidth === 'full' ? (
                <Maximize2 className="size-3" />
              ) : (
                <Columns3 className="size-3" />
              )}
              <span>{widthLabel}</span>
            </button>

            {hasCustomProps && (
              <button
                type="button"
                onClick={() => setPropsOpen((o) => !o)}
                className="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              >
                {propsOpen ? (
                  <ChevronDown className="size-3" />
                ) : (
                  <ChevronRight className="size-3" />
                )}
                <span>{t('cloudDocs.header.properties')}</span>
                <span className="tabular-nums text-[10px] opacity-75">
                  ({frontmatter.customFields.length})
                </span>
              </button>
            )}
          </div>
        </div>
      )}

      {/* Collapsible YAML Frontmatter Properties Panel */}
      {propsOpen && (editable || hasCustomProps) && (
        <div className="space-y-2.5 rounded-xl border border-border/75 bg-muted/20 p-3 text-xs">
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-1.5 font-semibold text-foreground/85">
              <Sparkles className="size-3.5 text-primary" />
              {t('cloudDocs.header.customProps')}
            </span>
          </div>

          {frontmatter.parseError && (
            <p className="rounded-md bg-amber-500/10 px-2.5 py-1.5 text-amber-800 dark:text-amber-300">
              {t('cloudDocs.header.yamlError')}
            </p>
          )}

          {frontmatter.customFields.length > 0 && (
            <div className="space-y-1.5">
              {frontmatter.customFields.map((field, idx) => (
                <div key={`${field.key}-${idx}`} className="flex items-center gap-2">
                  <span className="w-32 shrink-0 truncate font-mono text-[11px] text-muted-foreground">
                    {field.key}
                  </span>
                  {editable ? (
                    <>
                      <Input
                        value={Array.isArray(field.value) ? field.value.join(', ') : String(field.value)}
                        onChange={(e) => {
                          const next = [...frontmatter.customFields]
                          next[idx] = {
                            ...field,
                            value:
                              field.valueType === 'list'
                                ? e.target.value
                                    .split(',')
                                    .map((s) => s.trim())
                                    .filter(Boolean)
                                : e.target.value,
                          }
                          onPatchFrontmatter({ customFields: next })
                        }}
                        className="h-7 flex-1 text-xs"
                      />
                      <button
                        type="button"
                        onClick={() => {
                          onPatchFrontmatter({
                            customFields: frontmatter.customFields.filter((_, i) => i !== idx),
                          })
                        }}
                        className="rounded p-1 text-muted-foreground hover:text-destructive"
                      >
                        <X className="size-3.5" />
                      </button>
                    </>
                  ) : (
                    <span className="truncate text-foreground">
                      {Array.isArray(field.value) ? field.value.join(', ') : String(field.value)}
                    </span>
                  )}
                </div>
              ))}
            </div>
          )}

          {editable && !frontmatter.parseError && (
            <form
              className="flex items-center gap-1.5 pt-1"
              onSubmit={(e) => {
                e.preventDefault()
                const k = newKey.trim()
                if (!k) return
                onPatchFrontmatter({
                  customFields: [
                    ...frontmatter.customFields.filter((f) => f.key !== k),
                    { key: k, valueType: 'string', value: newVal.trim() },
                  ],
                })
                setNewKey('')
                setNewVal('')
              }}
            >
              <Input
                value={newKey}
                onChange={(e) => setNewKey(e.target.value)}
                placeholder={t('cloudDocs.header.propKey')}
                className="h-7 w-32 font-mono text-xs"
              />
              <Input
                value={newVal}
                onChange={(e) => setNewVal(e.target.value)}
                placeholder={t('cloudDocs.header.propValue')}
                className="h-7 flex-1 text-xs"
              />
              <Button type="submit" size="sm" variant="outline" className="h-7 gap-1 px-2 text-xs">
                <Plus className="size-3" />
                {t('cloudDocs.header.addProp')}
              </Button>
            </form>
          )}
        </div>
      )}
    </header>
  )
})
