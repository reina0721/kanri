'use client'

import './i18n'
import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { GitPullRequestDraft, Loader2, Plus, Trash2, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { nodesAPI } from '@/lib/api'
import { mapApiError } from '@/lib/api/errors'
import { submitDocumentApproval } from './api'
import { EmployeePicker } from './EmployeePicker'
import type { ApprovalRequest, DirectoryUserCard, StageSpec } from './types'

interface StageDraft {
  id: string
  name: string
  reviewers: DirectoryUserCard[]
  requiredApprovals: number
  slaHours: string
  escalationReviewers: DirectoryUserCard[]
}

function makeStage(index: number, defaultName: string): StageDraft {
  return {
    id: `stage-${index}-${Math.random().toString(36).slice(2, 7)}`,
    name: defaultName,
    reviewers: [],
    requiredApprovals: 1,
    slaHours: '24',
    escalationReviewers: [],
  }
}

export interface SubmitApprovalModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId?: string
  parentId?: string
  targetName: string
  baseVersionNo?: number
  mimeType?: string
  proposedContent?: string
  initialChangeNote?: string
  triggeredByPolicy?: boolean
  onSubmitted?: (req: ApprovalRequest) => void
}

export function SubmitApprovalModal({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  parentId,
  targetName,
  baseVersionNo,
  mimeType,
  proposedContent,
  initialChangeNote = '',
  triggeredByPolicy = false,
  onSubmitted,
}: SubmitApprovalModalProps) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const [title, setTitle] = useState('')
  const [changeNote, setChangeNote] = useState('')
  const [content, setContent] = useState('')
  const [loadingContent, setLoadingContent] = useState(false)
  const [useStages, setUseStages] = useState(false)
  const [stages, setStages] = useState<StageDraft[]>([])
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setTitle(targetName)
    setChangeNote(initialChangeNote)
    setUseStages(false)
    setStages([makeStage(1, t('approvals.defaultStageName', { index: 1 }))])

    if (proposedContent !== undefined) {
      setContent(proposedContent)
      setLoadingContent(false)
      return
    }
    if (!nodeId || !spaceId) {
      setContent('')
      setLoadingContent(false)
      return
    }
    const ctrl = new AbortController()
    setLoadingContent(true)
    nodesAPI
      .readNodeTextContent(spaceId, nodeId, { signal: ctrl.signal })
      .then((res) => {
        if (!ctrl.signal.aborted) setContent(res.content ?? '')
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setContent('')
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoadingContent(false)
      })
    return () => ctrl.abort()
  }, [open, targetName, initialChangeNote, proposedContent, nodeId, spaceId, t])

  const updateStage = (id: string, patch: Partial<StageDraft>) => {
    setStages((prev) => prev.map((s) => (s.id === id ? { ...s, ...patch } : s)))
  }

  const addStage = () => {
    setStages((prev) => [
      ...prev,
      makeStage(prev.length + 1, t('approvals.defaultStageName', { index: prev.length + 1 })),
    ])
  }

  const removeStage = (id: string) => {
    setStages((prev) => (prev.length > 1 ? prev.filter((s) => s.id !== id) : prev))
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (submitting || loadingContent) return
    setSubmitting(true)
    try {
      const stageSpecs: StageSpec[] | undefined = useStages
        ? stages.map((st, idx) => {
            const sla = Number.parseInt(st.slaHours, 10)
            const reqCount = Math.max(1, st.requiredApprovals || 1)
            return {
              name: st.name.trim() || t('approvals.defaultStageName', { index: idx + 1 }),
              reviewerAccountIds: st.reviewers.map((u) => u.accountId),
              requiredApprovals: reqCount,
              slaHours: Number.isFinite(sla) && sla > 0 ? sla : undefined,
              escalationAccountIds:
                st.escalationReviewers.length > 0
                  ? st.escalationReviewers.map((u) => u.accountId)
                  : undefined,
            }
          })
        : undefined

      const created = await submitDocumentApproval(spaceId, {
        nodeId,
        parentId: nodeId ? undefined : parentId,
        targetName,
        baseVersionNo,
        content,
        mimeType,
        title: title.trim() || targetName,
        changeNote: changeNote.trim() || undefined,
        stages: stageSpecs,
      })

      void queryClient.invalidateQueries({ queryKey: ['space-approvals', spaceId] })
      toast.success(t('approvals.submittedToast'))
      onSubmitted?.(created)
      onOpenChange(false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[88vh] overflow-y-auto sm:max-w-2xl"
        data-testid="submit-approval-modal"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GitPullRequestDraft className="size-4 text-primary" />
            <span>{t('approvals.submitTitle')}</span>
          </DialogTitle>
          <DialogDescription>
            {triggeredByPolicy
              ? t('approvals.submitPolicyTriggeredDesc', { name: targetName })
              : t('approvals.submitDesc', { name: targetName })}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="approval-title">{t('approvals.requestTitleLabel')}</Label>
            <Input
              id="approval-title"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={targetName}
              required
              data-testid="approval-title-input"
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="approval-note">{t('approvals.changeSummaryLabel')}</Label>
            <Textarea
              id="approval-note"
              value={changeNote}
              onChange={(e) => setChangeNote(e.target.value)}
              placeholder={t('approvals.changeSummaryPlaceholder')}
              rows={3}
              data-testid="approval-note-input"
            />
          </div>

          {loadingContent && (
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              <Loader2 className="size-3.5 animate-spin" />
              <span>{t('approvals.loadingContent')}</span>
            </div>
          )}

          {/* Multi-Stage Serial / Quorum Builder */}
          <div className="space-y-3 rounded-xl border bg-muted/20 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p className="text-xs font-semibold">{t('approvals.workflowChainTitle')}</p>
                <p className="text-[11px] text-muted-foreground">
                  {useStages ? t('approvals.customChainHint') : t('approvals.defaultChainHint')}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                onClick={() => setUseStages((v) => !v)}
                data-testid="approval-toggle-stages"
              >
                {useStages ? t('approvals.useDefaultReviewers') : t('approvals.configureStages')}
              </Button>
            </div>

            {useStages && (
              <div className="space-y-3 pt-1">
                {stages.map((st, idx) => (
                  <div
                    key={st.id}
                    className="space-y-2.5 rounded-lg border bg-background p-3"
                    data-testid={`approval-stage-editor-${idx}`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 text-xs font-semibold">
                        <span className="tabular-nums flex size-5 items-center justify-center rounded-full bg-primary/15 text-[11px] text-primary">
                          {idx + 1}
                        </span>
                        {t('approvals.stageHeading', { index: idx + 1 })}
                      </span>
                      {stages.length > 1 && (
                        <Button
                          type="button"
                          size="icon"
                          variant="ghost"
                          className="size-6 text-muted-foreground hover:text-destructive"
                          onClick={() => removeStage(st.id)}
                          aria-label={t('common.delete')}
                        >
                          <Trash2 className="size-3.5" />
                        </Button>
                      )}
                    </div>

                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                      <div className="space-y-1">
                        <Label className="text-[11px]">{t('approvals.stageNameLabel')}</Label>
                        <Input
                          value={st.name}
                          onChange={(e) => updateStage(st.id, { name: e.target.value })}
                          className="h-8 text-xs"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label className="text-[11px]">{t('approvals.quorumLabel')}</Label>
                        <Input
                          type="number"
                          min={1}
                          max={20}
                          value={st.requiredApprovals}
                          onChange={(e) =>
                            updateStage(st.id, {
                              requiredApprovals: Math.max(
                                1,
                                Number.parseInt(e.target.value, 10) || 1,
                              ),
                            })
                          }
                          className="h-8 text-xs tabular-nums"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label className="text-[11px]">{t('approvals.slaHoursLabel')}</Label>
                        <Input
                          type="number"
                          min={0}
                          max={720}
                          value={st.slaHours}
                          onChange={(e) => updateStage(st.id, { slaHours: e.target.value })}
                          placeholder="24"
                          className="h-8 text-xs tabular-nums"
                        />
                      </div>
                    </div>

                    <div className="space-y-1.5">
                      <Label className="text-[11px]">{t('approvals.reviewersLabel')}</Label>
                      {st.reviewers.length > 0 && (
                        <div className="flex flex-wrap gap-1.5 pb-1">
                          {st.reviewers.map((u) => (
                            <span
                              key={u.accountId}
                              className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-xs"
                            >
                              <span>{u.nickname || u.username}</span>
                              <button
                                type="button"
                                onClick={() =>
                                  updateStage(st.id, {
                                    reviewers: st.reviewers.filter(
                                      (x) => x.accountId !== u.accountId,
                                    ),
                                  })
                                }
                                aria-label={t('common.remove')}
                              >
                                <X className="size-3" />
                              </button>
                            </span>
                          ))}
                        </div>
                      )}
                      <EmployeePicker
                        value={null}
                        onChange={(picked) => {
                          if (!picked) return
                          if (st.reviewers.some((r) => r.accountId === picked.accountId)) return
                          updateStage(st.id, { reviewers: [...st.reviewers, picked] })
                        }}
                        placeholder={t('approvals.addReviewerPlaceholder')}
                      />
                    </div>

                    <div className="space-y-1.5">
                      <Label className="text-[11px] text-muted-foreground">
                        {t('approvals.escalationReviewersLabel')}
                      </Label>
                      {st.escalationReviewers.length > 0 && (
                        <div className="flex flex-wrap gap-1.5 pb-1">
                          {st.escalationReviewers.map((u) => (
                            <span
                              key={u.accountId}
                              className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-xs text-amber-800 dark:text-amber-300"
                            >
                              <span>{u.nickname || u.username}</span>
                              <button
                                type="button"
                                onClick={() =>
                                  updateStage(st.id, {
                                    escalationReviewers: st.escalationReviewers.filter(
                                      (x) => x.accountId !== u.accountId,
                                    ),
                                  })
                                }
                                aria-label={t('common.remove')}
                              >
                                <X className="size-3" />
                              </button>
                            </span>
                          ))}
                        </div>
                      )}
                      <EmployeePicker
                        value={null}
                        onChange={(picked) => {
                          if (!picked) return
                          if (st.escalationReviewers.some((r) => r.accountId === picked.accountId))
                            return
                          updateStage(st.id, {
                            escalationReviewers: [...st.escalationReviewers, picked],
                          })
                        }}
                        placeholder={t('approvals.addReviewerPlaceholder')}
                      />
                    </div>
                  </div>
                ))}

                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={addStage}
                  className="w-full gap-1.5 text-xs"
                  data-testid="approval-add-stage-btn"
                >
                  <Plus className="size-3.5" />
                  <span>{t('approvals.addStage')}</span>
                </Button>
              </div>
            )}
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              disabled={submitting || loadingContent}
              data-testid="approval-submit-btn"
            >
              {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('approvals.submitAction')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
