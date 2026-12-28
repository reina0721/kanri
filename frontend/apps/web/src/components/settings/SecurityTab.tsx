'use client'

import { useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckCircle2,
  Fingerprint,
  KeyRound,
  Loader2,
  Plus,
  Shield,
  ShieldCheck,
  Trash2,
  XCircle,
} from 'lucide-react'
import { toast } from 'sonner'
import { useBootstrap } from '@/providers/AppProviders'
import { authAPI, mapApiError } from '@/lib/api'
import { formatDateTime } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  isPasswordPolicySatisfied,
  PasswordPolicyChecklist,
} from '@/components/PasswordPolicyChecklist'
import { FactorEnrollment } from '@/components/FactorEnrollment'

export function SecurityTab() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const twoFaQuery = useQuery({
    queryKey: ['me', '2fa'],
    queryFn: () => authAPI.get2FAStatus(),
  })

  const passkeysQuery = useQuery({
    queryKey: ['me', 'passkeys'],
    queryFn: () => authAPI.listMyPasskeys(),
    enabled: Boolean(siteConfig.auth.passkeysEnabled),
  })

  const dlpQuery = useQuery({
    queryKey: ['security', 'dlp', 'status'],
    queryFn: ({ signal }) => authAPI.getDLPStatus(signal),
  })

  // Change password state
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [verificationCode, setVerificationCode] = useState('')
  const [sendingPwdCode, setSendingPwdCode] = useState(false)
  const [changingPwd, setChangingPwd] = useState(false)

  // Disable 2FA dialog state
  const [disableOpen, setDisableOpen] = useState(false)
  const [disablePwd, setDisablePwd] = useState('')
  const [disableCode, setDisableCode] = useState('')
  const [disabling2fa, setDisabling2fa] = useState(false)

  // Passkey enrollment state
  const [passkeyName, setPasskeyName] = useState('')
  const [enrollingPasskey, setEnrollingPasskey] = useState(false)
  const [deletingPasskeyId, setDeletingPasskeyId] = useState<string | null>(null)

  const twoFA = twoFaQuery.data
  const pwdNeedsTotp = Boolean(
    siteConfig.auth.requireMfaOnPasswordChange && twoFA?.enabled && twoFA.method === 'totp',
  )
  const pwdNeedsEmail = Boolean(
    (siteConfig.auth.requireMfaOnPasswordChange && twoFA?.enabled && twoFA.method === 'email') ||
      siteConfig.auth.requireEmailVerificationOnPasswordChange,
  )
  const pwdPolicyOk = isPasswordPolicySatisfied(newPassword, siteConfig.auth)

  const handleSendPwdCode = async () => {
    setSendingPwdCode(true)
    try {
      await authAPI.sendMy2FAEmailCode('update-password')
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingPwdCode(false)
    }
  }

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault()
    if (newPassword !== confirmPassword) {
      toast.error(t('auth.passwordMismatch'))
      return
    }
    if (!pwdPolicyOk) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    setChangingPwd(true)
    try {
      await authAPI.changeMyPassword({
        oldPassword,
        newPassword,
        ...(pwdNeedsTotp || pwdNeedsEmail ? { verificationCode: verificationCode.trim() } : {}),
      })
      setOldPassword('')
      setNewPassword('')
      setConfirmPassword('')
      setVerificationCode('')
      toast.success(t('settings.passwordChanged'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setChangingPwd(false)
    }
  }

  const handleDisable2FA = async (e: FormEvent) => {
    e.preventDefault()
    if (!twoFA) return
    setDisabling2fa(true)
    try {
      if (twoFA.method === 'email') {
        await authAPI.disableEmail2FA({
          password: disablePwd,
          verificationCode: disableCode.trim(),
        })
      } else {
        await authAPI.disableTOTP({
          password: disablePwd,
          totpCode: disableCode.trim(),
        })
      }
      setDisableOpen(false)
      setDisablePwd('')
      setDisableCode('')
      await queryClient.invalidateQueries({ queryKey: ['me', '2fa'] })
      toast.success(t('settings.twoFactorDisabled'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setDisabling2fa(false)
    }
  }

  const handleEnrollPasskey = async (e: FormEvent) => {
    e.preventDefault()
    if (!authAPI.isPasskeySupported()) {
      toast.error(t('passkeys.unsupported'))
      return
    }
    setEnrollingPasskey(true)
    try {
      await authAPI.registerPasskey(passkeyName.trim() || 'My Passkey')
      setPasskeyName('')
      await queryClient.invalidateQueries({ queryKey: ['me', 'passkeys'] })
      toast.success(t('passkeys.registeredToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('passkeys.registerFailed')).message)
    } finally {
      setEnrollingPasskey(false)
    }
  }

  const handleDeletePasskey = async (credId: string) => {
    setDeletingPasskeyId(credId)
    try {
      await authAPI.deleteMyPasskey(credId)
      await queryClient.invalidateQueries({ queryKey: ['me', 'passkeys'] })
      toast.success(t('passkeys.deletedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setDeletingPasskeyId(null)
    }
  }

  return (
    <div className="space-y-6">
      {/* Password Change */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <KeyRound className="size-4 text-primary" />
            <span>{t('settings.changePassword')}</span>
          </CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleChangePassword(e)} className="max-w-md space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="set-old-pwd">{t('settings.oldPassword')}</Label>
              <Input
                id="set-old-pwd"
                type="password"
                autoComplete="current-password"
                value={oldPassword}
                onChange={(e) => setOldPassword(e.target.value)}
                required
              />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="set-new-pwd">{t('settings.newPassword')}</Label>
              <Input
                id="set-new-pwd"
                type="password"
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                required
              />
              <PasswordPolicyChecklist password={newPassword} authCfg={siteConfig.auth} />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="set-confirm-pwd">{t('auth.confirmPasswordLabel')}</Label>
              <Input
                id="set-confirm-pwd"
                type="password"
                autoComplete="new-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                required
              />
              {confirmPassword.length > 0 && newPassword !== confirmPassword && (
                <p className="text-xs text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>

            {(pwdNeedsTotp || pwdNeedsEmail) && (
              <div className="space-y-1.5">
                <Label htmlFor="set-pwd-code">
                  {pwdNeedsTotp ? t('stepUp.totpLabel') : t('stepUp.emailCodeLabel')}
                </Label>
                <div className="flex gap-2">
                  <Input
                    id="set-pwd-code"
                    value={verificationCode}
                    onChange={(e) => setVerificationCode(e.target.value)}
                    inputMode="numeric"
                    required
                  />
                  {pwdNeedsEmail && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={sendingPwdCode}
                      onClick={() => void handleSendPwdCode()}
                    >
                      {sendingPwdCode && <Loader2 className="size-3.5 animate-spin" />}
                      {t('auth.sendEmailCode')}
                    </Button>
                  )}
                </div>
              </div>
            )}

            <Button
              type="submit"
              disabled={changingPwd || !pwdPolicyOk || newPassword !== confirmPassword}
            >
              {changingPwd && <Loader2 className="size-4 animate-spin" />}
              {t('settings.changePassword')}
            </Button>
          </form>
        </CardContent>
      </Card>

      {/* Two-Factor Authentication */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="size-4 text-primary" />
            <span>{t('settings.twoFactorTitle')}</span>
          </CardTitle>
          <CardDescription>{t('settings.twoFactorDesc')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {twoFaQuery.isLoading ? (
            <Loader2 className="size-4 animate-spin text-muted-foreground" />
          ) : twoFA?.enabled ? (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-emerald-500/5 px-4 py-3">
              <div className="flex items-center gap-2 text-sm">
                <CheckCircle2 className="size-4 text-emerald-600" />
                <span className="font-medium">
                  {twoFA.method === 'email' ? t('stepUp.emailTab') : t('stepUp.totpTab')}
                </span>
                <Badge variant="success">{t('common.yes')}</Badge>
              </div>
              <Button variant="destructive" size="sm" onClick={() => setDisableOpen(true)}>
                {t('settings.disable2fa')}
              </Button>
            </div>
          ) : (
            <FactorEnrollment
              emailAvailable={Boolean(siteConfig.auth.mailDeliveryEnabled)}
              onComplete={() => {
                void queryClient.invalidateQueries({ queryKey: ['me', '2fa'] })
                toast.success(t('settings.twoFactorEnabled'))
              }}
            />
          )}
        </CardContent>
      </Card>

      {/* Passkeys (WebAuthn) */}
      {siteConfig.auth.passkeysEnabled && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Fingerprint className="size-4 text-primary" />
              <span>{t('passkeys.title')}</span>
            </CardTitle>
            <CardDescription>{t('passkeys.desc')}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <form onSubmit={(e) => void handleEnrollPasskey(e)} className="flex flex-wrap items-end gap-2">
              <div className="min-w-[200px] flex-1 space-y-1">
                <Label htmlFor="pk-name" className="text-xs">
                  {t('passkeys.nameLabel')}
                </Label>
                <Input
                  id="pk-name"
                  value={passkeyName}
                  onChange={(e) => setPasskeyName(e.target.value)}
                  placeholder={t('passkeys.namePlaceholder')}
                />
              </div>
              <Button type="submit" size="sm" disabled={enrollingPasskey}>
                {enrollingPasskey ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Plus className="size-3.5" />
                )}
                <span>{t('passkeys.enrollBtn')}</span>
              </Button>
            </form>

            {(passkeysQuery.data ?? []).length === 0 ? (
              <p className="text-xs text-muted-foreground">{t('passkeys.empty')}</p>
            ) : (
              <div className="space-y-2">
                {(passkeysQuery.data ?? []).map((cred) => (
                  <div
                    key={cred.credentialId}
                    className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
                  >
                    <div className="min-w-0">
                      <p className="truncate font-medium">
                        {cred.name || cred.credentialId.slice(0, 14)}
                      </p>
                      <p className="text-muted-foreground">
                        {formatDateTime(cred.createdAt, i18n.language)}
                      </p>
                    </div>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t('common.delete')}
                      disabled={deletingPasskeyId === cred.credentialId}
                      onClick={() => void handleDeletePasskey(cred.credentialId)}
                    >
                      <Trash2 className="size-3.5 text-destructive" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {/* DLP & Network Posture */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Shield className="size-4 text-primary" />
            <span>{t('settings.dlpStatusTitle')}</span>
          </CardTitle>
        </CardHeader>
        <CardContent>
          {dlpQuery.isLoading ? (
            <Loader2 className="size-4 animate-spin text-muted-foreground" />
          ) : dlpQuery.data ? (
            <div className="grid gap-3 text-sm sm:grid-cols-3">
              <div className="rounded-lg border p-3">
                <p className="text-xs text-muted-foreground">IP</p>
                <p className="mt-1 font-mono text-xs font-medium">
                  {dlpQuery.data.clientIp || '—'}
                </p>
              </div>
              <div className="rounded-lg border p-3">
                <p className="text-xs text-muted-foreground">{t('common.download')}</p>
                <div className="mt-1 flex items-center gap-1.5 text-xs font-medium">
                  {dlpQuery.data.downloadAllowed !== false ? (
                    <>
                      <CheckCircle2 className="size-3.5 text-emerald-600" />
                      <span>{t('common.yes')}</span>
                    </>
                  ) : (
                    <>
                      <XCircle className="size-3.5 text-destructive" />
                      <span>{t('common.no')}</span>
                    </>
                  )}
                </div>
              </div>
              <div className="rounded-lg border p-3">
                <p className="text-xs text-muted-foreground">{t('space.watermarkEnabled')}</p>
                <p className="mt-1 text-xs font-medium">
                  {dlpQuery.data.watermarkRequired ? t('common.yes') : t('common.no')}
                </p>
              </div>
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">{t('common.empty')}</p>
          )}
        </CardContent>
      </Card>

      {/* Disable 2FA Dialog */}
      <Dialog open={disableOpen} onOpenChange={setDisableOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('settings.disable2fa')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleDisable2FA(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label>{t('settings.oldPassword')}</Label>
              <Input
                type="password"
                value={disablePwd}
                onChange={(e) => setDisablePwd(e.target.value)}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label>
                {twoFA?.method === 'email' ? t('stepUp.emailCodeLabel') : t('stepUp.totpLabel')}
              </Label>
              <div className="flex gap-2">
                <Input
                  value={disableCode}
                  onChange={(e) => setDisableCode(e.target.value)}
                  inputMode="numeric"
                  required
                />
                {twoFA?.method === 'email' && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() =>
                      void authAPI
                        .sendMy2FAEmailCode('delete-email-2fa')
                        .then(() => toast.success(t('stepUp.emailSent')))
                        .catch((err) => toast.error(mapApiError(err).message))
                    }
                  >
                    {t('auth.sendEmailCode')}
                  </Button>
                )}
              </div>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDisableOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" variant="destructive" disabled={disabling2fa}>
                {disabling2fa && <Loader2 className="size-4 animate-spin" />}
                {t('common.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
