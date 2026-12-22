import { UploadQueuePanel } from '@/features/workspace/UploadQueuePanel'
import * as nodesAPI from '@/lib/api/nodes'
import * as storageAPI from '@/lib/api/storage'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import { getFileExtension, inferBrowserMimeType } from '@/lib/capabilities'
import '@/lib/i18n'
import { useUploadQueueStore } from '@/lib/upload/uploadManager'
import { sanitizeFilename, validateWindowsFilename } from '@/lib/windowsFilename'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function jsonResp(data: unknown, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('Upload engine, storage resilience, and UploadQueuePanel (FB-0007 & FB-0009)', () => {
  const origFetch = globalThis.fetch

  beforeEach(() => {
    vi.restoreAllMocks()
    storageAPI.resetBlockedDirectUploadOrigins()
    useUploadQueueStore.getState().clearAll()
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.portal.uploadConcurrency = 2
    cfg.portal.uploadHashConcurrency = 2
    cfg.portal.uploadMaxTransientRetries = 2
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
  })

  afterEach(() => {
    useUploadQueueStore.getState().clearAll()
    globalThis.fetch = origFetch
    vi.restoreAllMocks()
  })

  it('infers Office MIME types with trimmed extensions and enforces UTF-8 255-byte filename limits', () => {
    expect(getFileExtension('  Q4 Report.DOCX  ')).toBe('docx')
    expect(inferBrowserMimeType('deck.pptx', '')).toBe(
      'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    )
    expect(inferBrowserMimeType('sheet.xlsx', 'application/octet-stream')).toBe(
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    )
    expect(inferBrowserMimeType('book.et', '')).toBe('application/kset')
    expect(inferBrowserMimeType('doc.wps', '')).toBe('application/kswps')
    expect(inferBrowserMimeType('slides.dps', '')).toBe('application/ksdps')

    // 86 CJK chars * 3 UTF-8 bytes = 258 bytes > 255 even though UTF-16 length is 86
    const longCjk = `${'文'.repeat(86)}.md`
    expect(longCjk.length).toBeLessThan(255)
    expect(validateWindowsFilename(longCjk)).toBe('tooLong')
    expect(validateWindowsFilename(sanitizeFilename(longCjk))).toBeNull()
  })

  it('chunks checkBlobs requests into <= 400 hashes per request', async () => {
    const chunkSizes: number[] = []
    globalThis.fetch = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      const parsed = JSON.parse(String(init?.body ?? '{}')) as { hashes: string[] }
      chunkSizes.push(parsed.hashes.length)
      const existing: Record<string, storageAPI.BlobMeta> = {}
      if (parsed.hashes[0]) {
        existing[parsed.hashes[0]] = {
          sha256: parsed.hashes[0],
          sizeBytes: 10,
          mimeType: 'text/plain',
        }
      }
      return jsonResp({ existing, missing: parsed.hashes.slice(1) })
    }) as typeof fetch

    const hashes = Array.from({ length: 520 }, (_, i) => i.toString(16).padStart(64, '0'))
    const result = await storageAPI.checkBlobs(hashes)

    expect(chunkSizes).toEqual([400, 120])
    expect(Object.keys(result.existing)).toHaveLength(2)
    expect(result.missing).toHaveLength(518)
  })

  it('retries transient same-origin network TypeErrors, sends filename, and translates unrecoverable failures', async () => {
    let putAttempts = 0
    let capturedFilename = ''
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/storage/uploads') && init?.method === 'POST') {
        const body = JSON.parse(String(init?.body ?? '{}')) as { filename?: string }
        capturedFilename = body.filename ?? ''
        return jsonResp(
          {
            alreadyExists: false,
            uploadId: 'up-retry-1',
            mode: 'single',
            uploadGrant: {
              url: '/api/v1/storage/direct/relay.retry.sig',
              method: 'PUT',
              expiresAt: '2026-12-31T00:00:00Z',
            },
          },
          201,
        )
      }
      if (url.includes('/api/v1/storage/direct/relay.retry.sig')) {
        putAttempts += 1
        if (putAttempts === 1) {
          throw new TypeError('Failed to fetch')
        }
        return jsonResp({ etag: 'ok-etag', writtenBytes: 5 })
      }
      if (url.endsWith('/complete')) {
        return jsonResp({ sha256: 'a'.repeat(64), sizeBytes: 5, mimeType: 'text/plain' })
      }
      throw new Error(`Unexpected fetch: ${url}`)
    }) as typeof fetch

    const file = new File(['hello'], 'notes.txt', { type: 'text/plain' })
    const res = await storageAPI.uploadBlobWithDedup(file, {
      precomputedSha256: 'a'.repeat(64),
      maxTransientRetries: 2,
      retryBaseDelayMs: 0,
    })

    expect(res.sha256).toBe('a'.repeat(64))
    expect(putAttempts).toBe(2)
    expect(capturedFilename).toBe('notes.txt')

    // Unrecoverable NotReadableError becomes a localized friendly error instead of raw DOMException
    const unreadable = new File(['x'], 'locked.docx', { type: '' })
    vi.spyOn(unreadable, 'arrayBuffer').mockRejectedValue(
      new DOMException('File changed', 'NotReadableError'),
    )
    await expect(
      storageAPI.uploadBlobWithDedup(unreadable, {
        precomputedSha256: 'b'.repeat(64),
        maxTransientRetries: 0,
        retryBaseDelayMs: 0,
      }),
    ).rejects.toThrow(/Could not read the local file|无法读取本地文件/i)
  })

  it('streams micro-batches without full barrier and cancelAll stops background work and aborts sessions', async () => {
    const abortSpy = vi.spyOn(storageAPI, 'abortUploadSession').mockResolvedValue(undefined)
    let hashedCount = 0
    const hashSpy = vi.spyOn(storageAPI, 'computeFileSHA256').mockImplementation(
      async (_blob, _onProgress, signal) => {
        if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
        const idx = hashedCount++
        // Allow the first micro-batch (25 files) to complete immediately, while deterministically
        // pausing the remaining 5 files until Cancel All aborts them (no setTimeout race).
        if (idx >= 25) {
          return new Promise<string>((_resolve, reject) => {
            if (signal?.aborted) {
              reject(new DOMException('Aborted', 'AbortError'))
              return
            }
            signal?.addEventListener(
              'abort',
              () => {
                reject(new DOMException('Aborted', 'AbortError'))
              },
              { once: true },
            )
          })
        }
        return '1'.repeat(64)
      },
    )
    const checkSpy = vi.spyOn(storageAPI, 'checkBlobs').mockResolvedValue({
      existing: {},
      missing: ['1'.repeat(64)],
    })
    let uploadCalls = 0
    vi.spyOn(storageAPI, 'uploadBlobWithDedup').mockImplementation(async (_file, opts) => {
      uploadCalls += 1
      const options = typeof opts === 'object' ? opts : {}
      options.onUploadId?.(`up-active-${uploadCalls}`)
      return new Promise((_resolve, reject) => {
        options.signal?.addEventListener('abort', () => {
          reject(new DOMException('Aborted', 'AbortError'))
        })
      })
    })
    vi.spyOn(nodesAPI, 'createFile').mockResolvedValue({} as never)

    const entries = Array.from({ length: 30 }, (_, i) => ({
      file: new File(['data'], `file-${i}.txt`, { type: 'text/plain' }),
      relativeDir: '',
    }))

    const enqueuePromise = useUploadQueueStore.getState().enqueueFiles({
      spaceId: 'sp1',
      entries,
      canOverwrite: true,
    })

    // First micro-batch (25 files) should trigger checkBlobs and start uploading BEFORE all 30 are hashed
    await waitFor(() => {
      expect(checkSpy).toHaveBeenCalledTimes(1)
      expect(uploadCalls).toBeGreaterThan(0)
    })

    // Render UploadQueuePanel and trigger Cancel All via AlertDialog (>1 active files)
    render(<UploadQueuePanel />)
    expect(screen.getByTestId('upload-queue-panel')).toBeVisible()
    fireEvent.click(screen.getByTestId('upload-cancel-all-btn'))
    const confirmBtn = await screen.findByTestId('upload-cancel-all-confirm')
    fireEvent.click(confirmBtn)

    await enqueuePromise
    expect(useUploadQueueStore.getState().tasks).toHaveLength(0)
    expect(abortSpy).toHaveBeenCalledWith(expect.stringMatching(/^up-active-/))
    const callsAfterCancel = hashSpy.mock.calls.length
    await new Promise((r) => setTimeout(r, 30))
    expect(hashSpy.mock.calls.length).toBe(callsAfterCancel)
  })

  it('marks tasks under invalid folder segments as failed instead of dumping them into space root', async () => {
    const createFolderSpy = vi.spyOn(nodesAPI, 'createFolder')
    const createFileSpy = vi.spyOn(nodesAPI, 'createFile')

    await useUploadQueueStore.getState().enqueueFiles({
      spaceId: 'sp1',
      parentId: 'root-folder',
      entries: [
        {
          file: new File(['ok'], 'good.txt', { type: 'text/plain' }),
          relativeDir: 'CON/sub',
        },
      ],
      canOverwrite: true,
    })

    const tasks = useUploadQueueStore.getState().tasks
    expect(tasks).toHaveLength(1)
    expect(tasks[0]?.status).toBe('failed')
    expect(tasks[0]?.error).toBeTruthy()
    expect(createFolderSpy).not.toHaveBeenCalled()
    expect(createFileSpy).not.toHaveBeenCalled()
  })
})
