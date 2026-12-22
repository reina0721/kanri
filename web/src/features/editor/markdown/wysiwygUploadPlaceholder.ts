import { Extension } from '@tiptap/react'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'

export interface UploadPlaceholderMeta {
  action: 'add' | 'progress' | 'remove'
  id: string
  pos?: number
  filename?: string
  percent?: number
  onCancel?: () => void
}

export const uploadPlaceholderPluginKey = new PluginKey<DecorationSet>('wysiwygUploadPlaceholder')

function createPlaceholderDom(
  id: string,
  filename: string,
  percent: number,
  onCancel?: () => void,
): HTMLElement {
  const wrap = document.createElement('div')
  wrap.className = 'wysiwyg-upload-card'
  wrap.setAttribute('data-upload-id', id)
  wrap.setAttribute('data-testid', 'wysiwyg-upload-progress-card')
  wrap.contentEditable = 'false'

  const header = document.createElement('div')
  header.className = 'wysiwyg-upload-card__header'

  const nameEl = document.createElement('span')
  nameEl.className = 'wysiwyg-upload-card__name'
  nameEl.textContent = filename

  const pctEl = document.createElement('span')
  pctEl.className = 'wysiwyg-upload-card__pct'
  pctEl.textContent = `${Math.max(0, Math.min(100, Math.round(percent)))}%`

  header.appendChild(nameEl)
  header.appendChild(pctEl)

  if (onCancel) {
    const cancelBtn = document.createElement('button')
    cancelBtn.type = 'button'
    cancelBtn.className = 'wysiwyg-upload-card__cancel'
    cancelBtn.textContent = '×'
    cancelBtn.addEventListener('click', (e) => {
      e.preventDefault()
      e.stopPropagation()
      onCancel()
    })
    header.appendChild(cancelBtn)
  }

  const track = document.createElement('div')
  track.className = 'wysiwyg-upload-card__track'
  const fill = document.createElement('div')
  fill.className = 'wysiwyg-upload-card__fill'
  fill.style.width = `${Math.max(4, Math.min(100, Math.round(percent)))}%`
  track.appendChild(fill)

  wrap.appendChild(header)
  wrap.appendChild(track)
  return wrap
}

export function findUploadPlaceholderPos(state: Parameters<Plugin['getState']>[0], id: string): number | null {
  const decos = uploadPlaceholderPluginKey.getState(state)
  if (!decos) return null
  const found = decos.find(undefined, undefined, (spec) => spec?.id === id)
  return found.length > 0 ? found[0]!.from : null
}

export const WysiwygUploadPlaceholderExtension = Extension.create({
  name: 'wysiwygUploadPlaceholder',

  addProseMirrorPlugins() {
    return [
      new Plugin<DecorationSet>({
        key: uploadPlaceholderPluginKey,
        state: {
          init() {
            return DecorationSet.empty
          },
          apply(tr, set) {
            let next = set.map(tr.mapping, tr.doc)
            const meta = tr.getMeta(uploadPlaceholderPluginKey) as UploadPlaceholderMeta | undefined
            if (!meta) return next

            if (meta.action === 'add' && typeof meta.pos === 'number') {
              const clampedPos = Math.max(0, Math.min(tr.doc.content.size, meta.pos))
              const widget = Decoration.widget(
                clampedPos,
                () =>
                  createPlaceholderDom(
                    meta.id,
                    meta.filename || 'Uploading…',
                    meta.percent ?? 0,
                    meta.onCancel,
                  ),
                { id: meta.id, filename: meta.filename, onCancel: meta.onCancel },
              )
              next = next.add(tr.doc, [widget])
            } else if (meta.action === 'progress') {
              const existing = next.find(undefined, undefined, (spec) => spec?.id === meta.id)
              if (existing.length > 0) {
                const pos = existing[0]!.from
                const spec = existing[0]!.spec as { filename?: string; onCancel?: () => void }
                next = next.remove(existing)
                const widget = Decoration.widget(
                  pos,
                  () =>
                    createPlaceholderDom(
                      meta.id,
                      meta.filename ?? spec.filename ?? 'Uploading…',
                      meta.percent ?? 0,
                      meta.onCancel ?? spec.onCancel,
                    ),
                  {
                    id: meta.id,
                    filename: meta.filename ?? spec.filename,
                    onCancel: meta.onCancel ?? spec.onCancel,
                  },
                )
                next = next.add(tr.doc, [widget])
              }
            } else if (meta.action === 'remove') {
              const existing = next.find(undefined, undefined, (spec) => spec?.id === meta.id)
              if (existing.length > 0) {
                next = next.remove(existing)
              }
            }
            return next
          },
        },
        props: {
          decorations(state) {
            return this.getState(state)
          },
        },
      }),
    ]
  },
})
