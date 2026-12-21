import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { AiConsolePage } from './index'

const mockGetRC = vi.fn()
const mockPutRC = vi.fn()
const mockGetStatus = vi.fn()
const mockProbe = vi.fn()
const mockReindex = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRC(...args),
    putRuntimeConfigNamespace: (...args: unknown[]) => mockPutRC(...args),
    getAdminAIStatus: () => mockGetStatus(),
    probeAdminAIProviders: () => mockProbe(),
    triggerAdminAIReindex: (...args: unknown[]) => mockReindex(...args),
  }
})

function renderAiPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <AiConsolePage />
    </QueryClientProvider>,
  )
}

describe('AiConsolePage', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['admin.ai.read', 'admin.ai.write', 'admin.runtimeconfig.write'],
    })
    mockGetRC.mockResolvedValue({
      namespace: 'ai.assistant',
      version: 1,
      values: {
        enabled: true,
        chatProvider: 'ollama',
        chatModel: 'qwen2.5:7b',
        embeddingProvider: 'local_hash',
        vectorBackend: 'embedded_hnsw',
        redactPiiBeforeLlm: true,
        dailyTokenQuotaPerUser: 50000,
      },
      defaults: {},
      schema: { namespace: 'ai.assistant', owner: 'domains.ai', fields: [] },
    })
    mockPutRC.mockResolvedValue({
      namespace: 'ai.assistant',
      version: 2,
      values: { enabled: true },
      defaults: {},
      schema: { namespace: 'ai.assistant', owner: 'domains.ai', fields: [] },
    })
    mockGetStatus.mockResolvedValue({
      enabled: true,
      chatProvider: 'ollama',
      chatModel: 'qwen2.5:7b',
      embeddingProvider: 'local_hash',
      embeddingModel: 'local',
      vectorBackend: 'embedded_hnsw',
      redactPiiBeforeLlm: true,
      dailyTokenQuotaPerUser: 50000,
      stats: { totalChunks: 42, indexedDocuments: 12, indexedSpaces: 3 },
      todayUsage: [
        {
          accountId: 'acc-1',
          day: '2026-12-12',
          promptTokens: 300,
          completionTokens: 150,
          totalTokens: 450,
          requests: 2,
        },
      ],
    } satisfies AdminAPI.AdminAIStatus)
    mockProbe.mockResolvedValue({
      chatOk: true,
      embeddingOk: true,
      vectorOk: true,
      latencyMs: 25,
    })
    mockReindex.mockResolvedValue({ queued: true, jobId: 'job-reindex-1' })
  })

  it('renders KPI stats, probes AI providers, saves runtime config, and triggers reindex', async () => {
    const screen = await renderAiPage()
    await expect.element(screen.getByTestId('ai-console-page')).toBeVisible()

    await userEvent.click(screen.getByTestId('ai-probe-btn'))
    expect(mockProbe).toHaveBeenCalled()
    await expect.element(screen.getByTestId('ai-probe-result')).toBeVisible()

    await userEvent.click(screen.getByTestId('ai-save-config-btn'))
    expect(mockPutRC).toHaveBeenCalledWith(
      'ai.assistant',
      expect.objectContaining({ chatProvider: 'ollama' }),
      expect.any(String),
    )

    await userEvent.click(screen.getByTestId('ai-reindex-btn'))
    await userEvent.click(screen.getByRole('button', { name: 'Trigger Reindex' }).last())
    expect(mockReindex).toHaveBeenCalled()
  })
})
