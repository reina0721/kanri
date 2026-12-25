import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { searchUserDirectory } from '@/lib/api/directory'
import type { DirectoryUserCard } from '@kanri/contracts-sdk'
import { useDebounce } from '@/lib/useDebounce'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Loader2, Search, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface EmployeePickerProps {
  value: DirectoryUserCard | null
  onChange: (user: DirectoryUserCard | null) => void
  placeholder?: string
  allowClear?: boolean
  testId?: string
}

export function EmployeePicker({
  value,
  onChange,
  placeholder,
  allowClear = true,
  testId,
}: EmployeePickerProps) {
  const { t } = useTranslation('kanri')
  const portal = useSiteConfigStore((s) => s.config.portal)
  const upsertUsers = useUserDirectoryStore((s) => s.upsertUsers)

  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [results, setResults] = useState<DirectoryUserCard[]>([])

  const debounced = useDebounce(query, portal.searchDebounceMs || 250)

  useEffect(() => {
    if (!open || !portal.directorySearchEnabled) return
    const ctrl = new AbortController()
    setLoading(true)
    searchUserDirectory({ q: debounced.trim(), page: 1, pageSize: 15, signal: ctrl.signal })
      .then((res) => {
        if (ctrl.signal.aborted) return
        setResults(res.items)
        upsertUsers(res.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setResults([])
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [open, debounced, portal.directorySearchEnabled, upsertUsers])

  if (!portal.directorySearchEnabled) {
    return (
      <p className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
        {t('acl.directoryDisabled')}
      </p>
    )
  }

  if (value) {
    const label = value.nickname || value.username
    return (
      <div className="flex items-center justify-between gap-2 rounded-md border bg-background px-2.5 py-1.5 text-sm">
        <div className="flex items-center gap-2 min-w-0">
          <Avatar className="h-6 w-6 shrink-0">
            {value.avatar && <AvatarImage src={resolveApiUrl(value.avatar)} alt={label} />}
            <AvatarFallback className="text-[10px]">{label[0]?.toUpperCase()}</AvatarFallback>
          </Avatar>
          <div className="min-w-0">
            <p className="truncate text-xs font-medium">{label}</p>
            <p className="truncate text-[11px] text-muted-foreground">
              {[value.department, value.jobTitle, value.email].filter(Boolean).join(' · ') ||
                `@${value.username}`}
            </p>
          </div>
        </div>
        {allowClear && (
          <button
            type="button"
            onClick={() => {
              onChange(null)
              setQuery('')
            }}
            className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
            aria-label={t('common.close')}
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
        <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" />
        <Input
          value={query}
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

      {open && (
        <div className="absolute left-0 right-0 z-50 mt-1 max-h-56 overflow-y-auto rounded-lg border bg-popover p-1 shadow-md custom-scrollbar">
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
              const label = user.nickname || user.username
              return (
                <button
                  key={user.accountId}
                  type="button"
                  onMouseDown={(e) => {
                    e.preventDefault()
                    onChange(user)
                    setOpen(false)
                    setQuery('')
                  }}
                  className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left hover:bg-accent transition-colors"
                >
                  <Avatar className="h-6 w-6 shrink-0">
                    {user.avatar && <AvatarImage src={resolveApiUrl(user.avatar)} alt={label} />}
                    <AvatarFallback className="text-[10px]">
                      {label[0]?.toUpperCase()}
                    </AvatarFallback>
                  </Avatar>
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-xs font-medium text-foreground">{label}</p>
                    <p className="truncate text-[11px] text-muted-foreground">
                      {[user.department, user.jobTitle, user.email].filter(Boolean).join(' · ') ||
                        `@${user.username}`}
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
