'use client'

import { Node, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import { FileText } from 'lucide-react'

export interface WikiLinkOptions {
  onClickWikiLink?: (attrs: {
    target: string
    anchor?: string | null
    alias?: string | null
    pos: number
  }) => void
}

function WikiLinkNodeView({ node, getPos, extension }: NodeViewProps) {
  const target = String(node.attrs.target ?? '')
  const anchor = node.attrs.anchor ? String(node.attrs.anchor) : null
  const alias = node.attrs.alias ? String(node.attrs.alias) : null
  const label = alias || (anchor ? `${target} › ${anchor}` : target)

  const handleClick = (e: React.MouseEvent) => {
    e.preventDefault()
    e.stopPropagation()
    const pos = typeof getPos === 'function' ? getPos() : undefined
    if (typeof pos === 'number') {
      const opts = extension.options as WikiLinkOptions
      opts.onClickWikiLink?.({ target, anchor, alias, pos })
    }
  }

  return (
    <NodeViewWrapper as="span" className="inline-flex align-baseline">
      <button
        type="button"
        contentEditable={false}
        onClick={handleClick}
        className="mx-0.5 inline-flex items-center gap-1 rounded-md border border-primary/25 bg-primary/10 px-1.5 py-0.5 text-[0.92em] font-medium text-primary transition-colors hover:bg-primary/15"
        title={`[[${target}${anchor ? `#${anchor}` : ''}${alias ? `|${alias}` : ''}]]`}
      >
        <FileText className="size-3 shrink-0 opacity-80" />
        <span>{label}</span>
      </button>
    </NodeViewWrapper>
  )
}

export const WikiLinkExtension = Node.create<WikiLinkOptions>({
  name: 'wikiLink',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 120,

  addOptions() {
    return { onClickWikiLink: undefined }
  },

  addAttributes() {
    return {
      target: { default: '' },
      anchor: { default: null },
      alias: { default: null },
    }
  },

  parseHTML() {
    return [{ tag: 'span[data-wiki-link]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-wiki-link': 'true' })]
  },

  markdownTokenizer: {
    name: 'wikiLink',
    level: 'inline',
    start(src: string) {
      return src.indexOf('[[')
    },
    tokenize(src: string) {
      const m = /^\[\[([^[\]|#\r\n]+)(?:#([^[\]|\r\n]+))?(?:\|([^[\]\r\n]+))?\]\]/.exec(src)
      if (!m) return undefined
      return {
        type: 'wikiLink',
        raw: m[0],
        target: m[1]!.trim(),
        anchor: m[2]?.trim() || null,
        alias: m[3]?.trim() || null,
      }
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('wikiLink', {
      target: (token as { target?: string }).target ?? '',
      anchor: (token as { anchor?: string | null }).anchor ?? null,
      alias: (token as { alias?: string | null }).alias ?? null,
    })
  },

  renderMarkdown(node) {
    const target = String(node.attrs?.target ?? '').trim()
    const anchor = node.attrs?.anchor ? String(node.attrs.anchor).trim() : ''
    const alias = node.attrs?.alias ? String(node.attrs.alias).trim() : ''
    const base = anchor ? `${target}#${anchor}` : target
    return alias ? `[[${base}|${alias}]]` : `[[${base}]]`
  },

  addNodeView() {
    return ReactNodeViewRenderer(WikiLinkNodeView)
  },
})
