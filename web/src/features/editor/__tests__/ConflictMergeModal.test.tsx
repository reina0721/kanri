import { ConflictMergeModal } from '@/features/editor/ConflictMergeModal'
import '@/lib/i18n'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

describe('ConflictMergeModal', () => {
  it('renders side-by-side diff, saves merged content, and validates Save As New File names', async () => {
    const onDiscardAndReload = vi.fn()
    const onSaveMerged = vi.fn().mockResolvedValue(undefined)
    const onSaveAsNewFile = vi.fn().mockResolvedValue(undefined)
    const onOpenChange = vi.fn()

    render(
      <ConflictMergeModal
        open={true}
        onOpenChange={onOpenChange}
        filename="plan.md"
        localDraft={'# Title\nLocal paragraph\n'}
        serverContent={'# Title\nServer paragraph\n'}
        serverVersionNo={4}
        saving={false}
        onDiscardAndReload={onDiscardAndReload}
        onSaveMerged={onSaveMerged}
        onSaveAsNewFile={onSaveAsNewFile}
      />,
    )

    expect(screen.getByTestId('conflict-merge-modal')).toBeInTheDocument()
    expect(screen.getByText(/- Server paragraph/)).toBeInTheDocument()
    expect(screen.getByText(/\+ Local paragraph/)).toBeInTheDocument()

    // Edit merged textarea and save merged
    const textarea = screen.getByRole('textbox')
    fireEvent.change(textarea, { target: { value: '# Title\nCombined paragraph\n' } })

    const saveMergedBtn = screen.getByRole('button', {
      name: /Save Merged Result as Latest|保存合并/i,
    })
    fireEvent.click(saveMergedBtn)
    await waitFor(() => {
      expect(onSaveMerged).toHaveBeenCalledWith('# Title\nCombined paragraph\n')
    })

    // Open Save As New File sub-panel and test Windows filename validation
    const saveAsTrigger = screen.getByRole('button', {
      name: /Save Draft as New File|另存为新文件/i,
    })
    fireEvent.click(saveAsTrigger)

    const nameInput = screen.getByDisplayValue('plan-copy.md')
    fireEvent.change(nameInput, { target: { value: 'CON.md' } })

    const saveAsConfirm = screen.getByRole('button', { name: /^(Save|保存)$/i })
    expect(saveAsConfirm).toBeDisabled()

    fireEvent.change(nameInput, { target: { value: 'plan-merged.md' } })
    expect(saveAsConfirm).not.toBeDisabled()
    fireEvent.click(saveAsConfirm)

    await waitFor(() => {
      expect(onSaveAsNewFile).toHaveBeenCalledWith('plan-merged.md', '# Title\nCombined paragraph\n')
    })
  })
})
