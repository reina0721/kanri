import { SettingsPage } from '@/features/settings/SettingsPage'
import * as authAPI from '@/lib/api/auth'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import * as syncAPI from '@/lib/api/syncClients'
import i18n, { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/auth', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/lib/api/auth')>(),
  listMySessions: vi.fn().mockResolvedValue([]),
  get2FAStatus: vi.fn().mockResolvedValue({ enabled: false, method: 'none' }),
  changeMyPassword: vi.fn().mockResolvedValue({ updated: true }),
  sendBoundEmailCode: vi.fn().mockResolvedValue({ sent: true, cooldownSeconds: 60 }),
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

describe('SettingsPage password change & email change verification flows (FB-0002)', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.auth.passwordMinLength = 8
    cfg.auth.passwordRequireUppercase = true
    cfg.auth.passwordRequireDigit = true
    cfg.auth.requireMfaOnPasswordChange = true
    cfg.auth.requireEmailVerificationOnPasswordChange = false
    cfg.auth.mailDeliveryEnabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
    useSessionStore.setState({
      profile: {
        accountId: 'acc-1',
        uid: 1,
        username: 'alice',
        nickname: 'Alice',
        email: 'alice@example.com',
      },
      initialized: true,
    })
  })

  it('submits password directly when user has no 2FA and blocks mismatch', async () => {
    vi.mocked(authAPI.get2FAStatus).mockResolvedValue({ enabled: false, method: 'none' })
    render(<SettingsPage />)

    await userEvent.click(screen.getByRole('tab', { name: i18n.t('settings.securityTab') }))
    await screen.findByTestId('settings-password-form')

    expect(screen.queryByTestId('settings-pwd-totp-code')).toBeNull()
    expect(screen.queryByTestId('settings-pwd-email-code')).toBeNull()
    expect(screen.getByTestId('password-policy-checklist')).toBeVisible()

    fireEvent.change(screen.getByTestId('settings-old-password'), { target: { value: 'OldPass1!' } })
    fireEvent.change(screen.getByTestId('settings-new-password'), { target: { value: 'NewPass9!' } })
    fireEvent.change(screen.getByTestId('settings-confirm-password'), { target: { value: 'Mismatch9!' } })

    expect(screen.getByTestId('settings-pwd-mismatch')).toBeVisible()
    expect(screen.getByTestId('settings-pwd-submit')).toBeDisabled()

    fireEvent.change(screen.getByTestId('settings-confirm-password'), { target: { value: 'NewPass9!' } })
    expect(screen.queryByTestId('settings-pwd-mismatch')).toBeNull()

    fireEvent.click(screen.getByTestId('settings-pwd-submit'))
    await waitFor(() => {
      expect(authAPI.changeMyPassword).toHaveBeenCalledWith({
        oldPassword: 'OldPass1!',
        newPassword: 'NewPass9!',
      })
    })
  })

  it('requires TOTP code (without Send Email button) when TOTP 2FA is active', async () => {
    vi.mocked(authAPI.get2FAStatus).mockResolvedValue({ enabled: true, method: 'totp' })
    render(<SettingsPage />)

    await userEvent.click(screen.getByRole('tab', { name: i18n.t('settings.securityTab') }))
    const totpInput = await screen.findByTestId('settings-pwd-totp-code')
    expect(totpInput).toBeVisible()
    expect(screen.queryByTestId('settings-pwd-send-code-btn')).toBeNull()

    fireEvent.change(screen.getByTestId('settings-old-password'), { target: { value: 'OldPass1!' } })
    fireEvent.change(screen.getByTestId('settings-new-password'), { target: { value: 'NewPass9!' } })
    fireEvent.change(screen.getByTestId('settings-confirm-password'), { target: { value: 'NewPass9!' } })
    fireEvent.change(totpInput, { target: { value: '123456' } })
    fireEvent.click(screen.getByTestId('settings-pwd-submit'))

    await waitFor(() => {
      expect(authAPI.changeMyPassword).toHaveBeenCalledWith({
        oldPassword: 'OldPass1!',
        newPassword: 'NewPass9!',
        verificationCode: '123456',
      })
    })
  })

  it('shows email verification code input + Send button when email 2FA or email policy is required', async () => {
    vi.mocked(authAPI.get2FAStatus).mockResolvedValue({ enabled: true, method: 'email' })
    render(<SettingsPage />)

    await userEvent.click(screen.getByRole('tab', { name: i18n.t('settings.securityTab') }))
    const emailCodeInput = await screen.findByTestId('settings-pwd-email-code')
    const sendBtn = screen.getByTestId('settings-pwd-send-code-btn')

    fireEvent.click(sendBtn)
    await waitFor(() => {
      expect(authAPI.sendBoundEmailCode).toHaveBeenCalledWith('update-password')
    })

    fireEvent.change(screen.getByTestId('settings-old-password'), { target: { value: 'OldPass1!' } })
    fireEvent.change(screen.getByTestId('settings-new-password'), { target: { value: 'NewPass9!' } })
    fireEvent.change(screen.getByTestId('settings-confirm-password'), { target: { value: 'NewPass9!' } })
    fireEvent.change(emailCodeInput, { target: { value: '654321' } })
    fireEvent.click(screen.getByTestId('settings-pwd-submit'))

    await waitFor(() => {
      expect(authAPI.changeMyPassword).toHaveBeenCalledWith({
        oldPassword: 'OldPass1!',
        newPassword: 'NewPass9!',
        verificationCode: '654321',
      })
    })
  })

  it('shows TOTP label (no Send Old Email Code) and mail-unavailable banner in Change Email dialog', async () => {
    vi.mocked(authAPI.get2FAStatus).mockResolvedValue({ enabled: true, method: 'totp' })
    const cfg = structuredClone(useSiteConfigStore.getState().config)
    cfg.auth.mailDeliveryEnabled = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    render(<SettingsPage />)
    fireEvent.click(screen.getByTestId('settings-change-email-btn'))

    const dialog = await screen.findByTestId('change-email-dialog')
    expect(dialog).toBeVisible()
    expect(screen.getByTestId('ce-mail-unavailable-notice')).toBeVisible()
    await waitFor(() => {
      expect(screen.queryByTestId('ce-send-old-code-btn')).toBeNull()
    })
    expect(screen.getByTestId('ce-send-new-code-btn')).toBeDisabled()
  })
})
