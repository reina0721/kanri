import { WatermarkShield } from '@/components/WatermarkShield'
import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { insertHeadingAtStart } from '@/features/editor/editorCommands'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import * as authAPI from '@/lib/api/auth'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import { clearLocalDraft, loadLocalDraft, saveLocalDraft } from '@/lib/draftStorage'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('Stage E.3 Web reliability & UX fixes', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
  })

  it('populates flatPages in tree store for wikilink completion (ISS-026)', () => {
    useTreeStore.getState().reset()
    useTreeStore.getState().setSpace('sp-1')
    useTreeStore.getState().upsertNode({
      nodeId: 'fld-1',
      spaceId: 'sp-1',
      ancestorIds: [],
      name: 'Docs',
      kind: 'folder',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse'],
    })
    useTreeStore.getState().upsertNode({
      nodeId: 'nd-1',
      spaceId: 'sp-1',
      parentId: 'fld-1',
      ancestorIds: ['fld-1'],
      name: 'Architecture.md',
      kind: 'file',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse'],
    })

    const flat = useTreeStore.getState().flatPages
    expect(flat.find((p) => p.id === 'nd-1')).toMatchObject({
      title: 'Architecture.md',
      breadcrumb: 'Docs / Architecture.md',
    })
  })

  it('replaces and toggles heading markers cleanly with insertHeadingAtStart (ISS-026)', () => {
    const parent = document.createElement('div')
    const view = new EditorView({
      state: EditorState.create({
        doc: 'Hello world',
        selection: { anchor: 5 },
      }),
      parent,
    })

    insertHeadingAtStart(view, 2)
    expect(view.state.doc.toString()).toBe('## Hello world')
    expect(view.state.selection.main.anchor).toBe(8)

    insertHeadingAtStart(view, 3)
    expect(view.state.doc.toString()).toBe('### Hello world')
    expect(view.state.selection.main.anchor).toBe(9)

    insertHeadingAtStart(view, 3)
    expect(view.state.doc.toString()).toBe('Hello world')
    expect(view.state.selection.main.anchor).toBe(5)
    view.destroy()
  })

  it('persists, recovers, and clears local drafts (ISS-026)', async () => {
    await clearLocalDraft('sp-1', 'nd-draft')
    await saveLocalDraft('sp-1', 'nd-draft', 3, '# Unsaved')
    const loaded = await loadLocalDraft('sp-1', 'nd-draft')
    expect(loaded?.content).toBe('# Unsaved')
    expect(loaded?.baseVersionNo).toBe(3)
    await clearLocalDraft('sp-1', 'nd-draft')
    expect(await loadLocalDraft('sp-1', 'nd-draft')).toBeNull()
  })

  it('skips remote theme PATCH when unauthenticated (ISS-025)', () => {
    const patchSpy = vi.spyOn(authAPI, 'patchMySettings').mockResolvedValue({
      locale: 'en',
      timezone: 'UTC',
      themeType: 'dark',
      reducedMotion: false,
      defaultViewMode: 'list',
      editorMode: 'split',
    })
    useSessionStore.setState({ profile: null })
    useDesignModeStore.getState().setMode('dark', true)
    expect(patchSpy).not.toHaveBeenCalled()
  })

  it('sets data-print-protected only when disableDownload is true (ISS-027)', () => {
    const { rerender } = render(
      <WatermarkShield enabled watermarkText="Alice" disableDownload={false}>
        <div>Printable Watermarked Doc</div>
      </WatermarkShield>,
    )
    expect(screen.getByTestId('watermark-shield')).toHaveAttribute('data-print-protected', 'false')

    rerender(
      <WatermarkShield enabled watermarkText="Alice" disableDownload={true}>
        <div>Protected Doc</div>
      </WatermarkShield>,
    )
    expect(screen.getByTestId('watermark-shield')).toHaveAttribute('data-print-protected', 'true')
  })

  it('renders highlighted search snippets safely with <mark> elements (ISS-021)', () => {
    const { container } = render(
      <SearchSnippet snippet="Kanri <mark>storage</mark> engine overview" query="storage" />,
    )
    const mark = container.querySelector('mark')
    expect(mark?.textContent).toBe('storage')
  })
})
