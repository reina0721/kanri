import { useSiteConfigStore } from '@/stores/siteConfig'
import { CheckCircle2, XCircle } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { evaluatePasswordPolicy } from './passwordPolicy'

export interface PasswordPolicyChecklistProps {
  password: string
  className?: string
}

export function PasswordPolicyChecklist({ password, className }: PasswordPolicyChecklistProps) {
  const { t } = useTranslation('kanri')
  const authCfg = useSiteConfigStore((s) => s.config.auth)

  const checks = useMemo(
    () => evaluatePasswordPolicy(password, authCfg, t),
    [password, authCfg, t],
  )

  return (
    <ul
      className={`space-y-0.5 pt-1 text-[11px] ${className ?? ''}`}
      data-testid="password-policy-checklist"
    >
      {checks.map((chk) => (
        <li
          key={chk.id}
          className={`flex items-center gap-1 ${
            chk.ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-muted-foreground'
          }`}
          data-satisfied={chk.ok ? 'true' : 'false'}
        >
          {chk.ok ? (
            <CheckCircle2 className="size-3 shrink-0" />
          ) : (
            <XCircle className="size-3 shrink-0 opacity-50" />
          )}
          <span>{chk.label}</span>
        </li>
      ))}
    </ul>
  )
}
