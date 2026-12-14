import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetBlockedDirectUploadOrigins, uploadBlobWithDedup } from '@/lib/api/storage'

function jsonResp(data: unknown, status = 200, extraHeaders?: Record<string, string>) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { 'Content-Type': 'application/json', ...(extraHeaders ?? {}) },
  })
}

describe('S3 upload relay, header normalization, and auto fallback (ISS-031)', () => {
  const origFetch = globalThis.fetch

  beforeEach(() => {
    resetBlockedDirectUploadOrigins()
  })

  afterEach(() => {
    globalThis.fetch = origFetch
    vi.restoreAllMocks()
  })

  it('deduplicates case-insensitive Content-Type headers when uploading to S3 direct grant', async () => {
    let capturedContentType: string | null = null
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: 'up-ct-1',
            mode: 'single',
            uploadGrant: {
              url: 'https://s3-cors.example.test/bucket/staging/up-ct-1',
              method: 'PUT',
              headers: { 'content-type': 'application/json' },
              expiresAt: '2026-12-12T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.startsWith('https://s3-cors.example.test/')) {
        const hdrs = new Headers(init?.headers)
        capturedContentType = hdrs.get('content-type')
        return new Response(null, { status: 200, headers: { ETag: '"ok"' } })
      }
      if (url.endsWith('/api/v1/storage/uploads/up-ct-1/complete')) {
        return jsonResp({ sha256: 'a'.repeat(64), sizeBytes: 12, mimeType: 'application/json' })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File(['{"ok":true}\n'], 'credentials.json', { type: 'application/json' })
    await uploadBlobWithDedup(file, { precomputedSha256: 'a'.repeat(64) })

    // Must NOT become "application/json, application/json" which breaks AWS SigV4.
    expect(capturedContentType).toBe('application/json')
  })

  it('auto-falls back to same-origin fallbackGrant on CORS TypeError and caches blocked origin', async () => {
    const calledUrls: string[] = []
    let uploadCounter = 0
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      calledUrls.push(url)
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        uploadCounter += 1
        const id = `up-auto-${uploadCounter}`
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: id,
            mode: 'single',
            uploadGrant: {
              url: `http://nat1.materiallib.com:9000/kanri-blobs/staging/${id}`,
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              expiresAt: '2026-12-12T00:00:00Z',
            },
            fallbackGrant: {
              url: `/api/v1/storage/direct/relay1.${id}.sig`,
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              expiresAt: '2026-12-12T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.startsWith('http://nat1.materiallib.com:9000/')) {
        throw new TypeError('Failed to fetch')
      }
      if (url.includes('/api/v1/storage/direct/relay1.')) {
        return jsonResp({ etag: 'relay-etag', writtenBytes: 10 })
      }
      if (url.includes('/complete')) {
        return jsonResp({ sha256: 'b'.repeat(64), sizeBytes: 10, mimeType: 'application/json' })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const f1 = new File(['0123456789'], 'a.json', { type: 'application/json' })
    const r1 = await uploadBlobWithDedup(f1, { precomputedSha256: 'b'.repeat(64) })
    expect(r1.sha256).toBe('b'.repeat(64))

    // Second upload to same blocked S3 origin should skip direct S3 and go straight to relay!
    const f2 = new File(['0123456789'], 'b.json', { type: 'application/json' })
    await uploadBlobWithDedup(f2, { precomputedSha256: 'b'.repeat(64) })

    const directAttempts = calledUrls.filter((u) => u.startsWith('http://nat1.materiallib.com:9000/'))
    const relayAttempts = calledUrls.filter((u) => u.includes('/api/v1/storage/direct/relay1.'))
    expect(directAttempts).toHaveLength(1)
    expect(relayAttempts).toHaveLength(2)
  })

  it('auto-falls back multipart part when S3 CORS hides ETag header and reads JSON relay ETag', async () => {
    let completedParts: Array<{ partNumber: number; etag: string }> = []
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        return jsonResp({ alreadyExists: false, uploadId: 'up-mp-1', mode: 'multipart' }, 201)
      }
      if (url.endsWith('/api/v1/storage/uploads/up-mp-1/parts')) {
        return jsonResp({
          url: 'http://nat1.materiallib.com:9000/kanri-blobs/staging/up-mp-1?partNumber=1',
          method: 'PUT',
          expiresAt: '2026-12-12T00:00:00Z',
          fallbackGrant: {
            url: '/api/v1/storage/direct/relay1.part1.sig',
            method: 'PUT',
            expiresAt: '2026-12-12T00:00:00Z',
          },
        })
      }
      if (url.startsWith('http://nat1.materiallib.com:9000/')) {
        // S3 succeeded but CORS omitted ExposeHeaders: ETag!
        return new Response(null, { status: 200 })
      }
      if (url.includes('/api/v1/storage/direct/relay1.part1.sig')) {
        // Even if a reverse proxy strips ETag header, JSON body supplies authoritative S3 ETag.
        return jsonResp({ etag: 'real-s3-etag-1', writtenBytes: 6 * 1024 * 1024 })
      }
      if (url.includes('/ack')) {
        return new Response(null, { status: 204 })
      }
      if (url.endsWith('/api/v1/storage/uploads/up-mp-1/complete')) {
        const body = JSON.parse(String(init?.body ?? '{}')) as {
          parts: Array<{ partNumber: number; etag: string }>
        }
        completedParts = body.parts
        return jsonResp({ sha256: 'c'.repeat(64), sizeBytes: 6 * 1024 * 1024, mimeType: 'application/pdf' })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File([new Uint8Array(6 * 1024 * 1024)], 'big.pdf', { type: 'application/pdf' })
    await uploadBlobWithDedup(file, {
      multipartThresholdBytes: 5 * 1024 * 1024,
      partSizeBytes: 8 * 1024 * 1024,
      precomputedSha256: 'c'.repeat(64),
    })

    expect(completedParts).toEqual([{ partNumber: 1, etag: 'real-s3-etag-1' }])
  })

  it('surfaces actionable CORS diagnostic error in strict direct mode without fallbackGrant', async () => {
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: 'up-direct-1',
            mode: 'single',
            uploadGrant: {
              url: 'http://nat1.materiallib.com:9000/kanri-blobs/staging/up-direct-1',
              method: 'PUT',
              expiresAt: '2026-12-12T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.startsWith('http://nat1.materiallib.com:9000/')) {
        throw new TypeError('Failed to fetch')
      }
      if (url.includes('/api/v1/storage/uploads/up-direct-1') && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File(['abc'], 'doc.txt', { type: 'text/plain' })
    await expect(
      uploadBlobWithDedup(file, { precomputedSha256: 'd'.repeat(64) }),
    ).rejects.toThrow(/CORS/i)
  })

  it('surfaces readable S3 XML EntityTooLarge policy error without misclassifying as CORS fallback', async () => {
    const calledUrls: string[] = []
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      calledUrls.push(url)
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: 'up-policy-1',
            mode: 'single',
            uploadGrant: {
              url: 'https://s3-policy.example.test/bucket/staging/up-policy-1',
              method: 'PUT',
              expiresAt: '2026-12-12T00:00:00Z',
            },
            fallbackGrant: {
              url: '/api/v1/storage/direct/relay1.policy.sig',
              method: 'PUT',
              expiresAt: '2026-12-12T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.startsWith('https://s3-policy.example.test/')) {
        return new Response(
          `<?xml version="1.0" encoding="UTF-8"?><Error><Code>EntityTooLarge</Code><Message>Object exceeds 100MB bucket rule</Message></Error>`,
          { status: 400, headers: { 'Content-Type': 'application/xml' } },
        )
      }
      if (url.includes('/api/v1/storage/uploads/up-policy-1') && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File(['big-zip-data'], 'archive.zip', { type: '' })
    await expect(
      uploadBlobWithDedup(file, { precomputedSha256: 'e'.repeat(64) }),
    ).rejects.toThrow(/EntityTooLarge|100MB/)
    // Policy rejection must NOT needlessly fall back to relay grant.
    expect(calledUrls.some((u) => u.includes('/api/v1/storage/direct/relay1.'))).toBe(false)
  })

  it('parses Kanri JSON policy error and repairs empty browser file.type from extension', async () => {
    let sentMime = ''
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        const parsed = JSON.parse(String(init?.body ?? '{}')) as { mimeType?: string }
        sentMime = parsed.mimeType ?? ''
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: 'up-relay-err',
            mode: 'single',
            uploadGrant: {
              url: '/api/v1/storage/direct/relay1.err.sig',
              method: 'PUT',
              expiresAt: '2026-12-12T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.includes('/api/v1/storage/direct/relay1.err.sig')) {
        return new Response(
          JSON.stringify({
            error: {
              code: 'blobs.storage_policy_size_limit',
              message: '文件存储服务器策略拒绝了此文件：单文件或分片体积超出存储端允许的上限。',
              params: { upstreamCode: 'EntityTooLarge' },
            },
          }),
          { status: 413, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.includes('/api/v1/storage/uploads/up-relay-err') && init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File(['webp-bytes'], 'banner.webp', { type: '' })
    await expect(
      uploadBlobWithDedup(file, { precomputedSha256: 'f'.repeat(64) }),
    ).rejects.toThrow(/EntityTooLarge/)
    expect(sentMime).toBe('image/webp')
  })
})
