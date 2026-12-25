import { Button } from '@kanri/design-system/office'
import { uploadAsset } from '@/lib/api/assets'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/config'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { isChangeOrigin } from '@tiptap/extension-collaboration'
import { EditorContent, useEditor } from '@tiptap/react'
import { Plus, Upload } from 'lucide-react'
import pLimit from 'p-limit'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type * as Y from 'yjs'
import type { CollabStatusSnapshot, KanriYjsProvider } from '@/features/collab/yjsProvider'
import type { VisualEditorHandle } from './visualEditorTypes'
import { BlockHandleOverlay } from './markdown/BlockHandleOverlay'
import { FrontmatterPropertiesCard } from './markdown/FrontmatterPropertiesCard'
import {
  applyFrontmatterPatch,
  parseEditableFrontmatter,
  splitMarkdownFrontmatter,
  type FrontmatterUpdatePatch,
} from './markdown/frontmatterModel'
import {
  LinkAndWikiPicker,
  type LinkPickerInitialState,
} from './markdown/LinkAndWikiPicker'
import {
  COLLAB_BLOCKS_FIELD,
  createKanriMarkdownExtensions,
  LEGACY_PAGE_META_FRONTMATTER_KEY,
  PAGE_META_FRONTMATTER_KEY,
} from './markdown/markdownExtensionsFactory'
import { SelectionBubbleMenu } from './markdown/SelectionBubbleMenu'
import { SlashCommandMenu } from './markdown/SlashCommandMenu'
import { TableContextControls } from './markdown/TableContextControls'
import { WysiwygFindReplaceBar } from './markdown/WysiwygFindReplaceBar'
import { WysiwygFormatToolbar } from './markdown/WysiwygFormatToolbar'
import {
  findUploadPlaceholderPos,
  uploadPlaceholderPluginKey,
} from './markdown/wysiwygUploadPlaceholder'

function isCollabStatusEditable(snap: CollabStatusSnapshot): boolean {
  return snap.synced && !snap.readOnly && !snap.revoked
}

function readPageMetaFrontmatter(pageMeta: Y.Map<unknown>): string | undefined {
  const canonical = pageMeta.get(PAGE_META_FRONTMATTER_KEY)
  if (typeof canonical === 'string') return canonical
  const legacy = pageMeta.get(LEGACY_PAGE_META_FRONTMATTER_KEY)
  if (typeof legacy === 'string') return legacy
  return undefined
}

function countDocumentWords(text: string): number {
  const cjk = text.match(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g)?.length ?? 0
  const latin = text
    .replace(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean).length
  return cjk + latin
}

export interface WysiwygMarkdownEditorProps {
  initialValue?: string
  onChange: (newValue: string) => void
  spaceId: string
  nodeId: string
  parentId?: string
  spaceFileLimit?: number
  canUpload?: boolean
  collabProvider?: KanriYjsProvider | null
}

