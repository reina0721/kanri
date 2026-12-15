import {
  addUploadPlaceholder,
  getUploadPlaceholderPos,
  removeUploadPlaceholder,
  updateUploadPlaceholder,
  uploadPlaceholderExtension,
} from '@/features/editor/uploadPlaceholderExtension'
import { useEditorFileUpload } from '@/features/editor/useEditorFileUpload'
import {
  extractClipboardFiles,
  formatSemanticClipboardFilename,
  hasExternalFiles,
} from '@/lib/upload/fileDropPaste'
import i18n from '@/lib/i18n'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mockUploadAsset = vi.fn()
vi.mock('@/lib/api/assets', () => ({
  uploadAsset: (...args: unknown[]) => mockUploadAsset(...args),
}))

describe('Unified editor upload & CodeMirror 6 placeholder extension', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en')
    mockUploadAsset.mockReset()
  })

  it('renames generic clipboard screenshots semantically while keeping real filenames', () => {
    const fixedDate = new Date(2026, 11, 15, 9, 5, 7)
    const generic = new File(['abc'], 'image.png', { type: 'image/png' })
    const renamed = formatSemanticClipboardFilename(generic, 0, fixedDate)
    expect(renamed.name).toBe('screenshot-20261215-090507.png')

    const second = formatSemanticClipboardFilename(generic, 1, fixedDate)
    expect(second.name).toBe('screenshot-20261215-090507-2.png')

    const named = new File(['abc'], 'architecture-diagram.png', { type: 'image/png' })
    expect(formatSemanticClipboardFilename(named, 0, fixedDate).name).toBe(
      'architecture-diagram.png',
    )
  })

  it('distinguishes external Files drag transfers from internal text drags', () => {
    expect(hasExternalFiles({ types: ['Files'], files: [] } as unknown as DataTransfer)).toBe(true)
    expect(hasExternalFiles({ types: ['text/plain'], files: [] } as unknown as DataTransfer)).toBe(
      false,
    )
    const file = new File(['x'], 'image.png', { type: 'image/png' })
    const extracted = extractClipboardFiles({
      items: [{ kind: 'file', getAsFile: () => file }],
      files: [],
    } as unknown as DataTransfer)
    expect(extracted).toHaveLength(1)
    expect(extracted[0]!.name).toMatch(/^screenshot-\d{8}-\d{6}\.png$/)
  })

  it('tracks CM6 upload placeholder position across concurrent document edits without polluting doc text', () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const view = new EditorView({
      state: EditorState.create({
        doc: 'Hello world',
        extensions: [uploadPlaceholderExtension],
      }),
      parent: container,
    })

    view.dispatch({
      effects: addUploadPlaceholder.of({
        id: 'u1',
        pos: 5,
        filename: 'shot.png',
        progress: 20,
        cancelLabel: 'Cancel',
      }),
    })
    expect(view.state.doc.toString()).toBe('Hello world')
    expect(getUploadPlaceholderPos(view.state, 'u1')).toBe(5)

    // User or Yjs peer inserts 6 chars BEFORE the placeholder
    view.dispatch({ changes: { from: 0, insert: 'Intro ' } })
    expect(getUploadPlaceholderPos(view.state, 'u1')).toBe(11)

    view.dispatch({ effects: updateUploadPlaceholder.of({ id: 'u1', progress: 80 }) })
    expect(getUploadPlaceholderPos(view.state, 'u1')).toBe(11)

    view.dispatch({ effects: removeUploadPlaceholder.of({ id: 'u1' }) })
    expect(getUploadPlaceholderPos(view.state, 'u1')).toBeNull()

    view.destroy()
    container.remove()
  })

  it('prevents default on external file dragover, blocks code mode & missing upload permission, and inserts markdown on upload', async () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const view = new EditorView({
      state: EditorState.create({
        doc: 'Start ',
        extensions: [uploadPlaceholderExtension],
      }),
      parent: container,
    })
    const editorViewRef = { current: view }
    const onDocChange = vi.fn()

    // 1. Code mode (disabled=true) must NOT intercept dragover or upload
    const codeHook = renderHook(() =>
      useEditorFileUpload({
        editorViewRef,
        destination: { spaceId: 'sp1' },
        maxAssetUploadSizeBytes: 1024 * 1024,
        disabled: true,
        canUpload: true,
        onDocChange,
      }),
    )
    const codePrevent = vi.fn()
    codeHook.result.current.handleDragOver({
      preventDefault: codePrevent,
      stopPropagation: vi.fn(),
      dataTransfer: { types: ['Files'], dropEffect: '' },
    } as unknown as React.DragEvent<HTMLDivElement>)
    expect(codePrevent).not.toHaveBeenCalled()

    // 2. Missing canUpload permission aborts before calling uploadAsset
    const noPermHook = renderHook(() =>
      useEditorFileUpload({
        editorViewRef,
        destination: { spaceId: 'sp1' },
        maxAssetUploadSizeBytes: 1024 * 1024,
        disabled: false,
        canUpload: false,
        onDocChange,
      }),
    )
    await act(async () => {
      await noPermHook.result.current.uploadFileToEditor(
        new File(['img'], 'a.png', { type: 'image/png' }),
      )
    })
    expect(mockUploadAsset).not.toHaveBeenCalled()

    // 3. Enabled markdown mode: dragover prevents default & upload inserts markdown at mapped pos
    mockUploadAsset.mockResolvedValue({
      file: 'kanri://space/sp1/node/n99',
      name: 'diagram.png',
    })
    const mdHook = renderHook(() =>
      useEditorFileUpload({
        editorViewRef,
        destination: { spaceId: 'sp1' },
        maxAssetUploadSizeBytes: 1024 * 1024,
        disabled: false,
        canUpload: true,
        onDocChange,
      }),
    )
    const mdPrevent = vi.fn()
    const dt = { types: ['Files'], dropEffect: '' }
    mdHook.result.current.handleDragOver({
      preventDefault: mdPrevent,
      stopPropagation: vi.fn(),
      dataTransfer: dt,
    } as unknown as React.DragEvent<HTMLDivElement>)
    expect(mdPrevent).toHaveBeenCalledTimes(1)
    expect(dt.dropEffect).toBe('copy')

    await act(async () => {
      await mdHook.result.current.uploadFileToEditor(
        new File(['img'], 'diagram.png', { type: 'image/png' }),
        6,
      )
    })
    expect(mockUploadAsset).toHaveBeenCalledTimes(1)
    expect(view.state.doc.toString()).toContain('![diagram.png](kanri://space/sp1/node/n99)')
    expect(onDocChange).toHaveBeenCalledTimes(1)

    view.destroy()
    container.remove()
  })
})
