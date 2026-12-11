import i18next from '@/lib/i18n'
import type {
  Completion,
  CompletionContext,
  CompletionResult,
} from '@codemirror/autocomplete'
import { pickedCompletion } from '@codemirror/autocomplete'
import type { EditorView } from '@codemirror/view'

export interface SlashCommandItem {
  id: string
  command: string
  keywords: string[]
  labelKey: string
  detailKey: string
  snippet: string
  cursorOffset?: number
  triggerAttachment?: boolean
}

export const SLASH_COMMANDS: readonly SlashCommandItem[] = [
  {
    id: 'h1',
    command: '/h1',
    keywords: ['h1', 'heading1', 'title'],
    labelKey: 'slash.h1Label',
    detailKey: 'slash.h1Detail',
    snippet: '# ',
  },
  {
    id: 'h2',
    command: '/h2',
    keywords: ['h2', 'heading2', 'subtitle'],
    labelKey: 'slash.h2Label',
    detailKey: 'slash.h2Detail',
    snippet: '## ',
  },
  {
    id: 'h3',
    command: '/h3',
    keywords: ['h3', 'heading3'],
    labelKey: 'slash.h3Label',
    detailKey: 'slash.h3Detail',
    snippet: '### ',
  },
  {
    id: 'bullet',
    command: '/bullet',
    keywords: ['bullet', 'ul', 'list'],
    labelKey: 'slash.bulletLabel',
    detailKey: 'slash.bulletDetail',
    snippet: '- ',
  },
  {
    id: 'numbered',
    command: '/numbered',
    keywords: ['numbered', 'ol', 'ordered'],
    labelKey: 'slash.numberedLabel',
    detailKey: 'slash.numberedDetail',
    snippet: '1. ',
  },
  {
    id: 'task',
    command: '/task',
    keywords: ['task', 'todo', 'checkbox', 'checklist'],
    labelKey: 'slash.taskLabel',
    detailKey: 'slash.taskDetail',
    snippet: '- [ ] ',
  },
  {
    id: 'quote',
    command: '/quote',
    keywords: ['quote', 'blockquote'],
    labelKey: 'slash.quoteLabel',
    detailKey: 'slash.quoteDetail',
    snippet: '> ',
  },
  {
    id: 'divider',
    command: '/divider',
    keywords: ['divider', 'hr', 'rule', 'line'],
    labelKey: 'slash.dividerLabel',
    detailKey: 'slash.dividerDetail',
    snippet: '---\n',
  },
  {
    id: 'table',
    command: '/table',
    keywords: ['table', 'grid'],
    labelKey: 'slash.tableLabel',
    detailKey: 'slash.tableDetail',
    snippet:
      '| Column 1 | Column 2 | Column 3 |\n| --- | --- | --- |\n| Value 1 | Value 2 | Value 3 |\n',
  },
  {
    id: 'code',
    command: '/code',
    keywords: ['code', 'fence', 'snippet'],
    labelKey: 'slash.codeLabel',
    detailKey: 'slash.codeDetail',
    snippet: '```\n\n```',
    cursorOffset: 4,
  },
  {
    id: 'math',
    command: '/math',
    keywords: ['math', 'latex', 'katex', 'formula', 'equation'],
    labelKey: 'slash.mathLabel',
    detailKey: 'slash.mathDetail',
    snippet: '$$\n\n$$',
    cursorOffset: 3,
  },
  {
    id: 'mermaid-flow',
    command: '/mermaid-flow',
    keywords: ['mermaid', 'flowchart', 'diagram', 'flow'],
    labelKey: 'slash.mermaidFlowLabel',
    detailKey: 'slash.mermaidFlowDetail',
    snippet: '```mermaid\nflowchart TD\n  A[Start] --> B[Next]\n```',
  },
  {
    id: 'mermaid-seq',
    command: '/mermaid-seq',
    keywords: ['mermaid', 'sequence', 'diagram', 'seq'],
    labelKey: 'slash.mermaidSeqLabel',
    detailKey: 'slash.mermaidSeqDetail',
    snippet: '```mermaid\nsequenceDiagram\n  Alice->>Bob: Request\n  Bob-->>Alice: Response\n```',
  },
  {
    id: 'mermaid-state',
    command: '/mermaid-state',
    keywords: ['mermaid', 'state', 'diagram'],
    labelKey: 'slash.mermaidStateLabel',
    detailKey: 'slash.mermaidStateDetail',
    snippet: '```mermaid\nstateDiagram-v2\n  [*] --> Draft\n  Draft --> Published\n```',
  },
  {
    id: 'callout-note',
    command: '/note',
    keywords: ['callout', 'note', 'alert', 'info'],
    labelKey: 'slash.calloutNoteLabel',
    detailKey: 'slash.calloutNoteDetail',
    snippet: '> [!NOTE]\n> ',
  },
  {
    id: 'callout-tip',
    command: '/tip',
    keywords: ['callout', 'tip', 'alert', 'hint'],
    labelKey: 'slash.calloutTipLabel',
    detailKey: 'slash.calloutTipDetail',
    snippet: '> [!TIP]\n> ',
  },
  {
    id: 'callout-important',
    command: '/important',
    keywords: ['callout', 'important', 'alert'],
    labelKey: 'slash.calloutImportantLabel',
    detailKey: 'slash.calloutImportantDetail',
    snippet: '> [!IMPORTANT]\n> ',
  },
  {
    id: 'callout-warning',
    command: '/warning',
    keywords: ['callout', 'warning', 'alert'],
    labelKey: 'slash.calloutWarningLabel',
    detailKey: 'slash.calloutWarningDetail',
    snippet: '> [!WARNING]\n> ',
  },
  {
    id: 'callout-caution',
    command: '/caution',
    keywords: ['callout', 'caution', 'alert', 'danger'],
    labelKey: 'slash.calloutCautionLabel',
    detailKey: 'slash.calloutCautionDetail',
    snippet: '> [!CAUTION]\n> ',
  },
  {
    id: 'attachment',
    command: '/attachment',
    keywords: ['attachment', 'upload', 'file', 'image'],
    labelKey: 'slash.attachmentLabel',
    detailKey: 'slash.attachmentDetail',
    snippet: '',
    triggerAttachment: true,
  },
] as const

