import { Node, ReactNodeViewRenderer, mergeAttributes } from '@tiptap/react'
import { WikiLinkNodeView } from './WikiLinkNodeView'

export interface WikiLinkOptions {
  onClickWikiLink?: (attrs: {
    target: string
    anchor?: string | null
    alias?: string | null
    pos: number
  }) => void
}

export function formatWikiLinkMarkdown(attrs: {
  target?: string | null
  anchor?: string | null
  alias?: string | null
}): string {
  const target = String(attrs.target ?? '').trim()
  const anchor = attrs.anchor ? String(attrs.anchor).trim() : ''
  const alias = attrs.alias ? String(attrs.alias).trim() : ''
  const base = anchor ? `${target}#${anchor}` : target
  return alias ? `[[${base}|${alias}]]` : `[[${base}]]`
}

export const WikiLinkExtension = Node.create<WikiLinkOptions>({
  name: 'wikiLink',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 120,

  addOptions() {
    return {
      onClickWikiLink: undefined,
    }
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
    return formatWikiLinkMarkdown({
      target: node.attrs?.target,
      anchor: node.attrs?.anchor,
      alias: node.attrs?.alias,
    })
  },

  addNodeView() {
    return ReactNodeViewRenderer(WikiLinkNodeView)
  },
})
