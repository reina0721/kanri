import { Button } from '@kanri/design-system/office'
import { NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import { Check, Code2, ShieldCheck, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

export function RawBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  selected,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const raw = typeof node.attrs.raw === 'string' ? node.attrs.raw : ''
  const kind = typeof node.attrs.kind === 'string' ? node.attrs.kind : 'html'
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(raw)

  const summary = raw.trim().split('\n')[0]?.slice(0, 72) || ''

  const commit = () => {
    updateAttributes({ raw: draft })
    setEditing(false)
    window.requestAnimationFrame(() => editor.commands.focus())
  }

  return (
    <NodeViewWrapper
      className={`my-3 rounded-xl border bg-muted/25 transition-colors ${
        selected ? 'border-primary/60 ring-2 ring-primary/15' : 'border-border/70'
      }`}
      data-testid="wysiwyg-raw-block-card"
    >
      <div
        contentEditable={false}
        className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs select-none"
      >
        <div className="flex min-w-0 items-center gap-2">
          <ShieldCheck className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
          <span className="shrink-0 font-medium text-foreground">
            {t('rawPreserved.blockLabel')}
          </span>
          <span className="shrink-0 rounded bg-background/80 px-1.5 py-0.5 font-mono text-[10px] uppercase text-muted-foreground border border-border/60">
            {kind}
          </span>
          {!editing && summary && (
            <span className="truncate font-mono text-[11px] text-muted-foreground">
              {summary}
            </span>
          )}
        </div>
        <div className="flex items-center gap-1">
          {editing ? (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-6 gap-1 px-2 text-[11px]"
              onClick={commit}
            >
              <Check className="size-3" />
              <span>{t('rawPreserved.done')}</span>
            </Button>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 gap-1 px-2 text-[11px] text-muted-foreground hover:text-foreground"
              onClick={() => {
                setDraft(raw)
                setEditing(true)
              }}
            >
              <Code2 className="size-3" />
              <span>{t('rawPreserved.inspect')}</span>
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
        <div contentEditable={false} className="border-t border-border/60 p-3">
          <textarea
            value={draft}
            onChange={(e) => {
              setDraft(e.target.value)
              updateAttributes({ raw: e.target.value })
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Escape') {
                e.preventDefault()
                commit()
              }
            }}
            rows={Math.max(3, Math.min(12, draft.split('\n').length + 1))}
            spellCheck={false}
            className="w-full resize-y rounded-lg border border-border bg-background p-2 font-mono text-xs text-foreground focus:outline-none focus:ring-2 focus:ring-primary/30"
          />
        </div>
      )}
    </NodeViewWrapper>
  )
}

export function RawInlineNodeView({ node }: NodeViewProps) {
  const raw = typeof node.attrs.raw === 'string' ? node.attrs.raw : ''
  return (
    <NodeViewWrapper as="span" className="inline-flex align-baseline">
      <span
        contentEditable={false}
        className="mx-0.5 inline-flex items-center rounded border border-border/70 bg-muted/50 px-1 py-0.2 font-mono text-[0.82em] text-muted-foreground"
        data-testid="wysiwyg-raw-inline-chip"
        title={raw}
      >
        {raw}
      </span>
    </NodeViewWrapper>
  )
}
