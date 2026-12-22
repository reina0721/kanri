import { Extension, Node, ReactNodeViewRenderer, mergeAttributes } from '@tiptap/react'
import { RawBlockNodeView, RawInlineNodeView } from './RawBlockNodeView'

const FOOTNOTE_DEF_RE = /^\[\^([^\]\s]+)\]:[ \t]*([\s\S]*?)(?=\r?\n\r?\n|\r?\n\[\^|$)/
const LINK_REF_DEF_RE = /^\[([^\]^][^\]]*)\]:[ \t]*\S+(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*(?:\r?\n|$)/
const CUSTOM_CONTAINER_RE = /^:::(?!note\b|tip\b|important\b|warning\b|caution\b|info\b|danger\b)([a-zA-Z0-9_-]+)[^\r\n]*\r?\n[\s\S]*?\r?\n:::(?:\r?\n|$)/i
const FOOTNOTE_REF_RE = /^\[\^([^\]\s]+)\]/
const INLINE_HTML_PRESERVE_RE =
  /^(?:<!--[\s\S]*?-->|<(kbd|sub|sup|abbr|details|summary|span|u|ins|del|br)\b[^>]*>(?:[\s\S]*?<\/\1>)?|<br\s*\/?>)/i

/**
 * Protects unsupported block-level native syntax (raw HTML blocks like <details>,
 * HTML comments, complex HTML tables, footnote definitions, link reference defs,
 * custom :::collapsible containers) so round-trip serialization never silently strips them.
 */
export const RawMarkdownBlockExtension = Node.create({
  name: 'rawMarkdownBlock',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 145,

  addAttributes() {
    return {
      raw: { default: '' },
      kind: { default: 'html' },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-raw-markdown-block]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-raw-markdown-block': 'true' })]
  },

  markdownTokenName: 'html',

  parseMarkdown(token, helpers) {
    const raw = String(token.raw ?? '').trimEnd()
    if (!raw) {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    const isBlock = (token as { block?: boolean }).block !== false
    if (!isBlock) {
      return helpers.createNode('rawInlineToken', { raw })
    }
    return helpers.createNode('rawMarkdownBlock', {
      raw,
      kind: raw.startsWith('<!--') ? 'comment' : 'html',
    })
  },

  renderMarkdown(node) {
    return String(node.attrs?.raw ?? '').trimEnd()
  },

  addNodeView() {
    return ReactNodeViewRenderer(RawBlockNodeView)
  },
})

export const RawSpecialBlockExtension = Extension.create({
  name: 'rawSpecialBlock',
  priority: 148,
  markdownTokenName: 'rawSpecialBlock',

  markdownTokenizer: {
    name: 'rawSpecialBlock',
    level: 'block',
    start(src: string) {
      const idxFoot = src.search(/^\[\^/m)
      const idxCont = src.search(/^:::/m)
      const idxDef = src.search(/^\[[^\]^\r\n]+\]:/m)
      const candidates = [idxFoot, idxCont, idxDef].filter((i) => i >= 0)
      return candidates.length > 0 ? Math.min(...candidates) : -1
    },
    tokenize(src: string) {
      const foot = FOOTNOTE_DEF_RE.exec(src)
      if (foot) {
        return {
          type: 'rawSpecialBlock',
          raw: foot[0],
          kind: 'footnote',
        }
      }
      const cont = CUSTOM_CONTAINER_RE.exec(src)
      if (cont) {
        return {
          type: 'rawSpecialBlock',
          raw: cont[0],
          kind: cont[1] || 'container',
        }
      }
      const refDef = LINK_REF_DEF_RE.exec(src)
      if (refDef) {
        return {
          type: 'rawSpecialBlock',
          raw: refDef[0],
          kind: 'link-ref',
        }
      }
      return undefined
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { raw?: string; kind?: string }
    return helpers.createNode('rawMarkdownBlock', {
      raw: String(t.raw ?? '').trimEnd(),
      kind: t.kind || 'raw',
    })
  },
})

export const RawInlineTokenExtension = Node.create({
  name: 'rawInlineToken',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 145,

  addAttributes() {
    return {
      raw: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'span[data-raw-inline]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-raw-inline': 'true' })]
  },

  markdownTokenizer: {
    name: 'rawInlineToken',
    level: 'inline',
    start(src: string) {
      const a = src.indexOf('[^')
      const b = src.indexOf('<')
      const candidates = [a, b].filter((i) => i >= 0)
      return candidates.length > 0 ? Math.min(...candidates) : -1
    },
    tokenize(src: string) {
      const fn = FOOTNOTE_REF_RE.exec(src)
      if (fn) {
        return { type: 'rawInlineToken', raw: fn[0] }
      }
      const html = INLINE_HTML_PRESERVE_RE.exec(src)
      if (html) {
        return { type: 'rawInlineToken', raw: html[0] }
      }
      return undefined
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('rawInlineToken', {
      raw: String(token.raw ?? ''),
    })
  },

  renderMarkdown(node) {
    return String(node.attrs?.raw ?? '')
  },

  addNodeView() {
    return ReactNodeViewRenderer(RawInlineNodeView)
  },
})
