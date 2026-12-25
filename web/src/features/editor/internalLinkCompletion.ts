import * as linksAPI from '@/lib/api/links'
import type { LinkSuggestion } from '@kanri/contracts-sdk'
import { buildKanriNodeUri } from '@/lib/nodeUri'
import { FlatPageSearchItem, searchFlatPageSearchItems } from '@/lib/pageSearch'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import type {
  Completion,
  CompletionContext,
  CompletionResult,
} from '@codemirror/autocomplete'
import { pickedCompletion } from '@codemirror/autocomplete'
import type { EditorState } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'

const MAX_RESULTS = 20
const SUGGEST_DEBOUNCE_MS = 120
const SUPPRESSED_EXTERNAL_PREFIXES = ['http', 'https', 'mailto']

export type InternalLinkCompletion = Completion & {
  path: string
}

function stripMdExtension(name: string): string {
  return name.replace(/\.(md|markdown)$/i, '')
}

export function hasSuppressedExternalPrefix(value: string) {
  const normalizedValue = value.trimStart().toLowerCase()

  return SUPPRESSED_EXTERNAL_PREFIXES.some((prefix) => {
    if (normalizedValue === prefix) return true
    return normalizedValue.startsWith(`${prefix}:`)
  })
}

function getLinkTargetRange(context: CompletionContext) {
  const { state, pos } = context
  const line = state.doc.lineAt(pos)
  const beforeCursor = line.text.slice(0, pos - line.from)
  const afterCursor = line.text.slice(pos - line.from)
  const match = beforeCursor.match(/!?\[[^\]]*\]\(([^)\s]*)$/)

  if (!match) return null

  const typedTarget = match[1] ?? ''
  const suffix = afterCursor.match(/^[^)\s]*/)?.[0] ?? ''
  const fullTarget = `${typedTarget}${suffix}`

  if (hasSuppressedExternalPrefix(fullTarget)) {
    return null
  }

  return {
    from: pos - typedTarget.length,
    to: pos + suffix.length,
    query: typedTarget,
  }
}

function getWikiLinkRangeForPosition(state: EditorState, pos: number) {
  const line = state.doc.lineAt(pos)
  const beforeCursor = line.text.slice(0, pos - line.from)
  const afterCursor = line.text.slice(pos - line.from)
  const match = beforeCursor.match(/\[\[([^\]\n]*)$/)

  if (!match) return null

  const typedQuery = match[1] ?? ''
  // Only replace text to the right when we're already inside a wikilink that
  // closes later on the same line, and stop before any new link syntax starts.
  const suffix = afterCursor.match(/^[^[\]\n]*\]{1,2}/)?.[0] ?? ''

  return {
    from: pos - typedQuery.length,
    openFrom: pos - typedQuery.length - 2,
    to: pos + suffix.length,
    query: typedQuery,
  }
}

function getWikiLinkRange(context: CompletionContext) {
  return getWikiLinkRangeForPosition(context.state, context.pos)
}

export function buildMarkdownLinkOptions(
  items: FlatPageSearchItem[],
): InternalLinkCompletion[] {
  return items.map((item) => ({
    label: item.title,
    displayLabel: item.title,
    info: item.breadcrumb,
    type: 'text',
    apply: `/${item.path}`,
    path: item.path,
  }))
}

export function buildWikiLinkOptions(
  items: FlatPageSearchItem[],
): InternalLinkCompletion[] {
  return items.map((item) => ({
    label: item.title,
    displayLabel: item.title,
    info: item.breadcrumb,
    type: 'text',
    apply: (view: EditorView, completion, from: number, to: number) => {
      const cursorPos = view.state.selection.main.head
      const range = getWikiLinkRangeForPosition(view.state, cursorPos)
      const safeFrom = range?.from ?? from
      const safeTo = range?.to ?? to
      const insert = `${stripMdExtension(item.title)}]]`

      view.dispatch({
        changes: { from: safeFrom, to: safeTo, insert },
        selection: { anchor: safeFrom + insert.length },
        annotations: pickedCompletion.of(completion),
      })
    },
    path: item.path,
  }))
}

export function buildSuggestionMarkdownOptions(
  suggestions: LinkSuggestion[],
): InternalLinkCompletion[] {
  return suggestions.map((item) => {
    const label = stripMdExtension(item.name)
    const displayPath = item.spaceName
      ? `${item.spaceName}/${(item.path || item.name).replace(/^\/+/, '')}`
      : (item.path || item.name).replace(/^\/+/, '')
    let targetUri = `/s/${item.spaceId}/node/${item.nodeId}`
    try {
      targetUri = buildKanriNodeUri(item.spaceId, item.nodeId)
    } catch {
      // Fallback to route path if IDs do not match strict URI token format
    }
    return {
      label,
      displayLabel: item.name,
      info: displayPath,
      detail: item.spaceName || undefined,
      type: 'text',
      apply: targetUri,
      path: displayPath,
    }
  })
}

