import { StateEffect, StateField, type EditorState } from '@codemirror/state'
import { Decoration, EditorView, WidgetType, type DecorationSet } from '@codemirror/view'

export interface UploadPlaceholderItem {
  id: string
  pos: number
  filename: string
  progress: number
  cancelLabel: string
  onCancel?: () => void
}

export const addUploadPlaceholder = StateEffect.define<UploadPlaceholderItem>()
export const updateUploadPlaceholder = StateEffect.define<{ id: string; progress: number }>()
export const removeUploadPlaceholder = StateEffect.define<{ id: string }>()

class UploadPlaceholderWidget extends WidgetType {
  constructor(private readonly item: UploadPlaceholderItem) {
    super()
  }

  eq(other: UploadPlaceholderWidget): boolean {
    return (
      other.item.id === this.item.id &&
      other.item.filename === this.item.filename &&
      other.item.progress === this.item.progress
    )
  }

  toDOM(): HTMLElement {
    const pill = document.createElement('span')
    pill.className = 'cm-upload-placeholder'
    pill.dataset.uploadId = this.item.id
    pill.setAttribute('role', 'status')
    pill.setAttribute('aria-live', 'polite')

    const spinner = document.createElement('span')
    spinner.className = 'cm-upload-placeholder__spinner'
    spinner.setAttribute('aria-hidden', 'true')
    pill.appendChild(spinner)

    const label = document.createElement('span')
    label.className = 'cm-upload-placeholder__label'
    label.textContent = `${this.item.filename} (${Math.max(0, Math.min(100, Math.round(this.item.progress)))}%)`
    pill.appendChild(label)

    if (this.item.onCancel) {
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.className = 'cm-upload-placeholder__cancel'
      btn.textContent = '×'
      btn.setAttribute('aria-label', this.item.cancelLabel)
      btn.title = this.item.cancelLabel
      btn.onmousedown = (e) => {
        e.preventDefault()
        e.stopPropagation()
      }
      btn.onclick = (e) => {
        e.preventDefault()
        e.stopPropagation()
        this.item.onCancel?.()
      }
      pill.appendChild(btn)
    }

    return pill
  }

  ignoreEvent(): boolean {
    return true
  }
}

interface UploadPlaceholderState {
  items: UploadPlaceholderItem[]
  decorations: DecorationSet
}

function buildDecorations(items: UploadPlaceholderItem[]): DecorationSet {
  if (items.length === 0) return Decoration.none
  const sorted = [...items].sort((a, b) => a.pos - b.pos)
  return Decoration.set(
    sorted.map((item) =>
      Decoration.widget({
        widget: new UploadPlaceholderWidget(item),
        side: 1,
      }).range(item.pos),
    ),
    true,
  )
}

export const uploadPlaceholderField = StateField.define<UploadPlaceholderState>({
  create() {
    return { items: [], decorations: Decoration.none }
  },
  update(value, tr) {
    let items = value.items
    let changed = false

    if (tr.docChanged && items.length > 0) {
      items = items.map((item) => ({
        ...item,
        pos: tr.changes.mapPos(item.pos, 1),
      }))
      changed = true
    }

    for (const effect of tr.effects) {
      if (effect.is(addUploadPlaceholder)) {
        const clampedPos = Math.max(0, Math.min(effect.value.pos, tr.state.doc.length))
        items = [...items.filter((i) => i.id !== effect.value.id), { ...effect.value, pos: clampedPos }]
        changed = true
      } else if (effect.is(updateUploadPlaceholder)) {
        items = items.map((i) =>
          i.id === effect.value.id ? { ...i, progress: effect.value.progress } : i,
        )
        changed = true
      } else if (effect.is(removeUploadPlaceholder)) {
        const next = items.filter((i) => i.id !== effect.value.id)
        if (next.length !== items.length) {
          items = next
          changed = true
        }
      }
    }

    if (!changed) return value
    return { items, decorations: buildDecorations(items) }
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.decorations),
})

export function getUploadPlaceholderPos(state: EditorState, id: string): number | null {
  const field = state.field(uploadPlaceholderField, false)
  if (!field) return null
  const found = field.items.find((i) => i.id === id)
  return found ? found.pos : null
}

const uploadPlaceholderTheme = EditorView.baseTheme({
  '.cm-upload-placeholder': {
    display: 'inline-flex',
    alignItems: 'center',
    gap: '6px',
    margin: '0 4px',
    padding: '1px 8px',
    borderRadius: '9999px',
    border: '1px solid hsl(var(--primary) / 0.35)',
    backgroundColor: 'hsl(var(--primary) / 0.1)',
    color: 'hsl(var(--primary))',
    fontSize: '12px',
    lineHeight: '1.4',
    verticalAlign: 'middle',
    userSelect: 'none',
  },
  '.cm-upload-placeholder__spinner': {
    display: 'inline-block',
    width: '10px',
    height: '10px',
    borderRadius: '9999px',
    border: '2px solid currentColor',
    borderTopColor: 'transparent',
    animation: 'spin 0.8s linear infinite',
  },
  '.cm-upload-placeholder__label': {
    maxWidth: '220px',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  '.cm-upload-placeholder__cancel': {
    marginLeft: '2px',
    border: 'none',
    background: 'transparent',
    color: 'inherit',
    cursor: 'pointer',
    fontSize: '14px',
    lineHeight: '1',
    padding: '0 2px',
    opacity: '0.75',
  },
  '.cm-upload-placeholder__cancel:hover': {
    opacity: '1',
  },
})

export const uploadPlaceholderExtension = [uploadPlaceholderField, uploadPlaceholderTheme]
