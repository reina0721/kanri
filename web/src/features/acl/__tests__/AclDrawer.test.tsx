import { AclDrawer } from '@/features/acl/AclDrawer'
import * as aclAPI from '@/lib/api/acl'
import * as directoryAPI from '@/lib/api/directory'
import * as syncClientsAPI from '@/lib/api/syncClients'
import type { SpaceNode } from '@kanri/contracts-sdk'
import '@/lib/i18n'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/acl', () => ({
  getSpaceACL: vi.fn(),
  getNodeACL: vi.fn(),
  getNodeACLPolicy: vi.fn(),
  updateNodeACLPolicy: vi.fn(),
  listACLPresets: vi.fn(),
  listRbacRolesForAcl: vi.fn(),
  createSpaceACLRule: vi.fn(),
  createNodeACLRule: vi.fn(),
  createACLRule: vi.fn(),
  updateACLRule: vi.fn(),
  deleteACLRule: vi.fn(),
  setNodeACLInheritance: vi.fn(),
  explainACL: vi.fn(),
}))

vi.mock('@/lib/api/syncClients', () => ({
  listTeams: vi.fn(),
}))

vi.mock('@/lib/api/directory', () => ({
  searchUserDirectory: vi.fn(),
  resolveUsers: vi.fn(),
}))

const mockFolderNode: SpaceNode = {
  nodeId: 'nd-folder-1',
  spaceId: 'spc-1',
  ancestorIds: [],
  name: 'Finance',
  kind: 'folder',
  tags: [],
  createdAt: '2026-12-08T00:00:00Z',
  updatedAt: '2026-12-08T00:00:00Z',
  traverseOnly: false,
  effectiveCapabilities: ['browse', 'preview', 'manage_acl'],
}

describe('AclDrawer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useUserDirectoryStore.getState().reset()
    vi.mocked(aclAPI.listACLPresets).mockResolvedValue([
      {
        presetId: 'p-1',
        key: 'online_viewer',
        name: 'Online Viewer',
        builtin: true,
        allowCapabilities: ['browse', 'preview'],
        denyCapabilities: [],
        createdAt: '2026-12-08T00:00:00Z',
        updatedAt: '2026-12-08T00:00:00Z',
      },
      {
        presetId: 'p-2',
        key: 'editor',
        name: 'Editor',
        builtin: true,
        allowCapabilities: ['browse', 'preview', 'download', 'create', 'edit'],
        denyCapabilities: [],
        createdAt: '2026-12-08T00:00:00Z',
        updatedAt: '2026-12-08T00:00:00Z',
      },
    ])
    vi.mocked(aclAPI.listRbacRolesForAcl).mockResolvedValue([
      { roleId: 'role-auditor', name: 'security_auditor' },
    ])
    vi.mocked(syncClientsAPI.listTeams).mockResolvedValue([])
    vi.mocked(aclAPI.getNodeACL).mockResolvedValue({
      spaceId: 'spc-1',
      nodeId: 'nd-folder-1',
      inheritParent: true,
      rules: [
        {
          ruleId: 'rule-1',
          spaceId: 'spc-1',
          targetKind: 'node',
          targetId: 'nd-folder-1',
          principalKind: 'user',
          principalId: 'acc-alice-uuid',
          effect: 'allow',
          capabilities: ['browse', 'preview'],
          inheritToChildren: true,
          createdAt: '2026-12-08T00:00:00Z',
          updatedAt: '2026-12-08T00:00:00Z',
        },
      ],
    })
    vi.mocked(aclAPI.getNodeACLPolicy).mockResolvedValue({
      spaceId: 'spc-1',
      nodeId: 'nd-folder-1',
      inheritParent: true,
      requireStepUp2FA: false,
      approvalRequired: false,
      allowedCidrs: [],
    })
    vi.mocked(directoryAPI.resolveUsers).mockResolvedValue({
      'acc-alice-uuid': {
        accountId: 'acc-alice-uuid',
        uid: 1001,
        username: 'alice',
        nickname: 'Alice Zhang',
        email: 'alice@kanri.local',
      },
    })
  })

  it('resolves user principal IDs into employee display names and guards inheritance toggle with AlertDialog', async () => {
    vi.mocked(aclAPI.setNodeACLInheritance).mockResolvedValue({
      spaceId: 'spc-1',
      nodeId: 'nd-folder-1',
      inheritParent: false,
      updatedAt: '2026-12-08T00:00:00Z',
    })

    render(
      <AclDrawer open={true} spaceId="spc-1" node={mockFolderNode} onClose={() => {}} />,
    )

    // Resolved employee name should appear instead of raw UUID
    expect(await screen.findByText('Alice Zhang')).toBeInTheDocument()

    // Toggling inheritParent switch opens Radix AlertDialog instead of calling API directly
    const inheritSwitch = screen.getByRole('switch')
    fireEvent.click(inheritSwitch)

    expect(aclAPI.setNodeACLInheritance).not.toHaveBeenCalled()
    expect(await screen.findByRole('alertdialog')).toBeInTheDocument()

    // Confirming calls setNodeACLInheritance
    const confirmBtn = screen.getByRole('button', {
      name: /Use Independent Permissions|使用独立权限/i,
    })
    fireEvent.click(confirmBtn)

    await waitFor(() => {
      expect(aclAPI.setNodeACLInheritance).toHaveBeenCalledWith('spc-1', 'nd-folder-1', false)
    })
  })

  it('supports RBAC role principal selection when roles are available', async () => {
    vi.mocked(aclAPI.getSpaceACL).mockResolvedValue({
      spaceId: 'spc-1',
      aclEpoch: 1,
      rules: [],
    })

    render(<AclDrawer open={true} spaceId="spc-1" node={null} onClose={() => {}} />)

    const kindSelect = await screen.findByTestId('acl-principal-kind')
    await waitFor(() => {
      expect(kindSelect.querySelector('option[value="role"]')).not.toBeNull()
    })
    fireEvent.change(kindSelect, { target: { value: 'role' } })
    const roleSelect = await screen.findByTestId('acl-principal-role')
    expect(roleSelect).toHaveTextContent('security_auditor')
  })
})
