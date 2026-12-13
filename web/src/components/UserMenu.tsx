import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { resolveApiUrl } from '@/lib/api/client'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Home, LogOut, Settings, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export default function UserMenu() {
  const { t } = useTranslation('kanri')
  const profile = useSessionStore((s) => s.profile)
  const logout = useSessionStore((s) => s.logout)
  const consoleUrlHint = useSessionStore((s) => s.consoleUrlHint)
  const getConsoleUrl = useSiteConfigStore((s) => s.getConsoleUrl)
  const navigate = useNavigate()

  if (!profile) {
    return (
      <Button size="sm" onClick={() => navigate('/login')}>
        {t('auth.loginButton')}
      </Button>
    )
  }

  const displayName = profile.nickname || profile.username
  const initial = (displayName[0] || 'K').toUpperCase()
  const isAdmin =
    profile.roles?.some((r) => r === 'super_admin' || r === 'admin') ?? false
  const consoleUrl = getConsoleUrl('', consoleUrlHint)

  const handleLogout = async () => {
    await logout()
    navigate('/login', { replace: true })
  }

  return (
    <div className="user-menu">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="user-menu__dropdown-trigger flex items-center gap-2 rounded-full p-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            aria-label={t('a11y.userMenu')}
            data-testid="user-menu-trigger"
          >
            <Avatar className="user-menu__avatar h-8 w-8">
              {profile.avatar && (
                <AvatarImage src={resolveApiUrl(profile.avatar)} alt={displayName} />
              )}
              <AvatarFallback className="user-menu__avatar-fallback text-xs font-semibold">
                {initial}
              </AvatarFallback>
            </Avatar>
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuLabel className="font-normal">
            <div className="flex flex-col space-y-0.5">
              <p className="text-sm font-medium leading-none">{displayName}</p>
              <p className="text-muted-foreground text-xs leading-none">
                {profile.email || `@${profile.username}`}
              </p>
            </div>
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            className="cursor-pointer gap-2"
            onClick={() => navigate('/')}
          >
            <Home className="size-4" />
            <span>{t('workbench.home')}</span>
          </DropdownMenuItem>
          <DropdownMenuItem
            className="cursor-pointer gap-2"
            onClick={() => navigate('/settings')}
            data-testid="user-menu-settings"
          >
            <Settings className="size-4" />
            <span>{t('settings.title')}</span>
          </DropdownMenuItem>
          {isAdmin && (
            <DropdownMenuItem asChild className="cursor-pointer gap-2">
              <a href={consoleUrl} target="_blank" rel="noopener noreferrer">
                <ShieldCheck className="size-4" />
                <span>{t('auth.adminConsole')}</span>
              </a>
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem
            className="cursor-pointer gap-2 text-destructive focus:text-destructive"
            onClick={() => void handleLogout()}
            data-testid="user-menu-logout"
          >
            <LogOut className="size-4" />
            <span>{t('auth.logout')}</span>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
