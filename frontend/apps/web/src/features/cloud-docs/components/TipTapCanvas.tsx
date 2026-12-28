'use client'

import { isChangeOrigin } from '@tiptap/extension-collaboration'
import Placeholder from '@tiptap/extension-placeholder'
import { EditorContent, useEditor, type Editor, type Extensions } from '@tiptap/react'
import { Loader2, Upload } from 'lucide-react'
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
import { mapApiError, type PublicSiteConfig } from '@/lib/api'
import { cn, formatBytes } from '@/lib/utils'
import { uploadCloudDocAttachment } from '../api'
import { createCloudDocExtensions } from '../extensions/createExtensions'
import type { CollabStatusSnapshot, KanriYjsProvider } from '../utils/yjsProvider'
import { BlockGutterHandle } from './BlockGutterHandle'
import { InlineSuggestionBubble } from './InlineSuggestionBubble'
import { LinkAndWikiPickerModal } from './LinkAndWikiPickerModal'
import { MentionAutocomplete } from './MentionAutocomplete'
import { SelectionBubbleMenu } from './SelectionBubbleMenu'
import { SlashCommandPalette } from './SlashCommandPalette'
import { TableContextControls } from './TableContextControls'

export interface TipTapCanvasHandle {
  getMarkdown: () => string
  setMarkdown: (nextBody: string) => void
  focus: (position?: 'start' | 'end') => void
  getEditor: () => Editor | null
}

export interface TipTapCanvasProps {
  spaceId: string
  nodeId: string
  parentId?: string
  initialBody: string
  editable: boolean
  suggestingMode?: boolean
  suggestingAuthor?: string
  aiEnabled?: boolean
  canUpload?: boolean
  maxFileBytes?: number
  portalConfig?: PublicSiteConfig['portal']
  collabProvider?: KanriYjsProvider | null
  extraExtensions?: Extensions
  onBodyChange: (nextBody: string) => void
  onRequestCommentSelection?: (anchorText: string) => void
  onProposeSuggestion?: (quote: string) => void
  onFrontmatterFromCollab?: (rawFm: string) => void
}

function isCollabEditable(snap: CollabStatusSnapshot): boolean {
  return snap.synced && !snap.readOnly && !snap.revoked
}

function getMountedEditorDom(editor: Editor | null): HTMLElement | null {
  if (!editor || editor.isDestroyed) return null
  try {
    const view = editor.view
    return view?.dom instanceof HTMLElement ? view.dom : null
  } catch {
    return null
  }
}

const BLOCK_HASH_RE = /^#block-([a-zA-Z0-9_-]+)$/

