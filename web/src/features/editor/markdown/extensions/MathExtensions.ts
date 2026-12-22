import { Node, ReactNodeViewRenderer, mergeAttributes } from '@tiptap/react'
import { BlockMathNodeView, InlineMathNodeView } from './MathNodeViews'

export const BlockMathExtension = Node.create({
  name: 'blockMath',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 135,

  addAttributes() {
    return {
      latex: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-block-math]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-block-math': 'true' })]
  },

  markdownTokenizer: {
    name: 'blockMath',
    level: 'block',
    start(src: string) {
      return src.indexOf('$$')
    },
    tokenize(src: string) {
      const m = /^\$\$(?:[ \t]*\r?\n)?([\s\S]*?)(?:\r?\n)?\$\$(?:[ \t]*(?:\r?\n|$))/.exec(src)
      if (!m) return undefined
      return {
        type: 'blockMath',
        raw: m[0],
        latex: m[1]!.trim(),
      }
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('blockMath', {
      latex: String((token as { latex?: string }).latex ?? ''),
    })
  },

  renderMarkdown(node) {
    const latex = String(node.attrs?.latex ?? '').trim()
    return `$$\n${latex}\n$$`
  },

  addNodeView() {
    return ReactNodeViewRenderer(BlockMathNodeView)
  },
})

export const InlineMathExtension = Node.create({
  name: 'inlineMath',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 130,

  addAttributes() {
    return {
      latex: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'span[data-inline-math]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-inline-math': 'true' })]
  },

  markdownTokenizer: {
    name: 'inlineMath',
    level: 'inline',
    start(src: string) {
      return src.indexOf('$')
    },
    tokenize(src: string) {
      if (src.startsWith('$$')) return undefined
      // Require non-space immediately inside $...$, no newlines, and avoid plain currency like "$100"
      const m = /^\$(?!\s)([^$\r\n]+?)(?<!\s)\$/.exec(src)
      if (!m) return undefined
      const inner = m[1]!
      // Guard against currency ranges such as "$10 to $20"
      if (/^\d[\d,.\s]*(?:to|and|-|–|—)\s*$/i.test(inner)) return undefined
      return {
        type: 'inlineMath',
        raw: m[0],
        latex: inner,
      }
    },
  },

  parseMarkdown(token, helpers) {
    return helpers.createNode('inlineMath', {
      latex: String((token as { latex?: string }).latex ?? ''),
    })
  },

  renderMarkdown(node) {
    const latex = String(node.attrs?.latex ?? '').trim()
    return `$${latex}$`
  },

  addNodeView() {
    return ReactNodeViewRenderer(InlineMathNodeView)
  },
})
