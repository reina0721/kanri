// Minimal compatibility types used by preserved LeafWiki MarkdownPreview & wikilink helpers.
export interface PageNode {
  id: string
  title: string
  slug: string
  path: string
  kind: 'folder' | 'file' | 'page' | 'section'
  children?: PageNode[]
}
