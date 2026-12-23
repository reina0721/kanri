import { EditorSessionBar } from '@/features/editor/EditorSessionBar'
import WysiwygMarkdownEditor from '@/features/editor/WysiwygMarkdownEditor'
import StructuredConfigVisualEditor from '@/features/editor/config/StructuredConfigVisualEditor'
import IgnoreRulesVisualEditor from '@/features/editor/ignore/IgnoreRulesVisualEditor'
import TabularVisualEditor from '@/features/editor/tabular/TabularVisualEditor'
import '@/lib/i18n'
import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'

function SessionBarHarness({ onSave }: { onSave: () => void }) {
  const [note, setNote] = useState('')
  const [open, setOpen] = useState(false)
  return (
    <EditorSessionBar
      spaceId="sp-1"
      nodeId="nd-1"
      filename="Guide.md"
      displayTitle="Guide"
      versionNo={4}
      isDirty
      saving={false}
      autoSaveEnabled
      autoSaveStatus="idle"
      onToggleAutoSave={vi.fn()}
      availableModes={['wysiwyg', 'split', 'markdown']}
      activeEditView="wysiwyg"
      onSelectEditView={vi.fn()}
      showWidthToggle
      contentWidth="reading"
      onContentWidthChange={vi.fn()}
      collabEnabled
      collabMode={false}
      isExclusivelyLockedByOther={false}
      onToggleCollab={vi.fn()}
      locksEnabled={false}
      hasActiveLock={false}
      canEdit
      canManageAcl={false}
      editorAiEnabled={false}
      aiAssisting={false}
      onAiAssist={vi.fn()}
      approvalsEnabled
      onOpenSubmitApproval={vi.fn()}
      changeNote={note}
      onChangeNoteChange={setNote}
      onSave={onSave}
      onRequestExit={vi.fn()}
      saveOptionsOpen={open}
      onSaveOptionsOpenChange={setOpen}
    />
  )
}

