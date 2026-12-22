import { Extension, Node, ReactNodeViewRenderer, mergeAttributes } from '@tiptap/react'
import { CalloutNodeView, type CalloutKind } from './CalloutNodeView'

const GITHUB_CALLOUT_RE = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]+([^\r\n]*))?/i
const CONTAINER_CALLOUT_RE =
  /^:::(note|tip|important|warning|caution|info|danger)(?:[ \t]+([^\r\n]*))?\r?\n([\s\S]*?)\r?\n:::(?:\r?\n|$)/i

function normalizeKind(raw: string): CalloutKind {
  const lower = raw.toLowerCase()
  if (lower === 'info') return 'note'
  if (lower === 'danger') return 'caution'
  if (
    lower === 'note' ||
    lower === 'tip' ||
    lower === 'important' ||
    lower === 'warning' ||
    lower === 'caution'
  ) {
    return lower
  }
  return 'note'
}

export const CalloutExtension = Node.create({
  name: 'callout',
  group: 'block',
  content: 'block+',
  defining: true,
  priority: 130,

  addAttributes() {
    return {
      kind: { default: 'note' },
      title: { default: '' },
      syntax: { default: 'github' }, // 'github' (> [!KIND]) or 'container' (:::kind)
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-callout]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-callout': 'true' }), 0]
  },

  markdownTokenName: 'blockquote',

  parseMarkdown(token, helpers) {
    if (token.type !== 'blockquote') {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    const rawText = typeof token.text === 'string' ? token.text : ''
    const firstLineEnd = rawText.indexOf('\n')
    const firstLine = (firstLineEnd >= 0 ? rawText.slice(0, firstLineEnd) : rawText).trim()
    const match = GITHUB_CALLOUT_RE.exec(firstLine)
    if (!match) {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    const kind = normalizeKind(match[1]!)
    const title = (match[2] ?? '').trim()
    const restMarkdown = firstLineEnd >= 0 ? rawText.slice(firstLineEnd + 1) : ''

    const clonedTokens = (token.tokens ?? []).map((tk) => ({ ...tk }))
    if (clonedTokens.length > 0 && clonedTokens[0]!.type === 'paragraph') {
      const firstPara = clonedTokens[0]!
      const paraText = String(firstPara.text ?? '')
      const stripped = paraText.replace(GITHUB_CALLOUT_RE, '').replace(/^\r?\n/, '')
      if (!stripped.trim()) {
        clonedTokens.shift()
      } else {
        const restLines = stripped.trimStart()
        clonedTokens[0] = {
          ...firstPara,
          text: restLines,
          raw: restLines,
          tokens: [{ type: 'text', raw: restLines, text: restLines }],
        }
      }
    }
    const content = helpers.parseChildren(clonedTokens)
    if (content.length === 0 && restMarkdown.trim()) {
      content.push(
        helpers.createNode('paragraph', {}, [helpers.createTextNode(restMarkdown.trim())]),
      )
    }
    return helpers.createNode(
      'callout',
      { kind, title, syntax: 'github' },
      content.length > 0 ? content : [helpers.createNode('paragraph', {}, [])],
    )
  },

  renderMarkdown(node, helpers) {
    const kind = normalizeKind(String(node.attrs?.kind ?? 'note'))
    const title = String(node.attrs?.title ?? '').trim()
    const syntax = node.attrs?.syntax === 'container' ? 'container' : 'github'
    const inner = helpers.renderChildren(node.content ?? [], '\n\n').trim()

    if (syntax === 'container') {
      const head = title ? `:::${kind} ${title}` : `:::${kind}`
      return `${head}\n${inner}\n:::`
    }

    const header = title ? `> [!${kind.toUpperCase()}] ${title}` : `> [!${kind.toUpperCase()}]`
    if (!inner) return header
    const quotedLines = inner
      .split('\n')
      .map((ln) => (ln.trim() ? `> ${ln}` : '>'))
      .join('\n')
    return `${header}\n${quotedLines}`
  },

  addNodeView() {
    return ReactNodeViewRenderer(CalloutNodeView)
  },
})

export const ContainerCalloutExtension = Extension.create({
  name: 'calloutContainer',
  priority: 155,

  markdownTokenName: 'calloutContainer',

  markdownTokenizer: {
    name: 'calloutContainer',
    level: 'block',
    start(src: string) {
      const m = /^:::(?:note|tip|important|warning|caution|info|danger)/im.exec(src)
      return m ? m.index : -1
    },
    tokenize(src: string, _tokens, lexer) {
      const m = CONTAINER_CALLOUT_RE.exec(src)
      if (!m) return undefined
      const kind = normalizeKind(m[1]!)
      const title = (m[2] ?? '').trim()
      const innerRaw = m[3] ?? ''
      return {
        type: 'calloutContainer',
        raw: m[0],
        kind,
        title,
        tokens: lexer.blockTokens(innerRaw),
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { kind?: string; title?: string; tokens?: typeof token.tokens }
    const content = helpers.parseChildren(t.tokens || [])
    return helpers.createNode(
      'callout',
      {
        kind: normalizeKind(t.kind || 'note'),
        title: t.title || '',
        syntax: 'container',
      },
      content.length > 0 ? content : [helpers.createNode('paragraph', {}, [])],
    )
  },
})
