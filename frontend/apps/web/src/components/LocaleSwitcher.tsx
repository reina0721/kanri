'use client'

import { Globe, Check, Moon, Sun, Monitor } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { SUPPORTED_LOCALES, switchLocale } from '@/i18n'
import { useWorkspaceUiStore, type ThemeMode } from '@/stores/ui'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

export function LocaleSwitcher({ compact = false }: { compact?: boolean }) {
  const { t, i18n } = useTranslation('kanri')
  const current = SUPPORTED_LOCALES.find((l) => l.code === i18n.language) ?? SUPPORTED_LOCALES[0]

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size={compact ? 'icon-sm' : 'sm'}
          className="gap-1.5"
          aria-label={t('a11y.switchLanguage')}
        >
          <Globe className="size-4 text-muted-foreground" />
          {!compact && <span className="text-xs">{current.name}</span>}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {SUPPORTED_LOCALES.map((loc) => (
          <DropdownMenuItem
            key={loc.code}
            onClick={() => void switchLocale(loc.code, true)}
            className="justify-between"
          >
            <span>{loc.name}</span>
            {i18n.language === loc.code && <Check className="size-3.5 text-primary" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function ThemeToggle() {
  const { t } = useTranslation('kanri')
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)

  const icon =
    themeMode === 'dark' ? (
      <Moon className="size-4 text-muted-foreground" />
    ) : themeMode === 'system' ? (
      <Monitor className="size-4 text-muted-foreground" />
    ) : (
      <Sun className="size-4 text-muted-foreground" />
    )

  const options: Array<{ id: ThemeMode; label: string; icon: React.ReactNode }> = [
    { id: 'light', label: t('shell.theme.light'), icon: <Sun className="size-3.5" /> },
    { id: 'dark', label: t('shell.theme.dark'), icon: <Moon className="size-3.5" /> },
    { id: 'system', label: t('shell.theme.system'), icon: <Monitor className="size-3.5" /> },
  ]

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={t('settings.themeLabel')}>
          {icon}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {options.map((opt) => (
          <DropdownMenuItem
            key={opt.id}
            onClick={() => setThemeMode(opt.id)}
            className="justify-between"
          >
            <span className="flex items-center gap-2">
              {opt.icon}
              {opt.label}
            </span>
            {themeMode === opt.id && <Check className="size-3.5 text-primary" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
