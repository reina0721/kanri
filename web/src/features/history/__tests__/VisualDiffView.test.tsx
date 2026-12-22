import { DiffViewer } from '@/features/history/DiffViewer'
import {
  computeConfigVisualDiff,
  computeIgnoreVisualDiff,
  computeMarkdownVisualDiff,
  computeTabularVisualDiff,
  reconstructVersionsFromDiffLines,
} from '@/features/history/visualDiffModel'
import '@/lib/i18n'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

describe('Visual Diff for History & Approvals', () => {
  it('reconstructs exact old and new texts from complete DiffLine sequences', () => {
    const { oldText, newText } = reconstructVersionsFromDiffLines([
      { op: 'equal', text: '# Title', oldLine: 1, newLine: 1 },
      { op: 'delete', text: 'Old paragraph', oldLine: 2 },
      { op: 'insert', text: 'New paragraph', newLine: 2 },
    ])
    expect(oldText).toBe('# Title\nOld paragraph')
    expect(newText).toBe('# Title\nNew paragraph')
  })

  it('computes Markdown frontmatter + inline word diffs, CSV cell diffs, YAML key diffs, and ignore rule diffs', () => {
    const md = computeMarkdownVisualDiff(
      '---\ntitle: V1\n---\n\nHello old world',
      '---\ntitle: V2\n---\n\nHello new world',
    )
    expect(md.frontmatterDeltas).toEqual([
      { key: 'title', status: 'modified', oldValue: 'V1', newValue: 'V2' },
    ])
    expect(md.stats.modified).toBe(1)

    const csv = computeTabularVisualDiff(
      'Name,Score\nAlice,80\nBob,90\n',
      'Name,Score\nAlice,95\nBob,90\nCarol,100\n',
      'scores.csv',
    )
    expect(csv.stats).toEqual({ added: 1, removed: 0, modified: 1 })
    const modRow = csv.rows.find((r) => r.status === 'modified')!
    expect(modRow.cells[1]).toEqual({ oldVal: '80', newVal: '95', changed: true })

    const cfg = computeConfigVisualDiff(
      'port: 8080\napi_secret: old\n',
      'port: 9090\napi_secret: new\n',
      'yaml',
    )
    expect(cfg.ok).toBe(true)
    expect(cfg.stats.modified).toBe(2)
    expect(cfg.items.find((i) => i.path === 'api_secret')?.isSecret).toBe(true)

    const ig = computeIgnoreVisualDiff('*.log\n', '*.log\n!.env.example\n')
    expect(ig.stats.added).toBe(1)
    expect(ig.items.find((i) => i.status === 'added')?.negated).toBe(true)
  })

  it('defaults DiffViewer to Readable Visual view for visual files and switches cleanly to raw diff', () => {
    render(
      <DiffViewer
        filename="scores.csv"
        diff={{
          nodeId: 'nd-csv',
          fromVersion: 1,
          toVersion: 2,
          lines: [
            { op: 'equal', text: 'Name,Score', oldLine: 1, newLine: 1 },
            { op: 'delete', text: 'Alice,80', oldLine: 2 },
            { op: 'insert', text: 'Alice,95', newLine: 2 },
          ],
        }}
      />,
    )

    expect(screen.getByTestId('visual-diff-view')).toBeVisible()
    expect(screen.getByTestId('diff-mode-visual')).toBeVisible()
    expect(screen.getByText('95')).toBeVisible()

    // Switch to side-by-side raw diff
    fireEvent.click(screen.getByTestId('diff-mode-side-by-side'))
    expect(screen.queryByTestId('visual-diff-view')).not.toBeInTheDocument()
    expect(screen.getByText('Alice,95')).toBeVisible()
  })
})
