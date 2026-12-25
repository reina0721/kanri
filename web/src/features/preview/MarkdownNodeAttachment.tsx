import { WatermarkShield } from '@/components/WatermarkShield'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import * as previewAPI from '@/lib/api/preview'
import type { ShareAccessPayload } from '@kanri/contracts-sdk'
import {
  isImageFile,
  isOfficeFile,
  isPdfFile,
  isPresentationFile,
  isSpreadsheetFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import type { NodeReference } from '@/lib/nodeUri'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { QueryClient, QueryClientContext, useQuery } from '@tanstack/react-query'
import {
  ExternalLink,
  Eye,
  FileSpreadsheet,
  FileText,
  Loader2,
  Paperclip,
  Presentation,
} from 'lucide-react'
import {
  lazy,
  Suspense,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { MarkdownImage } from './MarkdownImage'
import { MarkdownPdfEmbed } from './MarkdownPdfEmbed'
import {
  SharedAttachmentContext,
  workspaceAttachment,
  type AttachmentAccess,
} from './nodeAttachmentContext'

const OfficeDocumentViewer = lazy(() =>
  import('@/features/preview/OfficeDocumentViewer').then((m) => ({
    default: m.OfficeDocumentViewer,
  })),
)

interface Props extends NodeReference {
  embed?: boolean
  label: ReactNode
  width?: number | string
}

export function MarkdownNodeAttachment(props: Props) {
  const share = useContext(SharedAttachmentContext)
  const account = useSessionStore((s) => s.profile?.accountId)
  const path = `/s/${props.spaceId}/node/${props.nodeId}`
  if (!props.embed && !share)
    return (
      <Link className="inline-flex items-center gap-1" to={path}>
        <Paperclip size={14} />
        {props.label}
      </Link>
    )
  return <ResolvedAttachment key={`${account ?? ''}:${path}`} {...props} />
}

function OfficeAttachmentCard({
  spaceId,
  nodeId,
  item,
  displayName,
  width,
  watermarkEnabled,
  watermarkText,
  disableDownload,
  onOpenShared,
}: {
  spaceId: string
  nodeId: string
  item: AttachmentAccess
  displayName: string
  width?: number | string
  watermarkEnabled: boolean
  watermarkText?: string
  disableDownload: boolean
  onOpenShared?: () => void
}) {
  const { t } = useTranslation('kanri')
  const [modalOpen, setModalOpen] = useState(false)
  const [thumbFailed, setThumbFailed] = useState(false)

  const isSheet = isSpreadsheetFile(item.name, item.mimeType)
  const isDeck = isPresentationFile(item.name, item.mimeType)
  const Icon = isSheet ? FileSpreadsheet : isDeck ? Presentation : FileText
  const thumbUrl = !onOpenShared ? previewAPI.getNodeThumbnailUrl(spaceId, nodeId) : ''

  const getStatus = useCallback(
    (signal?: AbortSignal) => previewAPI.getNodePreviewStatus(spaceId, nodeId, signal),
    [spaceId, nodeId],
  )
  const triggerRender = useCallback(
    (force?: boolean, signal?: AbortSignal) =>
      previewAPI.triggerNodePreviewRender(spaceId, nodeId, Boolean(force), signal),
    [spaceId, nodeId],
  )
  const getDocumentUrl = useCallback(
    (cacheKey?: string) => previewAPI.getNodePreviewDocumentUrl(spaceId, nodeId, { cacheKey }),
    [spaceId, nodeId],
  )
  const getPageUrl = useCallback(
    (page: number) => previewAPI.getNodePreviewPageUrl(spaceId, nodeId, page),
    [spaceId, nodeId],
  )
  const loadSpreadsheetMeta = useCallback(
    (signal?: AbortSignal) => previewAPI.getNodeSpreadsheetMeta(spaceId, nodeId, { signal }),
    [spaceId, nodeId],
  )
  const loadSpreadsheetRows = useCallback(
    (params: {
      sheetIndex: number
      offset: number
      limit: number
      q?: string
      filterCol?: number
      signal?: AbortSignal
    }) => previewAPI.getNodeSpreadsheetRows(spaceId, nodeId, params.sheetIndex, params),
    [spaceId, nodeId],
  )
  const loadSlidesMeta = useCallback(
    (signal?: AbortSignal) => previewAPI.getNodeSlidesMeta(spaceId, nodeId, { signal }),
    [spaceId, nodeId],
  )

  return (
    <>
      <span
        className="my-2 flex items-center gap-3 rounded-lg border bg-card p-3 shadow-xs not-prose"
        style={width ? { maxWidth: width } : undefined}
        data-testid="markdown-office-embed-card"
      >
        {thumbUrl && !thumbFailed ? (
          <img
            src={thumbUrl}
            alt=""
            crossOrigin="use-credentials"
            draggable={false}
            onError={() => setThumbFailed(true)}
            className="h-12 w-10 shrink-0 rounded border object-cover bg-muted"
          />
        ) : (
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
            <Icon className="size-5" />
          </span>
        )}
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-medium text-foreground">
            {displayName}
          </span>
          <span className="block truncate text-xs text-muted-foreground">
            {item.name}
            {item.sizeBytes ? ` · ${formatBytes(item.sizeBytes)}` : ''}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="secondary"
            className="h-7 gap-1 px-2.5 text-xs"
            onClick={() => {
              if (onOpenShared) onOpenShared()
              else setModalOpen(true)
            }}
            data-testid="markdown-office-preview-btn"
          >
            <Eye className="size-3.5" />
            <span>{t('viewer.previewButton')}</span>
          </Button>
          {!onOpenShared && (
            <Button asChild type="button" size="sm" variant="ghost" className="h-7 w-7 p-0">
              <Link to={`/s/${spaceId}/node/${nodeId}`} aria-label={displayName}>
                <ExternalLink className="size-3.5" />
              </Link>
            </Button>
          )}
        </span>
      </span>

      {!onOpenShared && modalOpen && (
        <Dialog open={modalOpen} onOpenChange={setModalOpen}>
          <DialogContent className="max-w-5xl w-[94vw] max-h-[88vh] flex flex-col">
            <DialogHeader>
              <DialogTitle className="truncate pr-6">{displayName}</DialogTitle>
            </DialogHeader>
            <div className="min-h-0 flex-1 overflow-y-auto custom-scrollbar pr-1">
              <WatermarkShield
                enabled={watermarkEnabled}
                watermarkText={watermarkText}
                disableDownload={disableDownload}
                compact
              >
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <OfficeDocumentViewer
                    filename={item.name}
                    mimeType={item.mimeType}
                    sizeBytes={item.sizeBytes}
                    canDownload={!disableDownload}
                    watermarkEnabled={watermarkEnabled}
                    watermarkText={watermarkText}
                    rawStreamUrl={item.rawStreamUrl ? resolveApiUrl(item.rawStreamUrl) : undefined}
                    getStatus={getStatus}
                    triggerRender={triggerRender}
                    getDocumentUrl={getDocumentUrl}
                    getPageUrl={getPageUrl}
                    loadSpreadsheetMeta={loadSpreadsheetMeta}
                    loadSpreadsheetRows={loadSpreadsheetRows}
                    loadSlidesMeta={loadSlidesMeta}
                  />
                </Suspense>
              </WatermarkShield>
            </div>
          </DialogContent>
        </Dialog>
      )}
    </>
  )
}

function ResolvedAttachment({ spaceId, nodeId, embed, label, width }: Props) {
  const share = useContext(SharedAttachmentContext)
  const parent = useWatermarkProtection()
  const { t } = useTranslation('kanri')
  const accountId = useSessionStore((s) => s.profile?.accountId ?? '')
  const streamGrantTtlSeconds = useSiteConfigStore(
    (s) => s.config.preview.streamGrantTtlSeconds ?? 300,
  )
  const appQueryClient = useContext(QueryClientContext)
  const fallbackQueryClient = useMemo(
    () =>
      appQueryClient
        ? undefined
        : new QueryClient({
            defaultOptions: { queries: { retry: false } },
          }),
    [appQueryClient],
  )
  const activeQueryClient = appQueryClient ?? fallbackQueryClient
  const [imageErrorState, setImageErrorState] = useState<{
    failed: boolean
    autoRenewed: boolean
  }>({ failed: false, autoRenewed: false })
  const shareRef = useRef(share)
  useEffect(() => {
    shareRef.current = share
  }, [share])

  // Keep preview-session cache strictly inside the backend signed-token TTL (with 60s safety margin).
  const safeStaleTimeMs = Math.max(30_000, (streamGrantTtlSeconds - 60) * 1000)
  const queryKey = useMemo(
    () =>
      share
        ? ['share-attachment-preview', share.cacheKey ?? 'shared', spaceId, nodeId]
        : ['attachment-preview', accountId, spaceId, nodeId],
    [share, accountId, spaceId, nodeId],
  )

  const attachmentQ = useQuery<
    { access: AttachmentAccess; shared?: ShareAccessPayload },
    Error
  >(
    {
      queryKey,
      queryFn: async ({ signal }) => {
        const ref = { spaceId, nodeId }
        const activeShare = shareRef.current
        if (activeShare) {
          const s = await activeShare.load(ref)
          return {
            access: { ...s, canDownload: Boolean(s.downloadUrl) },
            shared: s,
          }
        }
        const access = await workspaceAttachment(ref, { purpose: 'embed', signal })
        return { access }
      },
      staleTime: safeStaleTimeMs,
      gcTime: Math.max(60_000, streamGrantTtlSeconds * 1000),
      retry: false,
      refetchOnWindowFocus: false,
    },
    activeQueryClient,
  )

  const handleRetry = useCallback(() => {
    setImageErrorState({ failed: false, autoRenewed: false })
    void attachmentQ.refetch()
  }, [attachmentQ])

  const handleImageError = useCallback(() => {
    setImageErrorState((prev) => {
      if (!prev.autoRenewed) {
        // Auto-renew once in case a cached preview-session token expired while the tab was idle.
        void attachmentQ.refetch()
        return { failed: false, autoRenewed: true }
      }
      return { failed: true, autoRenewed: true }
    })
  }, [attachmentQ])

  if (attachmentQ.isPending)
    return (
      <span
        role="status"
        className="inline-flex items-center gap-1.5 rounded bg-muted/50 px-2 py-0.5 text-xs text-muted-foreground"
      >
        {label} · {t('common.loading')}
      </span>
    )
  if (attachmentQ.isError || !attachmentQ.data?.access || imageErrorState.failed)
    return (
      <span>
        {label} · {t('share.attachmentUnavailable')}{' '}
        <button type="button" onClick={handleRetry}>
          {t('upload.retry')}
        </button>
      </span>
    )
  const item = attachmentQ.data.access
  const sharedPayload = attachmentQ.data.shared
  const preview = item.previewUrl && resolveApiUrl(item.previewUrl)
  const name = typeof label === 'string' && label ? label : item.name
  const iconLabel = (
    <>
      <Paperclip size={14} aria-hidden />
      {label || item.name}
    </>
  )
  const watermarkEnabled = Boolean(item.watermarkEnabled || parent.active)
  const disableDownload = parent.disableDownload || !item.canDownload
  const watermarkText = item.watermarkText || parent.watermarkText

  let content: ReactNode
  if (
    preview &&
    embed &&
    (item.previewKind
      ? item.previewKind === 'pdf'
      : isPdfFile(item.name, item.mimeType))
  ) {
    content = <MarkdownPdfEmbed src={preview} alt={name} width={width} />
  } else if (
    preview &&
    embed &&
    (item.previewKind
      ? item.previewKind === 'image'
      : isImageFile(item.name, item.mimeType))
  ) {
    content = (
      <MarkdownImage
        src={preview}
        alt={name}
        width={width}
        onLoad={() => {
          if (imageErrorState.failed || imageErrorState.autoRenewed) {
            setImageErrorState({ failed: false, autoRenewed: false })
          }
        }}
        onError={handleImageError}
      />
    )
  } else if (embed && isOfficeFile(item.name, item.mimeType, item.previewKind)) {
    content = (
      <OfficeAttachmentCard
        spaceId={spaceId}
        nodeId={nodeId}
        item={item}
        displayName={name}
        width={width}
        watermarkEnabled={watermarkEnabled}
        watermarkText={watermarkText}
        disableDownload={disableDownload}
        onOpenShared={share && sharedPayload ? () => share.open(sharedPayload) : undefined}
      />
    )
  } else if (!share) {
    content = (
      <Link
        className="inline-flex items-center gap-1"
        to={`/s/${spaceId}/node/${nodeId}`}
      >
        {iconLabel}
      </Link>
    )
  } else if (sharedPayload) {
    const payload = sharedPayload
    content = (
      <button
        type="button"
        className="inline-flex items-center gap-1 underline"
        onClick={() => share.open(payload)}
      >
        {iconLabel}
      </button>
    )
  } else {
    content = (
      <span className="inline-flex items-center gap-1">
        {iconLabel} · {t('viewer.binaryPreviewHint')}
      </span>
    )
  }
  if (
    watermarkEnabled === parent.active &&
    disableDownload === parent.disableDownload &&
    watermarkText === parent.watermarkText
  ) {
    return content
  }
  return (
    <WatermarkShield
      compact
      enabled={watermarkEnabled}
      disableDownload={disableDownload}
      watermarkText={watermarkText}
    >
      {content}
    </WatermarkShield>
  )
}
