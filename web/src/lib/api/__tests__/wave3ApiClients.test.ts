import * as approvalsAPI from '@/lib/api/approvals'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import { KanriApiError } from '@/lib/api/client'
import { isLegalHoldError, isWormProtectedError, mapApiError } from '@/lib/api/errors'
import * as linksAPI from '@/lib/api/links'
import * as nodesAPI from '@/lib/api/nodes'
import * as retentionAPI from '@/lib/api/retention'
import * as sharesAPI from '@/lib/api/shares'
import * as templatesAPI from '@/lib/api/templates'
import * as trashAPI from '@/lib/api/trash'
import '@/lib/i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function mockJsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('Wave 3 & 5 API clients and search facet serialization', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock)
    fetchMock.mockReset()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('calls exact batch operation, trash batch, and ZIP archive endpoints', async () => {
    fetchMock.mockImplementation(async () =>
      mockJsonResponse({ spaceId: 'sp1', revisionNo: 4, processed: 2, nodeIds: ['n1', 'n2'], failures: [] }),
    )

    await nodesAPI.batchMoveNodes('sp1', { nodeIds: ['n1', 'n2'], moveToRoot: true })
    await nodesAPI.batchCopyNodes('sp1', { nodeIds: ['n1'], targetParentId: 'f2' })
    await nodesAPI.batchDeleteNodes('sp1', ['n1', 'n2'])
    await nodesAPI.batchUpdateTags('sp1', { nodeIds: ['n1'], addTags: ['v1'], removeTags: ['old'] })
    await trashAPI.batchRestoreTrash('sp1', ['n1'])
    await trashAPI.batchPurgeTrash('sp1', ['n2'])

    const urls = fetchMock.mock.calls.map(([u]) => String(u))
    expect(urls).toEqual([
      '/api/v1/spaces/sp1/nodes/batch/move',
      '/api/v1/spaces/sp1/nodes/batch/copy',
      '/api/v1/spaces/sp1/nodes/batch/delete',
      '/api/v1/spaces/sp1/nodes/batch/tags',
      '/api/v1/spaces/sp1/trash/batch/restore',
      '/api/v1/spaces/sp1/trash/batch/purge',
    ])

    fetchMock.mockResolvedValueOnce(
      mockJsonResponse({
        spaceId: 'sp1',
        downloadUrl: '/api/v1/spaces/sp1/archives/zip/tok123',
        archiveName: 'docs.zip',
        estimatedFiles: 5,
        estimatedBytes: 1024,
        skippedCount: 1,
        expiresAt: '2026-12-12T00:00:00Z',
      }),
    )
    const zipSess = await nodesAPI.createZipArchiveSession('sp1', { nodeIds: ['n1'] })
    expect(zipSess.skippedCount).toBe(1)
    expect(zipSess.downloadUrl).toContain('/archives/zip/tok123')

    expect(sharesAPI.getShareArchiveZipUrl('share-tok')).toBe(
      '/api/v1/shares/share-tok/archive.zip',
    )
    expect(sharesAPI.getShareArchiveZipUrl('share-tok', 's3cr3t')).toBe(
      '/api/v1/shares/share-tok/archive.zip?password=s3cr3t',
    )
  })

  it('calls approval endpoints including multi-stage submit, diff, and delegate', async () => {
    fetchMock.mockImplementation(async () => mockJsonResponse({ requestId: 'req1', status: 'pending' }))

    await approvalsAPI.listMyApprovals({ role: 'pending_my_review', status: 'pending', page: 2 })
    await approvalsAPI.listSpaceApprovals('sp1', { status: 'approved' })
    await approvalsAPI.submitDocumentApproval('sp1', {
      nodeId: 'n1',
      content: '# New',
      stages: [{ name: 'Peer Review', reviewerAccountIds: ['u2'], requiredApprovals: 1, slaHours: 24 }],
    })
    await approvalsAPI.getDocumentApproval('sp1', 'req1')
    await approvalsAPI.diffDocumentApproval('sp1', 'req1')
    await approvalsAPI.approveDocumentApproval('sp1', 'req1', 'LGTM')
    await approvalsAPI.rejectDocumentApproval('sp1', 'req1', 'Needs fixes')
    await approvalsAPI.withdrawDocumentApproval('sp1', 'req1')
    await approvalsAPI.delegateDocumentApproval('sp1', 'req1', {
      toAccountId: 'u3',
      reason: 'OOO',
    })

    const calls = fetchMock.mock.calls.map(([u, init]) => `${init?.method || 'GET'} ${String(u)}`)
    expect(calls[0]).toContain('GET /api/v1/me/approvals?')
    expect(calls[0]).toContain('role=pending_my_review')
    expect(calls[1]).toContain('GET /api/v1/spaces/sp1/approvals?')
    expect(calls[2]).toBe('POST /api/v1/spaces/sp1/approvals')
    expect(calls[3]).toBe('GET /api/v1/spaces/sp1/approvals/req1')
    expect(calls[4]).toBe('GET /api/v1/spaces/sp1/approvals/req1/diff')
    expect(calls[5]).toBe('POST /api/v1/spaces/sp1/approvals/req1/approve')
    expect(calls[6]).toBe('POST /api/v1/spaces/sp1/approvals/req1/reject')
    expect(calls[7]).toBe('POST /api/v1/spaces/sp1/approvals/req1/withdraw')
    expect(calls[8]).toBe('POST /api/v1/spaces/sp1/approvals/req1/delegate')
  })

  it('calls links, templates, blueprints, reviews, property-schema, and retention endpoints', async () => {
    fetchMock.mockImplementation(async () => mockJsonResponse([]))

    await linksAPI.suggestInternalLinks({ q: 'runbook', spaceId: 'sp1', limit: 10 })
    await linksAPI.listNodeOutgoingLinks('sp1', 'n1')
    await linksAPI.listNodeBacklinks('sp1', 'n1')
    await templatesAPI.listSpaceTemplates('sp1')
    await templatesAPI.createNodeFromTemplate('sp1', { templateId: 't1', title: 'RFC' })
    await templatesAPI.listSpaceBlueprints()
    await nodesAPI.getSpacePropertySchema('sp1')
    await nodesAPI.markNodeReviewed('sp1', 'n1')
    await nodesAPI.listMyDueReviews(14)
    await retentionAPI.getSpaceRetentionStatus('sp1')

    const urls = fetchMock.mock.calls.map(([u]) => String(u))
    expect(urls[0]).toContain('/api/v1/links/suggest?q=runbook&spaceId=sp1&limit=10')
    expect(urls[1]).toBe('/api/v1/spaces/sp1/nodes/n1/links')
    expect(urls[2]).toBe('/api/v1/spaces/sp1/nodes/n1/backlinks')
    expect(urls[3]).toBe('/api/v1/spaces/sp1/templates')
    expect(urls[4]).toBe('/api/v1/spaces/sp1/nodes/from-template')
    expect(urls[5]).toBe('/api/v1/space-blueprints')
    expect(urls[6]).toBe('/api/v1/spaces/sp1/property-schema')
    expect(urls[7]).toBe('/api/v1/spaces/sp1/nodes/n1/review')
    expect(urls[8]).toBe('/api/v1/me/reviews-due?days=14')
    expect(urls[9]).toBe('/api/v1/spaces/sp1/retention/status')
  })

  it('renders template variables accurately for live preview', () => {
    const out = templatesAPI.renderTemplatePreview(
      '# {{title}}\nDate: {{date}}\nBy: {{author}} in {{space}}',
      { title: 'Postmortem', date: '2026-12-11', author: 'Alice', space: 'Engineering' },
    )
    expect(out).toBe('# Postmortem\nDate: 2026-12-11\nBy: Alice in Engineering')
  })

  it('serializes search facet parameters including repeated property filters', async () => {
    const queryObj = bookmarksAPI.buildSearchQueryParams({
      q: 'policy',
      mimePrefix: 'text/markdown',
      minBytes: 1024,
      maxBytes: 8192,
      lifecycleStatus: 'published',
      ownerAccountId: 'acct-1',
      reviewDueBefore: '2026-12-31T00:00:00Z',
      tags: ['sec', 'soc2'],
      prop: ['dept=security', 'tier=p0'],
    })
    expect(queryObj).toMatchObject({
      q: 'policy',
      mimePrefix: 'text/markdown',
      minBytes: 1024,
      maxBytes: 8192,
      lifecycleStatus: 'published',
      ownerAccountId: 'acct-1',
      reviewDueBefore: '2026-12-31T00:00:00Z',
      tags: 'sec,soc2',
      property: ['dept=security', 'tier=p0'],
    })

    expect(bookmarksAPI.hasActiveSearchFacets({ lifecycleStatus: 'published' })).toBe(true)
    expect(bookmarksAPI.hasActiveSearchFacets({ q: '   ' })).toBe(false)

    fetchMock.mockResolvedValueOnce(mockJsonResponse([]))
    await bookmarksAPI.searchLibraryNodes({
      lifecycleStatus: 'published',
      prop: ['dept=eng', 'env=prod'],
    })
    const calledUrl = String(fetchMock.mock.calls[0]?.[0])
    expect(calledUrl).toContain('lifecycleStatus=published')
    expect(calledUrl).toContain('property=dept%3Deng')
    expect(calledUrl).toContain('property=env%3Dprod')
  })

  it('maps legal hold, WORM, and self-approval error codes cleanly', () => {
    const holdErr = new KanriApiError(423, 'spaces.legal_hold_active', 'Legal hold')
    const wormErr = new KanriApiError(423, 'spaces.worm_protected', 'WORM')
    const selfErr = new KanriApiError(403, 'approvals.self_approval_denied', 'Self')

    expect(isLegalHoldError(holdErr)).toBe(true)
    expect(isWormProtectedError(wormErr)).toBe(true)
    expect(mapApiError(holdErr).code).toBe('spaces.legal_hold_active')
    expect(mapApiError(wormErr).code).toBe('spaces.worm_protected')
    expect(mapApiError(selfErr).code).toBe('approvals.self_approval_denied')
  })
})