export function buildSuggestionWikiOptions(
  suggestions: LinkSuggestion[],
  currentSpaceId?: string | null,
): InternalLinkCompletion[] {
  return suggestions.map((item) => {
    const label = stripMdExtension(item.name)
    const displayPath = item.spaceName
      ? `${item.spaceName}/${(item.path || item.name).replace(/^\/+/, '')}`
      : (item.path || item.name).replace(/^\/+/, '')
    const isCrossSpace = Boolean(currentSpaceId && item.spaceId !== currentSpaceId)
    return {
      label,
      displayLabel: item.name,
      info: displayPath,
      detail: item.spaceName || undefined,
      type: 'text',
      apply: (view: EditorView, completion, from: number, to: number) => {
        const cursorPos = view.state.selection.main.head
        const range = getWikiLinkRangeForPosition(view.state, cursorPos)
        if (isCrossSpace) {
          let uri = `/s/${item.spaceId}/node/${item.nodeId}`
          try {
            uri = buildKanriNodeUri(item.spaceId, item.nodeId)
          } catch {
            // Fallback to route path
          }
          const safeFrom = range?.openFrom ?? Math.max(0, from - 2)
          const safeTo = range?.to ?? to
          const insert = `[${label}](${uri})`
          view.dispatch({
            changes: { from: safeFrom, to: safeTo, insert },
            selection: { anchor: safeFrom + insert.length },
            annotations: pickedCompletion.of(completion),
          })
          return
        }
        const safeFrom = range?.from ?? from
        const safeTo = range?.to ?? to
        const insert = `${label}]]`
        view.dispatch({
          changes: { from: safeFrom, to: safeTo, insert },
          selection: { anchor: safeFrom + insert.length },
          annotations: pickedCompletion.of(completion),
        })
      },
      path: displayPath,
    }
  })
}

async function fetchSuggestionsDebounced(
  context: CompletionContext,
  query: string,
  spaceId?: string,
): Promise<LinkSuggestion[] | null> {
  if (context.aborted) return null
  await new Promise<void>((resolve) => {
    const timer = globalThis.setTimeout(resolve, SUGGEST_DEBOUNCE_MS)
    context.addEventListener('abort', () => {
      globalThis.clearTimeout(timer)
      resolve()
    })
  })
  if (context.aborted) return null
  const ctrl = new AbortController()
  context.addEventListener('abort', () => ctrl.abort())
  try {
    const results = await linksAPI.suggestInternalLinks({
      q: query,
      spaceId: spaceId || undefined,
      limit: MAX_RESULTS,
      signal: ctrl.signal,
    })
    return context.aborted ? null : results
  } catch {
    return null
  }
}

export async function internalLinkCompletionSource(
  context: CompletionContext,
): Promise<CompletionResult | null> {
  const range = getLinkTargetRange(context)
  if (!range) return null

  const query =
    range.query.startsWith('/') && range.query.length > 1
      ? range.query.slice(1)
      : range.query

  const activeSpaceId = useSpacesStore.getState().activeSpaceId || undefined
  const suggestions = await fetchSuggestionsDebounced(context, query, activeSpaceId)
  if (context.aborted) return null

  if (suggestions && suggestions.length > 0) {
    return {
      from: range.from,
      to: range.to,
      options: buildSuggestionMarkdownOptions(suggestions),
      filter: false,
    }
  }

  const items = useTreeStore.getState().flatPages
  if (items.length === 0) return null

  const matches = searchFlatPageSearchItems(items, query, MAX_RESULTS, {
    pathStartsWithScore: 820,
  })
  if (matches.length === 0) return null

  return {
    from: range.from,
    to: range.to,
    options: buildMarkdownLinkOptions(matches),
    filter: false,
  }
}

export async function wikiLinkCompletionSource(
  context: CompletionContext,
): Promise<CompletionResult | null> {
  const range = getWikiLinkRange(context)
  if (!range) return null

  const activeSpaceId = useSpacesStore.getState().activeSpaceId || undefined
  const suggestions = await fetchSuggestionsDebounced(context, range.query, activeSpaceId)
  if (context.aborted) return null

  if (suggestions && suggestions.length > 0) {
    return {
      from: range.from,
      to: range.to,
      options: buildSuggestionWikiOptions(suggestions, activeSpaceId),
      filter: false,
    }
  }

  const items = useTreeStore.getState().flatPages
  if (items.length === 0) return null

  const matches = searchFlatPageSearchItems(items, range.query, MAX_RESULTS)
  if (matches.length === 0) return null

  return {
    from: range.from,
    to: range.to,
    options: buildWikiLinkOptions(matches),
    filter: false,
  }
}
