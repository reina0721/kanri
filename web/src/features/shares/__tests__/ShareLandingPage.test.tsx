import ShareLandingPage from '@/features/shares/ShareLandingPage'
import * as sharesAPI from '@/lib/api/shares'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/features/preview/PdfCanvasViewer', () => ({
  PdfCanvasViewer: ({ title }: { title?: string }) => (
    <div data-testid="mock-pdf-viewer">{title}</div>
  ),
}))

vi.mock('@/lib/api/shares', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/shares')>()
  return {
    ...actual,
    peekShareLink: vi.fn(),
    accessShareLink: vi.fn(),
    listShareTree: vi.fn(),
    accessShareNode: vi.fn(),
    getSharePreviewStatus: vi.fn(),
    triggerSharePreviewRender: vi.fn(),
    getShareSpreadsheetMeta: vi.fn(),
    getShareSpreadsheetRows: vi.fn(),
    getShareSlidesMeta: vi.fn(),
  }
})

function renderShareRoute(token = 'tok-123') {
  return render(
    <MemoryRouter initialEntries={[`/share/${token}`]}>
      <Routes>
        <Route path="/share/:token" element={<ShareLandingPage />} />
        <Route path="/login" element={<div data-testid="login-route">Login</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('ShareLandingPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
  })

  it('applies public branding even when a share has expired', async () => {
    const config = { ...DEFAULT_PUBLIC_SITE_CONFIG, siteName: 'Library A', logoUrl: '/brand.svg', customFooterText: 'Member services', supportEmail: 'member@example.test' }
    useSiteConfigStore.setState({ config })
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shared', kind: 'file', name: 'Brief', mode: 'preview_only',
      accessScope: 'public', hasPassword: false, requiresAuth: false, expired: true,
    })
    renderShareRoute()
    expect(await screen.findByRole('heading', { name: /Library A/ })).toBeVisible()
    expect(screen.getByRole('presentation')).toHaveAttribute('src', config.logoUrl)
    expect(screen.getByText(config.customFooterText)).toBeVisible()
    expect(screen.getByRole('link', { name: config.supportEmail })).toHaveAttribute('href', 'mailto:' + config.supportEmail)
    expect(sharesAPI.accessShareLink).not.toHaveBeenCalled()
  })

  it('opens the authorized PDF preview for a password-protected secret.pdf', async () => {
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-1',
      kind: 'file',
      name: 'secret.pdf',
      mode: 'preview_only',
      accessScope: 'public',
      hasPassword: true,
      requiresAuth: false,
      expired: false,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue({
      shareId: 'shr-1',
      spaceId: 'spc-1',
      nodeId: 'nd-1',
      kind: 'file',
      name: 'secret.pdf',
      mimeType: 'application/pdf',
      previewKind: 'pdf',
      mode: 'preview_only',
      previewUrl: '/api/v1/blobs/preview/secret.pdf',
      watermarkEnabled: true,
      watermarkText: 'Guest Preview',
    })

    renderShareRoute()

    const pwdInput = await screen.findByPlaceholderText(/password|passcode|密码|提取码/i)
    expect(pwdInput).toBeInTheDocument()
    expect(sharesAPI.accessShareLink).not.toHaveBeenCalled()

    fireEvent.change(pwdInput, { target: { value: '1234' } })
    fireEvent.click(screen.getByRole('button', { name: /Open|Unlock|查看|解锁/i }))

    await waitFor(() => {
      expect(sharesAPI.accessShareLink).toHaveBeenCalledWith('tok-123', '1234', expect.stringMatching(/^[a-f0-9]{32}$/))
      expect(screen.getByTestId('mock-pdf-viewer')).toBeInTheDocument()
    })
  })

  it('opens the dedicated read-only Office preview for a password-protected sheet.xlsx under WatermarkShield', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-xls',
      kind: 'file',
      name: 'sheet.xlsx',
      mode: 'preview_only',
      accessScope: 'public',
      hasPassword: true,
      requiresAuth: false,
      expired: false,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue({
      shareId: 'shr-xls',
      spaceId: 'spc-1',
      nodeId: 'nd-xls',
      kind: 'file',
      name: 'sheet.xlsx',
      mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      previewKind: 'office',
      mode: 'preview_only',
      previewUrl: '/api/v1/blobs/preview/sheet.xlsx',
      watermarkEnabled: true,
      watermarkText: 'Guest Preview',
    })
    vi.mocked(sharesAPI.getShareSpreadsheetMeta).mockResolvedValue({
      format: 'xlsx',
      totalSheets: 1,
      sheets: [{ index: 0, name: 'Revenue', rowCount: 1, colCount: 2, frozen: { rows: 0, cols: 0 } }],
    })
    vi.mocked(sharesAPI.getShareSpreadsheetRows).mockResolvedValue({
      sheetIndex: 0,
      sheetName: 'Revenue',
      offset: 0,
      limit: 200,
      totalRows: 1,
      matchedRows: 1,
      colCount: 2,
      hasMore: false,
      rows: [{ rowNumber: 1, cells: [{ col: 0, value: 'Q4' }, { col: 1, value: '100' }] }],
    })

    renderShareRoute()

    const pwdInput = await screen.findByPlaceholderText(/password|passcode|密码|提取码/i)
    fireEvent.change(pwdInput, { target: { value: '1234' } })
    fireEvent.click(screen.getByRole('button', { name: /Open|Unlock|查看|解锁/i }))

    await waitFor(() => {
      expect(sharesAPI.accessShareLink).toHaveBeenCalledWith('tok-123', '1234', expect.stringMatching(/^[a-f0-9]{32}$/))
      expect(screen.getByTestId('office-document-viewer')).toBeInTheDocument()
      expect(screen.getByTestId('spreadsheet-preview-viewer')).toBeInTheDocument()
    })
    expect(screen.getByTestId('watermark-shield')).toHaveAttribute('data-watermark-active', 'true')
    expect(sharesAPI.getShareSpreadsheetMeta).toHaveBeenCalledWith(
      'tok-123',
      expect.objectContaining({ password: '1234' }),
    )
  })

  it('offers a new opening only after the admitted visit ends', async () => {
    const file = {
      shareId: 'share', spaceId: 'space', nodeId: 'pdf', name: 'brief.pdf', kind: 'file' as const,
      mode: 'preview_only' as const, viewToken: 'visit', viewExpiresAt: new Date(0).toISOString(),
      previewUrl: '/api/v1/storage/preview/pdf', mimeType: 'application/pdf',
    }
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: file.shareId, name: file.name, kind: 'file', mode: 'preview_only', accessScope: 'public',
      hasPassword: false, requiresAuth: false, expired: false,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue(file)
    renderShareRoute()
    expect(await screen.findByRole('button', { name: /Reopen share|重新打开分享/i })).toBeVisible()
    expect(sharesAPI.accessShareLink).toHaveBeenCalledTimes(1)
  })

  it.each([403, 503])('retries a failed text preview after HTTP %i without opening a second visit', async (status) => {
    const file = {
      shareId: 'share', spaceId: 'space', nodeId: 'file', name: 'readme.md',
      mode: 'preview_only' as const, kind: 'file' as const, viewToken: 'visit',
      mimeType: 'text/markdown', previewUrl: '/api/v1/storage/preview/first',
    }
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: file.shareId, name: file.name, kind: 'file', mode: 'preview_only', accessScope: 'public',
      hasPassword: false, requiresAuth: false, expired: false,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue(file)
    vi.mocked(sharesAPI.accessShareNode).mockResolvedValue({ ...file, previewUrl: '/api/v1/storage/preview/renewed' })
    const fetcher = vi.fn().mockResolvedValueOnce(new Response('', { status })).mockResolvedValueOnce(new Response(''))
    vi.stubGlobal('fetch', fetcher)
    try {
      renderShareRoute()
      const error = await screen.findByRole('alert')
      expect(error.textContent).toMatch(status === 403 ? /denied|过期/i : /could not|加载失败/i)
      fireEvent.click(screen.getByRole('button', { name: /retry|重试/i }))
      expect(await screen.findByText(/This file is empty|此文件为空/i)).toBeVisible()
      expect(sharesAPI.accessShareLink).toHaveBeenCalledTimes(1)
      expect(sharesAPI.accessShareNode).toHaveBeenCalledTimes(status === 403 ? 1 : 0)
      expect(fetcher.mock.calls[1][0]).toBe(status === 403 ? '/api/v1/storage/preview/renewed' : file.previewUrl)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('prompts login cleanly when requiresAuth is true on internal shares', async () => {
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-2',
      kind: 'file',
      name: 'internal.md',
      mode: 'preview_only',
      accessScope: 'internal',
      hasPassword: false,
      requiresAuth: true,
      expired: false,
    })

    renderShareRoute()

    const loginBtn = await screen.findByRole('button', { name: /Sign In|登录/i })
    expect(loginBtn).toBeInTheDocument()
    expect(sharesAPI.accessShareLink).not.toHaveBeenCalled()
  })

  it('browses folder shares via listShareTree and previews child files', async () => {
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-folder',
      kind: 'folder',
      name: 'Design Pack',
      mode: 'preview_and_download',
      accessScope: 'public',
      hasPassword: false,
      requiresAuth: false,
      expired: false,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue({
      shareId: 'shr-folder',
      spaceId: 'spc-1',
      nodeId: 'fld-1',
      viewToken: 'admitted-view',
      kind: 'folder',
      name: 'Design Pack',
      mode: 'preview_and_download',
    })
    vi.mocked(sharesAPI.listShareTree).mockResolvedValue({
      items: [
        {
          nodeId: 'nd-child-1',
          name: 'brochure.pdf',
          kind: 'file',
          sizeBytes: 2048,
          mimeType: 'application/pdf',
          updatedAt: '2026-12-08T00:00:00Z',
        },
      ],
    })
    vi.mocked(sharesAPI.accessShareNode).mockResolvedValue({
      shareId: 'shr-folder',
      spaceId: 'spc-1',
      nodeId: 'nd-child-1',
      kind: 'file',
      name: 'brochure.pdf',
      mimeType: 'application/pdf',
      mode: 'preview_and_download',
      previewUrl: '/api/v1/blobs/preview/brochure.pdf',
    })

    renderShareRoute('tok-folder')

    const childBtn = await screen.findByText('brochure.pdf')
    expect(screen.getByTestId('share-download-zip-btn')).toHaveAttribute(
      'href',
      '/api/v1/shares/tok-folder/archive.zip',
    )
    fireEvent.click(childBtn)

    await waitFor(() => {
      expect(sharesAPI.accessShareNode).toHaveBeenCalledWith('tok-folder', 'nd-child-1', undefined, 'admitted-view')
      expect(screen.getByTestId('mock-pdf-viewer')).toBeInTheDocument()
    })
  })
})
