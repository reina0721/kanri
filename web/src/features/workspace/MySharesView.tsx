import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as recentAPI from '@/lib/api/recent'
import * as sharesAPI from '@/lib/api/shares'
import type { MyShareItem, SharedWithMeItem } from '@kanri/contracts-sdk'
import { BASE_PATH } from '@/lib/config'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowLeft,
  Copy,
  File,
  Folder,
  Loader2,
  Lock,
  QrCode,
  Share2,
  Trash2,
  Users,
} from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

function buildShareItemUrl(item: { token?: string }): string | null {
  if (!item.token) return null
  return `${window.location.origin}${BASE_PATH}/share/${encodeURIComponent(item.token)}`
}

export function MySharesView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)

  const [tab, setTab] = useState<'mine' | 'shared'>('mine')
  const [statusFilter, setStatusFilter] = useState<'active' | 'revoked' | 'expired' | 'all'>('active')
  const [minePage, setMinePage] = useState(1)
  const [sharedPage, setSharedPage] = useState(1)

  const [qrTarget, setQrTarget] = useState<{ title: string; url: string } | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<MyShareItem | null>(null)
  const [revoking, setRevoking] = useState(false)

  const mySharesQ = useQuery({
    queryKey: ['my-shares', statusFilter, minePage],
    queryFn: ({ signal }) =>
      recentAPI.listMyShares({ status: statusFilter, page: minePage, pageSize: 20, signal }),
    staleTime: 15_000,
  })

  const sharedWithMeQ = useQuery({
    queryKey: ['shared-with-me', sharedPage],
    queryFn: ({ signal }) =>
      recentAPI.listSharedWithMe({ page: sharedPage, pageSize: 20, signal }),
    enabled: tab === 'shared',
    staleTime: 15_000,
  })

  const myShares = mySharesQ.data?.items ?? []
  const mySharesPageMeta = mySharesQ.data?.page
  const sharedWithMe = sharedWithMeQ.data?.items ?? []
  const sharedPageMeta = sharedWithMeQ.data?.page

  const copyUrl = async (url: string) => {
    const ok = await copyTextToClipboard(url)
    if (ok) {
      toast.success(t('common.copied'))
    } else {
      toast.error(t('common.unknownError'))
    }
  }

  const executeRevoke = async () => {
    if (!revokeTarget) return
    setRevoking(true)
    try {
      await sharesAPI.revokeShareLink(revokeTarget.spaceId, revokeTarget.shareId)
      setRevokeTarget(null)
      toast.success(t('share.revoked'))
      await queryClient.invalidateQueries({ queryKey: ['my-shares'] })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setRevoking(false)
    }
  }

  const openNode = (spaceId: string, nodeId: string) => {
    setActiveSpaceId(spaceId)
    navigate(`/s/${spaceId}/node/${nodeId}`)
  }

  const renderSharedWithMeRow = (item: SharedWithMeItem) => (
    <div
      key={item.shareId}
      className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
      data-testid={`shared-with-me-${item.shareId}`}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        {item.nodeKind === 'folder' ? (
          <Folder className="size-4 shrink-0 text-amber-500" />
        ) : (
          <File className="size-4 shrink-0 text-primary" />
        )}
        <div className="min-w-0 space-y-0.5">
          <button
            type="button"
            onClick={() => openNode(item.spaceId, item.nodeId)}
            className="truncate font-medium hover:text-primary hover:underline text-left block"
          >
            {item.nodeName || item.nodeId}
          </button>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
            {item.spaceName && (
              <span className="rounded bg-muted px-1.5 py-0.5 text-[11px]">{item.spaceName}</span>
            )}
            <span>
              {item.mode === 'preview_only'
                ? t('share.modePreviewOnly')
                : t('share.modePreviewDownload')}
            </span>
            {item.expiresAt && (
              <span>· {formatDateTime(item.expiresAt, i18n.language)}</span>
            )}
          </div>
        </div>
      </div>
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <span>
          {t('myShares.lastAccessed', {
            time: formatRelativeTime(item.lastAccessedAt, i18n.language),
          })}
        </span>
      </div>
    </div>
  )

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="my-shares-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Share2 className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('myShares.title')}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t('myShares.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => navigate('/')} className="gap-1.5">
          <ArrowLeft className="size-3.5" />
          <span>{t('workbench.home')}</span>
        </Button>
      </div>

      <Tabs value={tab} onValueChange={(v) => setTab(v as 'mine' | 'shared')} className="space-y-4">
        <TabsList>
          <TabsTrigger value="mine" className="gap-1.5" data-testid="my-shares-tab-mine">
            <Share2 className="size-3.5" />
            <span>{t('myShares.tabMine')}</span>
          </TabsTrigger>
          <TabsTrigger value="shared" className="gap-1.5" data-testid="my-shares-tab-shared">
            <Users className="size-3.5" />
            <span>{t('myShares.tabSharedWithMe')}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="mine" className="space-y-4">
          <div className="flex flex-wrap items-center gap-1.5">
            {(['active', 'expired', 'revoked', 'all'] as const).map((st) => (
              <Button
                key={st}
                type="button"
                size="sm"
                variant={statusFilter === st ? 'default' : 'outline'}
                className="h-8 text-xs"
                onClick={() => {
                  setStatusFilter(st)
                  setMinePage(1)
                }}
                data-testid={`my-shares-status-${st}`}
              >
                {t(`myShares.status.${st}`)}
              </Button>
            ))}
          </div>

          {mySharesQ.isLoading ? (
            <div className="flex justify-center py-14 text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          ) : myShares.length === 0 ? (
            <div className="rounded-xl border border-dashed py-14 text-center text-sm text-muted-foreground">
              {t('myShares.emptyMine')}
            </div>
          ) : (
            <div className="space-y-3">
              <div className="divide-y overflow-hidden rounded-xl border bg-card">
                {myShares.map((item) => {
                  const shareUrl = buildShareItemUrl(item)
                  return (
                    <div
                      key={item.shareId}
                      className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                      data-testid={`my-share-row-${item.shareId}`}
                    >
                      <div className="flex min-w-0 items-center gap-2.5">
                        {item.nodeKind === 'folder' ? (
                          <Folder className="size-4 shrink-0 text-amber-500" />
                        ) : (
                          <File className="size-4 shrink-0 text-primary" />
                        )}
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => openNode(item.spaceId, item.nodeId)}
                              className="truncate font-medium hover:text-primary hover:underline text-left"
                            >
                              {item.nodeName || item.nodeId}
                            </button>
                            {item.hasPassword && <Lock className="size-3 text-amber-600" />}
                            {!item.active && (
                              <span className="rounded-full bg-muted px-2 py-0.5 text-[10px] text-muted-foreground">
                                {item.revokedAt
                                  ? t('myShares.status.revoked')
                                  : t('myShares.status.expired')}
                              </span>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                            {item.spaceName && (
                              <span className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                                {item.spaceName}
                              </span>
                            )}
                            <span>
                              {item.mode === 'preview_only'
                                ? t('share.modePreviewOnly')
                                : t('share.modePreviewDownload')}
                            </span>
                            <span>·</span>
                            <span>
                              {item.accessScope === 'public'
                                ? t('share.scopePublic')
                                : t('share.scopeAuthenticated')}
                            </span>
                            <span>·</span>
                            <span>{t('share.viewsCount', { count: item.viewCount ?? 0 })}</span>
                            {item.expiresAt && (
                              <span>· {formatDateTime(item.expiresAt, i18n.language)}</span>
                            )}
                          </div>
                        </div>
                      </div>

                      <div className="flex items-center gap-1.5">
                        {shareUrl ? (
                          <>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 text-xs"
                              onClick={() => void copyUrl(shareUrl)}
                              data-testid={`my-share-copy-${item.shareId}`}
                            >
                              <Copy className="size-3" />
                              <span>{t('common.copyLink')}</span>
                            </Button>
                            <Button
                              type="button"
                              size="icon"
                              variant="outline"
                              className="h-7 w-7"
                              title={t('share.qrTitle')}
                              aria-label={t('share.qrTitle')}
                              onClick={() =>
                                setQrTarget({
                                  title: item.nodeName || item.nodeId,
                                  url: shareUrl,
                                })
                              }
                              data-testid={`my-share-qr-${item.shareId}`}
                            >
                              <QrCode className="size-3.5" />
                            </Button>
                          </>
                        ) : (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() => openNode(item.spaceId, item.nodeId)}
                            data-testid={`my-share-open-${item.shareId}`}
                          >
                            <span>{t('common.open')}</span>
                          </Button>
                        )}
                        {item.active && (
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 gap-1 text-xs text-destructive hover:text-destructive"
                            onClick={() => setRevokeTarget(item)}
                            data-testid={`my-share-revoke-${item.shareId}`}
                          >
                            <Trash2 className="size-3" />
                            <span>{t('share.revoke')}</span>
                          </Button>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>

              {(minePage > 1 || mySharesPageMeta?.hasMore) && (
                <div className="flex items-center justify-between text-xs">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={minePage <= 1 || mySharesQ.isFetching}
                    onClick={() => setMinePage((p) => Math.max(1, p - 1))}
                  >
                    {t('search.prevPage')}
                  </Button>
                  <span className="font-mono text-muted-foreground">#{minePage}</span>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!mySharesPageMeta?.hasMore || mySharesQ.isFetching}
                    onClick={() => setMinePage((p) => p + 1)}
                  >
                    {t('search.nextPage')}
                  </Button>
                </div>
              )}
            </div>
          )}
        </TabsContent>

        <TabsContent value="shared" className="space-y-4">
          {sharedWithMeQ.isLoading ? (
            <div className="flex justify-center py-14 text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          ) : sharedWithMe.length === 0 ? (
            <div className="rounded-xl border border-dashed py-14 text-center text-sm text-muted-foreground">
              {t('myShares.emptySharedWithMe')}
            </div>
          ) : (
            <div className="space-y-3">
              <div className="divide-y overflow-hidden rounded-xl border bg-card">
                {sharedWithMe.map(renderSharedWithMeRow)}
              </div>
              {(sharedPage > 1 || sharedPageMeta?.hasMore) && (
                <div className="flex items-center justify-between text-xs">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={sharedPage <= 1 || sharedWithMeQ.isFetching}
                    onClick={() => setSharedPage((p) => Math.max(1, p - 1))}
                  >
                    {t('search.prevPage')}
                  </Button>
                  <span className="font-mono text-muted-foreground">#{sharedPage}</span>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!sharedPageMeta?.hasMore || sharedWithMeQ.isFetching}
                    onClick={() => setSharedPage((p) => p + 1)}
                  >
                    {t('search.nextPage')}
                  </Button>
                </div>
              )}
            </div>
          )}
        </TabsContent>
      </Tabs>

      {/* QR Code Preview Dialog */}
      <Dialog open={qrTarget !== null} onOpenChange={(o) => !o && setQrTarget(null)}>
        <DialogContent className="sm:max-w-xs" data-testid="my-shares-qr-dialog">
          <DialogHeader>
            <DialogTitle className="truncate">{qrTarget?.title || t('share.qrTitle')}</DialogTitle>
          </DialogHeader>
          {qrTarget && (
            <div className="flex flex-col items-center gap-3 py-2">
              <div className="rounded-xl border bg-white p-4">
                <QRCodeSVG value={qrTarget.url} size={180} includeMargin />
              </div>
              <p className="w-full truncate text-center font-mono text-[11px] text-muted-foreground">
                {qrTarget.url}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-full gap-1.5"
                onClick={() => void copyUrl(qrTarget.url)}
              >
                <Copy className="size-3.5" />
                <span>{t('common.copyLink')}</span>
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>

      {/* Revoke Share Confirmation */}
      <AlertDialog open={revokeTarget !== null} onOpenChange={(o) => !o && setRevokeTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('myShares.revokeConfirmTitle', {
                name: revokeTarget?.nodeName || revokeTarget?.nodeId || '',
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('myShares.revokeConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={revoking}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={revoking}
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeRevoke()}
              data-testid="my-shares-revoke-confirm"
            >
              {t('share.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
