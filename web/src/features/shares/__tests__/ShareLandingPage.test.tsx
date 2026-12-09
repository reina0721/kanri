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

vi.mock('@/lib/api/shares', () => ({
  peekShareLink: vi.fn(),
  accessShareLink: vi.fn(),
  listShareTree: vi.fn(),
  accessShareNode: vi.fn(),
}))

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

  it('shows password unlock screen cleanly without an initial error when hasPassword is true', async () => {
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
      expect(sharesAPI.accessShareLink).toHaveBeenCalledWith('tok-123', '1234')
      expect(screen.getByTestId('mock-pdf-viewer')).toBeInTheDocument()
    })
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
    fireEvent.click(childBtn)

    await waitFor(() => {
      expect(sharesAPI.accessShareNode).toHaveBeenCalledWith('tok-folder', 'nd-child-1', undefined)
      expect(screen.getByTestId('mock-pdf-viewer')).toBeInTheDocument()
    })
  })
})
