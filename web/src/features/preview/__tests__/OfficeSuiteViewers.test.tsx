import { WatermarkShield } from '@/components/WatermarkShield'
import {
  ClientPreviewSizeError,
  fetchBoundedArrayBuffer,
  sanitizeRenderedOfficeDom,
} from '@/features/preview/clientOfficeUtils'
import { EmailArchiveViewer } from '@/features/preview/EmailArchiveViewer'
import { OfficeDocumentViewer } from '@/features/preview/OfficeDocumentViewer'
import { PresentationSlideViewer } from '@/features/preview/PresentationSlideViewer'
import { SpreadsheetPreviewViewer } from '@/features/preview/SpreadsheetPreviewViewer'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { PreviewArtifactStatus, SlidesMeta, SpreadsheetMeta, SpreadsheetRowsPage } from '@kanri/contracts-sdk'
import { getClientNativeOfficeEligibility } from '@/lib/capabilities'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { mockGetDocument, mockDocxLoad, mockXlsxLoad, mockPptxLoad } = vi.hoisted(() => ({
  mockGetDocument: vi.fn(),
  mockDocxLoad: vi.fn().mockResolvedValue(undefined),
  mockXlsxLoad: vi.fn().mockResolvedValue(undefined),
  mockPptxLoad: vi.fn(),
}))

vi.mock('@silurus/ooxml/docx', () => ({
  DocxScrollViewer: class {
    pageCount = 2
    load = mockDocxLoad
    getScale = () => 1
    setScale = vi.fn()
    zoomIn = vi.fn()
    zoomOut = vi.fn()
    fitWidth = vi.fn()
    scrollToPage = vi.fn()
    setShowTrackedChanges = vi.fn().mockResolvedValue(undefined)
    findText = vi.fn().mockResolvedValue([])
    findNext = vi.fn().mockResolvedValue(undefined)
    findPrev = vi.fn().mockResolvedValue(undefined)
    clearFind = vi.fn()
    destroy = vi.fn()
  },
}))

vi.mock('@silurus/ooxml/xlsx', () => ({
  XlsxViewer: class {
    sheetNames = ['Sheet1', 'Summary']
    sheetIndex = 0
    load = mockXlsxLoad
    getScale = () => 1
    goToSheet = vi.fn().mockResolvedValue(undefined)
    copySelection = vi.fn().mockResolvedValue({ cellCount: 1, text: '42' })
    findText = vi.fn().mockResolvedValue([])
    findNext = vi.fn().mockResolvedValue(undefined)
    findPrev = vi.fn().mockResolvedValue(undefined)
    clearFind = vi.fn()
    zoomIn = vi.fn()
    zoomOut = vi.fn()
    fitWidth = vi.fn()
    destroy = vi.fn()
  },
}))

vi.mock('@silurus/ooxml/pptx', () => ({
  PptxPresentation: {
    load: mockPptxLoad.mockResolvedValue({
      slideCount: 3,
      renderSlide: vi.fn().mockResolvedValue(undefined),
      destroy: vi.fn(),
    }),
  },
  PptxViewer: {
    fromPresentation: () => ({
      goToSlide: vi.fn().mockResolvedValue(undefined),
      getNotes: () => 'Client canvas slide note',
      getScale: () => 1,
      zoomIn: vi.fn().mockResolvedValue(undefined),
      zoomOut: vi.fn().mockResolvedValue(undefined),
      findText: vi.fn().mockResolvedValue([]),
      findNext: vi.fn().mockResolvedValue(undefined),
      findPrev: vi.fn().mockResolvedValue(undefined),
      clearFind: vi.fn(),
      destroy: vi.fn(),
    }),
  },
}))

vi.mock('pdfjs-dist', () => ({
  GlobalWorkerOptions: { workerSrc: '' },
  getDocument: mockGetDocument,
  TextLayer: class {
    render() {
      return Promise.resolve()
    }
    cancel() {}
  },
}))

// Ensure virtualizer renders rows in jsdom where clientHeight is 0
vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count, estimateSize }: { count: number; estimateSize: () => number }) => {
    const size = estimateSize()
    return {
      getTotalSize: () => count * size,
      getVirtualItems: () =>
        Array.from({ length: count }, (_, index) => ({
          index,
          start: index * size,
          size,
          key: index,
        })),
    }
  },
}))

