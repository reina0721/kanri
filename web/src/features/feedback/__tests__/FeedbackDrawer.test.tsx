import { MentionTextarea } from '@/features/comments/MentionTextarea'
import { FeedbackDrawer } from '@/features/feedback/FeedbackDrawer'
import i18n from '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mockCreateFeedback = vi.fn()
const mockListMyFeedback = vi.fn()
const mockGetMyFeedback = vi.fn()
const mockAddMyFeedbackReply = vi.fn()

vi.mock('@/lib/api/feedback', () => ({
  createFeedback: (...args: unknown[]) => mockCreateFeedback(...args),
  listMyFeedback: (...args: unknown[]) => mockListMyFeedback(...args),
  getMyFeedback: (...args: unknown[]) => mockGetMyFeedback(...args),
  addMyFeedbackReply: (...args: unknown[]) => mockAddMyFeedbackReply(...args),
  createMyFeedbackAttachmentPreviewSession: vi.fn(),
  createMyFeedbackAttachmentDownloadSession: vi.fn(),
}))

describe('FeedbackDrawer & MentionTextarea IME guard', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en')
    mockCreateFeedback.mockReset()
    mockListMyFeedback.mockReset()
    mockGetMyFeedback.mockReset()
    mockAddMyFeedbackReply.mockReset()

    const prev = useSiteConfigStore.getState().config
    useSiteConfigStore.setState({
      config: {
        ...prev,
        feedback: {
          enabled: true,
          allowAttachments: true,
          maxAttachmentsPerSubmission: 5,
          maxAttachmentsPerReply: 3,
          maxAttachmentSizeMb: 10,
          allowedAttachmentMimeTypes: ['image/png', 'image/jpeg'],
          maxTitleLength: 200,
          maxDescriptionLength: 8000,
          allowUserReplies: true,
          allowContextCapture: true,
          categories: ['bug', 'feature', 'other'],
        },
        features: { ...prev.features, feedbackEnabled: true },
      },
    })
  })

  it('submits user feedback with anonymized context and supports two-way reply conversation', async () => {
    const item = {
      feedbackId: 'fb_001',
      ticketCode: 'FB-0001',
      reporterAccountId: 'acc_user',
      category: 'bug',
      priority: 'medium',
      status: 'open',
      title: 'Paste screenshot fails in Safari',
      description: 'Repro steps here',
      attachments: [],
      tags: [],
      replyCount: 0,
      createdAt: '2026-12-15T10:00:00Z',
      updatedAt: '2026-12-15T10:00:00Z',
    }
    mockCreateFeedback.mockResolvedValue(item)
    mockListMyFeedback.mockResolvedValue({ items: [item], total: 1 })
    mockGetMyFeedback.mockResolvedValue({ item, replies: [] })
    mockAddMyFeedbackReply.mockResolvedValue({
      replyId: 'fbr_001',
      feedbackId: 'fb_001',
      authorAccountId: 'acc_user',
      authorRole: 'user',
      isInternal: false,
      body: 'Adding console log details',
      attachments: [],
      createdAt: '2026-12-15T10:05:00Z',
    })

    render(
      <MemoryRouter initialEntries={['/s/sp_demo/node/n_doc?token=secret']}>
        <FeedbackDrawer open onClose={vi.fn()} />
      </MemoryRouter>,
    )

    fireEvent.change(screen.getByTestId('feedback-title-input'), {
      target: { value: 'Paste screenshot fails in Safari' },
    })
    fireEvent.change(screen.getByTestId('feedback-desc-input'), {
      target: { value: 'Repro steps here' },
    })
    fireEvent.click(screen.getByTestId('feedback-submit-btn'))

    await waitFor(() => expect(mockCreateFeedback).toHaveBeenCalledTimes(1))
    expect(mockCreateFeedback).toHaveBeenCalledWith(
      expect.objectContaining({
        category: 'bug',
        title: 'Paste screenshot fails in Safari',
        description: 'Repro steps here',
        clientContext: expect.objectContaining({
          app: 'web',
          pageUrl: '/s/sp_demo/node/n_doc',
          spaceId: 'sp_demo',
          nodeId: 'n_doc',
        }),
      }),
    )

    await waitFor(() => expect(screen.getByTestId('feedback-reply-input')).toBeInTheDocument())
    fireEvent.change(screen.getByTestId('feedback-reply-input'), {
      target: { value: 'Adding console log details' },
    })
    fireEvent.click(screen.getByTestId('feedback-reply-submit'))

    await waitFor(() => expect(mockAddMyFeedbackReply).toHaveBeenCalledTimes(1))
    expect(await screen.findByTestId('feedback-reply-fbr_001')).toHaveTextContent(
      'Adding console log details',
    )
  })

  it('guards MentionTextarea against IME composition Enter and forwards pasted files', () => {
    const onSubmitShortcut = vi.fn()
    const onPasteFiles = vi.fn()
    render(
      <MentionTextarea
        value="你好"
        onChange={vi.fn()}
        onSubmitShortcut={onSubmitShortcut}
        onPasteFiles={onPasteFiles}
        data-testid="ime-mention-input"
      />,
    )
    const input = screen.getByTestId('ime-mention-input')
    fireEvent.keyDown(input, {
      key: 'Enter',
      ctrlKey: true,
      isComposing: true,
      keyCode: 229,
    })
    expect(onSubmitShortcut).not.toHaveBeenCalled()

    const shot = new File(['png'], 'image.png', { type: 'image/png' })
    fireEvent.paste(input, {
      clipboardData: {
        items: [{ kind: 'file', getAsFile: () => shot }],
        files: [],
      },
    })
    expect(onPasteFiles).toHaveBeenCalledTimes(1)
    expect(onPasteFiles.mock.calls[0]![0][0].name).toMatch(/^screenshot-\d{8}-\d{6}\.png$/)
  })
})
