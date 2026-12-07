import { ShareModal } from '@/features/shares/ShareModal'
import * as sharesAPI from '@/lib/api/shares'
import type { SpaceNode } from '@/lib/api/types'
import '@/lib/i18n'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/shares', () => ({
  listSpaceShares: vi.fn(),
  createShareLink: vi.fn(),
  revokeShareLink: vi.fn(),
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

describe('ShareModal enum contract', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(sharesAPI.listSpaceShares).mockResolvedValue([])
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
  ] as const)('submits canonical backend enum values for mode=%s and scope=%s', async (mode, accessScope) => {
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
      })
    })
  })
})
