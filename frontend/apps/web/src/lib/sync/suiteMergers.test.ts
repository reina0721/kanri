import { describe, expect, it } from 'vitest'
import {
  mergeExcalidraw3Way,
  mergeFormDefinition3Way,
  mergeMarkdown3Way,
  mergeMindDocument3Way,
  mergeUniverWorkbook3Way,
} from './suiteMergers'

describe('mergeMarkdown3Way', () => {
  it('merges YAML frontmatter keys and tags set cleanly alongside disjoint body lines', () => {
    const base = [
      '---',
      'title: Quarterly Plan',
      'owner: alice',
      'tags:',
      '  - roadmap',
      '  - q1',
      '---',
      '# Overview',
      'First paragraph stays here.',
      '',
      '## Section A',
      'Base line A',
      '',
      '## Section B',
      'Base line B',
    ].join('\n')

    const local = [
      '---',
      'title: Quarterly Plan v2',
      'owner: alice',
      'tags:',
      '  - roadmap',
      '  - q1',
      '  - frontend',
      '---',
      '# Overview',
      'First paragraph stays here.',
      '',
      '## Section A',
      'Local edited line A',
      '',
      '## Section B',
      'Base line B',
    ].join('\n')

    const remote = [
      '---',
      'title: Quarterly Plan',
      'owner: bob',
      'tags:',
      '  - roadmap',
      '  - q1',
      '  - backend',
      '---',
      '# Overview',
      'First paragraph stays here.',
      '',
      '## Section A',
      'Base line A',
      '',
      '## Section B',
      'Remote edited line B',
    ].join('\n')

    const res = mergeMarkdown3Way(base, local, remote, 'en')
    expect(res.hasConflicts).toBe(false)
    expect(res.conflicts).toHaveLength(0)
    expect(res.autoMergedCount).toBeGreaterThanOrEqual(4)
    expect(res.merged).toContain('title: Quarterly Plan v2')
    expect(res.merged).toContain('owner: bob')
    expect(res.merged).toContain('- frontend')
    expect(res.merged).toContain('- backend')
    expect(res.merged).toContain('Local edited line A')
    expect(res.merged).toContain('Remote edited line B')
  })

  it('merges disjoint CJK edits on the same prose line when separated by >= 2 anchor words', () => {
    const base = '今天我们在杭州研发中心一起讨论知识库系统的并发冲突合并方案设计。'
    const local = '明天我们在杭州研发中心一起讨论知识库系统的并发冲突合并方案设计。'
    const remote = '今天我们在杭州研发中心一起讨论知识库系统的并发冲突合并架构实现。'

    const res = mergeMarkdown3Way(base, local, remote, 'zh-Hans')
    expect(res.hasConflicts).toBe(false)
    expect(res.merged).toBe('明天我们在杭州研发中心一起讨论知识库系统的并发冲突合并架构实现。')
  })

  it('detects overlapping conflict on the same line when edits touch adjacent words or table rows', () => {
    const base = 'Release target is alpha version.'
    const local = 'Release target is beta version.'
    const remote = 'Release target is gamma version.'

    const res = mergeMarkdown3Way(base, local, remote, 'en')
    expect(res.hasConflicts).toBe(true)
    expect(res.conflicts).toHaveLength(1)
    expect(res.conflicts[0]?.local).toBe(local)
    expect(res.conflicts[0]?.remote).toBe(remote)

    const tableBase = '| Col A | Col B |'
    const tableLocal = '| Col A1 | Col B |'
    const tableRemote = '| Col A | Col B2 |'
    const tableRes = mergeMarkdown3Way(tableBase, tableLocal, tableRemote, 'en')
    expect(tableRes.hasConflicts).toBe(true)
    expect(tableRes.conflicts).toHaveLength(1)
  })
})

