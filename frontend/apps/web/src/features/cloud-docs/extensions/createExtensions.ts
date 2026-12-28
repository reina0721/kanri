'use client'

import Collaboration, { isChangeOrigin } from '@tiptap/extension-collaboration'
import CollaborationCaret from '@tiptap/extension-collaboration-caret'
import Highlight from '@tiptap/extension-highlight'
import Link from '@tiptap/extension-link'
import NodeRange from '@tiptap/extension-node-range'
import Placeholder from '@tiptap/extension-placeholder'
import { Table } from '@tiptap/extension-table'
import TableCell from '@tiptap/extension-table-cell'
import TableHeader from '@tiptap/extension-table-header'
import TableRow from '@tiptap/extension-table-row'
import TaskItem from '@tiptap/extension-task-item'
import TaskList from '@tiptap/extension-task-list'
import Typography from '@tiptap/extension-typography'
import UniqueID from '@tiptap/extension-unique-id'
import { Markdown } from '@tiptap/markdown'
import type { AnyExtension, Extensions } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import type { Awareness } from 'y-protocols/awareness'
import type * as Y from 'yjs'
import { CalloutExtension, ContainerCalloutExtension } from './CalloutExtension'
import { KanriCodeBlockExtension } from './CodeBlockExtension'
import { ColumnsExtension } from './ColumnsExtension'
import { KanriImageExtension } from './ImageAttachmentExtension'
import { BlockMathExtension, InlineMathExtension } from './MathExtensions'
import { MentionExtension } from './MentionExtension'
import { MermaidBlockExtension } from './MermaidExtension'
import { PollBlockExtension } from './PollExtension'
import { SlashCommandExtension } from './SlashCommandExtension'
import { SuggestingExtension } from './SuggestingPlugin'
import {
  RawMarkdownBlockExtension,
  SuggestionDeleteMark,
  SuggestionInsertMark,
} from './SuggestionMarks'
import { ToggleDetailsExtension } from './ToggleDetailsExtension'
import { WikiLinkExtension, type WikiLinkOptions } from './WikiLinkExtension'

export const UNIQUE_ID_BLOCK_TYPES: string[] = [
  'paragraph',
  'heading',
  'bulletList',
  'orderedList',
  'taskList',
  'blockquote',
  'codeBlock',
  'callout',
  'table',
  'columnList',
]

export interface CloudDocCollabProviderLike {
  awareness: Awareness
  on?: (event: string, listener: (...args: unknown[]) => void) => unknown
  off?: (event: string, listener: (...args: unknown[]) => void) => unknown
}

export interface CloudDocCollabOptions {
  document: Y.Doc
  fragment?: Y.XmlFragment
  field?: string
  awareness: Awareness
  provider?: CloudDocCollabProviderLike
  user: {
    name: string
    color: string
    avatar?: string
    accountId?: string
  }
}

export interface CreateCloudDocExtensionsOptions {
  spaceId?: string
  nodeId?: string
  placeholder?: string
  onClickWikiLink?: WikiLinkOptions['onClickWikiLink']
  collab?: CloudDocCollabOptions | null
  compact?: boolean
  suggestingMode?: boolean
  suggestingAuthor?: string
  extraExtensions?: Extensions
}

export function createCloudDocExtensions(
  opts: CreateCloudDocExtensionsOptions = {},
): AnyExtension[] {
  const extensions: AnyExtension[] = [
    StarterKit.configure({
      codeBlock: false,
      link: false,
      trailingNode: opts.collab ? false : {},
      ...(opts.collab ? { undoRedo: false } : {}),
    }),
    SlashCommandExtension,
    ContainerCalloutExtension,
    CalloutExtension,
    ...ColumnsExtension,
    MermaidBlockExtension,
    KanriCodeBlockExtension,
    BlockMathExtension,
    InlineMathExtension,
    ToggleDetailsExtension,
    MentionExtension,
    WikiLinkExtension.configure({
      onClickWikiLink: opts.onClickWikiLink,
    }),
    SuggestionInsertMark,
    SuggestionDeleteMark,
    SuggestingExtension.configure({
      enabled: Boolean(opts.suggestingMode),
      author: opts.suggestingAuthor ?? opts.collab?.user.name ?? '',
    }),
    RawMarkdownBlockExtension,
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
    NodeRange.configure({
      key: null,
    }),
    UniqueID.configure({
      attributeName: 'blockId',
      types: UNIQUE_ID_BLOCK_TYPES,
      filterTransaction: opts.collab ? (tr) => !isChangeOrigin(tr) : null,
    }),
    Placeholder.configure({
      placeholder: opts.placeholder ?? 'Type "/" for blocks, "@" to mention…',
    }),
    Markdown.configure({
      markedOptions: {
        gfm: true,
        breaks: false,
      },
    }),
  ]

  if (!opts.compact) {
    extensions.push(
      PollBlockExtension.configure({
        spaceId: opts.spaceId ?? '',
        nodeId: opts.nodeId ?? '',
      }),
    )
  }

  if (opts.collab) {
    const caretProvider: CloudDocCollabProviderLike = opts.collab.provider ?? {
      awareness: opts.collab.awareness,
      on: () => {},
      off: () => {},
    }
    extensions.push(
      Collaboration.configure(
        opts.collab.fragment
          ? { fragment: opts.collab.fragment }
          : {
              document: opts.collab.document,
              field: opts.collab.field ?? 'blocks',
            },
      ),
      CollaborationCaret.configure({
        provider: caretProvider,
        user: opts.collab.user,
        render: (user: Record<string, unknown>) => {
          const cursor = document.createElement('span')
          cursor.className = 'collaboration-carets__caret'
          cursor.style.borderLeftColor = String(user.color || '#3370ff')

          const label = document.createElement('span')
          label.className = 'collaboration-carets__label'
          label.style.backgroundColor = String(user.color || '#3370ff')
          label.textContent = String(user.name || 'Peer')

          cursor.appendChild(label)
          return cursor
        },
      }),
    )
  }

  if (opts.extraExtensions && opts.extraExtensions.length > 0) {
    extensions.push(...opts.extraExtensions)
  }

  return extensions
}
