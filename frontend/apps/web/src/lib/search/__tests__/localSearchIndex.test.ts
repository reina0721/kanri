import { performance } from 'node:perf_hooks'
import { describe, expect, it } from 'vitest'
import type { SpaceNode } from '@/lib/api'
import { KanriLocalSearchIndex, tokenizeMultilingual } from '../localSearchIndex'

function makeNode(
  nodeId: string,
  name: string,
  extra: Partial<SpaceNode> = {},
): SpaceNode {
  return {
    nodeId,
    name,
    kind: 'file',
    parentId: null,
    ...extra,
  } as SpaceNode
}

describe('KanriLocalSearchIndex (5-locale MiniSearch)', () => {
  it('tokenizes unspaced CJK runs into unigrams + bigrams alongside Latin segments', () => {
    const tokens = tokenizeMultilingual('2026产品架构评审-v2')
    expect(tokens).toContain('2026')
    expect(tokens).toContain('v2')
    expect(tokens).toContain('产品')
    expect(tokens).toContain('架构')
    expect(tokens).toContain('评审')
  })

  it('finds unspaced CJK phrases across zh-Hans, zh-Hant, ja, ko, and en', () => {
    const idx = new KanriLocalSearchIndex()
    idx.upsertNodes('sp-intl', 'Global Workspace', [
      makeNode('n-zh-hans', '2026产品架构评审.kanri'),
      makeNode('n-zh-hant', '企業知識庫遷移計畫.kanri'),
      makeNode('n-ja', 'システム設計書_v3.kanri'),
      makeNode('n-ko', '워크스페이스 권한 가이드.kanri'),
      makeNode('n-en', 'Quarterly Architecture Review.kanri'),
    ])

    expect(idx.search('产品架构')[0]?.nodeId).toBe('n-zh-hans')
    expect(idx.search('2026产品架构评审')[0]?.nodeId).toBe('n-zh-hans')
    expect(idx.search('知識庫')[0]?.nodeId).toBe('n-zh-hant')
    expect(idx.search('システム設計書')[0]?.nodeId).toBe('n-ja')
    expect(idx.search('設計書')[0]?.nodeId).toBe('n-ja')
    expect(idx.search('워크스페이스')[0]?.nodeId).toBe('n-ko')
    expect(idx.search('Architecture')[0]?.nodeId).toBe('n-en')
  })

  it('supports English typo fuzziness', () => {
    const idx = new KanriLocalSearchIndex()
    idx.upsertNodes('sp-en', 'Engineering', [
      makeNode('n-arch', 'Quarterly Architecture Review.kanri'),
      makeNode('n-budget', 'Annual Financial Budget.xlsx'),
    ])

    // Single-character deletion/substitution typos
    const hits = idx.search('Architecure')
    expect(hits.length).toBeGreaterThan(0)
    expect(hits[0]?.nodeId).toBe('n-arch')
  })

  it('boosts title matches above tag-only and spaceName-only matches', () => {
    const idx = new KanriLocalSearchIndex()
    idx.upsertNodes('sp-roadmap', 'Roadmap Hub', [
      makeNode('n-space-only', 'Meeting Notes.kanri'),
      makeNode('n-tag-only', 'Sprint Backlog.kanri', { tags: ['roadmap'] }),
      makeNode('n-title-hit', 'Roadmap 2026.kanri'),
    ])

    const hits = idx.search('roadmap')
    expect(hits.map((h) => h.nodeId)).toEqual(['n-title-hit', 'n-tag-only', 'n-space-only'])
    expect(hits[0]!.score).toBeGreaterThan(hits[1]!.score)
    expect(hits[1]!.score).toBeGreaterThan(hits[2]!.score)
  })

  it('supports incremental upsert, filter, and removeNode', () => {
    const idx = new KanriLocalSearchIndex()
    idx.upsertNodes('sp-1', 'Alpha', [
      makeNode('n-1', 'Design Spec.kanri', { kind: 'file' }),
      makeNode('n-2', 'Design Assets', { kind: 'folder' }),
    ])
    idx.upsertNodes('sp-2', 'Beta', [
      makeNode('n-3', 'Design Tokens.kanri', { kind: 'file' }),
    ])

    expect(idx.size).toBe(3)
    expect(idx.search('Design', 10, { kind: 'folder' }).map((h) => h.nodeId)).toEqual(['n-2'])
    expect(idx.search('Design', 10, { spaceId: 'sp-2' }).map((h) => h.nodeId)).toEqual(['n-3'])

    idx.removeNode('sp-1', 'n-1')
    expect(idx.size).toBe(2)
    expect(idx.search('Design Spec')).toEqual([])
    expect(idx.search('Design').map((h) => h.nodeId)).not.toContain('n-1')
  })

  it('searches a 5,000-node index in under 25ms', () => {
    const idx = new KanriLocalSearchIndex()
    const batch: SpaceNode[] = []
    const prefixes = [
      '产品需求文档',
      'システム仕様書',
      '워크스페이스',
      'Architecture',
      'Sprint',
    ]

    for (let i = 0; i < 5000; i++) {
      const prefix = prefixes[i % prefixes.length]
      batch.push(
        makeNode(`node-${i}`, `${prefix}_${i}.kanri`, {
          tags: i % 10 === 0 ? ['priority', 'q4'] : ['general'],
        }),
      )
    }
    batch[4321] = makeNode('node-needle', '2026产品架构评审_终稿.kanri', {
      tags: ['architecture', 'review'],
    })

    idx.upsertNodes('sp-large', 'Enterprise Knowledge Base', batch)
    expect(idx.size).toBe(5000)

    const start = performance.now()
    const hits = idx.search('2026产品架构评审', 15)
    const elapsedMs = performance.now() - start

    expect(hits.length).toBeGreaterThan(0)
    expect(hits[0]?.nodeId).toBe('node-needle')
    expect(elapsedMs).toBeLessThan(25)
  })
})