describe('mergeUniverWorkbook3Way', () => {
  it('merges disjoint cells and orthogonal formula/value vs style edits on the same cell with 0 conflicts', () => {
    const base = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['sheet-1'],
      sheets: {
        'sheet-1': {
          id: 'sheet-1',
          name: 'Sheet1',
          cellData: {
            '0': {
              '0': { v: 10, s: 'st-base' },
              '1': { v: 20 },
            },
          },
        },
      },
    })

    // Local changes A1 formula/value and adds C1
    const local = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['sheet-1'],
      sheets: {
        'sheet-1': {
          id: 'sheet-1',
          name: 'Sheet1',
          cellData: {
            '0': {
              '0': { v: 30, f: '=SUM(B1:B2)', s: 'st-base' },
              '1': { v: 20 },
              '2': { v: 'local-note' },
            },
          },
        },
      },
    })

    // Remote changes A1 style only and updates B1
    const remote = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['sheet-1'],
      sheets: {
        'sheet-1': {
          id: 'sheet-1',
          name: 'Sheet1',
          cellData: {
            '0': {
              '0': { v: 10, s: 'st-bold', custom: { highlight: true } },
              '1': { v: 99 },
            },
          },
        },
      },
    })

    const res = mergeUniverWorkbook3Way(base, local, remote)
    expect(res.hasConflicts).toBe(false)
    expect(res.conflicts).toHaveLength(0)

    const merged = JSON.parse(res.merged) as {
      sheets: Record<string, { cellData: Record<string, Record<string, Record<string, unknown>>> }>
    }
    expect(merged.sheets['sheet-1']?.cellData['0']?.['0']).toEqual({
      v: 30,
      f: '=SUM(B1:B2)',
      s: 'st-bold',
      custom: { highlight: true },
    })
    expect(merged.sheets['sheet-1']?.cellData['0']?.['1']).toEqual({ v: 99 })
    expect(merged.sheets['sheet-1']?.cellData['0']?.['2']).toEqual({ v: 'local-note' })
  })

  it('emits an A1-labeled conflict when both sides mutate ValueUnit of the exact same cell', () => {
    const base = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['s1'],
      sheets: {
        s1: { id: 's1', name: 'Budget', cellData: { '0': { '0': { v: 100 } } } },
      },
    })
    const local = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['s1'],
      sheets: {
        s1: { id: 's1', name: 'Budget', cellData: { '0': { '0': { v: 200 } } } },
      },
    })
    const remote = JSON.stringify({
      id: 'wb-1',
      sheetOrder: ['s1'],
      sheets: {
        s1: { id: 's1', name: 'Budget', cellData: { '0': { '0': { v: 300 } } } },
      },
    })

    const res = mergeUniverWorkbook3Way(base, local, remote)
    expect(res.hasConflicts).toBe(true)
    expect(res.conflicts).toHaveLength(1)
    expect(res.conflicts[0]?.label).toBe('Budget!A1')
    expect(res.conflicts[0]?.local).toBe('200')
    expect(res.conflicts[0]?.remote).toBe('300')
  })
})

