import { EmployeePicker } from '@/components/EmployeePicker'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { DiffViewer } from '@/features/history/DiffViewer'
import * as approvalsAPI from '@/lib/api/approvals'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import type {
  ApprovalDiffPayload,
  ApprovalRequest,
  ApprovalStage,
  DirectoryUserCard,
} from '@kanri/contracts-sdk'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { useRealtimeStore } from '@/stores/realtime'
import { useSessionStore } from '@/stores/session'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Clock,
  Forward,
  Loader2,
  Undo2,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  getApprovalActionPermissions,
  isStageOverdue,
} from './approvalUtils'

interface ApprovalDetailModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  requestId: string
  initialRequest?: ApprovalRequest | null
  onUpdated?: (updated: ApprovalRequest) => void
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

export function ApprovalDetailModal({
  open,
  onOpenChange,
  spaceId,
  requestId,
  initialRequest,
  onUpdated,
}: ApprovalDetailModalProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const currentAccountId = useSessionStore((s) => s.profile?.accountId)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const requestWorkspaceRefresh = useRealtimeStore((s) => s.requestWorkspaceRefresh)

  const [req, setReq] = useState<ApprovalRequest | null>(initialRequest ?? null)
  const [diff, setDiff] = useState<ApprovalDiffPayload | null>(null)
  const [loading, setLoading] = useState(false)
  const [diffError, setDiffError] = useState<string | null>(null)
  const [reviewNote, setReviewNote] = useState('')
  const [busy, setBusy] = useState(false)

  // Delegation controls
  const [delegateOpen, setDelegateOpen] = useState(false)
  const [delegateTarget, setDelegateTarget] = useState<DirectoryUserCard | null>(null)
  const [delegateReason, setDelegateReason] = useState('')

  // Withdraw confirmation
  const [withdrawConfirmOpen, setWithdrawConfirmOpen] = useState(false)

  const loadDetail = useCallback(
    async (signal?: AbortSignal) => {
      if (!open || !spaceId || !requestId) return
      setLoading(true)
      setDiffError(null)
      try {
        const [detail, diffRes] = await Promise.all([
          approvalsAPI.getDocumentApproval(spaceId, requestId, signal),
          approvalsAPI.diffDocumentApproval(spaceId, requestId, signal).catch((err) => {
            if (!signal?.aborted) {
              setDiffError(mapApiError(err, t('common.unknownError')).message)
            }
            return null
          }),
        ])
        if (signal?.aborted) return
        setReq(detail)
        setDiff(diffRes)
        const idsToResolve: Array<string | undefined> = [
          detail.submitterAccountId,
          detail.decidedBy,
          ...(detail.reviewerAccountIds ?? []),
          ...(detail.approvals ?? []).map((a) => a.accountId),
        ]
        for (const st of detail.stages ?? []) {
          idsToResolve.push(...(st.reviewerAccountIds ?? []))
          idsToResolve.push(...(st.approvals ?? []).map((a) => a.accountId))
          idsToResolve.push(...(st.escalatedTo ?? []))
          for (const dl of st.delegations ?? []) {
            idsToResolve.push(dl.fromAccountId, dl.toAccountId, dl.delegatedBy)
          }
        }
        void resolveIds(idsToResolve)
      } catch (err) {
        if (!signal?.aborted) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        if (!signal?.aborted) setLoading(false)
      }
    },
    [open, spaceId, requestId, resolveIds, t],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    void loadDetail(ctrl.signal)
    return () => ctrl.abort()
  }, [loadDetail])

  const displayName = (accountId?: string) => {
    if (!accountId) return '—'
    const u = usersById[accountId]
    return u?.nickname || u?.username || accountId.slice(0, 8)
  }

  const perms = useMemo(
    () => (req ? getApprovalActionPermissions(req, currentAccountId) : null),
    [req, currentAccountId],
  )

  const handleAfterMutation = (updated: ApprovalRequest, msg: string) => {
    setReq(updated)
    setReviewNote('')
    setDelegateOpen(false)
    setDelegateTarget(null)
    setDelegateReason('')
    onUpdated?.(updated)
    void queryClient.invalidateQueries({ queryKey: ['my-approvals-pending-count'] })
    void queryClient.invalidateQueries({ queryKey: ['approvals-list'] })
    if (updated.status === 'approved') {
      requestWorkspaceRefresh()
    }
    toast.success(msg)
  }

  const handleApprove = async () => {
    if (!req) return
    setBusy(true)
    try {
      const updated = await approvalsAPI.approveDocumentApproval(
        spaceId,
        req.requestId,
        reviewNote.trim() || undefined,
      )
      handleAfterMutation(updated, t('approvals.approvedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleReject = async () => {
    if (!req) return
    setBusy(true)
    try {
      const updated = await approvalsAPI.rejectDocumentApproval(
        spaceId,
        req.requestId,
        reviewNote.trim() || undefined,
      )
      handleAfterMutation(updated, t('approvals.rejectedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleWithdraw = async () => {
    if (!req) return
    setWithdrawConfirmOpen(false)
    setBusy(true)
    try {
      const updated = await approvalsAPI.withdrawDocumentApproval(
        spaceId,
        req.requestId,
        reviewNote.trim() || undefined,
      )
      handleAfterMutation(updated, t('approvals.withdrawnToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleDelegate = async () => {
    if (!req || !delegateTarget) return
    setBusy(true)
    try {
      const updated = await approvalsAPI.delegateDocumentApproval(spaceId, req.requestId, {
        toAccountId: delegateTarget.accountId,
        reason: delegateReason.trim() || undefined,
      })
      handleAfterMutation(updated, t('approvals.delegatedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const renderStageStep = (st: ApprovalStage, idx: number) => {
    const overdue = isStageOverdue(st)
    const approvedSet = new Set((st.approvals ?? []).map((a) => a.accountId))
    const statusIcon =
      st.status === 'approved' ? (
        <CheckCircle2 className="size-4 text-emerald-600" />
      ) : st.status === 'rejected' ? (
        <XCircle className="size-4 text-destructive" />
      ) : st.status === 'escalated' || overdue ? (
        <AlertTriangle className="size-4 text-amber-600" />
      ) : st.status === 'active' ? (
        <Clock className="size-4 text-primary" />
      ) : (
        <span className="flex h-4 w-4 items-center justify-center rounded-full border text-[10px] text-muted-foreground">
          {idx + 1}
        </span>
      )

    return (
      <div
        key={st.index}
        className={`rounded-lg border p-3 text-xs ${
          st.status === 'active'
            ? 'border-primary/50 bg-primary/5'
            : st.status === 'escalated'
              ? 'border-amber-500/50 bg-amber-500/5'
              : 'bg-card'
        }`}
        data-testid={`approval-stage-step-${st.index}`}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 font-medium">
            {statusIcon}
            <span>{st.name || t('approvals.defaultStageName', { index: idx + 1 })}</span>
            <span
              className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${statusBadgeClass(st.status)}`}
            >
              {t(`approvals.stageStatus.${st.status}`, { defaultValue: st.status })}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
            <span>
              {t('approvals.quorumProgress', {
                approved: (st.approvals ?? []).length,
                required: st.requiredApprovals || 1,
              })}
            </span>
            {st.dueAt && (
              <span className={overdue ? 'font-medium text-destructive' : ''}>
                {overdue
                  ? t('approvals.slaOverdue', { time: formatDateTime(st.dueAt, i18n.language) })
                  : t('approvals.slaDue', { time: formatDateTime(st.dueAt, i18n.language) })}
              </span>
            )}
          </div>
        </div>

        {st.reviewerAccountIds && st.reviewerAccountIds.length > 0 && (
          <div className="mt-2 flex flex-wrap gap-1.5">
            {st.reviewerAccountIds.map((rid) => {
              const hasApproved = approvedSet.has(rid)
              return (
                <span
                  key={rid}
                  className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] ${
                    hasApproved
                      ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      : 'bg-muted text-muted-foreground'
                  }`}
                >
                  {hasApproved && <Check className="size-3" />}
                  <span>{displayName(rid)}</span>
                </span>
              )
            })}
          </div>
        )}

        {st.delegations && st.delegations.length > 0 && (
          <div className="mt-2 space-y-1 border-t pt-2 text-[11px] text-muted-foreground">
            {st.delegations.map((dl, dlIdx) => (
              <p key={dlIdx}>
                {t('approvals.delegationRecord', {
                  from: displayName(dl.fromAccountId),
                  to: displayName(dl.toAccountId),
                })}
                {dl.reason ? ` — ${dl.reason}` : ''}
              </p>
            ))}
          </div>
        )}
      </div>
    )
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-4xl"
        data-testid="approval-detail-modal"
      >
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <span>{req?.title || req?.targetName || t('approvals.detailTitle')}</span>
            {req && (
              <span
                className={`rounded-full px-2 py-0.5 text-xs font-medium ${statusBadgeClass(req.status)}`}
              >
                {t(`approvals.status.${req.status}`, { defaultValue: req.status })}
              </span>
            )}
          </DialogTitle>
        </DialogHeader>

        {loading && !req ? (
          <div className="flex justify-center py-14">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : !req ? (
          <p className="py-10 text-center text-sm text-muted-foreground">{t('common.empty')}</p>
        ) : (
          <div className="space-y-5">
            {/* Summary metadata */}
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border bg-muted/20 px-4 py-3 text-xs text-muted-foreground">
              <div className="flex items-center gap-1.5">
                <span>{t('approvals.submittedBy')}:</span>
                <Avatar className="h-5 w-5">
                  {usersById[req.submitterAccountId]?.avatar && (
                    <AvatarImage
                      src={resolveApiUrl(usersById[req.submitterAccountId]!.avatar!)}
                      alt={displayName(req.submitterAccountId)}
                    />
                  )}
                  <AvatarFallback className="text-[10px]">
                    {displayName(req.submitterAccountId)[0]?.toUpperCase()}
                  </AvatarFallback>
                </Avatar>
                <span className="font-medium text-foreground">
                  {displayName(req.submitterAccountId)}
                </span>
              </div>
              {req.targetName && (
                <span>
                  {t('approvals.targetFile')}: <strong className="text-foreground">{req.targetName}</strong>
                </span>
              )}
              <span>{formatRelativeTime(req.createdAt, i18n.language)}</span>
              {req.changeNote && (
                <p className="w-full text-foreground">{req.changeNote}</p>
              )}
            </div>

            {/* Multi-stage progress stepper */}
            {req.stages && req.stages.length > 0 && (
              <section className="space-y-2" data-testid="approval-stepper">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  {t('approvals.stagesProgressTitle')}
                </h3>
                <div className="space-y-2">
                  {req.stages.map((st, idx) => renderStageStep(st, idx))}
                </div>
              </section>
            )}

            {/* Line-by-line diff viewer */}
            <section className="space-y-2">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                {t('approvals.diffSectionTitle')}
              </h3>
              {diff ? (
                <DiffViewer
                  diff={{
                    nodeId: diff.nodeId || req.nodeId || req.requestId,
                    fromVersion: diff.baseVersionNo,
                    toVersion: diff.baseVersionNo + 1,
                    lines: diff.lines,
                  }}
                  filename={req.targetName}
                  spaceId={spaceId}
                />
              ) : diffError ? (
                <p className="rounded-lg border border-dashed py-6 text-center text-xs text-muted-foreground">
                  {diffError}
                </p>
              ) : (
                <div className="flex justify-center py-6">
                  <Loader2 className="size-4 animate-spin text-muted-foreground" />
                </div>
              )}
            </section>

            {/* Decision history */}
            {((req.approvals && req.approvals.length > 0) || req.decidedBy) && (
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  {t('approvals.decisionHistoryTitle')}
                </h3>
                <div className="space-y-1.5 rounded-xl border bg-card p-3 text-xs">
                  {(req.approvals ?? []).map((v, i) => (
                    <div key={`${v.accountId}-${i}`} className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-medium text-emerald-700 dark:text-emerald-300">
                        {displayName(v.accountId)} · {t('approvals.status.approved')}
                      </span>
                      <span className="text-muted-foreground">
                        {formatRelativeTime(v.approvedAt, i18n.language)}
                      </span>
                      {v.reviewNote && (
                        <p className="w-full text-muted-foreground">{v.reviewNote}</p>
                      )}
                    </div>
                  ))}
                  {req.decidedBy && req.status !== 'approved' && (
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-medium">
                        {displayName(req.decidedBy)} ·{' '}
                        {t(`approvals.status.${req.status}`, { defaultValue: req.status })}
                      </span>
                      {req.decidedAt && (
                        <span className="text-muted-foreground">
                          {formatRelativeTime(req.decidedAt, i18n.language)}
                        </span>
                      )}
                      {req.reviewNote && (
                        <p className="w-full text-muted-foreground">{req.reviewNote}</p>
                      )}
                    </div>
                  )}
                </div>
              </section>
            )}

            {/* Review actions when pending */}
            {req.status === 'pending' && perms && (
              <section className="space-y-3 rounded-xl border bg-muted/20 p-4">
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
                    data-testid="approval-review-note"
                  />
                </div>

                {perms.isSelfSubmitter && (
                  <p className="text-xs text-muted-foreground">
                    {t('approvals.selfApproveHint')}
                  </p>
                )}

                {delegateOpen && (
                  <div
                    className="space-y-2.5 rounded-lg border bg-background p-3"
                    data-testid="approval-delegate-panel"
                  >
                    <Label className="text-xs">{t('approvals.delegateToLabel')}</Label>
                    <EmployeePicker
                      value={delegateTarget}
                      onChange={setDelegateTarget}
                      placeholder={t('approvals.delegatePlaceholder')}
                      testId="approval-delegate-picker"
                    />
                    <Input
                      value={delegateReason}
                      onChange={(e) => setDelegateReason(e.target.value)}
                      placeholder={t('approvals.delegateReasonPlaceholder')}
                      className="h-8 text-xs"
                      data-testid="approval-delegate-reason"
                    />
                    <div className="flex justify-end gap-2">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setDelegateOpen(false)}
                      >
                        {t('common.cancel')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        disabled={busy || !delegateTarget}
                        onClick={() => void handleDelegate()}
                        data-testid="approval-delegate-submit"
                      >
                        {busy && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                        {t('approvals.confirmDelegate')}
                      </Button>
                    </div>
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {perms.canWithdraw && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => setWithdrawConfirmOpen(true)}
                        className="gap-1.5"
                        data-testid="approval-withdraw-btn"
                      >
                        <Undo2 className="size-3.5" />
                        <span>{t('approvals.withdrawAction')}</span>
                      </Button>
                    )}
                    {perms.canDelegate && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => setDelegateOpen((v) => !v)}
                        className="gap-1.5"
                        data-testid="approval-delegate-btn"
                      >
                        <Forward className="size-3.5" />
                        <span>{t('approvals.delegateAction')}</span>
                      </Button>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    {perms.canReject && (
                      <Button
                        type="button"
                        size="sm"
                        variant="destructive"
                        disabled={busy}
                        onClick={() => void handleReject()}
                        className="gap-1.5"
                        data-testid="approval-reject-btn"
                      >
                        <XCircle className="size-3.5" />
                        <span>{t('approvals.rejectAction')}</span>
                      </Button>
                    )}
                    {perms.canApprove && (
                      <Button
                        type="button"
                        size="sm"
                        disabled={busy}
                        onClick={() => void handleApprove()}
                        className="gap-1.5"
                        data-testid="approval-approve-btn"
                      >
                        {busy ? (
                          <Loader2 className="size-3.5 animate-spin" />
                        ) : (
                          <CheckCircle2 className="size-3.5" />
                        )}
                        <span>{t('approvals.approveAction')}</span>
                      </Button>
                    )}
                  </div>
                </div>
              </section>
            )}
          </div>
        )}
      </DialogContent>

      <AlertDialog open={withdrawConfirmOpen} onOpenChange={setWithdrawConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('approvals.withdrawConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('approvals.withdrawConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleWithdraw()}>
              {t('approvals.withdrawAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Dialog>
  )
}
