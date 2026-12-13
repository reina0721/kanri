import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as aiAPI from '@/lib/api/ai'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { AiAssistantDrawer } from './AiAssistantDrawer'

vi.mock('@/lib/api/ai', () => ({
  aiAskRag: vi.fn(),
  aiHybridSearch: vi.fn(),
  getMyAiUsage: vi.fn(),
}))

describe('AiAssistantDrawer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useSiteConfigStore.setState((s) => ({
      config: {
        ...s.config,
        ai: {
          enabled: true,
          semanticSearchEnabled: true,
          ragEnabled: true,
          editorAssistEnabled: true,
        },
      },
    }))
    vi.mocked(aiAPI.getMyAiUsage).mockResolvedValue({
      day: '2026-12-12',
      promptTokens: 200,
      completionTokens: 100,
      totalTokens: 300,
      requests: 1,
      dailyQuota: 10000,
    })
    vi.mocked(aiAPI.aiAskRag).mockResolvedValue({
      answer: 'Use SCIM 2.0 for automated offboarding [1].',
      citations: [
        {
          index: 1,
          spaceId: 'sp-sec',
          nodeId: 'node-scim',
          title: 'SCIM Guide.md',
          snippet: 'SCIM 2.0 triggers immediate offboarding',
          score: 0.92,
        },
      ],
      promptTokens: 120,
      completionTokens: 40,
      model: 'qwen2.5:7b',
    })
    vi.mocked(aiAPI.aiHybridSearch).mockResolvedValue([
      {
        spaceId: 'sp-sec',
        nodeId: 'node-dlp',
        title: 'DLP Policy.md',
        snippet: 'Content DLP inspects uploads',
        score: 0.88,
      },
    ])
  })

  it('asks RAG question with citations and runs hybrid semantic search', async () => {
    const user = userEvent.setup()
    render(
      <MemoryRouter>
        <AiAssistantDrawer open spaceId="sp-sec" onClose={() => {}} />
      </MemoryRouter>,
    )

    await user.type(screen.getByTestId('ai-ask-input'), 'How does offboarding work?')
    await user.click(screen.getByTestId('ai-ask-submit'))

    await waitFor(() => {
      expect(screen.getByTestId('ai-rag-answer')).toBeInTheDocument()
      expect(screen.getByTestId('ai-citation-node-scim')).toBeInTheDocument()
    })

    await user.click(screen.getByTestId('ai-tab-search'))
    await user.type(screen.getByTestId('ai-search-input'), 'DLP')
    await user.click(screen.getByTestId('ai-search-submit'))

    await waitFor(() => {
      expect(screen.getByTestId('ai-search-hit-node-dlp')).toBeInTheDocument()
    })
  })
})
