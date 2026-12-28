'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { AtSign, Briefcase, Building2, Check, Copy, Mail } from 'lucide-react'
import { toast } from 'sonner'
import { useBootstrap } from '@/providers/AppProviders'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import './i18n'
import {
  cacheEmployeeProfile,
  fetchEmployeeProfile,
  getCachedEmployeeProfile,
  type EmployeeDirectoryProfile,
} from './employeeProfileApi'

export interface EmployeeProfileCardProps {
  accountId?: string
  uid?: number
  username?: string
  fallbackName?: string
  children: React.ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
  align?: 'start' | 'center' | 'end'
  openDelayMs?: number
  closeDelayMs?: number
  className?: string
}

// Shared hot-handoff cooldown across adjacent EmployeeProfileCards (Rauno/Emil ergonomics)
let lastCardClosedAt = 0
const HOT_HANDOFF_WINDOW_MS = 400

function isInteractiveChild(node: React.ReactNode): boolean {
  if (!React.isValidElement(node)) return false
  if (typeof node.type === 'string') {
    return node.type === 'button' || node.type === 'a' || node.type === 'input'
  }
  return false
}

function deriveInitials(name: string): string {
  const clean = name.trim()
  if (!clean) return 'U'
  const parts = clean.split(/\s+/).filter(Boolean)
  if (parts.length >= 2) {
    return `${parts[0]![0] ?? ''}${parts[1]![0] ?? ''}`.toUpperCase()
  }
  return clean.slice(0, 2).toUpperCase()
}

