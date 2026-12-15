import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { FeedbackPage } from './index'

const mockList = vi.fn()
const mockSummary = vi.fn()
const mockGet = vi.fn()
const mockUpdate = vi.fn()
const mockReply = vi.fn()
const mockBulk = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminFeedback: (...args: unknown[]) => mockList(...args),
    getAdminFeedbackSummary: () => mockSummary(),
    getAdminFeedback: (...args: unknown[]) => mockGet(...args),
    updateAdminFeedback: (...args: unknown[]) => mockUpdate(...args),
    replyAdminFeedback: (...args: unknown[]) => mockReply(...args),
    bulkUpdateAdminFeedback: (...args: unknown[]) => mockBulk(...args),
  }
})

const sampleItem: AdminAPI.AdminFeedbackItem = {
  feedbackId: 'fb_101',
  ticketCode: 'FB-0001',
  reporterAccountId: 'acc_alice',
  reporter: { accountId: 'acc_alice', username: 'alice', nickname: 'Alice' },
  category: 'bug',
  priority: 'high',
  status: 'open',
  title: 'Editor drop overlay gets stuck on Alt+Tab',
  description: 'Steps to reproduce...',
  attachments: [],
  clientContext: { app: 'web', pageUrl: '/s/sp1/node/n1', locale: 'en' },
  tags: ['editor'],
  replyCount: 0,
  createdAt: '2026-12-15T10:00:00Z',
  updatedAt: '2026-12-15T10:00:00Z',
}

describe('FeedbackPage triage workbench', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['admin.feedback.read', 'admin.feedback.write'],
    })
    mockSummary.mockResolvedValue({
      total: 4,
      openCount: 2,
      triagingCount: 1,
      inProgressCount: 0,
      resolvedCount: 1,
      closedCount: 0,
      wontFixCount: 0,
      unassignedCount: 2,
    } satisfies AdminAPI.AdminFeedbackSummary)
    mockList.mockResolvedValue({
      items: [sampleItem],
      total: 1,
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockGet.mockResolvedValue({
      item: sampleItem,
      replies: [],
    } satisfies AdminAPI.AdminFeedbackDetail)
    mockUpdate.mockResolvedValue({ ...sampleItem, status: 'in_progress' })
    mockReply.mockResolvedValue({
      replyId: 'fbr_99',
      feedbackId: 'fb_101',
      authorAccountId: 'acc_admin',
      authorRole: 'admin',
      isInternal: true,
      body: 'Investigating dragend handler',
      attachments: [],
      createdAt: '2026-12-15T10:15:00Z',
    })
  })

  it('lists tickets, opens detail sheet, updates triage status, and posts an internal note', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={qc}>
        <FeedbackPage />
      </QueryClientProvider>,
    )

    await expect.element(screen.getByTestId('feedback-kpi-open')).toHaveTextContent('2')
    await expect.element(screen.getByTestId('feedback-table-row-fb_101')).toBeVisible()

    await userEvent.click(screen.getByTestId('feedback-table-row-fb_101'))
    await expect.element(screen.getByTestId('feedback-detail-sheet')).toBeVisible()

    await userEvent.selectOptions(screen.getByTestId('feedback-detail-status'), 'in_progress')
    expect(mockUpdate).toHaveBeenCalledWith('fb_101', { status: 'in_progress' })

    await userEvent.click(screen.getByTestId('feedback-internal-note-switch'))
    await userEvent.fill(
      screen.getByTestId('feedback-admin-reply-input'),
      'Investigating dragend handler',
    )
    await userEvent.click(screen.getByTestId('feedback-admin-reply-submit'))
    expect(mockReply).toHaveBeenCalledWith('fb_101', {
      body: 'Investigating dragend handler',
      isInternal: true,
      attachments: undefined,
    })
  })
})
