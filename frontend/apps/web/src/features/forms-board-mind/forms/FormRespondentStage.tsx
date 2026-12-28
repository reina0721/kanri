'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Controller, useForm, useWatch, type Resolver } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  ExternalLink,
  Eye,
  History,
  Loader2,
  Monitor,
  RotateCcw,
  Send,
  Smartphone,
  X,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import '../i18n'
import {
  buildPageZodSchema,
  evaluateFormLogic,
  sanitizeStandaloneAnswers,
  type ValidationFailure,
} from './logic'
import { QuestionControl } from './QuestionControl'
import {
  COVER_GRADIENT_PRESETS,
  type FormDefinition,
  type FormPublishStatus,
  type FormQuestion,
  type ThankYouConfig,
} from './types'

export type FormRespondentStageMode = 'live' | 'studio_dry_run' | 'url_draft_preview'

export interface FormRespondentStageForm {
  formId: string
  title: string
  mode: FormDefinition['mode']
  status?: FormPublishStatus
  headerConfig: FormDefinition['headerConfig']
  pages: FormDefinition['pages']
  questions: FormDefinition['questions']
  logicRules: FormDefinition['logicRules']
  thankYouConfig?: ThankYouConfig
}

export interface FormRespondentStageProps {
  mode: FormRespondentStageMode
  form: FormRespondentStageForm
  publicShareToken?: string
  publicPassword?: string
  initialAnswers?: Record<string, unknown>
  showMySubmissionsButton?: boolean
  onOpenMySubmissions?: () => void
  onLiveSubmit?: (
    answers: Record<string, unknown>,
    durationSeconds: number,
  ) => Promise<{ id: string }>
  onOpenNewTabPreview?: () => void | Promise<void>
  onClose?: () => void
  initialViewport?: 'desktop' | 'mobile'
}

function draftStorageKey(token: string): string {
  return `kanri-form-draft:${token}`
}

