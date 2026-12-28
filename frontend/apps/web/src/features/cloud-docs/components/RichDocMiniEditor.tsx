'use client'

import { EditorContent, useEditor } from '@tiptap/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { cn } from '@/lib/utils'
import '../i18n'
import '../styles.css'
import { createCloudDocExtensions } from '../extensions/createExtensions'
import { LinkAndWikiPickerModal } from './LinkAndWikiPickerModal'
import { SelectionBubbleMenu } from './SelectionBubbleMenu'
import { SlashCommandPalette } from './SlashCommandPalette'

export interface RichDocMiniEditorProps {
  value: string
  onChange: (md: string) => void
  readOnly?: boolean
  placeholder?: string
  spaceId?: string
  className?: string
}

export function RichDocMiniEditor({
  value,
  onChange,
  readOnly = false,
  placeholder,
  spaceId = '',
  className,
}: RichDocMiniEditorProps) {
  const onChangeRef = useRef(onChange)
  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])

  const lastValueRef = useRef(value)
  const [linkOpen, setLinkOpen] = useState(false)

  const extensions = useMemo(
    () =>
      createCloudDocExtensions({
        compact: true,
        placeholder: placeholder ?? 'Write Markdown or type "/"…',
      }),
    [placeholder],
  )

  const editor = useEditor(
    {
      extensions,
      immediatelyRender: false,
      editable: !readOnly,
      content: value,
      contentType: 'markdown',
      editorProps: {
        attributes: {
          class: 'kanri-cloud-prose min-h-[120px] px-3 py-2 text-sm focus:outline-none',
          'data-testid': 'rich-doc-mini-editor-content',
        },
      },
      onUpdate: ({ editor: ed, transaction }) => {
        if (!transaction.docChanged) return
        const nextMd = ed.getMarkdown()
        lastValueRef.current = nextMd
        onChangeRef.current(nextMd)
      },
    },
    [extensions],
  )

  useEffect(() => {
    editor?.setEditable(!readOnly, false)
  }, [editor, readOnly])

  useEffect(() => {
    if (!editor) return
    if (value === lastValueRef.current) return
    lastValueRef.current = value
    editor.commands.setContent(value, { contentType: 'markdown', emitUpdate: false })
  }, [editor, value])

  return (
    <div
      data-cloud-editor-canvas
      className={cn(
        'relative rounded-xl border border-border/80 bg-background transition-colors focus-within:border-primary/50',
        readOnly && 'bg-muted/20',
        className,
      )}
      data-testid="rich-doc-mini-editor"
    >
      {editor && !readOnly && (
        <>
          <SelectionBubbleMenu
            editor={editor}
            compact
            onOpenLinkPicker={() => setLinkOpen(true)}
          />
          <SlashCommandPalette editor={editor} compact />
        </>
      )}

      <EditorContent editor={editor} />

      {!readOnly && (
        <LinkAndWikiPickerModal
          open={linkOpen}
          spaceId={spaceId}
          canUpload={false}
          onOpenChange={setLinkOpen}
          onSelectWikiLink={(target, alias) => {
            editor
              ?.chain()
              .focus()
              .insertContent({ type: 'wikiLink', attrs: { target, alias: alias ?? null } })
              .run()
          }}
          onSelectExternalLink={(url, label) => {
            if (!editor) return
            const { from, to } = editor.state.selection
            if (from < to && !label) {
              editor.chain().focus().extendMarkRange('link').setLink({ href: url }).run()
            } else {
              editor
                .chain()
                .focus()
                .insertContent({
                  type: 'text',
                  text: label || url,
                  marks: [{ type: 'link', attrs: { href: url } }],
                })
                .run()
            }
          }}
          onRemoveLink={() => editor?.chain().focus().extendMarkRange('link').unsetLink().run()}
        />
      )}
    </div>
  )
}
