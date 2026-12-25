import { TooltipProvider } from '@kanri/design-system/office'
import { KanriYjsProvider } from '@/features/collab/yjsProvider'
import MarkdownEditor, { type MarkdownEditorRef } from '@/features/editor/MarkdownEditor'
import WysiwygMarkdownEditor from '@/features/editor/WysiwygMarkdownEditor'
import {
  COLLAB_BLOCKS_FIELD,
  LEGACY_PAGE_META_FRONTMATTER_KEY,
  PAGE_META_FRONTMATTER_KEY,
} from '@/features/editor/markdown/markdownExtensionsFactory'
import type { CollabDocMode } from '@/lib/api/collab'
import type { CollabSessionPayload } from '@kanri/contracts-sdk'
import i18n from '@/lib/i18n'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import * as encoding from 'lib0/encoding'
import { createRef } from 'react'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import * as syncProtocol from 'y-protocols/sync'
import * as Y from 'yjs'

class FakeCollabWebSocket {
  static OPEN = 1
  static CLOSED = 3
  readyState = 0
  binaryType: BinaryType = 'arraybuffer'
  sent: Array<string | Uint8Array> = []
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  readonly url: string

  constructor(url: string) {
    this.url = url
  }

  send(data: string | Uint8Array) {
    this.sent.push(data)
  }

  close() {
    this.readyState = FakeCollabWebSocket.CLOSED
  }

  triggerOpen() {
    this.readyState = FakeCollabWebSocket.OPEN
    this.onopen?.(new Event('open'))
  }

  triggerMessage(data: string | ArrayBuffer | Uint8Array) {
    const payload =
      data instanceof Uint8Array
        ? data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength)
        : data
    this.onmessage?.({ data: payload } as MessageEvent)
  }
}

function encodeSyncUpdateFrame(update: Uint8Array): Uint8Array {
  const enc = encoding.createEncoder()
  encoding.writeVarUint(enc, 0) // MSG_SYNC
  syncProtocol.writeUpdate(enc, update)
  return encoding.toUint8Array(enc)
}

function encodeSyncStep2Frame(serverDoc: Y.Doc): Uint8Array {
  const enc = encoding.createEncoder()
  encoding.writeVarUint(enc, 0) // MSG_SYNC
  syncProtocol.writeSyncStep2(enc, serverDoc)
  return encoding.toUint8Array(enc)
}

async function createTestProvider(mode: CollabDocMode, readOnly = false) {
  const sockets: FakeCollabWebSocket[] = []
  const provider = new KanriYjsProvider({
    spaceId: 'sp-1',
    nodeId: `nd-${mode}`,
    mode,
    allowOfflineCache: false,
    user: { accountId: 'acc-1', name: 'Alice' },
    createSession: async (): Promise<CollabSessionPayload> => ({
      spaceId: 'sp-1',
      nodeId: `nd-${mode}`,
      ticket: `tkt-${mode}`,
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      participants: 1,
      readOnly,
      wsPath: `/api/v1/spaces/sp-1/nodes/nd-${mode}/collab/ws?ticket=tkt-${mode}`,
    }),
    wsFactory: (url) => {
      const ws = new FakeCollabWebSocket(url)
      sockets.push(ws)
      return ws as unknown as WebSocket
    },
  })

  await waitFor(() => {
    expect(sockets).toHaveLength(1)
  })
  return { provider, ws: sockets[0]! }
}

