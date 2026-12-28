'use client'

import { useQuery } from '@tanstack/react-query'
import Image from '@tiptap/extension-image'
import { NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react'
import { Check, ExternalLink, FileText, Image as ImageIcon, Loader2, Paperclip, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { MediaLightboxOverlay } from '@/features/preview/MediaLightboxOverlay'
import { formatBytes } from '@/lib/utils'
import { isImageAttachment, parseKanriNodeUri, resolveKanriNodeAttachment } from '../api'

const WIDTH_PRESETS = ['25%', '50%', '75%', '100%'] as const

function KanriImageNodeView({
  node,
  updateAttributes,
  deleteNode,
  selected,
  editor,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const src = String(node.attrs.src ?? '')
  const alt = String(node.attrs.alt ?? '')
  const width = node.attrs.width ? String(node.attrs.width) : ''
  const editable = editor.isEditable
  const [editingAlt, setEditingAlt] = useState(false)
  const [altDraft, setAltDraft] = useState(alt)
  const [lightboxOpen, setLightboxOpen] = useState(false)

  const nodeRef = parseKanriNodeUri(src)
  const attachmentQ = useQuery({
    queryKey: ['cloud-doc-attachment', nodeRef?.spaceId, nodeRef?.nodeId],
    queryFn: ({ signal }) => resolveKanriNodeAttachment(nodeRef!, signal),
    enabled: Boolean(nodeRef),
    staleTime: 60_000,
    retry: false,
  })

  const resolvedImgSrc = nodeRef
    ? attachmentQ.data &&
      isImageAttachment(
        attachmentQ.data.name,
        attachmentQ.data.mimeType,
        attachmentQ.data.previewKind,
      )
      ? attachmentQ.data.previewUrl || attachmentQ.data.rawStreamUrl || null
      : null
    : src

  const isNonImageAttachment = Boolean(nodeRef && attachmentQ.data && !resolvedImgSrc)

  return (
    <NodeViewWrapper
      className={`group/img relative my-4 rounded-xl transition-all ${
        selected ? 'ring-2 ring-primary/40 ring-offset-2 ring-offset-background' : ''
      }`}
      data-testid="cloud-doc-image-card"
    >
      <div contentEditable={false} className="flex flex-col items-center">
        {nodeRef && attachmentQ.isLoading ? (
          <div className="flex h-24 w-full max-w-md items-center justify-center gap-2 rounded-xl border border-border/70 bg-muted/30 text-xs text-muted-foreground">
            <Loader2 className="size-4 animate-spin" />
            <span>{alt || t('cloudDocs.blocks.imageLoading')}</span>
          </div>
        ) : isNonImageAttachment && attachmentQ.data ? (
          <div className="flex w-full items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/25 px-4 py-3 text-sm">
            <div className="flex min-w-0 items-center gap-2.5">
              <FileText className="size-5 shrink-0 text-primary" />
              <div className="min-w-0">
                <p className="truncate font-medium text-foreground">
                  {alt || attachmentQ.data.name}
                </p>
                <p className="tabular-nums text-xs text-muted-foreground">
                  {attachmentQ.data.mimeType || 'application/octet-stream'}
                  {attachmentQ.data.sizeBytes !== undefined
                    ? ` · ${formatBytes(attachmentQ.data.sizeBytes)}`
                    : ''}
                </p>
              </div>
            </div>
            <div className="flex items-center gap-1.5">
              {(attachmentQ.data.downloadUrl || attachmentQ.data.previewUrl) && (
                <a
                  href={attachmentQ.data.downloadUrl || attachmentQ.data.previewUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex h-7 items-center gap-1 rounded-md border bg-background px-2 text-xs text-foreground hover:bg-muted"
                >
                  <ExternalLink className="size-3" />
                </a>
              )}
              <Paperclip className="size-4 shrink-0 text-muted-foreground" />
            </div>
          </div>
        ) : resolvedImgSrc ? (
          <figure className="flex flex-col items-center">
            <img
              src={resolvedImgSrc}
              alt={alt}
              onClick={() => setLightboxOpen(true)}
              style={width ? { width, maxWidth: '100%' } : { maxWidth: '100%' }}
              className="cursor-zoom-in rounded-lg border border-border/50 object-contain"
            />
            {alt && !editingAlt && (
              <figcaption className="mt-1.5 text-center text-xs text-muted-foreground">
                {alt}
              </figcaption>
            )}
            <MediaLightboxOverlay
              open={lightboxOpen}
              onClose={() => setLightboxOpen(false)}
              slides={[
                {
                  src: resolvedImgSrc,
                  alt,
                  title: alt || attachmentQ.data?.name,
                  canDownload: true,
                },
              ]}
            />
          </figure>
        ) : (
          <div className="flex h-24 w-full max-w-md items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-muted/20 text-xs text-muted-foreground">
            <ImageIcon className="size-4" />
            <span className="truncate">{alt || src}</span>
          </div>
        )}

        {editable && (
          <div
            className={`mt-2 flex flex-wrap items-center justify-center gap-1 rounded-lg border border-border/70 bg-popover/95 px-2 py-1 text-xs shadow-sm transition-opacity ${
              selected || editingAlt
                ? 'opacity-100'
                : 'opacity-0 group-hover/img:opacity-100 group-focus-within/img:opacity-100'
            }`}
          >
            {!isNonImageAttachment && (
              <div className="flex items-center gap-0.5 border-r border-border/60 pr-1.5">
                {WIDTH_PRESETS.map((preset) => {
                  const active = (preset === '100%' && !width) || width === preset
                  return (
                    <button
                      key={preset}
                      type="button"
                      onClick={() => updateAttributes({ width: preset === '100%' ? null : preset })}
                      className={`rounded px-1.5 py-0.5 text-[11px] tabular-nums transition-colors ${
                        active
                          ? 'bg-primary/15 font-medium text-primary'
                          : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                      }`}
                    >
                      {preset}
                    </button>
                  )
                })}
              </div>
            )}

            {editingAlt ? (
              <form
                className="flex items-center gap-1"
                onSubmit={(e) => {
                  e.preventDefault()
                  updateAttributes({ alt: altDraft })
                  setEditingAlt(false)
                }}
              >
                <Input
                  value={altDraft}
                  onChange={(e) => setAltDraft(e.target.value)}
                  placeholder={t('cloudDocs.blocks.imageCaptionPlaceholder')}
                  className="h-6 w-40 px-2 text-xs"
                  autoFocus
                />
                <Button type="submit" size="sm" className="h-6 gap-1 px-2 text-[11px]">
                  <Check className="size-3" />
                  {t('cloudDocs.blocks.imageSaveCaption')}
                </Button>
              </form>
            ) : (
              <button
                type="button"
                onClick={() => {
                  setAltDraft(alt)
                  setEditingAlt(true)
                }}
                className="rounded px-2 py-0.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                {t('cloudDocs.blocks.imageCaption')}
              </button>
            )}

            <button
              type="button"
              onClick={() => deleteNode()}
              aria-label={t('cloudDocs.blocks.deleteBlock')}
              className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
            >
              <Trash2 className="size-3" />
            </button>
          </div>
        )}
      </div>
    </NodeViewWrapper>
  )
}

const SIZED_IMAGE_RE =
  /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)(?:\{width=([0-9]+(?:%|px)?)\})?/

export const KanriImageExtension = Image.extend({
  name: 'image',
  priority: 130,

  addAttributes() {
    return {
      ...this.parent?.(),
      width: { default: null },
    }
  },

  markdownTokenizer: {
    name: 'image',
    level: 'inline',
    start(src: string) {
      return src.indexOf('![')
    },
    tokenize(src: string) {
      const m = SIZED_IMAGE_RE.exec(src)
      if (!m) return undefined
      return {
        type: 'image',
        raw: m[0],
        text: m[1] ?? '',
        href: m[2] ?? '',
        title: m[3] ?? null,
        width: m[4] ?? null,
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as {
      href?: string
      text?: string
      title?: string | null
      width?: string | null
    }
    return helpers.createNode('image', {
      src: t.href ?? '',
      alt: t.text ?? '',
      title: t.title ?? null,
      width: t.width ?? null,
    })
  },

  renderMarkdown(node) {
    const src = String(node.attrs?.src ?? '')
    const alt = String(node.attrs?.alt ?? '')
    const title = String(node.attrs?.title ?? '').replace(/["\\]/g, '\\$&')
    const width = node.attrs?.width ? String(node.attrs.width).trim() : ''
    const core = title ? `![${alt}](${src} "${title}")` : `![${alt}](${src})`
    return width ? `${core}{width=${width}}` : core
  },

  addNodeView() {
    return ReactNodeViewRenderer(KanriImageNodeView)
  },
})
