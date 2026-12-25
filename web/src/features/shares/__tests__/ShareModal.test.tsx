import { ShareModal } from '@/features/shares/ShareModal'
import * as sharesAPI from '@/lib/api/shares'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { SpaceNode } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/config', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/lib/config')>(),
  BASE_PATH: '/intranet',
}))

vi.mock('@/lib/api/shares', () => ({
  listSpaceShares: vi.fn(),
  createShareLink: vi.fn(),
  revokeShareLink: vi.fn(),
  getShareAttachmentCandidates: vi.fn(),
  updateShareAttachments: vi.fn(),
}))

const mockNode: SpaceNode = {
  nodeId: 'nd-1',
  spaceId: 'spc-1',
  ancestorIds: [],
  name: 'spec.md',
  kind: 'file',
  tags: [],
  createdAt: '2026-12-07T00:00:00Z',
  updatedAt: '2026-12-07T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'share'],
}

describe('ShareModal enum contract & policy gating', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(sharesAPI.getShareAttachmentCandidates).mockResolvedValue({ versionNo: 1, items: [] })
    vi.mocked(sharesAPI.listSpaceShares).mockResolvedValue([])
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
  })

  it('only grants the selected references from the saved version', async () => {
    vi.mocked(sharesAPI.getShareAttachmentCandidates).mockResolvedValue({
      versionNo: 7, items: [
        { nodeId: 'img', name: 'image.png', canDownload: true },
        { nodeId: 'pdf', name: 'private.pdf', canDownload: false },
      ],
    })
    vi.mocked(sharesAPI.createShareLink).mockResolvedValue({ shareId: 's' } as Awaited<ReturnType<typeof sharesAPI.createShareLink>>)
    render(<ShareModal open spaceId="spc-1" node={mockNode} onClose={() => {}} />)
    const checkbox = await screen.findByRole('checkbox', { name: 'image.png' })
    expect(checkbox).not.toBeChecked()
    fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: /生成链接|Create Link/i }))
    await waitFor(() => expect(sharesAPI.createShareLink).toHaveBeenCalledWith('spc-1',
      expect.objectContaining({ documentVersionNo: 7, attachmentNodeIds: ['img'] })))
  })

  it('never renders legacy invalid share enum values in select options', async () => {
    render(<ShareModal open={true} spaceId="spc-1" node={mockNode} onClose={() => {}} />)
    await screen.findAllByRole('combobox')
    const optionValues = screen
      .getAllByRole('option')
      .map((el) => (el as HTMLOptionElement).value)
    expect(optionValues).not.toContain('preview_download')
    expect(optionValues).not.toContain('authenticated')
    expect(optionValues).toEqual(
      expect.arrayContaining(['preview_only', 'preview_and_download', 'internal', 'public']),
    )
  })

  it.each([
    ['preview_only', 'internal'],
    ['preview_only', 'public'],
    ['preview_and_download', 'internal'],
    ['preview_and_download', 'public'],
  ] as const)(
    'submits canonical backend enum values for mode=%s and scope=%s',
    async (mode, accessScope) => {
      vi.mocked(sharesAPI.createShareLink).mockResolvedValue({
        shareId: 'shr-1',
        token: 'ks_demo_token',
        spaceId: 'spc-1',
        nodeId: 'nd-1',
        mode,
        accessScope,
        hasPassword: false,
        viewCount: 0,
      })

      render(<ShareModal open={true} spaceId="spc-1" node={mockNode} onClose={() => {}} />)

      const selects = await screen.findAllByRole('combobox')
      fireEvent.change(selects[0], { target: { value: mode } })
      fireEvent.change(selects[1], { target: { value: accessScope } })

      const submitBtn = screen.getByRole('button', { name: /生成链接|Create Link/i })
      fireEvent.click(submitBtn)

      await waitFor(() => {
        expect(sharesAPI.createShareLink).toHaveBeenCalledWith('spc-1', {
          nodeId: 'nd-1',
          mode,
          accessScope,
          password: undefined,
          maxViews: undefined,
          expiresAt: expect.any(String),
        })
      })
    },
  )

  it('uses the configured public base and a custom default lifetime', async () => {
    const config = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    config.publicBaseUrl = 'https://example.test/library/'
    config.portal.shareDefaultExpiryDays = 14
    useSiteConfigStore.setState({ config })
    vi.mocked(sharesAPI.createShareLink).mockResolvedValue({
      shareId: 's', token: 'link', spaceId: 'spc-1', nodeId: mockNode.nodeId,
      mode: 'preview_only', accessScope: 'internal', viewCount: 0, hasPassword: false,
    })
    render(<ShareModal open spaceId="spc-1" node={mockNode} onClose={() => {}} />)
    expect((await screen.findAllByRole('combobox'))[2]).toHaveValue('14')
    fireEvent.click(screen.getByRole('button', { name: /生成链接|Create Link/i }))
    const current = await screen.findByDisplayValue(window.location.origin + '/intranet/share/link')
    const canonical = screen.getByDisplayValue('https://example.test/library/share/link')
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: { writeText } } }))
    try {
      const copyButtons = screen.getAllByRole('button', { name: /Copy link|复制链接/i })
      expect(copyButtons).toHaveLength(2)
      fireEvent.click(copyButtons[0])
      expect(writeText).toHaveBeenLastCalledWith((current as HTMLInputElement).value)
      fireEvent.click(copyButtons[1])
      expect(writeText).toHaveBeenLastCalledWith((canonical as HTMLInputElement).value)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('hides public share scope when siteConfig.portal.allowPublicShares is false', async () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.portal.allowPublicShares = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    render(<ShareModal open={true} spaceId="spc-1" node={mockNode} onClose={() => {}} />)
    await screen.findAllByRole('combobox')
    const optionValues = screen
      .getAllByRole('option')
      .map((el) => (el as HTMLOptionElement).value)
    expect(optionValues).toContain('internal')
    expect(optionValues).not.toContain('public')
  })

  it('hides preview_and_download when user lacks download capability on the node', async () => {
    const previewOnlyNode: SpaceNode = {
      ...mockNode,
      effectiveCapabilities: ['browse', 'preview', 'share'],
    }
    render(<ShareModal open={true} spaceId="spc-1" node={previewOnlyNode} onClose={() => {}} />)
    await screen.findAllByRole('combobox')
    const optionValues = screen
      .getAllByRole('option')
      .map((el) => (el as HTMLOptionElement).value)
    expect(optionValues).toContain('preview_only')
    expect(optionValues).not.toContain('preview_and_download')
  })

  it('submits undefined expiresAt when never expiry is selected', async () => {
    vi.mocked(sharesAPI.createShareLink).mockResolvedValue({
      shareId: 'shr-2',
      token: 'ks_demo_token_2',
      spaceId: 'spc-1',
      nodeId: 'nd-1',
      mode: 'preview_only',
      accessScope: 'internal',
      hasPassword: false,
      viewCount: 0,
    })

    render(<ShareModal open={true} spaceId="spc-1" node={mockNode} onClose={() => {}} />)
    const selects = await screen.findAllByRole('combobox')
    // Third select is expiry selector
    fireEvent.change(selects[2], { target: { value: 'never' } })

    const submitBtn = screen.getByRole('button', { name: /生成链接|Create Link/i })
    fireEvent.click(submitBtn)

    await waitFor(() => {
      expect(sharesAPI.createShareLink).toHaveBeenCalledWith('spc-1', {
        nodeId: 'nd-1',
        mode: 'preview_only',
        accessScope: 'internal',
        password: undefined,
        maxViews: undefined,
        expiresAt: undefined,
      })
    })
  })
})
