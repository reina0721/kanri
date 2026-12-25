import { TooltipProvider } from '@kanri/design-system/office'
import { primaryFieldForCollabMode, type CollabPrimaryField } from '@/features/collab/docSerializer'
import {
  extractCollabDocumentContent,
  readCollabPageFrontmatter,
  resolveCollabDocumentMode,
  serializeCollabPageDoc,
} from '@/features/workspace/collabDocumentMode'
import { DocumentView } from '@/features/workspace/DocumentView'
import { FilePreviewView } from '@/features/workspace/FilePreviewView'
import { FolderView } from '@/features/workspace/FolderView'
import type { CollabDocMode } from '@/lib/api/collab'
import * as collabAPI from '@/lib/api/collab'
import * as locksAPI from '@/lib/api/locks'
import * as nodesAPI from '@/lib/api/nodes'
import * as retentionAPI from '@/lib/api/retention'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { NodeLock, Space, SpaceNode } from '@kanri/contracts-sdk'
import i18n from '@/lib/i18n'
import { useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { useUserSettingsStore } from '@/stores/userSettings'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as Y from 'yjs'

type StatusSnapshot = {
  status: 'connecting' | 'connected' | 'reconnecting' | 'disconnected'
  synced: boolean
  readOnly: boolean
  revoked: boolean
  mode: CollabDocMode
  docField: CollabPrimaryField
  aclEpoch: number
  error: string | null
  followingClientId: number | null
}

const providerInstances: MockKanriYjsProvider[] = []

class MockKanriYjsProvider {
  readonly spaceId: string
  readonly nodeId: string
  readonly mode: CollabDocMode
  readonly docField: CollabPrimaryField
  readonly doc: Y.Doc
  readonly blocks: Y.XmlFragment
  readonly pageMeta: Y.Map<unknown>
  readonly annotations: Y.Map<unknown>
  readonly canvas: Y.Map<unknown>
  readonly sheets: Y.Map<unknown>
  private _ytext: Y.Text | null = null
  readonly awareness: Record<string, unknown>
  readonly undoManager: Y.UndoManager
  readonly user: { accountId?: string; name: string; color: string; colorLight: string }
  destroyed = false
  private status: StatusSnapshot
  private statusListeners = new Set<(snap: StatusSnapshot) => void>()
  private peerListeners = new Set<(peers: unknown[]) => void>()

  constructor(options: {
    spaceId: string
    nodeId: string
    mode?: CollabDocMode
    user: { accountId?: string; name: string }
  }) {
    this.spaceId = options.spaceId
    this.nodeId = options.nodeId
    this.mode = options.mode ?? 'page'
    this.docField = primaryFieldForCollabMode(this.mode)
    this.doc = new Y.Doc()
    this.blocks = this.doc.getXmlFragment('blocks')
    this.pageMeta = this.doc.getMap('pageMeta')
    this.annotations = this.doc.getMap('annotations')
    this.canvas = this.doc.getMap('canvas')
    this.sheets = this.doc.getMap('sheets')
    if (this.mode === 'code') {
      this._ytext = this.doc.getText('codemirror')
    }
    this.awareness = { getStates: () => new Map() }
    this.undoManager = new Y.UndoManager(
      this.mode === 'code' && this._ytext ? this._ytext : this.blocks,
    )
    this.user = {
      accountId: options.user.accountId,
      name: options.user.name,
      color: '#2563eb',
      colorLight: 'rgba(37, 99, 235, 0.22)',
    }
    this.status = {
      status: 'connecting',
      synced: false,
      readOnly: false,
      revoked: false,
      mode: this.mode,
      docField: this.docField,
      aclEpoch: 0,
      error: null,
      followingClientId: null,
    }
    providerInstances.push(this)
  }

  get ytext(): Y.Text {
    if (this.mode !== 'code' || !this._ytext) {
      throw new Error(`ytext is only available in code mode (current: ${this.mode})`)
    }
    return this._ytext
  }

  getCodeText(): Y.Text | null {
    return this.mode === 'code' ? this._ytext : null
  }

  getStatus(): StatusSnapshot {
    return { ...this.status }
  }

  getText(): string {
    return this.mode === 'code' && this._ytext ? this._ytext.toString() : ''
  }

  getPeers(): unknown[] {
    return []
  }

  followPeer(): void {}

  subscribeStatus(listener: (snap: StatusSnapshot) => void): () => void {
    this.statusListeners.add(listener)
    listener(this.getStatus())
    return () => this.statusListeners.delete(listener)
  }

  subscribePeers(listener: (peers: unknown[]) => void): () => void {
    this.peerListeners.add(listener)
    listener([])
    return () => this.peerListeners.delete(listener)
  }

  emitStatus(patch: Partial<StatusSnapshot>): void {
    this.status = { ...this.status, ...patch }
    const snap = this.getStatus()
    for (const listener of Array.from(this.statusListeners)) {
      listener(snap)
    }
  }

  destroy(): void {
    this.destroyed = true
    this.statusListeners.clear()
    this.peerListeners.clear()
    this.undoManager.destroy()
    this.doc.destroy()
  }
}

vi.mock('@/features/collab/yjsProvider', () => ({
  KanriYjsProvider: MockKanriYjsProvider,
}))

const wysiwygPropsHistory: Array<{
  initialValue?: string
  collabProvider?: MockKanriYjsProvider | null
  onChange?: (val: string) => void
}> = []

vi.mock('@/features/editor/WysiwygMarkdownEditor', () => ({
  default: (props: {
    initialValue?: string
    collabProvider?: MockKanriYjsProvider | null
    onChange?: (val: string) => void
  }) => {
    wysiwygPropsHistory.push(props)
    return (
      <div
        data-testid="mock-wysiwyg-editor"
        data-mode={props.collabProvider?.mode ?? 'local'}
        data-initial-value={props.initialValue ?? ''}
      >
        <button
          type="button"
          data-testid="mock-wysiwyg-trigger-update"
          onClick={() => props.onChange?.('# Updated From Tiptap\n\nLive body\n')}
        >
          Trigger update
        </button>
      </div>
    )
  },
}))

const markdownEditorPropsHistory: Array<{
  initialValue?: string
  mode?: string
  collabProvider?: MockKanriYjsProvider | null
}> = []

vi.mock('@/features/editor/MarkdownEditor', () => ({
  default: (props: {
    initialValue?: string
    mode?: string
    collabProvider?: MockKanriYjsProvider | null
  }) => {
    markdownEditorPropsHistory.push(props)
    return (
      <div
        data-testid="mock-markdown-editor"
        data-editor-mode={props.mode ?? ''}
        data-initial-value={props.initialValue ?? ''}
        data-has-collab-provider={String(Boolean(props.collabProvider))}
        data-collab-mode={props.collabProvider?.mode ?? 'local'}
      />
    )
  },
}))

vi.mock('@/features/approvals/SubmitApprovalModal', () => ({
  SubmitApprovalModal: (props: { open: boolean; proposedContent: string }) =>
    props.open ? (
      <div data-testid="mock-approval-modal" data-proposed-content={props.proposedContent} />
    ) : null,
}))

vi.mock('@/lib/api/collab', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/collab')>()
  return {
    ...actual,
    archiveCollab: vi.fn(),
  }
})

