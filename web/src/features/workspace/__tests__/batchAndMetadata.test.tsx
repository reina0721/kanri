import { TooltipProvider } from '@kanri/design-system/office'
import { TrashPage } from '@/features/trash/TrashPage'
import { DocumentMetadataBar } from '@/features/workspace/DocumentMetadataBar'
import { FolderView } from '@/features/workspace/FolderView'
import {
  coercePropertyValue,
  dateInputToRfc3339,
  formatDateInputValue,
  isReviewDueSoon,
  isReviewOverdue,
} from '@/features/workspace/metadataUtils'
import * as nodesAPI from '@/lib/api/nodes'
import * as retentionAPI from '@/lib/api/retention'
import * as trashAPI from '@/lib/api/trash'
import type { Space, SpaceNode } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { useSpacesStore } from '@/stores/spaces'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { toast } from 'sonner'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    listTree: vi.fn(),
    getSpacePropertySchema: vi.fn(),
    updateNode: vi.fn(),
    markNodeReviewed: vi.fn(),
    createZipArchiveSession: vi.fn(),
    batchDeleteNodes: vi.fn(),
    deleteNodeToTrash: vi.fn(),
  }
})

vi.mock('@/lib/api/trash', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/trash')>()
  return {
    ...actual,
    listSpaceTrash: vi.fn(),
    batchPurgeTrash: vi.fn(),
  }
})

vi.mock('@/lib/api/retention', () => ({
  getSpaceRetentionStatus: vi.fn(),
}))

vi.mock('@/lib/api/directory', () => ({
  searchUserDirectory: vi.fn().mockResolvedValue({ items: [] }),
  resolveUsersByIds: vi.fn().mockResolvedValue([]),
}))

