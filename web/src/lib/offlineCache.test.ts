import { describe, expect, it } from 'vitest'
import { canCacheDocumentForOffline, saveOfflineDocument } from './offlineCache'

describe('offlineCache policy enforcement', () => {
  it('allows caching only when mobileOfflineCacheEnabled is true and document has zero DLP restrictions', () => {
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        watermarkEnabled: false,
        forceWatermark: false,
        disableDownload: false,
        previewOnly: false,
        canDownload: true,
      }),
    ).toBe(true)
  })

  it('negative control: strictly refuses caching when feature disabled, watermarked, preview-only, or non-downloadable', async () => {
    expect(canCacheDocumentForOffline({ mobileOfflineCacheEnabled: false, canDownload: true })).toBe(
      false,
    )
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        watermarkEnabled: true,
        canDownload: true,
      }),
    ).toBe(false)
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        forceWatermark: true,
        canDownload: true,
      }),
    ).toBe(false)
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        previewOnly: true,
        canDownload: true,
      }),
    ).toBe(false)
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        disableDownload: true,
        canDownload: true,
      }),
    ).toBe(false)
    expect(
      canCacheDocumentForOffline({
        mobileOfflineCacheEnabled: true,
        canDownload: false,
      }),
    ).toBe(false)

    const saved = await saveOfflineDocument(
      {
        spaceId: 'sp-1',
        nodeId: 'n-secret',
        name: 'Confidential.md',
        content: 'top secret',
        mimeType: 'text/markdown',
      },
      {
        mobileOfflineCacheEnabled: true,
        watermarkEnabled: true,
        canDownload: false,
      },
    )
    expect(saved).toBe(false)
  })
})
