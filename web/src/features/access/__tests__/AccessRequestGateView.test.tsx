import { AccessRequestGateView } from '@/features/access/AccessRequestGateView'
import * as accessRequestsAPI from '@/lib/api/accessRequests'
import '@/lib/i18n'
import { dispatchRealtimeEvent } from '@/stores/realtime'
import { useSessionStore } from '@/stores/session'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/accessRequests', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/accessRequests')>()
  return {
    ...actual,
    probeAccessRequestTarget: vi.fn(),
    createAccessRequest: vi.fn(),
    remindAccessRequest: vi.fn(),
  }
})

describe('AccessRequestGateView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useSessionStore.setState({
      profile: {
        accountId: 'acc-guest',
        uid: 42,
        username: 'guest',
        nickname: 'Guest User',
        email: 'guest@example.com',
        roles: ['member'],
      } as never,
    })
  })

  it('probes target, submits request, allows reminder, and auto-unlocks on realtime approval', async () => {
    vi.mocked(accessRequestsAPI.probeAccessRequestTarget).mockResolvedValue({
      spaceId: 'sp1',
      spaceName: 'Product Wiki',
      targetKind: 'node',
      targetId: 'nd1',
      targetName: 'Roadmap.md',
      targetNodeKind: 'file',
      currentCapabilities: [],
      hasPreviewAccess: false,
      hasEditAccess: false,
      canRequest: true,
      approverCount: 2,
    })
    vi.mocked(accessRequestsAPI.createAccessRequest).mockResolvedValue({
      requestId: 'ar_1',
      spaceId: 'sp1',
      spaceName: 'Product Wiki',
      targetKind: 'node',
      targetId: 'nd1',
      targetName: 'Roadmap.md',
      requesterAccountId: 'acc-guest',
      requestedTier: 'editor',
      reason: 'Need to collaborate',
      status: 'pending',
      approverAccountIds: ['mgr1', 'owner1'],
      remindCount: 0,
      createdAt: '2026-12-24T12:00:00Z',
      updatedAt: '2026-12-24T12:00:00Z',
    })
    vi.mocked(accessRequestsAPI.remindAccessRequest).mockResolvedValue({
      requestId: 'ar_1',
      spaceId: 'sp1',
      targetKind: 'node',
      targetId: 'nd1',
      requesterAccountId: 'acc-guest',
      requestedTier: 'editor',
      status: 'pending',
      approverAccountIds: ['mgr1', 'owner1'],
      remindCount: 1,
      createdAt: '2026-12-24T12:00:00Z',
      updatedAt: '2026-12-24T12:01:00Z',
    })

    const onGranted = vi.fn()
    render(
      <MemoryRouter>
        <AccessRequestGateView spaceId="sp1" nodeId="nd1" onAccessGranted={onGranted} />
      </MemoryRouter>,
    )

    expect(await screen.findByTestId('access-request-gate')).toBeVisible()
    fireEvent.click(screen.getByTestId('access-tier-editor'))
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Need to collaborate' } })
    fireEvent.click(screen.getByTestId('access-request-submit-btn'))

    expect(await screen.findByTestId('access-request-pending-card')).toBeVisible()
    expect(accessRequestsAPI.createAccessRequest).toHaveBeenCalledWith({
      spaceId: 'sp1',
      nodeId: 'nd1',
      requestedTier: 'editor',
      reason: 'Need to collaborate',
    })

    fireEvent.click(screen.getByTestId('access-request-remind-btn'))
    await waitFor(() => expect(accessRequestsAPI.remindAccessRequest).toHaveBeenCalledWith('ar_1'))

    // Realtime approval event triggers automatic unlock without page reload
    dispatchRealtimeEvent({
      eventType: 'access_request.approved',
      spaceId: 'sp1',
      nodeId: 'nd1',
      data: { requestId: 'ar_1' },
      receivedAt: Date.now(),
    })
    await waitFor(() => expect(onGranted).toHaveBeenCalledTimes(1))
  })
})