describe('mergeExcalidraw3Way', () => {
  it('unions disjoint additions, applies edit-wins over isDeleted, merges orthogonal properties, and unions files/CAS', () => {
    const base = JSON.stringify({
      type: 'excalidraw',
      version: 2,
      elements: [
        { id: 'el-1', type: 'rectangle', x: 10, y: 10, strokeColor: '#000', version: 1, versionNonce: 10 },
        { id: 'el-2', type: 'text', x: 50, y: 50, text: 'hello', isDeleted: false, version: 1, versionNonce: 20 },
      ],
      files: { f1: { id: 'f1' } },
      kanriCasAssets: { a1: { sha256: 'aaa' } },
    })

    // Local moves el-1, edits el-2 text, adds el-local + file f2
    const local = JSON.stringify({
      type: 'excalidraw',
      version: 2,
      elements: [
        { id: 'el-1', type: 'rectangle', x: 120, y: 10, strokeColor: '#000', version: 2, versionNonce: 11 },
        { id: 'el-2', type: 'text', x: 50, y: 50, text: 'hello edited', isDeleted: false, version: 2, versionNonce: 21 },
        { id: 'el-local', type: 'ellipse', x: 0, y: 0, version: 1, versionNonce: 30 },
      ],
      files: { f1: { id: 'f1' }, f2: { id: 'f2' } },
      kanriCasAssets: { a1: { sha256: 'aaa' }, a2: { sha256: 'bbb' } },
    })

    // Remote recolors el-1, deletes el-2, adds el-remote + file f3
    const remote = JSON.stringify({
      type: 'excalidraw',
      version: 2,
      elements: [
        { id: 'el-1', type: 'rectangle', x: 10, y: 10, strokeColor: '#ff0000', version: 2, versionNonce: 12 },
        { id: 'el-2', type: 'text', x: 50, y: 50, text: 'hello', isDeleted: true, version: 2, versionNonce: 22 },
        { id: 'el-remote', type: 'diamond', x: 99, y: 99, version: 1, versionNonce: 40 },
      ],
      files: { f1: { id: 'f1' }, f3: { id: 'f3' } },
      kanriCasAssets: { a1: { sha256: 'aaa' }, a3: { sha256: 'ccc' } },
    })

    const res = mergeExcalidraw3Way(base, local, remote)
    expect(res.hasConflicts).toBe(false)

    const merged = JSON.parse(res.merged) as {
      elements: Array<Record<string, unknown>>
      files: Record<string, unknown>
      kanriCasAssets: Record<string, unknown>
    }
    const byId = new Map(merged.elements.map((e) => [String(e.id), e]))
    expect(byId.get('el-1')?.x).toBe(120)
    expect(byId.get('el-1')?.strokeColor).toBe('#ff0000')
    // Edit-wins over isDeleted: true
    expect(byId.get('el-2')?.isDeleted).toBe(false)
    expect(byId.get('el-2')?.text).toBe('hello edited')
    expect(byId.has('el-local')).toBe(true)
    expect(byId.has('el-remote')).toBe(true)
    expect(Object.keys(merged.files).sort()).toEqual(['f1', 'f2', 'f3'])
    expect(Object.keys(merged.kanriCasAssets).sort()).toEqual(['a1', 'a2', 'a3'])
  })

  it('resolves same-property collision deterministically via (version, versionNonce) and reports conflict', () => {
    const base = JSON.stringify({
      elements: [{ id: 't1', type: 'text', text: 'base', version: 1, versionNonce: 1 }],
    })
    const local = JSON.stringify({
      elements: [{ id: 't1', type: 'text', text: 'local', version: 2, versionNonce: 10 }],
    })
    const remote = JSON.stringify({
      elements: [{ id: 't1', type: 'text', text: 'remote', version: 3, versionNonce: 5 }],
    })

    const res = mergeExcalidraw3Way(base, local, remote)
    expect(res.hasConflicts).toBe(true)
    expect(res.conflicts).toHaveLength(1)
    const merged = JSON.parse(res.merged) as { elements: Array<{ id: string; text: string }> }
    // Remote has higher version (3 > 2) so deterministic resolution picks remote
    expect(merged.elements[0]?.text).toBe('remote')
  })
})

describe('mergeMindDocument3Way', () => {
  it('merges disjoint branch edits cleanly and enforces Kleppmann cycle-guard on mutually cyclic reparenting', () => {
    const base = JSON.stringify({
      version: 1,
      layout: 'mindmap',
      root: {
        id: 'root',
        text: 'Root',
        children: [
          { id: 'A', text: 'Node A', color: '#111', children: [] },
          { id: 'B', text: 'Node B', color: '#222', children: [] },
        ],
      },
    })

    // Local moves A under B and changes A's color
    const local = JSON.stringify({
      version: 1,
      layout: 'mindmap',
      root: {
        id: 'root',
        text: 'Root',
        children: [
          {
            id: 'B',
            text: 'Node B',
            color: '#222',
            children: [{ id: 'A', text: 'Node A', color: '#e8567f', children: [] }],
          },
        ],
      },
    })

    // Remote moves B under A and adds child C under B (would form A <-> B cycle without cycle-guard!)
    const remote = JSON.stringify({
      version: 1,
      layout: 'mindmap',
      root: {
        id: 'root',
        text: 'Root',
        children: [
          {
            id: 'A',
            text: 'Node A',
            color: '#111',
            children: [
              {
                id: 'B',
                text: 'Node B',
                color: '#222',
                children: [{ id: 'C', text: 'Node C', children: [] }],
              },
            ],
          },
        ],
      },
    })

    const res = mergeMindDocument3Way(base, local, remote)
    expect(res.hasConflicts).toBe(false)

    const merged = JSON.parse(res.merged) as {
      root: { id: string; children: Array<{ id: string; color?: string; children: unknown[] }> }
    }
    // Verify tree is acyclic and contains root, A, B, C exactly once
    const visited = new Set<string>()
    const walk = (n: { id: string; children?: Array<{ id: string; children?: unknown[] }> }) => {
      expect(visited.has(n.id)).toBe(false)
      visited.add(n.id)
      for (const child of n.children ?? []) {
        walk(child as { id: string; children?: Array<{ id: string; children?: unknown[] }> })
      }
    }
    walk(merged.root)
    expect([...visited].sort()).toEqual(['A', 'B', 'C', 'root'])
  })

  it('emits conflict only when both mutate text of the exact same nodeId differently', () => {
    const base = JSON.stringify({
      version: 1,
      root: { id: 'root', text: 'Topic', children: [{ id: 'n1', text: 'Old', children: [] }] },
    })
    const local = JSON.stringify({
      version: 1,
      root: { id: 'root', text: 'Topic', children: [{ id: 'n1', text: 'Local Title', children: [] }] },
    })
    const remote = JSON.stringify({
      version: 1,
      root: { id: 'root', text: 'Topic', children: [{ id: 'n1', text: 'Remote Title', children: [] }] },
    })

    const res = mergeMindDocument3Way(base, local, remote)
    expect(res.hasConflicts).toBe(true)
    expect(res.conflicts).toHaveLength(1)
    expect(res.conflicts[0]?.id).toBe('mind:n1:text')
  })
})

