import { Extension } from '@tiptap/react'
import { Plugin, PluginKey } from '@tiptap/pm/state'

const BLOCK_TYPES = [
  'paragraph',
  'heading',
  'blockquote',
  'codeBlock',
  'bulletList',
  'orderedList',
  'taskList',
  'taskItem',
  'table',
]

export function generateBlockId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return 'blk_' + crypto.randomUUID().replaceAll('-', '').slice(0, 12)
  }
  return 'blk_' + Math.random().toString(36).slice(2, 14)
}

export const OKLCH_BLOCK_TINTS = [
  { id: 'default', bg: 'transparent' },
  { id: 'sakura', bg: 'oklch(0.95 0.035 355 / 0.55)' },
  { id: 'ocean', bg: 'oklch(0.95 0.035 245 / 0.55)' },
  { id: 'mint', bg: 'oklch(0.95 0.035 165 / 0.55)' },
  { id: 'amber', bg: 'oklch(0.96 0.04 82 / 0.55)' },
  { id: 'lavender', bg: 'oklch(0.95 0.035 295 / 0.55)' },
  { id: 'coral', bg: 'oklch(0.95 0.04 24 / 0.55)' },
  { id: 'slate', bg: 'oklch(0.95 0.01 255 / 0.65)' },
  { id: 'lime', bg: 'oklch(0.96 0.045 128 / 0.55)' },
  { id: 'sky', bg: 'oklch(0.95 0.035 215 / 0.55)' },
] as const

/**
 * Assigns an immutable short UUID `blockId`, `backgroundColor`, and `textAlign`
 * attribute to every block node in the Cloud Doc AST, automatically minting fresh
 * IDs on split/paste duplication so deep links (#blockId) and task anchors never drift.
 */
export const BlockIdExtension = Extension.create({
  name: 'kanriBlockId',

  addGlobalAttributes() {
    return [
      {
        types: BLOCK_TYPES,
        attributes: {
          blockId: {
            default: null,
            parseHTML: (el: HTMLElement) => el.getAttribute('data-block-id'),
            renderHTML: (attrs: Record<string, unknown>) =>
              attrs.blockId ? { 'data-block-id': String(attrs.blockId), id: String(attrs.blockId) } : {},
          },
          backgroundColor: {
            default: null,
            parseHTML: (el: HTMLElement) => el.getAttribute('data-block-bg'),
            renderHTML: (attrs: Record<string, unknown>) =>
              attrs.backgroundColor && attrs.backgroundColor !== 'transparent'
                ? { 'data-block-bg': String(attrs.backgroundColor), style: `background-color:${attrs.backgroundColor}` }
                : {},
          },
          textAlign: {
            default: null,
            parseHTML: (el: HTMLElement) => el.getAttribute('data-text-align'),
            renderHTML: (attrs: Record<string, unknown>) =>
              attrs.textAlign ? { 'data-text-align': String(attrs.textAlign) } : {},
          },
        },
      },
    ]
  },

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('kanriBlockIdEnsure'),
        appendTransaction(_transactions, _oldState, newState) {
          const seen = new Set<string>()
          const tr = newState.tr
          let modified = false

          newState.doc.descendants((node, pos) => {
            if (!BLOCK_TYPES.includes(node.type.name)) return true
            const existing = typeof node.attrs.blockId === 'string' ? node.attrs.blockId : ''
            if (!existing || seen.has(existing)) {
              const nextId = generateBlockId()
              seen.add(nextId)
              tr.setNodeMarkup(pos, undefined, { ...node.attrs, blockId: nextId })
              modified = true
            } else {
              seen.add(existing)
            }
            return true
          })

          return modified ? tr : null
        },
      }),
    ]
  },
})
