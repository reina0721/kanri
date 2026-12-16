import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ArrowRight, ChevronDown, ChevronUp, KeyRound, Network, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

const STORAGE_KEY = 'kanri.console.accessModelBannerCollapsed'

export type AccessPlane = 'teams' | 'rbac' | 'acl'

interface AccessModelBannerProps {
  active: AccessPlane
}

function readInitialCollapsed(): boolean {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === '0') return false
    if (saved === '1') return true
    // Compact single-row pill mode by default so primary content owns the viewport.
    return true
  } catch {
    return true
  }
}

export function AccessModelBanner({ active }: AccessModelBannerProps) {
  const { t } = useTranslation()
  const [collapsed, setCollapsed] = useState<boolean>(readInitialCollapsed)

  const toggle = () => {
    setCollapsed((prev) => {
      const next = !prev
      try {
        localStorage.setItem(STORAGE_KEY, next ? '1' : '0')
      } catch {
        // ignore storage errors
      }
      return next
    })
  }

  const planes: Array<{
    key: AccessPlane
    layer: string
    to: '/teams' | '/rbac' | '/acl'
    icon: typeof Network
    title: string
    summary: string
  }> = [
    {
      key: 'teams',
      layer: 'L1',
      to: '/teams',
      icon: Network,
      title: t('accessModel.teamsTitle'),
      summary: t('accessModel.teamsDesc'),
    },
    {
      key: 'rbac',
      layer: 'L2',
      to: '/rbac',
      icon: KeyRound,
      title: t('accessModel.rbacTitle'),
      summary: t('accessModel.rbacDesc'),
    },
    {
      key: 'acl',
      layer: 'L3',
      to: '/acl',
      icon: ShieldCheck,
      title: t('accessModel.aclTitle'),
      summary: t('accessModel.aclDesc'),
    },
  ]

  return (
    <div
      className='min-w-0 overflow-hidden rounded-lg border bg-muted/20 px-3.5 py-2 text-xs'
      data-testid='access-model-banner'
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
          <span className='mr-1 font-semibold text-foreground'>{t('accessModel.heading')}</span>
          {planes.map((plane, idx) => {
            const Icon = plane.icon
            const isActive = plane.key === active
            return (
              <div key={plane.key} className='flex items-center gap-1.5'>
                <Link
                  to={plane.to}
                  className={cn(
                    'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors',
                    isActive
                      ? 'border-primary/60 bg-primary/10 text-primary'
                      : 'border-border/70 bg-background/80 text-muted-foreground hover:border-primary/40 hover:text-foreground',
                  )}
                >
                  <span className='font-mono text-[10px] opacity-80'>{plane.layer}</span>
                  <Icon className='size-3' />
                  <span>{plane.title}</span>
                </Link>
                {idx < planes.length - 1 && (
                  <ArrowRight className='size-3 shrink-0 text-muted-foreground/50' />
                )}
              </div>
            )
          })}
        </div>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='h-6 shrink-0 gap-1 px-2 text-[11px] text-muted-foreground'
          onClick={toggle}
          data-testid='access-model-banner-toggle'
        >
          <span>{collapsed ? t('accessModel.expand') : t('accessModel.collapse')}</span>
          {collapsed ? <ChevronDown className='size-3.5' /> : <ChevronUp className='size-3.5' />}
        </Button>
      </div>

      {!collapsed && (
        <div className='mt-2.5 grid min-w-0 gap-2 md:grid-cols-3'>
          {planes.map((plane, idx) => {
            const Icon = plane.icon
            const isActive = plane.key === active
            return (
              <div key={plane.key} className='flex min-w-0 items-stretch gap-1.5'>
                <Link
                  to={plane.to}
                  className={cn(
                    'flex min-w-0 flex-1 flex-col gap-1 rounded-md border p-2.5 transition-colors',
                    isActive
                      ? 'border-primary/60 bg-primary/5 shadow-xs'
                      : 'border-border/70 bg-background/80 hover:border-primary/40 hover:bg-muted/40',
                  )}
                >
                  <div className='flex min-w-0 items-center justify-between gap-1.5'>
                    <div className='flex min-w-0 items-center gap-1.5 font-semibold text-foreground'>
                      <Badge
                        variant={isActive ? 'default' : 'secondary'}
                        className='h-4 shrink-0 px-1.5 text-[10px]'
                      >
                        {plane.layer}
                      </Badge>
                      <Icon className='size-3.5 shrink-0 text-primary' />
                      <span className='truncate'>{plane.title}</span>
                    </div>
                    {isActive && (
                      <span className='shrink-0 text-[10px] font-medium text-primary'>
                        {t('accessModel.current')}
                      </span>
                    )}
                  </div>
                  <p className='break-words text-[11px] leading-relaxed text-muted-foreground'>
                    {plane.summary}
                  </p>
                </Link>
                {idx < planes.length - 1 && (
                  <div className='hidden shrink-0 items-center text-muted-foreground/60 md:flex'>
                    <ArrowRight className='size-3.5' />
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