export function FormRespondentStage({
  mode,
  form,
  publicShareToken,
  publicPassword,
  initialAnswers,
  showMySubmissionsButton = false,
  onOpenMySubmissions,
  onLiveSubmit,
  onOpenNewTabPreview,
  onClose,
  initialViewport = 'desktop',
}: FormRespondentStageProps) {
  const { t } = useTranslation('kanri')
  const isDryRun = mode === 'studio_dry_run' || mode === 'url_draft_preview'

  const [viewport, setViewport] = useState<'desktop' | 'mobile'>(initialViewport)
  const [currentPageIdx, setCurrentPageIdx] = useState(0)
  const [draftRestored, setDraftRestored] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [openingNewTab, setOpeningNewTab] = useState(false)
  const [submittedReceipt, setSubmittedReceipt] = useState<{
    id: string
    thankTitle?: string
    thankMessage?: string
    redirectUrl?: string
  } | null>(null)

  const startedAtRef = useRef<number>(Date.now())
  const submittingRef = useRef(false)
  const visibleQuestionsRef = useRef<FormQuestion[]>([])
  const stageRootRef = useRef<HTMLDivElement | null>(null)

  const translateFailure = useCallback(
    (failure: ValidationFailure) =>
      t(`fbmForms.respondent.validation.${failure.key}`, failure.params),
    [t],
  )

  const resolver: Resolver<Record<string, unknown>> = useCallback(
    (values, context, options) => {
      const schema = buildPageZodSchema(visibleQuestionsRef.current, translateFailure)
      return zodResolver(schema)(values, context, options)
    },
    [translateFailure],
  )

  const loadInitialDefaults = useCallback((): Record<string, unknown> => {
    const base = initialAnswers ? { ...initialAnswers } : {}
    if (mode !== 'live' || !publicShareToken || typeof window === 'undefined') {
      return base
    }
    try {
      const raw = window.localStorage.getItem(draftStorageKey(publicShareToken))
      if (raw) {
        const parsed = JSON.parse(raw) as Record<string, unknown>
        if (parsed && typeof parsed === 'object' && Object.keys(parsed).length > 0) {
          return { ...base, ...parsed }
        }
      }
    } catch {
      // ignore localStorage errors
    }
    return base
  }, [initialAnswers, mode, publicShareToken])

  const initialDefaultValues = useMemo(
    () => loadInitialDefaults(),
    // Intentionally compute once on mount so live typing doesn't reset defaults
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  )

  const {
    control,
    getValues,
    reset,
    trigger,
    clearErrors,
    formState: { errors },
  } = useForm<Record<string, unknown>>({
    defaultValues: initialDefaultValues,
    mode: 'onTouched',
    reValidateMode: 'onChange',
    resolver,
  })

  // Detect whether a live localStorage draft was restored on mount
  useEffect(() => {
    if (mode !== 'live' || !publicShareToken || typeof window === 'undefined') {
      setDraftRestored(false)
      return
    }
    try {
      const raw = window.localStorage.getItem(draftStorageKey(publicShareToken))
      if (raw) {
        const parsed = JSON.parse(raw) as Record<string, unknown>
        if (parsed && typeof parsed === 'object' && Object.keys(parsed).length > 0) {
          setDraftRestored(true)
          return
        }
      }
    } catch {
      // ignore
    }
    setDraftRestored(false)
  }, [mode, publicShareToken])

  const watchedAnswers = useWatch({ control }) ?? {}

  // Persist draft to localStorage ONLY in 'live' mode (zero localStorage collision in preview modes)
  useEffect(() => {
    if (
      mode !== 'live' ||
      !publicShareToken ||
      submittedReceipt ||
      typeof window === 'undefined'
    ) {
      return
    }
    try {
      if (Object.keys(watchedAnswers).length > 0) {
        window.localStorage.setItem(
          draftStorageKey(publicShareToken),
          JSON.stringify(watchedAnswers),
        )
      }
    } catch {
      // ignore quota errors
    }
  }, [mode, publicShareToken, submittedReceipt, watchedAnswers])

  const computed = useMemo(() => {
    const defaultPage = { pageId: 'page_1', title: 'Page 1', orderIndex: 0 }
    const allPages =
      form.pages.length > 0
        ? [...form.pages].sort((a, b) => a.orderIndex - b.orderIndex)
        : [defaultPage]
    const firstPageId = allPages[0]?.pageId ?? defaultPage.pageId
    const safeIdx = Math.min(currentPageIdx, allPages.length - 1)
    const activePage = allPages[safeIdx] ?? defaultPage
    const activePageQIds = new Set(
      form.questions
        .filter((q) => (q.pageId || firstPageId) === activePage.pageId)
        .map((q) => q.questionId),
    )
    const logic = evaluateFormLogic(form.logicRules, watchedAnswers, activePageQIds)
    const visiblePages = allPages.filter((p) => !logic.hiddenPageIds.has(p.pageId))
    const finalPages = visiblePages.length > 0 ? visiblePages : allPages
    const currentVisibleIdx = Math.max(0, Math.min(currentPageIdx, finalPages.length - 1))
    const currentPage = finalPages[currentVisibleIdx] ?? defaultPage
    const visibleQuestions = form.questions
      .filter((q) => (q.pageId || firstPageId) === currentPage.pageId)
      .filter((q) => !logic.hiddenQuestionIds.has(q.questionId))
      .sort((a, b) => a.orderIndex - b.orderIndex)

    return {
      pages: finalPages,
      currentPage,
      currentVisibleIdx,
      visibleQuestions,
      logic,
    }
  }, [currentPageIdx, form.logicRules, form.pages, form.questions, watchedAnswers])

  visibleQuestionsRef.current = computed.visibleQuestions

  const focusFirstInvalidQuestion = useCallback((invalidIds: string[]) => {
    const firstId = invalidIds[0]
    if (!firstId || typeof document === 'undefined') return
    const container =
      stageRootRef.current?.querySelector<HTMLElement>(`[data-form-question-id="${firstId}"]`) ??
      document.getElementById(`form-q-${firstId}`)
    if (!container) return
    container.scrollIntoView({ behavior: 'smooth', block: 'center' })
    requestAnimationFrame(() => {
      const target =
        container.querySelector<HTMLElement>('[aria-invalid="true"]') ??
        container.querySelector<HTMLElement>('input, textarea, select, button')
      target?.focus({ preventScroll: true })
    })
  }, [])

  const validateCurrentPage = useCallback(async (): Promise<boolean> => {
    const fieldIds = computed.visibleQuestions
      .filter((q) => q.type !== 'section_divider')
      .map((q) => q.questionId)
    if (fieldIds.length === 0) return true
    const ok = await trigger(fieldIds)
    if (!ok) {
      // Inspect schema directly to find the ordered first invalid question on this page
      const schema = buildPageZodSchema(computed.visibleQuestions, translateFailure)
      const parsed = schema.safeParse(getValues())
      if (!parsed.success) {
        const invalidIds = parsed.error.issues
          .map((issue) => String(issue.path[0] ?? ''))
          .filter(Boolean)
        focusFirstInvalidQuestion(invalidIds)
      }
      return false
    }
    return true
  }, [computed.visibleQuestions, focusFirstInvalidQuestion, getValues, translateFailure, trigger])

  const resetFormState = useCallback(
    (clearSavedDraft = true) => {
      setSubmittedReceipt(null)
      setCurrentPageIdx(0)
      startedAtRef.current = Date.now()
      clearErrors()
      reset(initialAnswers ? { ...initialAnswers } : {})
      if (mode === 'live' && clearSavedDraft && publicShareToken && typeof window !== 'undefined') {
        setDraftRestored(false)
        try {
          window.localStorage.removeItem(draftStorageKey(publicShareToken))
        } catch {
          // ignore
        }
      }
    },
    [clearErrors, initialAnswers, mode, publicShareToken, reset],
  )

  const handleFinalSubmit = useCallback(async () => {
    if (submittingRef.current) return
    const ok = await validateCurrentPage()
    if (!ok) return

    if (isDryRun) {
      setSubmittedReceipt({
        id: 'PREVIEW-DRY-RUN',
        thankTitle: form.thankYouConfig?.title,
        thankMessage: form.thankYouConfig?.message,
        redirectUrl: form.thankYouConfig?.redirectUrl,
      })
      return
    }

    if (!onLiveSubmit) return
    submittingRef.current = true
    setSubmitting(true)
    try {
      const durationSeconds = Math.max(1, Math.round((Date.now() - startedAtRef.current) / 1000))
      const sanitized = sanitizeStandaloneAnswers(getValues())
      const result = await onLiveSubmit(sanitized, durationSeconds)
      if (publicShareToken && typeof window !== 'undefined') {
        try {
          window.localStorage.removeItem(draftStorageKey(publicShareToken))
        } catch {
          // ignore
        }
      }
      setDraftRestored(false)
      setSubmittedReceipt({
        id: result.id,
        thankTitle: form.thankYouConfig?.title,
        thankMessage: form.thankYouConfig?.message,
        redirectUrl: form.thankYouConfig?.redirectUrl,
      })
    } finally {
      submittingRef.current = false
      setSubmitting(false)
    }
  }, [
    form.thankYouConfig?.message,
    form.thankYouConfig?.redirectUrl,
    form.thankYouConfig?.title,
    getValues,
    isDryRun,
    onLiveSubmit,
    publicShareToken,
    validateCurrentPage,
  ])

  const handleNextPage = useCallback(async () => {
    const ok = await validateCurrentPage()
    if (!ok) return
    const { logic, pages, currentVisibleIdx } = computed
    if (logic.jumpToEnd) {
      await handleFinalSubmit()
      return
    }
    if (logic.jumpTargetPageId) {
      const targetIdx = pages.findIndex((p) => p.pageId === logic.jumpTargetPageId)
      if (targetIdx >= 0) {
        setCurrentPageIdx(targetIdx)
        stageRootRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
        if (mode !== 'studio_dry_run') window.scrollTo({ top: 0, behavior: 'smooth' })
        return
      }
    }
    if (currentVisibleIdx < pages.length - 1) {
      setCurrentPageIdx(currentVisibleIdx + 1)
      stageRootRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
      if (mode !== 'studio_dry_run') window.scrollTo({ top: 0, behavior: 'smooth' })
    }
  }, [computed, handleFinalSubmit, mode, validateCurrentPage])

  const handleOpenNewTab = async () => {
    if (!onOpenNewTabPreview) return
    setOpeningNewTab(true)
    try {
      await onOpenNewTabPreview()
    } finally {
      setOpeningNewTab(false)
    }
  }

  const coverGradient =
    form.headerConfig.coverValue ||
    COVER_GRADIENT_PRESETS[0]?.gradient ||
    'linear-gradient(135deg, #f06e8e 0%, #f59e0b 100%)'
  const accentHex = form.headerConfig.accentHex || '#3370ff'
  const { pages, currentPage, currentVisibleIdx, visibleQuestions, logic } = computed
  const totalPages = pages.length
  const isLastPage = currentVisibleIdx >= totalPages - 1 || logic.jumpToEnd
  const progressPct = Math.round(((currentVisibleIdx + 1) / totalPages) * 100)
  const isMobileViewport = mode === 'studio_dry_run' && viewport === 'mobile'

  // ---- PREVIEW TOP BANNER (for studio_dry_run & url_draft_preview) ----
  const previewBanner =
    mode === 'url_draft_preview' ? (
      <div
        className="sticky top-0 z-30 border-b border-amber-300/80 bg-amber-50/95 px-4 py-2.5 text-amber-950 backdrop-blur-sm dark:border-amber-800/70 dark:bg-amber-950/90 dark:text-amber-100"
        data-testid="form-preview-banner"
      >
        <div className="mx-auto flex max-w-2xl flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 text-xs font-medium">
            <Eye className="size-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>{t('fbmForms.preview.urlBanner')}</span>
            {form.status && (
              <Badge
                variant="outline"
                className="border-amber-400/70 bg-amber-100/70 text-[11px] text-amber-900 dark:border-amber-700 dark:bg-amber-900/50 dark:text-amber-100"
              >
                {t(`fbmForms.status.${form.status}`)}
              </Badge>
            )}
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 gap-1.5 border-amber-400/70 bg-white/80 text-xs text-amber-950 hover:bg-amber-100 dark:border-amber-700 dark:bg-amber-900/40 dark:text-amber-100 dark:hover:bg-amber-900"
            onClick={() => resetFormState(false)}
          >
            <RotateCcw className="size-3.5" />
            {t('fbmForms.preview.resetPreview')}
          </Button>
        </div>
      </div>
    ) : mode === 'studio_dry_run' ? (
      <div
        className="sticky top-0 z-30 flex flex-wrap items-center justify-between gap-2 border-b bg-card px-4 py-2.5 shadow-2xs"
        data-testid="studio-preview-header"
      >
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="secondary" className="gap-1 bg-amber-500/15 text-amber-700 dark:text-amber-300">
            <Eye className="size-3" />
            {t('fbmForms.preview.dryRunBadge')}
          </Badge>
          <span className="hidden text-xs text-muted-foreground sm:inline">
            {t('fbmForms.preview.dryRunHint')}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-0.5 rounded-lg border bg-muted/40 p-0.5">
            <button
              type="button"
              onClick={() => setViewport('desktop')}
              className={cn(
                'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer',
                viewport === 'desktop'
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Monitor className="size-3.5" />
              <span className="hidden sm:inline">{t('fbmForms.stage.desktop')}</span>
            </button>
            <button
              type="button"
              onClick={() => setViewport('mobile')}
              className={cn(
                'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer',
                viewport === 'mobile'
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Smartphone className="size-3.5" />
              <span className="hidden sm:inline">{t('fbmForms.stage.mobile')}</span>
            </button>
          </div>

          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 gap-1.5 text-xs"
            onClick={() => resetFormState(false)}
          >
            <RotateCcw className="size-3.5" />
            {t('fbmForms.preview.resetPreview')}
          </Button>

          {onOpenNewTabPreview && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={openingNewTab}
              className="h-7 gap-1.5 text-xs"
              onClick={() => void handleOpenNewTab()}
            >
              {openingNewTab ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <ExternalLink className="size-3.5" />
              )}
              {t('fbmForms.preview.openInNewTab')}
            </Button>
          )}

          {onClose && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-7"
              onClick={onClose}
              aria-label={t('common.close')}
            >
              <X className="size-4" />
            </Button>
          )}
        </div>
      </div>
    ) : null

  // ---- THANK YOU RECEIPT SCREEN ----
  if (submittedReceipt) {
    return (
      <div
        ref={stageRootRef}
        className={cn(
          'flex flex-col bg-muted/20',
          mode === 'studio_dry_run' ? 'h-full overflow-y-auto' : 'min-h-dvh',
        )}
      >
        {previewBanner}
        <div className="flex flex-1 items-center justify-center p-4">
          <Card className="w-full max-w-lg text-center shadow-md">
            <CardHeader className="pb-4">
              <div className="mx-auto mb-3 flex size-14 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-600 dark:text-emerald-400">
                <CheckCircle2 className="size-8" />
              </div>
              <CardTitle className="text-xl">
                {submittedReceipt.thankTitle || t('fbmForms.respondent.defaultThankTitle')}
              </CardTitle>
              <CardDescription className="text-sm leading-relaxed">
                {submittedReceipt.thankMessage || t('fbmForms.respondent.defaultThankMsg')}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="inline-flex items-center gap-2 rounded-full border bg-muted/40 px-3 py-1 font-mono text-xs text-muted-foreground">
                <span>#{submittedReceipt.id}</span>
              </div>

              {isDryRun && (
                <p className="text-xs text-amber-700 dark:text-amber-400">
                  {t('fbmForms.preview.receiptDryRunNote')}
                </p>
              )}

              <div className="flex flex-wrap items-center justify-center gap-2 pt-2">
                {!isDryRun && submittedReceipt.redirectUrl && (
                  <Button asChild className="gap-1.5">
                    <a
                      href={submittedReceipt.redirectUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      <ExternalLink className="size-4" />
                      {t('fbmForms.respondent.goRedirect')}
                    </a>
                  </Button>
                )}

                {!isDryRun && showMySubmissionsButton && onOpenMySubmissions && (
                  <Button
                    type="button"
                    variant="outline"
                    className="gap-1.5"
                    onClick={onOpenMySubmissions}
                  >
                    <History className="size-4" />
                    {t('fbmForms.respondent.viewMySubmissions')}
                  </Button>
                )}

                <Button
                  type="button"
                  variant={isDryRun ? 'default' : 'ghost'}
                  className="gap-1.5"
                  onClick={() => resetFormState(true)}
                >
                  <RotateCcw className="size-4" />
                  {isDryRun
                    ? t('fbmForms.preview.tryAgainBtn')
                    : t('fbmForms.respondent.submitAnother')}
                </Button>
              </div>
            </CardContent>
          </Card>
        </div>
      </div>
    )
  }

  return (
    <div
      ref={stageRootRef}
      className={cn(
        'flex flex-col bg-muted/25',
        mode === 'studio_dry_run' ? 'h-full overflow-y-auto' : 'min-h-dvh',
      )}
      data-testid={mode === 'studio_dry_run' ? 'studio-dry-run-stage' : 'public-form-page'}
    >
      {previewBanner}

      <div className="flex-1 px-4 py-6 sm:py-8">
        <div
          className={cn(
            'mx-auto space-y-4 transition-all duration-200',
            isMobileViewport
              ? 'max-w-[375px] rounded-[28px] border-4 border-foreground/15 bg-background p-3.5 shadow-xl'
              : 'max-w-2xl',
          )}
        >
          {/* Cover Header */}
          <div className="overflow-hidden rounded-2xl border bg-card shadow-sm">
            <div className="h-28 w-full" style={{ background: coverGradient }} />
            <div className="space-y-2 p-6">
              <div className="flex items-center justify-between gap-2">
                <h1 className="text-2xl font-bold tracking-tight text-foreground">
                  {form.title || t('fbmForms.untitled')}
                </h1>
                {!isDryRun && showMySubmissionsButton && onOpenMySubmissions && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-8 gap-1.5 text-xs"
                    onClick={onOpenMySubmissions}
                  >
                    <History className="size-3.5" />
                    {t('fbmForms.respondent.viewMySubmissions')}
                  </Button>
                )}
              </div>
              {form.headerConfig.intro && (
                <p className="whitespace-pre-wrap text-sm leading-relaxed text-muted-foreground">
                  {form.headerConfig.intro}
                </p>
              )}
            </div>

            {/* Multi-page Progress Bar */}
            {totalPages > 1 && (
              <div className="border-t bg-muted/20 px-6 py-3">
                <div className="mb-1.5 flex items-center justify-between text-xs text-muted-foreground">
                  <span className="font-medium text-foreground">{currentPage.title}</span>
                  <span className="tabular-nums">
                    {t('fbmForms.respondent.progress', {
                      current: currentVisibleIdx + 1,
                      total: totalPages,
                    })}
                  </span>
                </div>
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    className="h-full rounded-full transition-all duration-300"
                    style={{ width: `${progressPct}%`, backgroundColor: accentHex }}
                  />
                </div>
              </div>
            )}
          </div>

          {/* Restored Draft Notice (Live mode only) */}
          {mode === 'live' && draftRestored && (
            <div className="flex items-center justify-between gap-2 rounded-xl border border-primary/20 bg-primary/5 px-4 py-2.5 text-xs text-primary">
              <span>{t('fbmForms.respondent.draftRestored')}</span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs"
                onClick={() => resetFormState(true)}
              >
                {t('fbmForms.respondent.clearDraft')}
              </Button>
            </div>
          )}

          {/* Visible Questions */}
          {visibleQuestions.length === 0 ? (
            <div className="rounded-2xl border border-dashed bg-card/70 px-6 py-12 text-center text-sm text-muted-foreground">
              {t('fbmForms.stage.emptyPage')}
            </div>
          ) : (
            <div className="space-y-4">
              {visibleQuestions.map((q, idx) => {
                const rawErr = errors[q.questionId]
                const errorMessage =
                  rawErr && typeof rawErr.message === 'string' ? rawErr.message : null

                return (
                  <div
                    key={q.questionId}
                    id={`form-q-${q.questionId}`}
                    data-form-question-id={q.questionId}
                    className={cn(
                      'rounded-2xl border bg-card p-5 shadow-2xs transition-colors',
                      errorMessage && 'border-destructive/60 ring-1 ring-destructive/20',
                    )}
                  >
                    {q.type !== 'section_divider' && (
                      <div className="mb-3">
                        <div className="flex items-baseline gap-1.5">
                          <span className="tabular-nums text-xs font-semibold text-muted-foreground">
                            {idx + 1}.
                          </span>
                          <span className="text-sm font-semibold text-foreground">{q.title}</span>
                          {q.required && (
                            <span className="text-sm font-bold text-destructive">*</span>
                          )}
                        </div>
                        {q.description && (
                          <p className="mt-1 text-xs text-muted-foreground">{q.description}</p>
                        )}
                      </div>
                    )}

                    <Controller
                      control={control}
                      name={q.questionId}
                      render={({ field }) => (
                        <QuestionControl
                          question={q}
                          value={field.value}
                          onChange={(val) => {
                            field.onChange(val)
                            if (errorMessage) {
                              void trigger(q.questionId)
                            }
                          }}
                          onBlur={field.onBlur}
                          compact={isMobileViewport}
                          publicShareToken={isDryRun ? undefined : publicShareToken}
                          publicPassword={isDryRun ? undefined : publicPassword}
                          dryRun={isDryRun}
                          invalid={Boolean(errorMessage)}
                          accentHex={accentHex}
                          errorText={errorMessage}
                        />
                      )}
                    />
                  </div>
                )
              })}
            </div>
          )}

          {/* Footer Navigation */}
          <div className="flex items-center justify-between gap-3 pt-2">
            <div>
              {currentVisibleIdx > 0 && (
                <Button
                  type="button"
                  variant="outline"
                  className="gap-1.5"
                  onClick={() => {
                    setCurrentPageIdx((p) => Math.max(0, p - 1))
                    stageRootRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
                    if (mode !== 'studio_dry_run') window.scrollTo({ top: 0, behavior: 'smooth' })
                  }}
                >
                  <ArrowLeft className="size-4" />
                  {t('fbmForms.respondent.prevPage')}
                </Button>
              )}
            </div>

            {isLastPage ? (
              <Button
                type="button"
                disabled={submitting}
                onClick={() => void handleFinalSubmit()}
                className="gap-1.5 px-6"
                style={{ backgroundColor: accentHex }}
              >
                {submitting ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Send className="size-4" />
                )}
                {submitting
                  ? t('fbmForms.respondent.submitting')
                  : isDryRun
                    ? t('fbmForms.preview.simulateSubmitBtn')
                    : t('fbmForms.respondent.submitBtn')}
              </Button>
            ) : (
              <Button
                type="button"
                onClick={() => void handleNextPage()}
                className="gap-1.5 px-6"
                style={{ backgroundColor: accentHex }}
              >
                {t('fbmForms.respondent.nextPage')}
                <ArrowRight className="size-4" />
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
