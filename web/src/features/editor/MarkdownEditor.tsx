import type { KanriYjsProvider } from '@/features/collab/yjsProvider'
import { useDebounce } from '@/lib/useDebounce'
import { useIsMobile } from '@/lib/useIsMobile'
import { redo, redoDepth, undo, undoDepth } from '@codemirror/commands'
import type { Extension } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { yUndoManagerKeymap } from 'y-codemirror.next'
import { Code2, Eye, Upload } from 'lucide-react'
import {
  forwardRef,
  JSX,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import MarkdownPreview from '../preview/MarkdownPreview'
import { StructuredTextPreview } from '../preview/StructuredTextPreview'
import MarkdownCodeEditor from './MarkdownCodeEditor'
import MarkdownToolbar from './MarkdownToolbar'
import {
  insertHeadingAtStart,
  insertLinePrefix,
  insertWrappedText,
  replaceFilenameInText,
} from './editorCommands'
import type { EditorLanguageId } from './languageRegistry'

import { useSiteConfigStore } from '@/stores/siteConfig'
import { useEditorStore } from '@/stores/editor'
import { useUserSettingsStore } from '@/stores/userSettings'
import type { NodeLink } from '@kanri/contracts-sdk'
import { toast } from 'sonner'
import { useEditorFileUpload } from './useEditorFileUpload'
import { usePreviewScrollSync } from './usePreviewScrollSync'
import {
  MAX_EDITOR_PANE_WIDTH,
  MIN_EDITOR_PANE_WIDTH,
  useSplitPaneResize,
} from './useSplitPaneResize'
import { htmlToMarkdown } from './htmlToMarkdown'
import { uploadInlineDataUriImages } from './pasteImageUpload'

export type MarkdownEditorRef = {
  insertAtCursor: (text: string) => void
  getMarkdown: () => string
  insertWrappedText: (before: string, after?: string) => void
  insertHeading: (level: 1 | 2 | 3) => void
  insertLinePrefix: (prefix: string) => void
  replaceSelection: (text: string) => void
  replaceFilenameInMarkdown?: (before: string, after: string) => void
  editorViewRef: React.RefObject<EditorView | null>
  focus: () => void
  undo: () => void
  redo: () => void
  canUndo: () => boolean
  canRedo: () => boolean
  pasteRich: () => Promise<void>
  pastePlain: () => Promise<void>
}

type Props = {
  initialValue?: string
  onChange: (newValue: string) => void
  nodeId: string
  spaceId: string
  parentId?: string
  spaceFileLimit?: number
  path?: string
  mode?: 'markdown' | 'code'
  filename?: string
  splitPreviewKind?: 'markdown' | 'structured' | 'none'
  forceShowPreview?: boolean
  language?: EditorLanguageId | string
  mimeType?: string
  /**
   * Mode-aware collaboration provider from `domains/collab/engine`.
   * Activates CodeMirror `Y.Text("codemirror")` sync only when `mode === 'code'`.
   */
  collabProvider?: KanriYjsProvider | null
  /**
   * @deprecated Prefer `collabProvider` (explicit `mode === 'code'`).
   * Retained for backward compatibility with callers that pre-build `yCollab`.
   */
  collabExtension?: Extension | null
  canUpload?: boolean
  outgoingLinks?: NodeLink[]
}

const MarkdownEditor = (
  {
    initialValue = '',
    onChange,
    nodeId,
    spaceId,
    parentId,
    spaceFileLimit,
    path,
    mode = 'markdown',
    filename,
    splitPreviewKind,
    forceShowPreview,
    language = 'markdown',
    mimeType,
    collabProvider = null,
    collabExtension = null,
    canUpload = true,
    outgoingLinks,
  }: Props,
  ref: React.ForwardedRef<MarkdownEditorRef>,
) => {
  const { t } = useTranslation('editor')
  const isCodeMode = mode === 'code'
  const activeCodeCollab =
    collabProvider && collabProvider.mode === 'code' ? collabProvider : null
  const hasMismatchedCollab = Boolean(collabProvider && collabProvider.mode !== 'code')
  const isCollabSession = Boolean(collabProvider || collabExtension)
  const [canUndoState, setCanUndoState] = useState(false)
  const [canRedoState, setCanRedoState] = useState(false)
  const [isCollabReadOnly, setIsCollabReadOnly] = useState<boolean>(() => {
    if (hasMismatchedCollab) return true
    if (!activeCodeCollab) return false
    const snap = activeCodeCollab.getStatus()
    return !snap.synced || snap.readOnly || snap.revoked
  })

  const editorViewRef = useRef<EditorView | null>(null)
  const attachmentTriggerRef = useRef<(() => void) | null>(null)
  const destination = useMemo(() => ({ spaceId, parentId }), [spaceId, parentId])

  const [markdown, setMarkdown] = useState(() =>
    activeCodeCollab ? activeCodeCollab.getText() : initialValue,
  )
  const debouncedPreview = useDebounce(markdown, 100)
  const isMobile = useIsMobile()
  const globalFileLimit = useSiteConfigStore(s => s.config.storage.globalMaxFileBytes)
  const maxAssetUploadSizeBytes = Math.min(spaceFileLimit || Infinity, globalFileLimit || Infinity)
  const preferredEditorMode = useUserSettingsStore((s) => s.editorMode)

  const {
    previewStacked,
    setPreviewVisible,
    togglePreviewLayout,
    lineWrap,
    spellcheck,
  } = useEditorStore()

  const [showPreview, setShowPreview] = useState<boolean>(
    () => preferredEditorMode !== 'markdown',
  )

  useEffect(() => {
    const nextVisible = preferredEditorMode !== 'markdown'
    setShowPreview(nextVisible)
    setPreviewVisible(nextVisible)
  }, [preferredEditorMode, setPreviewVisible])

  const togglePreview = useCallback(() => {
    setShowPreview((prev) => {
      const next = !prev
      setPreviewVisible(next)
      return next
    })
  }, [setPreviewVisible])

  const [activeTab, setActiveTab] = useState<'editor' | 'preview'>('editor')

  const effectiveSplitKind =
    splitPreviewKind ?? (isCodeMode ? 'none' : 'markdown')
  const effectiveShowPreview =
    effectiveSplitKind === 'none'
      ? false
      : forceShowPreview !== undefined
        ? forceShowPreview
        : showPreview

  const {
    desktopSplitRef,
    editorPaneWidth,
    isResizingSplit,
    handleSplitResize,
  } = useSplitPaneResize({ isMobile, showPreview: effectiveShowPreview, previewStacked })

  const { setPreviewRef, onCursorLineChange } = usePreviewScrollSync({
    editorViewRef,
    showPreview: effectiveShowPreview,
    previewContent: debouncedPreview,
  })

  useEffect(() => {
    if (hasMismatchedCollab) {
      setIsCollabReadOnly(true)
      return
    }
    if (!activeCodeCollab) {
      setIsCollabReadOnly(false)
      return
    }
    return activeCodeCollab.subscribeStatus((snap) => {
      setIsCollabReadOnly(!snap.synced || snap.readOnly || snap.revoked)
    })
  }, [activeCodeCollab, hasMismatchedCollab])

  // syncFromView pushes the view's document into local preview state and, outside
  // collaborative sessions, notifies the parent local-draft handler.
  const syncFromView = useCallback(
    (view: EditorView) => {
      const newDoc = view.state.doc.toString()
      setMarkdown(newDoc)
      if (!isCollabSession) {
        onChange(newDoc)
      }
    },
    [isCollabSession, onChange],
  )

  const {
    dragActive,
    handlePaste,
    handleDragEnter,
    handleDragOver,
    handleDragLeave,
    handleDrop,
    uploadFileToEditor,
  } = useEditorFileUpload({
    editorViewRef,
    destination,
    maxAssetUploadSizeBytes,
    disabled: isCodeMode || isCollabReadOnly,
    canUpload,
    onDocChange: syncFromView,
  })

  useEffect(() => {
    if (activeCodeCollab) {
      setMarkdown(activeCodeCollab.getText())
      return
    }
    if (!collabProvider) {
      setMarkdown(initialValue)
    }
  }, [activeCodeCollab, collabProvider, initialValue])

  const handleEditorChange = useCallback(
    (val: string) => {
      setMarkdown(val)
      if (!isCollabSession) {
        onChange(val)
      }
    },
    [isCollabSession, onChange],
  )

  // Rich paste (HTML → Markdown) is only reachable via Ctrl/Cmd+Shift+V and the
  // toolbar/dropdown buttons for now — plain Ctrl/Cmd+V stays default browser
  // paste while rich paste is being tested. See MarkdownCodeEditor's
  // Shift-Mod-v keymap, which calls this same callback.
  const pasteRich = useCallback(async () => {
    const startView = editorViewRef.current
    if (!startView || startView.state.readOnly) return
    let md: string | null = null
    try {
      if (typeof navigator.clipboard.read === 'function') {
        const items = await navigator.clipboard.read()
        for (const item of items) {
          if (item.types.includes('text/html')) {
            const blob = await item.getType('text/html')
            md = htmlToMarkdown(await blob.text()) || null
            break
          }
        }
        // Reuse the same clipboard read for the plain-text fallback instead
        // of issuing a second navigator.clipboard call, which can trigger a
        // second permission prompt for the same paste action.
        if (!md) {
          for (const item of items) {
            if (item.types.includes('text/plain')) {
              const blob = await item.getType('text/plain')
              md = (await blob.text()) || null
              break
            }
          }
        }
      }
    } catch {
      // clipboard-read permission denied or API unavailable — fall through to readText
    }
    if (!md) {
      try {
        md = (await navigator.clipboard.readText()) || null
      } catch {
        toast.error(t('toolbar.pasteClipboardError'))
        return
      }
    }
    if (!md) return
    if (canUpload) {
      md = await uploadInlineDataUriImages(
        md,
        destination,
        maxAssetUploadSizeBytes,
        ({ failed }) => {
          if (failed > 0) {
            toast.warning(t('markdownEditor.partialInlineImagesFailed', { count: failed }))
          }
        },
      )
    }
    // Re-read after awaits: the editor may have been destroyed, or replaced
    // by a different page's editor (navigation during the async clipboard
    // read), while this was pending — only proceed if it's still the same
    // live view the paste was initiated on.
    const view = editorViewRef.current
    if (!view || view !== startView || view.state.readOnly) return
    const sel = view.state.selection.main
    view.dispatch({
      changes: { from: sel.from, to: sel.to, insert: md },
      selection: { anchor: sel.from + md.length },
    })
    syncFromView(view)
    view.focus()
  }, [canUpload, maxAssetUploadSizeBytes, destination, syncFromView, t])

  const pastePlain = useCallback(async () => {
    const startView = editorViewRef.current
    if (!startView || startView.state.readOnly) return
    let text: string
    try {
      text = await navigator.clipboard.readText()
    } catch {
      toast.error(t('toolbar.pasteClipboardError'))
      return
    }
    if (!text) return
    // Re-read after await: the editor may have been destroyed, or replaced
    // by a different page's editor (navigation during the async clipboard
    // read), while this was pending — only proceed if it's still the same
    // live view the paste was initiated on.
    const view = editorViewRef.current
    if (!view || view !== startView || view.state.readOnly) return
    const sel = view.state.selection.main
    view.dispatch({
      changes: { from: sel.from, to: sel.to, insert: text },
      selection: { anchor: sel.from + text.length },
    })
    syncFromView(view)
    view.focus()
  }, [syncFromView, t])

  useImperativeHandle(ref, () => ({
    insertAtCursor: (text: string) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      const { from } = view.state.selection.main
      view.dispatch({
        changes: { from, insert: text },
        selection: { anchor: from + text.length },
      })
      syncFromView(view)
      editorViewRef.current?.focus()
    },
    insertWrappedText: (before: string, after = before) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      insertWrappedText(view, before, after)
      syncFromView(view)
      editorViewRef.current?.focus()
    },
    replaceSelection: (text: string) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      const { from, to } = view.state.selection.main
      view.dispatch({
        changes: { from, to, insert: text },
        selection: { anchor: from + text.length },
      })
      syncFromView(view)
      editorViewRef.current?.focus()
    },
    insertHeading: (level: 1 | 2 | 3) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      insertHeadingAtStart(view, level)
      syncFromView(view)
      editorViewRef.current?.focus()
    },
    insertLinePrefix: (prefix: string) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      insertLinePrefix(view, prefix)
      syncFromView(view)
      editorViewRef.current?.focus()
    },
    replaceFilenameInMarkdown: (before: string, after: string) => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      const docText = view.state.doc.toString()

      const updatedText = replaceFilenameInText(docText, before, after)

      // Replace the entire document content
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: updatedText },
      })

      setMarkdown(updatedText)
      if (!isCollabSession) {
        onChange(updatedText)
      }
    },
    editorViewRef: editorViewRef,
    getMarkdown: () => editorViewRef.current?.state.doc.toString() || '',
    focus: () => editorViewRef.current?.focus(),
    canUndo: () => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return false
      if (activeCodeCollab) {
        return activeCodeCollab.undoManager.canUndo()
      }
      if (collabProvider || collabExtension) {
        return false
      }
      return undoDepth(view.state) > 0
    },
    canRedo: () => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return false
      if (activeCodeCollab) {
        return activeCodeCollab.undoManager.canRedo()
      }
      if (collabProvider || collabExtension) {
        return false
      }
      return redoDepth(view.state) > 0
    },
    undo: () => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      if (activeCodeCollab) {
        activeCodeCollab.undoManager.undo()
        return
      }
      if (collabExtension) {
        const yUndo = yUndoManagerKeymap.find((k) => k.key === 'Mod-z')?.run
        try {
          yUndo?.(view)
        } catch {
          // Extension may omit yUndoManagerFacet
        }
        return
      }
      if (!collabProvider) {
        undo(view)
      }
    },
    redo: () => {
      const view = editorViewRef.current
      if (!view || view.state.readOnly) return
      if (activeCodeCollab) {
        activeCodeCollab.undoManager.redo()
        return
      }
      if (collabExtension) {
        const yRedo = yUndoManagerKeymap.find((k) => k.key === 'Mod-y')?.run
        try {
          yRedo?.(view)
        } catch {
          // Extension may omit yUndoManagerFacet
        }
        return
      }
      if (!collabProvider) {
        redo(view)
      }
    },
    pasteRich,
    pastePlain,
  }))

  const handleHistoryChange = useCallback((u: boolean, r: boolean) => {
    setCanUndoState(u)
    setCanRedoState(r)
  }, [])

  const registerAttachmentTrigger = useCallback((trigger: (() => void) | null) => {
    attachmentTriggerRef.current = trigger
  }, [])

  const triggerAttachment = useCallback(() => {
    attachmentTriggerRef.current?.()
  }, [])

  const renderToolbar = useCallback((): JSX.Element | null => {
    if (isCodeMode) return null
    return (
      <MarkdownToolbar
        editorRef={ref as React.RefObject<MarkdownEditorRef>}
        uploadFile={uploadFileToEditor}
        onTogglePreview={togglePreview}
        onTogglePreviewLayout={togglePreviewLayout}
        previewVisible={showPreview}
        previewStacked={previewStacked}
        canUndo={canUndoState}
        canRedo={canRedoState}
        registerAttachmentTrigger={registerAttachmentTrigger}
      />
    )
  }, [
    isCodeMode,
    uploadFileToEditor,
    ref,
    showPreview,
    previewStacked,
    togglePreview,
    togglePreviewLayout,
    canUndoState,
    canRedoState,
    registerAttachmentTrigger,
  ])

  const renderEditor = useCallback(
    (toolbar: boolean = true): JSX.Element => {
      return (
        <>
          {toolbar && renderToolbar()}
          <MarkdownCodeEditor
            initialValue={markdown}
            resetKey={nodeId}
            language={language}
            mimeType={mimeType}
            onChange={handleEditorChange}
            onCursorLineChange={onCursorLineChange}
            onHistoryChange={handleHistoryChange}
            editorViewRef={editorViewRef}
            lineWrap={lineWrap}
            spellcheck={isCodeMode ? false : spellcheck}
            onPasteRich={isCodeMode ? undefined : pasteRich}
            collabProvider={collabProvider}
            collabExtension={collabExtension}
            onTriggerAttachment={isCodeMode ? undefined : triggerAttachment}
            allowFileDrop={!isCodeMode && !isCollabReadOnly}
          />
        </>
      )
    },
    [
      collabExtension,
      collabProvider,
      handleEditorChange,
      handleHistoryChange,
      isCodeMode,
      isCollabReadOnly,
      language,
      markdown,
      mimeType,
      nodeId,
      pasteRich,
      lineWrap,
      spellcheck,
      onCursorLineChange,
      renderToolbar,
      triggerAttachment,
    ],
  )

  const renderPreview = useCallback((): JSX.Element => {
    return (
      <div
        ref={setPreviewRef}
        className="custom-scrollbar markdown-editor__preview box-border h-full w-full min-w-0 overflow-auto"
        id="markdown-preview-container"
      >
        <div className="p-4">
          {effectiveSplitKind === 'structured' ? (
            <StructuredTextPreview
              name={filename || 'file.txt'}
              mimeType={mimeType}
              content={debouncedPreview}
            />
          ) : (
            <MarkdownPreview
              content={debouncedPreview}
              path={path}
              outgoingLinks={outgoingLinks}
            />
          )}
        </div>
      </div>
    )
  }, [debouncedPreview, effectiveSplitKind, filename, mimeType, setPreviewRef, path, outgoingLinks])

  return (
    <div
      className="markdown-editor relative"
      onPaste={handlePaste}
      onDragEnter={handleDragEnter}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
    >
      {dragActive && !isCodeMode && (
        <div
          className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center rounded-md border-2 border-dashed border-primary bg-primary/10 backdrop-blur-[1px]"
          data-testid="markdown-editor-drop-overlay"
        >
          <div className="flex items-center gap-2 rounded-lg border bg-background/95 px-4 py-2.5 text-sm font-medium text-primary shadow-md">
            <Upload className="size-4" />
            <span>
              {canUpload
                ? t('markdownEditor.dropOverlayHint')
                : t('markdownEditor.uploadNoPermission')}
            </span>
          </div>
        </div>
      )}
      {/* Mobile */}
      {isMobile && (
        <div className="markdown-editor__mobile">
          {/* Mobile Tabs */}
          <div className="markdown-editor__tabs" role="tablist">
            {[
              {
                id: 'editor',
                label: t('markdownEditor.editorTab'),
                icon: <Code2 size={16} />,
              },
              {
                id: 'preview',
                label: t('markdownEditor.previewTab'),
                icon: <Eye size={16} />,
              },
            ].map((tab) => (
              <button
                key={tab.id}
                onClick={() => setActiveTab(tab.id as 'editor' | 'preview')}
                className={
                  activeTab === tab.id
                    ? 'markdown-editor__tab-button markdown-editor__tab-button--active'
                    : 'markdown-editor__tab-button markdown-editor__tab-button--inactive'
                }
              >
                {tab.icon}
                {tab.label}
              </button>
            ))}
          </div>

          {activeTab === 'editor' ? renderToolbar() : null}

          <div className="custom-scrollbar markdown-editor__pane-container">
            <div
              className={
                activeTab === 'editor'
                  ? 'markdown-editor__pane'
                  : 'markdown-editor__pane--hidden'
              }
              key="editor"
            >
              {renderEditor(false)}
            </div>
            <div
              className={
                activeTab === 'preview'
                  ? 'markdown-editor__pane'
                  : 'markdown-editor__pane--hidden'
              }
              key="preview"
            >
              {renderPreview()}
            </div>
          </div>
        </div>
      )}

      {!isMobile && (
        <div className="flex h-full w-full flex-col">
          {renderToolbar()}
          <div
            ref={desktopSplitRef}
            className={
              previewStacked && effectiveShowPreview
                ? 'markdown-editor__stacked-layout'
                : 'flex w-full flex-1 overflow-hidden'
            }
          >
            <div
              className={
                effectiveShowPreview
                  ? previewStacked
                    ? 'custom-scrollbar markdown-editor__editor-pane markdown-editor__editor-pane--stacked'
                    : 'custom-scrollbar markdown-editor__editor-pane markdown-editor__editor-pane--half'
                  : 'custom-scrollbar markdown-editor__editor-pane markdown-editor__editor-pane--full'
              }
              style={
                effectiveShowPreview ? { flex: `0 0 ${editorPaneWidth}%` } : undefined
              }
            >
              {renderEditor(false)}
            </div>

            {effectiveShowPreview && (
              <>
                <div
                  className={
                    previewStacked
                      ? `markdown-editor__divider markdown-editor__divider--stacked ${
                          isResizingSplit
                            ? 'markdown-editor__divider--active'
                            : ''
                        }`
                      : `markdown-editor__divider ${
                          isResizingSplit
                            ? 'markdown-editor__divider--active'
                            : ''
                        }`
                  }
                  id="editor-preview-divider"
                  onMouseDown={handleSplitResize}
                  role="separator"
                  aria-orientation={previewStacked ? 'horizontal' : 'vertical'}
                  aria-label={t('markdownEditor.resizeAriaLabel')}
                  aria-valuemin={MIN_EDITOR_PANE_WIDTH}
                  aria-valuemax={MAX_EDITOR_PANE_WIDTH}
                  aria-valuenow={Math.round(editorPaneWidth)}
                  data-testid="editor-preview-resize-handle"
                />

                <div
                  className={
                    previewStacked
                      ? 'markdown-editor__preview-container markdown-editor__preview-container--stacked'
                      : 'markdown-editor__preview-container'
                  }
                  style={
                    previewStacked
                      ? { flex: '1 1 0', minHeight: 0 }
                      : { flex: '1 1 0', minWidth: 0 }
                  }
                >
                  {renderPreview()}
                </div>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

export default forwardRef<MarkdownEditorRef, Props>(MarkdownEditor)
