/**
 * Lossless protected-tag Markdown serializer/parser for Cloud Docs.
 * Standard Markdown stays clean; beyond-Markdown interactive blocks (columns,
 * suite embeds, polls, synced blocks) wrap in deterministic <kanri-*> containers.
 */
export interface ProtectedBlockTag {
  tag: 'kanri-columns' | 'kanri-embed' | 'kanri-poll' | 'kanri-synced'
  attrs: Record<string, string>
  innerMarkdown?: string
}

export function serializeProtectedBlock(block: ProtectedBlockTag): string {
  const attrPairs = Object.entries(block.attrs)
    .map(([k, v]) => `${k}="${v.replaceAll('"', '&quot;')}"`)
    .join(' ')
  if (!block.innerMarkdown) {
    return `<${block.tag}${attrPairs ? ' ' + attrPairs : ''} />`
  }
  return `<${block.tag}${attrPairs ? ' ' + attrPairs : ''}>\n${block.innerMarkdown}\n</${block.tag}>`
}

export function parseProtectedBlocks(markdown: string): ProtectedBlockTag[] {
  const found: ProtectedBlockTag[] = []
  const selfClosing = /<(kanri-(?:columns|embed|poll|synced))\b([^>]*)\/>/g
  const paired = /<(kanri-(?:columns|embed|poll|synced))\b([^>]*)>([\s\S]*?)<\/\1>/g

  const parseAttrs = (raw: string): Record<string, string> => {
    const attrs: Record<string, string> = {}
    for (const m of raw.matchAll(/([a-zA-Z0-9_-]+)="([^"]*)"/g)) {
      attrs[m[1]] = m[2].replaceAll('&quot;', '"')
    }
    return attrs
  }

  for (const m of markdown.matchAll(selfClosing)) {
    found.push({ tag: m[1] as ProtectedBlockTag['tag'], attrs: parseAttrs(m[2]) })
  }
  for (const m of markdown.matchAll(paired)) {
    found.push({
      tag: m[1] as ProtectedBlockTag['tag'],
      attrs: parseAttrs(m[2]),
      innerMarkdown: m[3].trim(),
    })
  }
  return found
}
