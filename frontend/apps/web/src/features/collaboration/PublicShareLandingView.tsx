'use client'

import './i18n'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import Papa from 'papaparse'
import {
  ArrowLeft,
  ChevronRight,
  Clock,
  Download,
  Eye,
  EyeOff,
  FileArchive,
  FileText,
  Folder,
  KeyRound,
  Loader2,
  Lock,
  LogIn,
  RefreshCw,
  Search,
  ShieldAlert,
} from 'lucide-react'
import { FileSuiteIcon, inferSuiteKind } from '@/components/shell/FileSuiteIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { cn, formatBytes, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  accessShareLink,
  accessShareNode,
  getShareArchiveZipUrl,
  getSharePreviewDocumentUrl,
  getSharePreviewStatus,
  getShareSpreadsheetMeta,
  getShareSpreadsheetRows,
  listShareTree,
  peekShareLink,
  triggerSharePreviewRender,
} from './api'
import { WatermarkShield } from './WatermarkShield'
import type {
  ShareAccessPayload,
  SharePeekPayload,
  ShareSpreadsheetMeta,
  ShareSpreadsheetRowsPage,
  ShareTreeNode,
} from './types'

export interface SharePreviewRenderContext {
  token: string
  data: ShareAccessPayload
  password?: string
  viewToken?: string
  nodeIdOverride?: string
}

export interface PublicShareLandingViewProps {
  token: string
  renderPreview?: (ctx: SharePreviewRenderContext) => React.ReactNode
}

function isMarkdownFilename(name: string, mimeType?: string): boolean {
  const lower = (name || '').toLowerCase()
  const mime = (mimeType || '').toLowerCase()
  return lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.kdoc') || mime === 'text/markdown'
}

function isTextLikeFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'markdown' || previewKind === 'text' || previewKind === 'code') return true
  const mime = (mimeType || '').toLowerCase()
  if (mime.startsWith('text/') || mime === 'application/json' || mime === 'application/xml') return true
  return /\.(md|markdown|kdoc|txt|json|yaml|yml|toml|xml|csv|ts|tsx|js|jsx|go|py|rs|java|c|cpp|h|css|html|sh|sql|log|ini|env)$/i.test(
    name || '',
  )
}

function isSpreadsheetFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'spreadsheet') return true
  const lower = (name || '').toLowerCase()
  const mime = (mimeType || '').toLowerCase()
  return (
    /\.(xlsx|xls|ods|ksheet)$/i.test(lower) ||
    mime.includes('spreadsheet') ||
    mime.includes('excel')
  )
}

function isOfficeConvertibleFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'office' || previewKind === 'slides') return true
  const lower = (name || '').toLowerCase()
  return /\.(docx|doc|pptx|ppt|odt|odp|rtf)$/i.test(lower) || Boolean(mimeType?.includes('officedocument'))
}

