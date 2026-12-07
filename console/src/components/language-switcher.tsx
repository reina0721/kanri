import { Check, Globe } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  CONSOLE_LOCALES,
  changeConsoleLocale,
  type ConsoleLocale,
} from '@/lib/i18n'

export function LanguageSwitcher() {
  const { i18n } = useTranslation()
  const active = CONSOLE_LOCALES.find((l) => l.code === i18n.language) ?? CONSOLE_LOCALES[0]

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant='ghost'
          size='sm'
          className='h-8 gap-1.5 px-2 text-xs font-medium'
          data-testid='console-lang-switcher'
        >
          <Globe className='size-3.5' />
          <span className='hidden sm:inline'>{active.name}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end'>
        {CONSOLE_LOCALES.map((loc) => (
          <DropdownMenuItem
            key={loc.code}
            onClick={() => void changeConsoleLocale(loc.code as ConsoleLocale)}
            className='cursor-pointer justify-between gap-4'
            data-testid={`console-lang-${loc.code}`}
          >
            <span>{loc.name}</span>
            {active.code === loc.code && <Check className='size-3.5 text-primary' />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
