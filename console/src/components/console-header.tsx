import { Header } from '@/components/layout/header'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'

export function ConsoleHeader() {
  return (
    <Header fixed>
      <Search />
      <div className='ms-auto flex items-center gap-2'>
        <LanguageSwitcher />
        <ThemeSwitch />
        <ProfileDropdown />
      </div>
    </Header>
  )
}
