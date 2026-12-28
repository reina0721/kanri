'use client'

import { PluginKey } from '@tiptap/pm/state'
import { Extension, type Range } from '@tiptap/react'
import Suggestion, {
  type SuggestionKeyDownProps,
  type SuggestionMatch,
  type Trigger,
} from '@tiptap/suggestion'

export const SLASH_COMMAND_PLUGIN_KEY = new PluginKey('kanriSlashCommand')

export interface SlashSuggestionState {
  active: boolean
  query: string
  range: Range
  clientRect: (() => DOMRect | null) | null
}

export interface SlashCommandStorage {
  state: SlashSuggestionState | null
  listeners: Set<(state: SlashSuggestionState | null) => void>
  keyDownHandler: ((props: SuggestionKeyDownProps) => boolean) | null
  subscribe: (listener: (state: SlashSuggestionState | null) => void) => () => void
  setKeyDownHandler: (handler: ((props: SuggestionKeyDownProps) => boolean) | null) => void
}

/**
 * Matches both ASCII `/` and full-width Chinese `／` (\uFF0F) at the start of a block
 * or immediately after whitespace. Automatically rejects URLs (`https://...`),
 * fractions (`1/2`), and paths (`foo/bar`).
 */
const SLASH_TRIGGER_RE = /(?:^|[\s\u3000])([/\uFF0F])([^\s/\uFF0F]{0,32})$/

export function findKanriSlashMatch(config: Trigger): SuggestionMatch {
  const { $position } = config
  const textBefore = $position.parent.textBetween(
    0,
    $position.parentOffset,
    '\uFFFC',
    '\uFFFC',
  )
  const match = SLASH_TRIGGER_RE.exec(textBefore)
  if (!match) return null

  const triggerChar = match[1]!
  const query = match[2] ?? ''
  const fullText = `${triggerChar}${query}`
  const to = $position.pos
  const from = to - fullText.length
  if (from < 0) return null

  return {
    range: { from, to },
    query,
    text: fullText,
  }
}

export const SlashCommandExtension = Extension.create<Record<string, never>, SlashCommandStorage>({
  name: 'slashCommand',

  addStorage() {
    const listeners = new Set<(state: SlashSuggestionState | null) => void>()
    const storage: SlashCommandStorage = {
      state: null,
      listeners,
      keyDownHandler: null,
      subscribe(listener) {
        listeners.add(listener)
        listener(storage.state)
        return () => {
          listeners.delete(listener)
        }
      },
      setKeyDownHandler(handler) {
        storage.keyDownHandler = handler
      },
    }
    return storage
  },

  addProseMirrorPlugins() {
    const storage = this.storage
    const emit = (next: SlashSuggestionState | null) => {
      storage.state = next
      for (const listener of storage.listeners) {
        listener(next)
      }
    }

    return [
      Suggestion({
        pluginKey: SLASH_COMMAND_PLUGIN_KEY,
        editor: this.editor,
        char: '/',
        allowSpaces: false,
        findSuggestionMatch: findKanriSlashMatch,
        allow: ({ editor, state, range }) => {
          if (!editor.isEditable) return false
          if (editor.isActive('codeBlock')) return false
          const $from = state.doc.resolve(Math.max(0, Math.min(range.from, state.doc.content.size)))
          if ($from.parent.type.name === 'codeBlock') return false
          const marks = $from.marks()
          if (marks.some((m) => m.type.name === 'code' || m.type.name === 'link')) {
            return false
          }
          return true
        },
        render: () => ({
          onStart: (props) => {
            emit({
              active: true,
              query: props.query,
              range: props.range,
              clientRect: props.clientRect ?? null,
            })
          },
          onUpdate: (props) => {
            emit({
              active: true,
              query: props.query,
              range: props.range,
              clientRect: props.clientRect ?? null,
            })
          },
          onKeyDown: (props) => {
            // Strict CJK IME composition guard
            if (props.event.isComposing || props.event.keyCode === 229) {
              return false
            }
            return storage.keyDownHandler ? storage.keyDownHandler(props) : false
          },
          onExit: () => {
            emit(null)
          },
        }),
      }),
    ]
  },
})
