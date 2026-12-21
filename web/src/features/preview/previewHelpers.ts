import { PDF_EXTENSIONS } from '@/lib/config'
import i18next from '@/lib/i18n'
import { parseKanriNodeUri } from '@/lib/nodeUri'
import type { UrlTransform } from 'react-markdown'
import { Children, ReactElement, ReactNode, cloneElement, isValidElement } from 'react'
import { defaultUrlTransform, type ExtraProps } from 'react-markdown'

// Helpers used by MarkdownPreview's renderers.

export const CLOBBER_PREFIX = ''
export const FOOTNOTE_TARGET_PREFIX = '#user-content-fn'
export const WIKILINK_PROTOCOLS = [
  'wikilink-notfound:',
  'wikilink-ambiguous:',
] as const

export type MarkdownNodeProp = ExtraProps

export type SemanticAlertKind =
  | 'info'
  | 'success'
  | 'warning'
  | 'error'
  | 'note'
  | 'tip'
  | 'important'
  | 'caution'

export type ShoutoutConfig = {
  kind: string
  customTitle?: string
  inlineRemainder?: ReactNode[]
}

const SHOUTOUT_FIRST_LINE_RE = /^\[!(?<kind>[A-Z][A-Z0-9_-]*)\](?:[ \t]+(?<title>[^\r\n]+))?(?:\r?\n|$)/

function getTextContent(node: ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') {
    return String(node)
  }

  if (Array.isArray(node)) {
    return node.map(getTextContent).join('')
  }

  if (isValidElement<{ children?: ReactNode }>(node)) {
    return getTextContent(node.props.children)
  }

  return ''
}

export function getShoutoutConfig(children: ReactNode): ShoutoutConfig | null {
  const childArray = Children.toArray(children)
  const firstChild = childArray.find(
    (child) => typeof child !== 'string' || child.trim() !== '',
  )

  if (!isValidElement<{ children?: ReactNode }>(firstChild)) {
    return null
  }

  if (firstChild.type !== 'p') {
    return null
  }

  // Case 1: entire first paragraph is `[!KIND]` or `[!KIND] Custom Title` (single line)
  const fullText = getTextContent(firstChild.props.children).trim()
  if (!fullText.includes('\n')) {
    const exactMatch = fullText.match(/^\[!(?<kind>[A-Z][A-Z0-9_-]*)\](?:[ \t]+(?<title>.+))?$/)
    if (exactMatch?.groups?.kind) {
      return {
        kind: exactMatch.groups.kind.toLowerCase(),
        customTitle: exactMatch.groups.title?.trim() || undefined,
      }
    }
  }

  // Case 2: GitHub callout single-paragraph form `> [!NOTE] Optional Title\n> body text`
  const pChildren = Children.toArray(firstChild.props.children)
  const firstInline = pChildren[0]
  if (typeof firstInline !== 'string') {
    return null
  }
  const leadingMatch = firstInline.trimStart().match(SHOUTOUT_FIRST_LINE_RE)
  if (!leadingMatch?.groups?.kind) {
    return null
  }
  const strippedFirst = firstInline
    .trimStart()
    .slice(leadingMatch[0].length)
    .replace(/^\r?\n/, '')
  const restInline = pChildren.slice(1)
  // Skip a leading <br /> directly after `[!NOTE]`
  const cleanedRest =
    !strippedFirst &&
    restInline.length > 0 &&
    isValidElement(restInline[0]) &&
    restInline[0].type === 'br'
      ? restInline.slice(1)
      : restInline
  const remainder: ReactNode[] = []
  if (strippedFirst) remainder.push(strippedFirst)
  remainder.push(...cleanedRest)

  return {
    kind: leadingMatch.groups.kind.toLowerCase(),
    customTitle: leadingMatch.groups.title?.trim() || undefined,
    inlineRemainder: remainder.length > 0 ? remainder : undefined,
  }
}

export function stripShoutoutMarkerFromChildren(
  children: ReactNode,
  config: ShoutoutConfig,
): ReactNode[] {
  const childArray = Children.toArray(children)
  const markerIndex = childArray.findIndex(
    (child) => isValidElement(child) && child.type === 'p',
  )
  const afterMarker = (
    markerIndex >= 0 ? childArray.slice(markerIndex + 1) : []
  ).filter((child) => typeof child !== 'string' || child.trim() !== '')

  if (config.inlineRemainder && config.inlineRemainder.length > 0 && markerIndex >= 0) {
    const firstP = childArray[markerIndex]
    if (isValidElement<{ children?: ReactNode }>(firstP)) {
      const rebuiltFirst = cloneElement(firstP, { key: 'callout-lead' }, config.inlineRemainder)
      return [rebuiltFirst, ...afterMarker]
    }
  }
  return afterMarker
}

function getAlertLabel(kind: SemanticAlertKind) {
  const fallbacks: Record<SemanticAlertKind, string> = {
    note: 'Note',
    tip: 'Tip',
    important: 'Important',
    caution: 'Caution',
    info: 'Info',
    success: 'Success',
    warning: 'Warning',
    error: 'Error',
  }
  return i18next.t(`callout.${kind}`, {
    ns: 'viewer',
    defaultValue: fallbacks[kind],
  })
}

export function getSemanticShoutoutTitle(kind: string) {
  if (
    kind === 'info' ||
    kind === 'success' ||
    kind === 'warning' ||
    kind === 'error' ||
    kind === 'note' ||
    kind === 'tip' ||
    kind === 'important' ||
    kind === 'caution'
  ) {
    return getAlertLabel(kind)
  }

  return null
}

export function isPdfSrc(src?: string) {
  if (!src) return false
  const withoutQuery = src.split(/[?#]/)[0]
  const ext = withoutQuery.split('.').pop()?.toLowerCase()
  return !!ext && PDF_EXTENSIONS.includes(ext)
}

export function normalizeFootnoteHref(href?: string) {
  if (!href?.startsWith(FOOTNOTE_TARGET_PREFIX)) {
    return href
  }

  const stripped = href.slice('#user-content-'.length)
  return `#${CLOBBER_PREFIX}${stripped}`
}

export const transformMarkdownUrl: UrlTransform = (url, key, node) => {
  if ((node.tagName === 'a' && key === 'href') || (node.tagName === 'img' && key === 'src')) {
    if (parseKanriNodeUri(url)) return url
  }
  if (WIKILINK_PROTOCOLS.some((protocol) => url.startsWith(protocol))) {
    return url
  }

  return defaultUrlTransform(url)
}

export function isPlainListParagraph(
  child: ReactNode,
): child is ReactElement<{ children?: ReactNode; 'data-line'?: string }> {
  if (
    !isValidElement<{ children?: ReactNode; 'data-line'?: string }>(child) ||
    child.type !== 'p'
  ) {
    return false
  }

  const propKeys = Object.keys(child.props)
  return propKeys.every((key) => key === 'children' || key === 'data-line')
}

export function findScrollParent(el: HTMLElement | null): HTMLElement | null {
  let node: HTMLElement | null = el?.parentElement ?? null
  while (node) {
    const { overflow, overflowY } = getComputedStyle(node)
    if (/auto|scroll/.test(overflow + overflowY)) return node
    node = node.parentElement
  }
  return null
}
