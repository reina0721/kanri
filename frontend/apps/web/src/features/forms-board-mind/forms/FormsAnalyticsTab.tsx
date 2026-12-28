'use client'

import React, { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import {
  BarChart3,
  Clock,
  Download,
  Eye,
  Gauge,
  ListChecks,
  Loader2,
  PieChart as PieChartIcon,
  Search,
  Star,
  Trash2,
  Users,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { formatDateTime } from '@/lib/utils'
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
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  deleteFormSubmission,
  downloadFormSubmissionsCsv,
  getFormAnalytics,
  listFormSubmissions,
} from '../api'
import '../i18n'
import type { FormDefinition, FormSubmission, QuestionAnalytics } from './types'

const CHART_COLORS = [
  '#3370ff',
  '#e8567f',
  '#7c3aed',
  '#059669',
  '#d97706',
  '#06b6d4',
  '#ec4899',
  '#6366f1',
]

function formatAnswerPreview(val: unknown, emptyText: string): string {
  if (val === undefined || val === null || val === '') return emptyText
  if (typeof val === 'string') {
    if (val.startsWith('data:image/')) return '[Signature Image]'
    return val
  }
  if (typeof val === 'number' || typeof val === 'boolean') return String(val)
  if (Array.isArray(val)) {
    if (val.length === 0) return emptyText
    return val
      .map((item) => {
        if (item && typeof item === 'object' && 'name' in item) {
          return String((item as { name: string }).name)
        }
        return String(item)
      })
      .join(', ')
  }
  if (typeof val === 'object') {
    return Object.entries(val as Record<string, unknown>)
      .map(([k, v]) => `${k}: ${String(v)}`)
      .join(' · ')
  }
  return String(val)
}

export function FormsAnalyticsTab({
  spaceId,
  nodeId,
  definition,
  readOnly = false,
}: {
  spaceId: string
  nodeId: string
  definition: FormDefinition
  readOnly?: boolean
}) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const [page, setPage] = useState(1)
  const pageSize = 20
  const [search, setSearch] = useState('')
  const [chartTypes, setChartTypes] = useState<Record<string, 'bar' | 'pie'>>({})
  const [inspectSubmission, setInspectSubmission] = useState<FormSubmission | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<FormSubmission | null>(null)
  const [exporting, setExporting] = useState(false)

  const analyticsQuery = useQuery({
    queryKey: ['form-analytics', spaceId, nodeId],
    queryFn: ({ signal }) => getFormAnalytics(spaceId, nodeId, signal),
    enabled: Boolean(spaceId && nodeId),
  })

  const submissionsQuery = useQuery({
    queryKey: ['form-submissions', spaceId, nodeId, page, pageSize],
    queryFn: ({ signal }) => listFormSubmissions(spaceId, nodeId, { page, pageSize, signal }),
    enabled: Boolean(spaceId && nodeId),
  })

  const deleteMutation = useMutation({
    mutationFn: (submissionId: string) => deleteFormSubmission(spaceId, nodeId, submissionId),
    onSuccess: () => {
      setDeleteTarget(null)
      if (inspectSubmission?.submissionId === deleteTarget?.submissionId) {
        setInspectSubmission(null)
      }
      void queryClient.invalidateQueries({ queryKey: ['form-submissions', spaceId, nodeId] })
      void queryClient.invalidateQueries({ queryKey: ['form-analytics', spaceId, nodeId] })
      toast.success(t('fbmForms.analytics.deletedToast'))
    },
    onError: (err) => {
      toast.error(mapApiError(err).message)
    },
  })

  const formatDuration = (sec: number) => {
    const rounded = Math.max(0, Math.round(sec || 0))
    if (rounded < 60) return t('fbmForms.analytics.secondsUnit', { sec: rounded })
    const min = Math.floor(rounded / 60)
    const rem = rounded % 60
    return t('fbmForms.analytics.minutesUnit', { min, sec: rem })
  }

  const handleExportCsv = async () => {
    setExporting(true)
    try {
      const safeName = (definition.title || 'form').replace(/[^\w\u4e00-\u9fa5-]+/g, '_')
      await downloadFormSubmissionsCsv(spaceId, nodeId, `${safeName}_submissions.csv`)
      toast.success(t('fbmForms.analytics.exportSuccessToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setExporting(false)
    }
  }

  const analytics = analyticsQuery.data
  const submissions = submissionsQuery.data?.items ?? []
  const totalSubmissionsCount = submissionsQuery.data?.total ?? analytics?.totalSubmissions ?? 0
  const totalPages = Math.max(1, Math.ceil(totalSubmissionsCount / pageSize))

  const npsQuestion = useMemo(
    () => (analytics?.questions ?? []).find((q) => q.type === 'nps' && q.npsScore !== undefined),
    [analytics?.questions],
  )

  const filteredSubmissions = useMemo(() => {
    const kw = search.trim().toLowerCase()
    if (!kw) return submissions
    return submissions.filter((sub) => {
      if (sub.submissionId.toLowerCase().includes(kw)) return true
      if ((sub.submitterAccountId ?? '').toLowerCase().includes(kw)) return true
      return JSON.stringify(sub.answers ?? {})
        .toLowerCase()
        .includes(kw)
    })
  }, [search, submissions])

  const questionMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const q of definition.questions) {
      map.set(q.questionId, q.title)
    }
    return map
  }, [definition.questions])

  const questionDefMap = useMemo(() => {
    const map = new Map<string, FormDefinition['questions'][number]>()
    for (const q of definition.questions) {
      map.set(q.questionId, q)
    }
    return map
  }, [definition.questions])

  const renderChartCard = (qa: QuestionAnalytics) => {
    const entries = Object.entries(qa.optionCounts ?? {}).map(([name, value]) => ({
      name: name.length > 24 ? `${name.slice(0, 22)}…` : name,
      fullName: name,
      value,
    }))
    const isRatingQuestion =
      qa.type === 'rating' || (qa.type as string) === 'rating_stars'
    const hasDistribution = entries.length > 0 && !isRatingQuestion
    const mode = chartTypes[qa.questionId] ?? 'bar'

    const ratingSummary = isRatingQuestion
      ? (() => {
          const qDef = questionDefMap.get(qa.questionId)
          const maxStars = Math.min(10, Math.max(3, Math.round(qDef?.validation?.maxValue ?? 5)))
          const counts = new Map<number, number>()
          for (let s = 1; s <= maxStars; s += 1) counts.set(s, 0)

          let populatedFromBackend = 0
          for (const [k, v] of Object.entries(qa.optionCounts ?? {})) {
            const num = Math.round(Number(k))
            if (Number.isFinite(num) && num >= 1 && num <= maxStars && v > 0) {
              counts.set(num, (counts.get(num) ?? 0) + v)
              populatedFromBackend += v
            }
          }

          if (populatedFromBackend === 0 && submissions.length > 0) {
            for (const sub of submissions) {
              const raw = sub.answers?.[qa.questionId]
              const num = typeof raw === 'number' ? Math.round(raw) : Math.round(Number(raw))
              if (Number.isFinite(num) && num >= 1 && num <= maxStars) {
                counts.set(num, (counts.get(num) ?? 0) + 1)
              }
            }
          }

          let totalCount = 0
          let weightedSum = 0
          for (const [star, cnt] of counts.entries()) {
            totalCount += cnt
            weightedSum += star * cnt
          }
          const avg =
            qa.averageNumber !== undefined
              ? qa.averageNumber
              : totalCount > 0
                ? weightedSum / totalCount
                : 0
          const denominator = Math.max(1, totalCount, qa.answeredCount)
          const bars = Array.from({ length: maxStars }, (_, i) => {
            const star = maxStars - i
            const count = counts.get(star) ?? 0
            return {
              star,
              count,
              pct: Math.round((count / denominator) * 100),
            }
          })
          return { maxStars, avg, totalCount: Math.max(totalCount, qa.answeredCount), bars }
        })()
      : null

    return (
      <Card key={qa.questionId}>
        <CardHeader className="pb-3">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <CardTitle className="truncate text-sm">{qa.title || qa.questionId}</CardTitle>
              <CardDescription className="mt-0.5 flex flex-wrap items-center gap-2 text-xs">
                <span>
                  {t(`fbmForms.palette.types.${qa.type}`, {
                    defaultValue: qa.type,
                  })}
                </span>
                <span>·</span>
                <span className="tabular-nums">
                  {t('fbmForms.analytics.answeredCount', { count: qa.answeredCount })}
                </span>
                {qa.averageNumber !== undefined && (
                  <>
                    <span>·</span>
                    <span className="tabular-nums font-medium text-foreground">
                      {t('fbmForms.analytics.avgScore', { value: qa.averageNumber.toFixed(2) })}
                    </span>
                  </>
                )}
              </CardDescription>
            </div>
            {hasDistribution && (
              <div className="flex shrink-0 items-center rounded-lg border bg-muted/40 p-0.5">
                <button
                  type="button"
                  onClick={() => setChartTypes((prev) => ({ ...prev, [qa.questionId]: 'bar' }))}
                  className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer ${
                    mode === 'bar'
                      ? 'bg-background text-foreground shadow-2xs'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                >
                  <BarChart3 className="size-3" />
                  {t('fbmForms.analytics.chartBar')}
                </button>
                <button
                  type="button"
                  onClick={() => setChartTypes((prev) => ({ ...prev, [qa.questionId]: 'pie' }))}
                  className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer ${
                    mode === 'pie'
                      ? 'bg-background text-foreground shadow-2xs'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                >
                  <PieChartIcon className="size-3" />
                  {t('fbmForms.analytics.chartPie')}
                </button>
              </div>
            )}
          </div>
        </CardHeader>
        <CardContent>
          {isRatingQuestion && ratingSummary ? (
            <div className="space-y-3 py-1" data-testid={`rating-analytics-${qa.questionId}`}>
              <div className="flex items-center gap-4">
                <div className="tabular-nums text-3xl font-bold text-foreground">
                  {ratingSummary.avg.toFixed(1)}
                </div>
                <div className="space-y-1">
                  <div className="flex items-center gap-0.5">
                    {Array.from({ length: ratingSummary.maxStars }).map((_, idx) => {
                      const lit = idx + 1 <= Math.round(ratingSummary.avg)
                      return (
                        <Star
                          key={idx}
                          className={
                            lit
                              ? 'size-4 fill-amber-400 text-amber-400'
                              : 'size-4 fill-transparent text-muted-foreground/30'
                          }
                        />
                      )
                    })}
                  </div>
                  <div className="tabular-nums text-xs text-muted-foreground">
                    {t('fbmForms.analytics.answeredCount', { count: ratingSummary.totalCount })}
                  </div>
                </div>
              </div>
              <div className="space-y-1.5">
                {ratingSummary.bars.map((bar) => (
                  <div key={bar.star} className="flex items-center gap-2 text-xs">
                    <span className="inline-flex w-9 shrink-0 items-center justify-end gap-0.5 tabular-nums text-muted-foreground">
                      <span>{bar.star}</span>
                      <Star className="size-3 fill-amber-400 text-amber-400" />
                    </span>
                    <div className="h-2 flex-1 overflow-hidden rounded-full bg-muted">
                      <div
                        className="h-full rounded-full bg-amber-400 transition-all duration-300"
                        style={{ width: `${bar.pct}%` }}
                      />
                    </div>
                    <span className="w-14 shrink-0 text-right tabular-nums text-[11px] text-muted-foreground">
                      {bar.count} ({bar.pct}%)
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ) : qa.type === 'nps' && qa.npsScore !== undefined ? (
            <div className="space-y-3 py-2">
              <div className="flex items-baseline gap-3">
                <span className="tabular-nums text-3xl font-bold text-primary">
                  {Math.round(qa.npsScore)}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t('fbmForms.analytics.npsScore')} (-100 ~ +100)
                </span>
              </div>
              <div className="h-2.5 w-full overflow-hidden rounded-full bg-muted">
                <div
                  className="h-full rounded-full bg-gradient-to-r from-rose-500 via-amber-400 to-emerald-500 transition-all"
                  style={{ width: `${Math.min(100, Math.max(0, (qa.npsScore + 100) / 2))}%` }}
                />
              </div>
              <div className="flex flex-wrap gap-3 text-[11px] text-muted-foreground">
                <span className="text-rose-600 dark:text-rose-400">
                  {t('fbmForms.analytics.npsDetractors')}
                </span>
                <span className="text-amber-600 dark:text-amber-400">
                  {t('fbmForms.analytics.npsPassives')}
                </span>
                <span className="text-emerald-600 dark:text-emerald-400">
                  {t('fbmForms.analytics.npsPromoters')}
                </span>
              </div>
            </div>
          ) : hasDistribution ? (
            <div className="h-[220px] w-full">
              <ResponsiveContainer width="100%" height="100%">
                {mode === 'bar' ? (
                  <BarChart data={entries} margin={{ top: 8, right: 12, left: -12, bottom: 4 }}>
                    <CartesianGrid strokeDasharray="3 3" opacity={0.25} />
                    <XAxis dataKey="name" tick={{ fontSize: 11 }} />
                    <YAxis allowDecimals={false} tick={{ fontSize: 11 }} />
                    <Tooltip />
                    <Bar dataKey="value" radius={[6, 6, 0, 0]}>
                      {entries.map((_, i) => (
                        <Cell key={i} fill={CHART_COLORS[i % CHART_COLORS.length]} />
                      ))}
                    </Bar>
                  </BarChart>
                ) : (
                  <PieChart>
                    <Pie
                      data={entries}
                      dataKey="value"
                      nameKey="name"
                      cx="50%"
                      cy="50%"
                      innerRadius={48}
                      outerRadius={78}
                      paddingAngle={2}
                    >
                      {entries.map((_, i) => (
                        <Cell key={i} fill={CHART_COLORS[i % CHART_COLORS.length]} />
                      ))}
                    </Pie>
                    <Tooltip />
                  </PieChart>
                )}
              </ResponsiveContainer>
            </div>
          ) : qa.averageNumber !== undefined ? (
            <div className="flex items-center gap-4 py-4">
              <div className="tabular-nums text-3xl font-bold text-foreground">
                {qa.averageNumber.toFixed(2)}
              </div>
              <div className="text-xs text-muted-foreground">
                {t('fbmForms.analytics.answeredCount', { count: qa.answeredCount })}
              </div>
            </div>
          ) : (
            <p className="py-6 text-center text-xs text-muted-foreground">
              {t('fbmForms.analytics.answeredCount', { count: qa.answeredCount })}
            </p>
          )}
        </CardContent>
      </Card>
    )
  }

  if (analyticsQuery.isLoading) {
    return (
      <div className="flex justify-center py-16">
        <Loader2 className="size-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  return (
    <div className="mx-auto max-w-6xl space-y-6 p-4 sm:p-6">
      {/* KPI Summary Cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Card>
          <CardContent className="flex items-center gap-3.5 p-5">
            <div className="flex size-10 items-center justify-center rounded-xl bg-blue-500/10 text-blue-600 dark:text-blue-400">
              <Users className="size-5" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">
                {t('fbmForms.analytics.totalResponses')}
              </div>
              <div className="tabular-nums text-2xl font-bold">
                {analytics?.totalSubmissions ?? 0}
              </div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardContent className="flex items-center gap-3.5 p-5">
            <div className="flex size-10 items-center justify-center rounded-xl bg-violet-500/10 text-violet-600 dark:text-violet-400">
              <Clock className="size-5" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">
                {t('fbmForms.analytics.avgDuration')}
              </div>
              <div className="tabular-nums text-2xl font-bold">
                {formatDuration(analytics?.averageDurationSec ?? 0)}
              </div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardContent className="flex items-center gap-3.5 p-5">
            <div className="flex size-10 items-center justify-center rounded-xl bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
              <ListChecks className="size-5" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">
                {t('fbmForms.analytics.answeredQuestions')}
              </div>
              <div className="tabular-nums text-2xl font-bold">
                {analytics?.questions.length ?? definition.questions.length}
              </div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardContent className="flex items-center gap-3.5 p-5">
            <div className="flex size-10 items-center justify-center rounded-xl bg-amber-500/10 text-amber-600 dark:text-amber-400">
              <Gauge className="size-5" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">
                {t('fbmForms.analytics.npsScore')}
              </div>
              <div className="tabular-nums text-2xl font-bold">
                {npsQuestion?.npsScore !== undefined ? Math.round(npsQuestion.npsScore) : '—'}
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Per-question Charts */}
      {(analytics?.totalSubmissions ?? 0) === 0 ? (
        <Card>
          <CardContent className="py-12 text-center text-sm text-muted-foreground">
            {t('fbmForms.analytics.noData')}
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {(analytics?.questions ?? [])
            .filter((q) => q.type !== 'section_divider')
            .map((qa) => renderChartCard(qa))}
        </div>
      )}

      {/* Submissions Table */}
      <Card>
        <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="text-base">{t('fbmForms.analytics.submissionsTitle')}</CardTitle>
            <CardDescription className="tabular-nums">
              {t('fbmForms.analytics.pageInfo', {
                page,
                totalPages,
                total: totalSubmissionsCount,
              })}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative w-56">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 size-4 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('fbmForms.analytics.searchSubmissions')}
                className="h-9 pl-8 text-xs"
              />
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-9 gap-1.5"
              onClick={() => void handleExportCsv()}
              disabled={exporting}
            >
              {exporting ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Download className="size-3.5" />
              )}
              {exporting
                ? t('fbmForms.analytics.exportingCsv')
                : t('fbmForms.analytics.exportCsv')}
            </Button>
          </div>
        </CardHeader>

        <CardContent className="p-0">
          {submissionsQuery.isLoading ? (
            <div className="flex justify-center py-10">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : filteredSubmissions.length === 0 ? (
            <div className="py-10 text-center text-xs text-muted-foreground">
              {t('fbmForms.analytics.noData')}
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-sm">
                <thead>
                  <tr className="border-y bg-muted/40 text-xs text-muted-foreground">
                    <th className="px-4 py-2.5 text-left font-medium">
                      {t('fbmForms.analytics.colId')}
                    </th>
                    <th className="px-4 py-2.5 text-left font-medium">
                      {t('fbmForms.analytics.colSubmitter')}
                    </th>
                    {definition.questions.slice(0, 2).map((q) => (
                      <th key={q.questionId} className="max-w-[180px] truncate px-4 py-2.5 text-left font-medium">
                        {q.title}
                      </th>
                    ))}
                    <th className="px-4 py-2.5 text-left font-medium">
                      {t('fbmForms.analytics.colDuration')}
                    </th>
                    <th className="px-4 py-2.5 text-left font-medium">
                      {t('fbmForms.analytics.colTime')}
                    </th>
                    <th className="px-4 py-2.5 text-right font-medium">
                      {t('fbmForms.analytics.colActions')}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {filteredSubmissions.map((sub) => (
                    <tr
                      key={sub.submissionId}
                      onClick={() => setInspectSubmission(sub)}
                      className="cursor-pointer transition-colors hover:bg-muted/30"
                    >
                      <td className="px-4 py-3 font-mono text-xs text-muted-foreground">
                        {sub.submissionId.slice(0, 12)}
                      </td>
                      <td className="px-4 py-3 text-xs">
                        {sub.submitterAccountId ? (
                          <Badge variant="outline">{sub.submitterAccountId.slice(0, 10)}</Badge>
                        ) : (
                          <span className="text-muted-foreground">
                            {t('fbmForms.analytics.anonymousUser')}
                          </span>
                        )}
                      </td>
                      {definition.questions.slice(0, 2).map((q) => (
                        <td
                          key={q.questionId}
                          className="max-w-[180px] truncate px-4 py-3 text-xs text-foreground"
                        >
                          {formatAnswerPreview(
                            sub.answers?.[q.questionId],
                            t('fbmForms.analytics.emptyAnswer'),
                          )}
                        </td>
                      ))}
                      <td className="tabular-nums px-4 py-3 text-xs text-muted-foreground">
                        {formatDuration(sub.durationSeconds)}
                      </td>
                      <td className="tabular-nums px-4 py-3 text-xs text-muted-foreground">
                        {formatDateTime(sub.submittedAt, i18n.language)}
                      </td>
                      <td
                        className="px-4 py-3 text-right"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <div className="inline-flex items-center gap-1">
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7"
                            onClick={() => setInspectSubmission(sub)}
                            aria-label={t('fbmForms.analytics.inspectBtn')}
                          >
                            <Eye className="size-3.5" />
                          </Button>
                          {!readOnly && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              className="size-7 text-muted-foreground hover:text-destructive"
                              onClick={() => setDeleteTarget(sub)}
                              aria-label={t('fbmForms.analytics.deleteBtn')}
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {totalPages > 1 && (
            <div className="flex items-center justify-between border-t px-4 py-3">
              <span className="tabular-nums text-xs text-muted-foreground">
                {t('fbmForms.analytics.pageInfo', {
                  page,
                  totalPages,
                  total: totalSubmissionsCount,
                })}
              </span>
              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  {t('fbmForms.analytics.prevPage')}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  {t('fbmForms.analytics.nextPage')}
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Side Peek Submission Inspector Sheet */}
      <Sheet
        open={inspectSubmission !== null}
        onOpenChange={(open) => !open && setInspectSubmission(null)}
      >
        <SheetContent side="right" className="w-full sm:max-w-lg">
          <SheetHeader>
            <SheetTitle>{t('fbmForms.analytics.detailTitle')}</SheetTitle>
            {inspectSubmission && (
              <SheetDescription>
                {t('fbmForms.analytics.detailMeta', {
                  time: formatDateTime(inspectSubmission.submittedAt, i18n.language),
                  duration: formatDuration(inspectSubmission.durationSeconds),
                })}
              </SheetDescription>
            )}
          </SheetHeader>
          {inspectSubmission && (
            <ScrollArea className="flex-1 px-5 py-4">
              <div className="space-y-4 pb-8">
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <Badge variant="outline" className="font-mono">
                    {inspectSubmission.submissionId}
                  </Badge>
                  <Badge variant="secondary">
                    {inspectSubmission.submitterAccountId ||
                      t('fbmForms.analytics.anonymousUser')}
                  </Badge>
                </div>

                <div className="space-y-3">
                  {Object.entries(inspectSubmission.answers ?? {}).map(([qId, rawVal]) => {
                    const label = questionMap.get(qId) || qId
                    const isSig = typeof rawVal === 'string' && rawVal.startsWith('data:image/')
                    return (
                      <div key={qId} className="rounded-xl border bg-muted/20 p-3.5">
                        <div className="text-xs font-medium text-muted-foreground">{label}</div>
                        <div className="mt-1.5 text-sm text-foreground">
                          {isSig ? (
                            <img
                              src={rawVal}
                              alt={label}
                              className="max-h-28 rounded-lg border bg-white p-1"
                            />
                          ) : (
                            <span className="break-words whitespace-pre-wrap">
                              {formatAnswerPreview(rawVal, t('fbmForms.analytics.emptyAnswer'))}
                            </span>
                          )}
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>
            </ScrollArea>
          )}
        </SheetContent>
      </Sheet>

      {/* Delete Confirmation */}
      <AlertDialog open={deleteTarget !== null} onOpenChange={(o) => !o && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('fbmForms.analytics.deleteConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('fbmForms.analytics.deleteConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget.submissionId)}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {deleteMutation.isPending && <Loader2 className="size-4 animate-spin" />}
              {t('fbmForms.analytics.deleteBtn')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
