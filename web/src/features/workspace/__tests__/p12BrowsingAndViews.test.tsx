import { TooltipProvider } from '@kanri/design-system/office'
import { TreePanel } from '@/features/sidebar/TreePanel'
import { FolderView } from '@/features/workspace/FolderView'
import { MySharesView } from '@/features/workspace/MySharesView'
import { RecentFilesView } from '@/features/workspace/RecentFilesView'
import { TagsSummaryView } from '@/features/workspace/TagsSummaryView'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import * as nodesAPI from '@/lib/api/nodes'
import * as recentAPI from '@/lib/api/recent'
import * as retentionAPI from '@/lib/api/retention'
import * as sharesAPI from '@/lib/api/shares'
import type { Space, SpaceNode } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { useSpacesStore } from '@/stores/spaces'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserSettingsStore } from '@/stores/userSettings'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    listTree: vi.fn(),
    updateNode: vi.fn(),
    getSpacePropertySchema: vi.fn().mockResolvedValue({ spaceId: 'sp1', fields: [] }),
  }
})

vi.mock('@/lib/api/retention', () => ({
  getSpaceRetentionStatus: vi.fn().mockResolvedValue({
    spaceId: 'sp1',
    hasLegalHold: false,
    hasWorm: false,
    holds: [],
    wormPolicies: [],
  }),
}))

vi.mock('@/lib/api/recent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/recent')>()
  return {
    ...actual,
    getMyRecent: vi.fn(),
    recordMyRecent: vi.fn().mockResolvedValue(undefined),
    listTags: vi.fn(),
    listMyShares: vi.fn(),
    listSharedWithMe: vi.fn(),
  }
})

vi.mock('@/lib/api/bookmarks', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/bookmarks')>()
  return {
    ...actual,
    searchLibraryNodes: vi.fn(),
  }
})

vi.mock('@/lib/api/shares', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/shares')>()
  return {
    ...actual,
    revokeShareLink: vi.fn(),
  }
})

const testSpace: Space = {
  spaceId: 'sp1',
  slug: 'eng',
  name: 'Engineering',
  headRevision: 1,
  ownerAccountId: 'acc-1',
  watermarkEnabled: false,
  trashRetentionDays: 30,
  quotaBytes: 0,
  logicalUsedBytes: 0,
  aclEpoch: 1,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: [
    'browse',
    'preview',
    'download',
    'create',
    'edit',
    'rename_move',
    'delete',
    'manage_acl',
  ],
}

const folderAlpha: SpaceNode = {
  nodeId: 'fld-alpha',
  spaceId: 'sp1',
  ancestorIds: [],
  name: 'Alpha Docs',
  kind: 'folder',
  tags: ['team'],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-02T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'create', 'edit', 'rename_move'],
}

const fileSmall: SpaceNode = {
  nodeId: 'nd-small',
  spaceId: 'sp1',
  ancestorIds: [],
  name: 'zeta.png',
  kind: 'file',
  mimeType: 'image/png',
  sizeBytes: 100,
  currentVersionNo: 1,
  tags: ['design', 'release'],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-03T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'rename_move'],
}

const fileLarge: SpaceNode = {
  nodeId: 'nd-large',
  spaceId: 'sp1',
  ancestorIds: [],
  name: 'beta.pdf',
  kind: 'file',
  mimeType: 'application/pdf',
  sizeBytes: 9000,
  currentVersionNo: 5,
  tags: ['spec'],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-10T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'rename_move'],
}

function makeQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
}

