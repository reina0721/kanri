import type { AnyExtension } from '@tiptap/react'
import Highlight from '@tiptap/extension-highlight'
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
import { WikiLinkExtension, type WikiLinkOptions } from './extensions/WikiLinkExtension'
import { WysiwygUploadPlaceholderExtension } from './wysiwygUploadPlaceholder'

export interface MarkdownExtensionOptions {
  placeholder?: string
  onClickWikiLink?: WikiLinkOptions['onClickWikiLink']
  includeUiPlugins?: boolean
}

export function createKanriMarkdownExtensions(
  opts: MarkdownExtensionOptions = {},
): AnyExtension[] {
  const extensions: AnyExtension[] = [
    StarterKit.configure({
      codeBlock: false,
      link: false,
    }),
    ContainerCalloutExtension,
    CalloutExtension,
    MermaidBlockExtension,
    KanriCodeBlockExtension,
    BlockMathExtension,
    InlineMathExtension,
    WikiLinkExtension.configure({
      onClickWikiLink: opts.onClickWikiLink,
    }),
    RawSpecialBlockExtension,
    RawMarkdownBlockExtension,
    RawInlineTokenExtension,
    Highlight.configure({ multicolor: false }),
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
