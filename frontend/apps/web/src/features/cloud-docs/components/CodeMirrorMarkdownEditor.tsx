'use client'

import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { yamlFrontmatter } from '@codemirror/lang-yaml'
import {
  bracketMatching,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  LanguageDescription,
  syntaxHighlighting,
  syntaxTree,
  type TagStyle,
} from '@codemirror/language'
import { search, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState, RangeSetBuilder, type Extension } from '@codemirror/state'
import { color as oneDarkColor, oneDarkHighlightStyle } from '@codemirror/theme-one-dark'
import {
  Decoration,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
  ViewPlugin,
  type DecorationSet,
  type ViewUpdate,
} from '@codemirror/view'
import {
  AlertCircle,
  Bold,
  ChevronsUpDown,
  Code,
  FileCode2,
  Heading2,
  Italic,
  List,
  Quote,
  Table2,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { yCollab, ySyncAnnotation, yUndoManagerKeymap } from 'y-codemirror.next'
import { cn } from '@/lib/utils'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cleanMarkdownArtifacts } from '../utils/frontmatter'
import type { KanriYjsProvider } from '../utils/yjsProvider'

const MONO_FONT_FAMILY =
  "'JetBrains Mono', 'Fira Code', 'Cascadia Code', 'SFMono-Regular', ui-monospace, monospace"

// Lazy-loaded language definitions for fenced code blocks inside Markdown
const fencedCodeLanguages: LanguageDescription[] = [
  LanguageDescription.of({
    name: 'JavaScript',
    alias: ['js', 'jsx', 'mjs', 'cjs'],
    load: () => import('@codemirror/lang-javascript').then((m) => m.javascript({ jsx: true })),
  }),
  LanguageDescription.of({
    name: 'TypeScript',
    alias: ['ts', 'tsx', 'mts', 'cts'],
    load: () =>
      import('@codemirror/lang-javascript').then((m) =>
        m.javascript({ jsx: true, typescript: true }),
      ),
  }),
  LanguageDescription.of({
    name: 'JSON',
    alias: ['json', 'jsonc'],
    load: () => import('@codemirror/lang-json').then((m) => m.json()),
  }),
  LanguageDescription.of({
    name: 'YAML',
    alias: ['yaml', 'yml'],
    load: () => import('@codemirror/lang-yaml').then((m) => m.yaml()),
  }),
  LanguageDescription.of({
    name: 'Go',
    alias: ['go', 'golang'],
    load: () => import('@codemirror/lang-go').then((m) => m.go()),
  }),
  LanguageDescription.of({
    name: 'Python',
    alias: ['py', 'python'],
    load: () => import('@codemirror/lang-python').then((m) => m.python()),
  }),
  LanguageDescription.of({
    name: 'Rust',
    alias: ['rs', 'rust'],
    load: () => import('@codemirror/lang-rust').then((m) => m.rust()),
  }),
  LanguageDescription.of({
    name: 'SQL',
    alias: ['sql', 'postgres', 'postgresql', 'sqlite', 'mysql'],
    load: () => import('@codemirror/lang-sql').then((m) => m.sql()),
  }),
  LanguageDescription.of({
    name: 'HTML',
    alias: ['html', 'htm', 'xml', 'svg'],
    load: () => import('@codemirror/lang-html').then((m) => m.html()),
  }),
  LanguageDescription.of({
    name: 'CSS',
    alias: ['css', 'scss'],
    load: () => import('@codemirror/lang-css').then((m) => m.css()),
  }),
]

interface SyntaxPalette {
  heading: string
  link: string
  strong: string
  emphasis: string
  keyword: string
  property: string
  fn: string
  constant: string
  ivory: string
  type: string
  operator: string
  comment: string
  string: string
  invalid: string
}

const LIGHT_PALETTE: SyntaxPalette = {
  heading: '#1d4ed8', // Crisp indigo-blue, zero underline
  link: '#0284c7', // Sky blue, zero underline
  strong: '#9a3412', // Warm amber-slate
  emphasis: '#7c3aed', // Muted violet
  keyword: '#7c3aed',
  property: '#0e7490', // Cyan-700 for YAML/object keys
  fn: '#2563eb',
  constant: '#b45309',
  ivory: '#1f2328',
  type: '#0f766e',
  operator: '#0284c7',
  comment: '#64748b',
  string: '#047857', // Emerald-700 for strings & code literals
  invalid: '#dc2626',
}