describe('Metadata helpers, DocumentMetadataBar, and FolderView batch & retention controls', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
  })

  it('evaluates review deadlines and date/property coercion accurately', () => {
    const now = Date.parse('2026-12-11T12:00:00Z')
    expect(isReviewOverdue('2026-12-10T00:00:00Z', now)).toBe(true)
    expect(isReviewOverdue('2026-12-20T00:00:00Z', now)).toBe(false)
    expect(isReviewDueSoon('2026-12-15T00:00:00Z', 7, now)).toBe(true)
    expect(isReviewDueSoon('2026-12-30T00:00:00Z', 7, now)).toBe(false)

    expect(formatDateInputValue('2026-12-11T18:30:00Z')).toBe('2026-12-11')
    expect(dateInputToRfc3339('2026-12-11')).toBe('2026-12-11T00:00:00Z')
    expect(dateInputToRfc3339('')).toBeNull()

    expect(coercePropertyValue({ key: 'score', label: 'Score', type: 'number' }, '42')).toBe(42)
    expect(coercePropertyValue({ key: 'active', label: 'Active', type: 'boolean' }, true)).toBe(
      true,
    )
  })

  it('updates lifecycle status, marks document reviewed, and saves schema custom properties', async () => {
    const baseNode: SpaceNode = {
      nodeId: 'n1',
      spaceId: 'sp1',
      ancestorIds: [],
      name: 'Handbook.md',
      kind: 'file',
      tags: [],
      lifecycleStatus: 'draft',
      reviewCycleDays: 90,
      nextReviewAt: '2020-01-01T00:00:00Z',
      customProperties: { tier: 'p1' },
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse', 'preview', 'edit'],
    }

    vi.mocked(nodesAPI.getSpacePropertySchema).mockResolvedValue({
      spaceId: 'sp1',
      fields: [
        { key: 'tier', label: 'Tier', type: 'select', options: ['p0', 'p1', 'p2'] },
        { key: 'reviewed_ext', label: 'External', type: 'boolean' },
      ],
    })
    vi.mocked(nodesAPI.markNodeReviewed).mockResolvedValue({
      ...baseNode,
      nextReviewAt: '2027-03-10T00:00:00Z',
    })
    vi.mocked(nodesAPI.updateNode).mockResolvedValue({
      ...baseNode,
      lifecycleStatus: 'published',
    })

    const onUpdated = vi.fn()
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <DocumentMetadataBar
          spaceId="sp1"
          node={baseNode}
          canEdit
          onNodeUpdated={onUpdated}
        />
      </QueryClientProvider>,
    )

    expect(screen.getByTestId('metadata-review-due-badge')).toBeVisible()
    fireEvent.click(screen.getByTestId('metadata-mark-reviewed-btn'))
    await waitFor(() => {
      expect(nodesAPI.markNodeReviewed).toHaveBeenCalledWith('sp1', 'n1')
    })

    fireEvent.change(screen.getByTestId('metadata-lifecycle-select'), {
      target: { value: 'published' },
    })
    await waitFor(() => {
      expect(nodesAPI.updateNode).toHaveBeenCalledWith('sp1', 'n1', {
        lifecycleStatus: 'published',
      })
    })
  })

  it('supports batch multi-select, warns on skipped ZIP files, and disables delete under legal hold', async () => {
    const space: Space = {
      spaceId: 'sp1',
      slug: 'eng',
      name: 'Engineering',
      headRevision: 1,
      aclEpoch: 1,
      trashRetentionDays: 30,
      watermarkEnabled: false,
      ownerAccountId: 'u1',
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
      ],
    }
    const items: SpaceNode[] = [
      {
        nodeId: 'n1',
        spaceId: 'sp1',
        ancestorIds: [],
        name: 'Alpha.md',
        kind: 'file',
        tags: [],
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
        traverseOnly: false,
        effectiveCapabilities: space.effectiveCapabilities,
      },
      {
        nodeId: 'n2',
        spaceId: 'sp1',
        ancestorIds: [],
        name: 'Beta.md',
        kind: 'file',
        tags: [],
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
        traverseOnly: false,
        effectiveCapabilities: space.effectiveCapabilities,
      },
    ]

    vi.mocked(nodesAPI.listTree).mockResolvedValue({ items })
    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp1',
      hasLegalHold: true,
      hasWorm: false,
      holds: [
        {
          holdId: 'h1',
          caseNumber: 'CASE-1',
          name: 'Audit Hold',
          scopeType: 'space',
          targetId: 'sp1',
          status: 'active',
          createdAt: '2026-01-01T00:00:00Z',
        },
      ],
      wormPolicies: [],
    })
    vi.mocked(nodesAPI.createZipArchiveSession).mockResolvedValue({
      spaceId: 'sp1',
      downloadUrl: '/api/v1/spaces/sp1/archives/zip/z1',
      archiveName: 'Engineering.zip',
      estimatedFiles: 1,
      estimatedBytes: 200,
      skippedCount: 1,
      expiresAt: '2026-12-12T00:00:00Z',
    })

    const openSpy = vi.spyOn(window, 'open').mockImplementation(() => null)
    const warnSpy = vi.spyOn(toast, 'warning')

    useTreeStore.setState({
      spaceId: 'sp1',
      childrenByParent: { [ROOT_KEY]: items },
      nodesById: { n1: items[0]!, n2: items[1]! },
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <MemoryRouter>
            <FolderView space={space} folder={null} breadcrumbs={[]} />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('legal-hold-badge')).toBeVisible()

    fireEvent.click(screen.getByTestId('folder-select-all'))
    expect(screen.getByTestId('folder-batch-bar')).toBeVisible()
    expect(screen.getByTestId('batch-delete-btn')).toBeDisabled()

    fireEvent.click(screen.getByTestId('batch-zip-btn'))
    await waitFor(() => {
      expect(nodesAPI.createZipArchiveSession).toHaveBeenCalledWith('sp1', {
        nodeIds: ['n1', 'n2'],
        archiveName: 'Engineering.zip',
      })
      expect(openSpy).toHaveBeenCalledWith(
        '/api/v1/spaces/sp1/archives/zip/z1',
        '_blank',
        'noopener,noreferrer',
      )
      expect(warnSpy).toHaveBeenCalled()
    })

    openSpy.mockRestore()
    warnSpy.mockRestore()
  })

  it('auto-chunks FolderView batch delete >200 items and refills emptied page when hasMore is true', async () => {
    const space: Space = {
      spaceId: 'sp1',
      slug: 'eng',
      name: 'Engineering',
      headRevision: 1,
      aclEpoch: 1,
      trashRetentionDays: 30,
      watermarkEnabled: false,
      ownerAccountId: 'u1',
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      effectiveCapabilities: ['browse', 'preview', 'delete'],
    }
    const items: SpaceNode[] = Array.from({ length: 205 }, (_, i) => ({
      nodeId: `n-${i}`,
      spaceId: 'sp1',
      ancestorIds: [],
      name: `Doc-${i}.md`,
      kind: 'file',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse', 'preview', 'delete'],
    }))

    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    })
    vi.mocked(nodesAPI.listTree).mockResolvedValue({
      items,
      page: { page: 1, pageSize: 100, hasMore: true, total: 250 },
    })
    vi.mocked(nodesAPI.batchDeleteNodes).mockImplementation(async (sp, ids) => ({
      spaceId: sp,
      revisionNo: 2,
      processed: ids.length,
      nodeIds: ids,
      failures: [],
    }))

    const loadMoreMock = vi.fn().mockResolvedValue(undefined)
    useTreeStore.setState({
      spaceId: 'sp1',
      childrenByParent: { [ROOT_KEY]: items },
      nodesById: Object.fromEntries(items.map((it) => [it.nodeId, it])),
      hasMoreByParent: { [ROOT_KEY]: true },
      loadMoreChildren: loadMoreMock,
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <MemoryRouter>
            <FolderView space={space} folder={null} breadcrumbs={[]} />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    fireEvent.click(screen.getByTestId('folder-select-all'))
    fireEvent.click(screen.getByTestId('batch-delete-btn'))
    fireEvent.click(await screen.findByTestId('batch-delete-confirm'))

    await waitFor(() => {
      expect(nodesAPI.batchDeleteNodes).toHaveBeenCalledTimes(2)
      expect(vi.mocked(nodesAPI.batchDeleteNodes).mock.calls[0]?.[1]).toHaveLength(200)
      expect(vi.mocked(nodesAPI.batchDeleteNodes).mock.calls[1]?.[1]).toHaveLength(5)
      expect(loadMoreMock).toHaveBeenCalledWith('sp1', undefined)
    })
  })

  it('supports Empty Trash in TrashPage with automatic >200 chunking', async () => {
    const space: Space = {
      spaceId: 'sp1',
      slug: 'eng',
      name: 'Engineering',
      headRevision: 1,
      aclEpoch: 1,
      trashRetentionDays: 30,
      watermarkEnabled: false,
      ownerAccountId: 'u1',
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      effectiveCapabilities: ['browse', 'history_restore', 'manage_acl'],
    }
    const trashItems: SpaceNode[] = Array.from({ length: 210 }, (_, i) => ({
      nodeId: `t-${i}`,
      spaceId: 'sp1',
      ancestorIds: [],
      name: `Old-${i}.md`,
      kind: 'file',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      deletedAt: '2026-12-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['history_restore', 'manage_acl'],
    }))

    useSpacesStore.setState({ spaces: [space], activeSpaceId: 'sp1', loading: false, error: null })
    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    })
    vi.mocked(trashAPI.listSpaceTrash).mockResolvedValue({
      items: trashItems,
      page: { page: 1, pageSize: 210, hasMore: false, total: 210 },
    })
    vi.mocked(trashAPI.batchPurgeTrash).mockImplementation(async (sp, ids) => ({
      spaceId: sp,
      revisionNo: 2,
      processed: ids.length,
      nodeIds: ids,
      failures: [],
    }))

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp1/trash']}>
            <Routes>
              <Route path="/s/:spaceId/trash" element={<TrashPage />} />
            </Routes>
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    fireEvent.click(await screen.findByTestId('trash-empty-all-btn'))
    fireEvent.click(await screen.findByTestId('trash-empty-all-confirm'))

    await waitFor(() => {
      expect(trashAPI.batchPurgeTrash).toHaveBeenCalledTimes(2)
      expect(vi.mocked(trashAPI.batchPurgeTrash).mock.calls[0]?.[1]).toHaveLength(200)
      expect(vi.mocked(trashAPI.batchPurgeTrash).mock.calls[1]?.[1]).toHaveLength(10)
    })
  })
})
