'use client'

import {
  autoUpdate,
  flip,
  FloatingPortal,
  offset,
  shift,
  size,
  useFloating,
} from '@floating-ui/react'
import { useQueryClient } from '@tanstack/react-query'
import type { Editor } from '@tiptap/react'
import { exitSuggestion } from '@tiptap/suggestion'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isSuiteEnabled } from '@/lib/creation/zeroModalCreate'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import {
  executeBlockCommand,
  filterBlockCommands,
  getBlockCommands,
  type BlockCommandContext,
  type BlockCommandItem,
} from '../extensions/blockCommands'
import {
  SLASH_COMMAND_PLUGIN_KEY,
  type SlashCommandStorage,
  type SlashSuggestionState,
} from '../extensions/SlashCommandExtension'
import type { SuiteEmbedKind } from '../extensions/SuiteEmbedExtension'
import '../i18n'
import { BlockCommandMenu } from './BlockCommandMenu'

export interface SlashCommandPaletteProps {
  editor: Editor | null
  compact?: boolean
  spaceId?: string
  parentNodeId?: string
  onTriggerUpload?: () => void
  onOpenLinkPicker?: () => void
  onTriggerMention?: () => void
}

const EMBEDDABLE_SUITES: ReadonlyArray<{
  creationSuite: 'bitable' | 'sheet' | 'form' | 'whiteboard' | 'mindnote'
  embedKind: SuiteEmbedKind
}> = [
  { creationSuite: 'bitable', embedKind: 'bitable' },
  { creationSuite: 'sheet', embedKind: 'sheet' },
  { creationSuite: 'form', embedKind: 'form' },
  { creationSuite: 'whiteboard', embedKind: 'board' },
  { creationSuite: 'mindnote', embedKind: 'mindnote' },
]

function inferRouteContext(): { spaceId: string; nodeId: string } {
  if (typeof window === 'undefined') return { spaceId: '', nodeId: '' }
  const match = /^\/s\/([^/]+)(?:\/([^/]+))?/.exec(window.location.pathname)
  return {
    spaceId: match?.[1] ? decodeURIComponent(match[1]) : '',
    nodeId: match?.[2] ? decodeURIComponent(match[2]) : '',
  }
}

function getSlashStorage(editor: Editor | null): SlashCommandStorage | null {
  if (!editor || editor.isDestroyed) return null
  const storage = (editor.storage as unknown as Record<string, unknown>)?.slashCommand as
    | SlashCommandStorage
    | undefined
  return storage ?? null
}

