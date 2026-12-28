'use client'

import './i18n'
import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  AlertTriangle,
  BellRing,
  Check,
  CheckCircle2,
  CheckSquare,
  Clock,
  FileText,
  Forward,
  Loader2,
  Plus,
  RefreshCw,
  Undo2,
  XCircle,
} from 'lucide-react'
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
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { cn, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  approveDocumentApproval,
  delegateDocumentApproval,
  diffDocumentApproval,
  getDocumentApproval,
  listSpaceApprovals,
  rejectDocumentApproval,
  remindDocumentApproval,
  withdrawDocumentApproval,
} from './api'
import { DiffContent } from './DiffViewerModal'
import { EmployeePicker } from './EmployeePicker'
import { SubmitApprovalModal } from './SubmitApprovalModal'
import { useResolvedUsers } from './userCache'
import {
  getNodeVersionNo,
  type ApprovalDiffPayload,
  type ApprovalRequest,
  type ApprovalStage,
  type DirectoryUserCard,
  type SpaceNode,
} from './types'

function getActiveStage(req: ApprovalRequest): ApprovalStage | null {
  if (!req.stages || req.stages.length === 0) return null
  if (req.currentStageIndex >= 0 && req.currentStageIndex < req.stages.length) {
    return req.stages[req.currentStageIndex] ?? null
  }
  return (
    req.stages.find((s) => s.status === 'active' || s.status === 'escalated') ??
    req.stages[0] ??
    null
  )
}

function isStageOverdue(stage: ApprovalStage, nowMs = Date.now()): boolean {
  if (stage.status !== 'active' && stage.status !== 'escalated') return false
  if (!stage.dueAt) return false
  const ms = Date.parse(stage.dueAt)
  return Number.isFinite(ms) && ms < nowMs
}

function statusBadgeClass(status: string): string {
  switch (status) {
    case 'approved':
      return 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
    case 'rejected':
      return 'bg-red-500/15 text-red-700 dark:text-red-300'
    case 'withdrawn':
    case 'expired':
      return 'bg-muted text-muted-foreground'
    case 'escalated':
      return 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
    default:
      return 'bg-primary/15 text-primary'
  }
}

function getActionPermissions(req: ApprovalRequest, accountId?: string | null) {
  const isPending = req.status === 'pending'
  const uid = accountId ?? ''
  const isSelfSubmitter = Boolean(uid && req.submitterAccountId === uid)
  const activeStage = getActiveStage(req)
  const currentApprovals = activeStage ? activeStage.approvals : req.approvals
  const alreadyApproved = Boolean(
    uid && (currentApprovals ?? []).some((a) => a.accountId === uid),
  )
  const stageReviewers = activeStage
    ? [...(activeStage.reviewerAccountIds ?? []), ...(activeStage.escalatedTo ?? [])]
    : (req.reviewerAccountIds ?? [])
  const isListedReviewer =
    stageReviewers.length === 0 || (Boolean(uid) && stageReviewers.includes(uid))
  const canReview = isPending && Boolean(uid) && !isSelfSubmitter && isListedReviewer

  return {
    canApprove: canReview && !alreadyApproved,
    canReject: canReview,
    canDelegate: isPending && Boolean(uid) && !isSelfSubmitter && isListedReviewer,
    canWithdraw: isPending && Boolean(uid) && isSelfSubmitter,
    canRemind: isPending && Boolean(uid),
    isSelfSubmitter,
    alreadyApproved,
  }
}

interface ApprovalDetailDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  requestId: string
  initialRequest: ApprovalRequest
  onUpdated: (updated: ApprovalRequest) => void
}

