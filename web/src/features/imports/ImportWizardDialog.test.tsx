import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as importsAPI from '@/lib/api/imports'
import { ImportWizardDialog } from './ImportWizardDialog'

vi.mock('@/lib/api/imports', () => ({
  listSpaceImportJobs: vi.fn(),
  uploadImportArchiveAndStart: vi.fn(),
  getSpaceImportJob: vi.fn(),
  cancelSpaceImportJob: vi.fn(),
}))

describe('ImportWizardDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(importsAPI.listSpaceImportJobs).mockResolvedValue({
      items: [
        {
          importId: 'imp-prev',
          spaceId: 'sp-1',
          format: 'notion',
          sourceBlobHash: 'abc',
          sourceFilename: 'prev-export.zip',
          conflictPolicy: 'rename',
          status: 'succeeded',
          progressPct: 100,
        },
      ],
    })
    vi.mocked(importsAPI.uploadImportArchiveAndStart).mockResolvedValue({
      importId: 'imp-new',
      spaceId: 'sp-1',
      format: 'confluence',
      sourceBlobHash: 'def',
      sourceFilename: 'wiki.zip',
      conflictPolicy: 'rename',
      status: 'succeeded',
      progressPct: 100,
      report: { createdFolders: 2, createdDocs: 15, rewrittenLinks: 7, skippedFiles: 0 },
    })
  })

  it('lists history, uploads selected archive, and renders completion report', async () => {
    const user = userEvent.setup()
    const onCompleted = vi.fn()
    render(
      <ImportWizardDialog
        open
        onOpenChange={() => {}}
        spaceId="sp-1"
        onCompleted={onCompleted}
      />,
    )

    await waitFor(() => {
      expect(screen.getByTestId('import-history-imp-prev')).toBeInTheDocument()
    })

    await user.selectOptions(screen.getByTestId('import-format-select'), 'confluence')
    const file = new File(['zip-bytes'], 'wiki.zip', { type: 'application/zip' })
    await user.upload(screen.getByTestId('import-file-input'), file)
    await user.click(screen.getByTestId('import-start-btn'))

    await waitFor(() => {
      expect(importsAPI.uploadImportArchiveAndStart).toHaveBeenCalledWith(
        expect.objectContaining({
          spaceId: 'sp-1',
          format: 'confluence',
          conflictPolicy: 'rename',
        }),
      )
      expect(screen.getByTestId('import-active-job')).toBeInTheDocument()
      expect(onCompleted).toHaveBeenCalled()
    })
  })
})
