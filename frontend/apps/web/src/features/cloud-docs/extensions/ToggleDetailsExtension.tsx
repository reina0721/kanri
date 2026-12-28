'use client'

import { Node, NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import { ChevronRight, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

function ToggleDetailsNodeView({ node, updateAttributes, deleteNode, editor }: NodeViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const rawSummary = String(node.attrs.summary ?? '')
  const isZh = i18n.language.toLowerCase().startsWith('zh')
  const placeholder = t('cloudDocs.blocks.togglePlaceholder', {
    defaultValue: isZh ? '折叠标题' : 'Toggle heading',
  })
  // Treat legacy default English "Details" as empty so the localized placeholder shines cleanly
  const summary = rawSummary === 'Details' ? '' : rawSummary
  const open = node.attrs.open !== false
  const editable = editor.isEditable

  return (
    <NodeViewWrapper
      className={cn(
        'group/toggle my-3.5 rounded-xl border transition-colors',
        open
          ? 'border-zinc-200/90 bg-zinc-50/60 dark:border-zinc-800 dark:bg-zinc-900/50'
          : 'border-zinc-200/75 bg-zinc-50/40 hover:border-zinc-300/90 hover:bg-zinc-50/80 dark:border-zinc-800/80 dark:bg-zinc-900/35 dark:hover:border-zinc-700',
        'px-3.5 py-2.5',
      )}
      data-testid="cloud-doc-toggle"
    >
      <div contentEditable={false} className="flex items-center gap-2 select-none">
        <button
          type="button"
          onClick={() => updateAttributes({ open: !open })}
          aria-expanded={open}
          aria-label={placeholder}
          className={cn(
            'flex size-6 shrink-0 items-center justify-center rounded-md transition-colors',
            open
              ? 'bg-primary/10 text-primary hover:bg-primary/15'
              : 'text-zinc-500 hover:bg-zinc-200/70 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100',
          )}
        >
          <ChevronRight
            className={cn('size-4 transition-transform duration-200 ease-out', open && 'rotate-90')}
          />
        </button>

        {editable ? (
          <input
            type="text"
            value={summary}
            onChange={(e) => updateAttributes({ summary: e.target.value })}
            placeholder={placeholder}
            className="min-w-0 flex-1 bg-transparent text-[14.5px] font-medium text-foreground placeholder:text-zinc-400 focus:outline-none dark:placeholder:text-zinc-500"
          />
        ) : (
          <button
            type="button"
            onClick={() => updateAttributes({ open: !open })}
            className="min-w-0 flex-1 text-left text-[14.5px] font-medium text-foreground"
          >
            {summary || placeholder}
          </button>
        )}

        {editable && (
          <button
            type="button"
            onClick={() => deleteNode()}
            aria-label={t('cloudDocs.blocks.deleteBlock')}
            className="rounded-md p-1 text-zinc-400 opacity-0 transition-opacity hover:bg-destructive/10 hover:text-destructive group-hover/toggle:opacity-100 group-focus-within/toggle:opacity-100"
          >
            <Trash2 className="size-3.5" />
          </button>
        )}
      </div>

      <div className={cn('mt-2.5 border-l-2 border-zinc-200/90 pl-4 dark:border-zinc-700/80', !open && 'hidden')}>
        <NodeViewContent className="text-[15px] leading-[1.75]" />
      </div>
    </NodeViewWrapper>
  )
}

const DETAILS_BLOCK_RE =
  /^<details(?:\s+open)?>\s*<summary>([\s\S]*?)<\/summary>\s*([\s\S]*?)<\/details>(?:\r?\n|$)/i

export const ToggleDetailsExtension = Node.create({
  name: 'toggleDetails',
  group: 'block',
  content: 'block+',
  defining: true,
  priority: 146,

  addAttributes() {
    return {
      summary: { default: '' },
      open: { default: true },
    }
  },

  parseHTML() {
    return [
      {
        tag: 'details',
        getAttrs: (el) => {
          const dom = el as HTMLElement
          const summaryEl = dom.querySelector('summary')
          return {
            summary: summaryEl?.textContent?.trim() || '',
            open: dom.hasAttribute('open'),
          }
        },
      },
    ]
  },

  renderHTML({ HTMLAttributes }) {
    const { summary, open, ...rest } = HTMLAttributes
    return [
      'details',
      mergeAttributes(rest, open ? { open: '' } : {}),
      ['summary', {}, String(summary || '')],
      ['div', {}, 0],
    ]
  },

  markdownTokenizer: {
    name: 'toggleDetails',
    level: 'block',
    start(src: string) {
      return src.search(/^<details/im)
    },
    tokenize(src: string, _tokens, lexer) {
      const m = DETAILS_BLOCK_RE.exec(src)
      if (!m) return undefined
      return {
        type: 'toggleDetails',
        raw: m[0],
        summary: m[1]!.trim(),
        tokens: lexer.blockTokens(m[2]!.trim()),
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { summary?: string; tokens?: typeof token.tokens }
    const content = helpers.parseChildren(t.tokens || [])
    return helpers.createNode(
      'toggleDetails',
      { summary: t.summary || '', open: true },
      content.length > 0 ? content : [helpers.createNode('paragraph', {}, [])],
    )
  },

  renderMarkdown(node, helpers) {
    const rawSummary = String(node.attrs?.summary ?? '').trim()
    const summary = rawSummary === 'Details' ? '' : rawSummary
    const inner = helpers.renderChildren(node.content ?? [], '\n\n').trim()
    return `<details>\n<summary>${summary}</summary>\n\n${inner}\n\n</details>`
  },

  addNodeView() {
    return ReactNodeViewRenderer(ToggleDetailsNodeView)
  },
})
