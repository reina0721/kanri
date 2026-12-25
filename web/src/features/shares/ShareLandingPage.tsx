import { SharedAttachmentContext } from '@/features/preview/nodeAttachmentContext'
import type { NodeReference } from '@/lib/nodeUri'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@kanri/design-system/office'
import { SiteFooter } from '@/components/SiteFooter'
import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { ImageLightbox } from '@/features/preview/ImageLightbox'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type { ShareAccessPayload, SharePeekPayload, ShareTreeNode } from '@kanri/contracts-sdk'
import {
  isAudioFile,
  isEbookFile,
  isEditableTextFile,
  isEmailFile,
  isImageFile,
  isMarkdownFile,
  isOfficeFile,
  isPdfFile,
  isUnrenderableImageFile,
  isVideoFile,
  isZipFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import {
  AlertTriangle,
  ArrowLeft,
  BookOpenCheck,
  Clock,
  Download,
  Eye,
  EyeOff,
  File as FileIcon,
  FileArchive,
  FileText,
  Folder,
  Loader2,
  Lock,
  LogIn,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'

const PdfCanvasViewer = lazy(() =>
  import('@/features/preview/PdfCanvasViewer').then((m) => ({ default: m.PdfCanvasViewer })),
)
const OfficeDocumentViewer = lazy(() =>
  import('@/features/preview/OfficeDocumentViewer').then((m) => ({
    default: m.OfficeDocumentViewer,
  })),
)
const EmailArchiveViewer = lazy(() =>
  import('@/features/preview/EmailArchiveViewer').then((m) => ({
    default: m.EmailArchiveViewer,
  })),
)
const EpubBookViewer = lazy(() =>
  import('@/features/preview/EpubBookViewer').then((m) => ({ default: m.EpubBookViewer })),
)
const ZipPreviewViewer = lazy(() =>
  import('@/features/preview/ZipPreviewViewer').then((m) => ({ default: m.ZipPreviewViewer })),
)

type RenewShareStream = () => Promise<ShareAccessPayload>

function SharedTextPreview({ url, data, renew }: { url: string; data: ShareAccessPayload; renew?: RenewShareStream }) {
  const { t } = useTranslation('kanri')
  const lastUrl = useRef(url)
  const [request, setRequest] = useState<{ renew?: RenewShareStream }>({})
  const [result, setResult] = useState<'loading' | 'error' | 'denied' | { text: string }>('loading')

  useEffect(() => {
    const ctrl = new AbortController()
    async function load() {
      try {
        if (request.renew) {
          const fresh = await request.renew()
          if (ctrl.signal.aborted) return
          if (!fresh.previewUrl) {
            setResult('denied')
            return
          }
          lastUrl.current = resolveApiUrl(fresh.previewUrl)
        }
        const stream = lastUrl.current
        const response = await fetch(stream, {
          credentials: 'include',
          signal: ctrl.signal,
        })
        if (!response.ok) {
          if (!ctrl.signal.aborted) setResult([401, 403].includes(response.status) ? 'denied' : 'error')
          return
        }
        const text = await response.text()
        if (!ctrl.signal.aborted) setResult({ text })
      } catch (err) {
        if (!ctrl.signal.aborted) {
          const { status } = mapApiError(err)
          setResult(status === 401 || status === 403 ? 'denied' : 'error')
        }
      }
    }
    void load()
    return () => ctrl.abort()
  }, [request])

  if (result === 'loading') {
    return <div role="status" aria-label={t('common.loading')} className="flex justify-center py-14"><Loader2 className="size-5 animate-spin" /></div>
  }
  if (result === 'error' || result === 'denied') {
    return (
      <div role="alert" className="space-y-2 py-10 text-center">
        <p>{result === 'denied' ? t('viewer.streamDenied') : t('viewer.previewLoadFailed')}</p>
        <Button variant="outline" size="sm" onClick={() => {
          setResult('loading')
          setRequest({ renew: result === 'denied' ? renew : undefined })
        }}>{t('upload.retry')}</Button>
      </div>
    )
  }
  if (result.text === '') return <p className="py-10 text-center">{t('viewer.emptyFile')}</p>
  return isMarkdownFile(data.name, data.mimeType) ? (
    <div className="page-viewer__content p-3"><MarkdownPreview content={result.text} enableHeadlineLinks={false} /></div>
  ) : (
    <StructuredTextPreview name={data.name} mimeType={data.mimeType} content={result.text} />
  )
}

function ShareVisitExpiry({ deadline }: { deadline: string }) {
  const { t } = useTranslation('kanri')
  const [ended, setEnded] = useState(false)
  useEffect(() => {
    const remaining = Date.parse(deadline) - Date.now()
    if (!Number.isFinite(remaining)) return
    const timer = window.setTimeout(() => setEnded(true), Math.max(0, remaining))
    return () => window.clearTimeout(timer)
  }, [deadline])
  if (!ended) return null
  return (
    <div role="status" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3 text-sm">
      <span>{t('share.visitEnded')}</span>
      <Button size="sm" variant="outline" onClick={() => window.location.reload()}>{t('share.reopen')}</Button>
    </div>
  )
}

function SharedFileViewer({
  data,
  renew,
  shareToken,
  sharePassword,
  shareViewToken,
  nodeIdOverride,
}: {
  data: ShareAccessPayload
  renew?: RenewShareStream
  shareToken: string
  sharePassword?: string
  shareViewToken?: string
  nodeIdOverride?: string
}) {
  const { t } = useTranslation('kanri')
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const previewUrl = data.previewUrl ? resolveApiUrl(data.previewUrl) : ''
  const isPdf = isPdfFile(data.name, data.mimeType, data.previewKind)
  const isOffice = isOfficeFile(data.name, data.mimeType, data.previewKind)
  const isEmail = isEmailFile(data.name, data.mimeType, data.previewKind)
  const isEbook = isEbookFile(data.name, data.mimeType, data.previewKind)
  const isText = isEditableTextFile(data.name, data.mimeType, data.previewKind)
  const canDownload = data.mode === 'preview_and_download' && Boolean(data.downloadUrl)

  const authBase = useMemo(
    () => ({
      nodeId: nodeIdOverride,
      viewToken: shareViewToken || data.viewToken,
      password: sharePassword,
    }),
    [nodeIdOverride, shareViewToken, data.viewToken, sharePassword],
  )

  const getShareOfficeStatus = useCallback(
    (signal?: AbortSignal) => sharesAPI.getSharePreviewStatus(shareToken, { ...authBase, signal }),
    [shareToken, authBase],
  )
  const triggerShareOfficeRender = useCallback(
    (force?: boolean, signal?: AbortSignal) =>
      sharesAPI.triggerSharePreviewRender(shareToken, Boolean(force), { ...authBase, signal }),
    [shareToken, authBase],
  )
  const getShareOfficeDocumentUrl = useCallback(
    (cacheKey?: string) =>
      sharesAPI.getSharePreviewDocumentUrl(shareToken, { ...authBase, cacheKey }),
    [shareToken, authBase],
  )
  const getShareOfficePageUrl = useCallback(
    (page: number) => sharesAPI.getSharePreviewPageUrl(shareToken, page, authBase),
    [shareToken, authBase],
  )
  const loadShareSpreadsheetMeta = useCallback(
    (signal?: AbortSignal) =>
      sharesAPI.getShareSpreadsheetMeta(shareToken, { ...authBase, signal }),
    [shareToken, authBase],
  )
  const loadShareSpreadsheetRows = useCallback(
    (params: {
      sheetIndex: number
      offset: number
      limit: number
      q?: string
      filterCol?: number
      signal?: AbortSignal
    }) =>
      sharesAPI.getShareSpreadsheetRows(shareToken, params.sheetIndex, {
        ...authBase,
        offset: params.offset,
        limit: params.limit,
        q: params.q,
        filterCol: params.filterCol,
        signal: params.signal,
      }),
    [shareToken, authBase],
  )
  const loadShareSlidesMeta = useCallback(
    (signal?: AbortSignal) => sharesAPI.getShareSlidesMeta(shareToken, { ...authBase, signal }),
    [shareToken, authBase],
  )

  const handleDownloadShared = useCallback(() => {
    if (!canDownload || !data.downloadUrl) return
    window.open(resolveApiUrl(data.downloadUrl), '_blank', 'noopener,noreferrer')
  }, [canDownload, data.downloadUrl])

  return (
    <WatermarkShield
      enabled={Boolean(data.watermarkEnabled)}
      watermarkText={data.watermarkText}
      disableDownload={data.mode === 'preview_only'}
    >
      <div className="overflow-hidden rounded-xl border bg-card p-4">
        {previewUrl && isImageFile(data.name, data.mimeType, data.previewKind) ? (
          <ImageLightbox
            src={previewUrl}
            alt={data.name}
            onDownload={canDownload ? handleDownloadShared : undefined}
            renewSource={renew && (async () => {
              const fresh = await renew()
              if (!fresh.previewUrl) throw new Error(t('viewer.streamDenied'))
              return resolveApiUrl(fresh.previewUrl)
            })}
          />
        ) : previewUrl && isPdf ? (
          <Suspense fallback={<div className="flex justify-center py-14"><Loader2 className="size-5 animate-spin text-muted-foreground" /></div>}>
            <PdfCanvasViewer
              src={previewUrl}
              title={data.name}
              disableTextSelection={data.mode === 'preview_only'}
            />
          </Suspense>
        ) : isOffice ? (
          <Suspense fallback={<div className="flex justify-center py-14"><Loader2 className="size-5 animate-spin text-muted-foreground" /></div>}>
            <OfficeDocumentViewer
              filename={data.name}
              mimeType={data.mimeType}
              sizeBytes={data.sizeBytes}
              canDownload={canDownload}
              watermarkEnabled={Boolean(data.watermarkEnabled)}
              watermarkText={data.watermarkText}
              rawStreamUrl={
                data.rawStreamUrl
                  ? resolveApiUrl(data.rawStreamUrl)
                  : canDownload && data.downloadUrl && !data.watermarkEnabled
                    ? resolveApiUrl(data.downloadUrl)
                    : undefined
              }
              getStatus={getShareOfficeStatus}
              triggerRender={triggerShareOfficeRender}
              getDocumentUrl={getShareOfficeDocumentUrl}
              getPageUrl={getShareOfficePageUrl}
              loadSpreadsheetMeta={loadShareSpreadsheetMeta}
              loadSpreadsheetRows={loadShareSpreadsheetRows}
              loadSlidesMeta={loadShareSlidesMeta}
              onDownload={canDownload ? handleDownloadShared : undefined}
            />
          </Suspense>
        ) : previewUrl && isEmail ? (
          <Suspense fallback={<div className="flex justify-center py-14"><Loader2 className="size-5 animate-spin text-muted-foreground" /></div>}>
            <EmailArchiveViewer
              src={previewUrl}
              filename={data.name}
              canDownload={canDownload}
              blockRemoteImages={previewCfg.emailBlockRemoteImages}
            />
          </Suspense>
        ) : previewUrl && isEbook ? (
          <Suspense fallback={<div className="flex justify-center py-14"><Loader2 className="size-5 animate-spin text-muted-foreground" /></div>}>
            <EpubBookViewer
              src={previewUrl}
              title={data.name}
              disableTextSelection={data.mode === 'preview_only'}
            />
          </Suspense>
        ) : previewUrl && isZipFile(data.mimeType, data.name) ? (
          <Suspense fallback={<div className="flex justify-center py-14"><Loader2 className="size-5 animate-spin text-muted-foreground" /></div>}>
            <ZipPreviewViewer
              src={previewUrl}
              filename={data.name}
              sizeBytes={data.sizeBytes}
              canDownload={canDownload}
              onDownload={canDownload ? handleDownloadShared : undefined}
            />
          </Suspense>
        ) : isText ? (
          previewUrl ? (
            <SharedTextPreview key={previewUrl} url={previewUrl} data={data} renew={renew} />
          ) : (
            <p role="alert" className="py-10 text-center">{t('viewer.previewLoadFailed')}</p>
          )
        ) : previewUrl && isAudioFile(data.name, data.mimeType, data.previewKind) ? (
          <div className="flex justify-center py-10">
            <audio
              controls
              crossOrigin="use-credentials"
              controlsList={data.mode === 'preview_only' ? 'nodownload' : undefined}
              src={previewUrl}
              className="w-full max-w-lg"
            />
          </div>
        ) : previewUrl && isVideoFile(data.name, data.mimeType, data.previewKind) ? (
          <div className="flex justify-center bg-black/90 p-2 rounded">
            <video
              controls
              crossOrigin="use-credentials"
              controlsList={data.mode === 'preview_only' ? 'nodownload' : undefined}
              src={previewUrl}
              className="max-h-[70vh] max-w-full rounded"
            />
          </div>
        ) : (
          <div className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center">
            <FileIcon className="size-10 text-muted-foreground/50" />
            <p className="max-w-md text-sm text-muted-foreground">
              {isUnrenderableImageFile(data.name, data.mimeType)
                ? t('viewer.unrenderableImageHint')
                : t('viewer.binaryPreviewHint')}
            </p>
          </div>
        )}
      </div>
    </WatermarkShield>
  )
}

export default function ShareLandingPage() {
  const { token } = useParams()
  const account = useSessionStore(s => s.profile?.accountId)
  return <ShareReader key={`${token}:${account ?? ''}`} token={token ?? ''} />
}

function isCrossOriginApiEndpoint(): boolean {
  try {
    const resolved = resolveApiUrl('/api/v1/auth/session')
    const parsed = new URL(resolved, window.location.origin)
    return parsed.origin !== window.location.origin
  } catch {
    return false
  }
}

function ShareReader({ token }: { token: string }) {
  const { t, i18n } = useTranslation('kanri')
  const [openingId] = useState(() => Array.from(crypto.getRandomValues(new Uint8Array(16)),
    byte => byte.toString(16).padStart(2, '0')).join(''))
  const navigate = useNavigate()
  const profile = useSessionStore((s) => s.profile)
  const logoUrl = useSiteConfigStore((s) => s.config.logoUrl)
  const siteName = useSiteConfigStore((s) => s.config.siteName)

  const [peek, setPeek] = useState<SharePeekPayload | null>(null)
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [unlockedPassword, setUnlockedPassword] = useState<string | undefined>(undefined)
  const [archivePassword, setArchivePassword] = useState<string | undefined>(undefined)
  const [downloadingZip, setDownloadingZip] = useState(false)
  const [loading, setLoading] = useState(true)
  const [unlocking, setUnlocking] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [data, setData] = useState<ShareAccessPayload | null>(null)
  const [crossOriginCookieBlocked, setCrossOriginCookieBlocked] = useState(false)

  // Shared folder navigation & pagination (>100 items)
  const [folderTrail, setFolderTrail] = useState<Array<{ nodeId?: string; name: string }>>([])
  const [folderItems, setFolderItems] = useState<ShareTreeNode[]>([])
  const [folderPage, setFolderPage] = useState(1)
  const [folderHasMore, setFolderHasMore] = useState(false)
  const [folderLoading, setFolderLoading] = useState(false)
  const [folderLoadingMore, setFolderLoadingMore] = useState(false)
  const [selectedFile, setSelectedFile] = useState<ShareAccessPayload | null>(null)

  const loadFolderChildren = useCallback(
    async (
      parentId?: string,
      pwd?: string,
      viewToken?: string,
      page = 1,
      append = false,
    ) => {
      if (!token) return
      if (append) {
        setFolderLoadingMore(true)
      } else {
        setFolderLoading(true)
      }
      try {
        const res = await sharesAPI.listShareTree(token, {
          parentId,
          password: pwd,
          viewToken,
          page,
          pageSize: 100,
        })
        setFolderItems((prev) => {
          if (!append) return res.items
          const seen = new Set(prev.map((item) => item.nodeId))
          return [...prev, ...res.items.filter((item) => !seen.has(item.nodeId))]
        })
        setFolderPage(page)
        setFolderHasMore(Boolean(res.page?.hasMore))
      } catch (err) {
        setError(mapApiError(err).message)
      } finally {
        if (append) {
          setFolderLoadingMore(false)
        } else {
          setFolderLoading(false)
        }
      }
    },
    [token],
  )

  const resolveShare = useCallback(
    async (pwd?: string) => {
      if (!token) return
      setUnlocking(true)
      setError(null)
      try {
        const res = await sharesAPI.accessShareLink(token, pwd, openingId)
        setData(res)
        setUnlockedPassword(res.viewToken ? undefined : pwd)
        setArchivePassword(pwd || undefined)
        setSelectedFile(null)
        if (res.kind === 'folder') {
          setFolderTrail([{ nodeId: undefined, name: res.name }])
          await loadFolderChildren(undefined, res.viewToken ? undefined : pwd, res.viewToken)
        }
      } catch (err) {
        setError(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setUnlocking(false)
        setLoading(false)
      }
    },
    [token, openingId, loadFolderChildren, t],
  )

  useEffect(() => {
    if (!token) return
    let cancelled = false
    setLoading(true)
    setError(null)
    setData(null)
    setPeek(null)

    sharesAPI
      .peekShareLink(token)
      .then((info) => {
        if (cancelled) return
        setPeek(info)
        if (info.expired) {
          setLoading(false)
          return
        }
        if (info.requiresAuth && !profile) {
          setLoading(false)
          return
        }
        if (info.hasPassword) {
          setLoading(false)
          return
        }
        void resolveShare(undefined)
      })
      .catch((err) => {
        if (!cancelled) {
          setError(mapApiError(err, t('share.expiredDesc')).message)
          setLoading(false)
        }
      })

    return () => {
      cancelled = true
    }
  }, [token, profile, resolveShare, t])

  useEffect(() => {
    if (!peek?.requiresAuth || profile) {
      setCrossOriginCookieBlocked(false)
      return
    }
    if (!isCrossOriginApiEndpoint() || typeof authAPI.getSessionStatus !== 'function') {
      setCrossOriginCookieBlocked(false)
      return
    }
    let cancelled = false
    authAPI
      .getSessionStatus()
      .then((status) => {
        if (!cancelled) {
          setCrossOriginCookieBlocked(!status?.authenticated)
        }
      })
      .catch(() => {
        if (!cancelled) {
          setCrossOriginCookieBlocked(true)
        }
      })
    return () => {
      cancelled = true
    }
  }, [peek?.requiresAuth, profile])

  const openChildNode = async (item: ShareTreeNode) => {
    if (!token) return
    if (item.kind === 'folder') {
      setSelectedFile(null)
      setFolderTrail((prev) => [...prev, { nodeId: item.nodeId, name: item.name }])
      await loadFolderChildren(item.nodeId, unlockedPassword, data?.viewToken)
      return
    }
    setFolderLoading(true)
    try {
      const payload = await sharesAPI.accessShareNode(token, item.nodeId, unlockedPassword, data?.viewToken)
      setSelectedFile(payload)
    } catch (err) {
      setError(mapApiError(err).message)
    } finally {
      setFolderLoading(false)
    }
  }

  const navigateTrail = async (idx: number) => {
    const nextTrail = folderTrail.slice(0, idx + 1)
    const target = nextTrail[nextTrail.length - 1]
    setFolderTrail(nextTrail)
    setSelectedFile(null)
    await loadFolderChildren(target?.nodeId, unlockedPassword, data?.viewToken)
  }

  const handleDownloadFolderZip = async () => {
    if (!token || !data) return
    const url = sharesAPI.getShareArchiveZipUrl(token)
    if (!archivePassword) {
      window.open(url, '_blank', 'noopener,noreferrer')
      return
    }
    setDownloadingZip(true)
    try {
      const res = await fetch(url, {
        credentials: 'include',
        headers: { 'X-Kanri-Share-Password': archivePassword },
      })
      if (!res.ok) {
        toast.error(t('common.unknownError'))
        return
      }
      const blob = await res.blob()
      const objUrl = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = objUrl
      anchor.download = `${data.name || 'archive'}.zip`
      document.body.appendChild(anchor)
      anchor.click()
      anchor.remove()
      window.setTimeout(() => URL.revokeObjectURL(objUrl), 10_000)
    } catch {
      toast.error(t('common.unknownError'))
    } finally {
      setDownloadingZip(false)
    }
  }

  const [openedAttachment, setOpenedAttachment] = useState<ShareAccessPayload | null>(null)
  const attachments = useMemo(() => ({
    cacheKey: `${token}:${data?.viewToken ?? ''}`,
    open: setOpenedAttachment,
    load: async (ref: NodeReference) => {
      if (!data || ref.spaceId !== data.spaceId) throw new Error(t('share.attachmentUnavailable'))
      return sharesAPI.accessShareNode(token, ref.nodeId, unlockedPassword, data.viewToken)
    },
  }), [data, token, unlockedPassword, t])

  const effectiveExpiresAt = data?.expiresAt || peek?.expiresAt || null
  const remainingViews =
    peek?.maxViews !== undefined && peek.maxViews > 0
      ? Math.max(0, peek.maxViews - (peek.viewCount ?? 0))
      : null
  const currentFolderId = folderTrail[folderTrail.length - 1]?.nodeId

  return (
    <SharedAttachmentContext.Provider value={attachments}>
    <div className="min-h-screen bg-background p-4 sm:p-6">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-3 focus:z-[100] focus:rounded-md focus:bg-primary focus:px-3 focus:py-1.5 focus:text-xs focus:font-medium focus:text-primary-foreground focus:shadow-md"
        data-testid="share-skip-to-main-link"
      >
        {t('a11y.skipToMain')}
      </a>
      <main id="main-content" tabIndex={-1} className="mx-auto max-w-5xl space-y-6 focus:outline-none">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b pb-4">
          <div className="flex items-center gap-2">
            {logoUrl ? <img src={resolveApiUrl(logoUrl)} alt="" className="size-6 object-contain" /> : <BookOpenCheck className="size-6 text-primary" />}
            <h1 className="text-lg font-semibold">
              {siteName ? `${siteName} · ` : ''}
              {data?.kind === 'folder' || peek?.kind === 'folder'
                ? t('share.shareFolderTitle')
                : t('share.landingTitle')}
            </h1>
          </div>
          {(effectiveExpiresAt || remainingViews !== null) && (
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              {effectiveExpiresAt && (
                <span
                  className="inline-flex items-center gap-1 rounded-full border bg-muted/40 px-2.5 py-0.5"
                  data-testid="share-meta-expiry"
                >
                  <Clock className="size-3" />
                  <span>
                    {t('share.expiresAtLabel', {
                      date: formatDateTime(effectiveExpiresAt, i18n.language),
                    })}
                  </span>
                </span>
              )}
              {remainingViews !== null && (
                <span
                  className="inline-flex items-center gap-1 rounded-full border bg-muted/40 px-2.5 py-0.5"
                  data-testid="share-meta-remaining-views"
                >
                  <Eye className="size-3" />
                  <span>{t('share.remainingViews', { count: remainingViews })}</span>
                </span>
              )}
            </div>
          )}
        </div>

        {data?.viewExpiresAt && <ShareVisitExpiry key={data.viewExpiresAt} deadline={data.viewExpiresAt} />}
        {loading ? (
          <div className="flex justify-center py-20">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
          </div>
        ) : peek?.expired ? (
          <div className="mx-auto max-w-md rounded-2xl border bg-card p-8 text-center space-y-3">
            <Clock className="mx-auto size-10 text-muted-foreground/50" />
            <h2 className="text-lg font-semibold">{t('share.expiredTitle')}</h2>
            <p className="text-sm text-muted-foreground">{t('share.expiredDesc')}</p>
          </div>
        ) : peek?.requiresAuth && !profile ? (
          <div className="mx-auto max-w-md rounded-2xl border bg-card p-8 text-center space-y-4">
            <Lock className="mx-auto size-10 text-primary" />
            <h2 className="text-lg font-semibold">{t('share.authRequiredTitle')}</h2>
            <p className="text-sm text-muted-foreground">{t('share.authRequiredDesc')}</p>
            {crossOriginCookieBlocked && (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-left text-xs text-amber-800 dark:text-amber-200"
                data-testid="share-cross-origin-cookie-banner"
              >
                <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                <div className="space-y-0.5">
                  <p className="font-medium">{t('share.crossOriginCookieTitle')}</p>
                  <p className="text-[11px] opacity-90">{t('share.crossOriginCookieDesc')}</p>
                </div>
              </div>
            )}
            <Button
              onClick={() =>
                navigate(`/login?redirect=${encodeURIComponent(`/share/${token}`)}`)
              }
              className="gap-2"
            >
              <LogIn className="size-4" />
              {t('share.signInToView')}
            </Button>
          </div>
        ) : peek?.hasPassword && !data ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void resolveShare(password)
            }}
            className="mx-auto max-w-sm space-y-4 rounded-xl border bg-card p-6"
          >
            <div className="flex items-center gap-2 text-sm font-medium">
              <Lock className="size-4 text-primary" />
              <span>{t('share.passwordRequired')}</span>
            </div>
            {error && <p className="text-xs text-destructive">{error}</p>}
            <div className="relative">
              <Input
                type={showPassword ? 'text' : 'password'}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={t('share.passwordLabel')}
                className="pr-9"
                required
                autoFocus
              />
              <button
                type="button"
                onClick={() => setShowPassword((prev) => !prev)}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                aria-label={showPassword ? t('share.hidePassword') : t('share.showPassword')}
                data-testid="share-unlock-password-toggle"
              >
                {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
              </button>
            </div>
            <Button type="submit" className="w-full" disabled={unlocking}>
              {unlocking && <Loader2 className="size-3.5 animate-spin mr-1.5" />}
              {t('share.unlockButton')}
            </Button>
          </form>
        ) : error || !data ? (
          <div className="rounded-xl border p-12 text-center text-sm text-destructive">
            {error || t('share.expiredDesc')}
          </div>
        ) : data.kind === 'folder' ? (
          <div className="space-y-4">
            {/* Folder breadcrumbs & ZIP download */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5 text-sm">
                {folderTrail.map((crumb, idx) => (
                  <span key={`${crumb.nodeId ?? 'root'}-${idx}`} className="inline-flex items-center gap-1.5">
                    {idx > 0 && <span className="text-muted-foreground">/</span>}
                    <button
                      type="button"
                      onClick={() => void navigateTrail(idx)}
                      className={`rounded px-1.5 py-0.5 ${
                        idx === folderTrail.length - 1 && !selectedFile
                          ? 'font-semibold text-foreground'
                          : 'text-muted-foreground hover:bg-muted'
                      }`}
                    >
                      {crumb.name}
                    </button>
                  </span>
                ))}
                {selectedFile && (
                  <>
                    <span className="text-muted-foreground">/</span>
                    <span className="font-semibold text-foreground">{selectedFile.name}</span>
                  </>
                )}
              </div>
              {data.mode === 'preview_and_download' && !selectedFile && (
                archivePassword ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={downloadingZip}
                    onClick={() => void handleDownloadFolderZip()}
                    className="gap-1.5"
                    data-testid="share-download-zip-btn"
                  >
                    {downloadingZip ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <FileArchive className="size-4" />
                    )}
                    <span>{t('share.downloadFolderZip')}</span>
                  </Button>
                ) : (
                  <Button
                    asChild
                    size="sm"
                    variant="outline"
                    className="gap-1.5"
                    data-testid="share-download-zip-btn"
                  >
                    <a
                      href={sharesAPI.getShareArchiveZipUrl(token)}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      <FileArchive className="size-4" />
                      <span>{t('share.downloadFolderZip')}</span>
                    </a>
                  </Button>
                )
              )}
            </div>

            {selectedFile ? (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="gap-1.5"
                    onClick={() => setSelectedFile(null)}
                  >
                    <ArrowLeft className="size-3.5" />
                    {t('share.backToParent')}
                  </Button>
                  {selectedFile.downloadUrl && selectedFile.mode === 'preview_and_download' && (
                    <Button asChild size="sm" className="gap-1.5">
                      <a
                        href={resolveApiUrl(selectedFile.downloadUrl)}
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        <Download className="size-4" />
                        <span>{t('viewer.download')}</span>
                      </a>
                    </Button>
                  )}
                </div>
                <SharedFileViewer
                  data={selectedFile}
                  shareToken={token}
                  sharePassword={unlockedPassword}
                  shareViewToken={data.viewToken}
                  nodeIdOverride={selectedFile.nodeId}
                  renew={() => attachments.load({ spaceId: selectedFile.spaceId, nodeId: selectedFile.nodeId })}
                />
              </div>
            ) : folderLoading ? (
              <div className="flex justify-center py-16">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : folderItems.length === 0 ? (
              <div className="rounded-xl border border-dashed py-14 text-center text-sm text-muted-foreground">
                {t('share.folderEmpty')}
              </div>
            ) : (
              <div className="space-y-3">
                <div className="overflow-hidden rounded-xl border bg-card">
                  <table className="w-full text-sm">
                    <tbody className="divide-y">
                      {folderItems.map((item) => (
                        <tr
                          key={item.nodeId}
                          tabIndex={0}
                          onClick={() => void openChildNode(item)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              void openChildNode(item)
                            }
                          }}
                          className="cursor-pointer hover:bg-muted/40 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                        >
                          <td className="px-4 py-3">
                            <div className="flex items-center gap-2.5">
                              {item.kind === 'folder' ? (
                                <Folder className="size-4 text-amber-500 shrink-0" />
                              ) : (
                                <FileText className="size-4 text-primary shrink-0" />
                              )}
                              <span className="font-medium">{item.name}</span>
                            </div>
                          </td>
                          <td className="hidden px-4 py-3 text-xs text-muted-foreground sm:table-cell">
                            {item.kind === 'file' && item.sizeBytes !== undefined
                              ? formatBytes(item.sizeBytes)
                              : '—'}
                          </td>
                          <td className="px-4 py-3 text-right text-xs text-muted-foreground">
                            {formatRelativeTime(item.updatedAt, i18n.language)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {folderHasMore && (
                  <div className="flex justify-center">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={folderLoadingMore}
                      onClick={() =>
                        void loadFolderChildren(
                          currentFolderId,
                          unlockedPassword,
                          data?.viewToken,
                          folderPage + 1,
                          true,
                        )
                      }
                      data-testid="share-folder-load-more"
                    >
                      {folderLoadingMore && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                      {t('common.loadMore')}
                    </Button>
                  </div>
                )}
              </div>
            )}
          </div>
        ) : (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-xl font-semibold">{data.name}</h2>
                <p className="text-xs text-muted-foreground">
                  {data.sizeBytes !== undefined ? formatBytes(data.sizeBytes) : ''}
                </p>
              </div>
              {data.downloadUrl && data.mode === 'preview_and_download' && (
                <Button asChild size="sm" className="gap-1.5">
                  <a
                    href={resolveApiUrl(data.downloadUrl)}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    <Download className="size-4" />
                    <span>{t('viewer.download')}</span>
                  </a>
                </Button>
              )}
            </div>

            <SharedFileViewer
              data={data}
              shareToken={token}
              sharePassword={unlockedPassword}
              shareViewToken={data.viewToken}
              renew={() => attachments.load({ spaceId: data.spaceId, nodeId: data.nodeId })}
            />
          </div>
        )}
        {openedAttachment && <Dialog open onOpenChange={open => { if (!open) setOpenedAttachment(null) }}>
          <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-4xl">
            <DialogHeader><DialogTitle>{openedAttachment.name}</DialogTitle></DialogHeader>
            <SharedFileViewer
              data={openedAttachment}
              shareToken={token}
              sharePassword={unlockedPassword}
              shareViewToken={data?.viewToken}
              nodeIdOverride={openedAttachment.nodeId}
              renew={() => attachments.load(openedAttachment)}
            />
            {openedAttachment.downloadUrl && <Button asChild><a href={resolveApiUrl(openedAttachment.downloadUrl)}>{t('viewer.download')}</a></Button>}
          </DialogContent>
        </Dialog>}
        <SiteFooter />
      </main>
    </div>
    </SharedAttachmentContext.Provider>
  )
}
