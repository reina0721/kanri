import { ImageLightbox } from '@/features/preview/ImageLightbox'
import userEvent from '@testing-library/user-event'
import { PdfCanvasViewer } from '@/features/preview/PdfCanvasViewer'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { ZipPreviewViewer } from '@/features/preview/ZipPreviewViewer'
import { DocumentView } from '@/features/workspace/DocumentView'
import { FilePreviewView } from '@/features/workspace/FilePreviewView'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import * as commentsAPI from '@/lib/api/comments'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import * as retentionAPI from '@/lib/api/retention'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { Space, SpaceNode } from '@kanri/contracts-sdk'
import { isZipFile } from '@/lib/capabilities'
import { buildStandaloneHtml, exportPureMarkdown } from '@/lib/documentExport'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { strToU8, zipSync } from 'fflate'
import * as pdfjsLib from 'pdfjs-dist'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { mockGetDocument, mockTextLayerRender } = vi.hoisted(() => ({
  mockGetDocument: vi.fn(),
  mockTextLayerRender: vi.fn(),
}))

vi.mock('pdfjs-dist', () => {
  class MockTextLayer {
    container: HTMLElement
    textContentSource: { items: Array<{ str: string }> }
    constructor(opts: {
      container: HTMLElement
      textContentSource: { items: Array<{ str: string }> }
    }) {
      this.container = opts.container
      this.textContentSource = opts.textContentSource
    }
    render() {
      mockTextLayerRender(this.container, this.textContentSource)
      for (const item of this.textContentSource.items) {
        const span = document.createElement('span')
        span.textContent = item.str
        this.container.appendChild(span)
      }
      return Promise.resolve()
    }
    cancel() {}
  }
  return {
    GlobalWorkerOptions: { workerSrc: '' },
    getDocument: mockGetDocument,
    TextLayer: MockTextLayer,
  }
})

vi.mock('@/lib/api/preview', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/preview')>()
  return {
    ...actual,
    getNodePreviewStatus: vi.fn(),
    triggerNodePreviewRender: vi.fn(),
  }
})

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    getNode: vi.fn(),
    readNodeTextContent: vi.fn(),
    createPreviewSession: vi.fn(),
    getSpacePropertySchema: vi.fn().mockResolvedValue({ spaceId: 'sp1', fields: [] }),
  }
})

vi.mock('@/lib/api/recent', () => ({
  recordMyRecent: vi.fn().mockResolvedValue(undefined),
}))

vi.mock('@/lib/api/bookmarks', () => ({
  listBookmarks: vi.fn().mockResolvedValue([]),
  addBookmark: vi.fn().mockResolvedValue(undefined),
  removeBookmark: vi.fn().mockResolvedValue(undefined),
}))

vi.mock('@/lib/api/comments', () => ({
  listNodeComments: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/lib/api/locks', () => ({
  getNodeLock: vi.fn().mockResolvedValue({ locked: false }),
}))

vi.mock('@/lib/api/retention', () => ({
  getSpaceRetentionStatus: vi.fn().mockResolvedValue({
    spaceId: 'sp1',
    hasLegalHold: false,
    hasWorm: false,
    holds: [],
    wormPolicies: [],
  }),
}))

function createMockPdfDoc(pagesText: string[], outline: unknown[] = []) {
  return {
    numPages: pagesText.length,
    loadingTask: { destroy: vi.fn().mockResolvedValue(undefined) },
    cleanup: vi.fn(),
    getOutline: vi.fn().mockResolvedValue(outline),
    getDestination: vi.fn().mockResolvedValue([{ num: 2 }]),
    getPageIndex: vi.fn().mockResolvedValue(1),
    getPage: vi.fn().mockImplementation(async (pageNo: number) => ({
      getViewport: () => ({ width: 600, height: 800, scale: 1 }),
      render: () => ({ promise: Promise.resolve(), cancel: vi.fn() }),
      getTextContent: async () => ({
        items: [{ str: pagesText[pageNo - 1] ?? '' }],
      }),
    })),
  }
}