export const TipTapCanvas = forwardRef<TipTapCanvasHandle, TipTapCanvasProps>(
  function TipTapCanvas(
    {
      spaceId,
      nodeId,
      parentId,
      initialBody,
      editable,
      suggestingMode = false,
      suggestingAuthor,
      aiEnabled = false,
      canUpload = true,
      maxFileBytes = 100 * 1024 * 1024,
      portalConfig,
      collabProvider = null,
      extraExtensions,
      onBodyChange,
      onRequestCommentSelection,
      onProposeSuggestion,
      onFrontmatterFromCollab,
    },
    ref,
  ) {
    const { t, i18n } = useTranslation('kanri')
    const isZh = i18n.language.toLowerCase().startsWith('zh')
    const pageCollabProvider =
      collabProvider && collabProvider.mode === 'page' ? collabProvider : null

    const onBodyChangeRef = useRef(onBodyChange)
    useEffect(() => {
      onBodyChangeRef.current = onBodyChange
    }, [onBodyChange])

    const collabRef = useRef(collabProvider)
    useEffect(() => {
      collabRef.current = collabProvider
    }, [collabProvider])

    const isInitRef = useRef(true)
    const lastEmittedRef = useRef(initialBody)
    const canvasRootRef = useRef<HTMLDivElement | null>(null)
    const fileInputRef = useRef<HTMLInputElement | null>(null)
    const dragDepthRef = useRef(0)

    const [dragActive, setDragActive] = useState(false)
    const [uploadNotice, setUploadNotice] = useState<string | null>(null)
    const [linkPickerOpen, setLinkPickerOpen] = useState(false)
    const [linkInit, setLinkInit] = useState<{ url: string; text: string; wikiPos?: number }>({
      url: '',
      text: '',
    })

    const handleClickWikiLink = useCallback(
      (attrs: { target: string; anchor?: string | null; alias?: string | null; pos: number }) => {
        if (!editable) return
        setLinkInit({
          url: '',
          text: attrs.alias || attrs.target,
          wikiPos: attrs.pos,
        })
        setLinkPickerOpen(true)
      },
      [editable],
    )

    const effectiveSuggestingAuthor =
      suggestingAuthor ?? pageCollabProvider?.user.name ?? collabProvider?.user.name ?? ''

    const extensions = useMemo(() => {
      const base = createCloudDocExtensions({
        spaceId,
        nodeId,
        onClickWikiLink: handleClickWikiLink,
        suggestingMode: Boolean(suggestingMode && editable),
        suggestingAuthor: effectiveSuggestingAuthor,
        extraExtensions,
        collab: pageCollabProvider
          ? {
              document: pageCollabProvider.doc,
              fragment: pageCollabProvider.blocks,
              field: 'blocks',
              awareness: pageCollabProvider.awareness,
              provider: pageCollabProvider,
              user: pageCollabProvider.user,
            }
          : null,
      })

      const contextualPlaceholder = Placeholder.configure({
        showOnlyWhenEditable: true,
        showOnlyCurrent: true,
        includeChildren: true,
        placeholder: ({ node }) => {
          if (node.type.name === 'heading') {
            const level = Number(node.attrs.level ?? 1)
            if (level === 1) {
              return t('cloudDocs.placeholder.h1', {
                defaultValue: isZh ? '标题 1' : 'Heading 1',
              })
            }
            if (level === 2) {
              return t('cloudDocs.placeholder.h2', {
                defaultValue: isZh ? '标题 2' : 'Heading 2',
              })
            }
            return t('cloudDocs.placeholder.h3', {
              defaultValue: isZh ? '标题 3' : 'Heading 3',
            })
          }
          return t('cloudDocs.placeholder.paragraph', {
            defaultValue: isZh
              ? "输入 '/' 插入标题、提示框、折叠块、多栏或嵌入套件..."
              : "Type '/' to insert headings, callouts, toggles, columns, or embeds...",
          })
        },
      })

      return [...base.filter((ext) => ext.name !== 'placeholder'), contextualPlaceholder]
    },
      // Intentionally exclude suggestingMode/editable/author from extension recreation so toggling
      // Suggesting mode never tears down the TipTap editor instance; synced via commands below.
      // eslint-disable-next-line react-hooks/exhaustive-deps
      [spaceId, nodeId, t, isZh, handleClickWikiLink, pageCollabProvider, extraExtensions],
    )

    const editor = useEditor(
      {
        extensions,
        immediatelyRender: false,
        editable: pageCollabProvider
          ? editable && isCollabEditable(pageCollabProvider.getStatus())
          : editable,
        content: pageCollabProvider ? undefined : initialBody,
        contentType: 'markdown',
        editorProps: {
          attributes: {
            class: 'kanri-cloud-prose kanri-tiptap-editor min-h-[52vh] focus:outline-none',
            'data-testid': 'cloud-doc-tiptap-content',
          },
        },
        onCreate: () => {
          isInitRef.current = false
        },
        onUpdate: ({ editor: ed, transaction }) => {
          if (isInitRef.current || !transaction.docChanged) return
          if (isChangeOrigin(transaction)) return
          const md = ed.getMarkdown()
          lastEmittedRef.current = md
          onBodyChangeRef.current(md)
        },
      },
      [extensions],
    )

    useEffect(() => {
      if (!editor || editor.isDestroyed) return
      isInitRef.current = false
    }, [editor])

    // Sync editable prop & live Yjs ACL state
    useEffect(() => {
      if (!editor || editor.isDestroyed) return
      if (!pageCollabProvider) {
        editor.setEditable(editable, false)
        return
      }
      const unsub = pageCollabProvider.subscribeStatus((snap) => {
        if (editor.isDestroyed) return
        editor.setEditable(editable && isCollabEditable(snap), false)
        if (snap.synced) {
          const fm = pageCollabProvider.getPageFrontmatter()
          if (fm) onFrontmatterFromCollab?.(fm)
        }
      })
      const onPageMeta = () => {
        if (editor.isDestroyed) return
        const fm = pageCollabProvider.getPageFrontmatter()
        if (fm) onFrontmatterFromCollab?.(fm)
      }
      pageCollabProvider.pageMeta.observe(onPageMeta)
      return () => {
        unsub()
        pageCollabProvider.pageMeta.unobserve(onPageMeta)
      }
    }, [editor, editable, pageCollabProvider, onFrontmatterFromCollab])

    // Sync SuggestingPlugin enabled state & author attribution without recreating editor
    useEffect(() => {
      if (!editor || editor.isDestroyed) return
      editor.commands.setSuggestingMode(Boolean(suggestingMode && editable))
      if (effectiveSuggestingAuthor) {
        editor.commands.setSuggestingAuthor(effectiveSuggestingAuthor)
      }
    }, [editor, suggestingMode, editable, effectiveSuggestingAuthor])

    // Sync external body changes (e.g. edited in split Markdown pane or imported .docx)
    useEffect(() => {
      if (!editor || editor.isDestroyed || pageCollabProvider) return
      if (initialBody === lastEmittedRef.current) return
      lastEmittedRef.current = initialBody
      editor.commands.setContent(initialBody, {
        contentType: 'markdown',
        emitUpdate: false,
      })
    }, [editor, initialBody, pageCollabProvider])

    // Handle #block-<id> deep-link scrolling and temporary highlight pulse
    useEffect(() => {
      if (!editor || editor.isDestroyed || typeof window === 'undefined') return

      let highlightTimer: number | null = null
      let rafId: number | null = null

      const scrollToHashBlock = () => {
        if (editor.isDestroyed) return
        const match = BLOCK_HASH_RE.exec(window.location.hash)
        if (!match) return
        const blockId = match[1]
        if (!blockId) return

        const container = canvasRootRef.current ?? getMountedEditorDom(editor)
        if (!container) return
        const escaped =
          typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
            ? CSS.escape(blockId)
            : blockId.replace(/"/g, '\\"')
        const targetEl = container.querySelector<HTMLElement>(
          `[data-blockid="${escaped}"], [data-block-id="${escaped}"]`,
        )
        if (!targetEl) return

        targetEl.scrollIntoView({ behavior: 'smooth', block: 'center' })
        targetEl.classList.remove('kanri-block-anchor-highlight')
        // Force reflow so repeated hash navigation retriggers the pulse
        void targetEl.offsetWidth
        targetEl.classList.add('kanri-block-anchor-highlight')

        if (highlightTimer !== null) window.clearTimeout(highlightTimer)
        highlightTimer = window.setTimeout(() => {
          targetEl.classList.remove('kanri-block-anchor-highlight')
        }, 2400)
      }

      rafId = window.requestAnimationFrame(scrollToHashBlock)
      window.addEventListener('hashchange', scrollToHashBlock)
      return () => {
        if (rafId !== null) window.cancelAnimationFrame(rafId)
        if (highlightTimer !== null) window.clearTimeout(highlightTimer)
        window.removeEventListener('hashchange', scrollToHashBlock)
      }
    }, [editor, nodeId])

    // Trigger [[ wikilink picker when user types "[["
    useEffect(() => {
      if (!editor || editor.isDestroyed || !editable) return
      const onUpdate = () => {
        if (editor.isDestroyed) return
        const { selection } = editor.state
        if (!selection.empty) return
        const { $from } = selection
        const textBefore = $from.parent.textBetween(
          Math.max(0, $from.parentOffset - 2),
          $from.parentOffset,
        )
        if (textBefore === '[[') {
          editor
            .chain()
            .deleteRange({ from: selection.from - 2, to: selection.from })
            .run()
          setLinkInit({ url: '', text: '' })
          setLinkPickerOpen(true)
        }
      }
      editor.on('update', onUpdate)
      return () => {
        editor.off('update', onUpdate)
      }
    }, [editor, editable])

    useImperativeHandle(
      ref,
      () => ({
        getMarkdown: () => {
          if (!editor || editor.isDestroyed) return lastEmittedRef.current
          const md = editor.getMarkdown()
          lastEmittedRef.current = md
          return md
        },
        setMarkdown: (nextBody: string) => {
          lastEmittedRef.current = nextBody
          if (!editor || editor.isDestroyed) return
          editor.commands.setContent(nextBody, {
            contentType: 'markdown',
            emitUpdate: false,
          })
        },
        focus: (position?: 'start' | 'end') => {
          if (!editor || editor.isDestroyed) return
          if (position) {
            editor.commands.focus(position)
          } else {
            editor.commands.focus()
          }
        },
        getEditor: () => (editor && !editor.isDestroyed ? editor : null),
      }),
      [editor],
    )

    const uploadFiles = useCallback(
      async (files: File[]) => {
        if (!editor || editor.isDestroyed || !editable || files.length === 0) return
        if (!canUpload) {
          toast.error(t('cloudDocs.upload.noPermission'))
          return
        }
        const limit = pLimit(Math.max(1, Math.min(4, portalConfig?.editorMaxConcurrentUploads ?? 3)))
        await Promise.all(
          files.slice(0, portalConfig?.editorMaxFilesPerBatch ?? 10).map((file) =>
            limit(async () => {
              if (file.size > maxFileBytes) {
                toast.error(t('cloudDocs.upload.tooLarge', { max: formatBytes(maxFileBytes) }))
                return
              }
              setUploadNotice(t('cloudDocs.upload.uploading', { name: file.name, percent: 5 }))
              try {
                const uploaded = await uploadCloudDocAttachment({
                  spaceId,
                  parentId,
                  file,
                  portal: portalConfig,
                  onProgress: (pct) => {
                    setUploadNotice(
                      t('cloudDocs.upload.uploading', { name: file.name, percent: pct }),
                    )
                  },
                })
                // KanriImageNodeView renders images inline and non-image kanri-node:// files as rich attachment cards.
                editor
                  .chain()
                  .focus()
                  .insertContent({
                    type: 'image',
                    attrs: { src: uploaded.uri, alt: uploaded.name },
                  })
                  .run()
                toast.success(t('cloudDocs.upload.uploaded', { name: uploaded.name }))
              } catch (err) {
                toast.error(
                  mapApiError(err, t('cloudDocs.upload.failed', { name: file.name })).message,
                )
              } finally {
                setUploadNotice(null)
              }
            }),
          ),
        )
      },
      [editor, editable, canUpload, maxFileBytes, portalConfig, spaceId, parentId, t],
    )

    const openLinkPicker = useCallback(() => {
      if (!editor || editor.isDestroyed) return
      const attrs = editor.getAttributes('link') as { href?: string }
      const { from, to } = editor.state.selection
      const selected = from < to ? editor.state.doc.textBetween(from, to, ' ') : ''
      setLinkInit({ url: attrs?.href ?? '', text: selected })
      setLinkPickerOpen(true)
    }, [editor])

    const handleBottomCanvasClick = useCallback(
      (e: React.MouseEvent<HTMLDivElement>) => {
        if (!editor || editor.isDestroyed || !editable) return
        const root = canvasRootRef.current
        const pmDom = getMountedEditorDom(editor)
        if (!root || !pmDom) return

        const clickedRootDirectly = e.target === root
        const clickedPmBackground = e.target === pmDom
        if (!clickedRootDirectly && !clickedPmBackground) return

        const lastChild = pmDom.lastElementChild as HTMLElement | null
        if (lastChild) {
          const lastRect = lastChild.getBoundingClientRect()
          if (e.clientY <= lastRect.bottom + 4) return
        }

        const { doc } = editor.state
        const lastNode = doc.lastChild
        const isTrailingEmptyParagraph =
          lastNode && lastNode.type.name === 'paragraph' && lastNode.content.size === 0

        if (isTrailingEmptyParagraph) {
          editor.commands.focus('end')
          return
        }

        const endPos = doc.content.size
        editor
          .chain()
          .focus()
          .insertContentAt(endPos, { type: 'paragraph' }, { updateSelection: true })
          .run()
      },
      [editor, editable],
    )

    const triggerMention = useCallback(() => {
      if (!editor || editor.isDestroyed) return
      editor.chain().focus().insertContent('@').run()
    }, [editor])

    const triggerUpload = useCallback(() => {
      fileInputRef.current?.click()
    }, [])

    return (
      <div
        ref={canvasRootRef}
        data-cloud-editor-canvas
        className={cn(
          'relative min-h-[54vh] transition-colors',
          dragActive && 'rounded-2xl ring-2 ring-primary/50 ring-offset-4 ring-offset-background',
        )}
        onClick={handleBottomCanvasClick}
        onPaste={(e) => {
          if (!editable || portalConfig?.editorPasteUploadEnabled === false) return
          const files = Array.from(e.clipboardData?.files ?? [])
          if (files.length > 0) {
            e.preventDefault()
            void uploadFiles(files)
          }
        }}
        onDragEnter={(e) => {
          if (!editable || portalConfig?.editorDropUploadEnabled === false) return
          if (!Array.from(e.dataTransfer?.types ?? []).includes('Files')) return
          e.preventDefault()
          dragDepthRef.current += 1
          setDragActive(true)
        }}
        onDragOver={(e) => {
          if (!editable || !dragActive) return
          e.preventDefault()
        }}
        onDragLeave={(e) => {
          if (!dragActive) return
          e.preventDefault()
          dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
          if (dragDepthRef.current === 0) setDragActive(false)
        }}
        onDrop={(e) => {
          dragDepthRef.current = 0
          setDragActive(false)
          if (!editable || portalConfig?.editorDropUploadEnabled === false) return
          const files = Array.from(e.dataTransfer?.files ?? [])
          if (files.length > 0) {
            e.preventDefault()
            void uploadFiles(files)
          }
        }}
      >
        <input
          ref={fileInputRef}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            const list = Array.from(e.target.files ?? [])
            e.target.value = ''
            if (list.length > 0) void uploadFiles(list)
          }}
        />

        {dragActive && (
          <div className="pointer-events-none absolute inset-0 z-40 flex items-center justify-center rounded-2xl bg-primary/10 backdrop-blur-[1px]">
            <div className="flex items-center gap-2 rounded-xl border border-primary/40 bg-background/95 px-4 py-2.5 text-sm font-medium text-primary shadow-lg">
              <Upload className="size-4" />
              <span>{t('cloudDocs.upload.dropHint')}</span>
            </div>
          </div>
        )}

        {uploadNotice && (
          <div className="sticky top-2 z-30 mb-3 flex items-center gap-2 rounded-lg border border-primary/30 bg-primary/10 px-3 py-1.5 text-xs text-primary">
            <Loader2 className="size-3.5 animate-spin" />
            <span>{uploadNotice}</span>
          </div>
        )}

        <EditorContent editor={editor} />

        <TableContextControls editor={editor} />

        <BlockGutterHandle
          editor={editor}
          editable={editable}
          spaceId={spaceId}
          parentNodeId={nodeId}
          onTriggerUpload={triggerUpload}
          onOpenLinkPicker={openLinkPicker}
          onTriggerMention={triggerMention}
        />

        <InlineSuggestionBubble editor={editor} editable={editable} />

        {editor && !editor.isDestroyed && editable && (
          <SelectionBubbleMenu
            editor={editor}
            aiEnabled={aiEnabled}
            onOpenLinkPicker={openLinkPicker}
            onRequestComment={onRequestCommentSelection}
            onProposeSuggestion={onProposeSuggestion}
          />
        )}

        {editable && (
          <>
            <SlashCommandPalette
              editor={editor}
              spaceId={spaceId}
              parentNodeId={nodeId}
              onTriggerUpload={triggerUpload}
              onOpenLinkPicker={openLinkPicker}
              onTriggerMention={triggerMention}
            />
            <MentionAutocomplete editor={editor} />
          </>
        )}

        <LinkAndWikiPickerModal
          open={linkPickerOpen}
          spaceId={spaceId}
          initialUrl={linkInit.url}
          initialText={linkInit.text}
          canUpload={canUpload}
          onOpenChange={setLinkPickerOpen}
          onSelectWikiLink={(target, alias) => {
            if (!editor || editor.isDestroyed) return
            if (typeof linkInit.wikiPos === 'number') {
              editor
                .chain()
                .focus()
                .setNodeSelection(linkInit.wikiPos)
                .updateAttributes('wikiLink', { target, alias: alias ?? null })
                .run()
              return
            }
            editor
              .chain()
              .focus()
              .insertContent([
                { type: 'wikiLink', attrs: { target, alias: alias ?? null } },
                { type: 'text', text: ' ' },
              ])
              .run()
          }}
          onSelectExternalLink={(url, label) => {
            if (!editor) return
            const { from, to } = editor.state.selection
            if (from < to && !label) {
              editor.chain().focus().extendMarkRange('link').setLink({ href: url }).run()
            } else if (from < to && label) {
              editor
                .chain()
                .focus()
                .deleteRange({ from, to })
                .insertContent({
                  type: 'text',
                  text: label,
                  marks: [{ type: 'link', attrs: { href: url } }],
                })
                .run()
            } else {
              editor
                .chain()
                .focus()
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