const SLASH_TRIGGER_RE = /(?:^|\s)(\/([a-zA-Z0-9_-]*))$/

export function createSlashCommandCompletionSource(
  onTriggerAttachment?: () => void,
) {
  return function slashCommandCompletionSource(
    context: CompletionContext,
  ): CompletionResult | null {
    const line = context.state.doc.lineAt(context.pos)
    const beforeCursor = line.text.slice(0, context.pos - line.from)
    const match = SLASH_TRIGGER_RE.exec(beforeCursor)
    if (!match) return null

    const token = match[1] ?? ''
    const query = (match[2] ?? '').toLowerCase()
    const from = context.pos - token.length

    const matched = SLASH_COMMANDS.filter((item) => {
      if (!query) return true
      const localized = i18next.t(item.labelKey, { ns: 'editor' }).toLowerCase()
      return (
        item.command.slice(1).includes(query) ||
        item.keywords.some((kw) => kw.includes(query)) ||
        localized.includes(query)
      )
    })

    if (matched.length === 0) return null

    const options: Completion[] = matched.map((item) => {
      const displayLabel = `${item.command}  ${i18next.t(item.labelKey, { ns: 'editor' })}`
      const detail = i18next.t(item.detailKey, { ns: 'editor' })
      return {
        label: item.command,
        displayLabel,
        detail,
        type: 'keyword',
        apply: (view: EditorView, completion: Completion, rangeFrom: number, rangeTo: number) => {
          if (item.triggerAttachment && onTriggerAttachment) {
            view.dispatch({
              changes: { from: rangeFrom, to: rangeTo, insert: '' },
              selection: { anchor: rangeFrom },
              annotations: pickedCompletion.of(completion),
            })
            onTriggerAttachment()
            return
          }
          const insert = item.triggerAttachment ? '![attachment](url)' : item.snippet
          const anchor =
            item.cursorOffset !== undefined
              ? rangeFrom + item.cursorOffset
              : rangeFrom + insert.length
          view.dispatch({
            changes: { from: rangeFrom, to: rangeTo, insert },
            selection: { anchor },
            annotations: pickedCompletion.of(completion),
          })
          view.focus()
        },
      }
    })

    return {
      from,
      to: context.pos,
      options,
      filter: false,
    }
  }
}

export const slashCommandCompletionSource = createSlashCommandCompletionSource()
