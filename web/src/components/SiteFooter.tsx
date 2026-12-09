import { useSiteConfigStore } from '@/stores/siteConfig'

export function SiteFooter() {
  const footer = useSiteConfigStore((s) => s.config.customFooterText)
  const email = useSiteConfigStore((s) => s.config.supportEmail)
  if (!footer && !email) return null
  return (
    <footer className="flex flex-wrap justify-center gap-x-3 px-4 py-3 text-xs text-muted-foreground">
      {footer && <span>{footer}</span>}
      {email && <a href={`mailto:${email}`} className="underline">{email}</a>}
    </footer>
  )
}