const DARK_PALETTE: SyntaxPalette = {
  heading: '#89b4fa', // Catppuccin sky-blue, zero underline
  link: '#74c7ec', // Sky blue, zero underline
  strong: '#fab387', // Warm peach-amber
  emphasis: '#cba6f7', // Soft lavender-violet
  keyword: '#cba6f7',
  property: '#89dceb', // Cyan for YAML/object keys
  fn: '#89b4fa',
  constant: '#fab387',
  ivory: '#cdd6f4',
  type: '#f9e2af',
  operator: '#74c7ec',
  comment: '#7f849c',
  string: '#a6e3a1', // Emerald-mint for strings & code literals
  invalid: '#f38ba8',
}

/**
 * Derives a programmer-grade HighlightStyle from CodeMirror's tag table without
 * ever loading `defaultHighlightStyle` (which forces ugly underlines on headings).
 */
function buildProgrammerHighlightStyle(palette: SyntaxPalette): HighlightStyle {
  const colorMap: Record<string, string> = {
    [oneDarkColor.violet]: palette.keyword,
    [oneDarkColor.coral]: palette.property,
    [oneDarkColor.malibu]: palette.fn,
    [oneDarkColor.whiskey]: palette.constant,
    [oneDarkColor.ivory]: palette.ivory,
    [oneDarkColor.chalky]: palette.type,
    [oneDarkColor.cyan]: palette.operator,
    [oneDarkColor.stone]: palette.comment,
    [oneDarkColor.sage]: palette.string,
    [oneDarkColor.invalid]: palette.invalid,
  }

  const specs: TagStyle[] = oneDarkHighlightStyle.specs.map((spec) => {
    const rawColor = typeof spec.color === 'string' ? spec.color : undefined
    const isHeading = spec.fontWeight === 'bold' && rawColor === oneDarkColor.coral
    if (isHeading) {
      return {
        tag: spec.tag,
        color: palette.heading,
        fontWeight: '700',
        textDecoration: 'none',
      }
    }
    if (spec.textDecoration === 'underline') {
      return {
        tag: spec.tag,
        color: palette.link,
        textDecoration: 'none',
      }
    }
    if (spec.fontWeight === 'bold') {
      return {
        tag: spec.tag,
        color: palette.strong,
        fontWeight: '600',
      }
    }
    if (spec.fontStyle === 'italic') {
      return {
        tag: spec.tag,
        color: palette.emphasis,
        fontStyle: 'italic',
      }
    }
    if (spec.textDecoration === 'line-through') {
      return {
        tag: spec.tag,
        color: palette.comment,
        textDecoration: 'line-through',
      }
    }
    const mappedColor = rawColor ? (colorMap[rawColor] ?? rawColor) : undefined
    return mappedColor
      ? { tag: spec.tag, color: mappedColor, textDecoration: 'none' }
      : { tag: spec.tag, textDecoration: 'none' }
  })

  return HighlightStyle.define(specs)
}

const lightHighlightStyle = buildProgrammerHighlightStyle(LIGHT_PALETTE)
const darkHighlightStyle = buildProgrammerHighlightStyle(DARK_PALETTE)

// Surgical Lezer syntax-tree decorations for Markdown & YAML frontmatter tokens
const mdMark = (cls: string) => Decoration.mark({ class: cls })

const DEC_HEADING = mdMark('cm-md-heading')
const DEC_HEADING_MARK = mdMark('cm-md-heading-mark')
const DEC_STRONG = mdMark('cm-md-strong')
const DEC_EMPHASIS = mdMark('cm-md-emphasis')
const DEC_INLINE_CODE = mdMark('cm-md-inline-code')
const DEC_CODE_MARK = mdMark('cm-md-code-mark')
const DEC_CODE_INFO = mdMark('cm-md-code-info')
const DEC_LINK = mdMark('cm-md-link')
const DEC_URL = mdMark('cm-md-url')
const DEC_BLOCKQUOTE = mdMark('cm-md-blockquote')
const DEC_QUOTE_MARK = mdMark('cm-md-quote-mark')
const DEC_LIST_MARK = mdMark('cm-md-list-mark')
const DEC_HR = mdMark('cm-md-hr')
const DEC_FM_DELIM = mdMark('cm-md-fm-delim')
const DEC_YAML_KEY = mdMark('cm-md-yaml-key')
const DEC_YAML_STRING = mdMark('cm-md-yaml-string')

