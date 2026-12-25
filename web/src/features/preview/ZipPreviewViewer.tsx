import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { isEditableTextFile, isImageFile, isMarkdownFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { unzip, type Unzipped } from 'fflate'
import {
  ChevronDown,
  ChevronRight,
  Download,
  File as FileIcon,
  FileArchive,
  FileText,
  Folder,
  FolderOpen,
  Loader2,
  Search,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface ZipPreviewViewerProps {
  src: string
  filename: string
  sizeBytes?: number
  canDownload?: boolean
  onDownload?: () => void
  onStatsChange?: (stats: { fileCount: number; totalUncompressed: number }) => void
}

interface ZipTreeEntry {
  name: string
  path: string
  kind: 'folder' | 'file'
  sizeBytes: number
  children: ZipTreeEntry[]
}

const MAX_INLINE_PREVIEW_BYTES = 2 * 1024 * 1024 // 2 MB

function buildZipTree(entries: Unzipped): ZipTreeEntry[] {
  const root: ZipTreeEntry = {
    name: '',
    path: '',
    kind: 'folder',
    sizeBytes: 0,
    children: [],
  }
  const dirMap = new Map<string, ZipTreeEntry>([['', root]])

  const ensureDir = (dirPath: string): ZipTreeEntry => {
    const existing = dirMap.get(dirPath)
    if (existing) return existing
    const parts = dirPath.split('/').filter(Boolean)
    let currentPath = ''
    let parent = root
    for (const part of parts) {
      currentPath = currentPath ? `${currentPath}/${part}` : part
      let dir = dirMap.get(currentPath)
      if (!dir) {
        dir = {
          name: part,
          path: currentPath,
          kind: 'folder',
          sizeBytes: 0,
          children: [],
        }
        dirMap.set(currentPath, dir)
        parent.children.push(dir)
      }
      parent = dir
    }
    return parent
  }

  for (const [rawPath, bytes] of Object.entries(entries)) {
    const clean = rawPath.replace(/^\/+/, '')
    if (!clean) continue
    if (clean.endsWith('/')) {
      ensureDir(clean.slice(0, -1))
      continue
    }
    const lastSlash = clean.lastIndexOf('/')
    const parentPath = lastSlash >= 0 ? clean.slice(0, lastSlash) : ''
    const fileName = lastSlash >= 0 ? clean.slice(lastSlash + 1) : clean
    const parent = ensureDir(parentPath)
    parent.children.push({
      name: fileName,
      path: clean,
      kind: 'file',
      sizeBytes: bytes.byteLength,
      children: [],
    })
  }

  const sortTree = (nodes: ZipTreeEntry[]) => {
    nodes.sort((a, b) => {
      if (a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1
      return a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
    })
    for (const n of nodes) {
      if (n.kind === 'folder') sortTree(n.children)
    }
  }
  sortTree(root.children)
  return root.children
}

function guessImageMime(name: string): string {
  const lower = name.toLowerCase()
  if (lower.endsWith('.png')) return 'image/png'
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.gif')) return 'image/gif'
  if (lower.endsWith('.webp')) return 'image/webp'
  if (lower.endsWith('.svg')) return 'image/svg+xml'
  return 'application/octet-stream'
}

export function ZipPreviewViewer({
  src,
  filename,
  sizeBytes,
  canDownload = false,
  onDownload,
  onStatsChange,
}: ZipPreviewViewerProps) {
  const { t } = useTranslation('kanri')
  const zipMaxMb = useSiteConfigStore((s) => s.config.preview.zipPreviewMaxMb || 50)
  const maxBytes = zipMaxMb * 1024 * 1024

  const exceedsDeclaredLimit = sizeBytes !== undefined && sizeBytes > maxBytes

  const [loading, setLoading] = useState(!exceedsDeclaredLimit)
  const [tooLarge, setTooLarge] = useState(exceedsDeclaredLimit)
  const [error, setError] = useState<string | null>(null)
  const [filesMap, setFilesMap] = useState<Unzipped | null>(null)
  const [expandedDirs, setExpandedDirs] = useState<Set<string>>(() => new Set())
  const [selectedPath, setSelectedPath] = useState<string | null>(null)
  const [filterText, setFilterText] = useState('')
  const [imageObjectUrl, setImageObjectUrl] = useState<string | null>(null)

  useEffect(() => {
    if (exceedsDeclaredLimit) {
      setTooLarge(true)
      setLoading(false)
      return
    }
    const controller = new AbortController()
    let terminateUnzip: (() => void) | null = null
    setLoading(true)
    setTooLarge(false)
    setError(null)
    setFilesMap(null)
    setSelectedPath(null)

    fetch(src, { credentials: 'include', signal: controller.signal })
      .then(async (res) => {
        if (!res.ok) {
          throw new Error(t('viewer.previewLoadFailed'))
        }
        const contentLen = Number(res.headers.get('content-length') || '0')
        if (contentLen > maxBytes) {
          if (!controller.signal.aborted) {
            setTooLarge(true)
            setLoading(false)
          }
          return
        }
        const buf = await res.arrayBuffer()
        if (controller.signal.aborted) return
        if (buf.byteLength > maxBytes) {
          setTooLarge(true)
          setLoading(false)
          return
        }
        const bytes = new Uint8Array(buf)
        terminateUnzip = unzip(bytes, (err, unzipped) => {
          if (controller.signal.aborted) return
          if (err) {
            setError(err.message || t('viewer.previewLoadFailed'))
            setLoading(false)
            return
          }
          setFilesMap(unzipped)
          // Expand top-level folders by default
          const topDirs = new Set<string>()
          const filePaths: string[] = []
          for (const key of Object.keys(unzipped)) {
            const slash = key.indexOf('/')
            if (slash > 0) topDirs.add(key.slice(0, slash))
            if (!key.endsWith('/')) filePaths.push(key)
          }
          setExpandedDirs(topDirs)
          // Auto-select README.md or the first previewable file so users see rich content immediately
          const readmePick = filePaths.find((p) => /(^|\/)readme\.md$/i.test(p))
          const firstPreviewable =
            readmePick ??
            filePaths.find((p) => {
              const nm = p.split('/').pop() || p
              return isMarkdownFile(nm) || isEditableTextFile(nm) || isImageFile(nm)
            })
          if (firstPreviewable) {
            setSelectedPath(firstPreviewable)
          }
          setLoading(false)
        })
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          setError(err instanceof Error ? err.message : t('viewer.previewLoadFailed'))
          setLoading(false)
        }
      })

    return () => {
      controller.abort()
      terminateUnzip?.()
    }
  }, [src, exceedsDeclaredLimit, maxBytes, t])

  const tree = useMemo(() => (filesMap ? buildZipTree(filesMap) : []), [filesMap])

  const stats = useMemo(() => {
    if (!filesMap) return { fileCount: 0, totalUncompressed: 0 }
    let fileCount = 0
    let totalUncompressed = 0
    for (const [key, bytes] of Object.entries(filesMap)) {
      if (!key.endsWith('/')) {
        fileCount += 1
        totalUncompressed += bytes.byteLength
      }
    }
    return { fileCount, totalUncompressed }
  }, [filesMap])

  useEffect(() => {
    if (filesMap) {
      onStatsChange?.(stats)
    }
  }, [filesMap, stats, onStatsChange])

  const selectedEntry = useMemo(() => {
    if (!selectedPath || !filesMap) return null
    const bytes = filesMap[selectedPath]
    if (!bytes) return null
    const name = selectedPath.split('/').pop() || selectedPath
    return { path: selectedPath, name, bytes }
  }, [selectedPath, filesMap])

  useEffect(() => {
    if (
      !selectedEntry ||
      !isImageFile(selectedEntry.name) ||
      selectedEntry.bytes.byteLength > MAX_INLINE_PREVIEW_BYTES
    ) {
      setImageObjectUrl(null)
      return
    }
    const copy = new Uint8Array(selectedEntry.bytes.byteLength)
    copy.set(selectedEntry.bytes)
    const blob = new Blob([copy.buffer], { type: guessImageMime(selectedEntry.name) })
    const url = URL.createObjectURL(blob)
    setImageObjectUrl(url)
    return () => URL.revokeObjectURL(url)
  }, [selectedEntry])

  const selectedText = useMemo(() => {
    if (
      !selectedEntry ||
      !isEditableTextFile(selectedEntry.name) ||
      selectedEntry.bytes.byteLength > MAX_INLINE_PREVIEW_BYTES
    ) {
      return null
    }
    try {
      return new TextDecoder('utf-8', { fatal: false }).decode(selectedEntry.bytes)
    } catch {
      return null
    }
  }, [selectedEntry])

  const toggleDir = (path: string) => {
    setExpandedDirs((prev) => {
      const next = new Set(prev)
      if (next.has(path)) next.delete(path)
      else next.add(path)
      return next
    })
  }

  const normalizedFilter = filterText.trim().toLowerCase()

  const matchesFilter = (entry: ZipTreeEntry): boolean => {
    if (!normalizedFilter) return true
    if (entry.path.toLowerCase().includes(normalizedFilter)) return true
    return entry.children.some(matchesFilter)
  }

  const renderTreeNodes = (nodes: ZipTreeEntry[], depth = 0) =>
    nodes.filter(matchesFilter).map((node) => {
      if (node.kind === 'folder') {
        const expanded = normalizedFilter ? true : expandedDirs.has(node.path)
        return (
          <div key={node.path}>
            <button
              type="button"
              onClick={() => toggleDir(node.path)}
              style={{ paddingLeft: `${depth * 14 + 8}px` }}
              className="flex w-full items-center gap-1.5 rounded px-2 py-1 text-left text-xs hover:bg-muted-surface"
            >
              {expanded ? (
                <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
              ) : (
                <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
              )}
              {expanded ? (
                <FolderOpen className="size-3.5 shrink-0 text-amber-500" />
              ) : (
                <Folder className="size-3.5 shrink-0 text-amber-500" />
              )}
              <span className="truncate font-medium">{node.name}</span>
            </button>
            {expanded && renderTreeNodes(node.children, depth + 1)}
          </div>
        )
      }

      const active = selectedPath === node.path
      return (
        <button
          key={node.path}
          type="button"
          onClick={() => setSelectedPath(node.path)}
          style={{ paddingLeft: `${depth * 14 + 26}px` }}
          data-testid={`zip-entry-${node.path}`}
          className={`flex w-full items-center justify-between gap-2 rounded px-2 py-1 text-left text-xs transition-colors ${
            active
              ? 'bg-primary/15 font-medium text-primary'
              : 'hover:bg-muted-surface text-foreground/90'
          }`}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            {isMarkdownFile(node.name) || isEditableTextFile(node.name) ? (
              <FileText className="size-3.5 shrink-0 text-primary" />
            ) : (
              <FileIcon className="size-3.5 shrink-0 text-muted-foreground" />
            )}
            <span className="truncate">{node.name}</span>
          </span>
          <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
            {formatBytes(node.sizeBytes)}
          </span>
        </button>
      )
    })

  if (tooLarge) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 py-14 text-center"
        data-testid="zip-too-large"
      >
        <FileArchive className="size-12 text-muted-foreground/50" />
        <p className="text-sm font-medium">
          {t('viewer.zipTooLarge', { maxMb: zipMaxMb })}
        </p>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload} className="gap-1.5">
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  if (loading) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-16 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
        <span className="text-xs">{t('common.loading')}</span>
      </div>
    )
  }

  if (error) {
    return (
      <div className="py-14 text-center text-sm text-destructive" role="alert">
        {error}
      </div>
    )
  }

  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg border border-border/60 bg-background"
      data-testid="zip-preview-viewer"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex items-center gap-2 text-muted-foreground">
          <FileArchive className="size-4 text-primary" />
          <span className="font-medium text-foreground">{filename}</span>
          <span>
            {t('viewer.zipSummary', {
              count: stats.fileCount,
              size: formatBytes(stats.totalUncompressed),
            })}
          </span>
        </div>
        <div className="relative w-48">
          <Search className="pointer-events-none absolute left-2 top-1.5 size-3.5 text-muted-foreground" />
          <Input
            value={filterText}
            onChange={(e) => setFilterText(e.target.value)}
            placeholder={t('viewer.zipFilterPlaceholder')}
            className="h-6 pl-7 text-xs"
            data-testid="zip-filter-input"
          />
        </div>
      </div>

      <div className="grid min-h-[540px] max-h-[82vh] grid-cols-1 md:grid-cols-12">
        <div className="overflow-y-auto border-b p-2.5 custom-scrollbar md:col-span-4 md:border-b-0 md:border-r">
          {tree.length === 0 ? (
            <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
          ) : (
            <div className="space-y-0.5">{renderTreeNodes(tree)}</div>
          )}
        </div>

        <div className="overflow-auto p-4 custom-scrollbar md:col-span-8">
          {!selectedEntry ? (
            <div className="flex h-full min-h-[240px] flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
              <FileArchive className="size-8 opacity-40" />
              <span>{t('viewer.zipSelectFileHint')}</span>
            </div>
          ) : selectedEntry.bytes.byteLength > MAX_INLINE_PREVIEW_BYTES ? (
            <div className="py-12 text-center text-xs text-muted-foreground">
              {t('viewer.zipEntryTooLarge')}
            </div>
          ) : imageObjectUrl ? (
            <div className="flex flex-col items-center gap-2">
              <p className="font-mono text-xs text-muted-foreground">{selectedEntry.path}</p>
              <img
                src={imageObjectUrl}
                alt={selectedEntry.name}
                className="max-h-[56vh] max-w-full rounded border object-contain"
              />
            </div>
          ) : selectedText !== null ? (
            isMarkdownFile(selectedEntry.name) ? (
              <div className="page-viewer__content p-2" data-testid="zip-inline-markdown">
                <MarkdownPreview content={selectedText} enableHeadlineLinks={false} />
              </div>
            ) : (
              <StructuredTextPreview name={selectedEntry.name} content={selectedText} />
            )
          ) : (
            <div className="flex h-full min-h-[240px] flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
              <FileIcon className="size-8 opacity-40" />
              <p className="font-medium text-foreground">{selectedEntry.path}</p>
              <p>{t('viewer.binaryPreviewHint')}</p>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
