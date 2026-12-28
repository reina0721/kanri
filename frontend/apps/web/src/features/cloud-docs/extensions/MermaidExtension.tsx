'use client'

import { Node, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import { Check, Code2, Download, Maximize2, Trash2, Workflow } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useWorkspaceUiStore } from '@/stores/ui'
import { downloadSvgMarkup, useMermaidRenderer } from '../utils/mermaidRenderer'

const MERMAID_TEMPLATES: Array<{ id: string; labelKey: string; code: string }> = [
  {
    id: 'flowchart',
    labelKey: 'cloudDocs.blocks.mermaidFlowchart',
    code: 'flowchart TD\n  A[Draft] --> B{Review}\n  B -->|Approved| C[Published]\n  B -->|Needs Changes| A',
  },
  {
    id: 'sequence',
    labelKey: 'cloudDocs.blocks.mermaidSequence',
    code: 'sequenceDiagram\n  participant Author\n  participant Kanri\n  Author->>Kanri: Save Document\n  Kanri-->>Author: Version Committed',
  },
  {
    id: 'state',
    labelKey: 'cloudDocs.blocks.mermaidState',
    code: 'stateDiagram-v2\n  [*] --> Draft\n  Draft --> Review\n  Review --> Active\n  Active --> [*]',
  },
  {
    id: 'er',
    labelKey: 'cloudDocs.blocks.mermaidEr',
    code: 'erDiagram\n  SPACE ||--o{ NODE : contains\n  NODE ||--o{ VERSION : tracks',
  },
]

function MermaidBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const code = typeof node.attrs.code === 'string' ? node.attrs.code : ''
  const editable = editor.isEditable
  const [editing, setEditing] = useState(() => editable && !code.trim())
  const [draft, setDraft] = useState(code)
  const [renderError, setRenderError] = useState<string | null>(null)
  const [svgMarkup, setSvgMarkup] = useState<string | null>(null)
  const [zoomOpen, setZoomOpen] = useState(false)

  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const isDark =
    themeMode === 'dark' ||
    (themeMode === 'system' &&
      typeof document !== 'undefined' &&
      document.documentElement.classList.contains('dark'))

  const previewRef = useRef<HTMLDivElement | null>(null)
  const sandboxRef = useRef<HTMLDivElement | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)

  useEffect(() => {
    setDraft(code)
  }, [code])

  useEffect(() => {
    if (editing) {
      requestAnimationFrame(() => textareaRef.current?.focus())
    }
  }, [editing])

  useMermaidRenderer({
    containerRef: previewRef,
    sandboxRef,
    code: editing ? draft : code,
    theme: isDark ? 'dark' : 'default',
    onSvgReady: setSvgMarkup,
    onError: setRenderError,
  })

  const commitAndClose = () => {
    if (draft !== code) updateAttributes({ code: draft })
    setEditing(false)
    requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper
      className={`group/mermaid relative my-4 rounded-xl border bg-card/60 transition-colors ${
        selected ? 'border-primary/60 ring-2 ring-primary/15' : 'border-border/70'
      }`}
      data-testid="cloud-doc-mermaid"
    >
      <div
        contentEditable={false}
        className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 px-3 py-1.5 text-xs select-none"
      >
        <span className="inline-flex items-center gap-1.5 font-medium text-muted-foreground">
          <Workflow className="size-3.5 text-primary" />
          <span>{t('cloudDocs.blocks.mermaidTitle')}</span>
        </span>
        <div className="flex items-center gap-1">
          {svgMarkup && (
            <>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => setZoomOpen(true)}
              >
                <Maximize2 className="size-3" />
                <span className="hidden sm:inline">{t('cloudDocs.blocks.mermaidZoom')}</span>
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => downloadSvgMarkup(svgMarkup, 'kanri-diagram.svg')}
              >
                <Download className="size-3" />
                <span className="hidden sm:inline">{t('cloudDocs.blocks.mermaidDownloadSvg')}</span>
              </Button>
            </>
          )}
          {editable &&
            (editing ? (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="h-6 gap-1 px-2 text-[11px]"
                onClick={commitAndClose}
              >
                <Check className="size-3" />
                <span>{t('cloudDocs.blocks.mermaidDone')}</span>
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => setEditing(true)}
              >
                <Code2 className="size-3" />
                <span>{t('cloudDocs.blocks.mermaidEdit')}</span>
              </Button>
            ))}
          {editable && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-6 w-6 text-muted-foreground hover:text-destructive"
              onClick={() => deleteNode()}
              aria-label={t('cloudDocs.blocks.deleteBlock')}
            >
              <Trash2 className="size-3" />
            </Button>
          )}
        </div>
      </div>

      {editing && editable && (
        <div contentEditable={false} className="space-y-2 border-b border-border/60 bg-muted/20 p-3">
          <div className="flex flex-wrap items-center gap-1.5">
            {MERMAID_TEMPLATES.map((tpl) => (
              <button
                key={tpl.id}
                type="button"
                onClick={() => {
                  setDraft(tpl.code)
                  updateAttributes({ code: tpl.code })
                }}
                className="rounded-md border border-border/70 bg-background px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:border-primary/40 hover:text-foreground"
              >
                {t(tpl.labelKey)}
              </button>
            ))}
          </div>
          <textarea
            ref={textareaRef}
            value={draft}
            onChange={(e) => {
              setDraft(e.target.value)
              updateAttributes({ code: e.target.value })
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Escape' || ((e.ctrlKey || e.metaKey) && e.key === 'Enter')) {
                e.preventDefault()
                e.stopPropagation()
                commitAndClose()
              }
            }}
            rows={Math.max(4, Math.min(14, draft.split('\n').length + 1))}
            spellCheck={false}
            placeholder="flowchart TD&#10;  A[Start] --> B[End]"
            className="w-full resize-y rounded-lg border border-border bg-background p-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-2 focus:ring-primary/30"
          />
        </div>
      )}

      <div
        contentEditable={false}
        onDoubleClick={() => editable && setEditing(true)}
        className="relative min-h-[72px] overflow-x-auto p-4"
      >
        <div
          ref={sandboxRef}
          className="pointer-events-none fixed -left-[9999px] top-0 opacity-0"
          aria-hidden="true"
        />
        <div
          ref={previewRef}
          className="flex items-center justify-center [&>svg]:h-auto [&>svg]:max-w-full"
        />
        {renderError && (
          <div className="mt-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
            {renderError}
          </div>
        )}
      </div>

      {/* Zoom Lightbox Modal */}
      <Dialog open={zoomOpen} onOpenChange={setZoomOpen}>
        <DialogContent className="max-w-5xl w-[92vw] max-h-[88vh] flex flex-col">
          <DialogHeader className="flex flex-row items-center justify-between pr-8">
            <DialogTitle>{t('cloudDocs.blocks.mermaidTitle')}</DialogTitle>
            {svgMarkup && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1.5 text-xs"
                onClick={() => downloadSvgMarkup(svgMarkup, 'kanri-diagram.svg')}
              >
                <Download className="size-3.5" />
                {t('cloudDocs.blocks.mermaidDownloadSvg')}
              </Button>
            )}
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto rounded-lg border bg-background p-6 flex items-center justify-center">
            {svgMarkup && (
              <div
                className="w-full flex items-center justify-center [&>svg]:max-h-[70vh] [&>svg]:w-auto"
                dangerouslySetInnerHTML={{ __html: svgMarkup }}
              />
            )}
          </div>
        </DialogContent>
      </Dialog>
    </NodeViewWrapper>
  )
}

export const MermaidBlockExtension = Node.create({
  name: 'mermaidBlock',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 140,

  addAttributes() {
    return { code: { default: '' } }
  },

  parseHTML() {
    return [{ tag: 'div[data-mermaid-block]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-mermaid-block': 'true' })]
  },

  markdownTokenName: 'code',

  parseMarkdown(token, helpers) {
    const lang = String((token as { lang?: string }).lang ?? '')
      .trim()
      .toLowerCase()
    if (lang !== 'mermaid') {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    return helpers.createNode('mermaidBlock', {
      code: String((token as { text?: string }).text ?? ''),
    })
  },

  renderMarkdown(node) {
    const code = String(node.attrs?.code ?? '').replace(/\s+$/, '')
    return `\`\`\`mermaid\n${code}\n\`\`\``
  },

  addNodeView() {
    return ReactNodeViewRenderer(MermaidBlockNodeView)
  },
})
