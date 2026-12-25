import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { SharedAttachmentContext } from '@/features/preview/nodeAttachmentContext'
import { createPreviewSession } from '@/lib/api/nodes'
import type { PreviewSessionPayload } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { buildKanriNodeUri, parseKanriNodeUri } from '@/lib/nodeUri'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { attachmentMarkdown } from './attachmentMarkdown'

vi.mock('@/lib/api/nodes', () => ({ createPreviewSession: vi.fn() }))
vi.mock('@/features/preview/PdfCanvasViewer', () => ({
  PdfCanvasViewer: ({ title }: { title: string }) => (
    <span data-testid="pdf">{title}</span>
  ),
}))

describe('Markdown attachments', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
  })

  it('renders uploaded images and isolated file links through the Markdown sanitizer', async () => {
    const session = {
      filename: 'diagram.png',
      mimeType: 'image/png',
      previewKind: 'image',
      streamUrl: '/api/v1/storage/preview/signed',
      canDownload: true,
    }
    vi.mocked(createPreviewSession).mockResolvedValue(
      session as PreviewSessionPayload,
    )
    const markdown = [
      ['diagram.png', 'image/png'],
      ['a[b].zip', 'application/zip'],
      ['doc.pdf', 'application/pdf'],
    ]
      .map(([name, type], i) =>
        attachmentMarkdown(name, type, buildKanriNodeUri('space', 'node-' + i)),
      )
      .join('')
    render(
      <MemoryRouter>
        <MarkdownPreview content={markdown} />
      </MemoryRouter>,
    )
    expect(
      await screen.findByRole('img', { name: 'diagram.png' }),
    ).toHaveAttribute(
      'src',
      expect.stringContaining('/api/v1/storage/preview/signed'),
    )
    expect(screen.getByRole('link', { name: 'a[b].zip' })).toHaveAttribute(
      'href',
      '/s/space/node/node-1',
    )
    expect(screen.getByRole('link', { name: 'doc.pdf' })).toHaveAttribute(
      'href',
      '/s/space/node/node-2',
    )
    expect(createPreviewSession).toHaveBeenCalledTimes(1)
  })

  it('uses the admitted share for legacy PDF embeds and hides an unshared reference', async () => {
    const load = vi
      .fn()
      .mockResolvedValueOnce({
        name: 'legacy.pdf',
        mimeType: 'application/pdf',
        previewKind: 'pdf',
        previewUrl: '/api/v1/storage/preview/scoped',
      })
      .mockRejectedValueOnce(new Error('forbidden'))
    render(
      <MemoryRouter>
        <SharedAttachmentContext.Provider value={{ load, open: vi.fn() }}>
          <MarkdownPreview
            content={
              '![legacy](kanri-node://space/pdf)\n\n[private](kanri-node://space/other)'
            }
          />
        </SharedAttachmentContext.Provider>
      </MemoryRouter>,
    )
    expect(await screen.findByTestId('pdf')).toHaveTextContent('legacy')
    expect(await screen.findByRole('button')).toBeVisible()
    expect(createPreviewSession).not.toHaveBeenCalled()
  })

  it('refuses malformed references', () => {
    for (const uri of [
      's/../n',
      's/a/b',
      's/%2F',
      's/a#x',
      's/a?x',
      's/%',
      '/n',
      's/..',
    ]) {
      expect(parseKanriNodeUri('kanri-node://' + uri)).toBeNull()
    }
  })
})