vi.mock('@/lib/api/locks', () => ({
  listSpaceLocks: vi.fn().mockResolvedValue([]),
  getNodeLock: vi.fn().mockResolvedValue({ locked: false, lock: null }),
  acquireNodeLock: vi.fn(),
  renewNodeLock: vi.fn(),
  releaseNodeLock: vi.fn(),
}))

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    readNodeTextContent: vi.fn(),
    createPreviewSession: vi.fn(),
    updateFileContent: vi.fn(),
    listTree: vi.fn().mockResolvedValue({ items: [] }),
    getSpacePropertySchema: vi.fn().mockResolvedValue({ spaceId: 'sp-1', fields: [] }),
  }
})

vi.mock('@/lib/api/links', () => ({
  listNodeBacklinks: vi.fn().mockResolvedValue([]),
  listNodeOutgoingLinks: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/lib/api/comments', () => ({
  listNodeComments: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/lib/api/recent', () => ({
  recordMyRecent: vi.fn().mockResolvedValue(undefined),
}))

vi.mock('@/lib/api/retention', () => ({
  getSpaceRetentionStatus: vi.fn().mockResolvedValue({
    spaceId: 'sp-1',
    hasLegalHold: false,
    hasWorm: false,
    holds: [],
    wormPolicies: [],
  }),
}))

