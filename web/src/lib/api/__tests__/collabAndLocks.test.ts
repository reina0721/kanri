import * as collabAPI from '@/lib/api/collab'
import * as locksAPI from '@/lib/api/locks'
import type { CollabArchiveRequest, CollabSessionContract, NodeLock } from '@kanri/contracts-sdk'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function mockJsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('Multimodal collab engine API client & binary checkout lock client contracts', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock)
    fetchMock.mockReset()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends OpenAPI { modality } on createCollabSession and maps legacy { mode } onto { modality }', async () => {
    const pageSession: CollabSessionContract = {
      spaceId: 'sp-1',
      nodeId: 'nd-doc',
      modality: 'page',
      docField: 'blocks',
      ticket: 'tkt-page-1',
      expiresAt: '2026-12-25T10:00:00Z',
      participants: 2,
      readOnly: false,
      offlineCacheAllow: true,
      baseVersionNo: 7,
      wsPath: '/api/v1/spaces/sp-1/nodes/nd-doc/collab/ws?ticket=tkt-page-1',
    }
    const codeSession: CollabSessionContract = {
      spaceId: 'sp-1',
      nodeId: 'nd-code',
      modality: 'code',
      docField: 'codemirror',
      ticket: 'tkt-code-1',
      expiresAt: '2026-12-25T10:00:00Z',
      participants: 1,
      readOnly: false,
      offlineCacheAllow: false,
      baseVersionNo: 3,
      wsPath: '/api/v1/spaces/sp-1/nodes/nd-code/collab/ws?ticket=tkt-code-1',
    }

    fetchMock
      .mockResolvedValueOnce(mockJsonResponse(pageSession, 201))
      .mockResolvedValueOnce(mockJsonResponse(codeSession, 201))
      .mockResolvedValueOnce(mockJsonResponse(pageSession, 201))
      .mockResolvedValueOnce(mockJsonResponse(pageSession, 201))

    // 1. Canonical OpenAPI { modality }
    const s1 = await collabAPI.createCollabSession('sp-1', 'nd-doc', { modality: 'page' })
    expect(s1.modality).toBe('page')
    expect(s1.docField).toBe('blocks')
    expect(s1.offlineCacheAllow).toBe(true)
    expect(s1.baseVersionNo).toBe(7)
    expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))).toEqual({ modality: 'page' })

    // 2. Legacy { mode } option MUST serialize on the wire as { modality }, never { mode }
    const s2 = await collabAPI.createCollabSession('sp-1', 'nd-code', { mode: 'code' })
    expect(s2.modality).toBe('code')
    expect(s2.docField).toBe('codemirror')
    const legacyWire = JSON.parse(String(fetchMock.mock.calls[1]?.[1]?.body)) as Record<string, unknown>
    expect(legacyWire).toEqual({ modality: 'code' })
    expect('mode' in legacyWire).toBe(false)

    // 3. Explicit modality takes precedence over legacy mode
    await collabAPI.createCollabSession('sp-1', 'nd-doc', { modality: 'page', mode: 'code' })
    expect(JSON.parse(String(fetchMock.mock.calls[2]?.[1]?.body))).toEqual({ modality: 'page' })

    // 4. Omitted options sends no request body so backend infers modality from file metadata
    await collabAPI.createCollabSession('sp-1', 'nd-doc')
    expect(fetchMock.mock.calls[3]?.[1]?.body).toBeUndefined()
  })

  it('resolves server-authoritative Yjs doc fields across all four modalities', () => {
    expect(collabAPI.COLLAB_DOC_FIELDS).toEqual({
      page: 'blocks',
      canvas: 'canvas',
      sheet: 'sheets',
      code: 'codemirror',
    })
    expect(collabAPI.COLLAB_PAGE_META_FIELD).toBe('pageMeta')
    expect(collabAPI.COLLAB_ANNOTATIONS_FIELD).toBe('annotations')

    expect(collabAPI.resolveCollabDocField({ modality: 'page', docField: 'blocks' })).toBe('blocks')
    expect(collabAPI.resolveCollabDocField({ modality: 'code', docField: 'codemirror' })).toBe(
      'codemirror',
    )
    expect(collabAPI.resolveCollabDocField({ modality: 'canvas' })).toBe('canvas')
    expect(collabAPI.resolveCollabDocField({ modality: 'sheet' })).toBe('sheets')
    expect(collabAPI.resolveCollabDocField({}, 'code')).toBe('codemirror')
  })

  it('archiveCollab enforces server-authoritative CollabArchiveRequest and strips stray client content', async () => {
    fetchMock.mockResolvedValueOnce(
      mockJsonResponse({
        spaceId: 'sp-1',
        nodeId: 'nd-doc',
        versionNo: 8,
        revisionNo: 42,
        blobHash: 'a'.repeat(64),
        sizeBytes: 512,
        modality: 'page',
      }),
    )

    // Negative control: even if an untyped caller injects a legacy `content` field,
    // it must never be transmitted to the server-authoritative archive endpoint.
    const dirtyPayload = {
      changeNote: 'Quarterly sign-off',
      content: '# Untrusted client snapshot',
    } as CollabArchiveRequest

    const res = await collabAPI.archiveCollab('sp-1', 'nd-doc', dirtyPayload)
    expect(res.versionNo).toBe(8)
    expect(res.modality).toBe('page')

    const [url, init] = fetchMock.mock.calls[0] ?? []
    expect(String(url)).toBe('/api/v1/spaces/sp-1/nodes/nd-doc/collab/archive')
    expect(init?.method).toBe('POST')
    const sentBody = JSON.parse(String(init?.body)) as Record<string, unknown>
    expect(sentBody).toEqual({ changeNote: 'Quarterly sign-off' })
    expect('content' in sentBody).toBe(false)
  })

  it('getCollabPresence decodes OpenAPI { participants: CollabPeerPresence[] } and normalizes empty payloads', async () => {
    fetchMock
      .mockResolvedValueOnce(
        mockJsonResponse({
          participants: [
            {
              accountId: 'acc-alice',
              readOnly: false,
              connectedAt: 1735120000000,
              lastSeenAt: 1735120060000,
            },
            {
              accountId: 'acc-bob',
              readOnly: true,
              connectedAt: 1735120010000,
              lastSeenAt: 1735120055000,
            },
          ],
        }),
      )
      .mockResolvedValueOnce(mockJsonResponse({}))

    const presence = await collabAPI.getCollabPresence('sp-1', 'nd-doc')
    expect(presence.participants).toHaveLength(2)
    expect(presence.participants[0]).toEqual({
      accountId: 'acc-alice',
      readOnly: false,
      connectedAt: 1735120000000,
      lastSeenAt: 1735120060000,
    })
    expect(presence.participants[1]?.readOnly).toBe(true)

    const empty = await collabAPI.getCollabPresence('sp-1', 'nd-idle')
    expect(empty.participants).toEqual([])
  })

  it('builds WebSocket URLs cleanly from relative wsPath and baseOverride', () => {
    expect(
      collabAPI.buildCollabWsUrl('/api/v1/spaces/sp-1/nodes/nd-1/collab/ws?ticket=t1', 'https://docs.example.com/'),
    ).toBe('wss://docs.example.com/api/v1/spaces/sp-1/nodes/nd-1/collab/ws?ticket=t1')

    expect(
      collabAPI.buildCollabWsUrl('/api/v1/spaces/sp-1/nodes/nd-1/collab/ws?ticket=t2', 'http://127.0.0.1:8080'),
    ).toBe('ws://127.0.0.1:8080/api/v1/spaces/sp-1/nodes/nd-1/collab/ws?ticket=t2')
  })

  it('preserves active binary/file checkout lock routes independently of collab', async () => {
    const sampleLock: NodeLock = {
      spaceId: 'sp-1',
      nodeId: 'nd-bin',
      holderId: 'acc-me',
      kind: 'exclusive',
      reason: 'Editing design PSD',
      acquiredAt: '2026-12-25T09:00:00Z',
      renewedAt: '2026-12-25T09:00:00Z',
      expiresAt: '2026-12-25T09:30:00Z',
    }

    fetchMock
      .mockResolvedValueOnce(mockJsonResponse({ locks: [sampleLock] }))
      .mockResolvedValueOnce(mockJsonResponse({ locked: true, lock: sampleLock }))
      .mockResolvedValueOnce(mockJsonResponse(sampleLock))
      .mockResolvedValueOnce(mockJsonResponse(sampleLock))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))

    const list = await locksAPI.listSpaceLocks('sp-1')
    expect(list).toEqual([sampleLock])

    const status = await locksAPI.getNodeLock('sp-1', 'nd-bin')
    expect(status).toEqual({ locked: true, lock: sampleLock })

    const acquired = await locksAPI.acquireNodeLock('sp-1', 'nd-bin', {
      kind: 'exclusive',
      reason: 'Editing design PSD',
      ttlMinutes: 30,
    })
    expect(acquired.kind).toBe('exclusive')

    const renewed = await locksAPI.renewNodeLock('sp-1', 'nd-bin', 60)
    expect(renewed.nodeId).toBe('nd-bin')

    await locksAPI.releaseNodeLock('sp-1', 'nd-bin', true)

    const calls = fetchMock.mock.calls.map(([u, init]) => `${init?.method || 'GET'} ${String(u)}`)
    expect(calls).toEqual([
      'GET /api/v1/spaces/sp-1/locks',
      'GET /api/v1/spaces/sp-1/nodes/nd-bin/lock',
      'POST /api/v1/spaces/sp-1/nodes/nd-bin/lock',
      'PATCH /api/v1/spaces/sp-1/nodes/nd-bin/lock',
      'DELETE /api/v1/spaces/sp-1/nodes/nd-bin/lock?force=true',
    ])
  })
})
