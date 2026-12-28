'use client'

import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import {
  AlertTriangle,
  Check,
  Copy,
  Download,
  ExternalLink,
  Globe,
  KeyRound,
  Loader2,
  Lock,
  RefreshCw,
  Rocket,
  Save,
  Shield,
  Users,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, copyTextToClipboard } from '@/lib/utils'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  getFormSharePolicy,
  regenerateFormShareToken,
  triggerBrowserDownload,
  updateFormSharePolicy,
} from '../api'
import '../i18n'
import type { FormAccessScope, FormPublishStatus, UpdateFormPolicyPayload } from './types'

function msToDatetimeLocal(ms?: number): string {
  if (!ms || ms <= 0) return ''
  const d = new Date(ms)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function datetimeLocalToMs(val: string): number {
  if (!val.trim()) return 0
  const ms = new Date(val).getTime()
  return Number.isFinite(ms) ? ms : 0
}

export function FormsPublishTab({
  spaceId,
  nodeId,
  formTitle,
  readOnly = false,
}: {
  spaceId: string
  nodeId: string
  formTitle: string
  readOnly?: boolean
}) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const qrWrapperRef = useRef<HTMLDivElement | null>(null)

  const policyQuery = useQuery({
    queryKey: ['form-policy', spaceId, nodeId],
    queryFn: ({ signal }) => getFormSharePolicy(spaceId, nodeId, signal),
    enabled: Boolean(spaceId && nodeId),
  })

  const [status, setStatus] = useState<FormPublishStatus>('draft')
  const [accessScope, setAccessScope] = useState<FormAccessScope>('org_authenticated')
  const [passwordDraft, setPasswordDraft] = useState('')
  const [maxTotal, setMaxTotal] = useState(0)
  const [maxPerUser, setMaxPerUser] = useState(0)
  const [opensAt, setOpensAt] = useState('')
  const [closesAt, setClosesAt] = useState('')
  const [recordIdentity, setRecordIdentity] = useState(true)
  const [allowViewOwn, setAllowViewOwn] = useState(false)
  const [allowEditOwn, setAllowEditOwn] = useState(false)
  const [thankTitle, setThankTitle] = useState('')
  const [thankMessage, setThankMessage] = useState('')
  const [thankRedirect, setThankRedirect] = useState('')
  const [copied, setCopied] = useState(false)
  const [regenOpen, setRegenOpen] = useState(false)

  useEffect(() => {
    const pol = policyQuery.data
    if (!pol) return
    setStatus(pol.status || 'draft')
    setAccessScope(pol.accessScope || 'org_authenticated')
    setMaxTotal(pol.maxSubmissionsTotal ?? 0)
    setMaxPerUser(pol.maxSubmissionsPerUser ?? 0)
    setOpensAt(msToDatetimeLocal(pol.opensAt))
    setClosesAt(msToDatetimeLocal(pol.closesAt))
    setRecordIdentity(Boolean(pol.recordSubmitterIdentity))
    setAllowViewOwn(Boolean(pol.allowSubmitterViewOwn))
    setAllowEditOwn(Boolean(pol.allowSubmitterEditOwn))
    setThankTitle(pol.thankYouConfig?.title ?? '')
    setThankMessage(pol.thankYouConfig?.message ?? '')
    setThankRedirect(pol.thankYouConfig?.redirectUrl ?? '')
  }, [policyQuery.data])

  const publicUrl = useMemo(() => {
    const token = policyQuery.data?.shareToken ?? ''
    if (!token) return ''
    if (typeof window === 'undefined') return `/form/${token}`
    return `${window.location.origin}/form/${token}`
  }, [policyQuery.data?.shareToken])

  const saveMutation = useMutation({
    mutationFn: (payload: UpdateFormPolicyPayload) =>
      updateFormSharePolicy(spaceId, nodeId, payload),
    onSuccess: (updated) => {
      queryClient.setQueryData(['form-policy', spaceId, nodeId], updated)
      setPasswordDraft('')
      toast.success(t('fbmForms.publish.policySavedToast'))
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const regenMutation = useMutation({
    mutationFn: () => regenerateFormShareToken(spaceId, nodeId),
    onSuccess: (updated) => {
      queryClient.setQueryData(['form-policy', spaceId, nodeId], updated)
      setRegenOpen(false)
      toast.success(t('fbmForms.publish.regeneratedToast'))
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const timeRangeInvalid = useMemo(() => {
    const o = datetimeLocalToMs(opensAt)
    const c = datetimeLocalToMs(closesAt)
    return o > 0 && c > 0 && c <= o
  }, [closesAt, opensAt])

  const handleSave = () => {
    if (timeRangeInvalid) {
      toast.error(t('fbmForms.publish.invalidTimeRange'))
      return
    }
    const payload: UpdateFormPolicyPayload = {
      status,
      accessScope,
      maxSubmissionsTotal: Math.max(0, Number(maxTotal) || 0),
      maxSubmissionsPerUser: Math.max(0, Number(maxPerUser) || 0),
      opensAt: datetimeLocalToMs(opensAt),
      closesAt: datetimeLocalToMs(closesAt),
      recordSubmitterIdentity: recordIdentity,
      allowSubmitterViewOwn: allowViewOwn,
      allowSubmitterEditOwn: allowEditOwn,
      thankYouConfig: {
        title: thankTitle.trim(),
        message: thankMessage.trim(),
        redirectUrl: thankRedirect.trim(),
      },
    }
    if (passwordDraft.trim()) {
      payload.accessPassword = passwordDraft.trim()
    }
    saveMutation.mutate(payload)
  }

  const handleClearPassword = () => {
    saveMutation.mutate({ clearPassword: true })
  }

  const handleCopyLink = () => {
    if (!publicUrl) return
    copyTextToClipboard(publicUrl)
    setCopied(true)
    toast.success(t('fbmForms.publish.copiedToast'))
    setTimeout(() => setCopied(false), 1800)
  }

  const handleDownloadQrSvg = () => {
    const svg = qrWrapperRef.current?.querySelector('svg')
    if (!svg) return
    const serialized = new XMLSerializer().serializeToString(svg)
    const blob = new Blob([serialized], { type: 'image/svg+xml;charset=utf-8' })
    const safeName = (formTitle || 'form').replace(/[^\w\u4e00-\u9fa5-]+/g, '_')
    triggerBrowserDownload(blob, `${safeName}_qr.svg`)
  }

  if (policyQuery.isLoading) {
    return (
      <div className="flex justify-center py-16">
        <Loader2 className="size-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const pol = policyQuery.data

  const scopeCards: Array<{
    value: FormAccessScope
    icon: React.ReactNode
    label: string
    desc: string
  }> = [
    {
      value: 'org_authenticated',
      icon: <Users className="size-4 text-blue-500" />,
      label: t('fbmForms.publish.scopes.org_authenticated'),
      desc: t('fbmForms.publish.scopes.org_authenticated_desc'),
    },
    {
      value: 'org_scoped_teams_roles',
      icon: <Shield className="size-4 text-violet-500" />,
      label: t('fbmForms.publish.scopes.org_scoped_teams_roles'),
      desc: t('fbmForms.publish.scopes.org_scoped_teams_roles_desc'),
    },
    {
      value: 'public_anonymous',
      icon: <Globe className="size-4 text-emerald-600" />,
      label: t('fbmForms.publish.scopes.public_anonymous'),
      desc: t('fbmForms.publish.scopes.public_anonymous_desc'),
    },
  ]

  return (
    <div className="mx-auto grid max-w-6xl gap-6 p-4 sm:p-6 lg:grid-cols-[minmax(0,1fr)_340px]">
      {/* Left Configuration Column */}
      <div className="space-y-5">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('fbmForms.publish.statusCard')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-5">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.statusLabel')}</Label>
                <Select
                  value={status}
                  disabled={readOnly}
                  onValueChange={(v) => setStatus(v as FormPublishStatus)}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="draft">{t('fbmForms.status.draft')}</SelectItem>
                    <SelectItem value="collecting">{t('fbmForms.status.collecting')}</SelectItem>
                    <SelectItem value="paused">{t('fbmForms.status.paused')}</SelectItem>
                    <SelectItem value="closed">{t('fbmForms.status.closed')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="space-y-2">
              <Label>{t('fbmForms.publish.scopeLabel')}</Label>
              <div className="grid gap-2.5 sm:grid-cols-3">
                {scopeCards.map((card) => {
                  const active = accessScope === card.value
                  return (
                    <button
                      key={card.value}
                      type="button"
                      disabled={readOnly}
                      onClick={() => setAccessScope(card.value)}
                      className={cn(
                        'flex flex-col items-start gap-1.5 rounded-xl border p-3.5 text-left transition-all cursor-pointer',
                        active
                          ? 'border-primary bg-primary/5 shadow-2xs'
                          : 'border-border bg-card hover:border-primary/40 hover:bg-muted/30',
                        readOnly && 'cursor-not-allowed opacity-60',
                      )}
                    >
                      <div className="flex items-center gap-2 text-sm font-medium">
                        {card.icon}
                        <span>{card.label}</span>
                      </div>
                      <p className="text-xs leading-relaxed text-muted-foreground">{card.desc}</p>
                    </button>
                  )
                })}
              </div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('fbmForms.publish.securityCard')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <Label className="flex items-center gap-1.5">
                  <KeyRound className="size-3.5 text-muted-foreground" />
                  {t('fbmForms.publish.passwordLabel')}
                </Label>
                {pol?.hasPassword && (
                  <div className="flex items-center gap-2">
                    <Badge variant="secondary" className="gap-1">
                      <Lock className="size-3" />
                      {t('fbmForms.publish.passwordActive')}
                    </Badge>
                    {!readOnly && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs text-destructive hover:text-destructive"
                        onClick={handleClearPassword}
                        disabled={saveMutation.isPending}
                      >
                        {t('fbmForms.publish.clearPassword')}
                      </Button>
                    )}
                  </div>
                )}
              </div>
              <Input
                type="password"
                value={passwordDraft}
                disabled={readOnly}
                onChange={(e) => setPasswordDraft(e.target.value)}
                placeholder={t('fbmForms.publish.passwordPlaceholder')}
              />
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.maxTotalLabel')}</Label>
                <Input
                  type="number"
                  min={0}
                  value={maxTotal}
                  disabled={readOnly}
                  onChange={(e) => setMaxTotal(Number(e.target.value))}
                  className="tabular-nums"
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.maxPerUserLabel')}</Label>
                <Input
                  type="number"
                  min={0}
                  value={maxPerUser}
                  disabled={readOnly}
                  onChange={(e) => setMaxPerUser(Number(e.target.value))}
                  className="tabular-nums"
                />
              </div>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.opensAtLabel')}</Label>
                <Input
                  type="datetime-local"
                  value={opensAt}
                  disabled={readOnly}
                  aria-invalid={timeRangeInvalid || undefined}
                  onChange={(e) => setOpensAt(e.target.value)}
                  className="tabular-nums"
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.closesAtLabel')}</Label>
                <Input
                  type="datetime-local"
                  value={closesAt}
                  disabled={readOnly}
                  aria-invalid={timeRangeInvalid || undefined}
                  onChange={(e) => setClosesAt(e.target.value)}
                  className="tabular-nums"
                />
              </div>
            </div>
            {timeRangeInvalid && (
              <p className="text-xs font-medium text-destructive" role="alert">
                {t('fbmForms.publish.invalidTimeRange')}
              </p>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('fbmForms.publish.privacyCard')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex items-start justify-between gap-4 rounded-xl border bg-muted/20 p-3.5">
              <div className="space-y-0.5">
                <div className="text-sm font-medium">{t('fbmForms.publish.recordIdentity')}</div>
                <p className="text-xs text-muted-foreground">
                  {t('fbmForms.publish.recordIdentityDesc')}
                </p>
              </div>
              <Switch
                checked={recordIdentity}
                disabled={readOnly}
                onCheckedChange={setRecordIdentity}
              />
            </div>

            <div className="flex items-center justify-between gap-4">
              <Label className="cursor-pointer font-normal">
                {t('fbmForms.publish.allowViewOwn')}
              </Label>
              <Switch
                checked={allowViewOwn}
                disabled={readOnly}
                onCheckedChange={setAllowViewOwn}
              />
            </div>

            <div className="flex items-center justify-between gap-4">
              <Label className="cursor-pointer font-normal">
                {t('fbmForms.publish.allowEditOwn')}
              </Label>
              <Switch
                checked={allowEditOwn}
                disabled={readOnly}
                onCheckedChange={setAllowEditOwn}
              />
            </div>

            <div className="grid gap-3 border-t pt-4">
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.thankYouTitle')}</Label>
                <Input
                  value={thankTitle}
                  disabled={readOnly}
                  onChange={(e) => setThankTitle(e.target.value)}
                  placeholder={t('fbmForms.respondent.defaultThankTitle')}
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.thankYouMessage')}</Label>
                <Textarea
                  value={thankMessage}
                  disabled={readOnly}
                  onChange={(e) => setThankMessage(e.target.value)}
                  placeholder={t('fbmForms.respondent.defaultThankMsg')}
                  rows={2}
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('fbmForms.publish.thankYouRedirect')}</Label>
                <Input
                  type="url"
                  value={thankRedirect}
                  disabled={readOnly}
                  onChange={(e) => setThankRedirect(e.target.value)}
                  placeholder="https://"
                />
              </div>
            </div>

            {!readOnly && (
              <div className="flex justify-end pt-2">
                <Button
                  type="button"
                  onClick={handleSave}
                  disabled={saveMutation.isPending || timeRangeInvalid}
                  className="gap-1.5"
                >
                  {saveMutation.isPending ? (
                    <Loader2 className="size-4 animate-spin" />
                  ) : (
                    <Save className="size-4" />
                  )}
                  {t('fbmForms.publish.savePolicyBtn')}
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Right Share Poster Column */}
      <div className="space-y-4">
        <Card className="sticky top-4 overflow-hidden">
          <div className="bg-gradient-to-br from-primary/15 via-primary/5 to-transparent p-5">
            <CardTitle className="text-base">{t('fbmForms.publish.shareCard')}</CardTitle>
            <CardDescription className="mt-1">
              <Badge
                variant={pol?.status === 'collecting' ? 'default' : 'secondary'}
                className="mt-1"
              >
                {t(`fbmForms.status.${pol?.status || 'draft'}`)}
              </Badge>
            </CardDescription>
          </div>
          <CardContent className="space-y-4 p-5">
            {pol && pol.status !== 'collecting' && (
              <div
                className="space-y-2.5 rounded-xl border border-amber-300/80 bg-amber-50/90 p-3.5 text-amber-950 dark:border-amber-800/70 dark:bg-amber-950/50 dark:text-amber-100"
                data-testid="publish-draft-warning"
              >
                <div className="flex items-start gap-2 text-xs font-medium leading-relaxed">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" />
                  <span>
                    {pol.status === 'draft'
                      ? t('fbmForms.publish.draftShareWarning')
                      : t('fbmForms.publish.notCollectingWarning')}
                  </span>
                </div>
                {!readOnly && (
                  <Button
                    type="button"
                    size="sm"
                    className="w-full gap-1.5 text-xs"
                    disabled={saveMutation.isPending}
                    onClick={() => saveMutation.mutate({ status: 'collecting' })}
                  >
                    {saveMutation.isPending ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Rocket className="size-3.5" />
                    )}
                    {t('fbmForms.publish.publishNowBtn')}
                  </Button>
                )}
              </div>
            )}

            {/* QR Code Poster */}
            <div className="flex flex-col items-center rounded-2xl border bg-white p-5 text-center shadow-xs dark:bg-zinc-950">
              <div className="mb-3 max-w-full truncate text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                {formTitle || t('fbmForms.untitled')}
              </div>
              <div ref={qrWrapperRef} className="rounded-xl bg-white p-3 shadow-xs">
                {publicUrl ? (
                  <QRCodeSVG
                    value={publicUrl}
                    size={168}
                    level="M"
                    bgColor="#ffffff"
                    fgColor="#111827"
                  />
                ) : (
                  <div className="size-[168px] animate-pulse rounded-lg bg-muted" />
                )}
              </div>
              <p className="mt-3 text-[11px] text-muted-foreground">
                {t('fbmForms.publish.qrScanHint')}
              </p>
            </div>

            {/* Public URL Input & Actions */}
            <div className="space-y-2">
              <div className="flex gap-1.5">
                <Input readOnly value={publicUrl} className="font-mono text-xs" />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  onClick={handleCopyLink}
                  aria-label={t('fbmForms.publish.copyLink')}
                >
                  {copied ? <Check className="size-4 text-emerald-600" /> : <Copy className="size-4" />}
                </Button>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="gap-1.5"
                  onClick={() => {
                    if (!publicUrl) return
                    const targetUrl =
                      pol?.status !== 'collecting' ? `${publicUrl}?preview=1` : publicUrl
                    window.open(targetUrl, '_blank', 'noopener,noreferrer')
                  }}
                >
                  <ExternalLink className="size-3.5" />
                  {pol?.status !== 'collecting'
                    ? t('fbmForms.publish.previewForm')
                    : t('fbmForms.publish.openForm')}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="gap-1.5"
                  onClick={handleDownloadQrSvg}
                >
                  <Download className="size-3.5" />
                  {t('fbmForms.publish.downloadQr')}
                </Button>
              </div>

              {!readOnly && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="w-full gap-1.5 text-xs text-muted-foreground hover:text-destructive"
                  onClick={() => setRegenOpen(true)}
                >
                  <RefreshCw className="size-3.5" />
                  {t('fbmForms.publish.regenerateToken')}
                </Button>
              )}
            </div>
          </CardContent>
        </Card>
      </div>

      <AlertDialog open={regenOpen} onOpenChange={setRegenOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('fbmForms.publish.regenerateConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('fbmForms.publish.regenerateConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => regenMutation.mutate()}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {regenMutation.isPending && <Loader2 className="size-4 animate-spin" />}
              {t('fbmForms.publish.regenerateToken')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
