import { useEffect, useMemo, useRef, useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Check, ChevronsUpDown, Loader2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

export interface RemoteEntityOption {
  value: string
  label: string
  description?: string
  badge?: string
}

export interface RemotePageResult {
  items: RemoteEntityOption[]
  hasMore: boolean
  total?: number
}

type RemotePageFetcher = (params: {
  q: string
  page: number
  pageSize: number
}) => Promise<RemotePageResult>

function useRemoteEntityPages(
  queryKeyPrefix: string,
  fetchPage: RemotePageFetcher,
  search: string,
  pageSize: number,
  enabled: boolean,
) {
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const fetchPageRef = useRef(fetchPage)
  useEffect(() => {
    fetchPageRef.current = fetchPage
  }, [fetchPage])

  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- queryKeyPrefix identifies the remote fetcher; functions are non-serializable in queryKey
  const query = useInfiniteQuery({
    queryKey: ['remote-entity-combobox', queryKeyPrefix, debouncedSearch, pageSize],
    queryFn: ({ pageParam }) =>
      fetchPageRef.current({
        q: debouncedSearch,
        page: typeof pageParam === 'number' ? pageParam : 1,
        pageSize,
      }),
    initialPageParam: 1,
    getNextPageParam: (lastPage, allPages) => (lastPage.hasMore ? allPages.length + 1 : undefined),
    enabled,
    staleTime: 15_000,
  })

  const options = useMemo(() => {
    const seen = new Set<string>()
    const merged: RemoteEntityOption[] = []
    for (const page of query.data?.pages ?? []) {
      for (const item of page.items) {
        if (!seen.has(item.value)) {
          seen.add(item.value)
          merged.push(item)
        }
      }
    }
    return merged
  }, [query.data])

  return { query, options }
}

interface RemoteEntityComboboxProps {
  queryKeyPrefix: string
  fetchPage: RemotePageFetcher
  value: string
  onChange: (value: string, option?: RemoteEntityOption) => void
  selectedLabel?: string
  placeholder?: string
  searchPlaceholder?: string
  emptyText?: string
  pageSize?: number
  disabled?: boolean
  clearable?: boolean
  className?: string
  testId?: string
}

export function RemoteEntityCombobox({
  queryKeyPrefix,
  fetchPage,
  value,
  onChange,
  selectedLabel,
  placeholder,
  searchPlaceholder,
  emptyText,
  pageSize = 20,
  disabled = false,
  clearable = true,
  className,
  testId,
}: RemoteEntityComboboxProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [knownOptions, setKnownOptions] = useState<Record<string, RemoteEntityOption>>({})

  const { query, options } = useRemoteEntityPages(
    queryKeyPrefix,
    fetchPage,
    search,
    pageSize,
    open,
  )

  const resolvedLabel = useMemo(() => {
    if (!value) return ''
    if (selectedLabel?.trim()) return selectedLabel.trim()
    const fromLoaded = options.find((o) => o.value === value)
    if (fromLoaded) return fromLoaded.label
    if (knownOptions[value]) return knownOptions[value].label
    return t('combobox.selectedItem')
  }, [value, selectedLabel, options, knownOptions, t])

  const handleSelect = (opt: RemoteEntityOption) => {
    setKnownOptions((prev) => ({ ...prev, [opt.value]: opt }))
    onChange(opt.value, opt)
    setOpen(false)
  }

  const handleClear = () => {
    onChange('', undefined)
    setSearch('')
  }

  return (
    <div className={cn('relative flex items-center', className)}>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            type='button'
            variant='outline'
            role='combobox'
            aria-expanded={open}
            disabled={disabled}
            data-testid={testId}
            className={cn(
              'h-9 w-full justify-between font-normal',
              clearable && value && !disabled ? 'pe-14' : 'pe-3',
              !value && 'text-muted-foreground',
            )}
          >
            <span className='truncate'>
              {value ? resolvedLabel : (placeholder ?? t('combobox.placeholder'))}
            </span>
            <ChevronsUpDown className='ms-2 size-3.5 shrink-0 opacity-50' />
          </Button>
        </PopoverTrigger>
        <PopoverContent className='w-72 p-0' align='start'>
          <Command shouldFilter={false}>
            <CommandInput
              value={search}
              onValueChange={setSearch}
              placeholder={searchPlaceholder ?? t('combobox.searchPlaceholder')}
              data-testid={testId ? `${testId}-search` : undefined}
            />
            <CommandList>
              {query.isPending ? (
                <div className='flex items-center justify-center gap-2 py-6 text-xs text-muted-foreground'>
                  <Loader2 className='size-3.5 animate-spin' />
                  <span>{t('common.loading')}</span>
                </div>
              ) : query.isError ? (
                <div className='py-6 text-center text-xs text-destructive'>
                  {t('combobox.loadError')}
                </div>
              ) : options.length === 0 ? (
                <CommandEmpty>{emptyText ?? t('combobox.empty')}</CommandEmpty>
              ) : (
                <CommandGroup>
                  {options.map((opt) => {
                    const selected = opt.value === value
                    return (
                      <CommandItem
                        key={opt.value}
                        value={opt.value}
                        onSelect={() => handleSelect(opt)}
                        data-testid={testId ? `${testId}-option-${opt.value}` : undefined}
                      >
                        <Check
                          className={cn('size-3.5 shrink-0', selected ? 'opacity-100' : 'opacity-0')}
                        />
                        <div className='min-w-0 flex-1'>
                          <div className='truncate text-sm font-medium'>{opt.label}</div>
                          {opt.description && (
                            <div className='truncate text-[11px] text-muted-foreground'>
                              {opt.description}
                            </div>
                          )}
                        </div>
                        {opt.badge && (
                          <Badge variant='outline' className='shrink-0 text-[10px]'>
                            {opt.badge}
                          </Badge>
                        )}
                      </CommandItem>
                    )
                  })}
                </CommandGroup>
              )}

              {query.hasNextPage && (
                <div className='border-t p-1.5'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    className='h-7 w-full text-xs'
                    disabled={query.isFetchingNextPage}
                    onClick={() => void query.fetchNextPage()}
                    data-testid={testId ? `${testId}-load-more` : 'combobox-load-more'}
                  >
                    {query.isFetchingNextPage && <Loader2 className='mr-1.5 size-3 animate-spin' />}
                    {t('combobox.loadMore')}
                  </Button>
                </div>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>

      {clearable && value && !disabled && (
        <Button
          type='button'
          variant='ghost'
          size='icon'
          className='absolute end-7 h-6 w-6 text-muted-foreground hover:text-foreground'
          onClick={handleClear}
          aria-label={t('combobox.clear')}
          data-testid={testId ? `${testId}-clear` : undefined}
        >
          <X className='size-3.5' />
        </Button>
      )}
    </div>
  )
}

interface RemoteMultiSelectProps {
  queryKeyPrefix: string
  fetchPage: RemotePageFetcher
  values: string[]
  onChange: (values: string[], options: RemoteEntityOption[]) => void
  selectedLabels?: Record<string, string>
  placeholder?: string
  searchPlaceholder?: string
  emptyText?: string
  pageSize?: number
  disabled?: boolean
  className?: string
  testId?: string
}

export function RemoteMultiSelect({
  queryKeyPrefix,
  fetchPage,
  values,
  onChange,
  selectedLabels,
  placeholder,
  searchPlaceholder,
  emptyText,
  pageSize = 20,
  disabled = false,
  className,
  testId,
}: RemoteMultiSelectProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [knownOptions, setKnownOptions] = useState<Record<string, RemoteEntityOption>>({})

  const { query, options } = useRemoteEntityPages(
    queryKeyPrefix,
    fetchPage,
    search,
    pageSize,
    open,
  )

  const optionByValue = useMemo(() => {
    const map: Record<string, RemoteEntityOption> = { ...knownOptions }
    for (const opt of options) {
      map[opt.value] = opt
    }
    return map
  }, [knownOptions, options])

  const resolveOption = (val: string): RemoteEntityOption => {
    if (optionByValue[val]) return optionByValue[val]
    return {
      value: val,
      label: selectedLabels?.[val]?.trim() || t('combobox.selectedItem'),
    }
  }

  const toggleOption = (opt: RemoteEntityOption) => {
    const nextKnown = { ...knownOptions, [opt.value]: opt }
    setKnownOptions(nextKnown)
    const exists = values.includes(opt.value)
    const nextValues = exists ? values.filter((v) => v !== opt.value) : [...values, opt.value]
    const nextOpts = nextValues.map((v) => nextKnown[v] ?? resolveOption(v))
    onChange(nextValues, nextOpts)
  }

  const removeValue = (val: string) => {
    const nextValues = values.filter((v) => v !== val)
    onChange(
      nextValues,
      nextValues.map((v) => resolveOption(v)),
    )
  }

  const clearAll = () => {
    onChange([], [])
  }

  return (
    <div className={cn('space-y-2', className)}>
      <div className='relative flex items-center'>
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <Button
              type='button'
              variant='outline'
              role='combobox'
              aria-expanded={open}
              disabled={disabled}
              data-testid={testId}
              className={cn(
                'h-9 w-full justify-between font-normal',
                values.length > 0 && !disabled ? 'pe-14' : 'pe-3',
                values.length === 0 && 'text-muted-foreground',
              )}
            >
              <span className='truncate'>
                {values.length > 0
                  ? t('combobox.selectedCount', { count: values.length })
                  : (placeholder ?? t('combobox.placeholder'))}
              </span>
              <ChevronsUpDown className='ms-2 size-3.5 shrink-0 opacity-50' />
            </Button>
          </PopoverTrigger>
          <PopoverContent className='w-72 p-0' align='start'>
            <Command shouldFilter={false}>
              <CommandInput
                value={search}
                onValueChange={setSearch}
                placeholder={searchPlaceholder ?? t('combobox.searchPlaceholder')}
                data-testid={testId ? `${testId}-search` : undefined}
              />
              <CommandList>
                {query.isPending ? (
                  <div className='flex items-center justify-center gap-2 py-6 text-xs text-muted-foreground'>
                    <Loader2 className='size-3.5 animate-spin' />
                    <span>{t('common.loading')}</span>
                  </div>
                ) : query.isError ? (
                  <div className='py-6 text-center text-xs text-destructive'>
                    {t('combobox.loadError')}
                  </div>
                ) : options.length === 0 ? (
                  <CommandEmpty>{emptyText ?? t('combobox.empty')}</CommandEmpty>
                ) : (
                  <CommandGroup>
                    {options.map((opt) => {
                      const selected = values.includes(opt.value)
                      return (
                        <CommandItem
                          key={opt.value}
                          value={opt.value}
                          onSelect={() => toggleOption(opt)}
                          data-testid={testId ? `${testId}-option-${opt.value}` : undefined}
                        >
                          <Check
                            className={cn(
                              'size-3.5 shrink-0',
                              selected ? 'opacity-100' : 'opacity-0',
                            )}
                          />
                          <div className='min-w-0 flex-1'>
                            <div className='truncate text-sm font-medium'>{opt.label}</div>
                            {opt.description && (
                              <div className='truncate text-[11px] text-muted-foreground'>
                                {opt.description}
                              </div>
                            )}
                          </div>
                          {opt.badge && (
                            <Badge variant='outline' className='shrink-0 text-[10px]'>
                              {opt.badge}
                            </Badge>
                          )}
                        </CommandItem>
                      )
                    })}
                  </CommandGroup>
                )}

                {query.hasNextPage && (
                  <div className='border-t p-1.5'>
                    <Button
                      type='button'
                      variant='ghost'
                      size='sm'
                      className='h-7 w-full text-xs'
                      disabled={query.isFetchingNextPage}
                      onClick={() => void query.fetchNextPage()}
                      data-testid={testId ? `${testId}-load-more` : 'combobox-load-more'}
                    >
                      {query.isFetchingNextPage && (
                        <Loader2 className='mr-1.5 size-3 animate-spin' />
                      )}
                      {t('combobox.loadMore')}
                    </Button>
                  </div>
                )}
              </CommandList>
            </Command>
          </PopoverContent>
        </Popover>

        {values.length > 0 && !disabled && (
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='absolute end-7 h-6 w-6 text-muted-foreground hover:text-foreground'
            onClick={clearAll}
            aria-label={t('combobox.clear')}
            data-testid={testId ? `${testId}-clear` : undefined}
          >
            <X className='size-3.5' />
          </Button>
        )}
      </div>

      {values.length > 0 && (
        <div className='flex flex-wrap gap-1.5'>
          {values.map((val) => {
            const opt = resolveOption(val)
            return (
              <Badge key={val} variant='secondary' className='gap-1 text-xs'>
                <span className='max-w-48 truncate'>{opt.label}</span>
                {!disabled && (
                  <button
                    type='button'
                    onClick={() => removeValue(val)}
                    className='rounded-full hover:text-destructive'
                    aria-label={t('combobox.removeItem', { label: opt.label })}
                    data-testid={testId ? `${testId}-remove-${val}` : undefined}
                  >
                    <X className='size-3' />
                  </button>
                )}
              </Badge>
            )
          })}
        </div>
      )}
    </div>
  )
}