export function EmployeeProfileCard({
  accountId,
  uid,
  username,
  fallbackName,
  children,
  side = 'bottom',
  align = 'start',
  openDelayMs = 260,
  closeDelayMs = 180,
  className,
}: EmployeeProfileCardProps) {
  const { t } = useTranslation('kanri')
  const { profile: currentUser, siteConfig } = useBootstrap()

  const [open, setOpen] = useState(false)
  const [pinnedOpen, setPinnedOpen] = useState(false)
  const [copiedField, setCopiedField] = useState<'mention' | 'email' | null>(null)

  const openTimerRef = useRef<number | null>(null)
  const closeTimerRef = useRef<number | null>(null)
  const copiedTimerRef = useRef<number | null>(null)

  const clearHoverTimers = useCallback(() => {
    if (openTimerRef.current !== null) {
      window.clearTimeout(openTimerRef.current)
      openTimerRef.current = null
    }
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current)
      closeTimerRef.current = null
    }
  }, [])

  useEffect(() => {
    return () => {
      clearHoverTimers()
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current)
      }
    }
  }, [clearHoverTimers])

  const normalizedUsername = useMemo(
    () => (username || '').trim().replace(/^@+/, ''),
    [username],
  )
  const cleanAccountId = accountId?.trim() || undefined
  const validUid = typeof uid === 'number' && uid > 0 ? uid : undefined

  const selfProfileMatch = useMemo<EmployeeDirectoryProfile | null>(() => {
    if (!currentUser) return null
    const matchesAccount = Boolean(cleanAccountId && currentUser.accountId === cleanAccountId)
    const matchesUid = Boolean(validUid && currentUser.uid === validUid)
    const matchesUsername = Boolean(
      normalizedUsername &&
        currentUser.username &&
        currentUser.username.toLowerCase() === normalizedUsername.toLowerCase(),
    )
    if (!matchesAccount && !matchesUid && !matchesUsername) return null
    return cacheEmployeeProfile({
      accountId: currentUser.accountId,
      uid: currentUser.uid,
      username: currentUser.username,
      nickname: currentUser.nickname,
      avatar: currentUser.avatar,
      department: currentUser.department,
      jobTitle: currentUser.jobTitle,
      email: currentUser.email,
      signature: currentUser.signature,
    })
  }, [cleanAccountId, currentUser, normalizedUsername, validUid])

  const showEmail = Boolean(siteConfig.portal.directoryShowEmail)
  const directorySearchEnabled = siteConfig.portal.directorySearchEnabled !== false
  const hasLookupKey = Boolean(cleanAccountId || validUid || normalizedUsername)

  const cachedInitial = useMemo(
    () =>
      selfProfileMatch ??
      getCachedEmployeeProfile({
        accountId: cleanAccountId,
        uid: validUid,
        username: normalizedUsername || undefined,
      }),
    [cleanAccountId, normalizedUsername, selfProfileMatch, validUid],
  )

  const profileQuery = useQuery({
    queryKey: [
      'shell-power',
      'employee-profile',
      cleanAccountId ?? '',
      validUid ?? 0,
      normalizedUsername.toLowerCase(),
      showEmail ? 'email' : 'no-email',
    ],
    queryFn: ({ signal }) =>
      fetchEmployeeProfile(
        {
          accountId: cleanAccountId,
          uid: validUid,
          username: normalizedUsername || undefined,
          includeEmail: showEmail,
          directorySearchEnabled,
        },
        signal,
      ),
    enabled: open && hasLookupKey && !selfProfileMatch,
    initialData: cachedInitial,
    staleTime: 5 * 60_000,
    gcTime: 15 * 60_000,
  })

  const resolved = selfProfileMatch ?? profileQuery.data ?? cachedInitial ?? null
  const isLoading = open && !resolved && profileQuery.isFetching

  const displayName =
    resolved?.nickname?.trim() ||
    resolved?.username?.trim() ||
    fallbackName?.trim() ||
    normalizedUsername ||
    (cleanAccountId ? cleanAccountId.slice(0, 8) : t('shellPower.employeeCard.unknownUser'))

  const handleText = resolved?.username?.trim() || normalizedUsername
  const visibleEmail = showEmail ? resolved?.email?.trim() : undefined

  const scheduleOpen = useCallback(() => {
    clearHoverTimers()
    if (open) return
    const isHot = Date.now() - lastCardClosedAt < HOT_HANDOFF_WINDOW_MS
    if (isHot || openDelayMs <= 0) {
      setOpen(true)
      return
    }
    openTimerRef.current = window.setTimeout(() => {
      openTimerRef.current = null
      setOpen(true)
    }, openDelayMs)
  }, [clearHoverTimers, open, openDelayMs])

  const scheduleClose = useCallback(() => {
    if (pinnedOpen) return
    clearHoverTimers()
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null
      lastCardClosedAt = Date.now()
      setOpen(false)
    }, closeDelayMs)
  }, [clearHoverTimers, closeDelayMs, pinnedOpen])

  const handlePointerEnter = useCallback(
    (e: React.PointerEvent) => {
      if (e.pointerType !== 'mouse') return
      scheduleOpen()
    },
    [scheduleOpen],
  )

  const handlePointerLeave = useCallback(
    (e: React.PointerEvent) => {
      if (e.pointerType !== 'mouse') return
      scheduleClose()
    },
    [scheduleClose],
  )

  const handleOpenChange = useCallback(
    (nextOpen: boolean) => {
      clearHoverTimers()
      setOpen(nextOpen)
      if (!nextOpen) {
        setPinnedOpen(false)
        lastCardClosedAt = Date.now()
      }
    },
    [clearHoverTimers],
  )

  const handleTriggerClick = useCallback(
    (e?: React.MouseEvent) => {
      e?.stopPropagation()
      clearHoverTimers()
      setPinnedOpen((prev) => {
        const next = !open || !prev
        setOpen(next)
        return next
      })
    },
    [clearHoverTimers, open],
  )

  const triggerCopyFeedback = useCallback((kind: 'mention' | 'email') => {
    setCopiedField(kind)
    if (copiedTimerRef.current !== null) {
      window.clearTimeout(copiedTimerRef.current)
    }
    copiedTimerRef.current = window.setTimeout(() => {
      copiedTimerRef.current = null
      setCopiedField(null)
    }, 1800)
  }, [])

  const handleCopyMention = useCallback(() => {
    const mention = `@${handleText || displayName}`
    copyTextToClipboard(mention)
    triggerCopyFeedback('mention')
    toast.success(t('shellPower.employeeCard.mentionCopied', { mention }))
  }, [displayName, handleText, t, triggerCopyFeedback])

  const handleCopyEmail = useCallback(() => {
    if (!visibleEmail) return
    copyTextToClipboard(visibleEmail)
    triggerCopyFeedback('email')
    toast.success(t('shellPower.employeeCard.emailCopied'))
  }, [t, triggerCopyFeedback, visibleEmail])

  const childIsInteractive = isInteractiveChild(children)

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <span
          role={childIsInteractive ? undefined : 'button'}
          tabIndex={childIsInteractive ? undefined : 0}
          onPointerEnter={handlePointerEnter}
          onPointerLeave={handlePointerLeave}
          onClick={(e) => handleTriggerClick(e)}
          onKeyDown={
            childIsInteractive
              ? undefined
              : (e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    handleTriggerClick()
                  }
                }
          }
          data-testid="employee-profile-trigger"
          className={cn(
            'inline-flex max-w-full cursor-pointer items-center align-baseline rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            className,
          )}
        >
          {children}
        </span>
      </PopoverTrigger>

      <PopoverContent
        side={side}
        align={align}
        sideOffset={8}
        onPointerEnter={handlePointerEnter}
        onPointerLeave={handlePointerLeave}
        onOpenAutoFocus={(e) => {
          // Hovering a name should never steal keyboard focus from the active editor or grid
          if (!pinnedOpen) e.preventDefault()
        }}
        data-testid="employee-profile-card"
        className="w-80 overflow-hidden p-0 shadow-xl"
      >
        {/* Subtle header backdrop */}
        <div className="bg-gradient-to-br from-primary/10 via-primary/5 to-transparent px-4 pt-4 pb-3">
          {isLoading ? (
            <div className="flex items-center gap-3">
              <Skeleton className="size-12 shrink-0 rounded-full" />
              <div className="min-w-0 flex-1 space-y-2">
                <Skeleton className="h-4 w-28" />
                <Skeleton className="h-3 w-20" />
              </div>
            </div>
          ) : (
            <div className="flex items-start gap-3">
              <Avatar className="size-12 shrink-0 ring-2 ring-background shadow-xs">
                {resolved?.avatar && <AvatarImage src={resolved.avatar} alt={displayName} />}
                <AvatarFallback className="text-sm font-semibold">
                  {deriveInitials(displayName)}
                </AvatarFallback>
              </Avatar>

              <div className="min-w-0 flex-1 pt-0.5">
                <div className="flex items-center gap-1.5">
                  <p className="truncate text-sm font-semibold text-foreground">{displayName}</p>
                  {typeof resolved?.uid === 'number' && resolved.uid > 0 && (
                    <Badge
                      variant="secondary"
                      className="tabular-nums shrink-0 px-1.5 py-0 text-[10px] font-medium"
                    >
                      #{resolved.uid}
                    </Badge>
                  )}
                </div>
                {handleText && (
                  <p className="truncate font-mono text-xs text-muted-foreground">@{handleText}</p>
                )}
              </div>
            </div>
          )}
        </div>

        {/* Profile details */}
        <div className="space-y-2.5 px-4 py-3 text-xs">
          {isLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-3.5 w-4/5" />
              <Skeleton className="h-3.5 w-3/5" />
            </div>
          ) : (
            <>
              {(resolved?.department || resolved?.jobTitle || visibleEmail) ? (
                <div className="space-y-2">
                  {resolved?.department && (
                    <div className="flex items-center gap-2 text-foreground">
                      <Building2 className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="shrink-0 text-muted-foreground">
                        {t('shellPower.employeeCard.department')}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-right font-medium">
                        {resolved.department}
                      </span>
                    </div>
                  )}

                  {resolved?.jobTitle && (
                    <div className="flex items-center gap-2 text-foreground">
                      <Briefcase className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="shrink-0 text-muted-foreground">
                        {t('shellPower.employeeCard.jobTitle')}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-right font-medium">
                        {resolved.jobTitle}
                      </span>
                    </div>
                  )}

                  {visibleEmail && (
                    <div className="flex items-center gap-2 text-foreground">
                      <Mail className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1 truncate font-mono text-[11px]">
                        {visibleEmail}
                      </span>
                      <button
                        type="button"
                        onClick={handleCopyEmail}
                        title={t('shellPower.employeeCard.copyEmail')}
                        aria-label={t('shellPower.employeeCard.copyEmail')}
                        className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground cursor-pointer"
                      >
                        {copiedField === 'email' ? (
                          <Check className="size-3.5 text-emerald-600 dark:text-emerald-400" />
                        ) : (
                          <Copy className="size-3" />
                        )}
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <p className="text-muted-foreground">
                  {t('shellPower.employeeCard.directoryHidden')}
                </p>
              )}

              {resolved?.signature && (
                <p className="line-clamp-2 rounded-lg bg-muted/50 px-2.5 py-2 text-[11px] leading-relaxed text-muted-foreground">
                  {resolved.signature}
                </p>
              )}
            </>
          )}
        </div>

        <Separator />

        {/* Footer actions */}
        <div className="flex items-center justify-between gap-2 bg-muted/25 px-3 py-2">
          <Button
            size="sm"
            variant="secondary"
            onClick={handleCopyMention}
            className="h-7 flex-1 gap-1.5 text-xs"
            data-testid="employee-card-copy-mention"
          >
            {copiedField === 'mention' ? (
              <Check className="size-3.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <AtSign className="size-3.5" />
            )}
            <span>{t('shellPower.employeeCard.copyMention')}</span>
          </Button>

          {visibleEmail && (
            <Button size="sm" variant="outline" asChild className="h-7 gap-1.5 text-xs">
              <a href={`mailto:${visibleEmail}`}>
                <Mail className="size-3.5" />
                <span>{t('shellPower.employeeCard.sendEmail')}</span>
              </a>
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
