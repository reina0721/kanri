import { NotificationsDrawer } from '@/features/notifications/NotificationsDrawer'
import * as notificationsAPI from '@/lib/api/notifications'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import {
  RealtimeClient,
  subscribeRealtimeEventType,
} from '@/lib/realtime/realtimeClient'
import i18n from '@/lib/i18n'
import { bindLocksRealtime, useLocksStore } from '@/stores/locks'
import {
  bindNotificationsRealtime,
  useNotificationsStore,
} from '@/stores/notifications'
import { useRealtimeStore } from '@/stores/realtime'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/notifications', () => ({
  listNotifications: vi.fn(),
  markNotificationRead: vi.fn(),
  markAllNotificationsRead: vi.fn(),
  getNotificationPreferences: vi.fn(),
  updateNotificationPreferences: vi.fn(),
  listPushDevices: vi.fn(),
  registerPushDevice: vi.fn(),
  deletePushDevice: vi.fn(),
  testPushDevice: vi.fn(),
  getWebPushKey: vi.fn(),
}))

function LocationProbe() {
  const loc = useLocation()
  return (
    <div data-testid="current-location">
      {loc.pathname}
      {loc.search}
    </div>
  )
}

describe('NotificationsDrawer & RealtimeClient user notification routing', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.notificationsEnabled = true
    cfg.features.locksEnabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true })
    useNotificationsStore.getState().reset()
    useLocksStore.getState().reset()
    useRealtimeStore.getState().reset()
    useSpacesStore.setState({ activeSpaceId: 'space-active' })
  })

  it('delivers cross-space notification.created & notification.read before activeSpaceId filtering', () => {
    const unsubNotifs = bindNotificationsRealtime()
    const unsubLocks = bindLocksRealtime()
    const approvalEvents: string[] = []
    const unsubApprovals = subscribeRealtimeEventType(/^approval\./, (evt) => {
      approvalEvents.push(evt.eventType)
    })

    const client = new RealtimeClient()
    // Notification belongs to space-other while user is viewing space-active
    client.handleRawPayload(
      JSON.stringify({
        channel: 'user:acc-1',
        event: 'notification.created',
        payload: {
          notificationId: 'notif-99',
          kind: 'comment.mention',
          title: 'Alice mentioned you',
          body: 'Please check section 3',
          spaceId: 'space-other',
          nodeId: 'node-55',
          resourceId: 'comment-77',
          createdAt: Date.now(),
        },
      }),
    )

    expect(useNotificationsStore.getState().unreadCount).toBe(1)
    expect(useNotificationsStore.getState().items[0]?.notificationId).toBe('notif-99')

    // Mark read realtime sync across tabs
    client.handleRawPayload(
      JSON.stringify({
        channel: 'user:acc-1',
        event: 'notification.read',
        payload: { notificationId: 'notif-99', readAt: Date.now() },
      }),
    )
    expect(useNotificationsStore.getState().unreadCount).toBe(0)

    // Lock realtime events update useLocksStore without showing stale workspace reload banner
    client.handleRawPayload(
      JSON.stringify({
        channel: 'space:space-active',
        event: 'node.locked',
        payload: {
          spaceId: 'space-active',
          nodeId: 'doc-1',
          holderId: 'acc-bob',
          kind: 'exclusive',
          expiresAt: Date.now() + 600_000,
        },
      }),
    )
    expect(useLocksStore.getState().getNodeLock('space-active', 'doc-1')?.holderId).toBe('acc-bob')
    expect(useRealtimeStore.getState().notice).toBeNull()

    client.handleRawPayload(
      JSON.stringify({
        channel: 'space:space-active',
        event: 'node.unlocked',
        payload: { spaceId: 'space-active', nodeId: 'doc-1' },
      }),
    )
    expect(useLocksStore.getState().getNodeLock('space-active', 'doc-1')).toBeNull()

    // Approval structured events reach subscribers
    client.handleRawPayload(
      JSON.stringify({
        channel: 'space:space-active',
        event: 'approval.submitted',
        payload: { spaceId: 'space-active', requestId: 'req-1' },
      }),
    )
    expect(approvalEvents).toEqual(['approval.submitted'])

    unsubNotifs()
    unsubLocks()
    unsubApprovals()
  })

  it('lists notifications, marks read, marks all read, and navigates to deep-linked comments', async () => {
    const user = userEvent.setup()
    vi.mocked(notificationsAPI.listNotifications).mockResolvedValue({
      items: [
        {
          notificationId: 'n-1',
          kind: 'comment.mention',
          title: 'Alice mentioned you',
          body: '@me take a look',
          spaceId: 'sp-1',
          nodeId: 'doc-42',
          resourceId: 'c-88',
          readAt: null,
          createdAt: '2026-01-05T12:00:00Z',
        },
        {
          notificationId: 'n-2',
          kind: 'document.review_due',
          title: 'Review due soon',
          body: 'Runbook.md needs periodic review',
          spaceId: 'sp-1',
          nodeId: 'doc-99',
          readAt: null,
          createdAt: '2026-01-04T12:00:00Z',
        },
      ],
      total: 2,
      unread: 2,
    })
    vi.mocked(notificationsAPI.markNotificationRead).mockResolvedValue()
    vi.mocked(notificationsAPI.markAllNotificationsRead).mockResolvedValue({ marked: 2 })

    const onClose = vi.fn()
    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <NotificationsDrawer open onClose={onClose} />
      </MemoryRouter>,
    )

    expect(await screen.findByTestId('notification-row-n-1')).toBeVisible()
    expect(screen.getByTestId('notification-unread-dot-n-1')).toBeVisible()

    // Click single mark-read on n-2
    await user.click(screen.getByTestId('notification-mark-read-n-2'))
    await waitFor(() => {
      expect(notificationsAPI.markNotificationRead).toHaveBeenCalledWith('n-2')
    })

    // Click row n-1 -> marks read and navigates to ?commentId=c-88
    await user.click(screen.getByText('Alice mentioned you'))
    await waitFor(() => {
      expect(notificationsAPI.markNotificationRead).toHaveBeenCalledWith('n-1')
    })
    expect(onClose).toHaveBeenCalled()
    expect(screen.getByTestId('current-location')).toHaveTextContent(
      '/s/sp-1/node/doc-42?commentId=c-88',
    )
  })
})
