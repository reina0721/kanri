'use client'

import { Megaphone, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn } from '@/lib/utils'

function isSafeLinkUrl(raw?: string): boolean {
  if (!raw) return false
  const trimmed = raw.trim()
  return trimmed.startsWith('/') || /^https?:\/\//i.test(trimmed)
}

export function AnnouncementBanner() {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const dismissed = useWorkspaceUiStore((s) => s.announcementDismissed)
  const dismiss = useWorkspaceUiStore((s) => s.dismissAnnouncement)

  const ann = siteConfig.announcement
  const enabled = Boolean(siteConfig.announcementEnabled || ann?.enabled)
  const dismissible = ann?.dismissible ?? true

  if (!enabled || (dismissible && dismissed)) return null

  const title = ann?.title?.trim() || ''
  const message =
    ann?.message?.trim() ||
    siteConfig.portal.announcementText?.trim() ||
    siteConfig.announcementText?.trim() ||
    ''
  if (!title && !message) return null

  const level = ann?.level || 'info'
  const toneClass =
    level === 'danger' || level === 'critical'
      ? 'border-destructive/30 bg-destructive/10 text-destructive'
      : level === 'warning'
        ? 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-300'
        : 'border-primary/20 bg-primary/8 text-foreground'

  const linkUrl = isSafeLinkUrl(ann?.linkUrl) ? ann?.linkUrl?.trim() : undefined

  return (
    <div
      className={cn(
        'flex items-center justify-between gap-3 border-b px-4 py-2 text-xs',
        toneClass,
      )}
      data-testid="announcement-banner"
    >
      <div className="flex min-w-0 items-center gap-2">
        <Megaphone className="size-3.5 shrink-0" />
        {title && <span className="truncate font-medium">{title}</span>}
        {message && (
          <span className={cn('truncate', title ? 'opacity-85' : 'font-medium')}>
            {message}
          </span>
        )}
        {linkUrl && (
          <a
            href={linkUrl}
            target={/^https?:\/\//i.test(linkUrl) ? '_blank' : undefined}
            rel={/^https?:\/\//i.test(linkUrl) ? 'noopener noreferrer' : undefined}
            className="shrink-0 font-medium underline underline-offset-2 hover:opacity-80"
          >
            {ann?.linkLabel?.trim() || t('common.open')}
          </a>
        )}
      </div>
      {dismissible && (
        <button
          type="button"
          onClick={dismiss}
          aria-label={t('shell.workspace.announcementDismiss')}
          className="rounded p-0.5 opacity-70 hover:opacity-100 cursor-pointer"
        >
          <X className="size-3.5" />
        </button>
      )}
    </div>
  )
}