const mockSpace: Space = {
  spaceId: 'sp-1',
  slug: 'eng',
  name: 'Engineering',
  headRevision: 1,
  aclEpoch: 1,
  ownerAccountId: 'acc-me',
  watermarkEnabled: false,
  trashRetentionDays: 30,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'create', 'manage_acl'],
} as unknown as Space

const mdNode: SpaceNode = {
  nodeId: 'nd-doc',
  spaceId: 'sp-1',
  parentId: 'fld-1',
  ancestorIds: [],
  kind: 'file',
  name: 'Architecture.md',
  mimeType: 'text/markdown',
  previewKind: 'markdown',
  currentVersionNo: 3,
  sizeBytes: 120,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'create', 'manage_acl'],
} as unknown as SpaceNode

const codeNode: SpaceNode = {
  nodeId: 'nd-code',
  spaceId: 'sp-1',
  parentId: 'fld-1',
  ancestorIds: [],
  kind: 'file',
  name: 'server.ts',
  mimeType: 'text/typescript',
  previewKind: 'code',
  currentVersionNo: 2,
  sizeBytes: 64,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'create'],
} as unknown as SpaceNode

const binaryNode: SpaceNode = {
  nodeId: 'nd-pdf',
  spaceId: 'sp-1',
  parentId: '',
  ancestorIds: [],
  kind: 'file',
  name: 'Spec.pdf',
  mimeType: 'application/pdf',
  previewKind: 'pdf',
  currentVersionNo: 1,
  sizeBytes: 4096,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'manage_acl'],
} as unknown as SpaceNode

function seedPageBlocks(doc: Y.Doc, heading: string, body: string, frontmatter?: string) {
  doc.transact(() => {
    if (frontmatter) {
      doc.getMap('pageMeta').set('frontmatter', frontmatter)
    }
    const frag = doc.getXmlFragment('blocks')
    const h = new Y.XmlElement('heading')
    h.setAttribute('level', '1')
    const hText = new Y.XmlText()
    hText.insert(0, heading)
    h.insert(0, [hText])

    const p = new Y.XmlElement('paragraph')
    const pText = new Y.XmlText()
    pText.insert(0, body)
    p.insert(0, [pText])

    frag.insert(0, [h, p])
  })
}

function makeQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
}

