import { ApprovalDetailModal } from '@/features/approvals/ApprovalDetailModal'
import {
  computeInlineDiffLines,
  getApprovalActionPermissions,
  getStageProgress,
  isStageOverdue,
} from '@/features/approvals/approvalUtils'
import { SubmitApprovalModal } from '@/features/approvals/SubmitApprovalModal'
import * as approvalsAPI from '@/lib/api/approvals'
import type { ApprovalRequest } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/approvals', () => ({
  getDocumentApproval: vi.fn(),
  diffDocumentApproval: vi.fn(),
  approveDocumentApproval: vi.fn(),
  rejectDocumentApproval: vi.fn(),
  withdrawDocumentApproval: vi.fn(),
  delegateDocumentApproval: vi.fn(),
  submitDocumentApproval: vi.fn(),
}))

vi.mock('@/lib/api/directory', () => ({
  searchUserDirectory: vi.fn().mockResolvedValue({ items: [] }),
  resolveUsersByIds: vi.fn().mockResolvedValue([]),
}))

function makeMultiStageRequest(overrides?: Partial<ApprovalRequest>): ApprovalRequest {
  return {
    requestId: 'req-42',
    spaceId: 'sp1',
    nodeId: 'n1',
    targetName: 'Policy.md',
    baseVersionNo: 3,
    title: 'Update Security Policy',
    changeNote: 'Added 2FA requirement',
    status: 'pending',
    submitterAccountId: 'author-1',
    reviewerAccountIds: ['rev-1', 'rev-2'],
    requiredApprovals: 1,
    approvals: [],
    stages: [
      {
        index: 0,
        name: 'Team Lead',
        status: 'approved',
        reviewerAccountIds: ['rev-lead'],
        requiredApprovals: 1,
        approvals: [{ accountId: 'rev-lead', approvedAt: '2026-12-10T10:00:00Z' }],
        delegations: [],
        slaHours: 24,
        completedAt: '2026-12-10T10:00:00Z',
      },
      {
        index: 1,
        name: 'Security Review',
        status: 'active',
        reviewerAccountIds: ['rev-1'],
        requiredApprovals: 1,
        approvals: [],
        delegations: [],
        slaHours: 24,
        dueAt: '2020-01-01T00:00:00Z',
      },
    ],
    currentStageIndex: 1,
    escalationCount: 0,
    createdAt: '2026-12-10T09:00:00Z',
    updatedAt: '2026-12-10T10:00:00Z',
    ...overrides,
  }
}

describe('Approvals Workbench utilities and modals', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useSessionStore.setState({
      profile: { accountId: 'rev-1', uid: 2, username: 'reviewer1' },
    })
  })

  it('computes multi-stage progress, SLA overdue, permissions, and inline diff lines', () => {
    const req = makeMultiStageRequest()
    const progress = getStageProgress(req)
    expect(progress).toEqual({
      total: 2,
      completed: 1,
      activeIndex: 1,
      isMultiStage: true,
    })

    expect(isStageOverdue(req.stages[1]!, Date.parse('2026-12-11T00:00:00Z'))).toBe(true)
    expect(isStageOverdue(req.stages[0]!, Date.parse('2026-12-11T00:00:00Z'))).toBe(false)

    const reviewerPerms = getApprovalActionPermissions(req, 'rev-1')
    expect(reviewerPerms.canApprove).toBe(true)
    expect(reviewerPerms.canReject).toBe(true)
    expect(reviewerPerms.canDelegate).toBe(true)
    expect(reviewerPerms.canWithdraw).toBe(false)

    const authorPerms = getApprovalActionPermissions(req, 'author-1')
    expect(authorPerms.canApprove).toBe(false)
    expect(authorPerms.isSelfSubmitter).toBe(true)
    expect(authorPerms.canWithdraw).toBe(true)

    const lines = computeInlineDiffLines('line1\nold\n', 'line1\nnew\n')
    expect(lines.some((l) => l.op === 'delete' && l.text === 'old')).toBe(true)
    expect(lines.some((l) => l.op === 'insert' && l.text === 'new')).toBe(true)
  })

  it('renders multi-stage stepper, diff viewer, and approves request in ApprovalDetailModal', async () => {
    const req = makeMultiStageRequest()
    vi.mocked(approvalsAPI.getDocumentApproval).mockResolvedValue(req)
    vi.mocked(approvalsAPI.diffDocumentApproval).mockResolvedValue({
      requestId: 'req-42',
      nodeId: 'n1',
      baseVersionNo: 3,
      lines: [
        { op: 'equal', text: '# Policy', oldLine: 1, newLine: 1 },
        { op: 'delete', text: 'Old rule', oldLine: 2 },
        { op: 'insert', text: 'New 2FA rule', newLine: 2 },
      ],
    })
    vi.mocked(approvalsAPI.approveDocumentApproval).mockResolvedValue({
      ...req,
      status: 'approved',
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <ApprovalDetailModal
          open
          onOpenChange={vi.fn()}
          spaceId="sp1"
          requestId="req-42"
          initialRequest={req}
        />
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('approval-stepper')).toBeVisible()
    expect(screen.getByTestId('approval-stage-step-0')).toHaveTextContent('Team Lead')
    expect(screen.getByTestId('approval-stage-step-1')).toHaveTextContent('Security Review')
    expect(await screen.findByText('New 2FA rule')).toBeVisible()

    fireEvent.change(screen.getByTestId('approval-review-note'), {
      target: { value: 'Looks solid' },
    })
    fireEvent.click(screen.getByTestId('approval-approve-btn'))

    await waitFor(() => {
      expect(approvalsAPI.approveDocumentApproval).toHaveBeenCalledWith(
        'sp1',
        'req-42',
        'Looks solid',
      )
    })
  })

  it('configures multi-stage chain and submits approval in SubmitApprovalModal', async () => {
    vi.mocked(approvalsAPI.submitDocumentApproval).mockResolvedValue(makeMultiStageRequest())
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const onSubmitted = vi.fn()

    render(
      <QueryClientProvider client={qc}>
        <SubmitApprovalModal
          open
          onOpenChange={vi.fn()}
          spaceId="sp1"
          nodeId="n1"
          targetName="Policy.md"
          baseVersionNo={3}
          proposedContent="# Updated"
          triggeredByPolicy
          onSubmitted={onSubmitted}
        />
      </QueryClientProvider>,
    )

    fireEvent.click(screen.getByTestId('approval-toggle-stages'))
    fireEvent.click(screen.getByTestId('approval-add-stage-btn'))
    expect(screen.getByTestId('approval-stage-editor-0')).toBeVisible()
    expect(screen.getByTestId('approval-stage-editor-1')).toBeVisible()

    fireEvent.click(screen.getByTestId('approval-submit-btn'))
    await waitFor(() => {
      expect(approvalsAPI.submitDocumentApproval).toHaveBeenCalledWith(
        'sp1',
        expect.objectContaining({
          nodeId: 'n1',
          content: '# Updated',
          stages: expect.arrayContaining([
            expect.objectContaining({ requiredApprovals: 1 }),
          ]),
        }),
      )
      expect(onSubmitted).toHaveBeenCalled()
    })
  })
})
