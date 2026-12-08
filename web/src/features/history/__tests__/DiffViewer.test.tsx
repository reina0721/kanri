import { DiffViewer } from '@/features/history/DiffViewer'
import '@/lib/i18n'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

describe('DiffViewer', () => {
  it('renders added/removed lines and switches between side-by-side and unified views', () => {
    render(
      <DiffViewer
        diff={{
          nodeId: 'nd-1',
          fromVersion: 1,
          toVersion: 2,
          lines: [
            { op: 'equal', text: 'line one', oldLine: 1, newLine: 1 },
            { op: 'delete', text: 'old line', oldLine: 2 },
            { op: 'insert', text: 'new line', newLine: 2 },
            { op: 'equal', text: 'line three', oldLine: 3, newLine: 3 },
          ],
        }}
      />,
    )

    expect(screen.getByTestId('version-diff-viewer')).toBeInTheDocument()
    expect(screen.getByText('old line')).toBeInTheDocument()
    expect(screen.getByText('new line')).toBeInTheDocument()

    // Switch to unified view
    const unifiedBtn = screen.getByRole('button', { name: /Unified|单栏/i })
    fireEvent.click(unifiedBtn)
    expect(screen.getByText('old line')).toBeInTheDocument()
    expect(screen.getByText('new line')).toBeInTheDocument()
  })

  it('shows identical message when both versions have the same content', () => {
    render(
      <DiffViewer
        diff={{
          nodeId: 'nd-1',
          fromVersion: 1,
          toVersion: 2,
          lines: [{ op: 'equal', text: 'same content', oldLine: 1, newLine: 1 }],
        }}
      />,
    )
    expect(screen.getByText(/No text differences|完全一致|没有差异/i)).toBeInTheDocument()
  })
})
