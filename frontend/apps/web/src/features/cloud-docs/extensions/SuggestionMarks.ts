import { Mark, Node, mergeAttributes } from '@tiptap/react'

export interface SuggestionMarkAttrs {
  suggestionId: string
  author: string
  timestamp: string
}

export const SuggestionInsertMark = Mark.create({
  name: 'suggestionInsert',
  excludes: 'suggestionDelete',
  inclusive: false,

  addAttributes() {
    return {
      suggestionId: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-id') || '',
        renderHTML: (attrs) => ({
          'data-suggestion-id': String(attrs.suggestionId || 'draft'),
        }),
      },
      author: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-author') || '',
        renderHTML: (attrs) =>
          attrs.author ? { 'data-suggestion-author': String(attrs.author) } : {},
      },
      timestamp: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-timestamp') || '',
        renderHTML: (attrs) =>
          attrs.timestamp ? { 'data-suggestion-timestamp': String(attrs.timestamp) } : {},
      },
    }
  },

  parseHTML() {
    return [{ tag: 'ins[data-suggestion-id]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'ins',
      mergeAttributes(HTMLAttributes, {
        'data-suggestion-type': 'insert',
        class:
          'kanri-suggestion-insert rounded-xs bg-emerald-500/18 text-emerald-900 dark:text-emerald-200 underline decoration-emerald-500/70 decoration-2 underline-offset-2 px-0.5',
      }),
      0,
    ]
  },
})

export const SuggestionDeleteMark = Mark.create({
  name: 'suggestionDelete',
  excludes: 'suggestionInsert',
  inclusive: false,

  addAttributes() {
    return {
      suggestionId: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-id') || '',
        renderHTML: (attrs) => ({
          'data-suggestion-id': String(attrs.suggestionId || 'draft'),
        }),
      },
      author: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-author') || '',
        renderHTML: (attrs) =>
          attrs.author ? { 'data-suggestion-author': String(attrs.author) } : {},
      },
      timestamp: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-suggestion-timestamp') || '',
        renderHTML: (attrs) =>
          attrs.timestamp ? { 'data-suggestion-timestamp': String(attrs.timestamp) } : {},
      },
    }
  },

  parseHTML() {
    return [{ tag: 'del[data-suggestion-id]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'del',
      mergeAttributes(HTMLAttributes, {
        'data-suggestion-type': 'delete',
        class:
          'kanri-suggestion-delete rounded-xs bg-rose-500/16 text-rose-800 dark:text-rose-200 line-through decoration-rose-500/80 px-0.5',
      }),
      0,
    ]
  },
})

const FOOTNOTE_DEF_RE = /^\[\^([^\]\s]+)\]:[ \t]*([\s\S]*?)(?=\r?\n\r?\n|\r?\n\[\^|$)/
const LINK_REF_DEF_RE =
  /^\[([^\]^][^\]]*)\]:[ \t]*\S+(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*(?:\r?\n|$)/

export const RawMarkdownBlockExtension = Node.create({
  name: 'rawMarkdownBlock',
  group: 'block',
  atom: true,
  selectable: true,
  priority: 144,

  addAttributes() {
    return {
      raw: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-raw-markdown]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-raw-markdown': 'true',
        class:
          'my-2 rounded-lg border border-dashed border-border/70 bg-muted/20 px-3 py-1.5 font-mono text-xs text-muted-foreground',
      }),
      String(HTMLAttributes.raw ?? ''),
    ]
  },

  markdownTokenizer: {
    name: 'rawMarkdownBlock',
    level: 'block',
    start(src: string) {
      const a = src.search(/^\[\^/m)
      const b = src.search(/^\[[^\]^\r\n]+\]:/m)
      const candidates = [a, b].filter((i) => i >= 0)
      return candidates.length > 0 ? Math.min(...candidates) : -1
    },
    tokenize(src: string) {
      const f = FOOTNOTE_DEF_RE.exec(src)
      if (f) return { type: 'rawMarkdownBlock', raw: f[0] }
      const l = LINK_REF_DEF_RE.exec(src)
      if (l) return { type: 'rawMarkdownBlock', raw: l[0] }
      return undefined
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('rawMarkdownBlock', {
      raw: String(token.raw ?? '').trimEnd(),
    })
  },

  renderMarkdown(node) {
    return String(node.attrs?.raw ?? '').trimEnd()
  },
})
