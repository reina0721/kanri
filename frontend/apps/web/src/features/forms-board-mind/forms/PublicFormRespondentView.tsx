'use client'

import React, { useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  ExternalLink,
  KeyRound,
  ListChecks,
  Loader2,
  Lock,
  LogIn,
  PauseCircle,
  RotateCcw,
  Send,
  Table2,
  Users,
} from 'lucide-react'
import { toast } from 'sonner'
import { KanriApiError, mapApiError } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { formatDateTime } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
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
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  getPublicBitableForm,
  getPublicStandaloneForm,
  listMyPublicFormSubmissions,
  submitPublicBitableForm,
  submitPublicStandaloneForm,
} from '../api'
import '../i18n'
import { FormRespondentStage } from './FormRespondentStage'
import { extractPrefillAnswers } from './logic'
import type {
  BitableFieldSchema,
  BitablePublicFormView,
  FormEffectiveState,
  FormSubmission,
  PublicFormView,
} from './types'

export interface PublicFormRespondentViewProps {
  token: string
  isPreviewRequested?: boolean
}

type ResolvedPublicPayload =
  | { kind: 'standalone'; form: PublicFormView }
  | { kind: 'bitable'; form: BitablePublicFormView }
  | { kind: 'password_required'; wrongPassword?: boolean }
  | { kind: 'auth_required' }
  | { kind: 'closed'; effectiveState?: FormEffectiveState; opensAt?: number; closesAt?: number }
  | { kind: 'limit_reached' }
  | { kind: 'not_found' }
  | { kind: 'error'; message: string }

function guestTicketStorageKey(token: string): string {
  return `kanri-form-guest:${token}`
}

function getOrCreateGuestTicket(token: string): string {
  if (typeof window === 'undefined') return ''
  try {
    const existing = window.localStorage.getItem(guestTicketStorageKey(token))
    if (existing) return existing
    const ticket = `gt_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`
    window.localStorage.setItem(guestTicketStorageKey(token), ticket)
    return ticket
  } catch {
    return ''
  }
}

const NON_EDITABLE_BITABLE_FIELD_TYPES = new Set([
  'formula',
  'rollup',
  'lookup',
  'created_at',
  'updated_at',
  'created_by',
  'auto_number',
])

function resolveEffectiveState(view: PublicFormView): FormEffectiveState {
  if (view.effectiveState) return view.effectiveState
  if (view.status === 'collecting') {
    const now = Date.now()
    if (view.opensAt && view.opensAt > now) return 'scheduled'
    if (view.closesAt && view.closesAt > 0 && view.closesAt <= now) return 'expired'
    return 'accepting'
  }
  if (view.status === 'paused') return 'paused'
  if (view.status === 'draft') return 'draft'
  return 'closed'
}

