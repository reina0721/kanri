'use client'

import { createElement, type ReactNode } from 'react'

const ALLOWED_HTML_TAGS = new Set([
  'a', 'abbr', 'article', 'aside', 'b', 'blockquote', 'br', 'caption', 'cite',
  'code', 'col', 'colgroup', 'dd', 'del', 'details', 'dfn', 'div', 'dl', 'dt',
  'em', 'figcaption', 'figure', 'footer', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'header', 'hr', 'i', 'img', 'ins', 'kbd', 'li', 'main', 'mark', 'nav', 'ol',
  'p', 'pre', 'q', 's', 'samp', 'section', 'small', 'span', 'strong', 'sub',
  'summary', 'sup', 'table', 'tbody', 'td', 'tfoot', 'th', 'thead', 'time',
  'tr', 'u', 'ul', 'var', 'wbr',
])

const DROP_SUBTREE_TAGS = new Set([
  'script', 'style', 'iframe', 'object', 'embed', 'applet', 'form', 'input',
  'button', 'select', 'textarea', 'noscript', 'template', 'head', 'meta',
  'link', 'base', 'title', 'svg', 'math',
])

const VOID_HTML_TAGS = new Set([
  'area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link',
  'meta', 'param', 'source', 'track', 'wbr',
])

const ALLOWED_ATTRS_BY_TAG: Record<string, Set<string>> = {
  '*': new Set(['dir', 'lang', 'title']),
  a: new Set(['href', 'title']),
  img: new Set(['src', 'alt', 'title', 'width', 'height']),
  td: new Set(['colspan', 'rowspan', 'align', 'valign']),
  th: new Set(['colspan', 'rowspan', 'align', 'valign', 'scope']),
  col: new Set(['span']),
  colgroup: new Set(['span']),
  ol: new Set(['start']),
  details: new Set(['open']),
  time: new Set(['datetime']),
}

const ATTR_TO_REACT: Record<string, string> = {
  colspan: 'colSpan',
  rowspan: 'rowSpan',
  datetime: 'dateTime',
}

export interface SanitizeHtmlOptions {
  allowRemoteImages?: boolean
  cidMap?: Map<string, string>
}

export interface SanitizeHtmlResult {
  nodes: ReactNode[]
  blockedRemoteImages: number
}

function isSafeHref(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  if (trimmed.startsWith('#')) return true
  try {
    const parsed = new URL(trimmed, 'https://kanri.invalid')
    return (
      parsed.protocol === 'http:' ||
      parsed.protocol === 'https:' ||
      parsed.protocol === 'mailto:'
    )
  } catch {
    return false
  }
}

/**
 * Parses arbitrary HTML via browser DOMParser (inert detached document: zero script execution,
 * zero network fetch during parse) and projects only allowlisted elements & attributes into
 * immutable React elements — never uses dangerouslySetInnerHTML.
 */
