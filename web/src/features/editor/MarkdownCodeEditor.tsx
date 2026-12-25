import type { CollabStatusSnapshot, KanriYjsProvider } from '@/features/collab/yjsProvider'
import {
  autocompletion,
  closeCompletion,
  completionStatus,
} from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, redoDepth, undoDepth } from '@codemirror/commands'
import { bracketMatching, foldGutter, foldKeymap } from '@codemirror/language'
import { openSearchPanel, search, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import { oneDark } from '@codemirror/theme-one-dark'
import {
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
} from '@codemirror/view'
import { githubLight } from '@fsegurai/codemirror-theme-github-light'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { yCollab, ySyncAnnotation, yUndoManagerKeymap } from 'y-codemirror.next'
import { useDesignModeStore } from '../designtoggle/designmode'
import {
  insertHeadingAtStart,
  insertWrappedText,
  tabIndentKeyBinding,
  tabIndentUnit,
} from './editorCommands'
import type { InternalLinkCompletion } from './internalLinkCompletion'
import {
  internalLinkCompletionSource,
  wikiLinkCompletionSource,
} from './internalLinkCompletion'
import {
  getLanguageExtension,
  resolveEditorLanguage,
  type EditorLanguageId,
} from './languageRegistry'
import { createSlashCommandCompletionSource } from './slashCommandCompletion'
import { spellcheck as spellcheckExtension } from './spellcheck'
import { uploadPlaceholderExtension } from './uploadPlaceholderExtension'
import { hasExternalFiles } from '@/lib/upload/fileDropPaste'

// Extensions toggled via lineWrapCompartment
const noWrapExtensions = EditorView.theme({
  '.cm-content': { whiteSpace: 'pre', width: 'max-content' },
  '.cm-line': { whiteSpace: 'pre' },
})

// font-size is 13px; 1.5*13 + 3 + 3 = 25.5px — matches "Enter" spacing
const wrapExtensions = [
  EditorView.lineWrapping,
  EditorView.theme({
    '.cm-content': { lineHeight: 'calc(1.5em + 6px)' },
    '.cm-line': {
      lineHeight: 'calc(1.5em + 6px)',
      paddingTop: '0',
      paddingBottom: '0',
    },
  }),
]

// Locks local edits while still permitting authoritative remote Yjs SyncStep2 and peer updates.
const readOnlyLockedExtensions: Extension = [
  EditorState.readOnly.of(true),
  EditorView.editable.of(false),
  EditorState.transactionFilter.of((tr) => {
    if (!tr.docChanged) return tr
    if (tr.annotation(ySyncAnnotation) !== undefined) return tr
    return []
  }),
]

const guardedYUndoKeymap = yUndoManagerKeymap.map((binding) => ({
  ...binding,
  run: binding.run
    ? (view: EditorView) => {
        if (view.state.readOnly) return false
        return binding.run!(view)
      }
    : undefined,
}))

function isCodeCollabLocked(snap: CollabStatusSnapshot): boolean {
  return !snap.synced || snap.readOnly || snap.revoked
}

type MarkdownCodeEditorProps = {
  initialValue: string
  resetKey: string
  language?: EditorLanguageId | string
  mimeType?: string
  onChange: (value: string, meta?: { isRemote: boolean }) => void
  onCursorLineChange?: (line: number) => void
  onHistoryChange?: (canUndo: boolean, canRedo: boolean) => void
  editorViewRef: React.RefObject<EditorView | null>
  lineWrap?: boolean
  spellcheck?: boolean
  onPasteRich?: () => void | Promise<void>
  /**
   * Mode-aware collaboration provider from `domains/collab/engine`.
   * Only binds `Y.Text("codemirror")` when `collabProvider.mode === 'code'`.
   */
  collabProvider?: KanriYjsProvider | null
  /**
   * @deprecated Prefer passing `collabProvider` (explicit `mode === 'code'`).
   * Retained for backward compatibility with callers that pre-build `yCollab`.
   */
  collabExtension?: Extension | null
  onTriggerAttachment?: () => void
  allowFileDrop?: boolean
}

function isDarkMode(mode: 'light' | 'dark' | 'system'): boolean {
  if (mode === 'dark') return true
  if (mode === 'light') return false
  return typeof window !== 'undefined' && Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches)
}

// CodeMirror uses 80 for the built-in detail slot, so render the path just before it.
const COMPLETION_PATH_POSITION_BEFORE_DETAIL = 79

function openReplacePanel(view: EditorView) {
  openSearchPanel(view)

  requestAnimationFrame(() => {
    if (!view.dom.isConnected) return
    const replaceField = view.dom.querySelector(
      '.cm-search input[name="replace"]',
    ) as HTMLInputElement | null

    replaceField?.focus()
    replaceField?.select()
  })

  return true
}

