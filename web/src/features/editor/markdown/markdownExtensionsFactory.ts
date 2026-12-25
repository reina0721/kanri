import type { AnyExtension } from '@tiptap/react'
import Collaboration from '@tiptap/extension-collaboration'
import CollaborationCaret from '@tiptap/extension-collaboration-caret'
import Highlight from '@tiptap/extension-highlight'
import type { Awareness } from 'y-protocols/awareness'
import type * as Y from 'yjs'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import { Table } from '@tiptap/extension-table'
import TableCell from '@tiptap/extension-table-cell'
import TableHeader from '@tiptap/extension-table-header'
import TableRow from '@tiptap/extension-table-row'
import TaskItem from '@tiptap/extension-task-item'
import TaskList from '@tiptap/extension-task-list'
import Typography from '@tiptap/extension-typography'
import { Markdown } from '@tiptap/markdown'
import StarterKit from '@tiptap/starter-kit'
import { BlockIdExtension } from '../../../../packages/domains/cloud-docs/src/BlockIdExtension'
import { CalloutExtension, ContainerCalloutExtension } from './extensions/CalloutExtension'
import { KanriCodeBlockExtension } from './extensions/KanriCodeBlockExtension'
import { KanriImageExtension } from './extensions/KanriImageExtension'
import { BlockMathExtension, InlineMathExtension } from './extensions/MathExtensions'
import { MermaidBlockExtension } from './extensions/MermaidBlockExtension'
import {
  RawInlineTokenExtension,
  RawMarkdownBlockExtension,
  RawSpecialBlockExtension,
} from './extensions/RawPreservationExtensions'
import {
  BookmarkCardExtension,
  SuggestionDeleteMark,
  SuggestionInsertMark,
  ToggleDetailsExtension,
} from './extensions/RichWorkspaceBlocksExtension'
import { WikiLinkExtension, type WikiLinkOptions } from './extensions/WikiLinkExtension'
import { WysiwygUploadPlaceholderExtension } from './wysiwygUploadPlaceholder'

export const COLLAB_BLOCKS_FIELD = 'blocks'
export const PAGE_META_FRONTMATTER_KEY = 'frontmatter'
export const LEGACY_PAGE_META_FRONTMATTER_KEY = 'frontmatterRaw'

export interface MarkdownCollabOptions {
  document: Y.Doc
  field?: string
  fragment?: Y.XmlFragment
  awareness: Awareness
  user: {
    name: string
    color: string
    avatar?: string
    accountId?: string
  }
}

export interface MarkdownExtensionOptions {
  placeholder?: string
  onClickWikiLink?: WikiLinkOptions['onClickWikiLink']
  includeUiPlugins?: boolean
  collab?: MarkdownCollabOptions | null
}

export function createKanriMarkdownExtensions(
  opts: MarkdownExtensionOptions = {},
): AnyExtension[] {
  const extensions: AnyExtension[] = [
    StarterKit.configure({
      codeBlock: false,
      link: false,
      ...(opts.collab ? { undoRedo: false } : {}),
    }),
    BlockIdExtension,
    ContainerCalloutExtension,
    CalloutExtension,
    MermaidBlockExtension,
    KanriCodeBlockExtension,
    BlockMathExtension,
    InlineMathExtension,
    ToggleDetailsExtension,
    BookmarkCardExtension,
    SuggestionInsertMark,
    SuggestionDeleteMark,
    WikiLinkExtension.configure({
      onClickWikiLink: opts.onClickWikiLink,
    }),
    RawSpecialBlockExtension,
    RawMarkdownBlockExtension,
    RawInlineTokenExtension,
    Highlight.configure({ multicolor: true }),
    Link.configure({
      openOnClick: false,
      autolink: true,
      HTMLAttributes: {
        rel: 'noopener noreferrer nofollow',
      },
    }),
    KanriImageExtension.configure({
      allowBase64: false,
      HTMLAttributes: {
        class: 'rounded-lg max-w-full my-2',
      },
    }),
    Table.configure({ resizable: false }),
    TableRow,
    TableHeader,
    TableCell,
    TaskList,
    TaskItem.configure({ nested: true }),
    Typography,
    Markdown.configure({
      markedOptions: {
        gfm: true,
        breaks: false,
      },
    }),
  ]

  if (opts.collab) {
    extensions.push(
      Collaboration.configure(
        opts.collab.fragment
          ? { fragment: opts.collab.fragment }
          : {
              document: opts.collab.document,
              field: opts.collab.field ?? COLLAB_BLOCKS_FIELD,
            },
      ),
      CollaborationCaret.configure({
        provider: { awareness: opts.collab.awareness },
        user: opts.collab.user,
        render: (user: Record<string, unknown>) => {
          const cursor = document.createElement('span')
          cursor.className = 'collaboration-carets__caret'
          cursor.style.borderLeft = `2px solid ${String(user.color || '#2563eb')}`
          cursor.style.position = 'relative'
          cursor.style.marginLeft = '-1px'
          cursor.style.marginRight = '-1px'
          cursor.style.pointerEvents = 'none'

          const label = document.createElement('span')
          label.className = 'collaboration-carets__label'
          label.style.backgroundColor = String(user.color || '#2563eb')
          label.style.color = '#ffffff'
          label.style.fontSize = '10px'
          label.style.fontWeight = '600'
          label.style.lineHeight = '1'
          label.style.padding = '2px 5px'
          label.style.borderRadius = '4px 4px 4px 0'
          label.style.position = 'absolute'
          label.style.top = '-1.35em'
          label.style.left = '-1px'
          label.style.whiteSpace = 'nowrap'
          label.style.userSelect = 'none'
          label.textContent = String(user.name || 'Peer')

          cursor.appendChild(label)
          return cursor
        },
      }),
    )
  }

  if (opts.includeUiPlugins !== false) {
    extensions.push(
      Placeholder.configure({
        placeholder: opts.placeholder ?? 'Type "/" for commands…',
      }),
      WysiwygUploadPlaceholderExtension,
    )
  }

  return extensions
}
