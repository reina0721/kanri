'use client'

import './i18n'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, Search, X } from 'lucide-react'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Input } from '@/components/ui/input'
import { resolveApiUrl } from '@/lib/api/client'
import { useBootstrap } from '@/providers/AppProviders'
import { searchUserDirectory } from './api'
import { upsertCachedUsers } from './userCache'
import type { DirectoryUserCard } from './types'

export interface EmployeePickerProps {
  value: DirectoryUserCard | null
  onChange: (user: DirectoryUserCard | null) => void
  placeholder?: string
  allowClear?: boolean
  disabled?: boolean
  testId?: string
}

export function EmployeePicker({
  value,
  onChange,
  placeholder,
  allowClear = true,
  disabled = false,
  testId,
}: EmployeePickerProps) {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const directoryEnabled = siteConfig.portal.directorySearchEnabled ?? true
  const debounceMs = siteConfig.portal.searchDebounceMs || 220

  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [results, setResults] = useState<DirectoryUserCard[]>([])

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query.trim()), debounceMs)
    return () => window.clearTimeout(timer)
  }, [query, debounceMs])

  useEffect(() => {
    if (!open || !directoryEnabled || disabled) return
    const ctrl = new AbortController()
    setLoading(true)
    searchUserDirectory({ q: debouncedQuery, page: 1, pageSize: 15, signal: ctrl.signal })
      .then((res) => {
        if (ctrl.signal.aborted) return
        setResults(res.items)
        upsertCachedUsers(res.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setResults([])
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, debouncedQuery, directoryEnabled, disabled])

  if (!directoryEnabled) {
    return (
      <p className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
        {t('acl.directoryDisabled')}
      </p>
    )
  }

  if (value) {
    const label = value.nickname?.trim() || value.username
    const sub = [value.department, value.jobTitle, value.email].filter(Boolean).join(' · ')
    return (
      <div className="flex items-center justify-between gap-2 rounded-md border bg-background px-2.5 py-1.5 text-sm">
        <div className="flex min-w-0 items-center gap-2">
          <Avatar className="size-6 shrink-0">
            {value.avatar && <AvatarImage src={resolveApiUrl(value.avatar)} alt={label} />}
            <AvatarFallback className="text-[10px]">
              {label[0]?.toUpperCase() || '?'}
            </AvatarFallback>
          </Avatar>
          <div className="min-w-0">
            <p className="truncate text-xs font-medium text-foreground">{label}</p>
            <p className="truncate text-[11px] text-muted-foreground">
              {sub || `@${value.username}`}
            </p>
          </div>
        </div>
        {allowClear && !disabled && (
          <button
            type="button"
            onClick={() => {
              onChange(null)
              setQuery('')
            }}
            className="rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            aria-label={t('common.clear')}
          >
            <X className="size-3.5" />
          </button>
        )}
      </div>
    )
  }

  return (
    <div className="relative">
      <div className="relative">
        <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={query}
          disabled={disabled}
          onFocus={() => setOpen(true)}
          onBlur={() => window.setTimeout(() => setOpen(false), 180)}
          onChange={(e) => {
            setQuery(e.target.value)
            setOpen(true)
          }}
          placeholder={placeholder || t('acl.searchEmployeePlaceholder')}
          className="h-9 pl-8 text-xs"
          data-testid={testId}
        />
      </div>

      {open && !disabled && (
        <div
          role="listbox"
          className="absolute left-0 right-0 z-50 mt-1 max-h-56 overflow-y-auto rounded-lg border bg-popover p-1 shadow-lg"
        >
          {loading ? (
            <div className="flex items-center justify-center py-4 text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
            </div>
          ) : results.length === 0 ? (
            <p className="py-4 text-center text-xs text-muted-foreground">
              {t('acl.noMatchingEmployee')}
            </p>
          ) : (
            results.map((user) => {
              const label = user.nickname?.trim() || user.username
              const sub = [user.department, user.jobTitle, user.email].filter(Boolean).join(' · ')
              return (
                <button
                  key={user.accountId}
                  type="button"
                  role="option"
                  aria-selected={false}
                  onMouseDown={(e) => {
                    e.preventDefault()
                    onChange(user)
                    setOpen(false)
                    setQuery('')
                  }}
                  className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-accent"
                >
                  <Avatar className="size-6 shrink-0">
                    {user.avatar && <AvatarImage src={resolveApiUrl(user.avatar)} alt={label} />}
                    <AvatarFallback className="text-[10px]">
                      {label[0]?.toUpperCase() || '?'}
                    </AvatarFallback>
                  </Avatar>
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-xs font-medium text-foreground">{label}</p>
                    <p className="truncate text-[11px] text-muted-foreground">
                      {sub || `@${user.username}`}
                    </p>
                  </div>
                </button>
              )
            })
          )}
        </div>
      )}
    </div>
  )
}
