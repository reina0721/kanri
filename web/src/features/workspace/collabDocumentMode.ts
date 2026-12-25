import {
  readPageFrontmatter,
  serializePageDocToMarkdown,
} from '@/features/collab/docSerializer'
import type { KanriYjsProvider } from '@/features/collab/yjsProvider'
import { isMarkdownFile } from '@/lib/capabilities'
import type * as Y from 'yjs'

export type CollabTextDocumentMode = 'page' | 'code'

const FRONTMATTER_BLOCK_RE = /^(---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$))/

/**
 * Classifies an editable workspace document into its canonical domains/collab/engine
 * CRDT modality:
 * - 'page' (Cloud Docs): Y.XmlFragment("blocks") + Y.Map("pageMeta")
 * - 'code' (source code / plain text / structured text): Y.Text("codemirror")
 */
export function resolveCollabDocumentMode(
  name: string,
  mimeType?: string,
  previewKind?: string,
): CollabTextDocumentMode {
  if (isMarkdownFile(name, mimeType)) return 'page'
  const lowerName = name.trim().toLowerCase()
  if (lowerName.endsWith('.kdoc')) return 'page'
  if (previewKind?.trim().toLowerCase() === 'markdown') return 'page'
  if (mimeType?.toLowerCase().includes('markdown')) return 'page'
  return 'code'
}

/**
 * Reads the authoritative YAML frontmatter block from Y.Map("pageMeta").
 * Delegates to the shared canonical serializer in @/features/collab/docSerializer.
 */
export function readCollabPageFrontmatter(
  pageMeta: Y.Map<unknown> | null | undefined,
): string {
  if (!pageMeta) return ''
  return readPageFrontmatter(pageMeta)
}

/**
 * Serializes a Cloud Doc's Y.XmlFragment("blocks") + Y.Map("pageMeta") into Markdown,
 * delegating directly to the canonical serializer in @/features/collab/docSerializer.
 */
export function serializeCollabPageDoc(
  blocks: Y.XmlFragment | null | undefined,
  pageMeta: Y.Map<unknown> | null | undefined,
): string {
  if (!blocks || !pageMeta) {
    return pageMeta ? readPageFrontmatter(pageMeta) : ''
  }
  return serializePageDocToMarkdown(blocks, pageMeta)
}

export type CollabContentReadableProvider = Pick<
  KanriYjsProvider,
  'mode' | 'blocks' | 'pageMeta' | 'getStatus'
> & {
  getCodeText?: () => Y.Text | null
  readonly ytext?: Y.Text
}

/**
 * Extracts the current document content from a KanriYjsProvider in a mode-aware way:
 * - 'code' mode reads Y.Text("codemirror") explicitly without touching page fields.
 * - 'page' mode reads the live Tiptap Markdown snapshot (with Y.Map("pageMeta") frontmatter)
 *   or serializes Y.XmlFragment("blocks") + Y.Map("pageMeta") directly, never touching Y.Text("codemirror").
 */
export function extractCollabDocumentContent(
  provider: CollabContentReadableProvider | null | undefined,
  options?: {
    livePageMarkdown?: string | null
    fallback?: string
  },
): string {
  if (!provider) {
    return options?.fallback ?? ''
  }
  if (provider.mode === 'code') {
    const codeText =
      typeof provider.getCodeText === 'function' ? provider.getCodeText() : provider.ytext ?? null
    if (!codeText) {
      return options?.fallback ?? ''
    }
    if (!provider.getStatus().synced && codeText.length === 0) {
      return options?.fallback ?? ''
    }
    return codeText.toString()
  }
  if (provider.mode === 'page') {
    const pageMetaHead = readCollabPageFrontmatter(provider.pageMeta)
    if (typeof options?.livePageMarkdown === 'string') {
      const liveMd = options.livePageMarkdown
      if (pageMetaHead && !FRONTMATTER_BLOCK_RE.test(liveMd)) {
        return `${pageMetaHead}${liveMd}`
      }
      return liveMd
    }
    const hasBlocks = provider.blocks.length > 0
    if (!provider.getStatus().synced && !hasBlocks && !pageMetaHead) {
      return options?.fallback ?? ''
    }
    return serializeCollabPageDoc(provider.blocks, provider.pageMeta)
  }
  return options?.fallback ?? ''
}