export function sanitizeHtmlToReact(
  rawHtml: string,
  options: SanitizeHtmlOptions = {},
): SanitizeHtmlResult {
  if (typeof DOMParser === 'undefined') {
    return { nodes: [], blockedRemoteImages: 0 }
  }
  const allowRemoteImages = options.allowRemoteImages ?? false
  const cidMap = options.cidMap
  let blockedRemoteImages = 0

  const doc = new DOMParser().parseFromString(rawHtml, 'text/html')

  const convertNode = (node: Node, key: string): ReactNode => {
    if (node.nodeType === Node.TEXT_NODE) {
      return node.textContent ?? ''
    }
    if (node.nodeType !== Node.ELEMENT_NODE) {
      return null
    }

    const el = node as HTMLElement
    const tag = el.tagName.toLowerCase()
    if (DROP_SUBTREE_TAGS.has(tag)) {
      return null
    }

    const children = Array.from(el.childNodes)
      .map((child, idx) => convertNode(child, `${key}-${idx}`))
      .filter((c) => c !== null && c !== '')

    if (!ALLOWED_HTML_TAGS.has(tag)) {
      // Unwrap unknown non-dangerous container tags while preserving inner safe content
      return children.length > 0 ? createElement('span', { key }, ...children) : null
    }

    const props: Record<string, unknown> = { key }
    const globalAllowed = ALLOWED_ATTRS_BY_TAG['*']!
    const tagAllowed = ALLOWED_ATTRS_BY_TAG[tag]

    for (const attr of Array.from(el.attributes)) {
      const lowerName = attr.name.toLowerCase()
      if (lowerName.startsWith('on') || lowerName === 'style' || lowerName === 'class') {
        continue
      }
      if (!globalAllowed.has(lowerName) && !tagAllowed?.has(lowerName)) {
        continue
      }
      const val = attr.value.trim()
      if (tag === 'a' && lowerName === 'href') {
        if (!isSafeHref(val)) continue
        props.href = val
        if (!val.startsWith('#')) {
          props.target = '_blank'
          props.rel = 'noopener noreferrer'
        }
        continue
      }
      if (tag === 'img' && lowerName === 'src') {
        if (!val) continue
        if (/^cid:/i.test(val)) {
          const cidKey = val.slice(4).replace(/^<|>$/g, '').toLowerCase()
          const resolved = cidMap?.get(cidKey)
          if (resolved) props.src = resolved
          continue
        }
        if (/^data:/i.test(val)) {
          if (/^data:image\/(png|jpeg|jpg|gif|webp);base64,/i.test(val)) {
            props.src = val
          }
          continue
        }
        if (/^blob:/i.test(val)) {
          props.src = val
          continue
        }
        if (/^https?:\/\//i.test(val)) {
          if (allowRemoteImages) {
            props.src = val
            props.referrerPolicy = 'no-referrer'
          } else {
            blockedRemoteImages += 1
            props['data-blocked-remote-src'] = 'true'
          }
          continue
        }
        continue
      }

      const reactKey = ATTR_TO_REACT[lowerName] ?? lowerName
      if (reactKey === 'colSpan' || reactKey === 'rowSpan' || reactKey === 'start') {
        const num = Number.parseInt(val, 10)
        if (Number.isFinite(num) && num > 0) props[reactKey] = num
      } else if (reactKey === 'open') {
        props.open = true
      } else {
        props[reactKey] = val
      }
    }

    if (tag === 'img' && !props.src) {
      if (props['data-blocked-remote-src']) {
        return createElement(
          'span',
          {
            key,
            className:
              'inline-flex items-center rounded border border-dashed border-border bg-muted/50 px-1.5 py-0.5 text-[11px] text-muted-foreground',
          },
          String(props.alt || 'image'),
        )
      }
      return null
    }

    if (VOID_HTML_TAGS.has(tag)) {
      return createElement(tag, props)
    }

    return createElement(tag, props, ...children)
  }

  const nodes = Array.from(doc.body.childNodes)
    .map((child, idx) => convertNode(child, `s-${idx}`))
    .filter((n) => n !== null && n !== '')

  return { nodes, blockedRemoteImages }
}

/**
 * Strips executable SVG elements, foreignObject HTML, event handlers, and unsafe protocols,
 * returning an inert SVG data URI suitable for rendering strictly via <img>.
 */
export function sanitizeSvgToDataUri(raw: string): string | null {
  if (typeof DOMParser === 'undefined' || typeof XMLSerializer === 'undefined') {
    return null
  }
  const parser = new DOMParser()
  const doc = parser.parseFromString(raw, 'image/svg+xml')
  const svg = doc.querySelector('svg')
  if (!svg || doc.querySelector('parsererror')) return null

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
    for (const child of Array.from(el.children)) {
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
        (val.startsWith('javascript:') ||
          val.startsWith('data:text/html') ||
          val.startsWith('vbscript:'))
      ) {
        el.removeAttribute(attr.name)
      }
    }
  }

  walk(svg)
  const serialized = new XMLSerializer().serializeToString(svg)
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(serialized)}`
}
