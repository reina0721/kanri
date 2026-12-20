import { Link } from '@tanstack/react-router'
import { BookOpenCheck, ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { SiteFooter } from '@/components/site-branding'
import { usePublicSiteConfig } from '@/lib/site-config'
import { useLayout } from '@/context/layout-provider'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from '@/components/ui/sidebar'
import { useKanriNavGroups } from './data/sidebar-data'
import { NavGroup } from './nav-group'
import { NavUser } from './nav-user'

const deploymentWebUrl =
  document.querySelector<HTMLMetaElement>('meta[name="kanri-web-url"]')?.content

const fallbackWebUrl =
  typeof window !== 'undefined'
    ? `${window.location.protocol}//${window.location.hostname}:5173`
    : 'http://localhost:5173'

const WEB_APP_URL =
  (import.meta.env.VITE_WEB_URL as string | undefined) || fallbackWebUrl

export function AppSidebar() {
  const { t } = useTranslation()
  const { collapsible, variant } = useLayout()
  const site = usePublicSiteConfig()
  const navGroups = useKanriNavGroups()

  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size='lg' asChild>
              <Link to='/'>
                <div className='flex aspect-square size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground'>
                  {site?.logoUrl ? <img src={site.logoUrl} alt='' className='size-8 object-contain' /> : <BookOpenCheck className='size-4' />}
                </div>
                <div className='grid flex-1 text-start text-sm leading-tight'>
                  <span className='truncate font-semibold'>{site?.siteName || t('brand')}</span>
                  <span className='truncate text-xs text-muted-foreground'>
                    {site?.siteTagline || t('brandSub')}
                  </span>
                </div>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        {navGroups.map((props) => (
          <NavGroup key={props.title} {...props} />
        ))}
      </SidebarContent>

      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip={t('nav.openWeb')}>
              <a href={deploymentWebUrl || site?.publicBaseUrl || WEB_APP_URL} target='_blank' rel='noopener noreferrer'>
                <ExternalLink className='size-4' />
                <span>{t('nav.openWeb')}</span>
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        <SiteFooter />
        <NavUser />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
