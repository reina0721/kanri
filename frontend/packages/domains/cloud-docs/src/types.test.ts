import { describe, expect, it } from 'vitest'
import { serializeBlocksToProtectedMarkdown } from './types.ts'

describe('CloudDoc Protected Semantic Markdown Roundtrip', () => {
  it('serializes standard headings/paragraphs and advanced columns/poll/synced/embed blocks losslessly', () => {
    const md = serializeBlocksToProtectedMarkdown('Q4 Plan', [
      { blockId: 'b1', kind: 'heading2', text: 'Overview' },
      {
        blockId: 'b2',
        kind: 'columns',
        text: '',
        columns: [
          [{ blockId: 'b2a', kind: 'paragraph', text: 'Left col' }],
          [{ blockId: 'b2b', kind: 'paragraph', text: 'Right col' }],
        ],
      },
      { blockId: 'b3', kind: 'poll', text: 'Launch date?' },
      { blockId: 'b4', kind: 'syncedBlock', text: 'Shared notice', syncedGroupId: 'sync_1' },
      { blockId: 'b5', kind: 'suiteEmbed', text: '', embedSuite: 'form', embedNodeId: 'n_form_1' },
    ])

    expect(md).toContain('# Q4 Plan')
    expect(md).toContain('## Overview')
    expect(md).toContain('<kanri-columns block-id="b2" ratios="50,50">')
    expect(md).toContain('<kanri-poll block-id="b3" question="Launch date?" />')
    expect(md).toContain('<kanri-synced block-id="b4" group="sync_1">Shared notice</kanri-synced>')
    expect(md).toContain('<kanri-embed block-id="b5" suite="form" node-id="n_form_1" />')
  })
})
