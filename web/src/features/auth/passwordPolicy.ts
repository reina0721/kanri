import type { PublicSiteConfig } from '@kanri/contracts-sdk'

export interface PasswordPolicyRule {
  id: string
  ok: boolean
  label: string
}

export function evaluatePasswordPolicy(
  password: string,
  authCfg: PublicSiteConfig['auth'],
  t: (key: string, opts?: Record<string, unknown>) => string,
): PasswordPolicyRule[] {
  const min = authCfg.passwordMinLength || 8
  const rules: PasswordPolicyRule[] = [
    {
      id: 'minLength',
      ok: password.length >= min,
      label: t('auth.passwordRuleMinLength', { min }),
    },
  ]
  if (authCfg.passwordRequireUppercase) {
    rules.push({
      id: 'uppercase',
      ok: /[A-Z]/.test(password),
      label: t('auth.passwordRuleUpper'),
    })
  }
  if (authCfg.passwordRequireLowercase) {
    rules.push({
      id: 'lowercase',
      ok: /[a-z]/.test(password),
      label: t('auth.passwordRuleLower'),
    })
  }
  if (authCfg.passwordRequireDigit) {
    rules.push({
      id: 'digit',
      ok: /\d/.test(password),
      label: t('auth.passwordRuleDigit'),
    })
  }
  if (authCfg.passwordRequireSymbol) {
    rules.push({
      id: 'symbol',
      ok: /[^A-Za-z0-9]/.test(password),
      label: t('auth.passwordRuleSymbol'),
    })
  }
  return rules
}

export function isPasswordPolicySatisfied(
  password: string,
  authCfg: PublicSiteConfig['auth'],
): boolean {
  const min = authCfg.passwordMinLength || 8
  if (password.length < min) return false
  if (authCfg.passwordRequireUppercase && !/[A-Z]/.test(password)) return false
  if (authCfg.passwordRequireLowercase && !/[a-z]/.test(password)) return false
  if (authCfg.passwordRequireDigit && !/\d/.test(password)) return false
  if (authCfg.passwordRequireSymbol && !/[^A-Za-z0-9]/.test(password)) return false
  return true
}