describe('P1-2 FolderView sort/filter/DnD/thumbnails, TreePanel pagination, and Summary views', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    })
    useSpacesStore.setState({
      spaces: [testSpace],
      activeSpaceId: 'sp1',
      loading: false,
      error: null,
    })
    useUserSettingsStore.setState({ defaultViewMode: 'list' })
    useTreeStore.setState({
      spaceId: 'sp1',
      nodesById: {
        [folderAlpha.nodeId]: folderAlpha,
        [fileSmall.nodeId]: fileSmall,
        [fileLarge.nodeId]: fileLarge,
      },
      childrenByParent: {
        [ROOT_KEY]: [folderAlpha, fileSmall, fileLarge],
      },
      loadingParents: {},
      hasMoreByParent: {},
      pageByParent: {},
      expandedIds: [],
    })
  })

  it('sorts columns keeping folders first, filters inline, renders grid thumbnails with fallback, and navigates on #tag click', async () => {
    vi.mocked(nodesAPI.listTree).mockResolvedValue({
      items: [folderAlpha, fileSmall, fileLarge],
      page: { page: 1, pageSize: 100, total: 3, hasMore: false },
    })

    const qc = makeQueryClient()
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp1']}>
            <Routes>
              <Route
                path="/s/:spaceId"
                element={<FolderView space={testSpace} folder={null} breadcrumbs={[]} />}
              />
              <Route path="/tags" element={<div data-testid="tags-route-hit">Tags Route</div>} />
            </Routes>
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    // Default sort: name asc -> folder first, then beta.pdf, then zeta.png
    const getRowOrder = () =>
      screen
        .getAllByRole('row')
        .slice(1)
        .map((r) => r.textContent || '')

    await waitFor(() => expect(getRowOrder()).toHaveLength(3))
    expect(getRowOrder()[0]).toContain('Alpha Docs')
    expect(getRowOrder()[1]).toContain('beta.pdf')
    expect(getRowOrder()[2]).toContain('zeta.png')

    // Sort by Size (first click defaults to desc -> largest first, folders always first)
    fireEvent.click(screen.getByTestId('folder-sort-size'))
    expect(getRowOrder()[0]).toContain('Alpha Docs')
    expect(getRowOrder()[1]).toContain('beta.pdf')
    expect(getRowOrder()[2]).toContain('zeta.png')

    // Click Size again -> asc -> smallest first, folders still first
    fireEvent.click(screen.getByTestId('folder-sort-size'))
    expect(getRowOrder()[0]).toContain('Alpha Docs')
    expect(getRowOrder()[1]).toContain('zeta.png')
    expect(getRowOrder()[2]).toContain('beta.pdf')

    // Inline quick-filter by #tag
    const filterInput = screen.getByTestId('folder-quick-filter')
    fireEvent.change(filterInput, { target: { value: 'design' } })
    expect(getRowOrder()).toHaveLength(1)
    expect(getRowOrder()[0]).toContain('zeta.png')

    // Filter with no matches shows empty banner
    fireEvent.change(filterInput, { target: { value: 'nonexistent-xyz' } })
    expect(screen.getByTestId('folder-filter-empty')).toBeVisible()
    fireEvent.change(filterInput, { target: { value: '' } })

    // Switch to Grid view and verify sort selector + lazy thumbnails + error fallback
    const viewButtons = screen.getAllByRole('button')
    const gridBtn = viewButtons.find((b) =>
      /grid|网格|網格|グリッド|그리드/i.test(b.getAttribute('aria-label') || b.getAttribute('title') || ''),
    )
    expect(gridBtn).toBeDefined()
    fireEvent.click(gridBtn!)

    expect(screen.getByTestId('folder-grid-sort-select')).toBeVisible()
    const thumbImg = await screen.findByTestId('folder-thumb-nd-small')
    expect(thumbImg).toHaveAttribute('loading', 'lazy')
    expect(thumbImg).toHaveAttribute('crossorigin', 'use-credentials')
    expect(thumbImg.getAttribute('src')).toContain('/api/v1/spaces/sp1/nodes/nd-small/thumbnail')

    // Trigger image error -> falls back cleanly (img unmounted)
    fireEvent.error(thumbImg)
    expect(screen.queryByTestId('folder-thumb-nd-small')).toBeNull()

    // Click #tag chip navigates to /tags?tag=design
    fireEvent.click(screen.getByRole('button', { name: '#design' }))
    expect(await screen.findByTestId('tags-route-hit')).toBeVisible()
  })

  it('supports internal drag-and-drop move onto folder rows and BreadcrumbsBar with anti-cycle protection', async () => {
    const nestedFile: SpaceNode = {
      ...fileSmall,
      nodeId: 'nd-nested',
      parentId: folderAlpha.nodeId,
      ancestorIds: [folderAlpha.nodeId],
      name: 'nested.md',
    }
    const subFolder: SpaceNode = {
      ...folderAlpha,
      nodeId: 'fld-sub',
      parentId: folderAlpha.nodeId,
      ancestorIds: [folderAlpha.nodeId],
      name: 'Sub Folder',
    }
    useTreeStore.setState({
      spaceId: 'sp1',
      nodesById: {
        [folderAlpha.nodeId]: folderAlpha,
        [subFolder.nodeId]: subFolder,
        [nestedFile.nodeId]: nestedFile,
      },
      childrenByParent: {
        [ROOT_KEY]: [folderAlpha],
        [folderAlpha.nodeId]: [subFolder, nestedFile],
      },
      loadingParents: {},
      hasMoreByParent: {},
      pageByParent: {},
      expandedIds: [],
    })
    vi.mocked(nodesAPI.listTree).mockResolvedValue({
      items: [subFolder, nestedFile],
      page: { page: 1, pageSize: 100, total: 2, hasMore: false },
    })
    vi.mocked(nodesAPI.updateNode).mockResolvedValue({ ...nestedFile, parentId: subFolder.nodeId })

    const qc = makeQueryClient()
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp1/node/fld-alpha']}>
            <FolderView space={testSpace} folder={folderAlpha} breadcrumbs={[folderAlpha]} />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    const fileRow = await screen.findByTestId('folder-row-nested.md')
    const subFolderRow = screen.getByTestId('folder-row-Sub Folder')

    const makeDT = (id: string) => ({
      types: ['text/plain'],
      effectAllowed: 'move',
      dropEffect: 'move',
      setData: vi.fn(),
      getData: vi.fn(() => id),
    })

    // 1. Self-drop on subFolder is blocked (anti-cycle)
    fireEvent.dragStart(subFolderRow, { dataTransfer: makeDT('fld-sub') })
    fireEvent.drop(subFolderRow, { dataTransfer: makeDT('fld-sub') })
    expect(nodesAPI.updateNode).not.toHaveBeenCalled()

    // 2. Drop nested file onto subFolder calls updateNode(parentId: 'fld-sub')
    fireEvent.dragStart(fileRow, { dataTransfer: makeDT('nd-nested') })
    fireEvent.dragOver(subFolderRow, { dataTransfer: makeDT('nd-nested') })
    fireEvent.drop(subFolderRow, { dataTransfer: makeDT('nd-nested') })

    await waitFor(() =>
      expect(nodesAPI.updateNode).toHaveBeenCalledWith('sp1', 'nd-nested', {
        parentId: 'fld-sub',
      }),
    )

    // 3. Drop nested file onto BreadcrumbsBar space root moves to root (parentId: '')
    vi.mocked(nodesAPI.updateNode).mockClear()
    const rootCrumb = screen.getByTestId('breadcrumb-root')
    fireEvent.dragStart(fileRow, { dataTransfer: makeDT('nd-nested') })
    fireEvent.dragOver(rootCrumb, { dataTransfer: makeDT('nd-nested') })
    fireEvent.drop(rootCrumb, { dataTransfer: makeDT('nd-nested') })

    await waitFor(() =>
      expect(nodesAPI.updateNode).toHaveBeenCalledWith('sp1', 'nd-nested', {
        parentId: '',
      }),
    )
  })

  it('renders TreePanel Load More controls at root and inside expanded folders', async () => {
    const loadMoreSpy = vi.fn().mockResolvedValue(undefined)
    const childFile = { ...fileSmall, parentId: folderAlpha.nodeId }
    useTreeStore.setState({
      spaceId: 'sp1',
      nodesById: {
        [folderAlpha.nodeId]: folderAlpha,
        [fileSmall.nodeId]: childFile,
      },
      childrenByParent: {
        [ROOT_KEY]: [folderAlpha],
        [folderAlpha.nodeId]: [childFile],
      },
      hasMoreByParent: {
        [ROOT_KEY]: true,
        [folderAlpha.nodeId]: true,
      },
      expandedIds: [folderAlpha.nodeId],
      loadingParents: {},
      pageByParent: {
        [ROOT_KEY]: 1,
        [folderAlpha.nodeId]: 1,
      },
      loadMoreChildren: loadMoreSpy,
      loadChildren: vi.fn().mockResolvedValue(undefined),
    })

    render(
      <MemoryRouter initialEntries={['/s/sp1']}>
        <TreePanel />
      </MemoryRouter>,
    )

    const folderLoadMore = await screen.findByTestId(`tree-load-more-${folderAlpha.nodeId}`)
    const rootLoadMore = screen.getByTestId('tree-load-more-root')

    fireEvent.click(folderLoadMore)
    expect(loadMoreSpy).toHaveBeenCalledWith('sp1', folderAlpha.nodeId)

    fireEvent.click(rootLoadMore)
    expect(loadMoreSpy).toHaveBeenCalledWith('sp1')
  })

  it('renders TagsSummaryView, RecentFilesView, and MySharesView (QR + Radix AlertDialog revoke)', async () => {
    // 1. TagsSummaryView
    vi.mocked(recentAPI.listTags).mockResolvedValue([
      { tag: 'architecture', count: 4 },
      { tag: 'security', count: 2 },
    ])
    vi.mocked(bookmarksAPI.searchLibraryNodes)
      .mockResolvedValueOnce({
        items: [
          {
            spaceId: 'sp1',
            nodeId: 'nd-1',
            ancestorIds: [],
            name: 'RFC-001.md',
            kind: 'file',
            tags: ['architecture'],
            snippet: 'Microkernel RFC',
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
            traverseOnly: false,
            effectiveCapabilities: ['browse', 'preview'],
          },
        ],
        page: { page: 1, pageSize: 20, hasMore: true, total: 2 },
      })
      .mockResolvedValueOnce({
        items: [
          {
            spaceId: 'sp1',
            nodeId: 'nd-2',
            ancestorIds: [],
            name: 'RFC-002.md',
            kind: 'file',
            tags: ['architecture'],
            createdAt: '2026-12-02T00:00:00Z',
            updatedAt: '2026-12-02T00:00:00Z',
            traverseOnly: false,
            effectiveCapabilities: ['browse', 'preview'],
          },
        ],
        page: { page: 2, pageSize: 20, hasMore: false, total: 2 },
      })

    const qc1 = makeQueryClient()
    const { unmount: unmountTags } = render(
      <QueryClientProvider client={qc1}>
        <MemoryRouter initialEntries={['/tags']}>
          <TagsSummaryView />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const tagBtn = await screen.findByTestId('tag-cloud-chip-architecture')
    fireEvent.click(tagBtn)
    expect(await screen.findByText('RFC-001.md')).toBeVisible()
    fireEvent.click(screen.getByTestId('tags-next-page'))
    expect(await screen.findByText('RFC-002.md')).toBeVisible()
    unmountTags()

    // 2. RecentFilesView
    vi.mocked(recentAPI.getMyRecent).mockImplementation(async (params) => {
      const all = [
        {
          spaceId: 'sp1',
          spaceName: 'Engineering',
          nodeId: 'nd-a',
          nodeName: 'Design.md',
          nodeKind: 'file' as const,
          action: 'edit' as const,
          accessedAt: '2026-12-10T10:00:00Z',
          updatedAt: '2026-12-10T10:00:00Z',
        },
        {
          spaceId: 'sp1',
          spaceName: 'Engineering',
          nodeId: 'nd-b',
          nodeName: 'ReadOnly.pdf',
          nodeKind: 'file' as const,
          action: 'view' as const,
          accessedAt: '2026-12-09T10:00:00Z',
          updatedAt: '2026-12-09T10:00:00Z',
        },
      ]
      return params?.action ? all.filter((i) => i.action === params.action) : all
    })

    const qc2 = makeQueryClient()
    const { unmount: unmountRecent } = render(
      <QueryClientProvider client={qc2}>
        <MemoryRouter initialEntries={['/recent']}>
          <RecentFilesView />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    expect(await screen.findByText('Design.md')).toBeVisible()
    expect(screen.getByText('ReadOnly.pdf')).toBeVisible()
    fireEvent.click(screen.getByTestId('recent-filter-edit'))
    expect(await screen.findByText('Design.md')).toBeVisible()
    await waitFor(() => expect(screen.queryByText('ReadOnly.pdf')).toBeNull())
    unmountRecent()

    // 3. MySharesView (My Shares tab + QR preview + Radix AlertDialog revoke + Shared With Me tab)
    vi.mocked(recentAPI.listMyShares).mockResolvedValue({
      items: [
        {
          shareId: 'shr-1',
          spaceId: 'sp1',
          nodeId: 'nd-1',
          nodeName: 'Proposal.pdf',
          nodeKind: 'file',
          token: 'tok-abc',
          mode: 'preview_only',
          accessScope: 'public',
          hasPassword: false,
          viewCount: 3,
          createdAt: '2026-12-01T00:00:00Z',
          active: true,
        },
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    vi.mocked(recentAPI.listSharedWithMe).mockResolvedValue({
      items: [
        {
          shareId: 'shr-9',
          spaceId: 'sp2',
          nodeId: 'nd-9',
          nodeName: 'Roadmap.md',
          nodeKind: 'file',
          mode: 'preview_and_download',
          accessScope: 'internal',
          lastAccessedAt: '2026-12-10T00:00:00Z',
        },
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    vi.mocked(sharesAPI.revokeShareLink).mockResolvedValue(undefined)

    const qc3 = makeQueryClient()
    render(
      <QueryClientProvider client={qc3}>
        <MemoryRouter initialEntries={['/shares']}>
          <MySharesView />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    expect(await screen.findByText('Proposal.pdf')).toBeVisible()
    // Open QR dialog
    fireEvent.click(screen.getByTestId('my-share-qr-shr-1'))
    const dialog = await screen.findByTestId('my-shares-qr-dialog')
    expect(dialog.querySelector('svg')).not.toBeNull()
    // Close QR dialog via close button and click Revoke -> Radix AlertDialog
    fireEvent.click(within(dialog).getByRole('button', { name: /Close|关闭/i }))
    await waitFor(() => expect(screen.queryByTestId('my-shares-qr-dialog')).toBeNull())
    fireEvent.click(screen.getByTestId('my-share-revoke-shr-1'))
    const alertDialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(alertDialog).getByTestId('my-shares-revoke-confirm'))
    await waitFor(() => expect(sharesAPI.revokeShareLink).toHaveBeenCalledWith('sp1', 'shr-1'))

    // Switch to Shared With Me tab
    const sharedTab = screen.getByTestId('my-shares-tab-shared')
    fireEvent.mouseDown(sharedTab)
    fireEvent.click(sharedTab)
    expect(await screen.findByText('Roadmap.md')).toBeVisible()
  })
})
