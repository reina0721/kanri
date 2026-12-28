'use client'

import { isChangeOrigin } from '@tiptap/extension-collaboration'
import type { MarkType, Node as PmNode, Schema } from '@tiptap/pm/model'
import { Plugin, PluginKey, TextSelection, type Transaction } from '@tiptap/pm/state'
import { ReplaceStep } from '@tiptap/pm/transform'
import { Extension, type Editor } from '@tiptap/react'

export const SUGGESTING_PLUGIN_KEY = new PluginKey('kanriSuggestingPlugin')
export const SUGGESTING_BYPASS_META = 'kanriSuggestingBypass'

export interface SuggestingExtensionOptions {
  enabled: boolean
  author: string
}

export interface SuggestingExtensionStorage {
  enabled: boolean
  author: string
}

declare module '@tiptap/react' {
  interface Commands<ReturnType> {
    suggestingMode: {
      setSuggestingMode: (enabled: boolean) => ReturnType
      setSuggestingAuthor: (author: string) => ReturnType
    }
  }
}

interface SuggestionMeta {
  suggestionId: string
  author: string
  timestamp: string
}

function createSuggestionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `sug_${crypto.randomUUID().slice(0, 12)}`
  }
  return `sug_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`
}

function getAdjacentSuggestionId(
  doc: PmNode,
  pos: number,
  markType: MarkType,
  author: string,
): string | null {
  const candidates = [pos - 1, pos]
  for (const probe of candidates) {
    if (probe < 0 || probe >= doc.content.size) continue
    const $pos = doc.resolve(probe)
    const nodeAfter = $pos.nodeAfter
    if (nodeAfter?.isText) {
      const m = markType.isInSet(nodeAfter.marks)
      if (
        m &&
        typeof m.attrs.suggestionId === 'string' &&
        m.attrs.suggestionId &&
        m.attrs.suggestionId !== 'draft' &&
        (!author || !m.attrs.author || m.attrs.author === author)
      ) {
        return m.attrs.suggestionId
      }
    }
  }
  return null
}

function buildMeta(
  doc: PmNode,
  pos: number,
  markType: MarkType,
  author: string,
): SuggestionMeta {
  return {
    suggestionId: getAdjacentSuggestionId(doc, pos, markType, author) ?? createSuggestionId(),
    author,
    timestamp: new Date().toISOString(),
  }
}

/**
 * Marks existing text in [from, to] with suggestionDelete instead of deleting it.
 * Text that already carries suggestionInsert is deleted directly (undoing unaccepted draft insertion).
 */
function markRangeAsDeleted(
  tr: Transaction,
  schema: Schema,
  from: number,
  to: number,
  author: string,
): void {
  const insertMarkType = schema.marks.suggestionInsert
  const deleteMarkType = schema.marks.suggestionDelete
  if (!deleteMarkType || from >= to) return

  const meta = buildMeta(tr.doc, from, deleteMarkType, author)
  const deleteMark = deleteMarkType.create(meta)

  const rangesToDelete: Array<{ from: number; to: number }> = []
  const rangesToMark: Array<{ from: number; to: number }> = []

  tr.doc.nodesBetween(from, to, (node, nodePos) => {
    if (!node.isText) return
    const segFrom = Math.max(from, nodePos)
    const segTo = Math.min(to, nodePos + node.nodeSize)
    if (segFrom >= segTo) return

    if (insertMarkType && insertMarkType.isInSet(node.marks)) {
      rangesToDelete.push({ from: segFrom, to: segTo })
    } else if (!deleteMarkType.isInSet(node.marks)) {
      rangesToMark.push({ from: segFrom, to: segTo })
    }
  })

  for (const r of rangesToMark) {
    tr.addMark(r.from, r.to, deleteMark)
  }

  // Delete draft suggestionInsert segments in reverse order so offsets stay valid
  for (let i = rangesToDelete.length - 1; i >= 0; i -= 1) {
    const r = rangesToDelete[i]!
    tr.delete(r.from, r.to)
  }
}

export const SuggestingExtension = Extension.create<
  SuggestingExtensionOptions,
  SuggestingExtensionStorage
