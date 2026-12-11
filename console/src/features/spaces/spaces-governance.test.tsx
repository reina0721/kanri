import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { SpacesPage } from './index'

const mockAdminListSpacesPaged = vi.fn()
const mockCreateSpace = vi.fn()
const mockListSpaceBlueprints = vi.fn()
const mockCreateSpaceBlueprint = vi.fn()
const mockListGlobalDocTemplates = vi.fn()
const mockCreateGlobalDocTemplate = vi.fn()
const mockGetSpacePropertySchema = vi.fn()
const mockPutSpacePropertySchema = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    adminListSpacesPaged: (...args: unknown[]) => mockAdminListSpacesPaged(...args),
    listTeamsPaged: async () => ({ items: [], page: { page: 1, pageSize: 20, total: 0, hasMore: false } }),
    listAdminSensitivityLabels: async () => ({ enabled: true, items: [] }),
    listAdminUsers: async () => ({ items: [] }),
    previewSpaceWatermark: async () => ({
      defaultTemplate: '{userName}',
      variables: ['{userName}'],
      text: 'Admin',
    }),
    createSpace: (...args: unknown[]) => mockCreateSpace(...args),
    listSpaceBlueprints: () => mockListSpaceBlueprints(),
    createSpaceBlueprint: (...args: unknown[]) => mockCreateSpaceBlueprint(...args),
    listGlobalDocTemplates: () => mockListGlobalDocTemplates(),
    createGlobalDocTemplate: (...args: unknown[]) => mockCreateGlobalDocTemplate(...args),
    getSpacePropertySchema: (...args: unknown[]) => mockGetSpacePropertySchema(...args),
    putSpacePropertySchema: (...args: unknown[]) => mockPutSpacePropertySchema(...args),
  }
})

function renderSpaces() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <SpacesPage />
    </QueryClientProvider>,
  )
}

describe('SpacesPage Blueprints, Global Templates & Property Schema', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-1',
          slug: 'handbook',
          name: 'Company Handbook',
          headRevision: 3,
          aclEpoch: 1,
          trashRetentionDays: 30,
          watermarkEnabled: true,
          watermarkOnDownload: true,
          ownerAccountId: 'acc-1',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
          effectiveCapabilities: [],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListSpaceBlueprints.mockResolvedValue([
      {
        blueprintId: 'bp-eng',
        name: 'Engineering Starter',
        description: 'Docs + runbooks',
        defaultTrashRetentionDays: 60,
        defaultQuotaBytes: 0,
        defaultWatermarkEnabled: true,
        defaultWatermarkOnDownload: true,
        folders: ['docs', 'runbooks'],
        seedDocs: [],
        propertyFields: [],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      } satisfies AdminAPI.SpaceBlueprint,
    ])
    mockListGlobalDocTemplates.mockResolvedValue([
      {
        templateId: 'tpl-rfc',
        scope: 'global',
        name: 'RFC Proposal',
        category: 'Architecture',
        defaultFilename: '{{title}}.md',
        content: '# {{title}}\n',
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      } satisfies AdminAPI.GlobalDocTemplate,
    ])
    mockGetSpacePropertySchema.mockResolvedValue({
      spaceId: 'sp-1',
      fields: [],
    } satisfies AdminAPI.SpacePropertySchema)
  })

  it('creates space from blueprint with download watermark, saves property schema, and creates blueprints & templates', async () => {
    mockCreateSpace.mockResolvedValue({ spaceId: 'sp-2', slug: 'platform', name: 'Platform' })
    mockPutSpacePropertySchema.mockResolvedValue({
      spaceId: 'sp-1',
      fields: [{ key: 'tier', label: 'Service Tier', type: 'select', required: false, options: ['p0', 'p1'] }],
    })
    mockCreateSpaceBlueprint.mockResolvedValue({ blueprintId: 'bp-2', name: 'Product Space' })
    mockCreateGlobalDocTemplate.mockResolvedValue({ templateId: 'tpl-2', name: 'Postmortem' })

    const screen = await renderSpaces()
    await expect.element(screen.getByTestId('space-row-handbook')).toBeVisible()

    // Create space selecting blueprint
    await userEvent.click(screen.getByTestId('spaces-create-btn'))
    await userEvent.selectOptions(screen.getByTestId('space-form-blueprint'), 'bp-eng')
    await userEvent.fill(screen.getByTestId('space-form-name'), 'Platform')
    await userEvent.fill(screen.getByTestId('space-form-slug'), 'platform')
    await userEvent.click(screen.getByTestId('space-form-submit'))
    expect(mockCreateSpace).toHaveBeenCalledWith(
      expect.objectContaining({
        blueprintId: 'bp-eng',
        watermarkOnDownload: true,
        trashRetentionDays: 60,
      }),
    )

    // Edit Property Schema on existing space
    await userEvent.click(screen.getByTestId('space-schema-handbook'))
    await expect.element(screen.getByTestId('space-property-schema-sheet')).toBeVisible()
    await userEvent.click(screen.getByTestId('space-schema-field-add-btn'))
    await userEvent.fill(screen.getByTestId('space-schema-field-key-0'), 'tier')
    await userEvent.fill(screen.getByTestId('space-schema-field-label-0'), 'Service Tier')
    await userEvent.selectOptions(screen.getByTestId('space-schema-field-type-0'), 'select')
    await userEvent.fill(screen.getByTestId('space-schema-field-options-0'), 'p0, p1')
    await userEvent.click(screen.getByTestId('space-schema-save-btn'))
    expect(mockPutSpacePropertySchema).toHaveBeenCalledWith('sp-1', [
      expect.objectContaining({
        key: 'tier',
        label: 'Service Tier',
        type: 'select',
        options: ['p0', 'p1'],
      }),
    ])

    // Switch to Space Blueprints tab and create one
    await userEvent.click(screen.getByTestId('spaces-tab-blueprints'))
    await expect.element(screen.getByTestId('blueprint-row-bp-eng')).toBeVisible()
    await userEvent.click(screen.getByTestId('blueprint-create-btn'))
    await userEvent.fill(screen.getByTestId('blueprint-form-name'), 'Product Space')
    await userEvent.click(screen.getByTestId('blueprint-form-submit'))
    expect(mockCreateSpaceBlueprint).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Product Space' }),
    )

    // Switch to Global Templates tab and create one
    await userEvent.click(screen.getByTestId('spaces-tab-templates'))
    await expect.element(screen.getByTestId('template-row-tpl-rfc')).toBeVisible()
    await userEvent.click(screen.getByTestId('template-create-btn'))
    await userEvent.fill(screen.getByTestId('template-form-name'), 'Postmortem')
    await userEvent.fill(screen.getByTestId('template-form-category'), 'SRE')
    await userEvent.click(screen.getByTestId('template-form-submit'))
    expect(mockCreateGlobalDocTemplate).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Postmortem', category: 'SRE' }),
    )
  })
})
