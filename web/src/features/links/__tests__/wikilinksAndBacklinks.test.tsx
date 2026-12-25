import {
  buildSuggestionMarkdownOptions,
  buildSuggestionWikiOptions,
} from '@/features/editor/internalLinkCompletion'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import type { PageNode } from '@/lib/api/pages'
import type { LinkSuggestion, NodeLink } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { buildWikiTitleIndex, preprocessWikilinks } from '@/lib/preprocessWikilinks'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('Wikilinks preprocessing, suggestions, and Backlinks panel', () => {
  beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
  })

  it('resolves wikilinks via backend outgoingLinks, .md stem index, anchors, and preserves code spans', () => {
    const byId: Record<string, PageNode> = {
      n1: { id: 'n1', title: 'Runbook.md', slug: 'Runbook.md', path: 's/sp1/node/n1', kind: 'file' },
    }
    const index = buildWikiTitleIndex(byId)
    const outgoing: NodeLink[] = [
      {
        linkId: 'l1',
        spaceId: 'sp1',
        sourceNodeId: 'n0',
        targetSpaceId: 'sp2',
        targetNodeId: 'n99',
        targetNodeName: 'Architecture.md',
        linkKind: 'wikilink',
        rawTarget: 'Architecture',
        broken: false,
        updatedAt: '2026-12-11T00:00:00Z',
      },
    ]

    const md =
      'See [[Architecture#Auth|Auth Spec]], [[Runbook]], `[[Runbook]]`, and [[Missing Page]].'
    const out = preprocessWikilinks(md, (title) => index.get(title.toLowerCase()) ?? [], outgoing)

    expect(out).toContain('[Auth Spec](/s/sp2/node/n99#Auth)')
    expect(out).toContain('[Runbook](/s/sp1/node/n1)')
    expect(out).toContain('`[[Runbook]]`')
    expect(out).toContain('[Missing Page](wikilink-notfound:Missing%20Page)')
  })

  it('renders unresolved wikilinks as click-to-create buttons in MarkdownPreview', () => {
    const onCreate = vi.fn()
    render(
      <MemoryRouter>
        <MarkdownPreview
          content="Check [[New Onboarding Guide]] for details."
          onCreateMissingPage={onCreate}
        />
      </MemoryRouter>,
    )

    const missingBtn = screen.getByTestId('wikilink-missing-New Onboarding Guide')
    fireEvent.click(missingBtn)
    expect(onCreate).toHaveBeenCalledWith('New Onboarding Guide')
  })

  it('builds kanri-node:// options for markdown links and distinguishes cross-space wikilink completions', () => {
    const suggestions: LinkSuggestion[] = [
      {
        spaceId: 'sp1',
        spaceName: 'Core',
        nodeId: 'n1',
        name: 'Guide.md',
        path: '/docs/Guide.md',
        kind: 'file',
      },
      {
        spaceId: 'sp2',
        spaceName: 'Infra',
        nodeId: 'n2',
        name: 'Deploy.md',
        path: '/Deploy.md',
        kind: 'file',
      },
    ]

    const mdOpts = buildSuggestionMarkdownOptions(suggestions)
    expect(mdOpts[0]?.apply).toBe('kanri-node://sp1/n1')
    expect(mdOpts[1]?.apply).toBe('kanri-node://sp2/n2')

    const wikiOpts = buildSuggestionWikiOptions(suggestions, 'sp1')
    expect(wikiOpts).toHaveLength(2)
    expect(wikiOpts[0]?.label).toBe('Guide')
    expect(wikiOpts[1]?.detail).toBe('Infra')
  })

  it('renders citing backlinks and broken outgoing links with create action', () => {
    const onCreate = vi.fn()
    const backlinks: NodeLink[] = [
      {
        linkId: 'b1',
        spaceId: 'sp1',
        sourceNodeId: 'src-1',
        sourceNodeName: 'Overview.md',
        sourcePath: '/Overview.md',
        linkKind: 'wikilink',
        rawTarget: 'Current',
        broken: false,
        updatedAt: '2026-12-11T00:00:00Z',
      },
    ]
    const outgoings: NodeLink[] = [
      {
        linkId: 'o1',
        spaceId: 'sp1',
        sourceNodeId: 'cur',
        linkKind: 'wikilink',
        rawTarget: 'TODO Doc',
        broken: true,
        updatedAt: '2026-12-11T00:00:00Z',
      },
    ]

    render(
      <MemoryRouter>
        <BacklinksPanel
          standalone
          currentSpaceId="sp1"
          backlinks={backlinks}
          outgoingLinks={outgoings}
          onCreateMissingPage={onCreate}
        />
      </MemoryRouter>,
    )

    expect(screen.getByTestId('backlink-item-src-1')).toHaveTextContent('Overview.md')
    expect(screen.getByText('TODO Doc')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    expect(onCreate).toHaveBeenCalledWith('TODO Doc')
  })
})
