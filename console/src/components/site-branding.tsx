import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { normalizeConsoleLocale } from '@/lib/i18n'
import { usePublicSiteConfig } from '@/lib/site-config'

export function SiteBranding() {
  const config = usePublicSiteConfig()
  const { i18n, t } = useTranslation()

  useEffect(() => {
    document.documentElement.lang = normalizeConsoleLocale(i18n.language)
  }, [i18n.language])

  useEffect(() => {
    if (!config) return
    document.title = [config.siteName || t('brand'), t('brandSub')].join(' · ')
    const icon = document.querySelector<HTMLLinkElement>('link[data-site-icon]')
    if (config.faviconUrl) {
      const link = icon || document.createElement('link')
      link.rel = 'icon'
      link.href = config.faviconUrl
      link.dataset.siteIcon = ''
      if (!icon) document.head.appendChild(link)
    } else {
      icon?.remove()
    }
    if (config.defaultLocale && !localStorage.getItem('kanri-console-locale')) {
      const locale = normalizeConsoleLocale(config.defaultLocale)
      if (locale !== i18n.language) void i18n.changeLanguage(locale)
    }
  }, [config, i18n, t])
  return null
}

export function SiteFooter() {
  const config = usePublicSiteConfig()
  if (!config?.customFooterText && !config?.supportEmail) return null
  return (
    <footer className='flex flex-wrap justify-center gap-x-2 p-2 text-xs text-muted-foreground'>
      {config.customFooterText && <span>{config.customFooterText}</span>}
      {config.supportEmail && (
        <a className='underline' href={'mailto:' + config.supportEmail}>{config.supportEmail}</a>
      )}
    </footer>
  )
}