function buildMarkdownDecorations(view: EditorView): DecorationSet {
  const ranges: Array<{ from: number; to: number; deco: Decoration }> = []
  const tree = syntaxTree(view.state)

  for (const { from, to } of view.visibleRanges) {
    tree.iterate({
      from,
      to,
      enter(node) {
        if (node.from >= node.to) return
        const name = node.name
        if (
          name === 'ATXHeading1' ||
          name === 'ATXHeading2' ||
          name === 'ATXHeading3' ||
          name === 'ATXHeading4' ||
          name === 'ATXHeading5' ||
          name === 'ATXHeading6' ||
          name === 'SetextHeading1' ||
          name === 'SetextHeading2'
        ) {
          ranges.push({ from: node.from, to: node.to, deco: DEC_HEADING })
        } else if (name === 'HeaderMark') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_HEADING_MARK })
        } else if (name === 'StrongEmphasis') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_STRONG })
        } else if (name === 'Emphasis') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_EMPHASIS })
        } else if (name === 'InlineCode') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_INLINE_CODE })
        } else if (name === 'CodeMark') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_CODE_MARK })
        } else if (name === 'CodeInfo') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_CODE_INFO })
        } else if (name === 'Link' || name === 'Image') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_LINK })
        } else if (name === 'URL' || name === 'Autolink') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_URL })
        } else if (name === 'Blockquote') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_BLOCKQUOTE })
        } else if (name === 'QuoteMark') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_QUOTE_MARK })
        } else if (name === 'ListMark' || name === 'TaskMarker') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_LIST_MARK })
        } else if (name === 'HorizontalRule') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_HR })
        } else if (name === 'DashLine' || name === 'DirectiveEnd' || name === 'DocumentEnd') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_FM_DELIM })
        } else if (name === 'Key') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_YAML_KEY })
        } else if (name === 'QuotedLiteral') {
          ranges.push({ from: node.from, to: node.to, deco: DEC_YAML_STRING })
        }
      },
    })
  }

  // Also decorate YAML frontmatter `---` delimiter lines when parsed as Frontmatter container
  const doc = view.state.doc
  if (doc.lines >= 2 && doc.line(1).text.trim() === '---') {
    const firstLine = doc.line(1)
    ranges.push({ from: firstLine.from, to: firstLine.to, deco: DEC_FM_DELIM })
    const maxScan = Math.min(doc.lines, 80)
    for (let ln = 2; ln <= maxScan; ln += 1) {
      const line = doc.line(ln)
      if (line.text.trim() === '---') {
        ranges.push({ from: line.from, to: line.to, deco: DEC_FM_DELIM })
        break
      }
    }
  }

  ranges.sort((a, b) => a.from - b.from || a.to - b.to)
  const builder = new RangeSetBuilder<Decoration>()
  for (const r of ranges) {
    builder.add(r.from, r.to, r.deco)
  }
  return builder.finish()
}

const markdownTokenDecorations = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = buildMarkdownDecorations(view)
    }
    update(update: ViewUpdate) {
      if (update.docChanged || update.viewportChanged || update.transactions.length > 0) {
        this.decorations = buildMarkdownDecorations(update.view)
      }
    }
  },
  {
    decorations: (v) => v.decorations,
  },
)