export function SlashCommandPalette({
  editor,
  compact = false,
  spaceId: propSpaceId,
  parentNodeId: propParentNodeId,
  onTriggerUpload,
  onOpenLinkPicker,
  onTriggerMention,
}: SlashCommandPaletteProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const [suggestion, setSuggestion] = useState<SlashSuggestionState | null>(null)
  const [selectedIndex, setSelectedIndex] = useState(0)
  const floatingElRef = useRef<HTMLDivElement | null>(null)

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const docSuiteEnabled = isSuiteEnabled('doc', enabledSuites)
  const defaultEmbedKind = useMemo<SuiteEmbedKind | null>(() => {
    const first = EMBEDDABLE_SUITES.find((s) => isSuiteEnabled(s.creationSuite, enabledSuites))
    return first ? first.embedKind : null
  }, [enabledSuites])

  const items = useMemo(
    () =>
      getBlockCommands({
        compact,
        docSuiteEnabled,
        defaultEmbedKind,
        hasSuiteEmbedNode: Boolean(editor?.schema.nodes.suiteEmbed),
        hasUploadHandler: Boolean(onTriggerUpload),
        hasLinkPickerHandler: Boolean(onOpenLinkPicker),
        hasMentionHandler: Boolean(onTriggerMention),
      }),
    [
      compact,
      docSuiteEnabled,
      defaultEmbedKind,
      editor,
      onTriggerUpload,
      onOpenLinkPicker,
      onTriggerMention,
    ],
  )

  const filtered = useMemo(
    () => filterBlockCommands(items, suggestion?.query ?? '', t),
    [items, suggestion?.query, t],
  )

  const selectedItem = filtered[selectedIndex] ?? filtered[0] ?? null

  useEffect(() => {
    setSelectedIndex(0)
  }, [suggestion?.query, suggestion?.active])

  const resolveContext = useCallback((): BlockCommandContext => {
    const inferred = inferRouteContext()
    return {
      spaceId: propSpaceId?.trim() || inferred.spaceId,
      parentNodeId: propParentNodeId?.trim() || inferred.nodeId,
      locale: i18n.language,
      t,
      queryClient,
      router,
      onTriggerUpload,
      onOpenLinkPicker,
      onTriggerMention,
    }
  }, [
    propSpaceId,
    propParentNodeId,
    i18n.language,
    t,
    queryClient,
    router,
    onTriggerUpload,
    onOpenLinkPicker,
    onTriggerMention,
  ])

  const closePalette = useCallback(() => {
    if (editor && !editor.isDestroyed) {
      exitSuggestion(editor.view, SLASH_COMMAND_PLUGIN_KEY)
    }
    setSuggestion(null)
  }, [editor])

  const handleSelect = useCallback(
    (item: BlockCommandItem) => {
      if (!editor || editor.isDestroyed || !suggestion) return
      const range = suggestion.range
      exitSuggestion(editor.view, SLASH_COMMAND_PLUGIN_KEY)
      setSuggestion(null)
      executeBlockCommand({
        editor,
        item,
        ctx: resolveContext(),
        slashRange: range,
      })
    },
    [editor, suggestion, resolveContext],
  )

  // Subscribe to @tiptap/suggestion state updates
  useEffect(() => {
    const storage = getSlashStorage(editor)
    if (!storage) {
      setSuggestion(null)
      return
    }
    return storage.subscribe((next) => {
      setSuggestion(next)
    })
  }, [editor])

  // Wire keyboard navigation directly into @tiptap/suggestion's onKeyDown
  useEffect(() => {
    const storage = getSlashStorage(editor)
    if (!storage) return
    storage.setKeyDownHandler(({ event }) => {
      if (!suggestion?.active) return false
      if (event.isComposing || event.keyCode === 229) return false

      if (event.key === 'ArrowDown') {
        event.preventDefault()
        setSelectedIndex((i) => (filtered.length > 0 ? (i + 1) % filtered.length : 0))
        return true
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        setSelectedIndex((i) =>
          filtered.length > 0 ? (i - 1 + filtered.length) % filtered.length : 0,
        )
        return true
      }
      if (event.key === 'Enter') {
        if (selectedItem) {
          event.preventDefault()
          handleSelect(selectedItem)
          return true
        }
        return false
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        closePalette()
        editor?.commands.focus()
        return true
      }
      return false
    })
    return () => {
      storage.setKeyDownHandler(null)
    }
  }, [editor, suggestion?.active, filtered.length, selectedItem, handleSelect, closePalette])

  const open = Boolean(suggestion?.active)

  const { refs, floatingStyles, update } = useFloating({
    open,
    placement: 'bottom-start',
    strategy: 'fixed',
    whileElementsMounted: autoUpdate,
    middleware: [
      offset(6),
      flip({ padding: 12 }),
      shift({ padding: 12 }),
      size({
        padding: 12,
        apply({ availableHeight, elements }) {
          elements.floating.style.maxHeight = `${Math.max(180, Math.min(380, availableHeight))}px`
        },
      }),
    ],
  })

  // Update Floating UI virtual reference whenever suggestion caret moves
  useEffect(() => {
    if (!open || !suggestion?.clientRect) return
    const getRect = suggestion.clientRect
    refs.setPositionReference({
      getBoundingClientRect: () => getRect() ?? new DOMRect(0, 0, 0, 0),
    })
    update()
  }, [open, suggestion?.clientRect, suggestion?.range.from, suggestion?.range.to, refs, update])

  // Dismiss when clicking outside the floating palette
  useEffect(() => {
    if (!open) return
    const onPointerDown = (e: PointerEvent) => {
      if (floatingElRef.current && !floatingElRef.current.contains(e.target as Node)) {
        closePalette()
      }
    }
    document.addEventListener('pointerdown', onPointerDown)
    return () => document.removeEventListener('pointerdown', onPointerDown)
  }, [open, closePalette])

  if (!open || !editor || editor.isDestroyed) return null

  return (
    <FloatingPortal>
      <div
        ref={(node) => {
          floatingElRef.current = node
          refs.setFloating(node)
        }}
        style={floatingStyles}
        className="z-50"
        data-testid="cloud-doc-slash-palette"
      >
        <BlockCommandMenu
          items={items}
          query={suggestion?.query ?? ''}
          hideSearchInput
          selectedId={selectedItem?.id}
          onSelectedIdChange={(id) => {
            const idx = filtered.findIndex((it) => it.id === id)
            if (idx >= 0) setSelectedIndex(idx)
          }}
          onSelect={handleSelect}
          onClose={() => {
            closePalette()
            editor.commands.focus()
          }}
        />
      </div>
    </FloatingPortal>
  )
}
