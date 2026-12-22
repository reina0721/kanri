import type { Element as HastElement, ElementContent, Root } from 'hast'
import { createElement, type ReactNode } from 'react'
import rehypeParse from 'rehype-parse'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import { unified } from 'unified'
import { visit } from 'unist-util-visit'

const HTML_PREVIEW_SCHEMA = {
  ...defaultSchema,
  tagNames: [
    ...(defaultSchema.tagNames ?? []),
    'article',
    'aside',
    'caption',
    'col',
    'colgroup',
    'details',
    'figcaption',
    'figure',
    'footer',
    'header',
    'main',
    'mark',
    'nav',
    'section',
    'summary',
    'table',
    'tbody',
    'td',
    'tfoot',
    'th',
    'thead',
    'tr',
  ],
  attributes: {
    ...defaultSchema.attributes,
    a: ['href', 'title', 'target', 'rel'],
    img: ['src', 'alt', 'title', 'width', 'height'],
    td: ['colSpan', 'rowSpan', 'align', 'valign'],
    th: ['colSpan', 'rowSpan', 'align', 'valign'],
    '*': ['dir', 'lang'],
  },
  protocols: {
    ...defaultSchema.protocols,
    href: ['http', 'https', 'mailto'],
    src: ['http', 'https', 'data'],
  },
}

const VOID_HTML_TAGS = new Set([
  'area',
  'base',
  'br',
  'col',
  'embed',
  'hr',
  'img',
  'input',
  'link',
  'meta',
  'param',
  'source',
  'track',
  'wbr',
])

const HAST_PROP_TO_REACT: Record<string, string> = {
  className: 'className',
  colSpan: 'colSpan',
  rowSpan: 'rowSpan',
  readOnly: 'readOnly',
  tabIndex: 'tabIndex',
  htmlFor: 'htmlFor',
}

function hastNodeToReact(node: ElementContent, key: string): ReactNode {
  if (node.type === 'text') return node.value
  if (node.type !== 'element') return null
  const props: Record<string, unknown> = { key }
  for (const [k, v] of Object.entries(node.properties ?? {})) {
    if (v === undefined || v === null || k === 'style') continue
    const reactKey = HAST_PROP_TO_REACT[k] ?? k
    props[reactKey] = Array.isArray(v) ? v.join(' ') : v
  }
  if (VOID_HTML_TAGS.has(node.tagName)) {
    return createElement(node.tagName, props)
  }
  const children = (node.children ?? []).map((child, idx) =>
    hastNodeToReact(child, `${key}-${idx}`),
  )
  return createElement(node.tagName, props, ...children)
}

/**
 * Parses and sanitizes arbitrary HTML into inert React nodes without injecting raw HTML or scripts.
 */
export function sanitizeHtmlToReact(rawHtml: string): ReactNode[] {
  const processor = unified()
    .use(rehypeParse, { fragment: false })
    .use(rehypeSanitize, HTML_PREVIEW_SCHEMA)
    .use(() => (tree: Root) => {
      visit(tree, 'element', (node: HastElement) => {
        if (node.tagName === 'a') {
          node.properties = node.properties ?? {}
          node.properties.target = '_blank'
          node.properties.rel = ['noopener', 'noreferrer']
        }
        if (node.tagName === 'img' && node.properties) {
          const src = typeof node.properties.src === 'string' ? node.properties.src.trim() : ''
          if (/^data:/i.test(src) && !/^data:image\/(png|jpeg|jpg|gif|webp);base64,/i.test(src)) {
            delete node.properties.src
          }
        }
      })
    })

  const parsed = processor.parse(rawHtml)
  const sanitizedRoot = processor.runSync(parsed) as Root
  return (sanitizedRoot.children ?? []).map((child, idx) =>
    hastNodeToReact(child as ElementContent, `h-${idx}`),
  )
}

/**
 * Strips executable SVG elements and dangerous attributes/protocols before displaying inline.
 * Never executes scripts or loads foreignObject HTML.
 */
export function sanitizeSvgMarkup(raw: string): string {
  if (typeof DOMParser === 'undefined') {
    return ''
  }
  const parser = new DOMParser()
  const doc = parser.parseFromString(raw, 'image/svg+xml')
  const svg = doc.querySelector('svg')
  if (!svg || doc.querySelector('parsererror')) return ''

  const forbiddenTags = new Set([
    'script',
    'foreignobject',
    'iframe',
    'object',
    'embed',
    'audio',
    'video',
    'link',
    'meta',
    'base',
  ])

  const walk = (el: Element) => {
    const children = Array.from(el.children)
    for (const child of children) {
      if (forbiddenTags.has(child.tagName.toLowerCase())) {
        child.remove()
        continue
      }
      walk(child)
    }
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase()
      const val = attr.value.trim().toLowerCase()
      if (name.startsWith('on')) {
        el.removeAttribute(attr.name)
        continue
      }
      if (
        (name === 'href' || name === 'xlink:href' || name === 'src') &&
        (val.startsWith('javascript:') || val.startsWith('data:text/html') || val.startsWith('vbscript:'))
      ) {
        el.removeAttribute(attr.name)
      }
    }
  }

  walk(svg)
  return new XMLSerializer().serializeToString(svg)
}
