import { KanriApiError, unwrapList } from '@/lib/api/client'
import {
  isApprovalRequiredError,
  isConflictError,
  isNodeLockedError,
  isQuotaExceededError,
  isStepUpRequiredError,
  mapApiError,
} from '@/lib/api/errors'
import {
  ALL_CAPABILITIES,
  getCodeLanguage,
  hasCapability,
  isCsvFile,
  isEditableTextFile,
  isImageFile,
  isMarkdownFile,
  isOfficeFile,
} from '@/lib/capabilities'
import { formatDateTime, formatRelativeTime, parseTimestamp } from '@/lib/dateLocale'
import { sanitizeFilename, validateWindowsFilename } from '@/lib/windowsFilename'
import { describe, expect, it } from 'vitest'

describe('Kanri web domain helpers', () => {
  it('validates Windows-safe filenames strictly including trimmed reserved stems', () => {
    expect(validateWindowsFilename('产品需求文档.md')).toBeNull()
    expect(validateWindowsFilename('Q3-Report_v2.pdf')).toBeNull()
    expect(validateWindowsFilename('')).toBe('empty')
    expect(validateWindowsFilename('   ')).toBe('empty')
    expect(validateWindowsFilename('.')).toBe('dotSegment')
    expect(validateWindowsFilename('..')).toBe('dotSegment')
    expect(validateWindowsFilename('bad:name.md')).toBe('illegalChar')
    expect(validateWindowsFilename('bad/name.md')).toBe('illegalChar')
    expect(validateWindowsFilename('trailing-space ')).toBe('trailingDotOrSpace')
    expect(validateWindowsFilename('trailing-dot.')).toBe('trailingDotOrSpace')
    expect(validateWindowsFilename('CON.txt')).toBe('reservedName')
    expect(validateWindowsFilename('CON .txt')).toBe('reservedName')
    expect(validateWindowsFilename('nul')).toBe('reservedName')
  })

  it('sanitizes unsafe filenames into valid Windows-safe names', () => {
    expect(validateWindowsFilename(sanitizeFilename('CON.txt'))).toBeNull()
    expect(validateWindowsFilename(sanitizeFilename('report:2026/Q3?.pdf'))).toBeNull()
    expect(validateWindowsFilename(sanitizeFilename('trailing...   '))).toBeNull()
    expect(validateWindowsFilename(sanitizeFilename('..'))).toBeNull()
  })

  it('checks all 12 atomic capabilities and file type detectors', () => {
    expect(ALL_CAPABILITIES).toHaveLength(12)
    expect(hasCapability(['browse', 'preview'], 'preview')).toBe(true)
    expect(hasCapability(['browse', 'preview'], 'download')).toBe(false)
    expect(hasCapability(undefined, 'browse')).toBe(false)

    expect(isMarkdownFile('README.md')).toBe(true)
    expect(isMarkdownFile('notes.txt')).toBe(false)
    expect(isEditableTextFile('config.yaml')).toBe(true)
    expect(isEditableTextFile('diagram.png', 'image/png')).toBe(false)

    // SVG routes to image preview rather than text editor
    expect(isImageFile('logo.svg')).toBe(true)
    expect(isEditableTextFile('logo.svg')).toBe(false)

    expect(isCsvFile('metrics.csv')).toBe(true)
    expect(isCsvFile('export.tsv')).toBe(true)
    expect(isOfficeFile('deck.pptx')).toBe(true)
    expect(isOfficeFile('sheet.xlsx')).toBe(true)
    expect(isOfficeFile('spec.docx')).toBe(true)
    expect(getCodeLanguage('service.ts')).toBe('typescript')
    expect(getCodeLanguage('manifest.yaml')).toBe('yaml')
    expect(getCodeLanguage('main.go')).toBe('go')
  })

  it('parses and formats both RFC3339 strings and Unix ms timestamps safely', () => {
    const fromIso = parseTimestamp('2026-12-08T10:00:00Z')
    expect(fromIso).toBeInstanceOf(Date)
    expect(fromIso?.toISOString()).toBe('2026-12-08T10:00:00.000Z')

    const ms = Date.UTC(2026, 11, 8, 10, 0, 0)
    const fromNum = parseTimestamp(ms)
    expect(fromNum?.getTime()).toBe(ms)

    expect(parseTimestamp(0)).toBeNull()
    expect(parseTimestamp('not-a-date')).toBeNull()
    expect(parseTimestamp(null)).toBeNull()

    expect(formatDateTime(ms, 'en')).toContain('2026')
    expect(formatRelativeTime(Date.now() - 60_000, 'en')).toBeTruthy()
    expect(formatRelativeTime(null, 'en')).toBe('')
  })

  it('maps enterprise policy and conflict API errors cleanly', () => {
    const stepUp = new KanriApiError(403, 'spaces.step_up_required', 'Step up required')
    expect(isStepUpRequiredError(stepUp)).toBe(true)

    const locked = new KanriApiError(423, 'spaces.node_locked', 'Locked')
    expect(isNodeLockedError(locked)).toBe(true)
    expect(mapApiError(locked).code).toBe('spaces.node_locked')

    const checkoutLockConflict = new KanriApiError(409, 'locks.conflict', 'Checked out by another user')
    expect(isNodeLockedError(checkoutLockConflict)).toBe(true)
    expect(mapApiError(checkoutLockConflict)).toEqual({
      message: 'Checked out by another user',
      code: 'locks.conflict',
      status: 409,
    })

    const collabLockConflict = new KanriApiError(
      409,
      'collab.lock_conflict',
      'File is exclusively checked out by another user',
    )
    expect(isNodeLockedError(collabLockConflict)).toBe(true)
    expect(mapApiError(collabLockConflict)).toEqual({
      message: 'File is exclusively checked out by another user',
      code: 'collab.lock_conflict',
      status: 409,
    })

    const conflict = new KanriApiError(409, 'spaces.version_conflict', 'Conflict')
    expect(isConflictError(conflict)).toBe(true)

    const approval = new KanriApiError(403, 'spaces.approval_required', 'Approval required')
    expect(isApprovalRequiredError(approval)).toBe(true)

    const collabApproval = new KanriApiError(409, 'collab.approval_required', 'Approval required')
    expect(isApprovalRequiredError(collabApproval)).toBe(true)

    const quota = new KanriApiError(507, 'spaces.quota_exceeded', 'Quota exceeded')
    expect(isQuotaExceededError(quota)).toBe(true)
  })

  it('unwraps both bare arrays and { items } list envelopes', () => {
    expect(unwrapList([1, 2, 3])).toEqual([1, 2, 3])
    expect(unwrapList({ items: ['a', 'b'] })).toEqual(['a', 'b'])
    expect(unwrapList(null)).toEqual([])
  })
})
