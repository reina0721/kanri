import Image from '@tiptap/extension-image'
import { ReactNodeViewRenderer } from '@tiptap/react'
import { KanriImageNodeView } from './KanriImageNodeView'

const SIZED_IMAGE_RE =
  /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)(?:\{width=([0-9]+(?:%|px)?)\})?/

export const KanriImageExtension = Image.extend({
  name: 'image',
  priority: 130,

  addAttributes() {
    return {
      ...this.parent?.(),
      width: {
        default: null,
      },
    }
  },

  markdownTokenizer: {
    name: 'image',
    level: 'inline',
    start(src: string) {
      return src.indexOf('![')
    },
    tokenize(src: string) {
      const m = SIZED_IMAGE_RE.exec(src)
      if (!m) return undefined
      return {
        type: 'image',
        raw: m[0],
        text: m[1] ?? '',
        href: m[2] ?? '',
        title: m[3] ?? null,
        width: m[4] ?? null,
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { href?: string; text?: string; title?: string | null; width?: string | null }
    return helpers.createNode('image', {
      src: t.href ?? '',
      alt: t.text ?? '',
      title: t.title ?? null,
      width: t.width ?? null,
    })
  },

  renderMarkdown(node) {
    const src = String(node.attrs?.src ?? '')
    const alt = String(node.attrs?.alt ?? '')
    const title = String(node.attrs?.title ?? '').replace(/["\\]/g, '\\$&')
    const width = node.attrs?.width ? String(node.attrs.width).trim() : ''
    const core = title ? `![${alt}](${src} "${title}")` : `![${alt}](${src})`
    return width ? `${core}{width=${width}}` : core
  },

  addNodeView() {
    return ReactNodeViewRenderer(KanriImageNodeView)
  },
})
