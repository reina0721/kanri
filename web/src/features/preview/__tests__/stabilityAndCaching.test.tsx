import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { MarkdownImage } from '@/features/preview/MarkdownImage'
import { normalizeFootnoteHref } from '@/features/preview/previewHelpers'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import { createPreviewSession } from '@/lib/api/nodes'
import type { PreviewSessionPayload } from '@kanri/contracts-sdk'
import { isKanriApiUrl, versionAssetSrc } from '@/lib/assetSrc'
import '@/lib/i18n'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/nodes', () => ({ createPreviewSession: vi.fn() }))

describe('Markdown preview stability, caching & external image parity', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
  })

  it('keeps embedded kanri-node images mounted without refetching when parent re-renders with new callbacks', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    vi.mocked(createPreviewSession).mockResolvedValue({
      nodeId: 'img-1',
      versionNo: 1,
      filename: 'shot.png',
      mimeType: 'image/png',
      previewKind: 'image',
      sizeBytes: 1024,
      streamUrl: '/api/v1/storage/preview/signed-tok',
      expiresAt: new Date(Date.now() + 300_000).toISOString(),
      watermarkEnabled: false,
      canDownload: true,
    } as PreviewSessionPayload)

    const md = '# Intro\n\n![shot.png](kanri-node://sp-1/img-1)\n\n## Next'
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <MarkdownPreview
            content={md}
            enableHeadlineLinks={false}
            onCreateMissingPage={() => {}}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const imgBefore = await screen.findByRole('img', { name: 'shot.png' })
    expect(imgBefore).toHaveAttribute('src', '/api/v1/storage/preview/signed-tok')
    expect(imgBefore).toHaveAttribute('crossOrigin', 'use-credentials')
    expect(createPreviewSession).toHaveBeenCalledTimes(1)
    expect(createPreviewSession).toHaveBeenCalledWith(
      'sp-1',
      'img-1',
      expect.objectContaining({ purpose: 'embed' }),
    )

    // Simulate multiple parent scroll re-renders passing brand-new inline callbacks
    for (let i = 0; i < 5; i++) {
      rerender(
        <QueryClientProvider client={qc}>
          <MemoryRouter>
            <MarkdownPreview
              content={md}
              enableHeadlineLinks={false}
              onCreateMissingPage={() => {
                void i
              }}
            />
          </MemoryRouter>
        </QueryClientProvider>,
      )
    }

    const imgAfter = screen.getByRole('img', { name: 'shot.png' })
    // Exact same DOM node — zero unmount/remount, zero loading flash, zero extra preview-session call!
    expect(imgAfter).toBe(imgBefore)
    expect(createPreviewSession).toHaveBeenCalledTimes(1)
  })

  it('omits crossOrigin on external images and preserves signed /api/ stream URLs without ?v=', () => {
    expect(versionAssetSrc('/api/v1/storage/preview/abc123')).toBe('/api/v1/storage/preview/abc123')
    expect(isKanriApiUrl('/api/v1/storage/preview/abc123')).toBe(true)
    expect(isKanriApiUrl('https://cdn.example.com/photo.png')).toBe(false)

    render(<MarkdownImage src="https://cdn.example.com/photo.png" alt="external" />)
    const extImg = screen.getByRole('img', { name: 'external' })
    expect(extImg).not.toHaveAttribute('crossOrigin')
  })

  it('decodes HTML entities and strips raw kanri-node URIs in SearchSnippet', () => {
    const { container } = render(
      <SearchSnippet
        snippet="&gt; <mark>资料库</mark>入门 [安装包.exe](kanri-node://sp1/n1)"
        query="资料库"
      />,
    )
    expect(container.textContent).toContain('> 资料库入门 安装包.exe')
    expect(container.textContent).not.toContain('&gt;')
    expect(container.textContent).not.toContain('kanri-node://')
  })

  it('normalizes user-content footnote anchors cleanly', () => {
    expect(normalizeFootnoteHref('#user-content-fn-1')).toBe('#fn-1')
    expect(normalizeFootnoteHref('#section')).toBe('#section')
  })
})