const sharedBaseTheme = EditorView.theme({
  '&': {
    fontSize: '14px',
    outline: 'none',
  },
  '&.cm-focused': {
    outline: 'none',
  },
  '.cm-scroller': {
    fontFamily: MONO_FONT_FAMILY,
    lineHeight: '1.75',
    overflow: 'auto',
  },
  '.cm-content': {
    fontFamily: MONO_FONT_FAMILY,
    lineHeight: '1.75',
    padding: '16px 20px',
    caretColor: 'currentColor',
  },
  '.cm-line': {
    padding: '0 2px',
  },
  '.cm-gutters': {
    fontFamily: MONO_FONT_FAMILY,
    fontSize: '12px',
    userSelect: 'none',
    paddingLeft: '6px',
    paddingRight: '4px',
  },
  '.cm-lineNumbers .cm-gutterElement': {
    padding: '0 8px 0 6px',
    minWidth: '34px',
  },
  '.cm-foldGutter .cm-gutterElement': {
    padding: '0 4px',
    opacity: '0.65',
  },
  '.cm-md-heading': {
    fontWeight: '700',
    textDecoration: 'none !important',
  },
  '.cm-md-strong': {
    fontWeight: '600',
  },
  '.cm-md-emphasis': {
    fontStyle: 'italic',
  },
  '.cm-md-inline-code': {
    borderRadius: '4px',
    padding: '1px 4px',
  },
  '.cm-md-link': {
    textDecoration: 'none !important',
  },
  '.cm-md-url': {
    textDecoration: 'none !important',
  },
  '.cm-md-blockquote': {
    fontStyle: 'italic',
  },
  '.cm-md-list-mark': {
    fontWeight: '600',
  },
})

const lightEditorTheme = EditorView.theme(
  {
    '&': {
      backgroundColor: '#ffffff',
      color: '#1f2328',
    },
    '.cm-cursor, .cm-dropCursor': {
      borderLeftColor: '#2563eb',
      borderLeftWidth: '2px',
    },
    '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
      backgroundColor: 'rgba(59, 130, 246, 0.18)',
    },
    '.cm-gutters': {
      backgroundColor: '#fafbfc',
      borderRight: '1px solid rgba(148, 163, 184, 0.22)',
      color: '#94a3b8',
    },
    '.cm-activeLine': {
      backgroundColor: 'rgba(59, 130, 246, 0.06)',
    },
    '.cm-activeLineGutter': {
      backgroundColor: 'rgba(59, 130, 246, 0.09)',
      color: '#475569',
      fontWeight: '600',
    },
    '.cm-matchingBracket, .cm-nonmatchingBracket': {
      backgroundColor: 'rgba(59, 130, 246, 0.16)',
      outline: '1px solid rgba(59, 130, 246, 0.35)',
      borderRadius: '2px',
    },
    '.cm-md-heading': { color: '#1d4ed8' },
    '.cm-md-heading-mark': { color: '#6366f1', fontWeight: '600' },
    '.cm-md-strong': { color: '#9a3412' },
    '.cm-md-emphasis': { color: '#7c3aed' },
    '.cm-md-inline-code': {
      color: '#047857',
      backgroundColor: 'rgba(16, 185, 129, 0.10)',
    },
    '.cm-md-code-mark': { color: '#0d9488' },
    '.cm-md-code-info': { color: '#0f766e', fontWeight: '600' },
    '.cm-md-link': { color: '#0284c7' },
    '.cm-md-url': { color: '#0369a1' },
    '.cm-md-blockquote': { color: '#475569' },
    '.cm-md-quote-mark': { color: '#94a3b8', fontWeight: '700' },
    '.cm-md-list-mark': { color: '#2563eb' },
    '.cm-md-hr': { color: '#94a3b8' },
    '.cm-md-fm-delim': { color: '#94a3b8', fontWeight: '600' },
    '.cm-md-yaml-key': { color: '#0e7490', fontWeight: '600' },
    '.cm-md-yaml-string': { color: '#0f766e' },
  },
  { dark: false },
)

