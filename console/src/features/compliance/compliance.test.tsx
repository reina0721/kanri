import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { CompliancePage } from './index'

const mockAdminListSpacesPaged = vi.fn()
const mockListLegalHolds = vi.fn()
const mockCreateLegalHold = vi.fn()
const mockReleaseLegalHold = vi.fn()
const mockListWORMPolicies = vi.fn()
const mockCreateWORMPolicy = vi.fn()
const mockDeleteWORMPolicy = vi.fn()
const mockListAdminSensitivityLabels = vi.fn()
const mockGetCompliancePosture = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    adminListSpacesPaged: (...args: unknown[]) => mockAdminListSpacesPaged(...args),
    listLegalHolds: (...args: unknown[]) => mockListLegalHolds(...args),
    createLegalHold: (...args: unknown[]) => mockCreateLegalHold(...args),
    releaseLegalHold: (...args: unknown[]) => mockReleaseLegalHold(...args),
    listWORMPolicies: (...args: unknown[]) => mockListWORMPolicies(...args),
    createWORMPolicy: (...args: unknown[]) => mockCreateWORMPolicy(...args),
    deleteWORMPolicy: (...args: unknown[]) => mockDeleteWORMPolicy(...args),
    listAdminSensitivityLabels: (...args: unknown[]) => mockListAdminSensitivityLabels(...args),
    getCompliancePosture: (...args: unknown[]) => mockGetCompliancePosture(...args),
  }
})

function renderCompliance() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <CompliancePage />
    </QueryClientProvider>,
  )
}

describe('CompliancePage Legal Holds & WORM Policies', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: 'retention-elevated-token',
      bearerExpiresAt: null,
    })

    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-fin',
          slug: 'finance',
          name: 'Finance Vault',
          headRevision: 1,
          aclEpoch: 1,
          trashRetentionDays: 30,
          watermarkEnabled: false,
          ownerAccountId: 'acc-1',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
          effectiveCapabilities: [],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListAdminSensitivityLabels.mockResolvedValue({ enabled: true, items: [] })
    mockGetCompliancePosture.mockResolvedValue({
      generatedAt: '2026-12-11T00:00:00Z',
      sections: [],
      summary: {},
    })

    mockListLegalHolds.mockResolvedValue({
      items: [
        {
          holdId: 'hold-1',
          caseNumber: 'CASE-2026-88',
          name: 'Q4 Audit Preservation',
          reason: 'External financial review',
          scopeType: 'space',
          spaceId: 'sp-fin',
          targetId: 'sp-fin',
          status: 'active',
          createdAt: '2026-12-10T00:00:00Z',
        } satisfies AdminAPI.LegalHold,
      ],
      total: 1,
      page: 1,
      pageSize: 100,
    })

    mockListWORMPolicies.mockResolvedValue({
      items: [
        {
          policyId: 'worm-comp-1',
          name: 'SEC 7-Year Lock',
          scopeType: 'space',
          spaceId: 'sp-fin',
          targetId: 'sp-fin',
          retentionDays: 2555,
          mode: 'compliance',
          immutableEdits: true,
          enabled: true,
          effectiveFrom: '2026-12-01T00:00:00Z',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        } satisfies AdminAPI.WORMPolicy,
        {
          policyId: 'worm-gov-2',
          name: 'Draft Governance Policy',
          scopeType: 'space',
          spaceId: 'sp-fin',
          targetId: 'sp-fin',
          retentionDays: 90,
          mode: 'governance',
          immutableEdits: false,
          enabled: true,
          effectiveFrom: '2026-12-05T00:00:00Z',
          createdAt: '2026-12-05T00:00:00Z',
          updatedAt: '2026-12-05T00:00:00Z',
        } satisfies AdminAPI.WORMPolicy,
      ],
      total: 2,
      page: 1,
      pageSize: 100,
    })
  })

  it('creates and releases legal holds and enforces compliance-mode warnings/guards on WORM policies', async () => {
    mockCreateLegalHold.mockResolvedValue({
      holdId: 'hold-2',
      name: 'Litigation Hold B',
      scopeType: 'space',
      spaceId: 'sp-fin',
      targetId: 'sp-fin',
      status: 'active',
      createdAt: '2026-12-11T00:00:00Z',
    })
    mockReleaseLegalHold.mockResolvedValue({
      holdId: 'hold-1',
      name: 'Q4 Audit Preservation',
      scopeType: 'space',
      targetId: 'sp-fin',
      status: 'released',
      releaseReason: 'Audit closed',
      createdAt: '2026-12-10T00:00:00Z',
      releasedAt: '2026-12-11T12:00:00Z',
    })
    mockCreateWORMPolicy.mockResolvedValue({
      policyId: 'worm-3',
      name: 'Board Minutes Lock',
      scopeType: 'space',
      spaceId: 'sp-fin',
      targetId: 'sp-fin',
      retentionDays: 365,
      mode: 'compliance',
      immutableEdits: false,
      enabled: true,
      effectiveFrom: '2026-12-11T00:00:00Z',
      createdAt: '2026-12-11T00:00:00Z',
      updatedAt: '2026-12-11T00:00:00Z',
    })

    const screen = await renderCompliance()
    await expect.element(screen.getByTestId('legal-hold-row-hold-1')).toBeVisible()

    // Release existing hold with reason
    await userEvent.click(screen.getByTestId('hold-release-btn-hold-1'))
    await userEvent.fill(screen.getByTestId('hold-release-reason'), 'Audit closed')
    await userEvent.click(screen.getByTestId('hold-release-submit'))
    expect(mockReleaseLegalHold).toHaveBeenCalledWith(
      'retention-elevated-token',
      'hold-1',
      'Audit closed',
    )

    // Create new legal hold
    await userEvent.click(screen.getByTestId('holds-create-btn'))
    await userEvent.fill(screen.getByTestId('hold-form-name'), 'Litigation Hold B')
    await userEvent.fill(screen.getByTestId('hold-form-case'), 'LIT-2026-02')
    await userEvent.click(screen.getByTestId('hold-form-submit'))
    expect(mockCreateLegalHold).toHaveBeenCalledWith(
      'retention-elevated-token',
      expect.objectContaining({
        name: 'Litigation Hold B',
        caseNumber: 'LIT-2026-02',
        scopeType: 'space',
        spaceId: 'sp-fin',
        targetId: 'sp-fin',
      }),
    )

    // Switch to WORM Policies tab
    await userEvent.click(screen.getByTestId('compliance-tab-worm'))
    await expect.element(screen.getByTestId('worm-policy-row-worm-comp-1')).toBeVisible()
    // Compliance-mode delete button is disabled; governance-mode is enabled
    await expect.element(screen.getByTestId('worm-delete-btn-worm-comp-1')).toBeDisabled()
    await expect.element(screen.getByTestId('worm-delete-btn-worm-gov-2')).toBeEnabled()

    // Create compliance-mode WORM policy and verify warning banner renders
    await userEvent.click(screen.getByTestId('worm-create-btn'))
    await userEvent.fill(screen.getByTestId('worm-form-name'), 'Board Minutes Lock')
    await userEvent.selectOptions(screen.getByTestId('worm-form-mode'), 'compliance')
    await expect.element(screen.getByTestId('worm-compliance-warning')).toBeVisible()
    await userEvent.click(screen.getByTestId('worm-form-submit'))
    expect(mockCreateWORMPolicy).toHaveBeenCalledWith(
      'retention-elevated-token',
      expect.objectContaining({
        name: 'Board Minutes Lock',
        mode: 'compliance',
        spaceId: 'sp-fin',
      }),
    )
  })
})
