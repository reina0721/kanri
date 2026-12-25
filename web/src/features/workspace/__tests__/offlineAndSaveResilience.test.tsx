import { DocumentView } from '@/features/workspace/DocumentView'
import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { Space, SpaceNode } from '@kanri/contracts-sdk'
import i18n from '@/lib/i18n'
import * as offlineCache from '@/lib/offlineCache'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    readNodeTextContent: vi.fn(),
    updateFileContent: vi.fn(),
    listTree: vi.fn().mockResolvedValue({ items: [] }),
  }
})

vi.mock('@/lib/api/links', () => ({
  getNodeBacklinks: vi.fn().mockResolvedValue([]),
  getNodeOutgoingLinks: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/lib/api/recent', () => ({
  recordMyRecent: vi.fn().mockResolvedValue(undefined),
}))

vi.mock('@/lib/offlineCache', () => ({
  saveOfflineDocument: vi.fn().mockResolvedValue(true),
  getOfflineDocument: vi.fn(),
}))

const mockSpace: Space = {
  spaceId: 'sp-1',
  slug: 'tech',
  name: 'Tech Space',
  watermarkEnabled: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'create'],
} as unknown as Space

const mockNode: SpaceNode = {
  nodeId: 'nd-guide',
  spaceId: 'sp-1',
  parentId: 'fld-1',
  kind: 'file',
  name: 'Guide.md',
  mimeType: 'text/markdown',
  previewKind: 'markdown',
  currentVersionNo: 3,
  sizeBytes: 120,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'create'],
} as unknown as SpaceNode

function renderDocument() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/s/sp-1/node/nd-guide']}>
        <DocumentView
          space={mockSpace}
          node={mockNode}
          breadcrumbs={[]}
          onNodeUpdated={vi.fn()}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Offline fallback state machine & storage error diagnostics', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('zh-Hans')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.mobileOfflineCacheEnabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true })
  })

  it('appends upstream storage diagnostic code in mapApiError for operator visibility', () => {
    const err = new KanriApiError(
      403,
      'spaces.storage_access_denied',
      '对象存储拒绝访问',
      { upstreamCode: 'AccessDenied' },
    )
    expect(mapApiError(err).message).toBe('对象存储拒绝访问 (AccessDenied)')
  })

  it('never serves stale offline cache on 403 permission error', async () => {
    vi.mocked(nodesAPI.readNodeTextContent).mockRejectedValueOnce(
      new KanriApiError(403, 'spaces.forbidden', '您没有权限在此处执行该操作。'),
    )
    vi.mocked(offlineCache.getOfflineDocument).mockResolvedValue({
      key: 'sp-1:nd-guide',
      spaceId: 'sp-1',
      nodeId: 'nd-guide',
      name: 'Guide.md',
      content: '# Stale Cached Copy',
      mimeType: 'text/markdown',
      versionNo: 2,
      cachedAt: Date.now(),
    })

    renderDocument()

    expect(await screen.findByText('您没有权限在此处执行该操作。')).toBeVisible()
    expect(screen.queryByTestId('doc-offline-readonly-banner')).not.toBeInTheDocument()
    expect(offlineCache.getOfflineDocument).not.toHaveBeenCalled()
  })

  it('distinguishes online 503 server error cache fallback, hides fake preview-only badge, and recovers edit mode on reload click', async () => {
    vi.mocked(nodesAPI.readNodeTextContent)
      .mockRejectedValueOnce(
        new KanriApiError(503, 'spaces.unavailable', '资料空间服务暂时不可用。'),
      )
      .mockResolvedValueOnce({
        nodeId: 'nd-guide',
        name: 'Guide.md',
        versionNo: 3,
        mimeType: 'text/markdown',
        previewKind: 'markdown',
        content: '# Fresh Online Version',
        sizeBytes: 22,
        canEdit: true,
        canDownload: true,
        watermarkEnabled: false,
      })

    vi.mocked(offlineCache.getOfflineDocument).mockResolvedValue({
      key: 'sp-1:nd-guide',
      spaceId: 'sp-1',
      nodeId: 'nd-guide',
      name: 'Guide.md',
      content: '# Cached Snapshot',
      mimeType: 'text/markdown',
      versionNo: 2,
      cachedAt: Date.now(),
    })

    renderDocument()

    const banner = await screen.findByTestId('doc-offline-readonly-banner')
    expect(banner).toHaveTextContent('暂无法从服务器获取最新内容')
    // Must NOT display misleading "仅在线浏览·禁止下载" security policy badge during cache fallback
    expect(screen.queryByTestId('preview-only-badge')).not.toBeInTheDocument()
    expect(screen.queryByTestId('doc-edit-btn')).not.toBeInTheDocument()

    // Click "重新加载最新内容" to recover online editing seamlessly
    fireEvent.click(screen.getByTestId('doc-offline-retry-btn'))

    await waitFor(() => {
      expect(screen.getByTestId('doc-edit-btn')).toBeVisible()
    })
    expect(screen.queryByTestId('doc-offline-readonly-banner')).not.toBeInTheDocument()
  })
})
