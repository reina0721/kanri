import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import i18n from '@/lib/i18n'
import * as auth from '@/lib/api/auth'
import { FactorEnrollment } from './FactorEnrollment'

vi.mock('@/lib/api/auth', () => ({
  prepareEmail2FA: vi.fn(),
  confirmEmail2FA: vi.fn(),
}))

beforeEach(async () => {
  vi.resetAllMocks()
  await i18n.changeLanguage('en')
})

it('explains the disabled email option and leaves authenticator enrollment available', () => {
  render(<FactorEnrollment emailAvailable={false} onComplete={vi.fn()} />)
  expect(
    screen.getByRole('button', { name: i18n.t('settings.enableEmail2fa') }),
  ).toBeDisabled()
  expect(screen.getByText(/ask an administrator/i)).toBeVisible()
  expect(
    screen.getByRole('button', { name: i18n.t('settings.enableTotp') }),
  ).toBeEnabled()
})

it('enrolls only after the received code is accepted', async () => {
  const onComplete = vi.fn()
  vi.mocked(auth.prepareEmail2FA).mockResolvedValue({
    sent: true,
    expiresInSeconds: 300,
    cooldownSeconds: 30,
  })
  vi.mocked(auth.confirmEmail2FA)
    .mockRejectedValueOnce(new Error('Invalid code'))
    .mockResolvedValueOnce({ enabled: true, method: 'email' })
  render(
    <FactorEnrollment
      emailAvailable
      enrollmentToken="setup-only"
      onComplete={onComplete}
    />,
  )
  fireEvent.click(
    screen.getByRole('button', { name: i18n.t('settings.enableEmail2fa') }),
  )
  fireEvent.change(screen.getByLabelText(i18n.t('settings.oldPassword')), {
    target: { value: 'test-pass' },
  })
  fireEvent.click(
    screen.getByRole('button', { name: i18n.t('auth.sendEmailCode') }),
  )
  const input = await screen.findByLabelText(i18n.t('stepUp.emailCodeLabel'))
  expect(auth.prepareEmail2FA).toHaveBeenCalledWith('test-pass', 'setup-only')
  expect(onComplete).not.toHaveBeenCalled()
  expect(
    screen.getByRole('button', { name: i18n.t('factorRecovery.resend') }),
  ).toBeDisabled()
  expect(screen.getByText(/this code expires at/i)).toBeVisible()
  fireEvent.change(input, { target: { value: '123456' } })
  const confirm = screen.getByRole('button', {
    name: i18n.t('settings.totpConfirmButton'),
  })
  fireEvent.click(confirm)
  await waitFor(() => expect(confirm).toBeEnabled())
  expect(onComplete).not.toHaveBeenCalled()
  fireEvent.click(confirm)
  await waitFor(() => expect(onComplete).toHaveBeenCalledWith('email'))
  expect(auth.confirmEmail2FA).toHaveBeenCalledWith('123456', 'setup-only')
})