const sampleSpace: Space = {
  spaceId: 'sp1',
  slug: 'docs',
  name: 'Docs',
  headRevision: 1,
  ownerAccountId: 'acc-1',
  watermarkEnabled: false,
  trashRetentionDays: 30,
  quotaBytes: 0,
  logicalUsedBytes: 0,
  aclEpoch: 1,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit'],
}

describe('P1-3 Multimedia & Document Viewers Enhancement', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
      clearRect: vi.fn(),
      fillRect: vi.fn(),
      setTransform: vi.fn(),
    } as unknown as CanvasRenderingContext2D)
    vi.mocked(bookmarksAPI.listBookmarks).mockResolvedValue([])
    vi.mocked(commentsAPI.listNodeComments).mockResolvedValue({ items: [], total: 0 })
    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    })
  })

  it('PdfCanvasViewer sends withCredentials, renders TextLayer/search/outline/continuous mode, respects disableTextSelection, and caches+prefetches paged streams', async () => {
    const doc = createMockPdfDoc(
      ['Hello Kanri page one', 'Second page mentions Kanri again'],
      [{ title: 'Chapter Two', dest: 'chap-2', items: [] }],
    )
    mockGetDocument.mockReturnValue({
      promise: Promise.resolve(doc),
      destroy: vi.fn().mockResolvedValue(undefined),
    })

    const { rerender, unmount } = render(
      <PdfCanvasViewer src="/api/v1/blobs/preview/guide.pdf" title="guide.pdf" />,
    )

    await waitFor(() => expect(pdfjsLib.getDocument).toHaveBeenCalledWith(
      expect.objectContaining({ withCredentials: true }),
    ))
    await waitFor(() => expect(mockTextLayerRender).toHaveBeenCalled())
    expect(screen.getByTestId('pdf-text-layer-1')).toBeInTheDocument()

    // Full-text search finds 2 matches across 2 pages
    fireEvent.click(screen.getByTestId('pdf-search-toggle'))
    fireEvent.change(screen.getByTestId('pdf-search-input'), { target: { value: 'kanri' } })
    await waitFor(() => expect(screen.getByTestId('pdf-search-counter')).toHaveTextContent('1 / 2'))
    fireEvent.click(screen.getByTestId('pdf-search-next'))
    await waitFor(() => expect(screen.getByTestId('pdf-search-counter')).toHaveTextContent('2 / 2'))

    // Outline sidebar jumps to page 2
    fireEvent.click(screen.getByTestId('pdf-outline-toggle'))
    const outlineSidebar = await screen.findByTestId('pdf-outline-sidebar')
    fireEvent.click(screen.getByText('Chapter Two'))
    expect(outlineSidebar).toBeVisible()
    await waitFor(() => expect(doc.getDestination).toHaveBeenCalledWith('chap-2'))

    // Continuous scroll mode renders multi-page stack
    fireEvent.click(screen.getByTestId('pdf-view-mode-toggle'))
    expect(await screen.findByTestId('pdf-continuous-stack')).toBeVisible()

    // Disabling text selection removes TextLayer
    mockTextLayerRender.mockClear()
    rerender(
      <PdfCanvasViewer
        src="/api/v1/blobs/preview/guide.pdf"
        title="guide.pdf"
        disableTextSelection={true}
      />,
    )
    expect(screen.queryByTestId('pdf-text-layer-1')).toBeNull()
    unmount()

    // Paged stream mode: LRU cache + proactive page+1 prefetch
    mockGetDocument.mockClear()
    const singlePageDoc = createMockPdfDoc(['Paged content'])
    mockGetDocument.mockImplementation(() => ({
      promise: Promise.resolve(singlePageDoc),
      destroy: vi.fn().mockResolvedValue(undefined),
    }))
    render(
      <PdfCanvasViewer
        totalPagesOverride={3}
        getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        title="deck.pptx"
      />,
    )
    await waitFor(() => {
      const urls = mockGetDocument.mock.calls.map((c) => c[0]?.url)
      expect(urls).toContain('/api/v1/preview/pages/1')
      expect(urls).toContain('/api/v1/preview/pages/2')
    })
  })

  it('StructuredTextPreview virtualizes CSV/code, enforces csvPreviewMaxRows truncation, filters & sorts CSV columns', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.csvPreviewMaxRows = 2
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const csv = ['Name,Score', 'Charlie,30', 'Alice,90', 'Bob,60'].join('\n')
    render(<StructuredTextPreview name="scores.csv" mimeType="text/csv" content={csv} />)

    // Truncation banner visible since total rows (3) > max (2)
    expect(screen.getByTestId('csv-truncated-banner')).toBeVisible()
    expect(screen.getByText('Charlie')).toBeVisible()
    expect(screen.getByText('Alice')).toBeVisible()
    expect(screen.queryByText('Bob')).toBeNull()

    // Filter CSV rows
    fireEvent.change(screen.getByTestId('csv-search-input'), { target: { value: 'alice' } })
    expect(screen.getByText('Alice')).toBeVisible()
    expect(screen.queryByText('Charlie')).toBeNull()

    // Clear filter and sort by Score column (verifies aria-sort updates)
    fireEvent.change(screen.getByTestId('csv-search-input'), { target: { value: '' } })
    const sortBtn = screen.getByTestId('csv-sort-col-1')
    fireEvent.click(sortBtn)
    expect(sortBtn.closest('th')).toHaveAttribute('aria-sort', 'ascending')
    fireEvent.click(sortBtn)
    expect(sortBtn.closest('th')).toHaveAttribute('aria-sort', 'descending')
  })

  it('ZipPreviewViewer blocks oversized archives via zipPreviewMaxMb and extracts & previews entries with fflate', async () => {
    expect(isZipFile('application/zip', 'bundle.zip')).toBe(true)
    expect(isZipFile('', 'archive.ZIP')).toBe(true)
    expect(isZipFile('text/plain', 'readme.txt')).toBe(false)

    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.zipPreviewMaxMb = 5
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const fetchSpy = vi.fn()
    vi.stubGlobal('fetch', fetchSpy)
    try {
      const { unmount } = render(
        <ZipPreviewViewer
          src="/api/v1/blobs/huge.zip"
          filename="huge.zip"
          sizeBytes={10 * 1024 * 1024}
        />,
      )
      expect(screen.getByTestId('zip-too-large')).toBeVisible()
      expect(fetchSpy).not.toHaveBeenCalled()
      unmount()

      // Real fflate zip buffer
      const zipBytes = zipSync({
        'docs/readme.md': strToU8('# Hello From Zip\nBody text'),
        'hello.txt': strToU8('Plain zip text content'),
      })
      fetchSpy.mockResolvedValue(
        new Response(zipBytes.buffer as ArrayBuffer, {
          status: 200,
          headers: { 'Content-Type': 'application/zip' },
        }),
      )

      render(
        <ZipPreviewViewer
          src="/api/v1/blobs/sample.zip"
          filename="sample.zip"
          sizeBytes={zipBytes.byteLength}
        />,
      )

      const txtEntry = await screen.findByTestId('zip-entry-hello.txt')
      fireEvent.click(txtEntry)
      expect(await screen.findByText('Plain zip text content')).toBeVisible()

      const mdEntry = screen.getByTestId('zip-entry-docs/readme.md')
      fireEvent.click(mdEntry)
      expect(await screen.findByTestId('zip-inline-markdown')).toBeVisible()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('ImageLightbox supports gallery prev/next & keyboard nav, index pill, natural dimensions, and crossOrigin', async () => {
    render(
      <ImageLightbox
        src="/img/2.png"
        alt="Second"
        gallery={[
          { src: '/img/1.png', alt: 'First', sizeBytes: 1024 },
          { src: '/img/2.png', alt: 'Second', sizeBytes: 2048 },
          { src: '/img/3.png', alt: 'Third', sizeBytes: 4096 },
        ]}
        initialIndex={1}
      />,
    )

    expect(screen.getByTestId('lightbox-index-pill')).toHaveTextContent('2 / 3')
    const img = screen.getByAltText('Second') as HTMLImageElement
    expect(img).toHaveAttribute('crossorigin', 'use-credentials')

    Object.defineProperty(img, 'naturalWidth', { value: 1920, configurable: true })
    Object.defineProperty(img, 'naturalHeight', { value: 1080, configurable: true })
    fireEvent.load(img)

    expect(await screen.findByTestId('lightbox-dimensions')).toHaveTextContent('1920 × 1080')

    // Next button -> 3 / 3
    fireEvent.click(screen.getByTestId('lightbox-next'))
    expect(screen.getByTestId('lightbox-index-pill')).toHaveTextContent('3 / 3')

    // ArrowLeft key -> 2 / 3
    fireEvent.keyDown(window, { key: 'ArrowLeft' })
    expect(screen.getByTestId('lightbox-index-pill')).toHaveTextContent('2 / 3')
  })

  it('documentExport produces clean standalone HTML/Markdown and DocumentView strictly gates Print & Export by download capability', async () => {
    const container = document.createElement('div')
    const h1 = document.createElement('h1')
    h1.textContent = 'Architecture Spec'
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
    svg.setAttribute('data-mermaid', 'true')
    const copyBtn = document.createElement('button')
    copyBtn.setAttribute('data-testid', 'markdown-code-copy-button')
    copyBtn.textContent = 'Copy'
    container.append(h1, svg, copyBtn)

    const html = buildStandaloneHtml('Architecture Spec', container)
    expect(html).toContain('<!DOCTYPE html>')
    expect(html).toContain('Architecture Spec')
    expect(html).toContain('data-mermaid="true"')
    expect(html).not.toContain('markdown-code-copy-button')

    const createObjSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-md')
    const revokeSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    exportPureMarkdown('spec.md', '# Hello')
    expect(createObjSpy).toHaveBeenCalled()
    createObjSpy.mockRestore()
    revokeSpy.mockRestore()

    const docNodeBase: SpaceNode = {
      nodeId: 'doc-1',
      spaceId: 'sp1',
      ancestorIds: [],
      name: 'Spec.md',
      kind: 'file',
      mimeType: 'text/markdown',
      tags: ['arch'],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse', 'preview', 'download'],
    }
    vi.mocked(nodesAPI.readNodeTextContent)
      .mockResolvedValueOnce({
        nodeId: 'doc-1',
        name: 'Spec.md',
        content: '# Hello Doc',
        versionNo: 1,
        mimeType: 'text/markdown',
        previewKind: 'markdown',
        sizeBytes: 11,
        canEdit: true,
        canDownload: true,
        watermarkEnabled: false,
      })
      .mockResolvedValueOnce({
        nodeId: 'doc-2',
        name: 'Locked.md',
        content: '# Preview Only',
        versionNo: 1,
        mimeType: 'text/markdown',
        previewKind: 'markdown',
        sizeBytes: 14,
        canEdit: false,
        canDownload: false,
        watermarkEnabled: true,
      })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <DocumentView
            space={sampleSpace}
            node={docNodeBase}
            breadcrumbs={[docNodeBase]}
            onNodeUpdated={() => {}}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const moreBtn = await screen.findByTestId('doc-more-actions-btn')
    await userEvent.click(moreBtn)
    expect(await screen.findByTestId('doc-print-btn')).toBeVisible()
    expect(screen.getByTestId('doc-export-pdf')).toBeVisible()
    await userEvent.keyboard('{Escape}')

    // Without download capability, print & export controls MUST be hidden
    const previewOnlyNode: SpaceNode = {
      ...docNodeBase,
      nodeId: 'doc-2',
      name: 'Locked.md',
      effectiveCapabilities: ['browse', 'preview'],
    }
    rerender(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <DocumentView
            space={sampleSpace}
            node={previewOnlyNode}
            breadcrumbs={[previewOnlyNode]}
            onNodeUpdated={() => {}}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await waitFor(() => expect(screen.getByTestId('preview-only-badge')).toBeVisible())
    await userEvent.click(screen.getByTestId('doc-more-actions-btn'))
    await waitFor(() => expect(screen.queryByTestId('doc-print-btn')).toBeNull())
    expect(screen.queryByTestId('doc-export-pdf')).toBeNull()
  })

  it('FilePreviewView shows Office failure+Retry UI with AbortSignal and renews video preview token on error preserving currentTime', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = true
    cfg.preview.officeServerRenderEnabled = true
    cfg.preview.officeClientPrefer = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const officeNode: SpaceNode = {
      nodeId: 'off-1',
      spaceId: 'sp1',
      ancestorIds: [],
      name: 'Report.docx',
      kind: 'file',
      mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse', 'preview', 'download'],
    }

    vi.mocked(nodesAPI.createPreviewSession).mockResolvedValue({
      nodeId: 'off-1',
      versionNo: 1,
      filename: 'Report.docx',
      mimeType: officeNode.mimeType!,
      previewKind: 'office',
      sizeBytes: 4096,
      canDownload: true,
      watermarkEnabled: false,
      streamUrl: '/api/v1/blobs/off-1',
      expiresAt: new Date(Date.now() + 300_000).toISOString(),
    })
    vi.mocked(previewAPI.triggerNodePreviewRender)
      .mockResolvedValueOnce({
        sourceSha256: 'abc',
        status: 'failed',
        pageCount: 0,
        errorCode: 'CONVERTER_ERROR',
      })
      .mockResolvedValueOnce({
        sourceSha256: 'abc',
        status: 'pending',
        pageCount: 0,
      })
    vi.mocked(previewAPI.getNodePreviewStatus).mockResolvedValue({
      sourceSha256: 'abc',
      status: 'pending',
      pageCount: 0,
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { unmount } = render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <FilePreviewView space={sampleSpace} node={officeNode} breadcrumbs={[officeNode]} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('office-preview-failed')).toBeVisible()
    expect(previewAPI.triggerNodePreviewRender).toHaveBeenCalledWith(
      'sp1',
      'off-1',
      false,
      expect.any(AbortSignal),
    )
    fireEvent.click(screen.getByTestId('office-preview-retry-btn'))
    await waitFor(() =>
      expect(previewAPI.triggerNodePreviewRender).toHaveBeenCalledWith(
        'sp1',
        'off-1',
        true,
        expect.any(AbortSignal),
      ),
    )
    unmount()

    // Video player crossOrigin + error token renewal preserving currentTime
    const videoNode: SpaceNode = {
      ...officeNode,
      nodeId: 'vid-1',
      name: 'demo.mp4',
      mimeType: 'video/mp4',
    }
    vi.mocked(nodesAPI.createPreviewSession)
      .mockResolvedValueOnce({
        nodeId: 'vid-1',
        versionNo: 1,
        filename: 'demo.mp4',
        mimeType: 'video/mp4',
        previewKind: 'video',
        sizeBytes: 102400,
        canDownload: true,
        watermarkEnabled: false,
        streamUrl: '/api/v1/blobs/video?token=first',
        expiresAt: new Date(Date.now() + 300_000).toISOString(),
      })
      .mockResolvedValueOnce({
        nodeId: 'vid-1',
        versionNo: 1,
        filename: 'demo.mp4',
        mimeType: 'video/mp4',
        previewKind: 'video',
        sizeBytes: 102400,
        canDownload: true,
        watermarkEnabled: false,
        streamUrl: '/api/v1/blobs/video?token=renewed',
        expiresAt: new Date(Date.now() + 600_000).toISOString(),
      })

    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <FilePreviewView space={sampleSpace} node={videoNode} breadcrumbs={[videoNode]} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const videoEl = (await screen.findByTestId('file-video-player')) as HTMLVideoElement
    expect(videoEl).toHaveAttribute('crossorigin', 'use-credentials')
    expect(videoEl.getAttribute('src')).toContain('token=first')

    Object.defineProperty(videoEl, 'currentTime', { value: 42.5, writable: true, configurable: true })
    fireEvent.error(videoEl)

    await waitFor(() => expect(videoEl.getAttribute('src')).toContain('token=renewed'))
    fireEvent.loadedMetadata(videoEl)
    expect(videoEl.currentTime).toBe(42.5)
  })
})
