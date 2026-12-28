import MiniSearch, { type SearchResult } from 'minisearch'
import type { Space, SpaceNode } from '@/lib/api'
import { stripSuiteExtension } from '@/components/shell/FileSuiteIcon'

// Covers CJK Unified Ideographs (zh-Hans/zh-Hant/ja), Hiragana, Katakana, and Hangul (ko)
const CJK_CHAR_RE = /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af]/
const TOKEN_SEGMENT_RE =
  /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af]+|[^\s\-_./\\:;()[\]{}<>,!?@#$%^&*+=|~`"'，。、！？：；（）【】《》\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af]+/g

/**
 * 5-locale CJK + Latin tokenizer:
 * - Splits Latin/numeric segments on whitespace and path/identifier delimiters (`- _ . /` etc.)
 * - Emits unigrams + overlapping bigrams for Han, Hiragana, Katakana, and Hangul runs
 */
export function tokenizeMultilingual(text: string): string[] {
  if (!text) return []
  const tokens: string[] = []
  const segments = text.toLowerCase().match(TOKEN_SEGMENT_RE)
  if (!segments) return tokens
  for (const seg of segments) {
    if (CJK_CHAR_RE.test(seg)) {
      for (let i = 0; i < seg.length; i++) {
        const ch = seg[i]
        if (ch) tokens.push(ch)
        if (i + 1 < seg.length) tokens.push(seg.slice(i, i + 2))
      }
    } else {
      tokens.push(seg)
    }
  }
  return tokens
}

export interface LocalSearchDoc {
  id: string
  entryType: 'node' | 'space'
  spaceId: string
  spaceName: string
  nodeId?: string
  name: string
  title: string
  kind: string
  mimeType?: string
  tags: string
  tagList?: string[]
  updatedAt?: string
  updatedAtMs?: number
  spaceKind?: 'team' | 'personal'
}

export interface LocalSearchFilter {
  spaceId?: string
  kind?: 'all' | 'file' | 'folder'
  updatedAfterMs?: number
  includeSpaces?: boolean
}

export interface LocalSearchHit extends LocalSearchDoc {
  score: number
}

const SEARCH_BOOST = {
  title: 3,
  tags: 2,
  spaceName: 1.2,
} as const

export class KanriLocalSearchIndex {
  private index: MiniSearch<LocalSearchDoc>
  private fingerprints = new Map<string, string>()

  constructor() {
    this.index = this.createIndex()
  }

  private createIndex(): MiniSearch<LocalSearchDoc> {
    return new MiniSearch<LocalSearchDoc>({
      fields: ['title', 'tags', 'spaceName'],
      storeFields: [
        'entryType',
        'spaceId',
        'spaceName',
        'nodeId',
        'name',
        'title',
        'kind',
        'mimeType',
        'tagList',
        'updatedAt',
        'updatedAtMs',
        'spaceKind',
      ],
      tokenize: tokenizeMultilingual,
      processTerm: (term) => term.toLowerCase(),
      searchOptions: {
        boost: SEARCH_BOOST,
        prefix: true,
        fuzzy: 0.2,
      },
    })
  }

  get size(): number {
    return this.index.documentCount
  }

  clear(): void {
    this.index = this.createIndex()
    this.fingerprints.clear()
  }

  upsertNodes(spaceId: string, spaceName: string, nodes: ReadonlyArray<SpaceNode>): void {
    if (!spaceId || !nodes || nodes.length === 0) return
    const safeSpaceName = spaceName || ''
    for (let i = 0; i < nodes.length; i++) {
      const node = nodes[i]
      if (!node?.nodeId) continue
      const id = `${spaceId}:${node.nodeId}`
      const title = stripSuiteExtension(node.name) || node.name
      const tagList = node.tags ?? []
      const tags = tagList.join(' ')
      const fp = `${safeSpaceName}\0${node.name}\0${node.kind}\0${node.mimeType ?? ''}\0${tags}\0${node.updatedAt ?? ''}`
      if (this.fingerprints.get(id) === fp) continue

      const updatedAtMs = node.updatedAt ? Date.parse(node.updatedAt) || undefined : undefined
      const doc: LocalSearchDoc = {
        id,
        entryType: 'node',
        spaceId,
        spaceName: safeSpaceName,
        nodeId: node.nodeId,
        name: node.name,
        title,
        kind: node.kind,
        mimeType: node.mimeType,
        tags,
        tagList: tagList.length > 0 ? tagList : undefined,
        updatedAt: node.updatedAt,
        updatedAtMs,
      }

      if (this.index.has(id)) {
        this.index.replace(doc)
      } else {
        this.index.add(doc)
      }
      this.fingerprints.set(id, fp)
    }
  }

  upsertSpaces(spaces: ReadonlyArray<Space>): void {
    if (!spaces || spaces.length === 0) return
    for (let i = 0; i < spaces.length; i++) {
      const sp = spaces[i]
      if (!sp?.spaceId) continue
      const id = `space:${sp.spaceId}`
      const fp = `${sp.name}\0${sp.spaceKind ?? ''}\0${sp.updatedAt ?? ''}`
      if (this.fingerprints.get(id) === fp) continue

      const doc: LocalSearchDoc = {
        id,
        entryType: 'space',
        spaceId: sp.spaceId,
        spaceName: sp.name,
        name: sp.name,
        title: sp.name,
        kind: 'space',
        tags: '',
        updatedAt: sp.updatedAt,
        updatedAtMs: sp.updatedAt ? Date.parse(sp.updatedAt) || undefined : undefined,
        spaceKind: sp.spaceKind,
      }

      if (this.index.has(id)) {
        this.index.replace(doc)
      } else {
        this.index.add(doc)
      }
      this.fingerprints.set(id, fp)
    }
  }

  removeNode(spaceId: string, nodeId: string): void {
    if (!spaceId || !nodeId) return
    const id = `${spaceId}:${nodeId}`
    if (this.index.has(id)) {
      this.index.discard(id)
    }
    this.fingerprints.delete(id)
  }

  search(query: string, limit = 15, filter?: LocalSearchFilter): LocalSearchHit[] {
    const trimmed = query.trim()
    if (!trimmed || this.index.documentCount === 0) return []

    const predicate = filter
      ? (result: SearchResult): boolean => {
          const entryType = result.entryType as 'node' | 'space'
          if (entryType === 'space') {
            if (!filter.includeSpaces) return false
            if (filter.spaceId && result.spaceId !== filter.spaceId) return false
            if (filter.kind && filter.kind !== 'all') return false
            return true
          }
          if (filter.spaceId && result.spaceId !== filter.spaceId) return false
          if (filter.kind && filter.kind !== 'all') {
            if (filter.kind === 'folder' && result.kind !== 'folder') return false
            if (filter.kind === 'file' && result.kind === 'folder') return false
          }
          if (filter.updatedAfterMs) {
            const ts = result.updatedAtMs as number | undefined
            if (!ts || ts < filter.updatedAfterMs) return false
          }
          return true
        }
      : undefined

    const raw = this.index.search(trimmed, {
      boost: SEARCH_BOOST,
      prefix: true,
      fuzzy: 0.2,
      combineWith: 'AND',
      filter: predicate,
    })

    const capped = raw.slice(0, limit)
    return capped.map((r) => ({
      id: String(r.id),
      entryType: r.entryType as 'node' | 'space',
      spaceId: String(r.spaceId),
      spaceName: String(r.spaceName ?? ''),
      nodeId: r.nodeId ? String(r.nodeId) : undefined,
      name: String(r.name ?? ''),
      title: String(r.title ?? ''),
      kind: String(r.kind ?? 'file'),
      mimeType: r.mimeType ? String(r.mimeType) : undefined,
      tags: '',
      tagList: Array.isArray(r.tagList) ? (r.tagList as string[]) : undefined,
      updatedAt: r.updatedAt ? String(r.updatedAt) : undefined,
      updatedAtMs: typeof r.updatedAtMs === 'number' ? r.updatedAtMs : undefined,
      spaceKind: r.spaceKind as 'team' | 'personal' | undefined,
      score: r.score,
    }))
  }
}

export const localSearchIndex = new KanriLocalSearchIndex()