const darkEditorTheme = EditorView.theme(
  {
    '&': {
      backgroundColor: '#181b22',
      color: '#cdd6f4',
    },
    '.cm-cursor, .cm-dropCursor': {
      borderLeftColor: '#89b4fa',
      borderLeftWidth: '2px',
    },
    '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
      backgroundColor: 'rgba(137, 180, 250, 0.22)',
    },
    '.cm-gutters': {
      backgroundColor: '#14171d',
      borderRight: '1px solid rgba(148, 163, 184, 0.14)',
      color: '#6c7086',
    },
    '.cm-activeLine': {
      backgroundColor: 'rgba(148, 163, 184, 0.08)',
    },
    '.cm-activeLineGutter': {
      backgroundColor: 'rgba(148, 163, 184, 0.12)',
      color: '#bac2de',
      fontWeight: '600',
    },
    '.cm-matchingBracket, .cm-nonmatchingBracket': {
      backgroundColor: 'rgba(137, 180, 250, 0.20)',
      outline: '1px solid rgba(137, 180, 250, 0.40)',
      borderRadius: '2px',
    },
    '.cm-panels': {
      backgroundColor: '#1e222b',
      color: '#cdd6f4',
      borderBottom: '1px solid rgba(148, 163, 184, 0.16)',
    },
    '.cm-md-heading': { color: '#89b4fa' },
    '.cm-md-heading-mark': { color: '#818cf8', fontWeight: '600' },
    '.cm-md-strong': { color: '#fab387' },
    '.cm-md-emphasis': { color: '#cba6f7' },
    '.cm-md-inline-code': {
      color: '#a6e3a1',
      backgroundColor: 'rgba(166, 227, 161, 0.10)',
    },
    '.cm-md-code-mark': { color: '#94e2d5' },
    '.cm-md-code-info': { color: '#94e2d5', fontWeight: '600' },
    '.cm-md-link': { color: '#74c7ec' },
    '.cm-md-url': { color: '#89dceb' },
    '.cm-md-blockquote': { color: '#9399b2' },
    '.cm-md-quote-mark': { color: '#6c7086', fontWeight: '700' },
    '.cm-md-list-mark': { color: '#89b4fa' },
    '.cm-md-hr': { color: '#6c7086' },
    '.cm-md-fm-delim': { color: '#6c7086', fontWeight: '600' },
    '.cm-md-yaml-key': { color: '#89dceb', fontWeight: '600' },
    '.cm-md-yaml-string': { color: '#94e2d5' },
  },
  { dark: true },
)

function buildThemeExtension(dark: boolean): Extension {
  return dark
    ? [sharedBaseTheme, darkEditorTheme, syntaxHighlighting(darkHighlightStyle)]
    : [sharedBaseTheme, lightEditorTheme, syntaxHighlighting(lightHighlightStyle)]
}

interface EditorMetrics {
  line: number
  col: number
  lines: number
  chars: number
  selected: number
}

function readMetrics(state: EditorState): EditorMetrics {
  const head = state.selection.main.head
  const lineObj = state.doc.lineAt(head)
  const selected = Math.abs(state.selection.main.to - state.selection.main.from)
  return {
    line: lineObj.number,
    col: head - lineObj.from + 1,
    lines: state.doc.lines,
    chars: state.doc.length,
    selected,
  }
}

type SyntaxActionId =
  | 'h2'
  | 'bold'
  | 'italic'
  | 'code'
  | 'codeBlock'
  | 'quote'
  | 'list'
  | 'table'
  | 'callout'
  | 'details'

interface ToolbarItem {
  id: SyntaxActionId
  label: string
  title: string
  icon: ReactNode
}

const TOOLBAR_ITEMS: ToolbarItem[] = [
  { id: 'h2', label: 'H2', title: '二级标题 (## )', icon: <Heading2 className="size-3.5" /> },
  { id: 'bold', label: 'Bold', title: '粗体 (**text**)', icon: <Bold className="size-3.5" /> },
  { id: 'italic', label: 'Italic', title: '斜体 (*text*)', icon: <Italic className="size-3.5" /> },
  { id: 'code', label: 'Code', title: '行内代码 (`code`)', icon: <Code className="size-3.5" /> },
  {
    id: 'codeBlock',
    label: 'Block',
    title: '代码块 (```ts)',
    icon: <FileCode2 className="size-3.5" />,
  },
  { id: 'quote', label: 'Quote', title: '引用 (> )', icon: <Quote className="size-3.5" /> },
  { id: 'list', label: 'List', title: '无序列表 (- )', icon: <List className="size-3.5" /> },
  { id: 'table', label: 'Table', title: 'Markdown 表格', icon: <Table2 className="size-3.5" /> },
  {
    id: 'callout',
    label: 'Callout',
    title: '提示块 (> [!NOTE])',
    icon: <AlertCircle className="size-3.5" />,
  },
  {
    id: 'details',
    label: 'Details',
    title: '折叠详情 (<details>)',
    icon: <ChevronsUpDown className="size-3.5" />,
  },
]