function StandaloneSpreadsheetPreview({
  token,
  nodeId,
  password,
  viewToken,
}: {
  token: string
  nodeId?: string
  password?: string
  viewToken?: string
}) {
  const { t } = useTranslation('kanri')
  const [meta, setMeta] = useState<ShareSpreadsheetMeta | null>(null)
  const [sheetIndex, setSheetIndex] = useState(0)
  const [rowsPage, setRowsPage] = useState<ShareSpreadsheetRowsPage | null>(null)
  const [allRows, setAllRows] = useState<ShareSpreadsheetRowsPage['rows']>([])
  const [searchQ, setSearchQ] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    setLoading(true)
    setError(null)
    getShareSpreadsheetMeta(token, { nodeId, password, viewToken, signal: ctrl.signal })
      .then((m) => {
        if (ctrl.signal.aborted) return
        setMeta(m)
        const firstVisible = m.sheets.find((s) => !s.hidden) ?? m.sheets[0]
        setSheetIndex(firstVisible?.index ?? 0)
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) setError(mapApiError(err).message)
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [token, nodeId, password, viewToken])

  const loadRows = useCallback(
    async (offset: number, append: boolean) => {
      try {
        const page = await getShareSpreadsheetRows(token, sheetIndex, {
          nodeId,
          password,
          viewToken,
          offset,
          limit: 80,
          q: searchQ.trim() || undefined,
        })
        setRowsPage(page)
        setAllRows((prev) => (append ? [...prev, ...page.rows] : page.rows))
      } catch (err) {
        setError(mapApiError(err).message)
      }
    },
    [token, sheetIndex, nodeId, password, viewToken, searchQ],
  )

  useEffect(() => {
    if (!meta) return
    void loadRows(0, false)
  }, [meta, loadRows])

  if (loading) {
    return (
      <div className="flex items-center justify-center gap-2 py-12 text-xs text-muted-foreground">
        <Loader2 className="size-4 animate-spin" />
        <span>{t('share.loadingPreview')}</span>
      </div>
    )
  }

  if (error || !meta) {
    return <p className="py-10 text-center text-xs text-muted-foreground">{error || t('share.previewUnavailable')}</p>
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap gap-1">
          {meta.sheets.map((s) => (
            <Button
              key={s.index}
              type="button"
              size="sm"
              variant={s.index === sheetIndex ? 'secondary' : 'ghost'}
              className="h-7 text-xs"
              onClick={() => setSheetIndex(s.index)}
            >
              {s.name}
            </Button>
          ))}
        </div>
        <div className="relative w-52">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={searchQ}
            onChange={(e) => setSearchQ(e.target.value)}
            placeholder={t('share.spreadsheetFilterPlaceholder')}
            className="h-7 pl-8 text-xs"
          />
        </div>
      </div>

      <div className="max-h-[65vh] overflow-auto rounded-lg border">
        <table className="w-full border-collapse text-xs">
          <tbody>
            {allRows.map((row) => (
              <tr key={row.rowNumber} className="border-b last:border-b-0 hover:bg-muted/30">
                <td className="tabular-nums w-10 select-none border-r bg-muted/40 px-2 py-1 text-right text-[10px] text-muted-foreground">
                  {row.rowNumber}
                </td>
                {row.cells.map((cell) => (
                  <td
                    key={cell.col}
                    className={cn(
                      'max-w-[260px] truncate border-r px-2.5 py-1 last:border-r-0',
                      cell.bold && 'font-semibold',
                    )}
                    title={cell.value}
                  >
                    {cell.value}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {rowsPage?.hasMore && (
        <div className="flex justify-center">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void loadRows(allRows.length, true)}
          >
            {t('share.spreadsheetLoadMore')}
          </Button>
        </div>
      )}
    </div>
  )
}

function StandaloneSharedFilePreview({
  token,
  data,
  password,
  viewToken,
  nodeIdOverride,
}: SharePreviewRenderContext) {
  const { t } = useTranslation('kanri')
  const previewUrl = data.previewUrl ? resolveApiUrl(data.previewUrl) : ''
  const suite = inferSuiteKind(data.name, data.kind, data.mimeType)
  const isPdf = suite === 'pdf' || data.previewKind === 'pdf'
  const isImage = suite === 'image' || data.previewKind === 'image'
  const isVideo = suite === 'video' || data.previewKind === 'video'
  const isAudio = suite === 'audio' || data.previewKind === 'audio'
  const isCsv = data.name.toLowerCase().endsWith('.csv')
  const isSpreadsheet = !isCsv && isSpreadsheetFile(data.name, data.mimeType, data.previewKind)
  const isOffice = !isSpreadsheet && isOfficeConvertibleFile(data.name, data.mimeType, data.previewKind)
  const isText = isTextLikeFile(data.name, data.mimeType, data.previewKind)
  const canDownload = data.mode === 'preview_and_download' && Boolean(data.downloadUrl)

  const [textContent, setTextContent] = useState<string | null>(null)
  const [textLoading, setTextLoading] = useState(false)
  const [textError, setTextError] = useState<string | null>(null)

  const [officePdfUrl, setOfficePdfUrl] = useState<string | null>(null)
  const [officeStatus, setOfficeStatus] = useState<string>('')

  useEffect(() => {
    if (!isText || !previewUrl) {
      setTextContent(null)
      setTextError(null)
      setTextLoading(false)
      return
    }
    const ctrl = new AbortController()
    setTextContent(null)
    setTextLoading(true)
    setTextError(null)
    fetch(previewUrl, { credentials: 'include', signal: ctrl.signal })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        return res.text()
      })
      .then((txt) => {
        if (!ctrl.signal.aborted) setTextContent(txt)
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) setTextError(mapApiError(err, t('viewer.streamDenied')).message)
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setTextLoading(false)
      })
    return () => ctrl.abort()
  }, [isText, previewUrl, t])

  useEffect(() => {
    if (!isOffice) {
      setOfficePdfUrl(null)
      setOfficeStatus('')
      return
    }
    const ctrl = new AbortController()
    let pollTimer: number | undefined
    let attempts = 0
    setOfficePdfUrl(null)
    setOfficeStatus('pending')

    const pollStatus = async (allowTrigger: boolean) => {
      try {
        let st = await getSharePreviewStatus(token, {
          nodeId: nodeIdOverride,
          password,
          viewToken,
          signal: ctrl.signal,
        })
        if (allowTrigger && (st.status === 'none' || st.status === 'failed')) {
          st = await triggerSharePreviewRender(token, false, {
            nodeId: nodeIdOverride,
            password,
            viewToken,
            signal: ctrl.signal,
          })
        }
        if (ctrl.signal.aborted) return
        setOfficeStatus(st.status)
        if (st.status === 'ready') {
          setOfficePdfUrl(
            getSharePreviewDocumentUrl(token, {
              nodeId: nodeIdOverride,
              password,
              viewToken,
            }),
          )
          return
        }
        if ((st.status === 'pending' || st.status === 'processing') && attempts < 30) {
          attempts += 1
          const delayMs = attempts <= 5 ? 1500 : 3000
          pollTimer = window.setTimeout(() => {
            if (!ctrl.signal.aborted) void pollStatus(false)
          }, delayMs)
        }
      } catch {
        if (!ctrl.signal.aborted) setOfficeStatus('failed')
      }
    }
    void pollStatus(true)
    return () => {
      ctrl.abort()
      if (pollTimer !== undefined) window.clearTimeout(pollTimer)
    }
  }, [isOffice, token, nodeIdOverride, password, viewToken])

  if (isImage && previewUrl) {
    return (
      <div className="flex justify-center rounded-lg bg-muted/20 p-4">
        <img
          src={previewUrl}
          alt={data.name}
          className="max-h-[72vh] rounded-lg object-contain shadow-sm"
        />
      </div>
    )
  }

  if (isPdf && previewUrl) {
    return (
      <iframe
        src={previewUrl}
        title={data.name}
        className="h-[74vh] w-full rounded-lg border bg-background"
      />
    )
  }

  if (isSpreadsheet) {
    return (
      <StandaloneSpreadsheetPreview
        token={token}
        nodeId={nodeIdOverride}
        password={password}
        viewToken={viewToken}
      />
    )
  }

  if (isOffice) {
    if (officePdfUrl) {
      return (
        <iframe
          src={officePdfUrl}
          title={data.name}
          className="h-[74vh] w-full rounded-lg border bg-background"
        />
      )
    }
    if (officeStatus === 'pending' || officeStatus === 'processing') {
      return (
        <div className="flex flex-col items-center gap-3 py-16 text-xs text-muted-foreground">
          <Loader2 className="size-6 animate-spin text-primary" />
          <p>{t('share.renderInProgress')}</p>
        </div>
      )
    }
  }

  if (isVideo && previewUrl) {
    return (
      <video
        src={previewUrl}
        controls
        controlsList={canDownload ? undefined : 'nodownload'}
        className="max-h-[72vh] w-full rounded-lg bg-black"
      />
    )
  }

  if (isAudio && previewUrl) {
    return (
      <div className="flex justify-center py-10">
        <audio
          src={previewUrl}
          controls
          controlsList={canDownload ? undefined : 'nodownload'}
          className="w-full max-w-md"
        />
      </div>
    )
  }

  if (isText) {
    if (textLoading) {
      return (
        <div className="flex items-center justify-center gap-2 py-12 text-xs text-muted-foreground">
          <Loader2 className="size-4 animate-spin" />
          <span>{t('share.loadingPreview')}</span>
        </div>
      )
    }
    if (textError) {
      return <p className="py-10 text-center text-xs text-destructive">{textError}</p>
    }
    if (textContent !== null) {
      if (isCsv) {
        const parsed = Papa.parse<string[]>(textContent, { skipEmptyLines: true })
        const rows = parsed.data.slice(0, 500)
        return (
          <div className="max-h-[68vh] overflow-auto rounded-lg border">
            <table className="w-full border-collapse text-xs">
              <tbody>
                {rows.map((r, rIdx) => (
                  <tr
                    key={rIdx}
                    className={cn(
                      'border-b last:border-b-0',
                      rIdx === 0 && 'bg-muted/50 font-semibold',
                    )}
                  >
                    {r.map((cell, cIdx) => (
                      <td key={cIdx} className="border-r px-2.5 py-1.5 last:border-r-0">
                        {cell}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      }
      if (isMarkdownFilename(data.name, data.mimeType)) {
        return (
          <article className="prose prose-sm dark:prose-invert max-w-none p-2">
            <ReactMarkdown remarkPlugins={[remarkGfm]}>{textContent}</ReactMarkdown>
          </article>
        )
      }
      return (
        <pre className="max-h-[70vh] overflow-auto rounded-lg bg-muted/30 p-4 font-mono text-xs leading-relaxed">
          {textContent}
        </pre>
      )
    }
  }

  return (
    <div className="flex flex-col items-center gap-3 py-14 text-center">
      <FileSuiteIcon name={data.name} kind={data.kind} mimeType={data.mimeType} className="size-10" />
      <p className="text-sm font-medium text-foreground">{data.name}</p>
      <p className="max-w-sm text-xs text-muted-foreground">{t('share.previewUnavailable')}</p>
      {canDownload && data.downloadUrl && (
        <Button asChild size="sm" className="gap-1.5">
          <a href={resolveApiUrl(data.downloadUrl)} target="_blank" rel="noopener noreferrer">
            <Download className="size-4" />
            <span>{t('share.downloadFile')}</span>
          </a>
        </Button>
      )}
    </div>
  )
}

export function PublicShareLandingView({ token, renderPreview }: PublicShareLandingViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const { siteConfig, session } = useBootstrap()

  const [loading, setLoading] = useState(true)
  const [peek, setPeek] = useState<SharePeekPayload | null>(null)
  const [peekError, setPeekError] = useState<string | null>(null)

  const [passwordInput, setPasswordInput] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [unlockedPassword, setUnlockedPassword] = useState<string | undefined>(undefined)
  const [unlocking, setUnlocking] = useState(false)
  const [unlockError, setUnlockError] = useState<string | null>(null)

  const [accessData, setAccessData] = useState<ShareAccessPayload | null>(null)

  // Folder browsing state
  const [folderTrail, setFolderTrail] = useState<Array<{ nodeId: string; name: string }>>([])
  const [folderItems, setFolderItems] = useState<ShareTreeNode[]>([])
  const [folderPage, setFolderPage] = useState(1)
  const [folderHasMore, setFolderHasMore] = useState(false)
  const [folderLoading, setFolderLoading] = useState(false)
  const [activeChildFile, setActiveChildFile] = useState<ShareAccessPayload | null>(null)
  const [openingChild, setOpeningChild] = useState(false)

  const loadFolderChildren = useCallback(
    async (
      parentId: string | undefined,
      pwd: string | undefined,
      viewToken: string | undefined,
      page = 1,
      append = false,
    ) => {
      setFolderLoading(true)
      try {
        const res = await listShareTree(token, {
          password: pwd,
          viewToken,
          parentId,
          page,
          pageSize: 100,
        })
        setFolderItems((prev) => (append ? [...prev, ...res.items] : res.items))
        setFolderPage(page)
        setFolderHasMore(Boolean(res.page?.hasMore))
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setFolderLoading(false)
      }
    },
    [token, t],
  )

  const performAccess = useCallback(
    async (pwd?: string) => {
      setUnlocking(true)
      setUnlockError(null)
      try {
        const payload = await accessShareLink(token, pwd)
        setAccessData(payload)
        setUnlockedPassword(pwd)
        if (payload.kind === 'folder') {
          setFolderTrail([])
          setActiveChildFile(null)
          await loadFolderChildren(undefined, pwd, payload.viewToken, 1, false)
        }
      } catch (err) {
        const mapped = mapApiError(err, t('common.unknownError'))
        setUnlockError(mapped.message)
        toast.error(mapped.message)
      } finally {
        setUnlocking(false)
      }
    },
    [token, loadFolderChildren, t],
  )

  useEffect(() => {
    if (!token) return
    const ctrl = new AbortController()
    setLoading(true)
    setPeekError(null)
    setAccessData(null)
    setActiveChildFile(null)
    peekShareLink(token, ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return
        setPeek(res)
        if (!res.expired && (!res.requiresAuth || session.authenticated) && !res.hasPassword) {
          void performAccess(undefined)
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) {
          setPeekError(mapApiError(err, t('share.expiredDesc')).message)
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [token, session.authenticated, performAccess, t])

  const openChildNode = async (item: ShareTreeNode) => {
    if (!accessData) return
    if (item.kind === 'folder') {
      setActiveChildFile(null)
      setFolderTrail((prev) => [...prev, { nodeId: item.nodeId, name: item.name }])
      await loadFolderChildren(item.nodeId, unlockedPassword, accessData.viewToken, 1, false)
      return
    }
    setOpeningChild(true)
    try {
      const childPayload = await accessShareNode(
        token,
        item.nodeId,
        unlockedPassword,
        accessData.viewToken,
      )
      setActiveChildFile(childPayload)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setOpeningChild(false)
    }
  }

  const navigateTrailTo = async (index: number) => {
    if (!accessData) return
    setActiveChildFile(null)
    if (index < 0) {
      setFolderTrail([])
      await loadFolderChildren(undefined, unlockedPassword, accessData.viewToken, 1, false)
    } else {
      const nextTrail = folderTrail.slice(0, index + 1)
      setFolderTrail(nextTrail)
      await loadFolderChildren(
        nextTrail[index]!.nodeId,
        unlockedPassword,
        accessData.viewToken,
        1,
        false,
      )
    }
  }

  const remainingViews = useMemo(() => {
    if (!peek?.maxViews || peek.maxViews <= 0) return null
    return Math.max(0, peek.maxViews - (peek.viewCount ?? 0))
  }, [peek])

  const effectiveExpiresAt = accessData?.expiresAt || peek?.expiresAt || null
  const currentFolderId = folderTrail.length > 0 ? folderTrail[folderTrail.length - 1]!.nodeId : undefined

  if (loading) {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-muted/20 p-6">
        <Loader2 className="size-7 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (peekError || !peek || peek.expired) {
    return (
      <div
        className="flex min-h-dvh items-center justify-center bg-muted/20 p-6"
        data-testid="share-expired-state"
      >
        <Card className="w-full max-w-md text-center">
          <CardHeader>
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-destructive/10 text-destructive">
              <ShieldAlert className="size-6" />
            </div>
            <CardTitle>{t('share.expiredTitle')}</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">{peekError || t('share.expiredDesc')}</p>
          </CardContent>
        </Card>
      </div>
    )
  }

  if (peek.requiresAuth && !session.authenticated) {
    return (
      <div
        className="flex min-h-dvh items-center justify-center bg-muted/20 p-6"
        data-testid="share-auth-required"
      >
        <Card className="w-full max-w-md text-center">
          <CardHeader>
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary">
              <KeyRound className="size-6" />
            </div>
            <CardTitle>{t('share.authRequiredTitle')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <p className="text-sm text-muted-foreground">{t('share.authRequiredDesc')}</p>
            <Button
              onClick={() =>
                router.push(`/login?redirect=${encodeURIComponent(`/share/${token}`)}`)
              }
              className="gap-1.5"
            >
              <LogIn className="size-4" />
              <span>{t('share.signInToView')}</span>
            </Button>
          </CardContent>
        </Card>
      </div>
    )
  }

  if (!accessData) {
    return (
      <div
        className="flex min-h-dvh items-center justify-center bg-muted/20 p-6"
        data-testid="share-password-gate"
      >
        <Card className="w-full max-w-md">
          <CardHeader className="text-center">
            <div className="mx-auto mb-2 flex size-12 items-center justify-center rounded-2xl bg-amber-500/12 text-amber-600">
              <Lock className="size-6" />
            </div>
            <CardTitle className="truncate">{peek.name || t('share.landingTitle')}</CardTitle>
            <p className="text-xs text-muted-foreground">{t('share.passwordRequired')}</p>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                void performAccess(passwordInput)
              }}
              className="space-y-3"
            >
              <div className="relative">
                <Input
                  type={showPassword ? 'text' : 'password'}
                  value={passwordInput}
                  onChange={(e) => setPasswordInput(e.target.value)}
                  placeholder={t('share.passwordLabel')}
                  className="pr-9"
                  autoFocus
                  data-testid="share-unlock-password-input"
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((v) => !v)}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  aria-label={showPassword ? t('share.hidePassword') : t('share.showPassword')}
                >
                  {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
                </button>
              </div>
              {unlockError && <p className="text-xs text-destructive">{unlockError}</p>}
              <Button
                type="submit"
                disabled={unlocking || !passwordInput.trim()}
                className="w-full gap-1.5"
                data-testid="share-unlock-submit"
              >
                {unlocking && <Loader2 className="size-4 animate-spin" />}
                <span>{t('share.unlockButton')}</span>
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    )
  }

  const displayedFile = activeChildFile ?? (accessData.kind === 'file' ? accessData : null)
  const canDownloadRoot = accessData.mode === 'preview_and_download'

  return (
    <div className="min-h-dvh bg-background" data-testid="public-share-landing">
      {/* Top Bar with Expiry & Remaining Views */}
      <header className="sticky top-0 z-30 border-b bg-background/95 backdrop-blur-sm">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className="rounded-lg bg-primary px-2 py-0.5 text-xs font-bold tracking-tight text-primary-foreground">
              {siteConfig.siteName || 'Kanri'}
            </span>
            <FileSuiteIcon
              name={accessData.name}
              kind={accessData.kind}
              mimeType={accessData.mimeType}
              className="size-4"
            />
            <h1 className="truncate text-sm font-semibold text-foreground sm:text-base">
              {accessData.name}
            </h1>
            {accessData.mode === 'preview_only' && (
              <Badge variant="secondary" className="text-[11px]">
                {t('share.modePreviewOnly')}
              </Badge>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            {remainingViews !== null && (
              <Badge variant="outline" className="tabular-nums gap-1 font-normal">
                <Eye className="size-3" />
                {t('share.remainingViewsShort', { count: remainingViews })}
              </Badge>
            )}
            {effectiveExpiresAt && (
              <Badge variant="outline" className="tabular-nums gap-1 font-normal">
                <Clock className="size-3" />
                {t('share.expiresShort', {
                  date: formatDateTime(effectiveExpiresAt, i18n.language),
                })}
              </Badge>
            )}

            {accessData.kind === 'folder' && canDownloadRoot && (
              <Button asChild size="sm" className="h-8 gap-1.5 text-xs">
                <a
                  href={getShareArchiveZipUrl(token, unlockedPassword)}
                  target="_blank"
                  rel="noopener noreferrer"
                  data-testid="share-download-zip-btn"
                >
                  <FileArchive className="size-3.5" />
                  <span>{t('share.downloadFolderZip')}</span>
                </a>
              </Button>
            )}

            {displayedFile && canDownloadRoot && displayedFile.downloadUrl && (
              <Button asChild size="sm" className="h-8 gap-1.5 text-xs">
                <a
                  href={resolveApiUrl(displayedFile.downloadUrl)}
                  target="_blank"
                  rel="noopener noreferrer"
                  data-testid="share-download-file-btn"
                >
                  <Download className="size-3.5" />
                  <span>{t('share.downloadFile')}</span>
                </a>
              </Button>
            )}
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-6xl space-y-4 px-4 py-6 sm:px-6">
        {accessData.kind === 'folder' && !activeChildFile ? (
          <div className="space-y-4">
            {/* Folder Breadcrumb Trail */}
            <nav className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
              <button
                type="button"
                onClick={() => void navigateTrailTo(-1)}
                className="font-medium hover:text-foreground"
              >
                {accessData.name || t('share.folderBreadcrumbRoot')}
              </button>
              {folderTrail.map((crumb, idx) => (
                <span key={crumb.nodeId} className="flex items-center gap-1">
                  <ChevronRight className="size-3.5" />
                  <button
                    type="button"
                    onClick={() => void navigateTrailTo(idx)}
                    className="hover:text-foreground"
                  >
                    {crumb.name}
                  </button>
                </span>
              ))}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="ml-auto size-7"
                onClick={() =>
                  void loadFolderChildren(
                    currentFolderId,
                    unlockedPassword,
                    accessData.viewToken,
                    1,
                    false,
                  )
                }
                aria-label={t('common.refresh')}
              >
                <RefreshCw className={cn('size-3.5', folderLoading && 'animate-spin')} />
              </Button>
            </nav>

            {folderLoading && folderItems.length === 0 ? (
              <div className="flex justify-center py-16">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
              </div>
            ) : folderItems.length === 0 ? (
              <div className="rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground">
                {t('share.folderEmpty')}
              </div>
            ) : (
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
                        className="cursor-pointer transition-colors hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                        data-testid={`share-tree-item-${item.nodeId}`}
                      >
                        <td className="px-4 py-3">
                          <div className="flex items-center gap-2.5">
                            {item.kind === 'folder' ? (
                              <Folder className="size-4 shrink-0 text-amber-500" />
                            ) : (
                              <FileText className="size-4 shrink-0 text-primary" />
                            )}
                            <span className="font-medium text-foreground">{item.name}</span>
                          </div>
                        </td>
                        <td className="tabular-nums hidden px-4 py-3 text-xs text-muted-foreground sm:table-cell">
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

            {folderHasMore && (
              <div className="flex justify-center">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={folderLoading}
                  onClick={() =>
                    void loadFolderChildren(
                      currentFolderId,
                      unlockedPassword,
                      accessData.viewToken,
                      folderPage + 1,
                      true,
                    )
                  }
                >
                  {folderLoading && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                  {t('common.loadMore')}
                </Button>
              </div>
            )}
          </div>
        ) : displayedFile ? (
          <div className="space-y-4">
            {accessData.kind === 'folder' && activeChildFile && (
              <div className="flex items-center justify-between gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="gap-1.5 text-xs"
                  onClick={() => setActiveChildFile(null)}
                >
                  <ArrowLeft className="size-3.5" />
                  <span>{t('share.backToFolder')}</span>
                </Button>
                <span className="truncate text-sm font-medium text-foreground">
                  {activeChildFile.name}
                  {activeChildFile.sizeBytes !== undefined
                    ? ` · ${formatBytes(activeChildFile.sizeBytes)}`
                    : ''}
                </span>
              </div>
            )}

            {openingChild ? (
              <div className="flex justify-center py-16">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
              </div>
            ) : (
              <WatermarkShield
                enabled={Boolean(displayedFile.watermarkEnabled)}
                watermarkText={displayedFile.watermarkText}
                disableDownload={displayedFile.mode === 'preview_only'}
              >
                <div className="overflow-hidden rounded-xl border bg-card p-4 shadow-xs">
                  {renderPreview ? (
                    renderPreview({
                      token,
                      data: displayedFile,
                      password: unlockedPassword,
                      viewToken: displayedFile.viewToken || accessData.viewToken,
                      nodeIdOverride: activeChildFile ? activeChildFile.nodeId : undefined,
                    })
                  ) : (
                    <StandaloneSharedFilePreview
                      token={token}
                      data={displayedFile}
                      password={unlockedPassword}
                      viewToken={displayedFile.viewToken || accessData.viewToken}
                      nodeIdOverride={activeChildFile ? activeChildFile.nodeId : undefined}
                    />
                  )}
                </div>
              </WatermarkShield>
            )}
          </div>
        ) : null}
      </main>
    </div>
  )
}