describe('Workspace multi-modal CRDT migration & binary checkout lock decoupling', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
    providerInstances.length = 0
    wysiwygPropsHistory.length = 0
    markdownEditorPropsHistory.length = 0
    await i18n.changeLanguage('en')

    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.collabEnabled = true
    cfg.features.locksEnabled = true
    cfg.features.approvalsEnabled = true
    cfg.features.commentsEnabled = false
    useSiteConfigStore.setState({ config: cfg, loaded: true })

    useSessionStore.setState({
      profile: { accountId: 'acc-me', uid: 1, username: 'alice', nickname: 'Alice' },
    })
    useUserDirectoryStore.setState({
      usersById: {
        'acc-me': { accountId: 'acc-me', uid: 1, username: 'alice', nickname: 'Alice' },
        'acc-bob': { accountId: 'acc-bob', uid: 2, username: 'bob', nickname: 'Bob Lin' },
      },
      pendingIds: {},
    })
    useLocksStore.getState().reset()
    useUserSettingsStore.setState({ editorMode: 'wysiwyg', defaultViewMode: 'list' })
    vi.mocked(retentionAPI.getSpaceRetentionStatus).mockResolvedValue({
      spaceId: 'sp-1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    })
  })

  it('classifies collab modalities and serializes Y.XmlFragment("blocks") + Y.Map("pageMeta") without reading Y.Text("codemirror")', () => {
    expect(resolveCollabDocumentMode('Design.md', 'text/markdown')).toBe('page')
    expect(resolveCollabDocumentMode('Notes.kdoc', 'application/octet-stream')).toBe('page')
    expect(resolveCollabDocumentMode('README', 'text/markdown; charset=utf-8')).toBe('page')
    expect(resolveCollabDocumentMode('main.ts', 'text/typescript')).toBe('code')
    expect(resolveCollabDocumentMode('config.yaml', 'application/yaml')).toBe('code')
    expect(resolveCollabDocumentMode('data.csv', 'text/csv')).toBe('code')

    const doc = new Y.Doc()
    const fm = '---\ntitle: Cloud Doc\n---\n'
    seedPageBlocks(doc, 'Welcome', 'Hello world', fm)
    // Inject junk into Y.Text("codemirror") to prove page mode ignores it completely
    doc.getText('codemirror').insert(0, 'LEGACY_CODEMIRROR_TEXT')

    expect(readCollabPageFrontmatter(doc.getMap('pageMeta'))).toBe(fm)
    expect(serializeCollabPageDoc(doc.getXmlFragment('blocks'), doc.getMap('pageMeta'))).toBe(
      '---\ntitle: Cloud Doc\n---\n# Welcome\n\nHello world\n',
    )

    const pageProvider = {
      mode: 'page' as const,
      blocks: doc.getXmlFragment('blocks'),
      pageMeta: doc.getMap('pageMeta'),
      getCodeText: () => null,
      getStatus: () => ({
        status: 'connected' as const,
        synced: true,
        readOnly: false,
        revoked: false,
        mode: 'page' as const,
        docField: 'blocks' as const,
        aclEpoch: 1,
        error: null,
        followingClientId: null,
      }),
    }
    const extractedPage = extractCollabDocumentContent(pageProvider)
    expect(extractedPage).toBe('---\ntitle: Cloud Doc\n---\n# Welcome\n\nHello world\n')
    expect(extractedPage).not.toContain('LEGACY_CODEMIRROR_TEXT')

    const codeProvider = {
      ...pageProvider,
      mode: 'code' as const,
      getCodeText: () => doc.getText('codemirror'),
      getStatus: () => ({
        ...pageProvider.getStatus(),
        mode: 'code' as const,
        docField: 'codemirror' as const,
      }),
    }
    expect(extractCollabDocumentContent(codeProvider)).toBe('LEGACY_CODEMIRROR_TEXT')
    doc.destroy()
  })

  it('switches Markdown Cloud Docs into authoritative page mode (blocks + pageMeta), never loads yCollab, and preserves content on archive, approval, and exit', async () => {
    useUserSettingsStore.setState({ editorMode: 'markdown' })
    vi.mocked(nodesAPI.readNodeTextContent).mockResolvedValue({
      nodeId: mdNode.nodeId,
      name: mdNode.name,
      versionNo: 3,
      mimeType: 'text/markdown',
      previewKind: 'markdown',
      content: '# Initial Local Doc\n',
      sizeBytes: 20,
      canEdit: true,
      canDownload: true,
      watermarkEnabled: false,
    })
    vi.mocked(collabAPI.archiveCollab).mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: mdNode.nodeId,
      modality: 'page',
      versionNo: 4,
      revisionNo: 10,
      blobHash: 'a'.repeat(64),
      sizeBytes: 64,
    })

    const onNodeUpdated = vi.fn()
    render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-doc?mode=edit']}>
            <DocumentView
              space={mockSpace}
              node={mdNode}
              breadcrumbs={[]}
              onNodeUpdated={onNodeUpdated}
            />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    // Starts in source/markdown view due to user preference
    expect(await screen.findByTestId('mock-markdown-editor')).toBeVisible()

    // Enter Live Collaboration: Cloud Doc MUST switch to page mode (Y.XmlFragment("blocks") + Y.Map("pageMeta"))
    fireEvent.click(screen.getByTestId('editor-collab-toggle'))

    await waitFor(() => {
      expect(providerInstances).toHaveLength(1)
    })
    const provider = providerInstances[0]!
    expect(provider.mode).toBe('page')
    expect(provider.doc.share.has('codemirror')).toBe(false)

    // Waits for server-authoritative SyncStep1 -> SyncStep2 before mounting WysiwygMarkdownEditor
    expect(screen.getByTestId('collab-page-syncing')).toBeVisible()
    expect(screen.queryByTestId('mock-wysiwyg-editor')).not.toBeInTheDocument()

    // Simulate server SyncStep2 populating blocks + pageMeta (leaving ytext empty)
    const fm = '---\ntitle: Authoritative Cloud Doc\n---\n'
    act(() => {
      seedPageBlocks(provider.doc, 'Synced Heading', 'Synced body paragraph.', fm)
      provider.emitStatus({ status: 'connected', synced: true })
    })

    const wysiwyg = await screen.findByTestId('mock-wysiwyg-editor')
    expect(wysiwyg).toHaveAttribute('data-mode', 'page')
    expect(wysiwyg).toHaveAttribute('data-initial-value', fm)
    expect(provider.getText()).toBe('')

    // Submit approval in page mode proposes serialized blocks + pageMeta, NOT empty ytext
    fireEvent.click(screen.getByTestId('editor-submit-approval-btn'))
    const approvalModal = await screen.findByTestId('mock-approval-modal')
    expect(approvalModal.getAttribute('data-proposed-content')).toContain('# Synced Heading')
    expect(approvalModal.getAttribute('data-proposed-content')).toContain('title: Authoritative Cloud Doc')

    // Archive milestone keeps page content intact and updates node version without unmounting collab editor
    fireEvent.click(screen.getByTestId('collab-archive-btn'))
    await waitFor(() => {
      expect(collabAPI.archiveCollab).toHaveBeenCalledWith('sp-1', mdNode.nodeId, {
        changeNote: undefined,
      })
      expect(onNodeUpdated).toHaveBeenCalledWith(
        expect.objectContaining({ currentVersionNo: 4 }),
      )
    })
    expect(screen.getByTestId('mock-wysiwyg-editor')).toBeVisible()

    // Simulate Tiptap local edit + leaving live collab preserves the edited Cloud Doc Markdown
    fireEvent.click(screen.getByTestId('mock-wysiwyg-trigger-update'))
    fireEvent.click(screen.getByTestId('editor-collab-toggle'))

    const restoredSourceEditor = await screen.findByTestId('mock-markdown-editor')
    expect(restoredSourceEditor.getAttribute('data-initial-value')).toContain('# Updated From Tiptap')
    expect(restoredSourceEditor.getAttribute('data-initial-value')).toContain('title: Authoritative Cloud Doc')
    expect(provider.destroyed).toBe(true)
  })

  it('binds explicit code mode to Y.Text("codemirror") after SyncStep2 and keeps editor mounted across transient reconnects', async () => {
    vi.mocked(nodesAPI.readNodeTextContent).mockResolvedValue({
      nodeId: codeNode.nodeId,
      name: codeNode.name,
      versionNo: 2,
      mimeType: 'text/typescript',
      previewKind: 'code',
      content: 'export const version = 1\n',
      sizeBytes: 25,
      canEdit: true,
      canDownload: true,
      watermarkEnabled: false,
    })

    render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-code?mode=edit']}>
            <DocumentView
              space={mockSpace}
              node={codeNode}
              breadcrumbs={[]}
              onNodeUpdated={vi.fn()}
            />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('mock-markdown-editor')).toBeVisible()
    fireEvent.click(screen.getByTestId('editor-collab-toggle'))

    await waitFor(() => {
      expect(providerInstances).toHaveLength(1)
    })
    const provider = providerInstances[0]!
    expect(provider.mode).toBe('code')
    expect(screen.getByTestId('collab-code-syncing')).toBeVisible()

    // Server SyncStep2 hydrates Y.Text("codemirror")
    act(() => {
      provider.ytext.insert(0, 'export const version = 2\n')
      provider.emitStatus({ status: 'connected', synced: true })
    })

    const codeEditor = await screen.findByTestId('mock-markdown-editor')
    expect(codeEditor).toHaveAttribute('data-editor-mode', 'code')
    expect(codeEditor).toHaveAttribute('data-initial-value', 'export const version = 2\n')
    expect(codeEditor).toHaveAttribute('data-has-collab-provider', 'true')
    expect(codeEditor).toHaveAttribute('data-collab-mode', 'code')

    // Transient reconnect must NOT unmount the editor or swap provider identity
    act(() => {
      provider.emitStatus({ status: 'reconnecting', synced: false })
    })
    expect(screen.getByTestId('mock-markdown-editor')).toBeVisible()

    // Live ACL readOnly downgrade keeps the exact same collabProvider reference
    // (MarkdownCodeEditor applies readOnlyCompartment in-place without CM6 remount)
    act(() => {
      provider.emitStatus({ status: 'connected', synced: true, readOnly: true })
    })
    const latestProps = markdownEditorPropsHistory[markdownEditorPropsHistory.length - 1]
    expect(latestProps?.collabProvider).toBe(provider)
  })

  it('decouples CRDT room lifecycle from client-side checkout locks while preserving solo edit lock gating', async () => {
    const bobLock: NodeLock = {
      spaceId: 'sp-1',
      nodeId: mdNode.nodeId,
      holderId: 'acc-bob',
      kind: 'exclusive',
      reason: 'Offline review',
      acquiredAt: new Date().toISOString(),
      renewedAt: new Date().toISOString(),
      expiresAt: new Date(Date.now() + 30 * 60_000).toISOString(),
    }
    useLocksStore.getState().setNodeLock(bobLock)
    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: true, lock: bobLock })
    vi.mocked(nodesAPI.readNodeTextContent).mockResolvedValue({
      nodeId: mdNode.nodeId,
      name: mdNode.name,
      versionNo: 3,
      mimeType: 'text/markdown',
      previewKind: 'markdown',
      content: '# Locked Doc\n',
      sizeBytes: 13,
      canEdit: true,
      canDownload: true,
      watermarkEnabled: false,
    })

    // 1. Read view keeps exclusive checkout lock gating on solo Edit button
    const { unmount } = render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-doc']}>
            <DocumentView
              space={mockSpace}
              node={mdNode}
              breadcrumbs={[]}
              onNodeUpdated={vi.fn()}
            />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    const editBtn = await screen.findByTestId('doc-edit-btn')
    expect(editBtn).toBeDisabled()
    expect(screen.getByTestId('lock-badge-bar')).toBeVisible()
    unmount()

    // 2. Active CRDT room is NOT torn down when another user holds or acquires an exclusive lock;
    // domains/collab/engine remains authoritative for readOnly fencing.
    useLocksStore.getState().reset()
    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: false, lock: null })
    render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-doc?mode=edit']}>
            <DocumentView
              space={mockSpace}
              node={mdNode}
              breadcrumbs={[]}
              onNodeUpdated={vi.fn()}
            />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('mock-wysiwyg-editor')).toBeVisible()
    fireEvent.click(screen.getByTestId('editor-collab-toggle'))

    await waitFor(() => {
      expect(providerInstances).toHaveLength(1)
    })
    const provider = providerInstances[0]!
    act(() => {
      seedPageBlocks(provider.doc, 'Collab Title', 'Body')
      provider.emitStatus({ status: 'connected', synced: true })
    })
    expect(await screen.findByTestId('mock-wysiwyg-editor')).toBeVisible()

    // Exclusive lock arrives mid-session: LockBadgeBar appears, but KanriYjsProvider stays alive
    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: true, lock: bobLock })
    act(() => {
      useLocksStore.getState().setNodeLock(bobLock)
    })
    expect(await screen.findByTestId('lock-badge-bar')).toBeVisible()
    expect(provider.destroyed).toBe(false)
    expect(screen.getByTestId('editor-collab-toggle')).toBeVisible()
  })

  it('shows recoverable revoked state instead of spinning forever when collab session fails before initial sync', async () => {
    vi.mocked(nodesAPI.readNodeTextContent).mockResolvedValue({
      nodeId: mdNode.nodeId,
      name: mdNode.name,
      versionNo: 3,
      mimeType: 'text/markdown',
      previewKind: 'markdown',
      content: '# Fallback Doc\n',
      sizeBytes: 15,
      canEdit: true,
      canDownload: true,
      watermarkEnabled: false,
    })

    render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-doc?mode=edit']}>
            <DocumentView
              space={mockSpace}
              node={mdNode}
              breadcrumbs={[]}
              onNodeUpdated={vi.fn()}
            />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('mock-wysiwyg-editor')).toBeVisible()
    fireEvent.click(screen.getByTestId('editor-collab-toggle'))

    await waitFor(() => {
      expect(providerInstances).toHaveLength(1)
    })
    const provider = providerInstances[0]!
    act(() => {
      provider.emitStatus({
        status: 'disconnected',
        synced: false,
        readOnly: true,
        revoked: true,
        error: 'Access revoked',
      })
    })

    expect(await screen.findByTestId('collab-page-revoked')).toHaveTextContent('Access revoked')
    fireEvent.click(screen.getByTestId('collab-error-leave-btn'))
    expect(await screen.findByTestId('mock-wysiwyg-editor')).toHaveAttribute('data-mode', 'local')
    expect(provider.destroyed).toBe(true)
  })

  it('preserves binary checkout lock UI in FilePreviewView and space lock badges in FolderView', async () => {
    const pdfLock: NodeLock = {
      spaceId: 'sp-1',
      nodeId: binaryNode.nodeId,
      holderId: 'acc-bob',
      kind: 'exclusive',
      reason: 'Redlining PDF',
      acquiredAt: new Date().toISOString(),
      renewedAt: new Date().toISOString(),
      expiresAt: new Date(Date.now() + 30 * 60_000).toISOString(),
    }
    useLocksStore.getState().setNodeLock(pdfLock)
    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: true, lock: pdfLock })
    vi.mocked(locksAPI.listSpaceLocks).mockResolvedValue([pdfLock])
    vi.mocked(nodesAPI.createPreviewSession).mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: binaryNode.nodeId,
      versionNo: 1,
      mimeType: 'application/pdf',
      previewKind: 'pdf',
      streamUrl: '/api/v1/stream/pdf',
      canDownload: true,
      watermarkEnabled: false,
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
    } as never)

    const { unmount } = render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1/node/nd-pdf']}>
            <FilePreviewView space={mockSpace} node={binaryNode} breadcrumbs={[]} />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    expect(await screen.findByTestId('lock-badge-bar')).toBeVisible()
    expect(screen.getByTestId('lock-holder-name')).toHaveTextContent('Bob Lin')
    unmount()

    useTreeStore.setState({
      spaceId: 'sp-1',
      nodesById: { [binaryNode.nodeId]: binaryNode },
      childrenByParent: { [ROOT_KEY]: [binaryNode] },
      loadingParents: {},
      hasMoreByParent: {},
      pageByParent: {},
      expandedIds: [],
    })
    vi.mocked(nodesAPI.listTree).mockResolvedValue({
      items: [binaryNode],
      page: { page: 1, pageSize: 100, total: 1, hasMore: false },
    })

    render(
      <QueryClientProvider client={makeQueryClient()}>
        <TooltipProvider>
          <MemoryRouter initialEntries={['/s/sp-1']}>
            <FolderView space={mockSpace} folder={null} breadcrumbs={[]} />
          </MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    )

    const badge = await screen.findByTestId(`folder-node-lock-${binaryNode.nodeId}`)
    expect(badge).toBeVisible()
    expect(badge).toHaveTextContent('Bob Lin')
  })
})
