import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { workspaceAttachment } from '@/features/preview/nodeAttachmentContext'
import { resolveApiUrl } from '@/lib/api/client'
import { isImageFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { parseKanriNodeUri } from '@/lib/nodeUri'
import { useQuery } from '@tanstack/react-query'
import { NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import { FileText, Image as ImageIcon, Loader2, Paperclip, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

const WIDTH_PRESETS = ['25%', '50%', '75%', '100%'] as const

export function KanriImageNodeView({
  node,
  updateAttributes,
  deleteNode,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const src = String(node.attrs.src ?? '')
  const alt = String(node.attrs.alt ?? '')
  const width = node.attrs.width ? String(node.attrs.width) : ''
  const [editingAlt, setEditingAlt] = useState(false)
  const [altDraft, setAltDraft] = useState(alt)

  const nodeRef = parseKanriNodeUri(src)
  const attachmentQ = useQuery({
    queryKey: ['wysiwyg-node-attachment', nodeRef?.spaceId, nodeRef?.nodeId],
    queryFn: ({ signal }) => workspaceAttachment(nodeRef!, { purpose: 'embed', signal }),
    enabled: Boolean(nodeRef),
    staleTime: 60_000,
    retry: false,
  })

  const resolvedImgSrc = nodeRef
    ? attachmentQ.data && isImageFile(attachmentQ.data.name, attachmentQ.data.mimeType, attachmentQ.data.previewKind)
      ? resolveApiUrl(attachmentQ.data.previewUrl || attachmentQ.data.rawStreamUrl || '')
      : null
    : src

  const isNonImageAttachment = Boolean(nodeRef && attachmentQ.data && !resolvedImgSrc)

  return (
    <NodeViewWrapper
      className={`group/img relative my-4 rounded-xl transition-all ${
        selected ? 'ring-2 ring-primary/40 ring-offset-2 ring-offset-background' : ''
      }`}
      data-testid="wysiwyg-image-card"
    >
      <div contentEditable={false} className="flex flex-col items-center">
        {nodeRef && attachmentQ.isLoading ? (
          <div className="flex h-28 w-full max-w-md items-center justify-center gap-2 rounded-xl border border-border/70 bg-muted/30 text-xs text-muted-foreground">
            <Loader2 className="size-4 animate-spin" />
            <span>{alt || t('imageCard.loadingAttachment')}</span>
          </div>
        ) : isNonImageAttachment && attachmentQ.data ? (
          <div className="flex w-full items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/25 px-4 py-3 text-sm">
            <div className="flex min-w-0 items-center gap-2.5">
              <FileText className="size-5 shrink-0 text-primary" />
              <div className="min-w-0">
                <p className="truncate font-medium text-foreground">
                  {alt || attachmentQ.data.name}
                </p>
                <p className="text-xs text-muted-foreground tabular-nums">
                  {attachmentQ.data.mimeType || 'application/octet-stream'}
                  {attachmentQ.data.sizeBytes !== undefined
                    ? ` · ${formatBytes(attachmentQ.data.sizeBytes)}`
                    : ''}
                </p>
              </div>
            </div>
            <Paperclip className="size-4 shrink-0 text-muted-foreground" />
          </div>
        ) : resolvedImgSrc ? (
          <img
            src={resolvedImgSrc}
            alt={alt}
            style={width ? { width, maxWidth: '100%' } : { maxWidth: '100%' }}
            className="rounded-lg border border-border/50 object-contain"
          />
        ) : (
          <div className="flex h-24 w-full max-w-md items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-muted/20 text-xs text-muted-foreground">
            <ImageIcon className="size-4" />
            <span className="truncate">{alt || src}</span>
          </div>
        )}

        {/* Contextual control bar visible on hover or selection */}
        <div
          className={`mt-2 flex flex-wrap items-center justify-center gap-1 rounded-lg border border-border/70 bg-popover/95 px-2 py-1 text-xs shadow-sm transition-opacity ${
            selected || editingAlt
              ? 'opacity-100'
              : 'opacity-0 group-hover/img:opacity-100 group-focus-within/img:opacity-100'
          }`}
        >
          {!isNonImageAttachment && (
            <div className="flex items-center gap-0.5 border-r border-border/60 pr-1.5">
              {WIDTH_PRESETS.map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => updateAttributes({ width: preset === '100%' ? null : preset })}
                  className={`rounded px-1.5 py-0.5 text-[11px] tabular-nums transition-colors ${
                    (preset === '100%' && !width) || width === preset
                      ? 'bg-primary/15 font-medium text-primary'
                      : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                  }`}
                >
                  {preset}
                </button>
              ))}
            </div>
          )}

          {editingAlt ? (
            <div className="flex items-center gap-1">
              <Input
                value={altDraft}
                onChange={(e) => setAltDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    updateAttributes({ alt: altDraft })
                    setEditingAlt(false)
                  } else if (e.key === 'Escape') {
                    setAltDraft(alt)
                    setEditingAlt(false)
                  }
                }}
                placeholder={t('imageCard.altPlaceholder')}
                className="h-6 w-40 text-xs"
                autoFocus
              />
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-6 px-2 text-[11px]"
                onClick={() => {
                  updateAttributes({ alt: altDraft })
                  setEditingAlt(false)
                }}
              >
                {t('imageCard.saveAlt')}
              </Button>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => {
                setAltDraft(alt)
                setEditingAlt(true)
              }}
              className="rounded px-1.5 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              {alt ? t('imageCard.editAlt') : t('imageCard.addAlt')}
            </button>
          )}

          <button
            type="button"
            onClick={() => deleteNode()}
            aria-label={t('blockHandle.delete')}
            className="rounded p-1 text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive"
          >
            <Trash2 className="size-3" />
          </button>
        </div>
      </div>
    </NodeViewWrapper>
  )
}
