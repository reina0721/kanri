import { Button } from '@/components/ui/button'
import { getFileExtension } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import type { Element, ElementContent, Root } from 'hast'
import {
  AlertTriangle,
  Download,
  ImageOff,
  Loader2,
  Mail,
  Paperclip,
  ShieldAlert,
} from 'lucide-react'
import { createElement, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import rehypeParse from 'rehype-parse'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import { unified } from 'unified'
import { visit } from 'unist-util-visit'

export interface EmailArchiveViewerProps {
  src: string
  filename: string
  canDownload: boolean
  blockRemoteImages?: boolean
}

interface ParsedAttachment {
  filename: string
  mimeType: string
  sizeBytes: number
  contentId?: string
  bytes: Uint8Array
}

interface ParsedEmail {
  subject: string
  from: string
  to: string
  cc: string
  date: string
  html?: string
  text?: string
  attachments: ParsedAttachment[]
}

const EMAIL_SANITIZE_SCHEMA = {
  ...defaultSchema,
  tagNames: [
    ...(defaultSchema.tagNames ?? []),
    'table',
    'thead',
    'tbody',
    'tfoot',
    'tr',
    'th',
    'td',
    'caption',
    'col',
    'colgroup',
    'figure',
    'figcaption',
  ],
  attributes: {
    ...defaultSchema.attributes,
    a: ['href', 'title', 'target', 'rel'],
    img: ['src', 'alt', 'title', 'width', 'height'],
    td: ['colSpan', 'rowSpan', 'align', 'valign'],
    th: ['colSpan', 'rowSpan', 'align', 'valign'],
    '*': ['dir', 'lang'],
  },
  protocols: {
    ...defaultSchema.protocols,
    href: ['http', 'https', 'mailto'],
    src: ['http', 'https', 'blob', 'data', 'cid'],
  },
}

const VOID_HTML_TAGS = new Set([
  'area',
  'base',
  'br',
  'col',
  'embed',
  'hr',
  'img',
  'input',
  'link',
  'meta',
  'param',
  'source',
  'track',
  'wbr',
])

const HAST_PROP_TO_REACT: Record<string, string> = {
  className: 'className',
  colSpan: 'colSpan',
  rowSpan: 'rowSpan',
  readOnly: 'readOnly',
  tabIndex: 'tabIndex',
  htmlFor: 'htmlFor',
}

function hastNodeToReact(node: ElementContent, key: string): ReactNode {
  if (node.type === 'text') return node.value
  if (node.type !== 'element') return null
  const props: Record<string, unknown> = { key }
  for (const [k, v] of Object.entries(node.properties ?? {})) {
    if (v === undefined || v === null || k === 'style') continue
    const reactKey = HAST_PROP_TO_REACT[k] ?? k
    props[reactKey] = Array.isArray(v) ? v.join(' ') : v
  }
  if (VOID_HTML_TAGS.has(node.tagName)) {
    return createElement(node.tagName, props)
  }
  const children = (node.children ?? []).map((child, idx) =>
    hastNodeToReact(child, `${key}-${idx}`),
  )
  return createElement(node.tagName, props, ...children)
}

function sanitizeEmailHtml(
  rawHtml: string,
  allowRemoteImages: boolean,
  cidMap: Map<string, string>,
): { nodes: ReactNode[]; blockedRemoteImages: number } {
  let blockedRemoteImages = 0

  const processor = unified()
    .use(rehypeParse, { fragment: true })
    .use(rehypeSanitize, EMAIL_SANITIZE_SCHEMA)
    .use(() => (tree: Root) => {
      visit(tree, 'element', (node: Element) => {
        if (node.tagName === 'a') {
          node.properties = node.properties ?? {}
          node.properties.target = '_blank'
          node.properties.rel = ['noopener', 'noreferrer']
        }
        if (node.tagName === 'img' && node.properties) {
          const src = typeof node.properties.src === 'string' ? node.properties.src.trim() : ''
          if (!src) return
          if (/^cid:/i.test(src)) {
            const cidKey = src.slice(4).replace(/^<|>$/g, '').toLowerCase()
            const resolved = cidMap.get(cidKey)
            if (resolved) {
              node.properties.src = resolved
            } else {
              delete node.properties.src
            }
            return
          }
          if (/^https?:\/\//i.test(src) && !allowRemoteImages) {
            blockedRemoteImages += 1
            delete node.properties.src
            node.properties['data-blocked-remote-src'] = 'true'
          }
        }
      })
    })

  const parsed = processor.parse(rawHtml)
  const sanitizedRoot = processor.runSync(parsed) as Root
  const nodes = (sanitizedRoot.children ?? []).map((child, idx) =>
    hastNodeToReact(child as ElementContent, `e-${idx}`),
  )
  return { nodes, blockedRemoteImages }
}

function toUint8Array(content: ArrayBuffer | Uint8Array | string): Uint8Array {
  if (content instanceof Uint8Array) return content
  if (content instanceof ArrayBuffer) return new Uint8Array(content)
  return new TextEncoder().encode(content)
}

function formatAddressList(
  list?: Array<{ name?: string; address?: string }>,
): string {
  if (!list || list.length === 0) return ''
  return list
    .map((item) => {
      if (item.name && item.address) return `${item.name} <${item.address}>`
      return item.address || item.name || ''
    })
    .filter(Boolean)
    .join(', ')
}

export function EmailArchiveViewer({
  src,
  filename,
  canDownload,
  blockRemoteImages = true,
}: EmailArchiveViewerProps) {
  const { t } = useTranslation('kanri')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [email, setEmail] = useState<ParsedEmail | null>(null)
  const [viewMode, setViewMode] = useState<'html' | 'text'>('html')
  const [allowRemoteImages, setAllowRemoteImages] = useState(!blockRemoteImages)
  const [cidUrls, setCidUrls] = useState<Map<string, string>>(new Map())

  const ext = getFileExtension(filename)

  useEffect(() => {
    setAllowRemoteImages(!blockRemoteImages)
  }, [blockRemoteImages, src])

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    const createdUrls: string[] = []
    setLoading(true)
    setError(null)
    setEmail(null)

    async function loadEmail() {
      try {
        const res = await fetch(src, { credentials: 'include', signal: ctrl.signal })
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        const buf = await res.arrayBuffer()
        if (cancelled) return

        let parsed: ParsedEmail
        if (ext === 'msg') {
          const MsgReaderMod = await import('@kenjiuno/msgreader')
          const MsgReader = MsgReaderMod.default
          const reader = new MsgReader(buf)
          const data = reader.getFileData()
          if (data.error) throw new Error(data.error)

          const toList: string[] = []
          const ccList: string[] = []
          for (const rec of data.recipients ?? []) {
            const label =
              rec.name && rec.email
                ? `${rec.name} <${rec.email}>`
                : rec.email || rec.name || ''
            if (!label) continue
            if (rec.recipType === 'cc') ccList.push(label)
            else toList.push(label)
          }

          const attachments: ParsedAttachment[] = []
          for (const att of data.attachments ?? []) {
            try {
              const raw = reader.getAttachment(att)
              const bytes = raw.content ?? new Uint8Array()
              attachments.push({
                filename: raw.fileName || att.fileName || att.name || 'attachment',
                mimeType: att.attachMimeTag || 'application/octet-stream',
                sizeBytes: bytes.byteLength,
                contentId: att.pidContentId?.replace(/^<|>$/g, '').toLowerCase(),
                bytes,
              })
            } catch {
              // Skip unreadable nested attachment entries
            }
          }

          const sender =
            data.senderName && data.senderEmail
              ? `${data.senderName} <${data.senderEmail}>`
              : data.senderEmail || data.senderName || ''

          parsed = {
            subject: data.subject || filename,
            from: sender,
            to: toList.join(', '),
            cc: ccList.join(', '),
            date: data.messageDeliveryTime || data.clientSubmitTime || data.creationTime || '',
            html: data.bodyHtml || undefined,
            text: data.body || undefined,
            attachments,
          }
        } else {
          const PostalMimeMod = await import('postal-mime')
          const PostalMime = PostalMimeMod.default
          const parser = new PostalMime()
          const msg = await parser.parse(buf)
          const attachments: ParsedAttachment[] = (msg.attachments ?? []).map((att) => {
            const bytes = toUint8Array(att.content)
            return {
              filename: att.filename || 'attachment',
              mimeType: att.mimeType || 'application/octet-stream',
              sizeBytes: bytes.byteLength,
              contentId: att.contentId?.replace(/^<|>$/g, '').toLowerCase(),
              bytes,
            }
          })
          const fromStr = msg.from
            ? msg.from.name && msg.from.address
              ? `${msg.from.name} <${msg.from.address}>`
              : msg.from.address || msg.from.name || ''
            : ''
          parsed = {
            subject: msg.subject || filename,
            from: fromStr,
            to: formatAddressList(msg.to),
            cc: formatAddressList(msg.cc),
            date: msg.date || '',
            html: msg.html || undefined,
            text: msg.text || undefined,
            attachments,
          }
        }

        if (cancelled) return

        const map = new Map<string, string>()
        for (const att of parsed.attachments) {
          if (att.contentId && att.mimeType.startsWith('image/') && att.bytes.byteLength > 0) {
            const copy = new Uint8Array(att.bytes.byteLength)
            copy.set(att.bytes)
            const url = URL.createObjectURL(new Blob([copy], { type: att.mimeType }))
            createdUrls.push(url)
            map.set(att.contentId, url)
          }
        }
        setCidUrls(map)
        setEmail(parsed)
        setViewMode(parsed.html ? 'html' : 'text')
        setLoading(false)
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('viewer.emailLoadFailed'))
          setLoading(false)
        }
      }
    }

    void loadEmail()
    return () => {
      cancelled = true
      ctrl.abort()
      for (const u of createdUrls) URL.revokeObjectURL(u)
    }
  }, [src, ext, filename, t])

  const rawEmailHtml = email?.html
  const sanitized = useMemo(() => {
    if (!rawEmailHtml) return null
    return sanitizeEmailHtml(rawEmailHtml, allowRemoteImages, cidUrls)
  }, [rawEmailHtml, allowRemoteImages, cidUrls])

  const handleDownloadAttachment = (att: ParsedAttachment) => {
    if (!canDownload) return
    const copy = new Uint8Array(att.bytes.byteLength)
    copy.set(att.bytes)
    const blob = new Blob([copy], { type: att.mimeType })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = att.filename
    document.body.appendChild(a)
    a.click()
    a.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 10_000)
  }

  if (loading) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-2 py-16 text-muted-foreground"
        data-testid="email-viewer-loading"
      >
        <Loader2 className="size-6 animate-spin text-primary" />
        <p className="text-xs">{t('common.loading')}</p>
      </div>
    )
  }

  if (error || !email) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-2 py-14 text-center text-sm text-destructive"
        data-testid="email-viewer-error"
      >
        <AlertTriangle className="size-6" />
        <p>{error || t('viewer.emailLoadFailed')}</p>
      </div>
    )
  }

  const visibleAttachments = email.attachments.filter((att) => !att.contentId)

  return (
    <div
      className={`overflow-hidden rounded-lg border bg-background ${canDownload ? '' : 'select-none'}`}
      data-testid="email-archive-viewer"
    >
      {/* Email Envelope Header */}
      <div className="space-y-2 border-b bg-muted/30 p-4">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="flex items-center gap-2">
            <Mail className="size-4 shrink-0 text-primary" />
            <h2 className="text-base font-semibold">{email.subject}</h2>
          </div>
          {email.html && email.text && (
            <div className="flex rounded-md border bg-background p-0.5 text-xs">
              <button
                type="button"
                onClick={() => setViewMode('html')}
                className={`rounded px-2 py-0.5 ${
                  viewMode === 'html' ? 'bg-secondary font-medium' : 'text-muted-foreground'
                }`}
              >
                HTML
              </button>
              <button
                type="button"
                onClick={() => setViewMode('text')}
                className={`rounded px-2 py-0.5 ${
                  viewMode === 'text' ? 'bg-secondary font-medium' : 'text-muted-foreground'
                }`}
              >
                {t('viewer.emailPlainText')}
              </button>
            </div>
          )}
        </div>
        <dl className="grid gap-1 text-xs sm:grid-cols-[72px_1fr]">
          {email.from && (
            <>
              <dt className="font-medium text-muted-foreground">{t('viewer.emailFrom')}</dt>
              <dd className="break-all">{email.from}</dd>
            </>
          )}
          {email.to && (
            <>
              <dt className="font-medium text-muted-foreground">{t('viewer.emailTo')}</dt>
              <dd className="break-all">{email.to}</dd>
            </>
          )}
          {email.cc && (
            <>
              <dt className="font-medium text-muted-foreground">{t('viewer.emailCc')}</dt>
              <dd className="break-all">{email.cc}</dd>
            </>
          )}
          {email.date && (
            <>
              <dt className="font-medium text-muted-foreground">{t('viewer.emailDate')}</dt>
              <dd>{email.date}</dd>
            </>
          )}
        </dl>
      </div>

      {/* Blocked Remote Images Security Banner */}
      {viewMode === 'html' && sanitized && sanitized.blockedRemoteImages > 0 && !allowRemoteImages && (
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b bg-amber-500/10 px-4 py-2 text-xs text-amber-900 dark:text-amber-200"
          data-testid="email-remote-images-banner"
        >
          <span className="inline-flex items-center gap-1.5">
            <ImageOff className="size-3.5 shrink-0" />
            {t('viewer.emailRemoteImagesBlocked', { count: sanitized.blockedRemoteImages })}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 text-xs"
            onClick={() => setAllowRemoteImages(true)}
            data-testid="email-load-remote-images-btn"
          >
            <ShieldAlert className="mr-1 size-3.5" />
            {t('viewer.emailLoadRemoteImages')}
          </Button>
        </div>
      )}

      {/* Email Body */}
      <div className="max-h-[60vh] overflow-auto p-4">
        {viewMode === 'html' && sanitized ? (
          <div
            className="prose prose-sm max-w-none dark:prose-invert"
            data-testid="email-html-body"
          >
            {sanitized.nodes}
          </div>
        ) : email.text ? (
          <pre
            className="whitespace-pre-wrap break-words font-sans text-sm leading-relaxed"
            data-testid="email-text-body"
          >
            {email.text}
          </pre>
        ) : (
          <p className="py-8 text-center text-xs text-muted-foreground">{t('viewer.emptyFile')}</p>
        )}
      </div>

      {/* Attachments List */}
      {visibleAttachments.length > 0 && (
        <div className="border-t bg-muted/20 p-3" data-testid="email-attachments-list">
          <p className="mb-2 flex items-center gap-1.5 text-xs font-semibold text-muted-foreground">
            <Paperclip className="size-3.5" />
            {t('viewer.emailAttachments', { count: visibleAttachments.length })}
          </p>
          <div className="flex flex-wrap gap-2">
            {visibleAttachments.map((att, idx) => (
              <div
                key={`${att.filename}-${idx}`}
                className="flex items-center gap-2 rounded-md border bg-card px-2.5 py-1.5 text-xs"
              >
                <span className="max-w-48 truncate font-medium">{att.filename}</span>
                <span className="text-[11px] text-muted-foreground">
                  {formatBytes(att.sizeBytes)}
                </span>
                {canDownload && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6 px-1.5"
                    onClick={() => handleDownloadAttachment(att)}
                    aria-label={t('viewer.download')}
                  >
                    <Download className="size-3.5" />
                  </Button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