function applySyntaxAction(view: EditorView, action: SyntaxActionId) {
  const { state } = view
  const range = state.selection.main
  const selectedText = state.sliceDoc(range.from, range.to)

  const wrapInline = (prefix: string, suffix: string, placeholder: string) => {
    const inner = selectedText || placeholder
    const insert = `${prefix}${inner}${suffix}`
    view.dispatch({
      changes: { from: range.from, to: range.to, insert },
      selection: {
        anchor: range.from + prefix.length,
        head: range.from + prefix.length + inner.length,
      },
    })
    view.focus()
  }

  const prefixLine = (prefix: string) => {
    const line = state.doc.lineAt(range.from)
    if (line.text.startsWith(prefix)) {
      view.dispatch({
        changes: { from: line.from, to: line.from + prefix.length, insert: '' },
      })
    } else {
      view.dispatch({
        changes: { from: line.from, to: line.from, insert: prefix },
        selection: { anchor: range.from + prefix.length },
      })
    }
    view.focus()
  }

  const insertBlock = (snippet: string, cursorOffset: number) => {
    const line = state.doc.lineAt(range.from)
    const needsLeadingNewline = line.text.trim().length > 0 && range.from === range.to
    const prefix = needsLeadingNewline ? '\n\n' : ''
    const insert = `${prefix}${snippet}`
    const anchor = range.from + prefix.length + cursorOffset
    view.dispatch({
      changes: { from: range.from, to: range.to, insert },
      selection: { anchor },
    })
    view.focus()
  }

  switch (action) {
    case 'h2':
      prefixLine('## ')
      break
    case 'bold':
      wrapInline('**', '**', '加粗文本')
      break
    case 'italic':
      wrapInline('*', '*', '斜体文本')
      break
    case 'code':
      wrapInline('`', '`', 'code')
      break
    case 'codeBlock': {
      const body = selectedText || '// code here'
      const snippet = `\`\`\`ts\n${body}\n\`\`\`\n`
      insertBlock(snippet, 6)
      break
    }
    case 'quote':
      prefixLine('> ')
      break
    case 'list':
      prefixLine('- ')
      break
    case 'table': {
      const snippet =
        '| 列 1 | 列 2 | 列 3 |\n| --- | --- | --- |\n| 内容 | 内容 | 内容 |\n'
      insertBlock(snippet, 2)
      break
    }
    case 'callout': {
      const body = selectedText || '在这里输入提示内容'
      const snippet = `> [!NOTE]\n> ${body}\n`
      insertBlock(snippet, 12)
      break
    }
    case 'details': {
      const body = selectedText || '折叠内容'
      const snippet = `<details>\n<summary>点击展开</summary>\n\n${body}\n\n</details>\n`
      insertBlock(snippet, 19)
      break
    }
  }
}

export interface CodeMirrorMarkdownEditorProps {
  value: string
  readOnly?: boolean
  dark?: boolean
  height?: string
  collabProvider?: KanriYjsProvider | null
  onChange: (nextValue: string) => void
  onSave?: () => void
  onUploadFiles?: (files: File[]) => void
}

