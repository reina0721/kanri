import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { page, userEvent } from 'vitest/browser'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { SpacesPage } from './index'

const create = vi.fn()
const update = vi.fn()
const defaults = '{userName} | {fileName}'
vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...props }: Record<string, unknown>) => (
    <a href={String(to ?? '#')} {...(props as Record<string, unknown>)}>
      {children as React.ReactNode}
    </a>
  ),
}))
vi.mock('@/lib/admin-api', () => ({
  adminListSpacesPaged: async () => ({
    items: [
      {
        spaceId: 'old',
        name: 'Old space',
        slug: 'old',
        watermarkEnabled: true,
        watermarkTemplate: '',
      },
    ],
    page: { page: 1, pageSize: 20, total: 1, hasMore: false },
  }),
  listAdminUsers: async () => ({ items: [] }),
  listTeamsPaged: async () => ({ items: [], page: { page: 1, pageSize: 20, total: 0, hasMore: false } }),
  listAdminSensitivityLabels: async () => ({ enabled: true, items: [] }),
  listSpaceBlueprints: async () => [],
  listGlobalDocTemplates: async () => [],
  previewSpaceWatermark: async (input: { template?: string }) => ({
    defaultTemplate: defaults,
    variables: ['{userName}', '{fileName}', '{ip}'],
    text:
      input.template === ''
        ? 'Guest'
        : input.template?.includes('{ip}')
          ? 'Alice | guide.pdf 192.0.2.1'
          : 'Alice | guide.pdf',
  }),
  createSpace: (...args: unknown[]) => create(...args),
  updateSpace: (...args: unknown[]) => update(...args),
}))

it('loads the server catalog, previews unsaved edits, and preserves a legacy empty template', async () => {
  await i18n.changeLanguage('en')
  useAuthStore.setState({
    isSuperAdmin: true,
    permissions: ['*'],
  })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await render(
    <QueryClientProvider client={qc}>
      <SpacesPage />
    </QueryClientProvider>
  )
  await userEvent.click(page.getByTestId('spaces-create-btn'))
  await userEvent.fill(page.getByTestId('space-form-name'), 'New space')
  await userEvent.fill(page.getByTestId('space-form-slug'), 'new')
  await userEvent.click(page.getByTestId('space-form-watermark'))
  const template = page.getByTestId('space-form-watermark-template')
  await expect.element(template).toHaveValue(defaults)
  await userEvent.click(page.getByRole('button', { name: '+{ip}' }))
  await expect
    .element(page.getByText('Alice | guide.pdf 192.0.2.1'))
    .toBeVisible()
  await userEvent.click(page.getByTestId('space-form-submit'))
  expect(create).toHaveBeenCalledWith(
    expect.objectContaining({ watermarkTemplate: defaults + ' {ip}' })
  )
  await userEvent.click(
    page.getByTestId('space-row-old').getByRole('button', { name: 'Edit' })
  )
  await expect.element(template).toHaveValue('')
  await expect.element(page.getByText('Guest')).toBeVisible()
  await userEvent.click(page.getByTestId('space-form-submit'))
  expect(update).toHaveBeenCalledWith(
    'old',
    expect.objectContaining({ watermarkTemplate: '' })
  )
})
