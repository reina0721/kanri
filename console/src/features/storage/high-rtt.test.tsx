import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import type { RedactedStoreSpec } from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { StoresPanel } from './stores-panel'

function makeStore(partial: Partial<RedactedStoreSpec> & { id: string }): RedactedStoreSpec {
  return {
    id: partial.id,
    kind: partial.kind ?? 'datastore',
    driver: partial.driver ?? 'postgres',
    label: partial.label ?? partial.id,
    config: {},
    health: partial.health ?? { state: 'ready', latencyMs: 5 },
    usedByRoles: partial.usedByRoles ?? [],
    locked: false,
  }
}

describe('StoresPanel high-RTT warning gating (P2-3)', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en')
  })
  afterEach(async () => {
    await cleanup()
  })

  it('does not show high-RTT warning for SQLite, non-datastore, or errored stores', async () => {
    const client = new QueryClient()
    const screen = await render(
      <QueryClientProvider client={client}>
        <StoresPanel
          drivers={[]}
          stores={[
            makeStore({ id: 'local-sqlite', kind: 'datastore', driver: 'sqlite', health: { state: 'ready', latencyMs: 120 } }),
            makeStore({ id: 'remote-s3', kind: 'blob', driver: 's3', health: { state: 'ready', latencyMs: 250 } }),
            makeStore({ id: 'broken-pg', kind: 'datastore', driver: 'postgres', health: { state: 'error', latencyMs: 5000 } }),
          ]}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByTestId('stores-high-rtt-banner').query()).toBeNull()
  })

  it('shows high-RTT warning for a ready remote postgres datastore exceeding 30ms', async () => {
    const client = new QueryClient()
    const screen = await render(
      <QueryClientProvider client={client}>
        <StoresPanel
          drivers={[]}
          stores={[
            makeStore({ id: 'remote-pg', kind: 'datastore', driver: 'postgres', health: { state: 'ready', latencyMs: 88 } }),
          ]}
        />
      </QueryClientProvider>,
    )
    await expect.element(screen.getByTestId('stores-high-rtt-banner')).toBeVisible()
  })
})