describe('Mode-aware CRDT editor contracts (page & codemirror)', () => {
  const activeProviders: KanriYjsProvider[] = []

  beforeAll(() => {
    // CodeMirror 6 layout measurement calls Range.getClientRects / getBoundingClientRect in rAF
    if (typeof Range !== 'undefined') {
      if (!Range.prototype.getClientRects) {
        Range.prototype.getClientRects = () =>
          ({ length: 0, item: () => null, [Symbol.iterator]: function* () {} }) as unknown as DOMRectList
      }
      if (!Range.prototype.getBoundingClientRect) {
        Range.prototype.getBoundingClientRect = () => new DOMRect(0, 0, 0, 0)
      }
    }
  })

  beforeEach(async () => {
    vi.clearAllMocks()
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      configurable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })
    await i18n.changeLanguage('en')
  })

  afterEach(() => {
    cleanup()
    while (activeProviders.length > 0) {
      activeProviders.pop()?.destroy()
    }
  })

  it('WysiwygMarkdownEditor enforces SyncStep1->SyncStep2 readiness, syncs Y.XmlFragment("blocks") & Y.Map("pageMeta") frontmatter canonically, and locks on ACL downgrade', async () => {
    const { provider, ws } = await createTestProvider('page')
    activeProviders.push(provider)
    const onChange = vi.fn()

    render(
      <WysiwygMarkdownEditor
        initialValue={'---\ntitle: Stale Local Frontmatter\n---\n\nStale local body\n'}
        onChange={onChange}
        spaceId="sp-1"
        nodeId="nd-page"
        collabProvider={provider}
      />,
    )

    // Pre-SyncStep2: editor starts read-only and ignores stale local frontmatter
    const editorEl = screen.getByTestId('wysiwyg-editor-content')
    expect(editorEl).toHaveAttribute('contenteditable', 'false')
    expect(screen.queryByTestId('frontmatter-properties-card')).not.toBeInTheDocument()

    // Connect WebSocket (client sends SyncStep1), then server replies with authoritative SyncStep2 + synced
    act(() => {
      ws.triggerOpen()
    })
    expect(ws.sent.length).toBeGreaterThanOrEqual(1)

    const serverDoc = new Y.Doc()
    const blocks = serverDoc.getXmlFragment(COLLAB_BLOCKS_FIELD)
    const p = new Y.XmlElement('paragraph')
    const pText = new Y.XmlText()
    pText.insert(0, 'Server authoritative paragraph')
    p.insert(0, [pText])
    blocks.insert(0, [p])
    serverDoc
      .getMap('pageMeta')
      .set(PAGE_META_FRONTMATTER_KEY, '---\ntitle: Server Cloud Doc\n---\n')

    act(() => {
      ws.triggerMessage(encodeSyncStep2Frame(serverDoc))
      ws.triggerMessage(JSON.stringify({ type: 'synced' }))
    })

    await waitFor(() => {
      expect(editorEl).toHaveAttribute('contenteditable', 'true')
    })
    expect(editorEl.textContent).toContain('Server authoritative paragraph')
    expect(screen.getByTestId('frontmatter-properties-card')).toHaveTextContent('Server Cloud Doc')
    // Authoritative CRDT mode must never dirty local-draft onChange
    expect(onChange).not.toHaveBeenCalled()

    // Edit frontmatter via FrontmatterPropertiesCard -> writes canonical key "frontmatter" into Y.Map("pageMeta")
    fireEvent.click(screen.getByTestId('frontmatter-toggle-btn'))
    const titleInput = screen.getByTestId('frontmatter-title-input') as HTMLInputElement
    expect(titleInput.value).toBe('Server Cloud Doc')

    fireEvent.change(titleInput, { target: { value: 'Collaborative Cloud Doc' } })
    expect(provider.pageMeta.get(PAGE_META_FRONTMATTER_KEY)).toContain(
      'title: Collaborative Cloud Doc',
    )
    expect(provider.pageMeta.has(LEGACY_PAGE_META_FRONTMATTER_KEY)).toBe(false)
    expect(onChange).not.toHaveBeenCalled()

    // Mid-session ACL downgrade immediately locks both TipTap canvas and Frontmatter inputs
    act(() => {
      ws.triggerMessage(JSON.stringify({ type: 'acl_updated', readOnly: true }))
    })
    await waitFor(() => {
      expect(editorEl).toHaveAttribute('contenteditable', 'false')
    })
    expect(screen.getByTestId('frontmatter-title-input')).toBeDisabled()

    // Remote peer deleting frontmatter (after observing latest state) propagates even while local user is read-only
    const peerDoc = new Y.Doc()
    Y.applyUpdate(peerDoc, Y.encodeStateAsUpdate(provider.doc))
    const sv = Y.encodeStateVector(peerDoc)
    peerDoc.getMap('pageMeta').delete(PAGE_META_FRONTMATTER_KEY)
    const deleteUpdate = Y.encodeStateAsUpdate(peerDoc, sv)
    act(() => {
      ws.triggerMessage(encodeSyncUpdateFrame(deleteUpdate))
    })
    await waitFor(() => {
      expect(screen.queryByTestId('frontmatter-properties-card')).not.toBeInTheDocument()
    })
    expect(provider.pageMeta.has(PAGE_META_FRONTMATTER_KEY)).toBe(false)
    expect(onChange).not.toHaveBeenCalled()
    peerDoc.destroy()
    serverDoc.destroy()
  })

  it('WysiwygMarkdownEditor falls back to legacy pageMeta.frontmatterRaw on read and normalizes to canonical frontmatter on edit', async () => {
    const { provider, ws } = await createTestProvider('page')
    activeProviders.push(provider)

    render(
      <WysiwygMarkdownEditor
        initialValue=""
        onChange={vi.fn()}
        spaceId="sp-1"
        nodeId="nd-page"
        collabProvider={provider}
      />,
    )

    const legacyDoc = new Y.Doc()
    legacyDoc
      .getMap('pageMeta')
      .set(LEGACY_PAGE_META_FRONTMATTER_KEY, '---\ntitle: Legacy Title\n---\n')

    act(() => {
      ws.triggerOpen()
      ws.triggerMessage(encodeSyncStep2Frame(legacyDoc))
      ws.triggerMessage(JSON.stringify({ type: 'synced' }))
    })

    await waitFor(() => {
      expect(screen.getByTestId('frontmatter-properties-card')).toHaveTextContent('Legacy Title')
    })

    fireEvent.click(screen.getByTestId('frontmatter-toggle-btn'))
    fireEvent.change(screen.getByTestId('frontmatter-title-input'), {
      target: { value: 'Normalized Title' },
    })
    expect(provider.pageMeta.get(PAGE_META_FRONTMATTER_KEY)).toContain('title: Normalized Title')
    expect(provider.pageMeta.has(LEGACY_PAGE_META_FRONTMATTER_KEY)).toBe(false)
    legacyDoc.destroy()
  })

  it('WysiwygMarkdownEditor fails closed when given a non-page collabProvider', async () => {
    const { provider } = await createTestProvider('code')
    activeProviders.push(provider)

    render(
      <WysiwygMarkdownEditor
        initialValue="Local text"
        onChange={vi.fn()}
        spaceId="sp-1"
        nodeId="nd-code"
        collabProvider={provider}
      />,
    )

    expect(screen.getByTestId('wysiwyg-editor-content')).toHaveAttribute('contenteditable', 'false')
    expect(provider.blocks.length).toBe(0)
  })

  it('MarkdownEditor binds explicit codemirror mode on SyncStep1->SyncStep2, wires CRDT undo/redo, and enforces live ACL read-only without dropping remote updates', async () => {
    const { provider, ws } = await createTestProvider('code')
    activeProviders.push(provider)
    const onChange = vi.fn()
    const editorRef = createRef<MarkdownEditorRef>()

    render(
      <MarkdownEditor
        ref={editorRef}
        initialValue="STALE LOCAL DRAFT THAT MUST NOT DUPLICATE"
        onChange={onChange}
        spaceId="sp-1"
        nodeId="nd-code"
        mode="code"
        language="typescript"
        collabProvider={provider}
      />,
    )

    await waitFor(() => {
      expect(editorRef.current?.editorViewRef.current).not.toBeNull()
    })

    // Pre-SyncStep2: initialized from provider.ytext (empty, never stale initialValue) and read-only
    expect(editorRef.current!.getMarkdown()).toBe('')
    expect(editorRef.current!.editorViewRef.current!.state.readOnly).toBe(true)

    // Pre-sync local writes are rejected
    act(() => {
      editorRef.current!.insertAtCursor('premature ')
    })
    expect(editorRef.current!.getMarkdown()).toBe('')
    expect(provider.getText()).toBe('')

    // Server sends SyncStep2 seeding Y.Text("codemirror") followed by synced control frame
    const serverDoc = new Y.Doc()
    serverDoc.getText('codemirror').insert(0, 'const version = 1\n')

    act(() => {
      ws.triggerOpen()
      ws.triggerMessage(encodeSyncStep2Frame(serverDoc))
    })

    // Authoritative remote SyncStep2 hydrates Y.Text("codemirror") and marks synced=true
    expect(editorRef.current!.getMarkdown()).toBe('const version = 1\n')
    await waitFor(() => {
      expect(editorRef.current!.editorViewRef.current!.state.readOnly).toBe(false)
    })

    // Subsequent synced control frame is idempotent and keeps writable state intact
    act(() => {
      ws.triggerMessage(JSON.stringify({ type: 'synced' }))
    })
    expect(editorRef.current!.editorViewRef.current!.state.readOnly).toBe(false)
    expect(onChange).not.toHaveBeenCalled()

    // Local edit propagates into Y.Text("codemirror") and activates CRDT undo history
    act(() => {
      editorRef.current!.insertAtCursor('// header\n')
    })
    expect(editorRef.current!.getMarkdown()).toBe('// header\nconst version = 1\n')
    expect(provider.getText()).toBe('// header\nconst version = 1\n')
    expect(onChange).not.toHaveBeenCalled()
    expect(editorRef.current!.canUndo()).toBe(true)
    expect(editorRef.current!.canRedo()).toBe(false)

    // Imperative undo / redo operate on Y.UndoManager instead of missing CM6 historyField
    act(() => {
      editorRef.current!.undo()
    })
    expect(editorRef.current!.getMarkdown()).toBe('const version = 1\n')
    expect(provider.getText()).toBe('const version = 1\n')
    expect(editorRef.current!.canUndo()).toBe(false)
    expect(editorRef.current!.canRedo()).toBe(true)

    act(() => {
      editorRef.current!.redo()
    })
    expect(editorRef.current!.getMarkdown()).toBe('// header\nconst version = 1\n')
    expect(provider.getText()).toBe('// header\nconst version = 1\n')
    expect(editorRef.current!.canUndo()).toBe(true)

    // Live ACL downgrade blocks local edits and CRDT undo while still rendering incoming peer updates
    act(() => {
      ws.triggerMessage(JSON.stringify({ type: 'acl_updated', readOnly: true }))
    })
    await waitFor(() => {
      expect(editorRef.current!.editorViewRef.current!.state.readOnly).toBe(true)
    })
    expect(editorRef.current!.canUndo()).toBe(false)

    act(() => {
      editorRef.current!.insertAtCursor('blocked')
      editorRef.current!.undo()
    })
    expect(provider.getText()).toBe('// header\nconst version = 1\n')

    // Peer update still renders live in read-only CodeMirror view
    const peerDoc = new Y.Doc()
    Y.applyUpdate(peerDoc, Y.encodeStateAsUpdate(provider.doc))
    const beforePeerSv = Y.encodeStateVector(peerDoc)
    peerDoc.getText('codemirror').insert(peerDoc.getText('codemirror').length, 'export default version\n')
    const peerDelta = Y.encodeStateAsUpdate(peerDoc, beforePeerSv)

    act(() => {
      ws.triggerMessage(encodeSyncUpdateFrame(peerDelta))
    })
    expect(editorRef.current!.getMarkdown()).toBe(
      '// header\nconst version = 1\nexport default version\n',
    )
    expect(onChange).not.toHaveBeenCalled()

    peerDoc.destroy()
    serverDoc.destroy()
  })

  it('MarkdownEditor refuses to mount Y.Text("codemirror") binding for non-code collabProvider modalities', async () => {
    const { provider } = await createTestProvider('page')
    activeProviders.push(provider)
    const editorRef = createRef<MarkdownEditorRef>()

    render(
      <TooltipProvider>
        <MarkdownEditor
          ref={editorRef}
          initialValue="# Cloud Doc"
          onChange={vi.fn()}
          spaceId="sp-1"
          nodeId="nd-page"
          mode="markdown"
          collabProvider={provider}
        />
      </TooltipProvider>,
    )

    await waitFor(() => {
      expect(editorRef.current?.editorViewRef.current).not.toBeNull()
    })
    expect(editorRef.current!.editorViewRef.current!.state.readOnly).toBe(true)
    act(() => {
      editorRef.current!.insertAtCursor('should-not-write')
    })
    expect(provider.doc.share.has('codemirror')).toBe(false)
    expect(provider.getCodeText()).toBeNull()
    expect(() => provider.ytext).toThrow()
  })
})