describe('Office Suite Read-Only Viewers', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
  })

  it('SpreadsheetPreviewViewer renders sheet tabs, frozen headers, formula inspection, redaction notice, search, and pagination', async () => {
    const meta: SpreadsheetMeta = {
      format: 'xlsx',
      totalSheets: 3,
      hiddenSheetCount: 1,
      sheets: [
        {
          index: 0,
          name: 'Budget',
          rowCount: 2,
          colCount: 3,
          frozen: { rows: 1, cols: 0 },
          colWidths: [16, 12, 14],
        },
        {
          index: 1,
          name: 'Summary',
          rowCount: 1,
          colCount: 2,
          frozen: { rows: 0, cols: 0 },
        },
      ],
    }

    const loadMeta = vi.fn().mockResolvedValue(meta)
    const loadRows = vi.fn().mockImplementation(async (params: { sheetIndex: number; offset: number; q?: string }) => {
      if (params.sheetIndex === 1) {
        return {
          sheetIndex: 1,
          sheetName: 'Summary',
          offset: 0,
          limit: 200,
          totalRows: 1,
          matchedRows: 1,
          colCount: 2,
          hasMore: false,
          rows: [{ rowNumber: 1, cells: [{ col: 0, value: 'Total' }, { col: 1, value: '999', type: 'number' }] }],
        } satisfies SpreadsheetRowsPage
      }
      if (params.offset > 0) {
        return {
          sheetIndex: 0,
          sheetName: 'Budget',
          offset: params.offset,
          limit: 200,
          totalRows: 3,
          matchedRows: 3,
          colCount: 3,
          hasMore: false,
          rows: [{ rowNumber: 3, cells: [{ col: 0, value: 'Q2' }, { col: 1, value: '250', type: 'number' }] }],
        } satisfies SpreadsheetRowsPage
      }
      return {
        sheetIndex: 0,
        sheetName: 'Budget',
        offset: 0,
        limit: 200,
        totalRows: 3,
        matchedRows: 3,
        colCount: 3,
        hasMore: true,
        rows: [
          { rowNumber: 1, cells: [{ col: 0, value: 'Quarter', bold: true }, { col: 1, value: 'Amount', bold: true }] },
          {
            rowNumber: 2,
            cells: [
              { col: 0, value: 'Q1' },
              { col: 1, value: '120', formula: '=SUM(C2:C5)', type: 'number' },
            ],
          },
        ],
      } satisfies SpreadsheetRowsPage
    })

    render(
      <SpreadsheetPreviewViewer
        title="Budget.xlsx"
        canDownload={false}
        loadMeta={loadMeta}
        loadRows={loadRows}
      />,
    )

    expect(await screen.findByTestId('spreadsheet-preview-viewer')).toBeVisible()
    expect(screen.getByTestId('spreadsheet-hidden-sheets-notice')).toBeVisible()
    expect(await screen.findByText('Quarter')).toBeVisible()
    expect(screen.getByText('120')).toBeVisible()

    // Clicking cell populates read-only formula bar
    fireEvent.click(screen.getByText('120'))
    expect(screen.getByTestId('spreadsheet-formula-bar')).toHaveTextContent('=SUM(C2:C5)')
    // Copy button is hidden when canDownload=false
    expect(screen.queryByRole('button', { name: /copy/i })).toBeNull()

    // Pagination loads more rows
    fireEvent.click(screen.getByTestId('spreadsheet-load-more'))
    expect(await screen.findByText('Q2')).toBeVisible()

    // Switch worksheet tab
    fireEvent.click(screen.getByTestId('spreadsheet-tab-1'))
    expect(await screen.findByText('999')).toBeVisible()
  })

  it('PresentationSlideViewer navigates via keyboard, toggles speaker notes, and switches overview grid', async () => {
    const slidesMeta: SlidesMeta = {
      format: 'pptx',
      slideCount: 3,
      aspectRatio: '16:9',
      slides: [
        { index: 1, title: 'Intro', notes: 'Welcome everyone to Q4 review.' },
        { index: 2, title: 'Metrics', notes: 'Highlight 42% latency drop.' },
        { index: 3, title: 'Roadmap', notes: '' },
      ],
    }

    const fetchSpy = vi.fn().mockImplementation(async () =>
      new Response(new Uint8Array([137, 80, 78, 71]), {
        status: 200,
        headers: { 'Content-Type': 'image/png' },
      }),
    )
    vi.stubGlobal('fetch', fetchSpy)
    const createUrlSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:slide-img')
    const revokeUrlSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})

    try {
      render(
        <PresentationSlideViewer
          title="Review.pptx"
          totalPages={3}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
          loadSlidesMeta={vi.fn().mockResolvedValue(slidesMeta)}
          watermarkEnabled
          watermarkText="CONFIDENTIAL"
          disableDownload
        />,
      )

      expect(screen.getByTestId('slide-counter')).toHaveTextContent('1 / 3')

      // Toggle speaker notes
      fireEvent.click(screen.getByTestId('slide-notes-btn'))
      expect(await screen.findByTestId('slide-speaker-notes-drawer')).toHaveTextContent(
        'Welcome everyone to Q4 review.',
      )

      // Keyboard ArrowRight advances to slide 2 and updates speaker notes
      fireEvent.keyDown(window, { key: 'ArrowRight' })
      expect(screen.getByTestId('slide-counter')).toHaveTextContent('2 / 3')
      expect(screen.getByTestId('slide-speaker-notes-drawer')).toHaveTextContent(
        'Highlight 42% latency drop.',
      )

      // Keyboard ArrowLeft returns to slide 1
      fireEvent.keyDown(window, { key: 'ArrowLeft' })
      expect(screen.getByTestId('slide-counter')).toHaveTextContent('1 / 3')

      // Overview grid jump to slide 3
      fireEvent.click(screen.getByTestId('slide-overview-btn'))
      expect(screen.getByTestId('slide-overview-grid')).toBeVisible()
      fireEvent.click(screen.getByText('Roadmap'))
      expect(screen.getByTestId('slide-counter')).toHaveTextContent('3 / 3')
    } finally {
      createUrlSpy.mockRestore()
      revokeUrlSpy.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('OfficeDocumentViewer enforces fail-closed client native viewer gating, format policy, password_protected diagnostics, and secure raster mode', async () => {
    const fetchSpy = vi.fn()
    vi.stubGlobal('fetch', fetchSpy)

    try {
      const readyRasterArtifact: PreviewArtifactStatus = {
        sourceSha256: 'deadbeef',
        status: 'ready',
        pageCount: 2,
        converterEngine: 'gotenberg',
        rasterEnforced: true,
      }
      const triggerRender = vi.fn().mockResolvedValue(readyRasterArtifact)
      const getStatus = vi.fn().mockResolvedValue(readyRasterArtifact)

      // Negative control: preview_only (canDownload=false) + watermarkEnabled=true MUST NEVER expose native viewer or fetch rawStreamUrl
      const { unmount } = render(
        <OfficeDocumentViewer
          filename="Secret.docx"
          mimeType="application/vnd.openxmlformats-officedocument.wordprocessingml.document"
          sizeBytes={2048}
          canDownload={false}
          watermarkEnabled={true}
          rawStreamUrl="/api/v1/blobs/raw-secret-docx"
          getStatus={getStatus}
          triggerRender={triggerRender}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        />,
      )

      expect(await screen.findByTestId('office-rasterized-badge')).toBeVisible()
      expect(screen.getByTestId('office-engine-badge')).toHaveTextContent('Gotenberg')
      expect(screen.queryByTestId('office-mode-native')).toBeNull()
      // Raster mode renders <img> directly instead of passing bytes to pdfjsLib.getDocument
      expect(await screen.findByTestId('pdf-raster-page-1')).toHaveAttribute('draggable', 'false')
      expect(mockGetDocument).not.toHaveBeenCalled()
      expect(fetchSpy).not.toHaveBeenCalledWith(
        expect.stringContaining('raw-secret-docx'),
        expect.anything(),
      )
      unmount()

      // Positive control: downloadable + non-watermarked .docx exposes Native mode tab
      const readyPdfArtifact: PreviewArtifactStatus = {
        sourceSha256: 'abc',
        status: 'ready',
        pageCount: 1,
        converterEngine: 'builtin',
        rasterEnforced: false,
      }
      const { unmount: unmount2 } = render(
        <OfficeDocumentViewer
          filename="Public.docx"
          mimeType="application/vnd.openxmlformats-officedocument.wordprocessingml.document"
          sizeBytes={1024}
          canDownload={true}
          watermarkEnabled={false}
          rawStreamUrl="/api/v1/blobs/public-docx"
          getStatus={vi.fn().mockResolvedValue(readyPdfArtifact)}
          triggerRender={vi.fn().mockResolvedValue(readyPdfArtifact)}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        />,
      )
      expect(await screen.findByTestId('office-mode-native')).toBeVisible()
      unmount2()

      // Password-protected error shows structured card with NO retry button
      const pwArtifact: PreviewArtifactStatus = {
        sourceSha256: 'enc',
        status: 'failed',
        pageCount: 0,
        errorCode: 'password_protected',
      }
      const { unmount: unmount3 } = render(
        <OfficeDocumentViewer
          filename="Locked.docx"
          canDownload={true}
          watermarkEnabled={false}
          getStatus={vi.fn().mockResolvedValue(pwArtifact)}
          triggerRender={vi.fn().mockResolvedValue(pwArtifact)}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        />,
      )
      expect(await screen.findByTestId('office-preview-failed')).toHaveTextContent(
        /password-protected/i,
      )
      expect(screen.queryByTestId('office-preview-retry-btn')).toBeNull()
      unmount3()

      // Admin disabledFormats blocks format BEFORE triggering render
      const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
      cfg.preview.enabled = true
      cfg.preview.disabledFormats = ['doc']
      useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
      const blockedTrigger = vi.fn()
      render(
        <OfficeDocumentViewer
          filename="Legacy.doc"
          canDownload={false}
          watermarkEnabled={false}
          getStatus={vi.fn()}
          triggerRender={blockedTrigger}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        />,
      )
      expect(screen.getByTestId('office-format-disabled')).toBeVisible()
      expect(blockedTrigger).not.toHaveBeenCalled()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('EmailArchiveViewer sanitizes XSS scripts and blocks external tracker images until explicitly allowed', async () => {
    const rawEml = [
      'From: Alice <alice@example.com>',
      'To: Bob <bob@example.com>',
      'Subject: Quarterly Notice',
      'MIME-Version: 1.0',
      'Content-Type: text/html; charset="utf-8"',
      '',
      '<div><p>Safe message body</p><script>window.__xss=1</script><img src="https://tracker.evil/open.gif" alt="pixel" /></div>',
    ].join('\r\n')

    const bytes = new TextEncoder().encode(rawEml)
    const fetchSpy = vi.fn().mockResolvedValue(
      new Response(bytes.buffer, {
        status: 200,
        headers: { 'Content-Type': 'message/rfc822' },
      }),
    )
    vi.stubGlobal('fetch', fetchSpy)

    try {
      render(
        <EmailArchiveViewer
          src="/api/v1/blobs/notice.eml"
          filename="notice.eml"
          canDownload={false}
          blockRemoteImages={true}
        />,
      )

      const bodyEl = await screen.findByTestId('email-html-body')
      expect(bodyEl).toHaveTextContent('Safe message body')
      // Negative control: <script> MUST be stripped completely
      expect(bodyEl.querySelector('script')).toBeNull()

      // Negative control: external tracker image src MUST be stripped by default
      const img = bodyEl.querySelector('img')
      expect(img).not.toBeNull()
      expect(img?.getAttribute('src')).toBeNull()
      expect(screen.getByTestId('email-remote-images-banner')).toBeVisible()

      // Manual opt-in restores remote image src
      fireEvent.click(screen.getByTestId('email-load-remote-images-btn'))
      await waitFor(() => {
        const updatedImg = screen.getByTestId('email-html-body').querySelector('img')
        expect(updatedImg?.getAttribute('src')).toBe('https://tracker.evil/open.gif')
      })
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('OfficeDocumentViewer uses Range document streaming when deliveryMode is pdf_range', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.officeServerRenderEnabled = true
    cfg.preview.officeClientPrefer = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const fakePage = {
      getViewport: () => ({ width: 600, height: 800 }),
      render: () => ({ promise: Promise.resolve(), cancel: vi.fn() }),
      getTextContent: () => Promise.resolve({ items: [] }),
    }
    const fakeDoc = {
      numPages: 5,
      getPage: vi.fn().mockResolvedValue(fakePage),
      getOutline: vi.fn().mockResolvedValue([]),
      cleanup: vi.fn(),
      loadingTask: { destroy: vi.fn().mockResolvedValue(undefined) },
    }
    mockGetDocument.mockReturnValue({
      promise: Promise.resolve(fakeDoc),
      destroy: vi.fn().mockResolvedValue(undefined),
    })

    const readyRangeArtifact: PreviewArtifactStatus = {
      sourceSha256: 'sha-docx-1',
      pdfBlobHash: 'sha-pdf-1',
      status: 'ready',
      pageCount: 5,
      converterEngine: 'gotenberg',
      rasterEnforced: false,
      deliveryMode: 'pdf_range',
    }
    const getPageUrl = vi.fn((p: number) => `/api/v1/preview/pages/${p}`)
    const getDocumentUrl = vi.fn((k?: string) => `/api/v1/preview/document?v=${k ?? ''}`)

    render(
      <OfficeDocumentViewer
        filename="Guide.docx"
        mimeType="application/vnd.openxmlformats-officedocument.wordprocessingml.document"
        sizeBytes={4096}
        canDownload={true}
        watermarkEnabled={true}
        watermarkText="Alice"
        getStatus={vi.fn().mockResolvedValue(readyRangeArtifact)}
        triggerRender={vi.fn().mockResolvedValue(readyRangeArtifact)}
        getDocumentUrl={getDocumentUrl}
        getPageUrl={getPageUrl}
      />,
    )

    await waitFor(() => {
      expect(mockGetDocument).toHaveBeenCalledWith(
        expect.objectContaining({
          url: expect.stringContaining('/api/v1/preview/document?v=sha-pdf-1'),
          withCredentials: true,
          disableAutoFetch: true,
          disableStream: false,
          rangeChunkSize: 65536,
        }),
      )
    })
    expect(getPageUrl).not.toHaveBeenCalled()
  })

  it('PresentationSlideViewer zoom does not trigger duplicate page fetches', async () => {
    const fakePage = {
      getViewport: () => ({ width: 800, height: 450 }),
      render: () => ({ promise: Promise.resolve(), cancel: vi.fn() }),
    }
    mockGetDocument.mockReturnValue({
      promise: Promise.resolve({
        numPages: 1,
        getPage: vi.fn().mockResolvedValue(fakePage),
        cleanup: vi.fn(),
      }),
      destroy: vi.fn().mockResolvedValue(undefined),
    })
    const fetchSpy = vi.fn().mockImplementation(async () =>
      new Response(new Uint8Array([37, 80, 68, 70]), {
        status: 200,
        headers: { 'Content-Type': 'application/pdf' },
      }),
    )
    vi.stubGlobal('fetch', fetchSpy)

    try {
      render(
        <PresentationSlideViewer
          title="Deck.pptx"
          totalPages={3}
          getPageUrl={(p) => `/api/v1/preview/pages/${p}`}
        />,
      )

      await waitFor(() => {
        expect(fetchSpy).toHaveBeenCalledTimes(1)
      })

      fireEvent.click(screen.getByTestId('slide-zoom-in-btn'))
      fireEvent.click(screen.getByTestId('slide-zoom-in-btn'))
      fireEvent.click(screen.getByTestId('slide-zoom-out-btn'))

      await waitFor(() => {
        expect(fetchSpy).toHaveBeenCalledTimes(1)
      })
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('WatermarkShield self-heals when overlay style is tampered with or removed', async () => {
    render(
      <WatermarkShield enabled={true} watermarkText="Alice (UID:7)">
        <div>Sensitive Document</div>
      </WatermarkShield>,
    )

    const overlay = screen.getByTestId('watermark-shield-overlay')
    expect(overlay).toBeInTheDocument()

    // Tamper by hiding via inline style
    overlay.style.display = 'none'
    await waitFor(() => {
      const healed = screen.getByTestId('watermark-shield-overlay')
      expect(healed.style.display).toBe('block')
      expect(healed.style.visibility).toBe('visible')
    })

    // Tamper by removing the overlay node completely
    screen.getByTestId('watermark-shield-overlay').remove()
    await waitFor(() => {
      expect(screen.getByTestId('watermark-shield-overlay')).toBeInTheDocument()
    })
  })

  it('SpreadsheetPreviewViewer renders PDF fallback and Download buttons on metadata load error', async () => {
    const onFallbackPdf = vi.fn()
    const onDownload = vi.fn()

    render(
      <SpreadsheetPreviewViewer
        title="Broken.xlsx"
        canDownload={true}
        loadMeta={vi.fn().mockRejectedValue(new Error('corrupted xlsx'))}
        loadRows={vi.fn()}
        onFallbackPdf={onFallbackPdf}
        onDownload={onDownload}
      />,
    )

    expect(await screen.findByTestId('spreadsheet-error')).toBeVisible()
    fireEvent.click(screen.getByTestId('spreadsheet-fallback-pdf-btn'))
    expect(onFallbackPdf).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('spreadsheet-download-btn'))
    expect(onDownload).toHaveBeenCalledTimes(1)
  })

  it('OfficeDocumentViewer supports WPS .et spreadsheets in grid mode and falls back to DocxNativeViewer when server preview is disabled', async () => {
    const serverCfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    serverCfg.preview.officeServerRenderEnabled = true
    serverCfg.preview.officeClientPrefer = false
    useSiteConfigStore.setState({ config: serverCfg, loaded: true, loading: false })

    const loadMeta = vi.fn().mockResolvedValue({
      format: 'et',
      totalSheets: 1,
      sheets: [{ index: 0, name: 'Sheet1', rowCount: 1, colCount: 1, frozen: { rows: 0, cols: 0 } }],
    } satisfies SpreadsheetMeta)
    const loadRows = vi.fn().mockResolvedValue({
      sheetIndex: 0,
      sheetName: 'Sheet1',
      offset: 0,
      limit: 200,
      totalRows: 1,
      matchedRows: 1,
      colCount: 1,
      hasMore: false,
      rows: [{ rowNumber: 1, cells: [{ col: 0, value: 'WPS Cell' }] }],
    } satisfies SpreadsheetRowsPage)

    const { unmount } = render(
      <OfficeDocumentViewer
        filename="Report.et"
        canDownload={true}
        watermarkEnabled={false}
        getStatus={vi.fn()}
        triggerRender={vi.fn()}
        getPageUrl={(p) => `/pages/${p}`}
        loadSpreadsheetMeta={loadMeta}
        loadSpreadsheetRows={loadRows}
      />,
    )

    expect(await screen.findByTestId('spreadsheet-preview-viewer')).toBeVisible()
    expect(await screen.findByText('WPS Cell')).toBeVisible()
    unmount()

    // When preview.enabled is false, downloadable non-watermarked .docx automatically opens WordCanvasViewer (@silurus/ooxml)
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
    const triggerSpy = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(new Uint8Array([80, 75, 3, 4]), {
          status: 200,
          headers: { 'Content-Type': 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' },
        }),
      ),
    )
    try {
      render(
        <OfficeDocumentViewer
          filename="Spec.docx"
          mimeType="application/vnd.openxmlformats-officedocument.wordprocessingml.document"
          sizeBytes={2048}
          canDownload={true}
          watermarkEnabled={false}
          rawStreamUrl="/api/v1/blobs/spec-docx"
          getStatus={vi.fn()}
          triggerRender={triggerSpy}
          getPageUrl={(p) => `/pages/${p}`}
        />,
      )
      expect(await screen.findByTestId('word-canvas-viewer')).toBeVisible()
      expect(screen.getByTestId('office-engine-badge')).toHaveTextContent(/Browser Canvas/i)
      expect(triggerSpy).not.toHaveBeenCalled()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('Client-first mode routes Word, Excel, and PowerPoint directly to @silurus/ooxml canvas viewers with zero server render calls', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = true
    cfg.preview.officeClientPrefer = true
    cfg.preview.officeServerRenderEnabled = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    const fetchSpy = vi.fn().mockImplementation(async () =>
      new Response(new Uint8Array([80, 75, 3, 4, 1, 2, 3, 4]), {
        status: 200,
        headers: { 'Content-Type': 'application/octet-stream' },
      }),
    )
    vi.stubGlobal('fetch', fetchSpy)

    try {
      const triggerSpy = vi.fn()
      const loadMetaSpy = vi.fn()

      // Excel -> ExcelCanvasViewer
      const { unmount: unmountXlsx } = render(
        <OfficeDocumentViewer
          filename="Finance.xlsx"
          sizeBytes={1024}
          canDownload={true}
          watermarkEnabled={false}
          rawStreamUrl="/api/v1/blobs/finance.xlsx"
          getStatus={vi.fn()}
          triggerRender={triggerSpy}
          getPageUrl={(p) => `/pages/${p}`}
          loadSpreadsheetMeta={loadMetaSpy}
          loadSpreadsheetRows={vi.fn()}
        />,
      )
      expect(await screen.findByTestId('excel-canvas-viewer')).toBeVisible()
      expect(screen.getByTestId('office-engine-badge')).toHaveTextContent(/Browser Canvas/i)
      expect(triggerSpy).not.toHaveBeenCalled()
      expect(loadMetaSpy).not.toHaveBeenCalled()
      unmountXlsx()

      // PowerPoint -> SlideCanvasViewer
      const { unmount: unmountPptx } = render(
        <OfficeDocumentViewer
          filename="Pitch.pptx"
          sizeBytes={2048}
          canDownload={true}
          watermarkEnabled={false}
          rawStreamUrl="/api/v1/blobs/pitch.pptx"
          getStatus={vi.fn()}
          triggerRender={triggerSpy}
          getPageUrl={(p) => `/pages/${p}`}
        />,
      )
      expect(await screen.findByTestId('slide-canvas-viewer')).toBeVisible()
      expect(triggerSpy).not.toHaveBeenCalled()
      unmountPptx()

      // Oversized file in client-only mode renders clean oversized card instead of downloading
      const { unmount: unmountLarge } = render(
        <OfficeDocumentViewer
          filename="Huge.docx"
          sizeBytes={50 * 1024 * 1024}
          canDownload={true}
          watermarkEnabled={false}
          rawStreamUrl="/api/v1/blobs/huge.docx"
          getStatus={vi.fn()}
          triggerRender={triggerSpy}
          getPageUrl={(p) => `/pages/${p}`}
        />,
      )
      expect(await screen.findByTestId('office-client-oversized')).toBeVisible()
      expect(triggerSpy).not.toHaveBeenCalled()
      unmountLarge()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('Enforces DLP server_always watermark parity, bounded streaming fetch abort, and DOM sanitization', async () => {
    // 1. server_always watermark delivery blocks client-native even in always_with_overlay mode
    const blocked = getClientNativeOfficeEligibility({
      mode: 'always_with_overlay',
      watermarkDeliveryMode: 'server_always',
      maxFileMb: 25,
      canDownload: true,
      watermarkEnabled: true,
      rawStreamUrl: '/api/v1/blobs/raw',
      sizeBytes: 1024,
    })
    expect(blocked.eligible).toBe(false)
    expect(blocked.reason).toBe('dlp_restricted')

    // 2. Bounded streaming fetch aborts when Content-Length exceeds maxBytes
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(new Uint8Array(32), {
          status: 200,
          headers: { 'Content-Length': '99999999' },
        }),
      ),
    )
    try {
      await expect(fetchBoundedArrayBuffer('/api/v1/blobs/huge', 1024)).rejects.toBeInstanceOf(
        ClientPreviewSizeError,
      )
    } finally {
      vi.unstubAllGlobals()
    }

    // 3. DOM sanitization removes <script>, <iframe>, on* handlers, and javascript: links
    const container = document.createElement('div')
    container.innerHTML = `
      <p onclick="alert(1)">Hello</p>
      <script>window.__evil = 1</script>
      <iframe src="https://evil.example"></iframe>
      <a href="javascript:alert(2)">Bad</a>
      <a href="https://kanri.example/docs">Good</a>
    `
    sanitizeRenderedOfficeDom(container)
    expect(container.querySelector('script')).toBeNull()
    expect(container.querySelector('iframe')).toBeNull()
    expect(container.querySelector('p')?.getAttribute('onclick')).toBeNull()
    const links = container.querySelectorAll('a')
    expect(links[0]?.getAttribute('href')).toBeNull()
    expect(links[1]?.getAttribute('href')).toBe('https://kanri.example/docs')
    expect(links[1]?.getAttribute('rel')).toBe('noopener noreferrer')
  })
})