function ApprovalDetailDialog({
  open,
  onOpenChange,
  spaceId,
  requestId,
  initialRequest,
  onUpdated,
}: ApprovalDetailDialogProps) {
  const { t, i18n } = useTranslation('kanri')
  const { profile } = useBootstrap()
  const currentAccountId = profile?.accountId ?? ''

  const [req, setReq] = useState<ApprovalRequest>(initialRequest)
  const [diff, setDiff] = useState<ApprovalDiffPayload | null>(null)
  const [loading, setLoading] = useState(false)
  const [reviewNote, setReviewNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [reminding, setReminding] = useState(false)

  const [delegateOpen, setDelegateOpen] = useState(false)
  const [delegateTarget, setDelegateTarget] = useState<DirectoryUserCard | null>(null)
  const [delegateReason, setDelegateReason] = useState('')
  const [withdrawConfirmOpen, setWithdrawConfirmOpen] = useState(false)

  useEffect(() => {
    setReq(initialRequest)
  }, [initialRequest])

  useEffect(() => {
    if (!open || !spaceId || !requestId) return
    const ctrl = new AbortController()
    setLoading(true)
    Promise.all([
      getDocumentApproval(spaceId, requestId, ctrl.signal),
      diffDocumentApproval(spaceId, requestId, ctrl.signal).catch(() => null),
    ])
      .then(([detail, diffRes]) => {
        if (ctrl.signal.aborted) return
        setReq(detail)
        setDiff(diffRes)
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, spaceId, requestId, t])

  const idsToResolve = useMemo(() => {
    const ids: Array<string | undefined> = [
      req.submitterAccountId,
      req.decidedBy,
      ...(req.reviewerAccountIds ?? []),
      ...(req.approvals ?? []).map((a) => a.accountId),
    ]
    for (const st of req.stages ?? []) {
      ids.push(...(st.reviewerAccountIds ?? []))
      ids.push(...(st.approvals ?? []).map((a) => a.accountId))
      ids.push(...(st.escalatedTo ?? []))
      for (const dl of st.delegations ?? []) {
        ids.push(dl.fromAccountId, dl.toAccountId, dl.delegatedBy)
      }
    }
    return ids
  }, [req])

  const { getUser, getDisplayName } = useResolvedUsers(idsToResolve)
  const perms = getActionPermissions(req, currentAccountId)
  const stages = req.stages ?? []

  const runAction = async (fn: () => Promise<ApprovalRequest>, successKey: string) => {
    setBusy(true)
    try {
      const updated = await fn()
      setReq(updated)
      onUpdated(updated)
      toast.success(t(successKey))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleRemind = async () => {
    setReminding(true)
    try {
      const updated = await remindDocumentApproval(spaceId, requestId)
      setReq(updated)
      onUpdated(updated)
      toast.success(t('approvals.remindedToast'))
    } catch (err) {
      const mapped = mapApiError(err, t('approvals.remindCooldownHint'))
      toast.error(mapped.message)
    } finally {
      setReminding(false)
    }
  }

  const handleDelegate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!delegateTarget) return
    await runAction(
      () =>
        delegateDocumentApproval(spaceId, requestId, {
          toAccountId: delegateTarget.accountId,
          reason: delegateReason.trim() || undefined,
        }),
      'approvals.delegatedToast',
    )
    setDelegateOpen(false)
    setDelegateTarget(null)
    setDelegateReason('')
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          className="max-h-[90vh] overflow-y-auto sm:max-w-3xl"
          data-testid="approval-detail-modal"
        >
          <DialogHeader>
            <DialogTitle className="flex flex-wrap items-center gap-2 pr-6">
              <CheckSquare className="size-4 text-primary" />
              <span className="truncate">{req.title || req.targetName || req.requestId}</span>
              <span className={cn('rounded-full px-2 py-0.5 text-[11px] font-medium', statusBadgeClass(req.status))}>
                {t(`approvals.status.${req.status}`, { defaultValue: req.status })}
              </span>
            </DialogTitle>
            <p className="text-xs text-muted-foreground">
              {t('approvals.submittedBy', {
                name: getDisplayName(req.submitterAccountId),
                time: formatRelativeTime(req.createdAt, i18n.language),
              })}
            </p>
          </DialogHeader>

          {loading && !diff ? (
            <div className="flex justify-center py-8">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : (
            <div className="space-y-4 text-xs">
              {req.changeNote && (
                <div className="rounded-lg border bg-muted/30 px-3 py-2 text-foreground">
                  {req.changeNote}
                </div>
              )}

              {/* Multi-stage progress stepper */}
              {stages.length > 0 && (
                <div className="space-y-2 rounded-xl border bg-card p-3.5">
                  <p className="font-semibold text-foreground">{t('approvals.stagesProgressTitle')}</p>
                  <div className="space-y-2">
                    {stages.map((st, idx) => {
                      const overdue = isStageOverdue(st)
                      const isCurrent = idx === req.currentStageIndex && req.status === 'pending'
                      return (
                        <div
                          key={st.index ?? idx}
                          className={cn(
                            'rounded-lg border p-2.5',
                            isCurrent ? 'border-primary/50 bg-primary/[0.04]' : 'bg-muted/20',
                          )}
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex items-center gap-2">
                              <span
                                className={cn(
                                  'tabular-nums flex size-5 items-center justify-center rounded-full text-[11px] font-semibold',
                                  st.status === 'approved'
                                    ? 'bg-emerald-500/20 text-emerald-700 dark:text-emerald-300'
                                    : st.status === 'rejected'
                                      ? 'bg-red-500/20 text-red-700 dark:text-red-300'
                                      : isCurrent
                                        ? 'bg-primary text-primary-foreground'
                                        : 'bg-muted text-muted-foreground',
                                )}
                              >
                                {st.status === 'approved' ? <Check className="size-3" /> : idx + 1}
                              </span>
                              <span className="font-medium text-foreground">
                                {st.name || t('approvals.defaultStageName', { index: idx + 1 })}
                              </span>
                              <span
                                className={cn(
                                  'rounded-full px-1.5 py-0.5 text-[10px] font-medium',
                                  statusBadgeClass(st.status),
                                )}
                              >
                                {t(`approvals.stageStatus.${st.status}`, {
                                  defaultValue: st.status,
                                })}
                              </span>
                            </div>

                            <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
                              <span className="tabular-nums">
                                {t('approvals.quorumProgress', {
                                  current: st.approvals?.length ?? 0,
                                  required: st.requiredApprovals || 1,
                                })}
                              </span>
                              {st.dueAt && (
                                <span
                                  className={cn(
                                    'inline-flex items-center gap-1',
                                    overdue && 'font-medium text-amber-700 dark:text-amber-300',
                                  )}
                                >
                                  {overdue ? (
                                    <AlertTriangle className="size-3" />
                                  ) : (
                                    <Clock className="size-3" />
                                  )}
                                  {formatDateTime(st.dueAt, i18n.language)}
                                </span>
                              )}
                            </div>
                          </div>

                          {/* Stage Reviewers & Decisions */}
                          <div className="mt-2 flex flex-wrap gap-1.5">
                            {(st.reviewerAccountIds ?? []).map((rid) => {
                              const decided = (st.approvals ?? []).find((a) => a.accountId === rid)
                              const u = getUser(rid)
                              const label = getDisplayName(rid)
                              return (
                                <span
                                  key={rid}
                                  className={cn(
                                    'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px]',
                                    decided
                                      ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                                      : 'bg-background text-muted-foreground',
                                  )}
                                >
                                  <Avatar className="size-3.5">
                                    {u?.avatar && (
                                      <AvatarImage src={resolveApiUrl(u.avatar)} alt={label} />
                                    )}
                                    <AvatarFallback className="text-[8px]">
                                      {label[0]?.toUpperCase()}
                                    </AvatarFallback>
                                  </Avatar>
                                  <span>{label}</span>
                                  {decided && <CheckCircle2 className="size-3" />}
                                </span>
                              )
                            })}
                          </div>

                          {/* Delegations */}
                          {st.delegations && st.delegations.length > 0 && (
                            <div className="mt-2 space-y-1 border-t border-border/50 pt-1.5 text-[11px] text-muted-foreground">
                              {st.delegations.map((dl, dIdx) => (
                                <p key={dIdx}>
                                  {t('approvals.delegationRecord', {
                                    from: getDisplayName(dl.fromAccountId),
                                    to: getDisplayName(dl.toAccountId),
                                  })}
                                  {dl.reason ? ` · ${dl.reason}` : ''}
                                </p>
                              ))}
                            </div>
                          )}
                        </div>
                      )
                    })}
                  </div>
                </div>
              )}

              {/* Red / Green Diff Review */}
              <div className="space-y-1.5">
                <p className="font-semibold text-foreground">{t('approvals.diffSectionTitle')}</p>
                {diff && diff.lines && diff.lines.length > 0 ? (
                  <DiffContent lines={diff.lines} maxHeightClassName="max-h-72" />
                ) : (
                  <p className="rounded-lg border border-dashed py-6 text-center text-muted-foreground">
                    {t('approvals.noDiffAvailable')}
                  </p>
                )}
              </div>

              {/* Action Controls */}
              {req.status === 'pending' && (
                <div className="space-y-3 rounded-xl border bg-muted/20 p-3.5">
                  {(perms.canApprove || perms.canReject) && (
                    <div className="space-y-1.5">
                      <Label htmlFor="approval-review-note" className="text-xs">
                        {t('approvals.reviewNoteLabel')}
                      </Label>
                      <Textarea
                        id="approval-review-note"
                        value={reviewNote}
                        onChange={(e) => setReviewNote(e.target.value)}
                        placeholder={t('approvals.reviewNotePlaceholder')}
                        rows={2}
                        className="text-xs"
                      />
                    </div>
                  )}

                  {perms.isSelfSubmitter && (
                    <p className="text-[11px] text-muted-foreground">
                      {t('approvals.selfApproveHint')}
                    </p>
                  )}

                  <div className="flex flex-wrap items-center gap-2">
                    {perms.canApprove && (
                      <Button
                        type="button"
                        size="sm"
                        disabled={busy}
                        className="gap-1.5 bg-emerald-600 text-white hover:bg-emerald-700"
                        onClick={() =>
                          void runAction(
                            () => approveDocumentApproval(spaceId, requestId, reviewNote.trim() || undefined),
                            'approvals.approvedToast',
                          )
                        }
                        data-testid="approval-approve-btn"
                      >
                        <CheckCircle2 className="size-3.5" />
                        <span>{t('approvals.approveAction')}</span>
                      </Button>
                    )}

                    {perms.canReject && (
                      <Button
                        type="button"
                        size="sm"
                        variant="destructive"
                        disabled={busy}
                        className="gap-1.5"
                        onClick={() =>
                          void runAction(
                            () => rejectDocumentApproval(spaceId, requestId, reviewNote.trim() || undefined),
                            'approvals.rejectedToast',
                          )
                        }
                        data-testid="approval-reject-btn"
                      >
                        <XCircle className="size-3.5" />
                        <span>{t('approvals.rejectAction')}</span>
                      </Button>
                    )}

                    {perms.canDelegate && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        className="gap-1.5"
                        onClick={() => setDelegateOpen((v) => !v)}
                        data-testid="approval-delegate-toggle"
                      >
                        <Forward className="size-3.5" />
                        <span>{t('approvals.delegateAction')}</span>
                      </Button>
                    )}

                    {perms.canRemind && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={reminding || busy}
                        className="gap-1.5"
                        onClick={() => void handleRemind()}
                        data-testid="approval-remind-btn"
                      >
                        {reminding ? (
                          <Loader2 className="size-3.5 animate-spin" />
                        ) : (
                          <BellRing className="size-3.5" />
                        )}
                        <span>{t('approvals.remindAction')}</span>
                      </Button>
                    )}

                    {perms.canWithdraw && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={busy}
                        className="ml-auto gap-1.5 text-destructive hover:text-destructive"
                        onClick={() => setWithdrawConfirmOpen(true)}
                        data-testid="approval-withdraw-btn"
                      >
                        <Undo2 className="size-3.5" />
                        <span>{t('approvals.withdrawAction')}</span>
                      </Button>
                    )}
                  </div>

                  {/* Delegate Form */}
                  {delegateOpen && (
                    <form
                      onSubmit={(e) => void handleDelegate(e)}
                      className="space-y-2.5 rounded-lg border bg-background p-3"
                    >
                      <div className="space-y-1">
                        <Label className="text-[11px]">{t('approvals.delegateToLabel')}</Label>
                        <EmployeePicker
                          value={delegateTarget}
                          onChange={setDelegateTarget}
                          placeholder={t('approvals.delegatePlaceholder')}
                        />
                      </div>
                      <Input
                        value={delegateReason}
                        onChange={(e) => setDelegateReason(e.target.value)}
                        placeholder={t('approvals.delegateReasonPlaceholder')}
                        className="h-8 text-xs"
                      />
                      <div className="flex justify-end gap-1.5">
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-7 text-xs"
                          onClick={() => setDelegateOpen(false)}
                        >
                          {t('common.cancel')}
                        </Button>
                        <Button
                          type="submit"
                          size="sm"
                          className="h-7 text-xs"
                          disabled={busy || !delegateTarget}
                        >
                          {t('approvals.confirmDelegate')}
                        </Button>
                      </div>
                    </form>
                  )}
                </div>
              )}
            </div>
          )}
        </DialogContent>
      </Dialog>

      <AlertDialog open={withdrawConfirmOpen} onOpenChange={setWithdrawConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('approvals.withdrawConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('approvals.withdrawConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              disabled={busy}
              onClick={() => {
                setWithdrawConfirmOpen(false)
                void runAction(
                  () => withdrawDocumentApproval(spaceId, requestId),
                  'approvals.withdrawnToast',
                )
              }}
            >
              {t('approvals.withdrawAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

export interface ApprovalsPanelProps {
  spaceId: string
  node?: SpaceNode | null
  onPendingCountChange?: (count: number) => void
}

export function ApprovalsPanel({ spaceId, node, onPendingCountChange }: ApprovalsPanelProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const [statusFilter, setStatusFilter] = useState('')
  const [selected, setSelected] = useState<ApprovalRequest | null>(null)
  const [submitOpen, setSubmitOpen] = useState(false)

  const approvalsQ = useQuery({
    queryKey: ['space-approvals', spaceId, node?.nodeId ?? '', statusFilter],
    queryFn: ({ signal }) =>
      listSpaceApprovals(spaceId, {
        nodeId: node?.nodeId,
        status: statusFilter || undefined,
        page: 1,
        pageSize: 30,
        signal,
      }),
    enabled: Boolean(spaceId),
    staleTime: 15_000,
    retry: false,
  })

  const items = useMemo(() => approvalsQ.data?.items ?? [], [approvalsQ.data?.items])
  const { getUser, getDisplayName } = useResolvedUsers(items.map((it) => it.submitterAccountId))

  const pendingCount = useMemo(
    () => items.filter((it) => it.status === 'pending').length,
    [items],
  )

  useEffect(() => {
    if (!statusFilter) {
      onPendingCountChange?.(pendingCount)
    }
  }, [pendingCount, statusFilter, onPendingCountChange])

  return (
    <div className="flex h-full flex-col" data-testid="approvals-panel">
      {/* Header Controls */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3.5 py-2.5">
        <select
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
          aria-label={t('approvals.statusFilterLabel')}
          className="h-7 rounded-md border border-input bg-background px-2 text-xs"
          data-testid="approvals-status-filter"
        >
          <option value="">{t('approvals.statusAll')}</option>
          <option value="pending">{t('approvals.status.pending')}</option>
          <option value="approved">{t('approvals.status.approved')}</option>
          <option value="rejected">{t('approvals.status.rejected')}</option>
          <option value="withdrawn">{t('approvals.status.withdrawn')}</option>
        </select>

        <div className="flex items-center gap-1">
          {node && node.kind === 'file' && (
            <Button
              type="button"
              size="sm"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setSubmitOpen(true)}
              data-testid="approvals-new-btn"
            >
              <Plus className="size-3.5" />
              <span>{t('approvals.newApprovalBtn')}</span>
            </Button>
          )}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-7"
            onClick={() => void approvalsQ.refetch()}
            aria-label={t('common.refresh')}
          >
            <RefreshCw className={cn('size-3.5', approvalsQ.isFetching && 'animate-spin')} />
          </Button>
        </div>
      </div>

      {/* Request List */}
      <div className="flex-1 space-y-2 overflow-y-auto p-3.5">
        {approvalsQ.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center justify-center rounded-xl border border-dashed py-10 text-center text-xs text-muted-foreground">
            <CheckSquare className="mb-2 size-6 opacity-40" />
            <p>{t('approvals.emptyList')}</p>
          </div>
        ) : (
          items.map((req) => {
            const activeStage = getActiveStage(req)
            const overdue = activeStage ? isStageOverdue(activeStage) : false
            const totalStages = Math.max(1, req.stages?.length ?? 1)
            const currentStageNum = Math.min((req.currentStageIndex ?? 0) + 1, totalStages)
            const submitterCard = getUser(req.submitterAccountId)
            const submitterName = getDisplayName(req.submitterAccountId)

            return (
              <button
                key={req.requestId}
                type="button"
                onClick={() => setSelected(req)}
                data-testid={`approval-row-${req.requestId}`}
                className="w-full space-y-1.5 rounded-lg border bg-card p-3 text-left text-xs transition-colors hover:border-primary/40 hover:bg-muted/30"
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  <FileText className="size-3.5 shrink-0 text-primary" />
                  <span className="min-w-0 flex-1 truncate font-medium text-foreground">
                    {req.title || req.targetName || req.requestId}
                  </span>
                  <span
                    className={cn(
                      'rounded-full px-1.5 py-0.5 text-[10px] font-medium',
                      statusBadgeClass(req.status),
                    )}
                  >
                    {t(`approvals.status.${req.status}`, { defaultValue: req.status })}
                  </span>
                </div>

                {req.changeNote && (
                  <p className="line-clamp-2 text-[11px] text-muted-foreground">{req.changeNote}</p>
                )}

                <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                  <span className="inline-flex items-center gap-1">
                    <Avatar className="size-4">
                      {submitterCard?.avatar && (
                        <AvatarImage src={resolveApiUrl(submitterCard.avatar)} alt={submitterName} />
                      )}
                      <AvatarFallback className="text-[9px]">
                        {submitterName[0]?.toUpperCase() || '?'}
                      </AvatarFallback>
                    </Avatar>
                    <span>{submitterName}</span>
                  </span>
                  {totalStages > 1 && (
                    <span className="tabular-nums rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                      {t('approvals.stageProgressLabel', {
                        current: currentStageNum,
                        total: totalStages,
                      })}
                    </span>
                  )}
                  {(overdue || req.escalationCount > 0) && req.status === 'pending' && (
                    <span className="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300">
                      <AlertTriangle className="size-2.5" />
                      {t('approvals.slaAlertBadge')}
                    </span>
                  )}
                  <span className="ml-auto inline-flex items-center gap-1">
                    <Clock className="size-3" />
                    {formatRelativeTime(req.createdAt, i18n.language)}
                  </span>
                </div>
              </button>
            )
          })
        )}
      </div>

      {/* Submit Approval Modal */}
      {node && (
        <SubmitApprovalModal
          open={submitOpen}
          onOpenChange={setSubmitOpen}
          spaceId={spaceId}
          nodeId={node.nodeId}
          targetName={node.name}
          baseVersionNo={getNodeVersionNo(node)}
          mimeType={node.mimeType}
          onSubmitted={() => {
            void queryClient.invalidateQueries({ queryKey: ['space-approvals', spaceId] })
          }}
        />
      )}

      {/* Detail Modal */}
      {selected && (
        <ApprovalDetailDialog
          open
          onOpenChange={(o) => !o && setSelected(null)}
          spaceId={selected.spaceId}
          requestId={selected.requestId}
          initialRequest={selected}
          onUpdated={(updated) => {
            setSelected(updated)
            void queryClient.invalidateQueries({ queryKey: ['space-approvals', spaceId] })
            if (updated.status === 'approved') {
              const targetNodeId = updated.publishedNodeId || updated.nodeId || node?.nodeId
              if (targetNodeId) {
                void queryClient.invalidateQueries({ queryKey: ['node', spaceId, targetNodeId] })
                void queryClient.invalidateQueries({
                  queryKey: ['node', spaceId, targetNodeId, 'content'],
                })
                void queryClient.invalidateQueries({
                  queryKey: ['node-versions', spaceId, targetNodeId],
                })
              }
              void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
              void queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'usage'] })
            }
          }}
        />
      )}
    </div>
  )
}
