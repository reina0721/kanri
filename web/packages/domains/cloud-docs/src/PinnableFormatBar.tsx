import {
  Bold,
  Code,
  Heading1,
  Heading2,
  Heading3,
  Italic,
  List,
  ListOrdered,
  ListTodo,
  Quote,
  Redo2,
  Strikethrough,
  Table2,
  Underline,
  Undo2,
} from 'lucide-react'

export interface PinnableFormatBarProps {
  visible: boolean
  onCommand: (cmd: string, payload?: unknown) => void
  activeMarks?: ReadonlySet<string>
  labels: {
    undo: string
    redo: string
    bold: string
    italic: string
    underline: string
    strike: string
    code: string
    h1: string
    h2: string
    h3: string
    bulletList: string
    orderedList: string
    taskList: string
    quote: string
    table: string
  }
}

export function PinnableFormatBar({ visible, onCommand, activeMarks, labels }: PinnableFormatBarProps) {
  if (!visible) return null

  const buttons = [
    { id: 'undo', label: labels.undo, icon: <Undo2 className="h-3.5 w-3.5" /> },
    { id: 'redo', label: labels.redo, icon: <Redo2 className="h-3.5 w-3.5" /> },
    { id: 'h1', label: labels.h1, icon: <Heading1 className="h-3.5 w-3.5" /> },
    { id: 'h2', label: labels.h2, icon: <Heading2 className="h-3.5 w-3.5" /> },
    { id: 'h3', label: labels.h3, icon: <Heading3 className="h-3.5 w-3.5" /> },
    { id: 'bold', label: labels.bold, icon: <Bold className="h-3.5 w-3.5" /> },
    { id: 'italic', label: labels.italic, icon: <Italic className="h-3.5 w-3.5" /> },
    { id: 'underline', label: labels.underline, icon: <Underline className="h-3.5 w-3.5" /> },
    { id: 'strike', label: labels.strike, icon: <Strikethrough className="h-3.5 w-3.5" /> },
    { id: 'code', label: labels.code, icon: <Code className="h-3.5 w-3.5" /> },
    { id: 'bulletList', label: labels.bulletList, icon: <List className="h-3.5 w-3.5" /> },
    { id: 'orderedList', label: labels.orderedList, icon: <ListOrdered className="h-3.5 w-3.5" /> },
    { id: 'taskList', label: labels.taskList, icon: <ListTodo className="h-3.5 w-3.5" /> },
    { id: 'blockquote', label: labels.quote, icon: <Quote className="h-3.5 w-3.5" /> },
    { id: 'table', label: labels.table, icon: <Table2 className="h-3.5 w-3.5" /> },
  ]

  return (
    <div
      role="toolbar"
      className="kanri-acrylic flex h-[38px] shrink-0 items-center gap-0.5 overflow-x-auto px-3 border-b border-[var(--border)]"
    >
      {buttons.map((b) => {
        const active = activeMarks?.has(b.id)
        return (
          <button
            key={b.id}
            type="button"
            title={b.label}
            aria-label={b.label}
            aria-pressed={active}
            onClick={() => onCommand(b.id)}
            className={[
              'kanri-tactile inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg transition-colors',
              active
                ? 'bg-[var(--accent)] text-[var(--accent-foreground)]'
                : 'text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]',
            ].join(' ')}
          >
            {b.icon}
          </button>
        )
      })}
    </div>
  )
}