export function CodeMirrorMarkdownEditor({
  value,
  readOnly = false,
  dark,
  height,
  collabProvider = null,
  onChange,
  onSave,
  onUploadFiles,
}: CodeMirrorMarkdownEditorProps) {
  const hostRef = useRef<HTMLDivElement | null>(null)
  const viewRef = useRef<EditorView | null>(null)
  const onChangeRef = useRef(onChange)
  const onSaveRef = useRef(onSave)
  const onUploadRef = useRef(onUploadFiles)
  const valueRef = useRef(value)
  const themeCompartment = useMemo(() => new Compartment(), [])
  const readOnlyCompartment = useMemo(() => new Compartment(), [])

  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const isDark =
    dark !== undefined
      ? dark
      : themeMode === 'dark' ||
        (themeMode === 'system' &&
          typeof document !== 'undefined' &&
          document.documentElement.classList.contains('dark'))

  const [metrics, setMetrics] = useState<EditorMetrics>(() => {
    const initial = cleanMarkdownArtifacts(value)
    const lines = initial ? initial.split(/\r?\n/).length : 1
    return { line: 1, col: 1, lines, chars: initial.length, selected: 0 }
  })

  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])
  useEffect(() => {
    onSaveRef.current = onSave
  }, [onSave])
  useEffect(() => {
    onUploadRef.current = onUploadFiles
  }, [onUploadFiles])
  useEffect(() => {
    valueRef.current = value
  }, [value])

  const activeCodeProvider =
    collabProvider && collabProvider.mode === 'code' ? collabProvider : null

  useEffect(() => {
    const container = hostRef.current
    if (!container) return

    const saveKeymap = keymap.of([
      {
        key: 'Mod-s',
        run: () => {
          if (onSaveRef.current) {
            onSaveRef.current()
            return true
          }
          return false
        },
      },
    ])

    const extensions: Extension[] = [
      lineNumbers(),
      highlightActiveLine(),
      highlightActiveLineGutter(),
      foldGutter(),
      bracketMatching(),
      search({ top: true }),
      EditorView.lineWrapping,
      yamlFrontmatter({
        content: markdown({
          base: markdownLanguage,
          codeLanguages: fencedCodeLanguages,
        }),
      }),
      markdownTokenDecorations,
      themeCompartment.of(buildThemeExtension(isDark)),
      readOnlyCompartment.of(
        readOnly
          ? [
              EditorState.readOnly.of(true),
              EditorView.editable.of(false),
              EditorState.transactionFilter.of((tr) =>
                !tr.docChanged || tr.annotation(ySyncAnnotation) !== undefined ? tr : [],
              ),
            ]
          : [],
      ),
      saveKeymap,
      EditorView.updateListener.of((update) => {
        if (update.docChanged) {
          const next = update.state.doc.toString()
          valueRef.current = next
          onChangeRef.current(next)
        }
        if (update.docChanged || update.selectionSet) {
          setMetrics(readMetrics(update.state))
        }
      }),
      EditorView.domEventHandlers({
        paste(event) {
          const files = Array.from(event.clipboardData?.files ?? [])
          if (files.length > 0 && onUploadRef.current) {
            event.preventDefault()
            onUploadRef.current(files)
            return true
          }
          return false
        },
        drop(event) {
          const files = Array.from(event.dataTransfer?.files ?? [])
          if (files.length > 0 && onUploadRef.current) {
            event.preventDefault()
            onUploadRef.current(files)
            return true
          }
          return false
        },
      }),
    ]

    if (activeCodeProvider) {
      const ytext = activeCodeProvider.getCodeText()
      if (ytext) {
        extensions.push(
          yCollab(ytext, activeCodeProvider.awareness, {
            undoManager: activeCodeProvider.undoManager,
          }),
          keymap.of([...yUndoManagerKeymap, ...defaultKeymap, ...searchKeymap, ...foldKeymap]),
        )
      }
    } else {
      extensions.push(
        history(),
        keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, ...foldKeymap]),
      )
    }

    const rawStartDoc = activeCodeProvider
      ? (activeCodeProvider.getCodeText()?.toString() ?? '')
      : valueRef.current
    const startDoc = activeCodeProvider ? rawStartDoc : cleanMarkdownArtifacts(rawStartDoc)

    const state = EditorState.create({ doc: startDoc, extensions })
    const view = new EditorView({ state, parent: container })
    viewRef.current = view
    setMetrics(readMetrics(state))

    if (!activeCodeProvider && !readOnly && startDoc !== rawStartDoc) {
      valueRef.current = startDoc
      onChangeRef.current(startDoc)
    }

    return () => {
      view.destroy()
      viewRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeCodeProvider])

  // Sync external value changes when not in Yjs code collab
  useEffect(() => {
    const view = viewRef.current
    if (!view || activeCodeProvider) return
    const cleaned = cleanMarkdownArtifacts(value)
    const current = view.state.doc.toString()
    if (current !== cleaned) {
      view.dispatch({
        changes: { from: 0, to: current.length, insert: cleaned },
      })
    }
    if (!readOnly && cleaned !== value) {
      valueRef.current = cleaned
      onChangeRef.current(cleaned)
    }
  }, [value, activeCodeProvider, readOnly])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch({
      effects: themeCompartment.reconfigure(buildThemeExtension(isDark)),
    })
  }, [isDark, themeCompartment])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch({
      effects: readOnlyCompartment.reconfigure(
        readOnly
          ? [
              EditorState.readOnly.of(true),
              EditorView.editable.of(false),
              EditorState.transactionFilter.of((tr) =>
                !tr.docChanged || tr.annotation(ySyncAnnotation) !== undefined ? tr : [],
              ),
            ]
          : [],
      ),
    })
  }, [readOnly, readOnlyCompartment])

  const handleToolbarClick = useCallback((action: SyntaxActionId) => {
    const view = viewRef.current
    if (!view) return
    applySyntaxAction(view, action)
  }, [])

  return (
    <div
      className={cn(
        'flex w-full flex-col overflow-hidden rounded-xl border transition-colors',
        isDark
          ? 'border-slate-700/70 bg-[#181b22] text-slate-200'
          : 'border-border/80 bg-white text-slate-800 shadow-[0_1px_2px_rgba(15,23,42,0.04)]',
      )}
      style={height ? { height } : undefined}
      data-testid="cloud-doc-codemirror"
    >
      {/* IDE Top Micro-Bar */}
      {!readOnly && (
        <div
          className={cn(
            'flex flex-wrap items-center gap-0.5 border-b px-2.5 py-1.5 select-none',
            isDark
              ? 'border-slate-700/60 bg-[#14171d]'
              : 'border-border/60 bg-slate-50/80',
          )}
          role="toolbar"
          aria-label="Markdown syntax toolbar"
        >
          {TOOLBAR_ITEMS.map((item, idx) => (
            <div key={item.id} className="flex items-center">
              {(idx === 5 || idx === 7) && (
                <span
                  aria-hidden="true"
                  className={cn(
                    'mx-1 h-3.5 w-px',
                    isDark ? 'bg-slate-700/80' : 'bg-slate-300/70',
                  )}
                />
              )}
              <button
                type="button"
                title={item.title}
                onMouseDown={(e) => {
                  // Prevent stealing focus from CodeMirror before dispatching syntax transform
                  e.preventDefault()
                }}
                onClick={() => handleToolbarClick(item.id)}
                className={cn(
                  'inline-flex h-7 items-center gap-1 rounded-md px-2 text-[11.5px] font-medium transition-colors',
                  isDark
                    ? 'text-slate-300 hover:bg-slate-800 hover:text-sky-300 active:bg-slate-700/80'
                    : 'text-slate-600 hover:bg-slate-200/70 hover:text-slate-900 active:bg-slate-200',
                )}
              >
                {item.icon}
                <span className="hidden sm:inline">{item.label}</span>
              </button>
            </div>
          ))}
        </div>
      )}

      {/* CodeMirror 6 Editor Surface */}
      <div
        ref={hostRef}
        className="min-h-[420px] flex-1 overflow-auto"
      />

      {/* IDE Bottom Status Bar */}
      <div
        className={cn(
          'flex flex-wrap items-center justify-between gap-2 border-t px-3 py-1.5 font-mono text-[11px] tabular-nums select-none',
          isDark
            ? 'border-slate-700/60 bg-[#14171d] text-slate-400'
            : 'border-border/60 bg-slate-50/90 text-slate-500',
        )}
        data-testid="cloud-doc-codemirror-statusbar"
      >
        <div className="flex items-center gap-2">
          <span>
            Ln {metrics.line}, Col {metrics.col}
          </span>
          {metrics.selected > 0 && (
            <span className={isDark ? 'text-sky-400' : 'text-blue-600'}>
              ({metrics.selected} 选中)
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          <span>
            {metrics.lines} 行 · {metrics.chars} 字符 · UTF-8 · Markdown
          </span>
          {readOnly && (
            <span
              className={cn(
                'rounded px-1.5 py-0.5 text-[10px] font-medium',
                isDark ? 'bg-slate-800 text-slate-300' : 'bg-slate-200/80 text-slate-600',
              )}
            >
              Read-Only
            </span>
          )}
        </div>
      </div>
    </div>
  )
}
