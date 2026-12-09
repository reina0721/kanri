import { SettingsPage } from '@/features/settings/SettingsPage'
import * as syncAPI from '@/lib/api/syncClients'
import i18n, { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/auth', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/lib/api/auth')>(),
  listMySessions: vi.fn().mockResolvedValue([]),
  get2FAStatus: vi.fn().mockResolvedValue({ enabled: false }),
}))
vi.mock('@/lib/api/syncClients', () => ({
  listMyPATs: vi.fn(),
  listPATScopes: vi.fn(),
  listMySyncClients: vi.fn().mockResolvedValue([]),
}))

describe('personal access token scope labels', () => {
  beforeEach(() => {
    const { config } = useSiteConfigStore.getState()
    useSiteConfigStore.setState({ config: { ...config, pats: { ...config.pats, enabled: true } } })
    vi.mocked(syncAPI.listMyPATs).mockResolvedValue([{
      id: '1', name: 'Test token', tokenPrefix: 'kr_pat_test', scopes: ['profile:read'],
      expiresAt: 0, createdAt: 0, status: 'active',
    }])
    vi.mocked(syncAPI.listPATScopes).mockImplementation(async () => [
      { scope: 'profile:read', description: `Description in ${i18n.language}` },
      { scope: 'custom:reports', description: 'Custom reporting permission' },
    ])
  })

  it.each(SUPPORTED_LOCALES)('renders localized labels and descriptions for $code', async ({ code }) => {
    await i18n.changeLanguage(code)
    render(<SettingsPage />)
    await userEvent.click(screen.getByRole('tab', { name: i18n.t('settings.tokensTab') }))
    const expected = i18n.getResource(code, 'kanri', 'settings.patScopes.profile:read') as string
    expect(await screen.findAllByText(expected)).toHaveLength(2)
    expect(screen.getAllByText(`Description in ${code}`)).toHaveLength(2)
    expect(screen.getByText('custom:reports')).toBeVisible()
  })

  it('refreshes descriptions on language changes and keeps selected scopes', async () => {
    await i18n.changeLanguage('en')
    render(<SettingsPage />)
    await userEvent.click(screen.getByRole('tab', { name: i18n.t('settings.tokensTab') }))
    const checkbox = await screen.findByRole('checkbox', { name: /Read Profile/ })
    await userEvent.click(checkbox)
    await act(async () => { await i18n.changeLanguage('ja') })
    await waitFor(() => expect(screen.getAllByText('Description in ja')).toHaveLength(2))
    expect(checkbox).not.toBeChecked()
    expect(screen.queryByText('Description in en')).toBeNull()
  })
})
