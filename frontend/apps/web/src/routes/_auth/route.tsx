import { Outlet, createFileRoute } from '@tanstack/react-router'
import { BookOpenCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useBootstrap } from '@/providers/AppProviders'
import { LocaleSwitcher, ThemeToggle } from '@/components/LocaleSwitcher'

function AuthLayout() {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const brandName = siteConfig.siteName?.trim() || t('brand')

  return (
    <div className="relative flex min-h-dvh flex-col bg-gradient-to-b from-background via-background to-muted/40">
      <header className="flex items-center justify-between px-4 py-3 sm:px-6">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <span className="flex size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground shadow-xs">
            <BookOpenCheck className="size-4" />
          </span>
          <span className="truncate">{brandName}</span>
        </div>
        <div className="flex items-center gap-1">
          <LocaleSwitcher />
          <ThemeToggle />
        </div>
      </header>

      <main className="flex flex-1 items-center justify-center px-4 py-8">
        <div className="w-full max-w-md">
          <Outlet />
        </div>
      </main>

      {(siteConfig.customFooterText || siteConfig.icpNumber) && (
        <footer className="px-4 py-4 text-center text-xs text-muted-foreground">
          {siteConfig.customFooterText && <span>{siteConfig.customFooterText}</span>}
          {siteConfig.customFooterText && siteConfig.icpNumber && <span className="mx-2">·</span>}
          {siteConfig.icpNumber && <span>{siteConfig.icpNumber}</span>}
        </footer>
      )}
    </div>
  )
}

export const Route = createFileRoute('/_auth')({
  component: AuthLayout,
})
