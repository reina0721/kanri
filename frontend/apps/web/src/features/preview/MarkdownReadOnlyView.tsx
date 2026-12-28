'use client'

import React, { Children, isValidElement, useEffect, useId, useMemo, useRef, useState } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkFrontmatter from 'remark-frontmatter'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import 'katex/dist/katex.min.css'
import {
  AlertCircle,
  AlertTriangle,
  Check,
  Code2,
  Copy,
  Flame,
  Info,
  Lightbulb,
  Loader2,
  Maximize2,
  RotateCcw,
  StickyNote,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { TransformComponent, TransformWrapper } from 'react-zoom-pan-pinch'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { slugifyHeading } from './fileCapabilities'
import { sanitizeSvgToDataUri } from './sanitizeMarkup'
import { useWatermarkProtection } from './WatermarkShield'
import './previewCodeTheme.css'
import './i18n'

const MARKDOWN_SANITIZE_SCHEMA = {
  ...defaultSchema,
  attributes: {
    ...defaultSchema.attributes,
    code: [...(defaultSchema.attributes?.code ?? []), ['className']],
    span: [...(defaultSchema.attributes?.span ?? []), ['className'], ['style']],
    div: [...(defaultSchema.attributes?.div ?? []), ['className'], ['style']],
    math: ['xmlns', 'display'],
    annotation: ['encoding'],
  },
  tagNames: [
    ...(defaultSchema.tagNames ?? []),
    'math',
    'semantics',
    'mrow',
    'mi',
    'mo',
    'mn',
    'msup',
    'msub',
    'mfrac',
    'msqrt',
    'mroot',
    'mtable',
    'mtr',
    'mtd',
    'mtext',
    'mspace',
    'mover',
    'munder',
    'munderover',
    'annotation',
  ],
}

type CalloutKind = 'note' | 'tip' | 'important' | 'warning' | 'caution'

const CALLOUT_STYLES: Record<
  CalloutKind,
  { border: string; bg: string; title: string; Icon: React.ComponentType<{ className?: string }> }
> = {
  note: {
    border: 'border-l-sky-500',
    bg: 'bg-sky-500/8',
    title: 'text-sky-700 dark:text-sky-300',
    Icon: StickyNote,
  },
  tip: {
    border: 'border-l-emerald-500',
    bg: 'bg-emerald-500/8',
    title: 'text-emerald-700 dark:text-emerald-300',
    Icon: Lightbulb,
  },
  important: {
    border: 'border-l-violet-500',
    bg: 'bg-violet-500/8',
    title: 'text-violet-700 dark:text-violet-300',
    Icon: Info,
  },
  warning: {
    border: 'border-l-amber-500',
    bg: 'bg-amber-500/8',
    title: 'text-amber-700 dark:text-amber-300',
    Icon: AlertTriangle,
  },
  caution: {
    border: 'border-l-rose-500',
    bg: 'bg-rose-500/8',
    title: 'text-rose-700 dark:text-rose-300',
    Icon: Flame,
  },
}

function extractText(node: React.ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(extractText).join('')
  if (isValidElement<{ children?: React.ReactNode }>(node)) {
    return extractText(node.props.children)
  }
  return ''
}

function MermaidDiagramBlock({ code }: { code: string }) {
  const { t } = useTranslation(['viewer', 'kanri'])
  const { preventCopyDownload } = useWatermarkProtection()
  const rawId = useId()
  const diagramId = useMemo(() => `kanri-mmd-${rawId.replace(/[^a-zA-Z0-9_-]/g, '')}`, [rawId])

  const [svgUri, setSvgUri] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [showSource, setShowSource] = useState(false)
  const [copied, setCopied] = useState(false)
  const [expanded, setExpanded] = useState(false)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError(null)

    async function renderMermaid() {
      try {
        const mermaidMod = await import('mermaid')
        const mermaid = mermaidMod.default
        const isDark =
          typeof document !== 'undefined' &&
          document.documentElement.classList.contains('dark')
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: 'strict',
          theme: isDark ? 'dark' : 'default',
        })
        const { svg } = await mermaid.render(diagramId, code)
        if (cancelled) return
        const safeUri = sanitizeSvgToDataUri(svg)
        if (!safeUri) throw new Error(t('mermaid.noSvgOutput'))
        setSvgUri(safeUri)
        setLoading(false)
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('mermaid.renderError'))
          setLoading(false)
        }
      }
    }

    void renderMermaid()
    return () => {
      cancelled = true
    }
  }, [code, diagramId, t])

  const handleCopy = () => {
    if (preventCopyDownload) return
    copyTextToClipboard(code)
    setCopied(true)
    toast.success(t('codeBlock.copiedToast'))
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <div className="my-4 overflow-hidden rounded-xl border border-border/70 bg-card/60">
      <div className="flex items-center justify-between border-b bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground">
        <span className="font-mono text-[11px] font-medium uppercase tracking-wider">Mermaid</span>
        <div className="flex items-center gap-1">
          <Button
            size="sm"
            variant="ghost"
            className="h-6 gap-1 px-2 text-[11px]"
            onClick={() => setShowSource((v) => !v)}
          >
            <Code2 className="size-3.5" />
            <span>{showSource ? t('mermaid.diagramView') : t('mermaid.sourceView')}</span>
          </Button>
          {!preventCopyDownload && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-6"
              onClick={handleCopy}
              aria-label={t('codeBlock.copyAriaLabel')}
            >
              {copied ? (
                <Check className="size-3.5 text-emerald-500" />
              ) : (
                <Copy className="size-3.5" />
              )}
            </Button>
          )}
          {svgUri && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-6"
              onClick={() => setExpanded(true)}
              aria-label={t('mermaid.expand')}
            >
              <Maximize2 className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {showSource ? (
        <pre className="m-0 overflow-x-auto bg-muted/20 p-4 font-mono text-xs leading-relaxed">
          <code>{code}</code>
        </pre>
      ) : loading ? (
        <div className="flex items-center justify-center py-10 text-muted-foreground">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : error ? (
        <div className="p-4 text-xs">
          <div className="flex items-center gap-1.5 font-medium text-destructive">
            <AlertCircle className="size-4" />
            <span>{t('mermaid.renderError')}</span>
          </div>
          <p className="mt-1 text-muted-foreground">{error}</p>
          <pre className="mt-2 overflow-x-auto rounded bg-muted/40 p-2 font-mono text-[11px]">
            <code>{code}</code>
          </pre>
        </div>
      ) : svgUri ? (
        <div className="flex justify-center overflow-x-auto p-4">
          <img
            src={svgUri}
            alt="Mermaid diagram"
            draggable={false}
            className="max-h-[460px] max-w-full object-contain"
          />
        </div>
      ) : null}

      {expanded && svgUri && (
        <Dialog open={expanded} onOpenChange={setExpanded}>
          <DialogContent className="flex h-[85vh] max-w-[92vw] flex-col p-0">
            <DialogHeader className="border-b px-4 py-3">
              <DialogTitle className="text-sm font-semibold">Mermaid</DialogTitle>
            </DialogHeader>
            <div className="relative min-h-0 flex-1 overflow-hidden bg-background">
              <TransformWrapper initialScale={1} minScale={0.3} maxScale={5} centerOnInit>
                {({ zoomIn, zoomOut, resetTransform }) => (
                  <>
                    <div className="absolute right-3 top-3 z-10 flex items-center gap-1 rounded-lg border bg-background/90 p-1 shadow-xs backdrop-blur-xs">
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        className="size-7"
                        onClick={() => zoomIn()}
                        aria-label={t('kanri:viewer.zoomIn')}
                      >
                        <ZoomIn className="size-4" />
                      </Button>
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        className="size-7"
                        onClick={() => zoomOut()}
                        aria-label={t('kanri:viewer.zoomOut')}
                      >
                        <ZoomOut className="size-4" />
                      </Button>
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        className="size-7"
                        onClick={() => resetTransform()}
                        aria-label={t('kanri:viewer.resetZoom')}
                      >
                        <RotateCcw className="size-4" />
                      </Button>
                    </div>
                    <TransformComponent wrapperStyle={{ width: '100%', height: '100%' }}>
                      <div className="flex min-h-[70vh] min-w-[80vw] items-center justify-center p-8">
                        <img
                          src={svgUri}
                          alt="Mermaid diagram"
                          draggable={false}
                          className="max-w-none"
                        />
                      </div>
                    </TransformComponent>
                  </>
                )}
              </TransformWrapper>
            </div>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}

export interface MarkdownReadOnlyViewProps {
  content: string
  className?: string
}

export function MarkdownReadOnlyView({ content, className }: MarkdownReadOnlyViewProps) {
  const { t } = useTranslation('viewer')
  const { preventCopyDownload } = useWatermarkProtection()
  const rootRef = useRef<HTMLDivElement | null>(null)

  const components = useMemo<Components>(() => {
    const makeHeading =
      (Tag: 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6', cls: string) =>
      ({ children }: { children?: React.ReactNode }) => {
        const text = extractText(children)
        const id = slugifyHeading(text)
        return (
          <Tag id={id || undefined} className={cls}>
            {children}
          </Tag>
        )
      }

    return {
      h1: makeHeading('h1', 'mb-4 mt-6 border-b pb-2 text-2xl font-bold tracking-tight'),
      h2: makeHeading('h2', 'mb-3 mt-6 border-b pb-1.5 text-xl font-semibold tracking-tight'),
      h3: makeHeading('h3', 'mb-2 mt-5 text-lg font-semibold'),
      h4: makeHeading('h4', 'mb-2 mt-4 text-base font-semibold'),
      h5: makeHeading('h5', 'mb-1.5 mt-3 text-sm font-semibold'),
      h6: makeHeading('h6', 'mb-1.5 mt-3 text-xs font-semibold uppercase text-muted-foreground'),
      p: ({ children }) => <p className="my-3 leading-7">{children}</p>,
      ul: ({ children }) => <ul className="my-3 list-disc space-y-1 pl-6">{children}</ul>,
      ol: ({ children }) => <ol className="my-3 list-decimal space-y-1 pl-6">{children}</ol>,
      li: ({ children }) => <li className="leading-7">{children}</li>,
      hr: () => <hr className="my-6 border-border" />,
      a: ({ href, children }) => (
        <a
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          className="font-medium text-primary underline underline-offset-4 hover:text-primary/80"
        >
          {children}
        </a>
      ),
      table: ({ children }) => (
        <div className="my-4 overflow-x-auto rounded-lg border">
          <table className="w-full border-collapse text-sm">{children}</table>
        </div>
      ),
      thead: ({ children }) => <thead className="bg-muted/50 text-left">{children}</thead>,
      th: ({ children }) => (
        <th className="border-b border-r px-3 py-2 text-xs font-semibold last:border-r-0">
          {children}
        </th>
      ),
      td: ({ children }) => (
        <td className="border-b border-r px-3 py-2 text-xs last:border-r-0">{children}</td>
      ),
      img: ({ src, alt }) => (
        <img
          src={src}
          alt={alt || ''}
          loading="lazy"
          draggable={false}
          className="my-4 max-h-[520px] max-w-full rounded-lg border object-contain"
        />
      ),
      blockquote: ({ children }) => {
        const arr = Children.toArray(children)
        const firstP = arr.find((c) => isValidElement(c) && c.type === 'p')
        const firstText = firstP ? extractText(firstP).trim() : ''
        const match = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]+([^\n]+))?/.exec(
          firstText,
        )
        if (match && match[1]) {
          const kind = match[1].toLowerCase() as CalloutKind
          const cfg = CALLOUT_STYLES[kind]
          const customTitle = match[2]?.trim()
          const label = customTitle || t(`callout.${kind}`, { defaultValue: match[1] })
          const remainder = firstText.slice(match[0].length).trim()
          const restNodes = arr.filter((c) => c !== firstP)
          const Icon = cfg.Icon
          return (
            <div
              className={cn(
                'my-4 rounded-r-lg border border-l-4 px-4 py-3 text-sm',
                cfg.border,
                cfg.bg,
              )}
              data-testid={`markdown-callout-${kind}`}
            >
              <div className={cn('mb-1.5 flex items-center gap-1.5 font-semibold', cfg.title)}>
                <Icon className="size-4 shrink-0" />
                <span>{label}</span>
              </div>
              {remainder && <p className="leading-6">{remainder}</p>}
              {restNodes}
            </div>
          )
        }
        return (
          <blockquote className="my-4 border-l-4 border-border pl-4 italic text-muted-foreground">
            {children}
          </blockquote>
        )
      },
      code: ({ className: codeClass, children }) => {
        const match = /language-([\w-]+)/.exec(codeClass || '')
        const lang = match?.[1]?.toLowerCase()
        const rawCode = extractText(children).replace(/\n$/, '')
        const isBlock = Boolean(match) || rawCode.includes('\n')

        if (lang === 'mermaid') {
          return <MermaidDiagramBlock code={rawCode} />
        }

        if (!isBlock) {
          return (
            <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-[0.875em] text-foreground">
              {children}
            </code>
          )
        }

        return (
          <div className="group relative my-4 overflow-hidden rounded-lg border bg-muted/35">
            <div className="flex items-center justify-between border-b bg-muted/40 px-3 py-1 text-[11px] text-muted-foreground">
              <span className="font-mono uppercase">{lang || 'code'}</span>
              {!preventCopyDownload && (
                <button
                  type="button"
                  onClick={() => {
                    copyTextToClipboard(rawCode)
                    toast.success(t('codeBlock.copiedToast'))
                  }}
                  className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-muted hover:text-foreground"
                >
                  <Copy className="size-3" />
                  <span>{t('codeBlock.copyShort')}</span>
                </button>
              )}
            </div>
            <pre className="overflow-x-auto p-3.5 font-mono text-xs leading-6">
              <code className={codeClass}>{children}</code>
            </pre>
          </div>
        )
      },
      pre: ({ children }) => <>{children}</>,
    }
  }, [preventCopyDownload, t])

  return (
    <div
      ref={rootRef}
      className={cn(
        'mx-auto max-w-4xl px-5 py-6 text-sm text-foreground sm:px-8',
        preventCopyDownload && 'select-none',
        className,
      )}
      data-testid="markdown-readonly-view"
    >
      <ReactMarkdown
        remarkPlugins={[remarkFrontmatter, remarkGfm, remarkMath]}
        rehypePlugins={[
          [rehypeSanitize, MARKDOWN_SANITIZE_SCHEMA],
          rehypeKatex,
          [rehypeHighlight, { ignoreMissing: true }],
        ]}
        components={components}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
