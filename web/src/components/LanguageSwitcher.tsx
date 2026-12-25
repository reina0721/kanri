import { Button } from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useUserSettingsStore } from '@/stores/userSettings'
import { Check, Globe } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export function LanguageSwitcher({ persistRemote = true }: { persistRemote?: boolean }) {
  const { t } = useTranslation('kanri')
  const locale = useUserSettingsStore((s) => s.locale)
  const setLocale = useUserSettingsStore((s) => s.setLocale)

  const current = SUPPORTED_LOCALES.find((l) => l.code === locale) ?? SUPPORTED_LOCALES[0]

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          className="h-8 gap-1.5 px-2 text-xs font-medium"
          aria-label={t('a11y.switchLanguage')}
          data-testid="language-switcher"
        >
          <Globe className="size-3.5" />
          <span className="hidden sm:inline">{current.name}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {SUPPORTED_LOCALES.map((item) => (
          <DropdownMenuItem
            key={item.code}
            onClick={() => void setLocale(item.code, persistRemote)}
            className="cursor-pointer justify-between gap-4"
            data-testid={`lang-option-${item.code}`}
          >
            <span>{item.name}</span>
            {locale === item.code && <Check className="size-3.5 text-primary" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
