import { Node, ReactNodeViewRenderer, mergeAttributes } from '@tiptap/react'
import { MermaidBlockNodeView } from './MermaidBlockNodeView'

export const MermaidBlockExtension = Node.create({
  name: 'mermaidBlock',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 140,

  addAttributes() {
    return {
      code: { default: '' },
    }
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
