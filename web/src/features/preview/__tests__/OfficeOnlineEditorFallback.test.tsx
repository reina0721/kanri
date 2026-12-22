import { ExternalOfficeEditorFrame } from '@/features/preview/ExternalOfficeEditorFrame'
import { FilePreviewView } from '@/features/workspace/FilePreviewView'
import * as nodesAPI from '@/lib/api/nodes'
import * as officeEditAPI from '@/lib/api/officeEdit'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { Space, SpaceNode } from '@/lib/api/types'
import '@/lib/i18n'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@silurus/ooxml/docx', () => ({
  DocxScrollViewer: class {
    pageCount = 1
    load = vi.fn().mockResolvedValue(undefined)
    getScale = () => 1
    zoomIn = vi.fn()
    zoomOut = vi.fn()
    fitWidth = vi.fn()
    scrollToPage = vi.fn()
    setShowTrackedChanges = vi.fn().mockResolvedValue(undefined)
    findText = vi.fn().mockResolvedValue([])
    findNext = vi.fn().mockResolvedValue(undefined)
    findPrev = vi.fn().mockResolvedValue(undefined)
    clearFind = vi.fn()
    destroy = vi.fn()
  },
}))

vi.mock('@/lib/api/links', () => ({
  listNodeBacklinks: vi.fn().mockResolvedValue([]),
}))
vi.mock('@/lib/api/comments', () => ({
  listNodeComments: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))
vi.mock('@/lib/api/recent', () => ({
  recordMyRecent: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('@/features/retention/useSpaceRetentionStatus', () => ({
  useSpaceRetentionStatus: () => ({
    status: {
      spaceId: 'sp-1',
      hasLegalHold: false,
      hasWorm: false,
      holds: [],
      wormPolicies: [],
    },
    isImmutableEditProtected: false,
    isDeleteProtected: false,
  }),
}))

const mockSpace: Space = {
  spaceId: 'sp-1',
  slug: 'docs',
  name: 'Docs',
  headRevision: 1,
  aclEpoch: 1,
  trashRetentionDays: 30,
  watermarkEnabled: false,
  ownerAccountId: 'u-1',
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit'],
}

const mockNode: SpaceNode = {
  nodeId: 'n-1',
  spaceId: 'sp-1',
  ancestorIds: [],
  name: 'Architecture.docx',
  kind: 'file',
  currentVersionNo: 3,
  sizeBytes: 2048,
  mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  previewKind: 'office',
  tags: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit'],
}

describe('Office Online Editor & Automatic Read-Only Fallback Loop', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.preview.enabled = true
    cfg.preview.officeClientPrefer = true
    cfg.preview.officeServerRenderEnabled = false
    cfg.officeEditor = {
      enabled: true,
      editableFormats: ['docx', 'xlsx', 'pptx'],
      maxFileSizeMb: 50,
    }
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(new Uint8Array([80, 75, 3, 4]), {
          status: 200,
          headers: {
            'Content-Type':
              'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
          },
        }),
      ),
    )
    vi.spyOn(nodesAPI, 'createPreviewSession').mockResolvedValue({
      nodeId: 'n-1',
      versionNo: 3,
      filename: 'Architecture.docx',
      mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      previewKind: 'office',
      sizeBytes: 2048,
      streamUrl: '/api/v1/blobs/stream?token=1',
      rawStreamUrl: '/api/v1/blobs/raw?token=1',
      expiresAt: '2026-12-31T00:00:00Z',
      watermarkEnabled: false,
      canDownload: true,
    })
  })

  afterEach(() => {
    delete window.DocsAPI
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('Degrades smoothly to browser read-only preview when external editor is offline/circuit_open, then recovers into active editor on retry', async () => {
    const destroyEditor = vi.fn()
    const docEditorCtor = vi.fn().mockImplementation(function () {
      return { destroyEditor }
    })
    window.DocsAPI = { DocEditor: docEditorCtor }

    const createSessionSpy = vi
      .spyOn(officeEditAPI, 'createOfficeEditSession')
      .mockResolvedValueOnce({
        mode: 'readonly_fallback',
        fallbackReason: 'circuit_open',
        retryable: true,
      })
      .mockResolvedValueOnce({
        mode: 'edit',
        sessionId: 'sess-recovered',
        providerId: 'onlyoffice',
        scriptUrl: 'https://office.example.com/web-apps/apps/api/documents/api.js',
        documentKey: 'kanri_n1_v3_abc',
        editorConfig: { documentType: 'word', token: 'signed-jwt' },
        lockAcquired: true,
        lockKind: 'exclusive',
      })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/s/sp-1/node/n-1']}>
          <FilePreviewView space={mockSpace} node={mockNode} breadcrumbs={[]} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    // Initial render opens pure-frontend read-only WordCanvasViewer
    expect(await screen.findByTestId('word-canvas-viewer')).toBeVisible()
    const editBtn = await screen.findByTestId('office-edit-online-btn')

    // Click Edit Online while OnlyOffice circuit is open -> stays in read-only preview + displays fallback banner
    fireEvent.click(editBtn)
    expect(await screen.findByTestId('office-edit-fallback-banner')).toBeVisible()
    expect(screen.getByTestId('word-canvas-viewer')).toBeVisible()
    expect(screen.queryByTestId('external-office-editor-frame')).toBeNull()

    // External editor recovers -> clicking Retry Connection seamlessly opens ExternalOfficeEditorFrame
    fireEvent.click(screen.getByTestId('office-edit-retry-btn'))
    expect(await screen.findByTestId('external-office-editor-frame')).toBeVisible()
    await waitFor(() => {
      expect(docEditorCtor).toHaveBeenCalledTimes(1)
    })
    expect(createSessionSpy).toHaveBeenCalledTimes(2)

    // Exit editor cleanly destroys DocsAPI instance and returns to read-only viewer
    fireEvent.click(screen.getByTestId('office-editor-exit-btn'))
    expect(await screen.findByTestId('word-canvas-viewer')).toBeVisible()
    expect(destroyEditor).toHaveBeenCalledTimes(1)
  })

  it('ExternalOfficeEditorFrame triggers automatic read-only fallback when editor runtime reports an error', async () => {
    const onFallback = vi.fn()
    let capturedOnError: ((evt?: { data?: { errorDescription?: string } }) => void) | undefined
    window.DocsAPI = {
      DocEditor: vi.fn().mockImplementation(function (_id: string, cfg: Record<string, unknown>) {
        const events = cfg.events as { onError?: typeof capturedOnError } | undefined
        capturedOnError = events?.onError
        return { destroyEditor: vi.fn() }
      }),
    }

    render(
      <ExternalOfficeEditorFrame
        filename="Spec.docx"
        providerId="onlyoffice"
        scriptUrl="https://office.example.com/web-apps/apps/api/documents/api.js"
        editorConfig={{ documentType: 'word' }}
        onExit={vi.fn()}
        onFallbackToReadOnly={onFallback}
      />,
    )

    await waitFor(() => {
      expect(capturedOnError).toBeDefined()
    })
    capturedOnError?.({ data: { errorDescription: 'Connection lost' } })
    expect(onFallback).toHaveBeenCalledWith('editor_runtime_error', 'Connection lost')
  })
})
