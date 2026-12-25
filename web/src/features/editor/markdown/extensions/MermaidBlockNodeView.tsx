import { Button } from '@kanri/design-system/office'
import {
  useMermaidInjector,
  type MermaidRenderError,
} from '@/features/preview/useMermaidInjector'
import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import { Check, Code2, Trash2, Workflow } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

const MERMAID_TEMPLATES: Array<{ id: string; labelKey: string; code: string }> = [
  {
    id: 'flowchart',
    labelKey: 'mermaidCard.tplFlowchart',
    code: 'flowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C[Done]\n  B -->|No| D[Retry]',
  },
  {
    id: 'sequence',
    labelKey: 'mermaidCard.tplSequence',
    code: 'sequenceDiagram\n  participant User\n  participant System\n  User->>System: Request\n  System-->>User: Response',
  },
  {
    id: 'state',
    labelKey: 'mermaidCard.tplState',
    code: 'stateDiagram-v2\n  [*] --> Draft\n  Draft --> Review\n  Review --> Published\n  Published --> [*]',
  },
  {
    id: 'er',
    labelKey: 'mermaidCard.tplEr',
    code: 'erDiagram\n  WORKSPACE ||--o{ DOCUMENT : contains\n  DOCUMENT ||--o{ VERSION : tracks',
  },
]

export function MermaidBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const code = typeof node.attrs.code === 'string' ? node.attrs.code : ''
  const [editing, setEditing] = useState(() => !code.trim())
  const [draftCode, setDraftCode] = useState(code)
  const [renderError, setRenderError] = useState<MermaidRenderError | null>(null)
  const themeMode = useDesignModeStore((s) => s.mode)
  const isDark =
    themeMode === 'dark' ||
    (themeMode === 'system' &&
      typeof document !== 'undefined' &&
      document.documentElement.classList.contains('dark'))
  const mermaidTheme = isDark ? 'dark' : 'default'

  const previewRef = useRef<HTMLDivElement | null>(null)
  const sandboxRef = useRef<HTMLDivElement | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)

  useEffect(() => {
    setDraftCode(code)
  }, [code])

  useEffect(() => {
    if (editing) {
      window.requestAnimationFrame(() => textareaRef.current?.focus())
    }
  }, [editing])

  useMermaidInjector({
    containerRef: previewRef,
    sandboxRef,
    code: editing ? draftCode : code,
    theme: mermaidTheme,
    onError: setRenderError,
  })

  const commitAndClose = () => {
    if (draftCode !== code) {
      updateAttributes({ code: draftCode })
    }
    setEditing(false)
    window.requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper
      className={`group/mermaid relative my-4 rounded-xl border bg-card/60 transition-colors ${
        selected ? 'border-primary/60 ring-2 ring-primary/15' : 'border-border/70'
      }`}
      data-testid="wysiwyg-mermaid-card"
    >
      <div
        contentEditable={false}
        className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 px-3 py-1.5 text-xs select-none"
      >
        <span className="inline-flex items-center gap-1.5 font-medium text-muted-foreground">
          <Workflow className="size-3.5 text-primary" />
          <span>{t('mermaidCard.title')}</span>
        </span>
        <div className="flex items-center gap-1">
          {editing ? (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-6 gap-1 px-2 text-[11px]"
              onClick={commitAndClose}
              data-testid="wysiwyg-mermaid-done-btn"
            >
              <Check className="size-3" />
              <span>{t('mermaidCard.done')}</span>
            </Button>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
              onClick={() => setEditing(true)}
              data-testid="wysiwyg-mermaid-edit-btn"
            >
              <Code2 className="size-3" />
              <span>{t('mermaidCard.editSource')}</span>
            </Button>
          )}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-6 w-6 text-muted-foreground hover:text-destructive"
            onClick={() => deleteNode()}
            aria-label={t('blockHandle.delete')}
          >
            <Trash2 className="size-3" />
          </Button>
        </div>
      </div>

      {editing && (
        <div contentEditable={false} className="space-y-2 border-b border-border/60 bg-muted/20 p-3">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[11px] text-muted-foreground">{t('mermaidCard.templates')}:</span>
            {MERMAID_TEMPLATES.map((tpl) => (
              <button
                key={tpl.id}
                type="button"
                onClick={() => {
                  setDraftCode(tpl.code)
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
            value={draftCode}
            onChange={(e) => {
              setDraftCode(e.target.value)
              updateAttributes({ code: e.target.value })
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Escape') {
                e.preventDefault()
                e.stopPropagation()
                commitAndClose()
              } else if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                e.preventDefault()
                commitAndClose()
              }
            }}
            rows={Math.max(4, Math.min(14, draftCode.split('\n').length + 1))}
            spellCheck={false}
            placeholder="flowchart TD&#10;  A[Start] --> B[End]"
            className="w-full resize-y rounded-lg border border-border bg-background p-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-2 focus:ring-primary/30"
            data-testid="wysiwyg-mermaid-textarea"
          />
        </div>
      )}

      <div
        contentEditable={false}
        onDoubleClick={() => setEditing(true)}
        className="relative min-h-[72px] cursor-pointer overflow-x-auto p-4"
        title={editing ? undefined : t('mermaidCard.doubleClickToEdit')}
      >
        <div ref={sandboxRef} className="pointer-events-none fixed -left-[9999px] top-0 opacity-0" aria-hidden="true" />
        <div
          ref={previewRef}
          className="flex items-center justify-center [&>svg]:max-w-full [&>svg]:h-auto"
          data-testid="wysiwyg-mermaid-preview"
        />
        {renderError && (
          <div className="mt-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
            {renderError.message}
          </div>
        )}
      </div>
    </NodeViewWrapper>
  )
}
