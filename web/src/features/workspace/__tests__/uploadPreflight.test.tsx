import { UploadPreflightDialog } from '@/features/workspace/UploadPreflightDialog'
import type { Space } from '@kanri/contracts-sdk'
import { useUserSettingsStore } from '@/stores/userSettings'
import { DEFAULT_UPLOAD_IGNORE_CONFIG } from '@/lib/upload/ignoreRules'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const MOCK_SPACE: Space = {
  spaceId: 'sp-test',
  slug: 'docs',
  name: 'Engineering Wiki',
  headRevision: 1,
  aclEpoch: 1,
  trashRetentionDays: 30,
  watermarkEnabled: false,
  ownerAccountId: 'acc-1',
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: ['browse', 'preview', 'download', 'create', 'edit'],
  uploadIgnorePatterns: 'blocked-by-space.key\n',
  uploadIgnoreEnforced: true,
}

describe('UploadPreflightDialog', () => {
  beforeEach(() => {
    useUserSettingsStore.setState({
      uploadIgnore: { ...DEFAULT_UPLOAD_IGNORE_CONFIG },
    })
  })

  it('separates allowed files from ignored/secret files, enforces space guardrails, and confirms selected subset', () => {
    const onConfirm = vi.fn()
    const onOpenChange = vi.fn()
    const entries = [
      { file: new File(['# Hello'], 'README.md', { type: 'text/markdown' }), relativeDir: 'repo' },
      { file: new File(['SECRET=1'], '.env', { type: 'text/plain' }), relativeDir: 'repo' },
      { file: new File(['key'], 'blocked-by-space.key', { type: 'text/plain' }), relativeDir: 'repo' },
      { file: new File(['bin'], 'index.js', { type: 'text/javascript' }), relativeDir: 'repo/node_modules/pkg' },
    ]

    render(
      <UploadPreflightDialog
        open
        onOpenChange={onOpenChange}
        space={MOCK_SPACE}
        payload={{
          entries,
          prunedDirs: [],
          localIgnoreFiles: [],
          hasDirectory: true,
        }}
        onConfirmUpload={onConfirm}
      />,
    )

    expect(screen.getByTestId('upload-preflight-dialog')).toBeInTheDocument()
    // Only README.md is initially selected; .env, blocked-by-space.key, and node_modules are ignored
    expect(screen.getByTestId('preflight-upload-count').textContent).toContain('1')
    expect(screen.getByTestId('preflight-ignored-count').textContent).toContain('3')

    // Enforced space-ignored file checkbox must be disabled for non-admin contributor
    const enforcedCheck = screen.getByTestId('preflight-check-repo/blocked-by-space.key')
    expect(enforcedCheck).toBeDisabled()

    // Confirm uploads only the allowed file
    fireEvent.click(screen.getByTestId('preflight-confirm-upload-btn'))
    expect(onConfirm).toHaveBeenCalledTimes(1)
    expect(onConfirm.mock.calls[0]?.[0]).toHaveLength(1)
    expect(onConfirm.mock.calls[0]?.[0]?.[0]?.file.name).toBe('README.md')
  })
})