const WysiwygMarkdownEditor = forwardRef<VisualEditorHandle, WysiwygMarkdownEditorProps>(
  function WysiwygMarkdownEditor(
    {
      initialValue = '',
      onChange,
      spaceId,
      parentId,
      spaceFileLimit,
      canUpload = true,
      collabProvider = null,
    },
    ref,
  ) {
    const { t } = useTranslation('editor')
    const pageCollabProvider =
      collabProvider && collabProvider.mode === 'page' ? collabProvider : null
    const hasMismatchedCollab = Boolean(collabProvider && collabProvider.mode !== 'page')
    const initialSplit = useMemo(() => splitMarkdownFrontmatter(initialValue), [initialValue])
    const initialFrontmatter = pageCollabProvider
      ? (readPageMetaFrontmatter(pageCollabProvider.pageMeta) ?? '')
      : initialSplit.rawHead
    const [frontmatterHead, setFrontmatterHead] = useState(initialFrontmatter)
    const frontmatterHeadRef = useRef(initialFrontmatter)
    const [collabReadOnly, setCollabReadOnly] = useState<boolean>(() => {
      if (pageCollabProvider) {
        return !isCollabStatusEditable(pageCollabProvider.getStatus())
      }
      return hasMismatchedCollab
    })
    const eolRef = useRef(initialSplit.eol)
    const bodyDirtyRef = useRef(false)
    const initialBodyRef = useRef(initialSplit.body)
    const isInitializingRef = useRef(true)

    const onChangeRef = useRef(onChange)
    useEffect(() => {
      onChangeRef.current = onChange
    }, [onChange])
    const collabProviderRef = useRef(collabProvider)
    useEffect(() => {
      collabProviderRef.current = collabProvider
    }, [collabProvider])
    const collabReadOnlyRef = useRef(collabReadOnly)
    useEffect(() => {
      collabReadOnlyRef.current = collabReadOnly
    }, [collabReadOnly])

    const canvasRef = useRef<HTMLDivElement | null>(null)
    const fileInputRef = useRef<HTMLInputElement | null>(null)
    const [dragActive, setDragActive] = useState(false)
    const [forceSlashPos, setForceSlashPos] = useState<{
      from: number
      to: number
      top: number
      left: number
    } | null>(null)
    const [linkPickerOpen, setLinkPickerOpen] = useState(false)
    const [linkPickerInitial, setLinkPickerInitial] = useState<LinkPickerInitialState | null>(null)
    const [findOpen, setFindOpen] = useState(false)
    const [statusTick, setStatusTick] = useState(0)

    const globalFileLimit = useSiteConfigStore((s) => s.config.storage.globalMaxFileBytes)
    const maxAssetUploadSizeBytes = Math.min(
      spaceFileLimit || Infinity,
      globalFileLimit || Infinity,
    )
    const destination = useMemo(() => ({ spaceId, parentId }), [spaceId, parentId])

    const editableFrontmatter = useMemo(
      () => parseEditableFrontmatter(frontmatterHead),
      [frontmatterHead],
    )

    const openWikiLinkEditor = useCallback(
      (attrs: { target: string; anchor?: string | null; alias?: string | null; pos: number }) => {
        if (collabReadOnlyRef.current) return
        setLinkPickerInitial({
          mode: 'space',
          wikiTarget: attrs.target,
          wikiAnchor: attrs.anchor,
          wikiAlias: attrs.alias,
          wikiNodePos: attrs.pos,
        })
        setLinkPickerOpen(true)
      },
      [],
    )

    const extensions = useMemo(
      () =>
        createKanriMarkdownExtensions({
          placeholder: t('wysiwyg.placeholder'),
          onClickWikiLink: openWikiLinkEditor,
          includeUiPlugins: true,
          collab: pageCollabProvider
            ? {
                document: pageCollabProvider.doc,
                field: COLLAB_BLOCKS_FIELD,
                fragment: pageCollabProvider.blocks,
                awareness: pageCollabProvider.awareness,
                user: pageCollabProvider.user,
              }
            : null,
        }),
      [t, openWikiLinkEditor, pageCollabProvider],
    )

    const editor = useEditor(
      {
        extensions,
        editable: pageCollabProvider
          ? isCollabStatusEditable(pageCollabProvider.getStatus())
          : !hasMismatchedCollab,
        content: pageCollabProvider ? undefined : initialSplit.body,
        contentType: 'markdown',
        editorProps: {
          attributes: {
            class:
              'tiptap-wiki-editor prose prose-sm sm:prose-base dark:prose-invert max-w-none wysiwyg-prose-canvas min-h-[58vh] focus:outline-none',
            'data-testid': 'wysiwyg-editor-content',
          },
        },
        onCreate: () => {
          isInitializingRef.current = false
        },
        onUpdate: ({ editor: ed, transaction }) => {
          // Pristine zero-false-dirty guarantee: ignore initialization, non-doc transactions,
          // remote Yjs transactions, and authoritative page CRDT edits.
          if (
            isInitializingRef.current ||
            !transaction.docChanged ||
            isChangeOrigin(transaction) ||
            collabProviderRef.current !== null
          ) {
            return
          }
          bodyDirtyRef.current = true
          const md = ed.getMarkdown()
          const fullMd = frontmatterHeadRef.current + md
          onChangeRef.current(fullMd)
        },
      },
      [extensions],
    )

    // Sync server-authoritative SyncStep1->SyncStep2 readiness, live ACL read-only status,
    // and Y.Map("pageMeta") frontmatter (canonical key "frontmatter" with legacy "frontmatterRaw" read fallback).
    useEffect(() => {
      if (!editor) return
      if (!collabProvider) {
        setCollabReadOnly(false)
        editor.setEditable(true, false)
        return
      }
      if (!pageCollabProvider) {
        setCollabReadOnly(true)
        editor.setEditable(false, false)
        return
      }

      const syncPageMeta = (event?: Y.YMapEvent<unknown>) => {
        const rawFm = readPageMetaFrontmatter(pageCollabProvider.pageMeta)
        if (typeof rawFm === 'string') {
          if (rawFm !== frontmatterHeadRef.current) {
            frontmatterHeadRef.current = rawFm
            setFrontmatterHead(rawFm)
          }
          return
        }
        const deletedKey = Boolean(
          event &&
            (event.keysChanged.has(PAGE_META_FRONTMATTER_KEY) ||
              event.keysChanged.has(LEGACY_PAGE_META_FRONTMATTER_KEY)),
        )
        if (
          (deletedKey || pageCollabProvider.getStatus().synced) &&
          frontmatterHeadRef.current !== ''
        ) {
          frontmatterHeadRef.current = ''
          setFrontmatterHead('')
        }
      }

      const unsubStatus = pageCollabProvider.subscribeStatus((snap) => {
        const editable = isCollabStatusEditable(snap)
        setCollabReadOnly(!editable)
        editor.setEditable(editable, false)
        if (snap.synced) {
          syncPageMeta()
        }
      })

      syncPageMeta()
      pageCollabProvider.pageMeta.observe(syncPageMeta)

      // Publish scroll viewport ratio so peers clicking Spotlight Follow land on the exact section
      const onScroll = () => {
        const docEl = document.documentElement
        const maxScroll = Math.max(1, docEl.scrollHeight - docEl.clientHeight)
        pageCollabProvider.setViewport({
          scrollTopRatio: Math.min(1, Math.max(0, window.scrollY / maxScroll)),
        })
      }
      window.addEventListener('scroll', onScroll, { passive: true })

      return () => {
        unsubStatus()
        pageCollabProvider.pageMeta.unobserve(syncPageMeta)
        window.removeEventListener('scroll', onScroll)
      }
    }, [collabProvider, pageCollabProvider, editor])

    // Ensure initialization guard clears immediately once the editor instance is mounted
    useEffect(() => {
      if (editor) {
        isInitializingRef.current = false
      }
    }, [editor])

    // Detect `[[` trigger to open integrated Space Document Link Picker
    useEffect(() => {
      if (!editor) return
      const handleSelectionOrUpdate = () => {
        if (linkPickerOpen || editor.isActive('codeBlock')) return
        const { selection } = editor.state
        if (!selection.empty) return
        const $from = selection.$from
        const textBefore = $from.parent.textBetween(0, $from.parentOffset, undefined, '\ufffc')
        if (textBefore.endsWith('[[')) {
          setLinkPickerInitial({
            mode: 'space',
            replaceRange: { from: $from.pos - 2, to: $from.pos },
          })
          setLinkPickerOpen(true)
        }
      }
      editor.on('update', handleSelectionOrUpdate)
      return () => {
        editor.off('update', handleSelectionOrUpdate)
      }
    }, [editor, linkPickerOpen])

    // Ctrl/Cmd+K shortcut for Link & Wiki Picker and Ctrl/Cmd+F for Find & Replace
    useEffect(() => {
      if (!editor) return
      const onKeyDown = (e: KeyboardEvent) => {
        if (e.isComposing || e.keyCode === 229) return
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
          if (collabReadOnly || !editor.isEditable) return
          if (!canvasRef.current?.contains(document.activeElement)) return
          e.preventDefault()
          const attrs = editor.getAttributes('link')
          const { from, to } = editor.state.selection
          const selectedText = from < to ? editor.state.doc.textBetween(from, to, ' ') : ''
          setLinkPickerInitial({
            mode: attrs.href ? 'external' : 'space',
            url: typeof attrs.href === 'string' ? attrs.href : '',
            label: selectedText,
          })
          setLinkPickerOpen(true)
        } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
          e.preventDefault()
          setFindOpen(true)
        }
      }
      window.addEventListener('keydown', onKeyDown)
      return () => window.removeEventListener('keydown', onKeyDown)
    }, [editor, collabReadOnly])

    // Sync bottom status bar (live word count & active block indicator)
    useEffect(() => {
      if (!editor) return
      const sync = () => setStatusTick((n) => (n + 1) % 100_000)
      editor.on('update', sync)
      editor.on('selectionUpdate', sync)
      return () => {
        editor.off('update', sync)
        editor.off('selectionUpdate', sync)
      }
    }, [editor])

    // Handle Frontmatter property patch without touching untouched Markdown body.
    // In authoritative page CRDT mode, persist directly into Y.Map("pageMeta").
    const handleFrontmatterPatch = useCallback(
      (patch: FrontmatterUpdatePatch) => {
        const activeProvider = collabProviderRef.current
        if (activeProvider) {
          if (activeProvider.mode !== 'page') return
          if (!isCollabStatusEditable(activeProvider.getStatus())) return
          const nextHead = applyFrontmatterPatch(frontmatterHeadRef.current, eolRef.current, patch)
          frontmatterHeadRef.current = nextHead
          setFrontmatterHead(nextHead)
          activeProvider.doc.transact(() => {
            if (nextHead) {
              activeProvider.pageMeta.set(PAGE_META_FRONTMATTER_KEY, nextHead)
            } else {
              activeProvider.pageMeta.delete(PAGE_META_FRONTMATTER_KEY)
            }
            if (activeProvider.pageMeta.has(LEGACY_PAGE_META_FRONTMATTER_KEY)) {
              activeProvider.pageMeta.delete(LEGACY_PAGE_META_FRONTMATTER_KEY)
            }
          })
          return
        }
        const nextHead = applyFrontmatterPatch(frontmatterHeadRef.current, eolRef.current, patch)
        frontmatterHeadRef.current = nextHead
        setFrontmatterHead(nextHead)
        const currentBody =
          bodyDirtyRef.current && editor ? editor.getMarkdown() : initialBodyRef.current
        onChangeRef.current(nextHead + currentBody)
      },
      [editor],
    )

    // In-place upload progress card + AbortController cancellation
    const uploadFiles = useCallback(
      async (files: FileList | File[]) => {
        if (!editor || !editor.isEditable) return
        const list = Array.from(files)
        if (list.length === 0) return
        if (!canUpload) {
          toast.error(t('markdownEditor.uploadNoPermission'))
          return
        }
        const limit = pLimit(2)
        await Promise.all(
          list.map((file) =>
            limit(async () => {
              if (file.size > maxAssetUploadSizeBytes) {
                toast.error(
                  t('markdownEditor.fileTooLarge', {
                    maxSize: formatBytes(maxAssetUploadSizeBytes),
                  }),
                )
                return
              }
              const uploadId = `up-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
              const abortCtrl = new AbortController()
              const insertPos = editor.state.selection.from

              editor.view.dispatch(
                editor.state.tr.setMeta(uploadPlaceholderPluginKey, {
                  action: 'add',
                  id: uploadId,
                  pos: insertPos,
                  filename: file.name || 'image.png',
                  percent: 6,
                  onCancel: () => abortCtrl.abort(),
                }),
              )

              try {
                const uploaded = await uploadAsset(destination, file, {
                  signal: abortCtrl.signal,
                  onProgress: (pct) => {
                    if (editor.isDestroyed) return
                    editor.view.dispatch(
                      editor.state.tr.setMeta(uploadPlaceholderPluginKey, {
                        action: 'progress',
                        id: uploadId,
                        filename: file.name || 'image.png',
                        percent: pct,
                        onCancel: () => abortCtrl.abort(),
                      }),
                    )
                  },
                })
                if (editor.isDestroyed) return
                const latestPos =
                  findUploadPlaceholderPos(editor.state, uploadId) ?? editor.state.selection.from
                editor.view.dispatch(
                  editor.state.tr.setMeta(uploadPlaceholderPluginKey, {
                    action: 'remove',
                    id: uploadId,
                  }),
                )

                const isImg =
                  file.type.startsWith('image/') ||
                  /\.(png|jpe?g|gif|webp|svg|avif|bmp)$/i.test(file.name)
                if (isImg) {
                  editor
                    .chain()
                    .focus()
                    .insertContentAt(latestPos, {
                      type: 'image',
                      attrs: { src: uploaded.file, alt: uploaded.name },
                    })
                    .run()
                } else {
                  editor
                    .chain()
                    .focus()
                    .insertContentAt(latestPos, [
                      {
                        type: 'text',
                        text: uploaded.name,
                        marks: [{ type: 'link', attrs: { href: uploaded.file } }],
                      },
                      { type: 'text', text: ' ' },
                    ])
                    .run()
                }
              } catch (err) {
                if (!editor.isDestroyed) {
                  editor.view.dispatch(
                    editor.state.tr.setMeta(uploadPlaceholderPluginKey, {
                      action: 'remove',
                      id: uploadId,
                    }),
                  )
                }
                if (abortCtrl.signal.aborted) {
                  toast.info(t('uploadCard.cancelledToast', { name: file.name }))
                  return
                }
                toast.error(
                  mapApiError(
                    err,
                    t('markdownEditor.uploadErrorFallback', { filename: file.name }),
                  ).message,
                )
              }
            }),
          ),
        )
      },
      [editor, canUpload, maxAssetUploadSizeBytes, destination, t],
    )

    const openLinkPickerFromSelection = useCallback(() => {
      if (!editor) return
      const attrs = editor.getAttributes('link')
      const { from, to } = editor.state.selection
      const selectedText = from < to ? editor.state.doc.textBetween(from, to, ' ') : ''
      setLinkPickerInitial({
        mode: attrs.href ? 'external' : 'space',
        url: typeof attrs.href === 'string' ? attrs.href : '',
        label: selectedText,
      })
      setLinkPickerOpen(true)
    }, [editor])

    // Expose VisualEditorHandle for live right-rail outline jump & focus
    useImperativeHandle(
      ref,
      () => ({
        focus: () => editor?.commands.focus(),
        undo: () => {
          if (!editor || !editor.isEditable) return
          editor.chain().focus().undo().run()
        },
        redo: () => {
          if (!editor || !editor.isEditable) return
          editor.chain().focus().redo().run()
        },
        scrollToHeadingIndex: (index: number) => {
          const dom = editor?.view.dom
          if (!dom) return
          const headings = dom.querySelectorAll('h1, h2, h3, h4, h5, h6')
          const target = headings[index]
          if (target instanceof HTMLElement) {
            target.scrollIntoView({ behavior: 'smooth', block: 'center' })
          }
        },
      }),
      [editor],
    )

    const handleDrop = useCallback(
      (e: React.DragEvent) => {
        if (!e.dataTransfer.files || e.dataTransfer.files.length === 0) return
        e.preventDefault()
        setDragActive(false)
        void uploadFiles(e.dataTransfer.files)
      },
      [uploadFiles],
    )

    const handlePaste = useCallback(
      (e: React.ClipboardEvent) => {
        const files = e.clipboardData?.files
        if (files && files.length > 0) {
          e.preventDefault()
          void uploadFiles(files)
        }
      },
      [uploadFiles],
    )

    const docStats = useMemo(() => {
      void statusTick
      if (!editor) {
        return { words: 0, minutes: 1, blockLabel: t('wysiwygSlash.paragraph') }
      }
      const plainText = editor.state.doc.textBetween(0, editor.state.doc.content.size, '\n', ' ')
      const words = countDocumentWords(plainText)
      const minutes = Math.max(1, Math.ceil(words / 280))
      const blockLabel = editor.isActive('heading', { level: 1 })
        ? t('slash.h1Label')
        : editor.isActive('heading', { level: 2 })
          ? t('slash.h2Label')
          : editor.isActive('heading', { level: 3 })
            ? t('slash.h3Label')
            : editor.isActive('heading', { level: 4 })
              ? t('wysiwygToolbar.h4Label')
              : editor.isActive('table')
                ? t('toolbar.tableTooltip')
                : editor.isActive('codeBlock')
                  ? t('toolbar.codeBlockTooltip')
                  : editor.isActive('callout')
                    ? t('wysiwygSlash.callout')
                    : editor.isActive('blockquote')
                      ? t('slash.quoteLabel')
                      : editor.isActive('taskList')
                        ? t('toolbar.taskListTooltip')
                        : editor.isActive('bulletList')
                          ? t('toolbar.bulletListTooltip')
                          : editor.isActive('orderedList')
                            ? t('toolbar.orderedListTooltip')
                            : t('wysiwygSlash.paragraph')
      return { words, minutes, blockLabel }
    }, [editor, statusTick, t])

    return (
      <div
        className="relative flex flex-col pb-12"
        onDragEnter={(e) => {
          if (e.dataTransfer.types.includes('Files')) setDragActive(true)
        }}
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes('Files')) {
            e.preventDefault()
            setDragActive(true)
          }
        }}
        onDragLeave={(e) => {
          if (e.currentTarget === e.target) setDragActive(false)
        }}
        onDrop={handleDrop}
        onPaste={handlePaste}
        data-testid="wysiwyg-editor"
      >
        {/* Permanent sticky visual formatting & insert bar (portaled beneath EditorSessionBar) */}
        <WysiwygFormatToolbar
          editor={editor}
          canUpload={canUpload}
          onTriggerUpload={() => fileInputRef.current?.click()}
          onOpenLinkPicker={openLinkPickerFromSelection}
          findOpen={findOpen}
          onToggleFind={() => setFindOpen((v) => !v)}
        />
        <WysiwygFindReplaceBar
          editor={editor}
          open={findOpen}
          onClose={() => setFindOpen(false)}
        />

        <input
          ref={fileInputRef}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            if (e.target.files) {
              void uploadFiles(e.target.files)
              e.target.value = ''
            }
          }}
        />

        {dragActive && !collabReadOnly && (
          <div className="pointer-events-none fixed inset-0 z-40 flex items-center justify-center bg-primary/10 backdrop-blur-[1px]">
            <div className="flex items-center gap-2 rounded-xl border border-primary/40 bg-background/95 px-5 py-3 text-sm font-medium text-primary shadow-xl">
              <Upload className="size-4" />
              <span>
                {canUpload
                  ? t('markdownEditor.dropOverlayHint')
                  : t('markdownEditor.uploadNoPermission')}
              </span>
            </div>
          </div>
        )}

        {/* Grounded paper-like authoring sheet with calm border and breathing room */}
        <div className="rounded-xl border border-border/55 bg-background px-4 py-5 shadow-2xs sm:px-7 sm:py-6">
          {/* Collapsible Visual Document Properties (Frontmatter) */}
          <FrontmatterPropertiesCard
            meta={editableFrontmatter}
            onPatch={handleFrontmatterPatch}
            readOnly={collabReadOnly}
          />

          {/* Quiet paper-like authoring canvas with left gutter block handle and right gutter for table column strip */}
          <div
            ref={canvasRef}
            data-wysiwyg-canvas="true"
            className="relative pl-0 pr-0 sm:pl-10 sm:pr-7"
          >
            {editor && (
              <>
                <BlockHandleOverlay
                  editor={editor}
                  canvasRef={canvasRef}
                  onOpenSlashAtBlock={(info) => setForceSlashPos(info)}
                />
                <SelectionBubbleMenu
                  editor={editor}
                  onOpenLinkPicker={openLinkPickerFromSelection}
                />
                <TableContextControls editor={editor} canvasRef={canvasRef} />
                <SlashCommandMenu
                  editor={editor}
                  canUpload={canUpload}
                  onTriggerUpload={() => fileInputRef.current?.click()}
                  onTriggerLinkPicker={openLinkPickerFromSelection}
                  forceOpenAtPos={forceSlashPos}
                  onCloseForceOpen={() => setForceSlashPos(null)}
                />
              </>
            )}

            <EditorContent editor={editor} />

            {/* Touch / mobile ergonomic insert-block button */}
            {editor && !collabReadOnly && editor.isEditable && (
              <div className="mt-4 flex items-center gap-2 sm:hidden">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1.5 text-xs text-muted-foreground"
                  onClick={() => {
                    if (collabReadOnly || !editor.isEditable) return
                    const endPos = editor.state.doc.content.size
                    editor.chain().focus().insertContentAt(endPos, { type: 'paragraph' }).run()
                    setForceSlashPos({
                      from: editor.state.selection.from,
                      to: editor.state.selection.to,
                      top: 120,
                      left: 12,
                    })
                  }}
                >
                  <Plus className="size-3.5" />
                  <span>{t('blockHandle.insertBelow')}</span>
                </Button>
              </div>
            )}
          </div>

          {/* Subtle WPS-style live document status bar */}
          <div
            className="mt-6 flex flex-wrap items-center justify-between gap-2 border-t border-border/50 pt-3 text-[11px] text-muted-foreground"
            data-testid="wysiwyg-status-bar"
          >
            <div className="flex flex-wrap items-center gap-3 tabular-nums">
              <span className="font-medium text-foreground/80">{docStats.blockLabel}</span>
              <span>{t('wysiwygStatus.wordCount', { count: docStats.words })}</span>
              <span>{t('wysiwygStatus.readTime', { minutes: docStats.minutes })}</span>
            </div>
            <span className="hidden sm:inline">{t('wysiwygStatus.shortcutHint')}</span>
          </div>
        </div>

        {/* Integrated Space Document + External URL + Attachment Picker (Zero window.prompt) */}
        <LinkAndWikiPicker
          open={linkPickerOpen}
          spaceId={spaceId}
          initial={linkPickerInitial}
          canUpload={canUpload}
          onClose={() => {
            setLinkPickerOpen(false)
            setLinkPickerInitial(null)
            window.requestAnimationFrame(() => editor?.commands.focus())
          }}
          onSelectWikiLink={({ target, anchor, alias, replaceRange, wikiNodePos }) => {
            if (!editor) return
            if (typeof wikiNodePos === 'number') {
              const node = editor.state.doc.nodeAt(wikiNodePos)
              if (node && node.type.name === 'wikiLink') {
                editor
                  .chain()
                  .focus()
                  .setNodeSelection(wikiNodePos)
                  .updateAttributes('wikiLink', { target, anchor: anchor ?? null, alias: alias ?? null })
                  .run()
                return
              }
            }
            const chain = editor.chain().focus()
            if (replaceRange && replaceRange.to > replaceRange.from) {
              chain.deleteRange(replaceRange)
            }
            chain
              .insertContent({
                type: 'wikiLink',
                attrs: { target, anchor: anchor ?? null, alias: alias ?? null },
              })
              .insertContent(' ')
              .run()
          }}
          onSelectNodeLink={({ spaceId: targetSpace, nodeId: targetNode, label, replaceRange }) => {
            if (!editor) return
            const href = `kanri-node://${targetSpace}/${targetNode}`
            const chain = editor.chain().focus()
            if (replaceRange && replaceRange.to > replaceRange.from) {
              chain.deleteRange(replaceRange)
            }
            chain
              .insertContent([
                {
                  type: 'text',
                  text: label,
                  marks: [{ type: 'link', attrs: { href } }],
                },
                { type: 'text', text: ' ' },
              ])
              .run()
          }}
          onSelectExternalLink={({ url, label, replaceRange }) => {
            if (!editor) return
            const { from, to } = editor.state.selection
            const chain = editor.chain().focus()
            if (replaceRange && replaceRange.to > replaceRange.from) {
              chain.deleteRange(replaceRange)
              chain
                .insertContent([
                  {
                    type: 'text',
                    text: label || url,
                    marks: [{ type: 'link', attrs: { href: url } }],
                  },
                  { type: 'text', text: ' ' },
                ])
                .run()
              return
            }
            if (from < to && !label) {
              chain.extendMarkRange('link').setLink({ href: url }).run()
            } else if (from < to && label) {
              chain
                .deleteRange({ from, to })
                .insertContent({
                  type: 'text',
                  text: label,
                  marks: [{ type: 'link', attrs: { href: url } }],
                })
                .run()
            } else {
              chain
                .insertContent([
                  {
                    type: 'text',
                    text: label || url,
                    marks: [{ type: 'link', attrs: { href: url } }],
                  },
                  { type: 'text', text: ' ' },
                ])
                .run()
            }
          }}
          onRemoveLink={() => {
            editor?.chain().focus().extendMarkRange('link').unsetLink().run()
          }}
          onUploadAttachment={() => fileInputRef.current?.click()}
        />
      </div>
    )
  },
)

export default WysiwygMarkdownEditor