>({
  name: 'suggestingMode',

  addOptions() {
    return {
      enabled: false,
      author: '',
    }
  },

  addStorage() {
    return {
      enabled: this.options.enabled,
      author: this.options.author,
    }
  },

  addCommands() {
    return {
      setSuggestingMode:
        (enabled: boolean) =>
        () => {
          this.storage.enabled = enabled
          return true
        },
      setSuggestingAuthor:
        (author: string) =>
        () => {
          this.storage.author = author
          return true
        },
    }
  },

  addProseMirrorPlugins() {
    const storage = this.storage

    return [
      new Plugin({
        key: SUGGESTING_PLUGIN_KEY,

        props: {
          handleTextInput(view, from, to, text) {
            if (!storage.enabled || !view.editable) return false
            const { state } = view
            const insertMarkType = state.schema.marks.suggestionInsert
            if (!insertMarkType) return false

            const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)

            if (from < to) {
              markRangeAsDeleted(tr, state.schema, from, to, storage.author)
              const insertPos = tr.mapping.map(to)
              const meta = buildMeta(tr.doc, insertPos, insertMarkType, storage.author)
              const insertMark = insertMarkType.create(meta)
              tr.insert(insertPos, state.schema.text(text, [insertMark]))
              tr.setSelection(TextSelection.create(tr.doc, insertPos + text.length))
            } else {
              const meta = buildMeta(tr.doc, from, insertMarkType, storage.author)
              const insertMark = insertMarkType.create(meta)
              tr.insert(from, state.schema.text(text, [insertMark]))
              tr.setSelection(TextSelection.create(tr.doc, from + text.length))
            }

            view.dispatch(tr.scrollIntoView())
            return true
          },

          handlePaste(view, _event, slice) {
            if (!storage.enabled || !view.editable) return false
            const { state } = view
            const insertMarkType = state.schema.marks.suggestionInsert
            if (!insertMarkType) return false

            const plainText = slice.content.textBetween(0, slice.content.size, '\n')
            if (!plainText) return false

            const { from, to } = state.selection
            const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)

            if (from < to) {
              markRangeAsDeleted(tr, state.schema, from, to, storage.author)
            }
            const insertPos = tr.mapping.map(to)
            const meta = buildMeta(tr.doc, insertPos, insertMarkType, storage.author)
            const insertMark = insertMarkType.create(meta)
            tr.insert(insertPos, state.schema.text(plainText, [insertMark]))
            tr.setSelection(TextSelection.create(tr.doc, insertPos + plainText.length))

            view.dispatch(tr.scrollIntoView())
            return true
          },

          handleKeyDown(view, event) {
            if (!storage.enabled || !view.editable) return false
            if (event.isComposing || event.keyCode === 229) return false
            if (event.key !== 'Backspace' && event.key !== 'Delete') return false

            const { state } = view
            const { selection, schema } = state
            const insertMarkType = schema.marks.suggestionInsert
            const deleteMarkType = schema.marks.suggestionDelete
            if (!deleteMarkType) return false

            const { from, to, empty } = selection

            // Non-empty range deletion
            if (!empty) {
              const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)
              markRangeAsDeleted(tr, schema, from, to, storage.author)
              const targetPos = event.key === 'Backspace' ? tr.mapping.map(from, -1) : tr.mapping.map(to, 1)
              const clamped = Math.max(0, Math.min(targetPos, tr.doc.content.size))
              tr.setSelection(TextSelection.near(tr.doc.resolve(clamped)))
              view.dispatch(tr.scrollIntoView())
              return true
            }

            // Collapsed cursor Backspace
            if (event.key === 'Backspace') {
              const { $from } = selection
              if ($from.parentOffset === 0) {
                // Prevent structural block merges from silently erasing text in suggesting mode
                return false
              }
              const charFrom = from - 1
              const charTo = from
              const $charFrom = state.doc.resolve(charFrom)
              const nodeAfter = $charFrom.nodeAfter

              const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)
              if (nodeAfter?.isText && deleteMarkType.isInSet(nodeAfter.marks)) {
                // Step cursor left over already-marked deletion
                tr.setSelection(TextSelection.create(tr.doc, charFrom))
                view.dispatch(tr.scrollIntoView())
                return true
              }

              if (nodeAfter?.isText && insertMarkType && insertMarkType.isInSet(nodeAfter.marks)) {
                tr.delete(charFrom, charTo)
                view.dispatch(tr.scrollIntoView())
                return true
              }

              const meta = buildMeta(state.doc, charFrom, deleteMarkType, storage.author)
              tr.addMark(charFrom, charTo, deleteMarkType.create(meta))
              tr.setSelection(TextSelection.create(tr.doc, charFrom))
              view.dispatch(tr.scrollIntoView())
              return true
            }

            // Collapsed cursor Delete
            if (event.key === 'Delete') {
              const { $from } = selection
              if ($from.parentOffset >= $from.parent.content.size) {
                return false
              }
              const charFrom = from
              const charTo = from + 1
              const nodeAfter = $from.nodeAfter

              const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)
              if (nodeAfter?.isText && deleteMarkType.isInSet(nodeAfter.marks)) {
                tr.setSelection(TextSelection.create(tr.doc, charTo))
                view.dispatch(tr.scrollIntoView())
                return true
              }

              if (nodeAfter?.isText && insertMarkType && insertMarkType.isInSet(nodeAfter.marks)) {
                tr.delete(charFrom, charTo)
                view.dispatch(tr.scrollIntoView())
                return true
              }

              const meta = buildMeta(state.doc, charFrom, deleteMarkType, storage.author)
              tr.addMark(charFrom, charTo, deleteMarkType.create(meta))
              tr.setSelection(TextSelection.create(tr.doc, charTo))
              view.dispatch(tr.scrollIntoView())
              return true
            }

            return false
          },
        },

        // Safety net for IME commits or programmatic insertions that bypass handleTextInput
        appendTransaction(transactions, _oldState, newState) {
          if (!storage.enabled) return null
          const insertMarkType = newState.schema.marks.suggestionInsert
          if (!insertMarkType) return null

          let tr: Transaction | null = null

          for (const incoming of transactions) {
            if (!incoming.docChanged) continue
            if (incoming.getMeta(SUGGESTING_BYPASS_META)) continue
            if (isChangeOrigin(incoming)) continue

            for (const step of incoming.steps) {
              if (!(step instanceof ReplaceStep)) continue
              if (step.slice.size === 0) continue

              const from = step.from
              const to = Math.min(newState.doc.content.size, step.from + step.slice.size)
              if (from >= to) continue

              const meta = buildMeta(newState.doc, from, insertMarkType, storage.author)
              const insertMark = insertMarkType.create(meta)

              newState.doc.nodesBetween(from, to, (node, pos) => {
                if (!node.isText) return
                if (insertMarkType.isInSet(node.marks)) return
                const segFrom = Math.max(from, pos)
                const segTo = Math.min(to, pos + node.nodeSize)
                if (segFrom >= segTo) return
                if (!tr) tr = newState.tr.setMeta(SUGGESTING_BYPASS_META, true)
                tr.addMark(segFrom, segTo, insertMark)
              })
            }
          }

          return tr
        },
      }),
    ]
  },
})

