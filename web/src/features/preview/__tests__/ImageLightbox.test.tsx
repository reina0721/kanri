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
