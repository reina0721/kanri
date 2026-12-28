import { ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { usePublicSiteConfig } from '@/lib/site-config'
import { resolveWebWorkspaceUrl } from '@/lib/web-url'
import { Button } from '@/components/ui/button'
import { Header } from '@/components/layout/header'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'

export function ConsoleHeader() {
  const { t } = useTranslation()
  const site = usePublicSiteConfig()
  const webUrl = resolveWebWorkspaceUrl(site?.publicBaseUrl)

  return (
    <Header fixed>
      <Search />
      <div className='ms-auto flex items-center gap-2'>
        <Button
          asChild
          variant='outline'
          size='sm'
          className='h-8 gap-1.5 px-2.5 text-xs font-medium'
          title={t('nav.openWeb')}
          data-testid='console-open-web-btn'
        >
          <a href={webUrl} target='_blank' rel='noopener noreferrer'>
            <ExternalLink className='size-3.5' />
            <span className='hidden sm:inline'>{t('nav.openWeb')}</span>
          </a>
        </Button>
        <LanguageSwitcher />
        <ThemeSwitch />
        <ProfileDropdown />
      </div>
    </Header>
  )
}