describe('Visual editors & quiet session bar interactions', () => {
  it('folds change note into Save Options popover and protects Enter during IME composition', () => {
    const onSave = vi.fn()
    render(<SessionBarHarness onSave={onSave} />)

    // Change note input is NOT permanently crowding the top bar
    expect(screen.queryByTestId('editor-change-note')).not.toBeInTheDocument()

    // Open Save Options popover
    fireEvent.click(screen.getByTestId('editor-save-options-btn'))
    const input = screen.getByTestId('editor-change-note')
    expect(input).toBeVisible()

    fireEvent.change(input, { target: { value: 'Update timeline' } })

    // Simulate CJK IME composition Enter (keyCode 229) — must NOT trigger save
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 })
    expect(onSave).not.toHaveBeenCalled()

    // Real Enter submits cleanly
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 13 })
    expect(onSave).toHaveBeenCalledTimes(1)
  })

  it('edits CSV cells and adds rows in TabularVisualEditor', () => {
    const onChange = vi.fn()
    render(
      <TabularVisualEditor
        initialValue={'Name,Role\nAlice,PM\n'}
        filename="team.csv"
        onChange={onChange}
      />,
    )

    fireEvent.click(screen.getByTestId('tabular-add-row-btn'))
    expect(onChange).toHaveBeenCalled()
    const latest = onChange.mock.calls[onChange.mock.calls.length - 1]![0] as string
    expect(latest).toContain('Alice,PM')
    expect(latest.split('\n').length).toBeGreaterThanOrEqual(3)
  })

  it('masks sensitive ENV values by default and updates config keys in StructuredConfigVisualEditor', () => {
    const onChange = vi.fn()
    render(
      <StructuredConfigVisualEditor
        initialValue={'APP_PORT=3000\nAPI_SECRET=topsecret\n'}
        format="env"
        onChange={onChange}
      />,
    )

    const secretInput = screen.getByTestId('config-value-API_SECRET') as HTMLInputElement
    expect(secretInput.type).toBe('password')

    const portInput = screen.getByTestId('config-value-APP_PORT') as HTMLInputElement
    fireEvent.change(portInput, { target: { value: '8080' } })
    expect(onChange).toHaveBeenCalledWith(expect.stringContaining('APP_PORT=8080'))
  })

  it('evaluates live paths and adds rules in IgnoreRulesVisualEditor', () => {
    const onChange = vi.fn()
    render(
      <IgnoreRulesVisualEditor
        initialValue={'# Logs\n*.log\n'}
        filename=".kanriignore"
        onChange={onChange}
      />,
    )

    const tester = screen.getByTestId('ignore-visual-tester-input')
    fireEvent.change(tester, { target: { value: 'debug.log' } })
    expect(screen.getByTestId('ignore-visual-tester-result')).toBeVisible()

    const newRuleInput = screen.getByTestId('ignore-new-rule-input')
    fireEvent.change(newRuleInput, { target: { value: 'dist/' } })
    fireEvent.click(screen.getByTestId('ignore-add-rule-btn'))
    expect(onChange).toHaveBeenCalledWith(expect.stringContaining('dist/'))
  })

  it('renders permanent visual formatting toolbar, inserts rich blocks by click, supports find/replace, and shows live status bar', () => {
    const onChange = vi.fn()
    render(
      <WysiwygMarkdownEditor
        initialValue={'Hello Kanri team\n\nKanri makes docs easy.\n'}
        onChange={onChange}
        spaceId="sp-1"
        nodeId="nd-1"
      />,
    )

    // Permanent toolbar and all core controls are immediately discoverable
    expect(screen.getByTestId('wysiwyg-format-toolbar')).toBeVisible()
    expect(screen.getByTestId('wysiwyg-toolbar-insert-btn')).toBeVisible()
    expect(screen.getByTestId('wysiwyg-style-h1')).toBeInTheDocument()
    expect(screen.getByTestId('wysiwyg-btn-bold')).toBeVisible()
    expect(screen.getByTestId('wysiwyg-btn-clear-format')).toBeVisible()
    expect(screen.getByTestId('wysiwyg-btn-table')).toBeInTheDocument()
    expect(screen.getByTestId('wysiwyg-btn-callout')).toBeInTheDocument()
    expect(screen.getByTestId('wysiwyg-btn-mermaid')).toBeInTheDocument()
    expect(screen.getByTestId('wysiwyg-btn-math')).toBeInTheDocument()
    expect(screen.getByTestId('wysiwyg-btn-upload')).toBeInTheDocument()

    // Bottom live status bar reports real word count
    expect(screen.getByTestId('wysiwyg-status-bar')).toHaveTextContent('7')

    // Click Find & Replace button, verify match count and Replace All
    fireEvent.click(screen.getByTestId('wysiwyg-btn-find-replace'))
    expect(screen.getByTestId('wysiwyg-find-replace-bar')).toBeVisible()
    fireEvent.change(screen.getByTestId('wysiwyg-find-input'), { target: { value: 'Kanri' } })
    expect(screen.getByTestId('wysiwyg-find-count')).toHaveTextContent('1 / 2')
    fireEvent.change(screen.getByTestId('wysiwyg-replace-input'), { target: { value: 'Wiki' } })
    fireEvent.click(screen.getByTestId('wysiwyg-replace-all-btn'))
    expect(onChange).toHaveBeenCalledWith(expect.stringContaining('Hello Wiki team'))
    expect(onChange).toHaveBeenCalledWith(expect.stringContaining('Wiki makes docs easy.'))

    // Pure mouse click inserts a real table into the document
    fireEvent.click(screen.getByTestId('wysiwyg-btn-table'))
    const lastSaved = onChange.mock.calls[onChange.mock.calls.length - 1]![0] as string
    expect(lastSaved).toContain('| --- |')
  })
})
