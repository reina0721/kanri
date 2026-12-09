import { SiteFooter } from '@/components/SiteFooter'
import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ImageLightbox } from '@/features/preview/ImageLightbox'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { PdfCanvasViewer } from '@/features/preview/PdfCanvasViewer'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as sharesAPI from '@/lib/api/shares'
import type { ShareAccessPayload, SharePeekPayload, ShareTreeNode } from '@/lib/api/types'
import {
  isAudioFile,
  isEditableTextFile,
  isImageFile,
  isMarkdownFile,
  isPdfFile,
  isVideoFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import {
  ArrowLeft,
  BookOpenCheck,
  Clock,
  Download,
  File as FileIcon,
  FileText,
  Folder,
  Loader2,
  Lock,
  LogIn,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'

function SharedFileViewer({ data }: { data: ShareAccessPayload }) {
  const { t } = useTranslation('kanri')
  const [textContent, setTextContent] = useState<string | null>(null)
  const [textLoading, setTextLoading] = useState(false)

  const previewUrl = data.previewUrl ? resolveApiUrl(data.previewUrl) : ''
  const isText = Boolean(
    previewUrl && isEditableTextFile(data.name, data.mimeType, data.previewKind),
  )

  useEffect(() => {
    if (!isText || !previewUrl) {
      setTextContent(null)
      return
    }
    const ctrl = new AbortController()
    setTextLoading(true)
    fetch(previewUrl, {
      credentials: previewUrl.startsWith('/') ? 'include' : 'omit',
      signal: ctrl.signal,
    })
      .then((res) => (res.ok ? res.text() : Promise.reject(new Error(`HTTP ${res.status}`))))
      .then((txt) => {
        if (!ctrl.signal.aborted) {
          setTextContent(txt)
          setTextLoading(false)
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) {
          setTextContent(null)
          setTextLoading(false)
        }
      })
    return () => ctrl.abort()
  }, [isText, previewUrl])

  return (
    <WatermarkShield
      enabled={Boolean(data.watermarkEnabled) || data.mode === 'preview_only'}
      watermarkText={data.watermarkText || 'Kanri Shared Preview'}
      disableDownload={data.mode === 'preview_only'}
    >
      <div className="overflow-hidden rounded-xl border bg-card p-4">
        {previewUrl && isImageFile(data.name, data.mimeType, data.previewKind) ? (
          <ImageLightbox src={previewUrl} alt={data.name} />
        ) : previewUrl && isPdfFile(data.name, data.mimeType, data.previewKind) ? (
          <PdfCanvasViewer src={previewUrl} title={data.name} />
        ) : isText ? (
          textLoading ? (
            <div className="flex justify-center py-14 text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          ) : textContent !== null ? (
            isMarkdownFile(data.name, data.mimeType) ? (
              <div className="page-viewer__content p-3">
                <MarkdownPreview content={textContent} enableHeadlineLinks={false} />
              </div>
            ) : (
              <StructuredTextPreview
                name={data.name}
                mimeType={data.mimeType}
                content={textContent}
              />
            )
          ) : (
            <p className="py-12 text-center text-sm text-muted-foreground">
              {t('viewer.binaryPreviewHint')}
            </p>
          )
        ) : previewUrl && isAudioFile(data.name, data.mimeType, data.previewKind) ? (
          <div className="flex justify-center py-10">
            <audio
              controls
              controlsList={data.mode === 'preview_only' ? 'nodownload' : undefined}
              src={previewUrl}
              className="w-full max-w-lg"
            />
          </div>
        ) : previewUrl && isVideoFile(data.name, data.mimeType, data.previewKind) ? (
          <div className="flex justify-center bg-black/90 p-2 rounded">
            <video
              controls
              controlsList={data.mode === 'preview_only' ? 'nodownload' : undefined}
              src={previewUrl}
              className="max-h-[70vh] max-w-full rounded"
            />
          </div>
        ) : (
          <div className="flex flex-col items-center justify-center gap-3 py-14 text-center">
            <FileIcon className="size-10 text-muted-foreground/50" />
            <p className="text-sm text-muted-foreground">{t('viewer.binaryPreviewHint')}</p>
          </div>
        )}
      </div>
    </WatermarkShield>
  )
}

export default function ShareLandingPage() {
  const { t, i18n } = useTranslation('kanri')
  const { token } = useParams()
  const navigate = useNavigate()
  const profile = useSessionStore((s) => s.profile)
  const logoUrl = useSiteConfigStore((s) => s.config.logoUrl)
  const siteName = useSiteConfigStore((s) => s.config.siteName)

  const [peek, setPeek] = useState<SharePeekPayload | null>(null)
  const [password, setPassword] = useState('')
  const [unlockedPassword, setUnlockedPassword] = useState<string | undefined>(undefined)
  const [loading, setLoading] = useState(true)
  const [unlocking, setUnlocking] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [data, setData] = useState<ShareAccessPayload | null>(null)

  // Shared folder navigation
  const [folderTrail, setFolderTrail] = useState<Array<{ nodeId?: string; name: string }>>([])
  const [folderItems, setFolderItems] = useState<ShareTreeNode[]>([])
  const [folderLoading, setFolderLoading] = useState(false)
  const [selectedFile, setSelectedFile] = useState<ShareAccessPayload | null>(null)

  const loadFolderChildren = useCallback(
    async (parentId?: string, pwd?: string) => {
      if (!token) return
      setFolderLoading(true)
      try {
        const res = await sharesAPI.listShareTree(token, { parentId, password: pwd })
        setFolderItems(res.items)
      } catch (err) {
        setError(mapApiError(err).message)
      } finally {
        setFolderLoading(false)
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
        const res = await sharesAPI.accessShareLink(token, pwd)
        setData(res)
        setUnlockedPassword(pwd)
        setSelectedFile(null)
        if (res.kind === 'folder') {
          setFolderTrail([{ nodeId: undefined, name: res.name }])
          await loadFolderChildren(undefined, pwd)
        }
      } catch (err) {
        setError(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setUnlocking(false)
        setLoading(false)
      }
    },
    [token, loadFolderChildren, t],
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

  const openChildNode = async (item: ShareTreeNode) => {
    if (!token) return
    if (item.kind === 'folder') {
      setSelectedFile(null)
      setFolderTrail((prev) => [...prev, { nodeId: item.nodeId, name: item.name }])
      await loadFolderChildren(item.nodeId, unlockedPassword)
      return
    }
    setFolderLoading(true)
    try {
      const payload = await sharesAPI.accessShareNode(token, item.nodeId, unlockedPassword)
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
    await loadFolderChildren(target?.nodeId, unlockedPassword)
  }

  return (
    <div className="min-h-screen bg-background p-6">
      <div className="mx-auto max-w-5xl space-y-6">
        <div className="flex items-center justify-between gap-2 border-b pb-4">
          <div className="flex items-center gap-2">
            {logoUrl ? <img src={resolveApiUrl(logoUrl)} alt="" className="size-6 object-contain" /> : <BookOpenCheck className="size-6 text-primary" />}
            <h1 className="text-lg font-semibold">
              {siteName ? `${siteName} · ` : ''}
              {data?.kind === 'folder' || peek?.kind === 'folder'
                ? t('share.shareFolderTitle')
                : t('share.landingTitle')}
            </h1>
          </div>
        </div>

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
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={t('share.passwordLabel')}
              required
              autoFocus
            />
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
            {/* Folder breadcrumbs */}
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
                <SharedFileViewer data={selectedFile} />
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
              <div className="overflow-hidden rounded-xl border bg-card">
                <table className="w-full text-sm">
                  <tbody className="divide-y">
                    {folderItems.map((item) => (
                      <tr
                        key={item.nodeId}
                        onClick={() => void openChildNode(item)}
                        className="cursor-pointer hover:bg-muted/40 transition-colors"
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

            <SharedFileViewer data={data} />
          </div>
        )}
        <SiteFooter />
      </div>
    </div>
  )
}
