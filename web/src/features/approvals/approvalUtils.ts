import type { ApprovalRequest, ApprovalStage, DiffLine } from '@kanri/contracts-sdk'
import { diffLines } from 'diff'

export interface StageProgressSummary {
  total: number
  completed: number
  activeIndex: number
  isMultiStage: boolean
}

export function getActiveStage(req: ApprovalRequest): ApprovalStage | null {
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

export function getStageProgress(req: ApprovalRequest): StageProgressSummary {
  const stages = req.stages ?? []
  if (stages.length === 0) {
    return {
      total: 1,
      completed: req.status === 'approved' ? 1 : 0,
      activeIndex: 0,
      isMultiStage: false,
    }
  }
  const completed = stages.filter(
    (s) => s.status === 'approved' || s.status === 'skipped',
  ).length
  const activeIdx = Math.min(
    Math.max(0, req.currentStageIndex),
    Math.max(0, stages.length - 1),
  )
  return {
    total: stages.length,
    completed,
    activeIndex: activeIdx,
    isMultiStage: stages.length > 1,
  }
}

export function isStageOverdue(stage: ApprovalStage, nowMs = Date.now()): boolean {
  if (stage.status !== 'active' && stage.status !== 'escalated') return false
  if (!stage.dueAt) return false
  const dueMs = Date.parse(stage.dueAt)
  return Number.isFinite(dueMs) && dueMs < nowMs
}

export interface ApprovalActionPermissions {
  canApprove: boolean
  canReject: boolean
  canDelegate: boolean
  canWithdraw: boolean
  isSelfSubmitter: boolean
  alreadyApproved: boolean
}

export function getApprovalActionPermissions(
  req: ApprovalRequest,
  accountId?: string | null,
): ApprovalActionPermissions {
  const isPending = req.status === 'pending'
  const uid = accountId ?? ''
  const isSelfSubmitter = Boolean(uid && req.submitterAccountId === uid)
  const activeStage = getActiveStage(req)

  const currentApprovals = activeStage ? activeStage.approvals : req.approvals
  const alreadyApproved = Boolean(
    uid && (currentApprovals ?? []).some((a) => a.accountId === uid),
  )

  const stageReviewers = activeStage
    ? [
        ...(activeStage.reviewerAccountIds ?? []),
        ...(activeStage.escalatedTo ?? []),
      ]
    : (req.reviewerAccountIds ?? [])

  const isListedReviewer =
    stageReviewers.length === 0 || (Boolean(uid) && stageReviewers.includes(uid))

  const canReview = isPending && Boolean(uid) && !isSelfSubmitter && isListedReviewer

  return {
    canApprove: canReview && !alreadyApproved,
    canReject: canReview,
    canDelegate: isPending && Boolean(uid) && !isSelfSubmitter && isListedReviewer,
    canWithdraw: isPending && Boolean(uid) && isSelfSubmitter,
    isSelfSubmitter,
    alreadyApproved,
  }
}

export function computeInlineDiffLines(oldText: string, newText: string): DiffLine[] {
  const parts = diffLines(oldText, newText)
  const lines: DiffLine[] = []
  let oldLine = 1
  let newLine = 1
  for (const part of parts) {
    const rawLines = part.value.replace(/\r\n/g, '\n').split('\n')
    if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
      rawLines.pop()
    }
    for (const text of rawLines) {
      if (part.added) {
        lines.push({ op: 'insert', text, newLine: newLine++ })
      } else if (part.removed) {
        lines.push({ op: 'delete', text, oldLine: oldLine++ })
      } else {
        lines.push({ op: 'equal', text, oldLine: oldLine++, newLine: newLine++ })
      }
    }
  }
  return lines
}
