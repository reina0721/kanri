import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import * as adminAPI from '@/lib/admin-api'
import { SidebarProvider } from '@/components/ui/sidebar'
import { useAuthStore } from '@/stores/auth-store'
import { DiagnosticsPage } from './index'

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminDiagnosticLogs: vi.fn(),
    listAdminDiagnosticCommands: vi.fn(),
    execAdminDiagnosticCommand: vi.fn(),
    generateAdminDiagnosticBundle: vi.fn(),
    setAdminDiagnosticLogLevel: vi.fn(),
  }
})

function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={qc}>
      <SidebarProvider>{ui}</SidebarProvider>
    </QueryClientProvider>,
  )
}

describe('DiagnosticsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: '',
      bearerExpiresAt: null,
    })

    vi.mocked(adminAPI.listAdminDiagnosticLogs).mockResolvedValue({
      latestSeq: 2,
      stats: {
        capacity: 3000,
        buffered: 2,
        totalCaptured: 2,
        dropped: 0,
        subscribers: 0,
        currentLevel: 'INFO',
        baseLevel: 'INFO',
      },
      items: [
        {
          seq: 1,
          time: '2026-12-21T10:00:00Z',
          level: 'INFO',
          category: 'lifecycle',
          message: 'kanri server ready',
        },
        {
          seq: 2,
          time: '2026-12-21T10:01:00Z',
          level: 'ERROR',
          category: 'application',
          correlationId: 'req-abc123456789',
          message: 'datastore connection timeout',
          attrs: { error: 'context deadline exceeded' },
        },
      ],
    })

    vi.mocked(adminAPI.listAdminDiagnosticCommands).mockResolvedValue({
      enabled: true,
      allowMutatingCommands: false,
      commands: [
        {
          name: 'health',
          usage: 'health',
          description: 'Run readiness probes',
          category: 'health',
          mutating: false,
        },
        {
          name: 'runtime-stats',
          usage: 'runtime-stats',
          description: 'Show Go runtime stats',
          category: 'runtime',
          mutating: false,
        },
      ],
    })

    vi.mocked(adminAPI.execAdminDiagnosticCommand).mockResolvedValue({
      command: 'runtime-stats',
      ok: true,
      output: 'Goroutines: 42\nHeapAlloc: 18 MiB',
      durationMs: 3,
      executedAt: '2026-12-21T10:02:00Z',
    })

    vi.mocked(adminAPI.generateAdminDiagnosticBundle).mockResolvedValue({
      generatedAt: '2026-12-21T10:03:00Z',
      format: 'markdown',
      markdown: '# Kanri Diagnostic Bundle\n\n- Goroutines: 42\n- ERROR: datastore connection timeout',
      snapshot: { runtime: { goroutines: 42 } },
    })
  })

  it('renders live log snapshot, executes allowlisted commands, and generates AI diagnostic bundle', async () => {
    const screen = await renderWithQuery(<DiagnosticsPage />)

    await expect.element(screen.getByText('datastore connection timeout')).toBeVisible()
    await expect.element(screen.getByText('kanri server ready')).toBeVisible()

    // Switch to Diagnostic Console tab and execute command
    const consoleTab = screen.getByRole('tab', { name: /console|终端|終端|コンソール|콘솔/i })
    await userEvent.click(consoleTab)

    const input = screen.getByTestId('diagnostics-console-input')
    await userEvent.fill(input, 'runtime-stats')
    await userEvent.keyboard('{Enter}')

    await expect.element(screen.getByText(/Goroutines: 42/)).toBeVisible()
    expect(adminAPI.execAdminDiagnosticCommand).toHaveBeenCalledWith('runtime-stats', undefined)

    // Switch to AI Bundle tab and generate bundle
    const bundleTab = screen.getByRole('tab', { name: /bundle|诊断包|診斷包|バンドル|번들/i })
    await userEvent.click(bundleTab)

    const genBtn = screen.getByRole('button', { name: /generate|生成|作成|생성/i })
    await userEvent.click(genBtn)

    await expect.element(screen.getByTestId('diagnostics-bundle-preview')).toBeVisible()
    await expect.element(screen.getByText(/Kanri Diagnostic Bundle/)).toBeVisible()
  })
})