export interface SuggestionRange {
  from: number
  to: number
}

function collectSuggestionRanges(
  doc: PmNode,
  markType: MarkType,
  suggestionId: string,
  fallbackRange?: SuggestionRange,
): SuggestionRange[] {
  const ranges: SuggestionRange[] = []
  const matchById = Boolean(suggestionId && suggestionId !== 'draft')

  if (matchById) {
    doc.descendants((node, pos) => {
      if (!node.isText) return
      const m = markType.isInSet(node.marks)
      if (m && m.attrs.suggestionId === suggestionId) {
        ranges.push({ from: pos, to: pos + node.nodeSize })
      }
    })
  }

  if (ranges.length === 0 && fallbackRange && fallbackRange.from < fallbackRange.to) {
    ranges.push(fallbackRange)
  }

  // Merge adjacent segments
  const merged: SuggestionRange[] = []
  for (const r of ranges) {
    const prev = merged[merged.length - 1]
    if (prev && prev.to === r.from) {
      prev.to = r.to
    } else {
      merged.push({ ...r })
    }
  }
  return merged
}

/**
 * Accept a suggestion mark:
 * - suggestionInsert -> unwrap mark (keep inserted text as accepted)
 * - suggestionDelete -> delete the wrapped text
 */
export function acceptSuggestionAt(
  editor: Editor,
  suggestionId: string,
  kind: 'suggestionInsert' | 'suggestionDelete',
  fallbackRange?: SuggestionRange,
): boolean {
  const { state, view } = editor
  const markType = state.schema.marks[kind]
  if (!markType) return false

  const ranges = collectSuggestionRanges(state.doc, markType, suggestionId, fallbackRange)
  if (ranges.length === 0) return false

  const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)
  for (let i = ranges.length - 1; i >= 0; i -= 1) {
    const r = ranges[i]!
    if (kind === 'suggestionInsert') {
      tr.removeMark(r.from, r.to, markType)
    } else {
      tr.delete(r.from, r.to)
    }
  }
  view.dispatch(tr)
  return true
}

/**
 * Reject a suggestion mark:
 * - suggestionInsert -> delete the inserted text
 * - suggestionDelete -> unwrap mark (restore original text)
 */
export function rejectSuggestionAt(
  editor: Editor,
  suggestionId: string,
  kind: 'suggestionInsert' | 'suggestionDelete',
  fallbackRange?: SuggestionRange,
): boolean {
  const { state, view } = editor
  const markType = state.schema.marks[kind]
  if (!markType) return false

  const ranges = collectSuggestionRanges(state.doc, markType, suggestionId, fallbackRange)
  if (ranges.length === 0) return false

  const tr = state.tr.setMeta(SUGGESTING_BYPASS_META, true)
  for (let i = ranges.length - 1; i >= 0; i -= 1) {
    const r = ranges[i]!
    if (kind === 'suggestionInsert') {
      tr.delete(r.from, r.to)
    } else {
      tr.removeMark(r.from, r.to, markType)
    }
  }
  view.dispatch(tr)
  return true
}
