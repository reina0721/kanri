import { useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Ban,
  ClipboardList,
  FileEdit,
  Globe,
  Loader2,
  Paperclip,
  Pause,
  PauseCircle,
  Play,
  PlayCircle,
  Shield,
  ShieldAlert,
  Users,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError, parseAdminError } from '@/lib/api-client'
import { fetchAdminSpaceOptions } from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

const FORMS_PAGE_SIZE = 25

function formatAttachmentBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let idx = 0
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024
    idx += 1
  }
  return `${idx === 0 ? value : value.toFixed(1)} ${units[idx]}`
}

interface FormsGovernanceTabProps {
  active: boolean
  spaceId: string
  spaceLabel: string
  onSpaceChange: (spaceId: string, label: string) => void
  status: 'all' | adminAPI.AdminFormStatus
  onStatusChange: (status: 'all' | adminAPI.AdminFormStatus) => void
  accessScope: '' | adminAPI.AdminFormAccessScope
  onAccessScopeChange: (scope: '' | adminAPI.AdminFormAccessScope) => void
  search: string
  debouncedSearch: string
  onSearchChange: (q: string) => void
  onResetFilters: () => void
}

export function FormsGovernanceTab({
  active,
  spaceId,
  spaceLabel,
  onSpaceChange,
  status,
  onStatusChange,
  accessScope,
  onAccessScopeChange,
  search,
  debouncedSearch,
  onSearchChange,
  onResetFilters,
}: FormsGovernanceTabProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const canReadForms = useAuthStore((s) =>
    s.hasPermission('admin.shares.read', 'admin.shares.write'),
  )
  const canWriteForms = useAuthStore((s) => s.hasPermission('admin.shares.write'))
  const canReadSpaces = useAuthStore((s) =>
    s.hasPermission('admin.spaces.read', 'admin.spaces.write'),
  )

  const [page, setPage] = useState(1)
  const filterKey = `${spaceId}|${status}|${accessScope}|${debouncedSearch}`
  const [prevFilterKey, setPrevFilterKey] = useState(filterKey)
  if (prevFilterKey !== filterKey) {
    setPrevFilterKey(filterKey)
    setPage(1)
  }
  const [cachedSpaceLabels, setCachedSpaceLabels] = useState<Record<string, string>>({})
  const [confirmAction, setConfirmAction] = useState<{
    form: adminAPI.AdminFormSummary
    nextStatus: 'paused' | 'closed'
  } | null>(null)
  const [pendingFormId, setPendingFormId] = useState<string | null>(null)

  const spacesLookupQ = useQuery({
    queryKey: ['admin-spaces-picker-cache', 'forms'],
    queryFn: () => fetchAdminSpaceOptions({ q: '', page: 1, pageSize: 100 }),
    enabled: active && canReadSpaces,
    staleTime: 60_000,
  })

  const spaceNameById = useMemo(() => {
    const map: Record<string, string> = { ...cachedSpaceLabels }
    for (const opt of spacesLookupQ.data?.items ?? []) {
      map[opt.value] = opt.label
    }
    if (spaceId && spaceLabel) {
      map[spaceId] = spaceLabel
    }
    return map
  }, [spacesLookupQ.data, cachedSpaceLabels, spaceId, spaceLabel])

  const formsQ = useQuery({
    queryKey: [
      'admin-forms',
      spaceId,
      status,
      accessScope,
      debouncedSearch,
      page,
      FORMS_PAGE_SIZE,
    ],
    queryFn: () =>
      adminAPI.listAdminForms({
        spaceId: spaceId || undefined,
        status: status === 'all' ? undefined : status,
        accessScope: accessScope || undefined,
        q: debouncedSearch || undefined,
        page,
        pageSize: FORMS_PAGE_SIZE,
      }),
    enabled: active && canReadForms,
    placeholderData: keepPreviousData,
  })

  const visibleItems = useMemo(() => formsQ.data?.items ?? [], [formsQ.data])
  const total = formsQ.data?.total ?? visibleItems.length
  const hasMore = Boolean(formsQ.data?.page?.hasMore ?? page * FORMS_PAGE_SIZE < total)

  const statusMut = useMutation({
    mutationFn: ({
      formId,
      nextStatus,
    }: {
      formId: string
      nextStatus: adminAPI.AdminFormStatus
      title: string
    }) => adminAPI.setAdminFormStatus(formId, nextStatus),
    onMutate: ({ formId }) => {
      setPendingFormId(formId)
    },
    onSuccess: (_res, vars) => {
      const displayTitle = vars.title || t('shares.forms.untitledForm')
      if (vars.nextStatus === 'paused') {
        toast.success(t('shares.forms.pausedToast', { title: displayTitle }))
      } else if (vars.nextStatus === 'closed') {
        toast.success(t('shares.forms.closedToast', { title: displayTitle }))
      } else {
        toast.success(t('shares.forms.resumedToast', { title: displayTitle }))
      }
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-forms'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => {
      toast.error(parseAdminError(err).message)
    },
    onSettled: () => {
      setPendingFormId(null)
    },
  })

  const hasActiveFilters = Boolean(
    spaceId || status !== 'all' || accessScope || debouncedSearch,
  )

  const handleReset = () => {
    setPage(1)
    onResetFilters()
  }

  const isForbiddenError =
    formsQ.error instanceof KanriAdminError && formsQ.error.status === 403

  if (!canReadForms || isForbiddenError) {
    return (
      <Card data-testid='forms-permission-denied'>
        <CardContent className='flex flex-col items-center justify-center gap-2 py-12 text-center'>
          <ShieldAlert className='size-8 text-muted-foreground' />
          <p className='text-sm font-medium'>{t('shares.forms.noPermissionTitle')}</p>
          <p className='max-w-md text-xs text-muted-foreground'>
            {t('shares.forms.noPermissionDesc')}
          </p>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className='space-y-6' data-testid='forms-governance-panel'>
      {/* Filter Bar */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('shares.forms.filtersTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('shares.forms.filtersDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('shares.filterSpace')}</Label>
              <RemoteEntityCombobox
                queryKeyPrefix='forms-space'
                fetchPage={fetchAdminSpaceOptions}
                value={spaceId}
                selectedLabel={spaceLabel || spaceNameById[spaceId] || ''}
                onChange={(val, opt) => {
                  if (val && opt?.label) {
                    setCachedSpaceLabels((prev) => ({ ...prev, [val]: opt.label }))
                  }
                  setPage(1)
                  onSpaceChange(val, opt?.label ?? '')
                }}
                placeholder={t('shares.allSpaces')}
                searchPlaceholder={t('combobox.searchSpaces')}
                testId='forms-space-filter'
              />
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('common.status')}</Label>
              <select
                value={status}
                onChange={(e) => {
                  setPage(1)
                  onStatusChange(e.target.value as 'all' | adminAPI.AdminFormStatus)
                }}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                data-testid='forms-status-filter'
              >
                <option value='all'>{t('shares.forms.statusAll')}</option>
                <option value='collecting'>{t('shares.forms.statusCollecting')}</option>
                <option value='paused'>{t('shares.forms.statusPaused')}</option>
                <option value='closed'>{t('shares.forms.statusClosed')}</option>
                <option value='draft'>{t('shares.forms.statusDraft')}</option>
              </select>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('shares.filterScope')}</Label>
              <select
                value={accessScope}
                onChange={(e) => {
                  setPage(1)
                  onAccessScopeChange(e.target.value as '' | adminAPI.AdminFormAccessScope)
                }}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                data-testid='forms-scope-filter'
              >
                <option value=''>{t('shares.scopeAll')}</option>
                <option value='public_anonymous'>{t('shares.forms.scopePublicAnonymous')}</option>
                <option value='org_authenticated'>{t('shares.forms.scopeOrgAuthenticated')}</option>
                <option value='org_scoped_teams_roles'>{t('shares.forms.scopeOrgScoped')}</option>
              </select>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('common.search')}</Label>
              <div className='flex gap-2'>
                <Input
                  value={search}
                  onChange={(e) => {
                    setPage(1)
                    onSearchChange(e.target.value)
                  }}
                  placeholder={t('shares.forms.searchPlaceholder')}
                  className='h-9 flex-1'
                  data-testid='forms-search-input'
                />
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  onClick={handleReset}
                  data-testid='forms-reset-btn'
                >
                  {t('shares.resetFilters')}
                </Button>
              </div>
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Forms Governance Table */}
      <Card>
        <CardContent className='pt-6'>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('shares.forms.colForm')}</TableHead>
                  <TableHead>{t('shares.forms.colMode')}</TableHead>
                  <TableHead>{t('shares.forms.colScope')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead className='text-right'>{t('shares.forms.colSubmissions')}</TableHead>
                  <TableHead>{t('shares.forms.colUpdated')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody
                className={cn(
                  'transition-opacity duration-150',
                  formsQ.isFetching && !formsQ.isLoading && 'opacity-70',
                )}
              >
                {formsQ.isLoading ? (
                  <TableRow>
                    <TableCell
                      colSpan={7}
                      className='py-8 text-center text-sm text-muted-foreground'
                    >
                      <Loader2 className='mx-auto size-5 animate-spin' />
                    </TableCell>
                  </TableRow>
                ) : formsQ.isError ? (
                  <TableRow>
                    <TableCell colSpan={7} className='py-8 text-center text-sm'>
                      <div className='flex flex-col items-center gap-2'>
                        <span className='text-destructive'>
                          {parseAdminError(formsQ.error).message}
                        </span>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => void formsQ.refetch()}
                        >
                          {t('common.retry')}
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ) : visibleItems.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={7}
                      className='py-10 text-center text-sm text-muted-foreground'
                    >
                      <div className='flex flex-col items-center gap-2'>
                        <span>
                          {hasActiveFilters
                            ? t('shares.forms.emptyFiltered')
                            : t('shares.forms.empty')}
                        </span>
                        {hasActiveFilters && (
                          <Button
                            type='button'
                            size='sm'
                            variant='outline'
                            onClick={handleReset}
                          >
                            {t('shares.resetFilters')}
                          </Button>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ) : (
                  visibleItems.map((item) => {
                    const displayTitle = item.title || t('shares.forms.untitledForm')
                    const resolvedSpace =
                      item.spaceName ||
                      spaceNameById[item.spaceId] ||
                      item.spaceId ||
                      t('shares.unknownSpace')
                    const isRowMutating = statusMut.isPending && pendingFormId === item.formId
                    const hasAttachmentMeta =
                      typeof item.guestAttachmentCount === 'number' ||
                      typeof item.guestAttachmentBytes === 'number'

                    return (
                      <TableRow key={item.formId} data-testid={`form-row-${item.formId}`}>
                        <TableCell>
                          <div className='flex items-center gap-1.5 font-medium'>
                            <ClipboardList className='size-3.5 shrink-0 text-muted-foreground' />
                            <span className='max-w-60 truncate' title={displayTitle}>
                              {displayTitle}
                            </span>
                          </div>
                          <div className='max-w-60 truncate text-xs text-muted-foreground'>
                            {resolvedSpace}
                          </div>
                        </TableCell>

                        <TableCell>
                          <Badge variant='outline' className='text-[11px] font-normal'>
                            {item.mode === 'intake'
                              ? t('shares.forms.modeIntake')
                              : item.mode === 'survey'
                                ? t('shares.forms.modeSurvey')
                                : item.mode || '—'}
                          </Badge>
                        </TableCell>

                        <TableCell>
                          {item.accessScope === 'public_anonymous' ? (
                            <Badge variant='destructive' className='gap-1 text-[10px]'>
                              <Globe className='size-3' />
                              <span>{t('shares.forms.scopePublicAnonymous')}</span>
                            </Badge>
                          ) : item.accessScope === 'org_scoped_teams_roles' ? (
                            <Badge variant='outline' className='gap-1 text-[10px]'>
                              <Shield className='size-3' />
                              <span>{t('shares.forms.scopeOrgScoped')}</span>
                            </Badge>
                          ) : (
                            <Badge variant='secondary' className='gap-1 text-[10px]'>
                              <Users className='size-3' />
                              <span>{t('shares.forms.scopeOrgAuthenticated')}</span>
                            </Badge>
                          )}
                        </TableCell>

                        <TableCell>
                          {item.status === 'collecting' ? (
                            <Badge
                              variant='secondary'
                              className='gap-1 border border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                            >
                              <PlayCircle className='size-3' />
                              <span>{t('shares.forms.statusCollecting')}</span>
                            </Badge>
                          ) : item.status === 'paused' ? (
                            <Badge
                              variant='outline'
                              className='gap-1 border-amber-500/40 text-amber-700 dark:text-amber-300'
                            >
                              <PauseCircle className='size-3' />
                              <span>{t('shares.forms.statusPaused')}</span>
                            </Badge>
                          ) : item.status === 'closed' ? (
                            <Badge variant='destructive' className='gap-1'>
                              <XCircle className='size-3' />
                              <span>{t('shares.forms.statusClosed')}</span>
                            </Badge>
                          ) : (
                            <Badge variant='outline' className='gap-1 text-muted-foreground'>
                              <FileEdit className='size-3' />
                              <span>{t('shares.forms.statusDraft')}</span>
                            </Badge>
                          )}
                        </TableCell>

                        <TableCell className='text-right font-mono text-xs tabular-nums'>
                          <div>{item.submissionCount}</div>
                          {hasAttachmentMeta && (
                            <div className='mt-0.5 inline-flex items-center justify-end gap-1 text-[11px] text-muted-foreground tabular-nums'>
                              <Paperclip className='size-3' />
                              <span>
                                {typeof item.guestAttachmentCount === 'number'
                                  ? item.guestAttachmentCount
                                  : '—'}
                                {typeof item.guestAttachmentBytes === 'number'
                                  ? ` · ${formatAttachmentBytes(item.guestAttachmentBytes)}`
                                  : ''}
                              </span>
                            </div>
                          )}
                        </TableCell>

                        <TableCell className='text-xs text-muted-foreground tabular-nums'>
                          {formatTimestamp(item.updatedAt || item.createdAt, i18n.language)}
                        </TableCell>

                        <TableCell className='text-right'>
                          {canWriteForms ? (
                            <div className='inline-flex items-center justify-end gap-1.5'>
                              {item.status === 'collecting' ? (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  disabled={isRowMutating}
                                  onClick={() =>
                                    setConfirmAction({ form: item, nextStatus: 'paused' })
                                  }
                                  data-testid={`form-pause-btn-${item.formId}`}
                                >
                                  <Pause className='size-3.5' />
                                  <span>{t('shares.forms.pauseBtn')}</span>
                                </Button>
                              ) : (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  disabled={isRowMutating}
                                  onClick={() =>
                                    statusMut.mutate({
                                      formId: item.formId,
                                      nextStatus: 'collecting',
                                      title: displayTitle,
                                    })
                                  }
                                  data-testid={`form-resume-btn-${item.formId}`}
                                >
                                  {isRowMutating ? (
                                    <Loader2 className='size-3.5 animate-spin' />
                                  ) : (
                                    <Play className='size-3.5' />
                                  )}
                                  <span>{t('shares.forms.resumeBtn')}</span>
                                </Button>
                              )}

                              {item.status !== 'closed' && (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='destructive'
                                  className='h-7 gap-1 text-xs'
                                  disabled={isRowMutating}
                                  onClick={() =>
                                    setConfirmAction({ form: item, nextStatus: 'closed' })
                                  }
                                  data-testid={`form-close-btn-${item.formId}`}
                                >
                                  <Ban className='size-3.5' />
                                  <span>{t('shares.forms.closeBtn')}</span>
                                </Button>
                              )}
                            </div>
                          ) : (
                            <span className='text-xs text-muted-foreground'>—</span>
                          )}
                        </TableCell>
                      </TableRow>
                    )
                  })
                )}
              </TableBody>
            </Table>
          </div>

          <div className='mt-4 flex items-center justify-between text-xs'>
            <span className='inline-flex items-center gap-2 text-muted-foreground tabular-nums'>
              <span>{t('common.paginationSummary', { page, total })}</span>
              {formsQ.isFetching && !formsQ.isLoading && (
                <Loader2 className='size-3.5 animate-spin' />
              )}
            </span>
            <div className='flex gap-1.5'>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
                data-testid='forms-prev-page'
              >
                {t('common.prevPage')}
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={!hasMore}
                onClick={() => setPage((p) => p + 1)}
                data-testid='forms-next-page'
              >
                {t('common.nextPage')}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Confirm Pause / Close Form */}
      <ConfirmDialog
        open={confirmAction !== null}
        onOpenChange={(open) => !open && setConfirmAction(null)}
        destructive={confirmAction?.nextStatus === 'closed'}
        title={
          confirmAction?.nextStatus === 'closed'
            ? t('shares.forms.closeConfirmTitle')
            : t('shares.forms.pauseConfirmTitle')
        }
        desc={
          confirmAction?.nextStatus === 'closed'
            ? t('shares.forms.closeConfirmDesc', {
                title: confirmAction.form.title || t('shares.forms.untitledForm'),
              })
            : t('shares.forms.pauseConfirmDesc', {
                title: confirmAction?.form.title || t('shares.forms.untitledForm'),
              })
        }
        confirmText={
          confirmAction?.nextStatus === 'closed'
            ? t('shares.forms.closeBtn')
            : t('shares.forms.pauseBtn')
        }
        cancelBtnText={t('common.cancel')}
        isLoading={statusMut.isPending}
        handleConfirm={() => {
          if (!confirmAction) return
          statusMut.mutate({
            formId: confirmAction.form.formId,
            nextStatus: confirmAction.nextStatus,
            title: confirmAction.form.title || t('shares.forms.untitledForm'),
          })
        }}
      />
    </div>
  )
}
