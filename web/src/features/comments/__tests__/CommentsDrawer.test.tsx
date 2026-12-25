import { CommentsDrawer } from '@/features/comments/CommentsDrawer'
import {
  assembleCommentThreads,
  detectActiveMention,
} from '@/features/comments/commentUtils'
import * as commentsAPI from '@/lib/api/comments'
import * as directoryAPI from '@/lib/api/directory'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { NodeComment, SpaceNode } from '@kanri/contracts-sdk'
import * as versionsAPI from '@/lib/api/versions'
import i18n from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/comments', () => ({
  listNodeComments: vi.fn(),
  createNodeComment: vi.fn(),
  updateNodeComment: vi.fn(),
  deleteNodeComment: vi.fn(),
  resolveNodeComment: vi.fn(),
  reopenNodeComment: vi.fn(),
}))

vi.mock('@/lib/api/directory', () => ({
  searchUserDirectory: vi.fn(),
  resolveUsers: vi.fn().mockResolvedValue({}),
}))

vi.mock('@/lib/api/versions', () => ({
  listNodeVersions: vi.fn().mockResolvedValue({ items: [] }),
}))

const sampleNode: SpaceNode = {
  nodeId: 'node-1',
  spaceId: 'space-1',
  ancestorIds: [],
  name: 'Architecture.md',
  kind: 'file',
  currentVersionNo: 3,
  tags: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-02T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'edit', 'history_view', 'manage_acl'],
}

function makeComment(overrides: Partial<NodeComment>): NodeComment {
  return {
    commentId: 'c-1',
    spaceId: 'space-1',
    nodeId: 'node-1',
    versionNo: 3,
    body: 'Looks good overall.',
    mentions: [],
    status: 'open',
    authorAccountId: 'acc-me',
    createdAt: '2026-01-02T10:00:00Z',
    updatedAt: '2026-01-02T10:00:00Z',
    ...overrides,
  }
}

function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

describe('CommentsDrawer & MentionTextarea', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.commentsEnabled = true
    cfg.portal.directorySearchEnabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true })
    useSessionStore.setState({
      profile: { accountId: 'acc-me', uid: 1, username: 'me', nickname: 'Me' },
    })
    useUserDirectoryStore.setState({
      usersById: {
        'acc-me': { accountId: 'acc-me', uid: 1, username: 'me', nickname: 'Me' },
        'acc-alice': { accountId: 'acc-alice', uid: 2, username: 'alice', nickname: 'Alice Chen' },
      },
      pendingIds: {},
    })
    vi.mocked(versionsAPI.listNodeVersions).mockResolvedValue({
      items: [
        {
          versionId: 'v3',
          versionNo: 3,
          revisionNo: 10,
          blobHash: 'abc',
          sizeBytes: 120,
          mimeType: 'text/markdown',
          source: 'web',
          createdAt: '2026-01-02T00:00:00Z',
        },
        {
          versionId: 'v2',
          versionNo: 2,
          revisionNo: 8,
          blobHash: 'def',
          sizeBytes: 100,
          mimeType: 'text/markdown',
          source: 'web',
          createdAt: '2026-01-01T00:00:00Z',
        },
      ],
    })
  })

  it('assembles nested reply threads cleanly from flat parentCommentId list', () => {
    const root = makeComment({ commentId: 'root-1' })
    const reply1 = makeComment({ commentId: 'reply-1', parentCommentId: 'root-1' })
    const nested = makeComment({ commentId: 'reply-2', parentCommentId: 'reply-1' })
    const orphan = makeComment({ commentId: 'orphan-1', parentCommentId: 'missing-root' })

    const threads = assembleCommentThreads([root, reply1, nested, orphan])
    expect(threads).toHaveLength(2)
    expect(threads[0]!.root.commentId).toBe('root-1')
    expect(threads[0]!.replies.map((r) => r.commentId)).toEqual(['reply-1', 'reply-2'])
    expect(threads[1]!.root.commentId).toBe('orphan-1')
  })

  it('detects @mentions accurately at caret boundaries', () => {
    expect(detectActiveMention('@ali', 4)).toEqual({ query: 'ali', start: 0, end: 4 })
    expect(detectActiveMention('Hello @bob_1', 12)).toEqual({ query: 'bob_1', start: 6, end: 12 })
    expect(detectActiveMention('email@example.com', 17)).toBeNull()
  })

  it('supports @mention autocomplete, posting quoted annotations, resolving, and AlertDialog deletion', async () => {
    const user = userEvent.setup()
    const existing = makeComment({
      commentId: 'c-1',
      body: 'Please verify section 2',
      anchorType: 'quote',
      anchorRef: 'Section 2 architecture summary',
    })
    vi.mocked(commentsAPI.listNodeComments).mockResolvedValue({
      items: [existing],
      total: 1,
    })
    vi.mocked(directoryAPI.searchUserDirectory).mockResolvedValue({
      items: [
        {
          accountId: 'acc-alice',
          uid: 2,
          username: 'alice',
          nickname: 'Alice Chen',
          department: 'Platform',
        },
      ],
    })
    vi.mocked(commentsAPI.createNodeComment).mockResolvedValue(
      makeComment({
        commentId: 'c-2',
        body: 'Hi @alice please review',
        mentions: ['acc-alice'],
        anchorType: 'quote',
        anchorRef: 'Selected text',
      }),
    )
    vi.mocked(commentsAPI.resolveNodeComment).mockResolvedValue({
      ...existing,
      status: 'resolved',
    })
    vi.mocked(commentsAPI.deleteNodeComment).mockResolvedValue()

    renderWithQuery(
      <CommentsDrawer
        open
        spaceId="space-1"
        node={sampleNode}
        initialQuote="Selected text"
        initialVersionNo={3}
        highlightCommentId="c-1"
        onClose={() => {}}
      />,
    )

    expect(await screen.findByTestId('comment-item-c-1')).toBeVisible()
    expect(screen.getByTestId('comment-quote-preview')).toHaveTextContent('Selected text')

    // Type @ali into MentionTextarea and pick Alice with Enter
    const composer = screen.getByTestId('comment-composer-input')
    await user.type(composer, 'Hi @ali')
    expect(await screen.findByTestId('mention-option-alice')).toBeVisible()
    await user.keyboard('{Enter}')
    await user.type(composer, 'please review')

    await user.click(screen.getByTestId('comment-composer-submit'))
    await waitFor(() => {
      expect(commentsAPI.createNodeComment).toHaveBeenCalledWith(
        'space-1',
        'node-1',
        expect.objectContaining({
          body: 'Hi @alice please review',
          versionNo: 3,
          anchorType: 'quote',
          anchorRef: 'Selected text',
        }),
      )
    })

    // Resolve thread
    await user.click(screen.getByTestId('comment-resolve-toggle-c-1'))
    await waitFor(() => {
      expect(commentsAPI.resolveNodeComment).toHaveBeenCalledWith('space-1', 'node-1', 'c-1')
    })

    // Delete via Radix AlertDialog confirmation
    await user.click(screen.getByTestId('comment-delete-btn-c-1'))
    const confirmBtn = await screen.findByTestId('comment-delete-confirm-btn')
    await user.click(confirmBtn)
    await waitFor(() => {
      expect(commentsAPI.deleteNodeComment).toHaveBeenCalledWith('space-1', 'node-1', 'c-1')
    })
  })
})
