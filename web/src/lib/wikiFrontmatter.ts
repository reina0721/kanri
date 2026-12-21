import { toContentWidth, type ContentWidth } from './contentWidth'

export interface WikiFrontmatter {
  title?: string
  subtitle?: string
  icon?: string
  cover?: string
  width?: ContentWidth
  raw: Record<string, string>
}

export interface ReadingStats {
  words: number
  minutes: number
}

const FRONTMATTER_RE = /^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/

function stripWrappingQuotes(raw: string): string {
  const trimmed = raw.trim()
  if (
    (trimmed.startsWith('"') && trimmed.endsWith('"')) ||
    (trimmed.startsWith("'") && trimmed.endsWith("'"))
  ) {
    return trimmed.slice(1, -1).trim()
  }
  return trimmed
}

/**
 * Extracts flat YAML frontmatter key/value pairs (title, subtitle/description/summary,
 * icon, cover, width) without evaluating arbitrary code, and returns the body content.
 */
export function parseWikiFrontmatter(markdown: string): {
  frontmatter: WikiFrontmatter
  body: string
} {
  const match = markdown.match(FRONTMATTER_RE)
  if (!match) {
    return { frontmatter: { raw: {} }, body: markdown }
  }
  const yamlBlock = match[1]
  const body = markdown.slice(match[0].length)
  const raw: Record<string, string> = {}

  for (const line of yamlBlock.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const colonIdx = trimmed.indexOf(':')
    if (colonIdx <= 0) continue
    const key = trimmed.slice(0, colonIdx).trim().toLowerCase()
    const val = stripWrappingQuotes(trimmed.slice(colonIdx + 1))
    if (key && val) {
      raw[key] = val
    }
  }

  const coverCandidate = raw.cover || raw.banner || ''
  const safeCover =
    coverCandidate.startsWith('https://') ||
    coverCandidate.startsWith('http://') ||
    coverCandidate.startsWith('kanri-node://') ||
    coverCandidate.startsWith('linear-gradient(')
      ? coverCandidate
      : undefined

  return {
    frontmatter: {
      title: raw.title || undefined,
      subtitle: raw.subtitle || raw.description || raw.summary || undefined,
      icon: raw.icon || raw.emoji || undefined,
      cover: safeCover,
      width: raw.width ? toContentWidth(raw.width.toLowerCase()) : undefined,
      raw,
    },
    body,
  }
}

export function formatWikiDisplayTitle(filename: string, frontmatterTitle?: string): string {
  if (frontmatterTitle && frontmatterTitle.trim()) {
    return frontmatterTitle.trim()
  }
  return filename.replace(/\.(md|markdown|mdx)$/i, '') || filename
}

export function computeReadingStats(markdown: string): ReadingStats {
  const { body } = parseWikiFrontmatter(markdown)
  const plain = body
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`[^`]*`/g, ' ')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[#>*_~|[\]()-]/g, ' ')

  const cjkMatches = plain.match(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g)
  const cjkCount = cjkMatches ? cjkMatches.length : 0
  const latinWords = plain
    .replace(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean).length

  const words = cjkCount + latinWords
  const minutes = Math.max(1, Math.ceil(cjkCount / 380 + latinWords / 220))
  return { words, minutes }
}
