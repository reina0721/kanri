import type { PageNode } from '@/lib/api/pages'
import type { NodeLink } from '@kanri/contracts-sdk'

const WIKILINK_RE = /\[\[(\S[^\]|#\n]*?)(?:#([^\]|\n]+?))?(?:\|([^\]\n]+?))?\]\]/g

// Splits content into alternating [text, code, text, code, ...] segments.
// The capture group keeps the code spans in the result array at odd indices.
const CODE_SPLIT_RE = /(```[\s\S]*?```|`[^`\n]+`)/g

function trimMdExtension(title: string): string {
  return title.replace(/\.(md|markdown)$/i, '')
}

/**
 * Replaces [[Title]], [[Title#Anchor]], and [[Title|Alias]] wiki-link syntax
 * with standard Markdown links before passing content to ReactMarkdown.
 *
 * Resolution priority:
 *  1. Backend-resolved outgoing links (when provided, enables cross-folder & unexpanded targets)
 *  2. Local tree title index (exact filename OR stem without .md/.markdown)
 *  3. Unresolved targets emit `wikilink-notfound:<encodedTarget>` (clickable to create page)
 *     or `wikilink-ambiguous:<encodedTarget>` when multiple titles collide.
 */
export function preprocessWikilinks(
  content: string,
  getPagesByTitle: (title: string) => PageNode[],
  outgoingLinks?: NodeLink[],
): string {
  const cache = new Map<string, PageNode[]>()
  const resolvedByRaw = new Map<string, NodeLink>()

  if (outgoingLinks && outgoingLinks.length > 0) {
    for (const link of outgoingLinks) {
      if (
        link.linkKind === 'wikilink' &&
        !link.broken &&
        link.targetSpaceId &&
        link.targetNodeId &&
        link.rawTarget
      ) {
        const key = link.rawTarget.trim().toLowerCase()
        if (!resolvedByRaw.has(key)) {
          resolvedByRaw.set(key, link)
        }
        const stemKey = trimMdExtension(link.rawTarget.trim()).toLowerCase()
        if (!resolvedByRaw.has(stemKey)) {
          resolvedByRaw.set(stemKey, link)
        }
      }
    }
  }

  const getMatches = (title: string): PageNode[] => {
    const key = title.toLowerCase()
    if (!cache.has(key)) cache.set(key, getPagesByTitle(title))
    return cache.get(key)!
  }

  const replaceWikilinks = (text: string): string =>
    text.replace(
      WIKILINK_RE,
      (_raw, target: string, anchor?: string, alias?: string) => {
        const trimmedTarget = target.trim()
        const trimmedAnchor = anchor?.trim()
        const displayText = alias ? alias.trim() : trimmedTarget
        const anchorSuffix = trimmedAnchor
          ? `#${encodeURIComponent(trimmedAnchor)}`
          : ''

        const serverLink =
          resolvedByRaw.get(trimmedTarget.toLowerCase()) ??
          resolvedByRaw.get(trimMdExtension(trimmedTarget).toLowerCase())
        if (serverLink && serverLink.targetSpaceId && serverLink.targetNodeId) {
          return `[${displayText}](/s/${serverLink.targetSpaceId}/node/${serverLink.targetNodeId}${anchorSuffix})`
        }

        const matches = getMatches(trimmedTarget)

        if (matches.length === 1) {
          return `[${displayText}](/${matches[0].path}${anchorSuffix})`
        }

        if (matches.length === 0) {
          const routePath = trimmedTarget
            .replace(/^\/+/, '')
            .replace(/</g, '%3C')
            .replace(/>/g, '%3E')
          if (trimmedTarget.includes('/') && routePath !== '') {
            return `[${displayText}](</${routePath}${anchorSuffix}>)`
          }
          return `[${displayText}](wikilink-notfound:${encodeURIComponent(trimmedTarget)})`
        }

        return `[${displayText}](wikilink-ambiguous:${encodeURIComponent(trimmedTarget)})`
      },
    )

  return content
    .split(CODE_SPLIT_RE)
    .map((segment, i) => (i % 2 === 0 ? replaceWikilinks(segment) : segment))
    .join('')
}

/** Keeps all matching nodes in tree traversal order, indexing both full name and .md stem. */
export function buildWikiTitleIndex(
  byId: Record<string, PageNode>,
): Map<string, PageNode[]> {
  const index = new Map<string, PageNode[]>()
  const pushUnique = (key: string, node: PageNode) => {
    const matches = index.get(key)
    if (matches) {
      if (!matches.some((m) => m.id === node.id)) {
        matches.push(node)
      }
    } else {
      index.set(key, [node])
    }
  }
  for (const node of Object.values(byId)) {
    const fullKey = node.title.toLowerCase()
    pushUnique(fullKey, node)
    const stemKey = trimMdExtension(node.title).toLowerCase()
    if (stemKey && stemKey !== fullKey) {
      pushUnique(stemKey, node)
    }
  }
  return index
}