describe('mergeFormDefinition3Way', () => {
  it('merges disjoint question additions, option edits, and headerConfig cleanly', () => {
    const base = {
      title: 'Feedback Form',
      headerConfig: { themeColor: '#3370ff', showProgress: false },
      pages: [{ pageId: 'p1', title: 'Page 1', orderIndex: 0 }],
      questions: [
        {
          questionId: 'q1',
          pageId: 'p1',
          title: 'Favorite Feature?',
          options: [{ optionId: 'o1', label: 'Docs' }],
        },
      ],
      logicRules: [],
    }

    const local = {
      ...base,
      headerConfig: { themeColor: '#e8567f', showProgress: false },
      questions: [
        {
          questionId: 'q1',
          pageId: 'p1',
          title: 'Favorite Feature?',
          options: [
            { optionId: 'o1', label: 'Docs' },
            { optionId: 'o2', label: 'Sheets' },
          ],
        },
        { questionId: 'q2', pageId: 'p1', title: 'Local Question', options: [] },
      ],
    }

    const remote = {
      ...base,
      headerConfig: { themeColor: '#3370ff', showProgress: true },
      questions: [
        {
          questionId: 'q1',
          pageId: 'p1',
          title: 'Favorite Feature?',
          options: [
            { optionId: 'o1', label: 'Docs' },
            { optionId: 'o3', label: 'MindNotes' },
          ],
        },
        { questionId: 'q3', pageId: 'p1', title: 'Remote Question', options: [] },
      ],
      logicRules: [{ ruleId: 'r1', sourceQuestionId: 'q1', action: 'show' }],
    }

    const res = mergeFormDefinition3Way(base, local, remote)
    expect(res.hasConflicts).toBe(false)
    expect(res.merged.headerConfig).toEqual({ themeColor: '#e8567f', showProgress: true })
    expect(res.merged.questions.map((q) => q.questionId)).toEqual(['q1', 'q2', 'q3'])
    expect(res.merged.questions[0]?.options.map((o) => o.optionId)).toEqual(['o1', 'o2', 'o3'])
    expect(res.merged.logicRules).toHaveLength(1)
  })

  it('detects overlapping conflict when both edit the same question title differently', () => {
    const base = {
      title: 'Survey',
      pages: [{ pageId: 'p1', title: 'P1' }],
      questions: [{ questionId: 'q1', title: 'Original' }],
      logicRules: [],
    }
    const local = {
      ...base,
      questions: [{ questionId: 'q1', title: 'Local Q1' }],
    }
    const remote = {
      ...base,
      questions: [{ questionId: 'q1', title: 'Remote Q1' }],
    }

    const res = mergeFormDefinition3Way(base, local, remote)
    expect(res.hasConflicts).toBe(true)
    expect(res.conflicts).toHaveLength(1)
    expect(res.conflicts[0]?.id).toBe('question:q1.title')
  })
})