export default function MarkdownCodeEditor({
  initialValue,
  resetKey,
  language = 'markdown',
  mimeType,
  editorViewRef,
  onChange,
  onCursorLineChange,
  onHistoryChange,
  lineWrap = true,
  spellcheck = true,
  onPasteRich,
  collabProvider = null,
  collabExtension = null,
  onTriggerAttachment,
  allowFileDrop = true,
}: MarkdownCodeEditorProps) {
  const activeCodeCollab =
    collabProvider && collabProvider.mode === 'code' ? collabProvider : null
  const hasMismatchedCollab = Boolean(collabProvider && collabProvider.mode !== 'code')
  const editorRef = useRef<HTMLDivElement>(null)
  const viewRef = useRef<EditorView | null>(null)
  const onChangeRef = useRef(onChange)
  const onPasteRichRef = useRef(onPasteRich)
  const onHistoryChangeRef = useRef(onHistoryChange)
  const onTriggerAttachmentRef = useRef(onTriggerAttachment)
  const allowFileDropRef = useRef(allowFileDrop)
  const valueRef = useRef(activeCodeCollab ? activeCodeCollab.getText() : initialValue)
  // Always tracks the latest initialValue so the setup effect can read it
  // without having it in the dependency array (which would reinitialize on every keystroke).
  const initialValueRef = useRef(initialValue)
  useLayoutEffect(() => {
    initialValueRef.current = initialValue
  })

  const designMode = useDesignModeStore((state) => state.mode)
  const [themeCompartment] = useState(() => new Compartment())
  const [lineWrapCompartment] = useState(() => new Compartment())
  const [spellcheckCompartment] = useState(() => new Compartment())
  const [readOnlyCompartment] = useState(() => new Compartment())

  // Always use the latest callbacks without reinitializing the editor
  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])

  useEffect(() => {
    onHistoryChangeRef.current = onHistoryChange
  }, [onHistoryChange])

  useEffect(() => {
    onPasteRichRef.current = onPasteRich
  }, [onPasteRich])

  useEffect(() => {
    onTriggerAttachmentRef.current = onTriggerAttachment
  }, [onTriggerAttachment])

  useEffect(() => {
    allowFileDropRef.current = allowFileDrop
  }, [allowFileDrop])

  // Initial editor setup (re-mounts when resetKey, language, or collab session changes)
  useEffect(() => {
    if (!editorRef.current) return

    const resolvedLang = resolveEditorLanguage(language, mimeType)
    const isMarkdownLang = resolvedLang === 'markdown'
    const resolvedCollabExtension: Extension | null = activeCodeCollab
      ? yCollab(activeCodeCollab.ytext, activeCodeCollab.awareness, {
          undoManager: activeCodeCollab.undoManager,
        })
      : hasMismatchedCollab
        ? null
        : collabExtension
    let locked = hasMismatchedCollab
      ? true
      : activeCodeCollab
        ? isCodeCollabLocked(activeCodeCollab.getStatus())
        : false

    const updateListener = EditorView.updateListener.of((update) => {
      if (update.docChanged) {
        const newValue = update.state.doc.toString()
        valueRef.current = newValue
        const isRemote =
          Boolean(resolvedCollabExtension) &&
          update.transactions.length > 0 &&
          update.transactions.every((tr) => tr.annotation(ySyncAnnotation) !== undefined)
        onChangeRef.current(newValue, { isRemote })
        if (!resolvedCollabExtension && !hasMismatchedCollab) {
          onHistoryChangeRef.current?.(
            undoDepth(update.state) > 0,
            redoDepth(update.state) > 0,
          )
        }
      }

      if (update.selectionSet && onCursorLineChange) {
        const pos = update.state.selection.main.head
        const line = update.state.doc.lineAt(pos).number
        onCursorLineChange(line)
      }
    })

    const customShortcuts = [
      {
        key: 'Mod-h',
        run: openReplacePanel,
        preventDefault: true,
      },
      {
        key: 'Mod-b',
        run: (view: EditorView) => {
          insertWrappedText(view, '**', '**')
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Mod-i',
        run: (view: EditorView) => {
          insertWrappedText(view, '_', '_')
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Mod-`',
        run: (view: EditorView) => {
          insertWrappedText(view, '`', '`')
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Mod-Alt-1',
        run: (view: EditorView) => {
          insertHeadingAtStart(view, 1)
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Mod-Alt-2',
        run: (view: EditorView) => {
          insertHeadingAtStart(view, 2)
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Mod-Alt-3',
        run: (view: EditorView) => {
          insertHeadingAtStart(view, 3)
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Shift-Mod-v',
        run: (view: EditorView) => {
          if (view.state.readOnly) return false
          onPasteRichRef.current?.()
          return true
        },
        preventDefault: true,
      },
      {
        key: 'Escape',
        run: (view: EditorView) => {
          if (completionStatus(view.state) === null) {
            return false
          }

          return closeCompletion(view)
        },
        stopPropagation: true,
      },
    ]

    const slashSource = createSlashCommandCompletionSource(() => {
      onTriggerAttachmentRef.current?.()
    })

    const completionOverrides = isMarkdownLang
      ? [slashSource, internalLinkCompletionSource, wikiLinkCompletionSource]
      : []

    const state = EditorState.create({
      doc: activeCodeCollab ? activeCodeCollab.ytext.toString() : initialValueRef.current,
      extensions: [
        themeCompartment.of(isDarkMode(designMode) ? oneDark : githubLight),
        lineWrapCompartment.of(lineWrap ? wrapExtensions : noWrapExtensions),
        readOnlyCompartment.of(locked ? readOnlyLockedExtensions : []),
        lineNumbers(),
        highlightActiveLine(),
        highlightActiveLineGutter(),
        bracketMatching(),
        foldGutter(),
        getLanguageExtension(language, mimeType),
        spellcheckCompartment.of(spellcheck ? spellcheckExtension : []),
        tabIndentUnit,
        search({
          top: true,
        }),
        ...(completionOverrides.length > 0
          ? [
              autocompletion({
                override: completionOverrides,
                icons: false,
                optionClass: (completion) =>
                  'path' in completion ? 'cm-internal-link-option' : 'cm-slash-command-option',
                addToOptions: [
                  {
                    render: (completion) => {
                      const option = completion as Partial<InternalLinkCompletion>
                      if (!option.path) return null
                      const path = document.createElement('div')
                      path.className = 'cm-internal-link-option__path'
                      path.textContent = `/${option.path}`
                      return path
                    },
                    position: COMPLETION_PATH_POSITION_BEFORE_DETAIL,
                  },
                ],
              }),
            ]
          : []),
        ...(resolvedCollabExtension ? [resolvedCollabExtension] : [history()]),
        keymap.of([
          ...customShortcuts,
          ...foldKeymap,
          ...searchKeymap,
          tabIndentKeyBinding,
          ...(resolvedCollabExtension ? guardedYUndoKeymap : historyKeymap),
          ...defaultKeymap,
        ]),
        EditorView.domEventHandlers({
          beforeinput(event) {
            if (
              event.inputType === 'formatItalic' ||
              event.inputType === 'formatBold' ||
              event.inputType === 'formatCode'
            ) {
              event.preventDefault()
            }
          },
          dragover(event) {
            if (allowFileDropRef.current && hasExternalFiles(event.dataTransfer)) {
              event.preventDefault()
              return false
            }
            return false
          },
          drop(event) {
            if (allowFileDropRef.current && hasExternalFiles(event.dataTransfer)) {
              return true
            }
            return false
          },
        }),
        uploadPlaceholderExtension,
        updateListener,
        EditorView.theme({
          '&': {
            height: '100%',
            backgroundColor: 'hsl(var(--surface-alt)) !important',
            fontSize: '13px !important',
            fontFamily: 'monospace !important',
            color: 'hsl(var(--interface-text)) !important',
          },
          '.cm-editor': { height: '100%' },
          '.cm-scroller': {
            height: '100%',
            overflowX: 'auto',
            overflowY: 'auto',
          },
          '.cm-content': {
            lineHeight: '1.5',
            minWidth: '100%',
          },
          '.cm-line': {
            lineHeight: '1.5',
            paddingTop: '3px',
            paddingBottom: '3px',
            paddingLeft: '12px',
          },
          '.cm-gutters': {
            lineHeight: '1.5',
            backgroundColor: 'hsl(var(--surface)) !important',
            borderRight: '1px solid hsl(var(--surface-border)) !important',
            color: 'hsl(var(--muted-foreground)) !important',
          },
          '.cm-activeLineGutter': {
            backgroundColor: 'hsl(var(--accent)) !important',
            color: 'hsl(var(--interface-text)) !important',
          },
          '.cm-activeLine': {
            backgroundColor: 'hsl(var(--accent) / 0.45) !important',
          },
          '.cm-panels': {
            zIndex: 10,
            backgroundColor: 'hsl(var(--surface))',
            color: 'hsl(var(--interface-text))',
          },
          '.cm-panel.cm-search': {
            borderBottom: '1px solid hsl(var(--surface-border))',
            padding: '10px 12px 8px',
            gap: '4px',
          },
          '.cm-panel.cm-search [name="close"]': {
            color: 'hsl(var(--muted-foreground))',
            cursor: 'pointer',
          },
          '.cm-panel.cm-search label': {
            display: 'inline-flex',
            alignItems: 'center',
            gap: '6px',
            fontSize: '12px',
          },
          '.cm-panel.cm-search input.cm-textfield': {
            border: '1px solid hsl(var(--surface-border))',
            borderRadius: '6px',
            backgroundColor: 'hsl(var(--surface-alt))',
            color: 'hsl(var(--interface-text))',
            padding: '6px 8px',
            minWidth: '140px',
          },
          '.cm-panel.cm-search input.cm-textfield:focus': {
            outline: '2px solid hsl(var(--ring))',
            outlineOffset: '1px',
          },
          '.cm-panel.cm-search button.cm-button': {
            border: '1px solid hsl(var(--surface-border))',
            borderRadius: '6px',
            backgroundColor: 'hsl(var(--surface-alt))',
            color: 'hsl(var(--interface-text))',
            padding: '6px 10px',
            cursor: 'pointer',
          },
          '.cm-panel.cm-search button.cm-button:hover': {
            backgroundColor: 'hsl(var(--accent))',
          },
          '.cm-panel.cm-search button.cm-button:disabled': {
            cursor: 'not-allowed',
            opacity: '0.6',
          },
          '.cm-searchMatch': {
            backgroundColor: 'hsl(var(--warning) / 0.22)',
          },
          '.cm-searchMatch.cm-searchMatch-selected': {
            backgroundColor: 'hsl(var(--primary) / 0.28)',
          },
          '&.cm-focused': {
            outline: 'none',
          },
        }),
      ],
    })

    const view = new EditorView({
      state,
      parent: editorRef.current,
    })

    viewRef.current = view
    editorViewRef.current = view

    let unsubStatus: (() => void) | null = null
    let cleanupUndoListeners: (() => void) | null = null

    if (activeCodeCollab) {
      const syncCollabHistory = () => {
        onHistoryChangeRef.current?.(
          !locked && activeCodeCollab.undoManager.canUndo(),
          !locked && activeCodeCollab.undoManager.canRedo(),
        )
      }
      unsubStatus = activeCodeCollab.subscribeStatus((snap) => {
        const nextLocked = isCodeCollabLocked(snap)
        if (nextLocked !== locked) {
          locked = nextLocked
          view.dispatch({
            effects: readOnlyCompartment.reconfigure(
              locked ? readOnlyLockedExtensions : [],
            ),
          })
        }
        syncCollabHistory()
      })
      activeCodeCollab.undoManager.on('stack-item-added', syncCollabHistory)
      activeCodeCollab.undoManager.on('stack-item-popped', syncCollabHistory)
      activeCodeCollab.undoManager.on('stack-cleared', syncCollabHistory)
      cleanupUndoListeners = () => {
        activeCodeCollab.undoManager.off('stack-item-added', syncCollabHistory)
        activeCodeCollab.undoManager.off('stack-item-popped', syncCollabHistory)
        activeCodeCollab.undoManager.off('stack-cleared', syncCollabHistory)
      }
      syncCollabHistory()
    } else if (hasMismatchedCollab || resolvedCollabExtension) {
      onHistoryChangeRef.current?.(false, false)
    } else {
      onHistoryChangeRef.current?.(
        undoDepth(view.state) > 0,
        redoDepth(view.state) > 0,
      )
    }

    if (!locked) {
      requestAnimationFrame(() => {
        view.focus()
      })
    }

    return () => {
      unsubStatus?.()
      cleanupUndoListeners?.()
      view.destroy()
      viewRef.current = null
      editorViewRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    resetKey,
    language,
    mimeType,
    activeCodeCollab,
    hasMismatchedCollab,
    collabExtension,
    onCursorLineChange,
    editorViewRef,
    themeCompartment,
    readOnlyCompartment,
  ])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch({
      effects: themeCompartment.reconfigure(
        isDarkMode(designMode) ? oneDark : githubLight,
      ),
    })
  }, [designMode, themeCompartment])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch({
      effects: lineWrapCompartment.reconfigure(
        lineWrap ? wrapExtensions : noWrapExtensions,
      ),
    })
  }, [lineWrap, lineWrapCompartment])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch({
      effects: spellcheckCompartment.reconfigure(
        spellcheck ? spellcheckExtension : [],
      ),
    })
  }, [spellcheck, spellcheckCompartment])

  return <div ref={editorRef} className="markdown-code-editor" />
}
