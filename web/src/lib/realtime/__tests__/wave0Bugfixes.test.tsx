import { RealtimeBanner } from '@/components/RealtimeBanner'
import WysiwygMarkdownEditor from '@/features/editor/WysiwygMarkdownEditor'
import { apiRequest } from '@/lib/api/client'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import i18n from '@/lib/i18n'
import { RealtimeClient } from '@/lib/realtime/realtimeClient'
import {
  clearLocalSpaceMutations,
  markLocalSpaceMutation,
  useRealtimeStore,
} from '@/stores/realtime'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

describe('Wave 0 live-testing bug regressions', () => {
  const originalFetch = globalThis.fetch

  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('zh-Hans')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.portal.realtimeAutoRefresh = false
    useSiteConfigStore.setState({ config: cfg, loaded: true })
    useRealtimeStore.getState().reset()
    clearLocalSpaceMutations()
    useSpacesStore.setState({ activeSpaceId: 'sp-1' })
    useSessionStore.setState({
      profile: {
        accountId: 'acc-self',
        username: 'alice',
        nickname: 'Alice',
        email: 'alice@example.com',
        role: 'member',
        status: 'active',
        permissions: [],
        mustChangePassword: false,
      } as never,
    })
  })

  afterEach(() => {
    globalThis.fetch = originalFetch
    window.history.replaceState({}, '', '/')
  })

  it('Bug 1: mounts tiptap-wiki-editor + prose classes and binds data-wysiwyg-canvas to inner editor wrapper', () => {
    const { container } = render(
      <WysiwygMarkdownEditor
        initialValue={'---\ntitle: 测试文档\n---\n\n# 标题\n\n| 列1 | 列2 |\n| --- | --- |\n| A | B |\n'}
        onChange={vi.fn()}
        spaceId="sp-1"
        nodeId="nd-1"
      />,
    )

    const editorEl = screen.getByTestId('wysiwyg-editor-content')
    expect(editorEl.className).toContain('tiptap-wiki-editor')
    expect(editorEl.className).toContain('prose')

    const canvas = container.querySelector('[data-wysiwyg-canvas="true"]')
    const frontmatterCard = container.querySelector('[data-testid="frontmatter-properties-card"]')
    expect(canvas).not.toBeNull()
    expect(canvas?.contains(editorEl)).toBe(true)
    if (frontmatterCard) {
      // Frontmatter card must sit OUTSIDE the overlay coordinate container so overlays have zero vertical drift
      expect(canvas?.contains(frontmatterCard)).toBe(false)
    }
  })

  it('Bug 2: retries transient 502 Bad Gateway once on GET, but never retries POST or caller-aborted requests', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response('Bad Gateway', { status: 502, statusText: 'Bad Gateway' }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ data: { content: '# Recovered' } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    globalThis.fetch = fetchMock

    const result = await apiRequest<{ content: string }>('/api/v1/spaces/sp-1/nodes/nd-1/content')
    expect(result.content).toBe('# Recovered')
    expect(fetchMock).toHaveBeenCalledTimes(2)

    // Non-idempotent POST must NOT retry on 502
    const postMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response('Bad Gateway', { status: 502, statusText: 'Bad Gateway' }))
    globalThis.fetch = postMock

    await expect(
      apiRequest('/api/v1/spaces/sp-1/files', { method: 'POST', body: { name: 'a.md' } }),
    ).rejects.toMatchObject({ status: 502 })
    expect(postMock).toHaveBeenCalledTimes(1)

    // Caller-aborted GET must NOT retry
    const abortCtrl = new AbortController()
    abortCtrl.abort()
    const abortMock = vi
      .fn<typeof fetch>()
      .mockRejectedValueOnce(new DOMException('Aborted', 'AbortError'))
    globalThis.fetch = abortMock
    await expect(
      apiRequest('/api/v1/spaces/sp-1/nodes/nd-2/content', { signal: abortCtrl.signal }),
    ).rejects.toThrow()
    expect(abortMock).toHaveBeenCalledTimes(1)
  })

  it('Bug 3: suppresses self-save realtime echo banner even while ?mode=edit is active, and distinguishes other-device self updates from colleague updates', () => {
    window.history.replaceState({}, '', '/s/sp-1/node/nd-csv?mode=edit')
    const client = new RealtimeClient()

    // 1. Self-save in THIS tab: markLocalSpaceMutation -> backend echoes space.updated before mode exits
    markLocalSpaceMutation('sp-1', 'nd-csv')
    client.handleRawPayload(
      JSON.stringify({
        channel: 'space:sp-1',
        event: 'space.updated',
        payload: {
          spaceId: 'sp-1',
          nodeId: 'nd-csv',
          headRevision: 4,
          actorAccountId: 'acc-self',
          source: 'web_edit',
        },
      }),
    )
    expect(useRealtimeStore.getState().notice).toBeNull()

    // 2. Same user updating from another device/tab (no local mutation marker in this tab)
    clearLocalSpaceMutations()
    client.handleRawPayload(
      JSON.stringify({
        channel: 'space:sp-1',
        event: 'space.updated',
        payload: {
          spaceId: 'sp-1',
          nodeId: 'nd-csv',
          headRevision: 5,
          actorAccountId: 'acc-self',
          source: 'desktop_sync',
        },
      }),
    )
    expect(useRealtimeStore.getState().notice?.selfActor).toBe(true)
    const { rerender } = render(<RealtimeBanner />)
    expect(screen.getByTestId('realtime-update-banner')).toHaveTextContent(
      '您在其他设备或标签页更新了此空间的内容。',
    )

    // 3. Another colleague updating the space still triggers colleague copy
    act(() => {
      client.handleRawPayload(
        JSON.stringify({
          channel: 'space:sp-1',
          event: 'space.updated',
          payload: {
            spaceId: 'sp-1',
            nodeId: 'nd-other',
            headRevision: 6,
            actorAccountId: 'acc-colleague',
            source: 'web_edit',
          },
        }),
      )
    })
    expect(useRealtimeStore.getState().notice?.selfActor).toBeUndefined()
    rerender(<RealtimeBanner />)
    expect(screen.getByTestId('realtime-update-banner')).toHaveTextContent(
      '资料空间已有同事更新了内容。',
    )
  })
})
