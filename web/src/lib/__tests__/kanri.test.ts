import { describe, expect, it } from 'vitest'
import { unwrapList } from '@/lib/api/client'
import {
  ALL_CAPABILITIES,
  hasCapability,
  isEditableTextFile,
  isMarkdownFile,
} from '@/lib/capabilities'
import { validateWindowsFilename } from '@/lib/windowsFilename'

describe('Kanri web domain helpers', () => {
  it('validates Windows-safe filenames strictly', () => {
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
    expect(validateWindowsFilename('nul')).toBe('reservedName')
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
  })

  it('unwraps both bare arrays and { items } list envelopes', () => {
    expect(unwrapList([1, 2, 3])).toEqual([1, 2, 3])
    expect(unwrapList({ items: ['a', 'b'] })).toEqual(['a', 'b'])
    expect(unwrapList(null)).toEqual([])
  })
})
