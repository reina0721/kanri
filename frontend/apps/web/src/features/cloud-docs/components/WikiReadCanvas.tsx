'use client'

import { useQuery } from '@tanstack/react-query'
import {
  AlertCircle,
  AlertTriangle,
  Check,
  ChevronRight,
  Copy,
  FileText,
  Flame,
  GitPullRequestArrow,
  Info,
  Lightbulb,
  Loader2,
  MessageSquarePlus,
  Pencil,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import ReactMarkdown from 'react-markdown'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import remarkFrontmatter from 'remark-frontmatter'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import 'katex/dist/katex.min.css'
import { Button } from '@/components/ui/button'
import { MediaLightboxOverlay } from '@/features/preview/MediaLightboxOverlay'
import { cn, copyTextToClipboard, formatBytes } from '@/lib/utils'
import { useWorkspaceUiStore } from '@/stores/ui'
import { isImageAttachment, parseKanriNodeUri, resolveKanriNodeAttachment } from '../api'
import type { CalloutKind } from '../extensions/CalloutExtension'
import { slugifyHeading, splitMarkdownFrontmatter } from '../utils/frontmatter'
import { useMermaidRenderer } from '../utils/mermaidRenderer'

const SANITIZE_SCHEMA = {
  ...defaultSchema,
  protocols: {
    ...defaultSchema.protocols,
    src: [...(defaultSchema.protocols?.src ?? []), 'kanri-node'],
    href: [...(defaultSchema.protocols?.href ?? []), 'kanri-node', 'kanri-user'],
  },
  attributes: {
    ...defaultSchema.attributes,
    '*': [...(defaultSchema.attributes?.['*'] ?? []), 'className', 'style', 'id'],
    code: [['className']],
    span: [['className'], ['style']],
    div: [['className'], ['style']],
  },
}

const READ_CALLOUT_META: Record<
  CalloutKind,
  {
    icon: typeof Info
    labelKey: string
    fallbackZh: string
    fallbackEn: string
    containerClass: string
    badgeClass: string
  }
> = {
  note: {
    icon: Info,
    labelKey: 'cloudDocs.blocks.calloutNote',
    fallbackZh: '备注',
    fallbackEn: 'Note',
    containerClass: 'border-blue-500/30 bg-blue-500/[0.06] dark:bg-blue-500/[0.10]',
    badgeClass: 'text-blue-700 dark:text-blue-300',
  },
  tip: {
    icon: Lightbulb,
    labelKey: 'cloudDocs.blocks.calloutTip',
    fallbackZh: '技巧',
    fallbackEn: 'Tip',
    containerClass: 'border-emerald-500/30 bg-emerald-500/[0.06] dark:bg-emerald-500/[0.10]',
    badgeClass: 'text-emerald-700 dark:text-emerald-300',
  },
  important: {
    icon: AlertCircle,
    labelKey: 'cloudDocs.blocks.calloutImportant',
    fallbackZh: '重要',
    fallbackEn: 'Important',
    containerClass: 'border-violet-500/30 bg-violet-500/[0.06] dark:bg-violet-500/[0.10]',
    badgeClass: 'text-violet-700 dark:text-violet-300',
  },
  warning: {
    icon: AlertTriangle,
    labelKey: 'cloudDocs.blocks.calloutWarning',
    fallbackZh: '警告',
    fallbackEn: 'Warning',
    containerClass: 'border-amber-500/35 bg-amber-500/[0.07] dark:bg-amber-500/[0.11]',
    badgeClass: 'text-amber-700 dark:text-amber-300',
  },
  caution: {
    icon: Flame,
    labelKey: 'cloudDocs.blocks.calloutCaution',
    fallbackZh: '危险',
    fallbackEn: 'Caution',
    containerClass: 'border-rose-500/35 bg-rose-500/[0.07] dark:bg-rose-500/[0.11]',
    badgeClass: 'text-rose-700 dark:text-rose-300',
  },
}

function normalizeCalloutKind(raw: string): CalloutKind {
  const lower = raw.toLowerCase()
  if (lower === 'info') return 'note'
  if (lower === 'danger') return 'caution'
  if (
    lower === 'note' ||
    lower === 'tip' ||
    lower === 'important' ||
    lower === 'warning' ||
    lower === 'caution'
  ) {
    return lower
  }
  return 'note'
}

type ReadSegment =
  | { type: 'markdown'; content: string }
  | { type: 'callout'; kind: CalloutKind; title: string; body: string }
  | { type: 'toggle'; summary: string; open: boolean; body: string }
  | { type: 'columns'; cols: number; columns: string[] }

const CODE_FENCE_RE = /^([ \t]*)(`{3,}|~{3,})/
const COLUMNS_OPEN_RE = /^:::columns(?:\{([^}\r\n]*)\})?[ \t]*$/
const COLUMN_OPEN_RE = /^:::column\b[^\r\n]*$/
const CONTAINER_CALLOUT_OPEN_RE =
  /^:::(note|tip|important|warning|caution|info|danger)(?:[ \t]+([^\r\n]*))?$/i
const FENCE_CLOSE_RE = /^:::[ \t]*$/
const NESTED_CONTAINER_OPEN_RE = /^:::[a-zA-Z][\w-]*/
const GH_CALLOUT_LINE_RE = /^>[ \t]*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]+([^\r\n]*))?$/i
const DETAILS_OPEN_RE = /^<details(\s+open)?>[ \t]*$/i
const DETAILS_CLOSE_RE = /^<\/details>[ \t]*$/i

function parseReadSegments(src: string): ReadSegment[] {
  const lines = src.split(/\r?\n/)
  const segments: ReadSegment[] = []
  let mdBuf: string[] = []
  let i = 0

  const flushMd = () => {
    if (mdBuf.length === 0) return
    const text = mdBuf.join('\n')
    mdBuf = []
    if (text.trim()) {
      segments.push({ type: 'markdown', content: text })
    }
  }

  while (i < lines.length) {
    const line = lines[i]!

    // Preserve fenced code blocks verbatim so examples containing <details> or :::columns are untouched
    const fenceMatch = CODE_FENCE_RE.exec(line)
    if (fenceMatch) {
      const marker = fenceMatch[2]!
      const fenceChar = marker[0]!
      const fenceLen = marker.length
      mdBuf.push(line)
      i += 1
      while (i < lines.length) {
        const inner = lines[i]!
        mdBuf.push(inner)
        i += 1
        const closeRe = new RegExp(`^[ \\t]*${fenceChar}{${fenceLen},}[ \\t]*$`)
        if (closeRe.test(inner)) break
      }
      continue
    }

    // 1. Multi-column :::columns{cols=N} ... :::column ... :::
    const colOpen = COLUMNS_OPEN_RE.exec(line)
    if (colOpen) {
      const attrStr = colOpen[1] ?? ''
      const colsAttrMatch = /\bcols\s*=\s*["']?(\d+)["']?/i.exec(attrStr)
      const declaredCols = colsAttrMatch ? Number(colsAttrMatch[1]) : null

      let depth = 1
      const colBodies: string[] = []
      let currentCol: string[] | null = null
      let j = i + 1

      while (j < lines.length) {
        const cur = lines[j]!
        j += 1
        if (depth === 1) {
          if (FENCE_CLOSE_RE.test(cur)) break
          if (COLUMN_OPEN_RE.test(cur)) {
            depth = 2
            currentCol = []
          }
          continue
        }
        if (depth === 2) {
          if (FENCE_CLOSE_RE.test(cur)) {
            colBodies.push((currentCol ?? []).join('\n').trim())
            currentCol = null
            depth = 1
            continue
          }
          if (COLUMN_OPEN_RE.test(cur)) {
            colBodies.push((currentCol ?? []).join('\n').trim())
            currentCol = []
            continue
          }
          if (NESTED_CONTAINER_OPEN_RE.test(cur)) depth += 1
          currentCol?.push(cur)
          continue
        }
        if (FENCE_CLOSE_RE.test(cur)) depth -= 1
        else if (NESTED_CONTAINER_OPEN_RE.test(cur)) depth += 1
        currentCol?.push(cur)
      }
      if (currentCol !== null) colBodies.push(currentCol.join('\n').trim())

      if (colBodies.length > 0) {
        flushMd()
        const rawCols = declaredCols ?? colBodies.length
        const cols = Math.min(4, Math.max(2, rawCols))
        segments.push({ type: 'columns', cols, columns: colBodies.slice(0, 4) })
        i = j
        continue
      }
    }

    // 2. Container callout :::note|tip|important|warning|caution [title]
    const calloutOpen = CONTAINER_CALLOUT_OPEN_RE.exec(line)
    if (calloutOpen) {
      const kind = normalizeCalloutKind(calloutOpen[1]!)
      const title = (calloutOpen[2] ?? '').trim()
      const bodyLines: string[] = []
      let j = i + 1
      let foundClose = false
      while (j < lines.length) {
        const cur = lines[j]!
        j += 1
        if (FENCE_CLOSE_RE.test(cur)) {
          foundClose = true
          break
        }
        bodyLines.push(cur)
      }
      if (foundClose) {
        flushMd()
        segments.push({ type: 'callout', kind, title, body: bodyLines.join('\n').trim() })
        i = j
        continue
      }
    }

    // 3. GitHub-style callout > [!NOTE|TIP|IMPORTANT|WARNING|CAUTION] [title]
    const ghCallout = GH_CALLOUT_LINE_RE.exec(line)
    if (ghCallout) {
      const kind = normalizeCalloutKind(ghCallout[1]!)
      const title = (ghCallout[2] ?? '').trim()
      const bodyLines: string[] = []
      let j = i + 1
      while (j < lines.length && lines[j]!.startsWith('>')) {
        bodyLines.push(lines[j]!.replace(/^>[ \t]?/, ''))
        j += 1
      }
      flushMd()
      segments.push({ type: 'callout', kind, title, body: bodyLines.join('\n').trim() })
      i = j
      continue
    }

    // 4. Toggle block <details><summary>...</summary> ... </details>
    const detailsOpen = DETAILS_OPEN_RE.exec(line)
    if (detailsOpen) {
      const isOpen = Boolean(detailsOpen[1])
      let j = i + 1
      const innerLines: string[] = []
      let foundClose = false
      while (j < lines.length) {
        const cur = lines[j]!
        if (DETAILS_CLOSE_RE.test(cur)) {
          foundClose = true
          j += 1
          break
        }
        innerLines.push(cur)
        j += 1
      }
      if (foundClose) {
        const joined = innerLines.join('\n')
        const summaryMatch = /^\s*<summary>([\s\S]*?)<\/summary>\s*/i.exec(joined)
        const summary = summaryMatch ? summaryMatch[1]!.trim() : ''
        const body = summaryMatch ? joined.slice(summaryMatch[0].length).trim() : joined.trim()
        flushMd()
        segments.push({ type: 'toggle', summary, open: isOpen, body })
        i = j
        continue
      }
    }

    mdBuf.push(line)
    i += 1
  }

  flushMd()
  return segments
}

function ReadModeMermaid({ code }: { code: string }) {
  const previewRef = useRef<HTMLDivElement | null>(null)
  const sandboxRef = useRef<HTMLDivElement | null>(null)
  const [error, setError] = useState<string | null>(null)
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const isDark =
    themeMode === 'dark' ||
    (themeMode === 'system' &&
      typeof document !== 'undefined' &&
      document.documentElement.classList.contains('dark'))

  useMermaidRenderer({
    containerRef: previewRef,
    sandboxRef,
    code,
    theme: isDark ? 'dark' : 'default',
    onError: setError,
  })

  return (
    <div className="my-4 rounded-xl border border-border/70 bg-card/50 p-4">
      <div
        ref={sandboxRef}
        className="pointer-events-none fixed -left-[9999px] top-0 opacity-0"
        aria-hidden="true"
      />
      <div ref={previewRef} className="flex items-center justify-center overflow-x-auto" />
      {error && <p className="mt-2 text-xs text-destructive">{error}</p>}
    </div>
  )
}

function ReadModeImage({ src, alt }: { src?: string; alt?: string }) {
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const ref = parseKanriNodeUri(src ?? '')
  const q = useQuery({
    queryKey: ['cloud-doc-read-att', ref?.spaceId, ref?.nodeId],
    queryFn: ({ signal }) => resolveKanriNodeAttachment(ref!, signal),
    enabled: Boolean(ref),
    staleTime: 60_000,
    retry: false,
  })

  if (ref) {
    if (q.isLoading) {
      return (
        <span className="inline-flex items-center gap-1.5 rounded-lg border bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" />
          <span>{alt || ref.nodeId}</span>
        </span>
      )
    }
    if (q.data && !isImageAttachment(q.data.name, q.data.mimeType, q.data.previewKind)) {
      return (
        <a
          href={q.data.downloadUrl || q.data.previewUrl || '#'}
          target="_blank"
          rel="noopener noreferrer"
          className="my-2 inline-flex items-center gap-2 rounded-xl border bg-muted/25 px-3.5 py-2 text-xs font-medium text-foreground no-underline hover:bg-muted/50"
        >
          <FileText className="size-4 text-primary" />
          <span>{alt || q.data.name}</span>
          {q.data.sizeBytes !== undefined && (
            <span className="tabular-nums text-muted-foreground">
              ({formatBytes(q.data.sizeBytes)})
            </span>
          )}
        </a>
      )
    }
    const imgUrl = q.data?.previewUrl || q.data?.rawStreamUrl
    if (imgUrl) {
      return (
        <>
          <img
            src={imgUrl}
            alt={alt ?? ''}
            onClick={() => setLightboxOpen(true)}
            className="my-3 max-w-full cursor-zoom-in rounded-lg border border-border/50"
          />
          <MediaLightboxOverlay
            open={lightboxOpen}
            onClose={() => setLightboxOpen(false)}
            slides={[
              {
                src: imgUrl,
                alt: alt ?? '',
                title: alt || q.data?.name,
                canDownload: true,
              },
            ]}
          />
        </>
      )
    }
  }

  return (
    <>
      <img
        src={src}
        alt={alt ?? ''}
        onClick={() => {
          if (src) setLightboxOpen(true)
        }}
        className="my-3 max-w-full cursor-zoom-in rounded-lg border border-border/50"
      />
      {src && (
        <MediaLightboxOverlay
          open={lightboxOpen}
          onClose={() => setLightboxOpen(false)}
          slides={[{ src, alt: alt ?? '', title: alt, canDownload: true }]}
        />
      )}
    </>
  )
}

function ReadCodeFence({
  className,
  children,
}: {
  className?: string
  children: React.ReactNode
}) {
  const [copied, setCopied] = useState(false)
  const raw = String(children ?? '').replace(/\n$/, '')
  const langMatch = /language-([\w-]+)/.exec(className ?? '')
  const lang = langMatch?.[1]?.toLowerCase() ?? ''

  if (lang === 'mermaid') {
    return <ReadModeMermaid code={raw} />
  }

  return (
    <div className="group/rc relative my-4 overflow-hidden rounded-xl border border-zinc-200/80 bg-zinc-50/80 dark:border-zinc-800 dark:bg-zinc-900/60">
      <div className="flex items-center justify-between border-b border-zinc-200/70 bg-zinc-100/70 px-3.5 py-1.5 text-[11px] text-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400">
        <span className="font-mono font-medium">{lang || 'text'}</span>
        <button
          type="button"
          onClick={() => {
            copyTextToClipboard(raw)
            setCopied(true)
            window.setTimeout(() => setCopied(false), 1400)
          }}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:bg-white hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
        >
          {copied ? <Check className="size-3 text-emerald-600" /> : <Copy className="size-3" />}
        </button>
      </div>
      <pre className="m-0 overflow-x-auto p-4 font-mono text-[13px] leading-[1.65]">
        <code className={className}>{children}</code>
      </pre>
    </div>
  )
}

function ReadToggleCard({
  summary,
  defaultOpen,
  body,
  nextHeadingId,
}: {
  summary: string
  defaultOpen: boolean
  body: string
  nextHeadingId: (children: React.ReactNode) => string
}) {
  const { t, i18n } = useTranslation('kanri')
  const isZh = i18n.language.toLowerCase().startsWith('zh')
  const [open, setOpen] = useState(defaultOpen)
  const fallbackLabel = t('cloudDocs.blocks.togglePlaceholder', {
    defaultValue: isZh ? '折叠标题' : 'Toggle heading',
  })
  const displaySummary = !summary || summary === 'Details' ? fallbackLabel : summary

  return (
    <details
      open={open}
      onToggle={(e) => setOpen((e.currentTarget as HTMLDetailsElement).open)}
      className="group/rtoggle my-3.5 rounded-xl border border-zinc-200/85 bg-zinc-50/60 px-3.5 py-2.5 transition-colors hover:border-zinc-300/90 dark:border-zinc-800 dark:bg-zinc-900/45 dark:hover:border-zinc-700"
    >
      <summary className="flex cursor-pointer list-none items-center gap-2 text-[14.5px] font-medium text-foreground select-none">
        <span
          className={cn(
            'flex size-5 shrink-0 items-center justify-center rounded-md transition-colors',
            open ? 'bg-primary/10 text-primary' : 'text-zinc-500 dark:text-zinc-400',
          )}
        >
          <ChevronRight
            className={cn('size-4 transition-transform duration-200 ease-out', open && 'rotate-90')}
          />
        </span>
        <span className="min-w-0 flex-1">{displaySummary}</span>
      </summary>
      {body && (
        <div className="mt-2.5 border-l-2 border-zinc-200/90 pl-4 dark:border-zinc-700/80">
          <RichMarkdownSegments markdown={body} nextHeadingId={nextHeadingId} />
        </div>
      )}
    </details>
  )
}

function RichMarkdownSegments({
  markdown,
  nextHeadingId,
}: {
  markdown: string
  nextHeadingId: (children: React.ReactNode) => string
}) {
  const { t, i18n } = useTranslation('kanri')
  const isZh = i18n.language.toLowerCase().startsWith('zh')
  const segments = useMemo(() => parseReadSegments(markdown), [markdown])

  return (
    <>
      {segments.map((seg, idx) => {
        if (seg.type === 'callout') {
          const meta = READ_CALLOUT_META[seg.kind]
          const Icon = meta.icon
          return (
            <div
              key={`callout-${idx}`}
              className={cn('my-4 rounded-xl border px-4 py-3', meta.containerClass)}
            >
              <div className="mb-1.5 flex items-center gap-2">
                <span
                  className={cn(
                    'inline-flex items-center gap-1.5 text-xs font-semibold tracking-wide',
                    meta.badgeClass,
                  )}
                >
                  <Icon className="size-3.5 shrink-0" />
                  <span>
                    {t(meta.labelKey, {
                      defaultValue: isZh ? meta.fallbackZh : meta.fallbackEn,
                    })}
                  </span>
                </span>
                {seg.title && (
                  <span className="text-xs font-medium text-foreground">{seg.title}</span>
                )}
              </div>
              {seg.body && (
                <div className="text-[14.5px] leading-[1.75] [&>*:first-child]:mt-0 [&>*:last-child]:mb-0">
                  <RichMarkdownSegments markdown={seg.body} nextHeadingId={nextHeadingId} />
                </div>
              )}
            </div>
          )
        }

        if (seg.type === 'toggle') {
          return (
            <ReadToggleCard
              key={`toggle-${idx}`}
              summary={seg.summary}
              defaultOpen={seg.open}
              body={seg.body}
              nextHeadingId={nextHeadingId}
            />
          )
        }

        if (seg.type === 'columns') {
          return (
            <div key={`cols-${idx}`} className="kanri-columns" data-cols={String(seg.cols)}>
              {seg.columns.map((colMd, colIdx) => (
                <div key={`col-${idx}-${colIdx}`} className="kanri-column">
                  <RichMarkdownSegments markdown={colMd} nextHeadingId={nextHeadingId} />
                </div>
              ))}
            </div>
          )
        }

        return (
          <ReactMarkdown
            key={`md-${idx}`}
            remarkPlugins={[remarkFrontmatter, remarkGfm, remarkMath]}
            rehypePlugins={[
              [rehypeSanitize, SANITIZE_SCHEMA],
              rehypeKatex,
              rehypeHighlight,
            ]}
            components={{
              h1: ({ children }) => <h1 id={nextHeadingId(children)}>{children}</h1>,
              h2: ({ children }) => <h2 id={nextHeadingId(children)}>{children}</h2>,
              h3: ({ children }) => <h3 id={nextHeadingId(children)}>{children}</h3>,
              h4: ({ children }) => <h4 id={nextHeadingId(children)}>{children}</h4>,
              a: ({ href, children, ...rest }) => {
                if (typeof href === 'string' && href.startsWith('kanri-user://')) {
                  return (
                    <span className="mx-0.5 inline-flex items-center rounded-md bg-accent px-1.5 py-0.5 text-[0.92em] font-medium text-accent-foreground no-underline">
                      @{children}
                    </span>
                  )
                }
                return (
                  <a href={href} target="_blank" rel="noopener noreferrer" {...rest}>
                    {children}
                  </a>
                )
              },
              img: ({ src, alt }) => (
                <ReadModeImage src={typeof src === 'string' ? src : undefined} alt={alt} />
              ),
              pre: ({ children }) => <>{children}</>,
              code: ({ className, children, ...rest }) => {
                const isBlock = Boolean(className) || String(children ?? '').includes('\n')
                if (isBlock) {
                  return <ReadCodeFence className={className}>{children}</ReadCodeFence>
                }
                return (
                  <code className={className} {...rest}>
                    {children}
                  </code>
                )
              },
            }}
          >
            {seg.content}
          </ReactMarkdown>
        )
      })}
    </>
  )
}

export interface WikiReadCanvasProps {
  markdown: string
  contentRef?: React.RefObject<HTMLDivElement | null>
  canEdit?: boolean
  onStartEditing?: () => void
  onRequestComment?: (selectedText: string) => void
  onProposeSuggestion?: (selectedText: string) => void
}

export function WikiReadCanvas({
  markdown,
  contentRef,
  canEdit = false,
  onStartEditing,
  onRequestComment,
  onProposeSuggestion,
}: WikiReadCanvasProps) {
  const { t } = useTranslation('kanri')
  const { body } = splitMarkdownFrontmatter(markdown)
  const internalRef = useRef<HTMLDivElement | null>(null)
  const targetRef = contentRef ?? internalRef
  const [selectionBar, setSelectionBar] = useState<{
    text: string
    top: number
    left: number
  } | null>(null)

  useEffect(() => {
    const onMouseUp = () => {
      if (!onRequestComment && !onProposeSuggestion) return
      const sel = window.getSelection()
      const text = sel?.toString().trim() ?? ''
      if (!text || !sel || sel.rangeCount === 0) {
        setSelectionBar(null)
        return
      }
      const container = targetRef.current
      if (!container || !container.contains(sel.anchorNode)) {
        setSelectionBar(null)
        return
      }
      const rect = sel.getRangeAt(0).getBoundingClientRect()
      const hostRect = container.getBoundingClientRect()
      setSelectionBar({
        text: text.slice(0, 500),
        top: Math.max(0, rect.top - hostRect.top - 40),
        left: Math.max(0, Math.min(rect.left - hostRect.left, Math.max(0, hostRect.width - 220))),
      })
    }
    document.addEventListener('mouseup', onMouseUp)
    return () => document.removeEventListener('mouseup', onMouseUp)
  }, [onRequestComment, onProposeSuggestion, targetRef])

  // Track duplicate heading slugs cleanly per render
  const slugCounter = new Map<string, number>()
  const nextHeadingId = (children: React.ReactNode) => {
    const text = String(children ?? '').trim()
    const base = slugifyHeading(text)
    const count = slugCounter.get(base) ?? 0
    slugCounter.set(base, count + 1)
    return count === 0 ? base : `${base}-${count}`
  }

  return (
    <article
      ref={targetRef}
      className="kanri-cloud-prose relative min-h-[300px] py-2"
      data-testid="cloud-doc-read-canvas"
    >
      {selectionBar && (onRequestComment || onProposeSuggestion) && (
        <div
          style={{ top: selectionBar.top, left: selectionBar.left }}
          className="absolute z-40 flex items-center gap-1 rounded-full border border-zinc-200/90 bg-white p-1 text-zinc-900 shadow-xl ring-1 ring-black/[0.04] dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100 print:hidden"
        >
          {onRequestComment && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 rounded-full px-2.5 text-xs"
              onClick={() => {
                onRequestComment(selectionBar.text)
                setSelectionBar(null)
                window.getSelection()?.removeAllRanges()
              }}
            >
              <MessageSquarePlus className="size-3.5" />
              {t('cloudDocs.bubble.comment')}
            </Button>
          )}
          {onProposeSuggestion && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 rounded-full px-2.5 text-xs"
              onClick={() => {
                onProposeSuggestion(selectionBar.text)
                setSelectionBar(null)
                window.getSelection()?.removeAllRanges()
              }}
            >
              <GitPullRequestArrow className="size-3.5" />
              {t('cloudDocs.bubble.suggestEdit')}
            </Button>
          )}
        </div>
      )}

      {!body.trim() ? (
        <div
          className="flex flex-col items-start gap-2.5 rounded-xl border border-dashed border-border/60 bg-muted/15 px-5 py-8 text-muted-foreground"
          data-testid="cloud-doc-read-empty"
        >
          <p className="m-0! text-sm font-medium text-foreground/80">
            {t('cloudDocs.read.emptyTitle')}
          </p>
          <p className="m-0! text-xs text-muted-foreground">{t('cloudDocs.read.emptyHint')}</p>
          {canEdit && onStartEditing && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={onStartEditing}
              className="mt-1 h-7 gap-1.5 text-xs"
            >
              <Pencil className="size-3" />
              <span>{t('cloudDocs.read.startEditing')}</span>
            </Button>
          )}
        </div>
      ) : (
        <RichMarkdownSegments markdown={body} nextHeadingId={nextHeadingId} />
      )}
    </article>
  )
}