export function PublicFormRespondentView({
  token,
  isPreviewRequested = false,
}: PublicFormRespondentViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const { session } = useBootstrap()

  const [passwordInput, setPasswordInput] = useState('')
  const [submittedPassword, setSubmittedPassword] = useState('')
  const [overrideGate, setOverrideGate] = useState<ResolvedPublicPayload | null>(null)

  // Bitable fallback local state
  const [bitableAnswers, setBitableAnswers] = useState<Record<string, unknown>>({})
  const [bitableErrors, setBitableErrors] = useState<Record<string, string>>({})
  const [bitableSubmitting, setBitableSubmitting] = useState(false)
  const [bitableReceiptId, setBitableReceiptId] = useState<string | null>(null)
  const bitableSubmittingRef = useRef(false)

  // My submissions drawer state
  const [mySubsOpen, setMySubsOpen] = useState(false)
  const [mySubs, setMySubs] = useState<FormSubmission[]>([])
  const [mySubsLoading, setMySubsLoading] = useState(false)

  // Deduplicated single-flight load via TanStack Query
  const formQuery = useQuery<ResolvedPublicPayload>({
    queryKey: ['public-form', token, submittedPassword, isPreviewRequested],
    enabled: Boolean(token),
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    staleTime: 15_000,
    queryFn: async ({ signal }): Promise<ResolvedPublicPayload> => {
      try {
        const view = await getPublicStandaloneForm(
          token,
          submittedPassword || undefined,
          isPreviewRequested,
          signal,
        )
        return { kind: 'standalone', form: view }
      } catch (err) {
        if (err instanceof KanriApiError) {
          if (err.status === 401 || err.code === 'forms.invalid_password') {
            return {
              kind: 'password_required',
              wrongPassword: Boolean(submittedPassword),
            }
          }
          if (err.status === 403 || err.code === 'forms.forbidden') {
            return { kind: 'auth_required' }
          }
          if (err.status === 410 || err.code === 'forms.closed') {
            return { kind: 'closed', effectiveState: 'closed' }
          }
          if (err.status === 429 || err.code === 'forms.submission_limit_reached') {
            return { kind: 'limit_reached' }
          }
          if (err.status === 404 || err.code === 'forms.not_found') {
            try {
              const bitableForm = await getPublicBitableForm(token, signal)
              return { kind: 'bitable', form: bitableForm }
            } catch (bErr) {
              if (bErr instanceof KanriApiError && bErr.status === 403) {
                return { kind: 'auth_required' }
              }
              return { kind: 'not_found' }
            }
          }
        }
        return { kind: 'error', message: mapApiError(err).message }
      }
    },
  })

  const resolved: ResolvedPublicPayload | null = overrideGate ?? formQuery.data ?? null

  const prefillAnswers = useMemo(() => {
    if (resolved?.kind !== 'standalone' || typeof window === 'undefined') return {}
    return extractPrefillAnswers(resolved.form, new URLSearchParams(window.location.search))
  }, [resolved])

  const handleOpenMySubmissions = async () => {
    setMySubsOpen(true)
    setMySubsLoading(true)
    try {
      const list = await listMyPublicFormSubmissions(token, submittedPassword || undefined)
      setMySubs(list)
    } catch (err) {
      toast.error(mapApiError(err).message)
      setMySubs([])
    } finally {
      setMySubsLoading(false)
    }
  }

  const handleLiveStandaloneSubmit = async (
    answers: Record<string, unknown>,
    durationSeconds: number,
  ): Promise<{ id: string }> => {
    try {
      const created = await submitPublicStandaloneForm(token, {
        password: submittedPassword || undefined,
        guestTicket: getOrCreateGuestTicket(token),
        answers,
        durationSeconds,
      })
      toast.success(t('fbmForms.respondent.submittedToast'))
      return { id: created.submissionId }
    } catch (err) {
      if (err instanceof KanriApiError) {
        if (err.status === 429 || err.code === 'forms.submission_limit_reached') {
          setOverrideGate({ kind: 'limit_reached' })
          throw err
        }
        if (err.status === 410 || err.code === 'forms.closed') {
          setOverrideGate({ kind: 'closed', effectiveState: 'closed' })
          throw err
        }
        if (err.status === 401 || err.code === 'forms.invalid_password') {
          setOverrideGate({ kind: 'password_required', wrongPassword: true })
          throw err
        }
        if (err.status === 403 || err.code === 'forms.forbidden') {
          setOverrideGate({ kind: 'auth_required' })
          throw err
        }
      }
      toast.error(mapApiError(err).message)
      throw err
    }
  }

  const handleBitableSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (resolved?.kind !== 'bitable' || bitableSubmittingRef.current) return
    const errors: Record<string, string> = {}
    for (const f of resolved.form.fields) {
      if (NON_EDITABLE_BITABLE_FIELD_TYPES.has(f.type)) continue
      const required =
        Boolean((f.config as { required?: boolean } | undefined)?.required) || Boolean(f.primary)
      const val = bitableAnswers[f.fieldId]
      if (
        required &&
        (val === undefined ||
          val === null ||
          val === '' ||
          (Array.isArray(val) && val.length === 0))
      ) {
        errors[f.fieldId] = t('fbmForms.respondent.validation.required')
      }
    }
    setBitableErrors(errors)
    if (Object.keys(errors).length > 0) return

    bitableSubmittingRef.current = true
    setBitableSubmitting(true)
    try {
      const res = await submitPublicBitableForm(token, bitableAnswers)
      setBitableReceiptId(res.recordId)
      toast.success(t('fbmForms.respondent.submittedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      bitableSubmittingRef.current = false
      setBitableSubmitting(false)
    }
  }

  // ---- LOADING ----
  if (!token) {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
        <Card className="w-full max-w-md text-center shadow-md">
          <CardHeader>
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
              <AlertCircle className="size-6" />
            </div>
            <CardTitle>{t('fbmForms.respondent.notFoundTitle')}</CardTitle>
            <CardDescription>{t('fbmForms.respondent.notFoundDesc')}</CardDescription>
          </CardHeader>
        </Card>
      </div>
    )
  }

  if (formQuery.isLoading || !resolved) {
    return (
      <div className="flex min-h-dvh flex-col items-center justify-center gap-3 bg-muted/20 p-6">
        <Loader2 className="size-7 animate-spin text-primary" />
        <p className="text-sm text-muted-foreground">{t('fbmForms.respondent.loading')}</p>
      </div>
    )
  }

  // ---- PASSWORD GATE ----
  if (resolved.kind === 'password_required') {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
        <Card className="w-full max-w-md shadow-md">
          <CardHeader className="text-center">
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary">
              <KeyRound className="size-6" />
            </div>
            <CardTitle>{t('fbmForms.respondent.passwordTitle')}</CardTitle>
            <CardDescription>{t('fbmForms.respondent.passwordDesc')}</CardDescription>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                setOverrideGate(null)
                setSubmittedPassword(passwordInput)
              }}
              className="space-y-4"
            >
              <Input
                type="password"
                autoFocus
                value={passwordInput}
                onChange={(e) => setPasswordInput(e.target.value)}
                placeholder={t('fbmForms.respondent.passwordPlaceholder')}
              />
              {resolved.wrongPassword && (
                <p className="text-xs font-medium text-destructive">
                  {t('fbmForms.respondent.passwordWrong')}
                </p>
              )}
              <Button type="submit" className="w-full gap-1.5" disabled={!passwordInput.trim()}>
                <Lock className="size-4" />
                {t('fbmForms.respondent.unlockBtn')}
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    )
  }

  // ---- AUTH GATE ----
  if (resolved.kind === 'auth_required') {
    const redirectPath = isPreviewRequested ? `/form/${token}?preview=1` : `/form/${token}`
    const redirect = encodeURIComponent(redirectPath)
    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
        <Card className="w-full max-w-md text-center shadow-md">
          <CardHeader>
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-blue-500/10 text-blue-600">
              <LogIn className="size-6" />
            </div>
            <CardTitle>{t('fbmForms.respondent.authRequiredTitle')}</CardTitle>
            <CardDescription>{t('fbmForms.respondent.authRequiredDesc')}</CardDescription>
          </CardHeader>
          <CardContent>
            <Button asChild className="w-full gap-1.5">
              <Link href={`/login?redirect=${redirect}`}>
                <LogIn className="size-4" />
                {t('fbmForms.respondent.signInBtn')}
              </Link>
            </Button>
          </CardContent>
        </Card>
      </div>
    )
  }

  // ---- LIFECYCLE / ERROR GATES ----
  if (
    resolved.kind === 'closed' ||
    resolved.kind === 'limit_reached' ||
    resolved.kind === 'not_found' ||
    resolved.kind === 'error'
  ) {
    const title =
      resolved.kind === 'limit_reached'
        ? t('fbmForms.respondent.quotaFullTitle')
        : resolved.kind === 'closed'
          ? t('fbmForms.respondent.closedTitle')
          : t('fbmForms.respondent.notFoundTitle')
    const desc =
      resolved.kind === 'limit_reached'
        ? t('fbmForms.respondent.limitDesc')
        : resolved.kind === 'closed'
          ? t('fbmForms.respondent.closedDesc')
          : resolved.kind === 'error'
            ? resolved.message
            : t('fbmForms.respondent.notFoundDesc')

    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
        <Card className="w-full max-w-md text-center shadow-md">
          <CardHeader>
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
              {resolved.kind === 'limit_reached' ? (
                <Users className="size-6" />
              ) : (
                <AlertCircle className="size-6" />
              )}
            </div>
            <CardTitle>{title}</CardTitle>
            <CardDescription>{desc}</CardDescription>
          </CardHeader>
        </Card>
      </div>
    )
  }

  // ---- STANDALONE FORM ----
  if (resolved.kind === 'standalone') {
    const view = resolved.form
    const isUrlPreview = Boolean(view.isPreview)

    // When NOT in preview mode, check effective lifecycle state cleanly
    if (!isUrlPreview) {
      const effectiveState = resolveEffectiveState(view)
      if (effectiveState !== 'accepting') {
        const icon =
          effectiveState === 'scheduled' ? (
            <Clock className="size-6 text-blue-600" />
          ) : effectiveState === 'paused' ? (
            <PauseCircle className="size-6 text-amber-600" />
          ) : effectiveState === 'quota_full' ? (
            <Users className="size-6 text-rose-600" />
          ) : (
            <AlertCircle className="size-6 text-muted-foreground" />
          )

        const title =
          effectiveState === 'scheduled'
            ? t('fbmForms.respondent.scheduledTitle')
            : effectiveState === 'paused'
              ? t('fbmForms.respondent.pausedTitle')
              : effectiveState === 'quota_full'
                ? t('fbmForms.respondent.quotaFullTitle')
                : t('fbmForms.respondent.closedTitle')

        const desc =
          effectiveState === 'scheduled' && view.opensAt
            ? t('fbmForms.respondent.scheduledDesc', {
                opensAt: formatDateTime(view.opensAt, i18n.language),
              })
            : effectiveState === 'scheduled'
              ? t('fbmForms.respondent.scheduledFallbackDesc')
              : effectiveState === 'paused'
                ? t('fbmForms.respondent.pausedDesc')
                : effectiveState === 'quota_full'
                  ? t('fbmForms.respondent.quotaFullDesc')
                  : t('fbmForms.respondent.closedDesc')

        return (
          <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
            <Card className="w-full max-w-md text-center shadow-md" data-testid="form-status-gate">
              <CardHeader>
                <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-muted">
                  {icon}
                </div>
                <CardTitle>{title}</CardTitle>
                <CardDescription>{desc}</CardDescription>
              </CardHeader>
            </Card>
          </div>
        )
      }
    }

    const canViewOwnSubmissions = Boolean(view.allowSubmitterViewOwn && session.authenticated)

    return (
      <>
        <FormRespondentStage
          mode={isUrlPreview ? 'url_draft_preview' : 'live'}
          form={view}
          publicShareToken={token}
          publicPassword={submittedPassword || undefined}
          initialAnswers={prefillAnswers}
          showMySubmissionsButton={canViewOwnSubmissions}
          onOpenMySubmissions={canViewOwnSubmissions ? () => void handleOpenMySubmissions() : undefined}
          onLiveSubmit={handleLiveStandaloneSubmit}
        />

        <Sheet open={mySubsOpen} onOpenChange={setMySubsOpen}>
          <SheetContent side="right" className="w-full sm:max-w-md">
            <SheetHeader>
              <SheetTitle>{t('fbmForms.respondent.mySubmissionsTitle')}</SheetTitle>
            </SheetHeader>
            <ScrollArea className="flex-1 px-5 py-4">
              {mySubsLoading ? (
                <div className="flex justify-center py-8">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : mySubs.length === 0 ? (
                <p className="py-8 text-center text-xs text-muted-foreground">
                  {t('fbmForms.respondent.mySubmissionsEmpty')}
                </p>
              ) : (
                <div className="space-y-3 pb-8">
                  {mySubs.map((sub) => (
                    <div key={sub.submissionId} className="rounded-xl border bg-muted/20 p-3.5 text-xs">
                      <div className="flex items-center justify-between text-muted-foreground">
                        <span className="font-mono">{sub.submissionId.slice(0, 12)}</span>
                        <span>{formatDateTime(sub.submittedAt, i18n.language)}</span>
                      </div>
                      <pre className="mt-2 max-h-40 overflow-auto rounded-lg bg-background p-2 font-mono text-[11px]">
                        {JSON.stringify(sub.answers, null, 2)}
                      </pre>
                    </div>
                  ))}
                </div>
              )}
            </ScrollArea>
          </SheetContent>
        </Sheet>
      </>
    )
  }

  // ---- BITABLE FALLBACK COLLECTION FORM VIEW ----
  if (resolved.kind !== 'bitable') return null
  const bitableForm = resolved.form

  if (bitableReceiptId) {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-4">
        <Card className="w-full max-w-lg text-center shadow-md">
          <CardHeader className="pb-4">
            <div className="mx-auto mb-3 flex size-14 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-600 dark:text-emerald-400">
              <CheckCircle2 className="size-8" />
            </div>
            <CardTitle className="text-xl">{t('fbmForms.respondent.defaultThankTitle')}</CardTitle>
            <CardDescription className="text-sm leading-relaxed">
              {t('fbmForms.respondent.defaultThankMsg')}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="inline-flex items-center gap-2 rounded-full border bg-muted/40 px-3 py-1 font-mono text-xs text-muted-foreground">
              <span>#{bitableReceiptId}</span>
            </div>
            <div className="flex justify-center pt-2">
              <Button
                type="button"
                variant="ghost"
                className="gap-1.5"
                onClick={() => {
                  setBitableReceiptId(null)
                  setBitableAnswers({})
                  setBitableErrors({})
                }}
              >
                <RotateCcw className="size-4" />
                {t('fbmForms.respondent.submitAnother')}
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    )
  }

  const handleBitableChange = (id: string, value: unknown) => {
    setBitableAnswers((prev) => ({ ...prev, [id]: value }))
    setBitableErrors((prev) => {
      if (!prev[id]) return prev
      const copy = { ...prev }
      delete copy[id]
      return copy
    })
  }

  const renderBitableFieldInput = (field: BitableFieldSchema) => {
    const val = bitableAnswers[field.fieldId]
    const options = Array.isArray((field.config as { options?: unknown[] } | undefined)?.options)
      ? (
          (
            field.config as {
              options: Array<string | { id?: string; name?: string; label?: string }>
            }
          ).options ?? []
        ).map((o) => (typeof o === 'string' ? o : o.label || o.name || o.id || ''))
      : []

    switch (field.type) {
      case 'number':
      case 'progress':
      case 'rating':
        return (
          <Input
            type="number"
            value={val === undefined || val === null ? '' : String(val)}
            onChange={(e) =>
              handleBitableChange(
                field.fieldId,
                e.target.value === '' ? '' : Number(e.target.value),
              )
            }
            className="tabular-nums"
          />
        )
      case 'checkbox':
        return (
          <label className="flex cursor-pointer items-center gap-2 text-sm">
            <Checkbox
              checked={Boolean(val)}
              onCheckedChange={(checked) => handleBitableChange(field.fieldId, Boolean(checked))}
            />
            <span>{field.name}</span>
          </label>
        )
      case 'date':
        return (
          <Input
            type="date"
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
      case 'email':
        return (
          <Input
            type="email"
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
      case 'url':
        return (
          <Input
            type="url"
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
      case 'phone':
        return (
          <Input
            type="tel"
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
      case 'single_select':
        return options.length > 0 ? (
          <Select
            value={typeof val === 'string' ? val : ''}
            onValueChange={(v) => handleBitableChange(field.fieldId, v)}
          >
            <SelectTrigger>
              <SelectValue placeholder={t('fbmForms.stage.cascadePlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {options.map((opt) => (
                <SelectItem key={opt} value={opt}>
                  {opt}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <Input
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
      case 'multi_select': {
        const arr = Array.isArray(val) ? (val as string[]) : []
        return options.length > 0 ? (
          <div className="flex flex-wrap gap-2">
            {options.map((opt) => {
              const checked = arr.includes(opt)
              return (
                <label
                  key={opt}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs"
                >
                  <Checkbox
                    checked={checked}
                    onCheckedChange={() =>
                      handleBitableChange(
                        field.fieldId,
                        checked ? arr.filter((x) => x !== opt) : [...arr, opt],
                      )
                    }
                  />
                  <span>{opt}</span>
                </label>
              )
            })}
          </div>
        ) : (
          <Input
            value={arr.join(', ')}
            onChange={(e) =>
              handleBitableChange(
                field.fieldId,
                e.target.value
                  .split(',')
                  .map((s) => s.trim())
                  .filter(Boolean),
              )
            }
          />
        )
      }
      default:
        return (
          <Input
            value={typeof val === 'string' ? val : ''}
            onChange={(e) => handleBitableChange(field.fieldId, e.target.value)}
          />
        )
    }
  }

  return (
    <div className="min-h-dvh bg-muted/25 px-4 py-8" data-testid="public-form-page">
      <form onSubmit={(e) => void handleBitableSubmit(e)} className="mx-auto max-w-2xl space-y-4">
        <Card className="overflow-hidden shadow-sm">
          <div className="h-20 w-full bg-gradient-to-r from-indigo-500 to-violet-500" />
          <CardHeader>
            <div className="flex items-center gap-2">
              <Badge variant="secondary" className="gap-1">
                <Table2 className="size-3" />
                {t('fbmForms.respondent.bitableBadge')}
              </Badge>
            </div>
            <CardTitle className="mt-1 flex items-center gap-2 text-2xl">
              <ListChecks className="size-5 text-indigo-500" />
              {bitableForm.title}
            </CardTitle>
            {bitableForm.description && (
              <CardDescription>{bitableForm.description}</CardDescription>
            )}
          </CardHeader>
        </Card>

        {bitableForm.fields
          .filter((f) => !NON_EDITABLE_BITABLE_FIELD_TYPES.has(f.type))
          .map((field) => {
            const isReq =
              Boolean((field.config as { required?: boolean } | undefined)?.required) ||
              Boolean(field.primary)
            return (
              <Card key={field.fieldId}>
                <CardContent className="space-y-2 p-5">
                  <Label className="text-sm font-medium">
                    {field.name}
                    {isReq && <span className="ml-1 text-destructive">*</span>}
                  </Label>
                  {renderBitableFieldInput(field)}
                  {bitableErrors[field.fieldId] && (
                    <p className="text-xs font-medium text-destructive">
                      {bitableErrors[field.fieldId]}
                    </p>
                  )}
                </CardContent>
              </Card>
            )
          })}

        <div className="flex justify-end pt-2">
          <Button type="submit" disabled={bitableSubmitting} className="gap-1.5 px-6">
            {bitableSubmitting ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <Send className="size-4" />
            )}
            {bitableSubmitting
              ? t('fbmForms.respondent.submitting')
              : t('fbmForms.respondent.submitBtn')}
          </Button>
        </div>
      </form>
    </div>
  )
}
