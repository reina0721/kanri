import { ImageLightbox } from '../ImageLightbox'
import '@/lib/i18n'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

it('shows loading, failure and a fresh image in inline and fullscreen views', async () => {
  const renew = vi.fn().mockResolvedValue('/api/v1/storage/preview/new')
  render(<ImageLightbox src="/api/v1/storage/preview/old" alt="Map" renewSource={renew} />)
  expect(screen.getByRole('status')).toBeInTheDocument()
  fireEvent.error(screen.getByAltText('Map'))
  fireEvent.click(within(screen.getByRole('alert')).getByRole('button'))
  await waitFor(() => expect(screen.getByAltText('Map')).toHaveAttribute('src', '/api/v1/storage/preview/new'))
  fireEvent.load(screen.getByAltText('Map'))
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /fullscreen|全屏/i }))
  const dialog = within(await screen.findByRole('dialog'))
  fireEvent.error(dialog.getByAltText('Map'))
  fireEvent.click(within(dialog.getByRole('alert')).getByRole('button'))
  await waitFor(() => expect(dialog.getByAltText('Map')).toHaveAttribute('src', '/api/v1/storage/preview/new'))
  fireEvent.load(dialog.getByAltText('Map'))
  expect(dialog.queryByRole('alert')).not.toBeInTheDocument()
  expect(renew).toHaveBeenCalledTimes(2)
})

it('probes failed preview URL and displays backend diagnostic error reason', async () => {
  const origFetch = globalThis.fetch
  globalThis.fetch = vi.fn(async () =>
    new Response(
      JSON.stringify({
        error: {
          code: 'blobs.watermark_font_unavailable',
          message: '服务端缺少中文字体，无法渲染水印预览。',
        },
      }),
      { status: 503, headers: { 'Content-Type': 'application/json' } },
    ),
  ) as typeof fetch
  try {
    render(<ImageLightbox src="/api/v1/storage/preview/broken" alt="Shot" />)
    fireEvent.error(screen.getByAltText('Shot'))
    const detail = await screen.findByTestId('lightbox-error-detail')
    expect(detail.textContent).toContain('服务端缺少中文字体')
  } finally {
    globalThis.fetch = origFetch
  }
})
