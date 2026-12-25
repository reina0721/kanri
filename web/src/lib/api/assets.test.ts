import { useTreeStore } from '@/stores/tree'
import { beforeEach, expect, it, vi } from 'vitest'
import { uploadAsset } from './assets'
import { KanriApiError } from './client'
import { createFile } from './nodes'
import { uploadBlobWithDedup } from './storage'
import type { SpaceNode } from '@kanri/contracts-sdk'

vi.mock('./storage', () => ({ uploadBlobWithDedup: vi.fn() }))
vi.mock('./nodes', () => ({ createFile: vi.fn() }))

beforeEach(() => {
  vi.resetAllMocks()
  useTreeStore.getState().reset()
  useTreeStore.getState().setSpace('space')
})

it('keeps both same-name siblings and adds the real created node to its folder', async () => {
  vi.mocked(uploadBlobWithDedup).mockResolvedValue({
    sha256: 'hash',
    sizeBytes: 3,
    mimeType: 'application/zip',
    deduplicated: true,
  })
  vi.mocked(createFile)
    .mockRejectedValueOnce(
      new KanriApiError(409, 'spaces.conflict', 'Conflict', {
        reason: 'name_exists',
      }),
    )
    .mockImplementation(
      async (spaceId, payload) =>
        ({ ...payload, spaceId, nodeId: 'new', kind: 'file' }) as SpaceNode,
    )
  const file = new File(['zip'], 'archive.zip', { type: 'application/zip' })
  const result = await uploadAsset({ spaceId: 'space', parentId: 'docs' }, file)
  expect(result.file).toBe('kanri-node://space/new')
  expect(result.name).toMatch(/-archive\.zip$/)
  expect(useTreeStore.getState().childrenByParent.docs[0].name).toBe(
    result.name,
  )
  expect(uploadBlobWithDedup).toHaveBeenCalledTimes(1)
})

it('does not place a finished upload in the newly opened space', async () => {
  vi.mocked(uploadBlobWithDedup).mockResolvedValue({
    sha256: 'hash',
    sizeBytes: 3,
    mimeType: 'application/pdf',
    deduplicated: true,
  })
  vi.mocked(createFile).mockImplementation(async (spaceId, payload) => {
    useTreeStore.getState().setSpace('other')
    return { ...payload, spaceId, nodeId: 'new', kind: 'file' } as SpaceNode
  })
  const result = await uploadAsset(
    { spaceId: 'space', parentId: 'docs' },
    new File(['pdf'], 'doc.pdf'),
  )
  expect(result.file).toBe('kanri-node://space/new')
  expect(useTreeStore.getState().nodesById).toEqual({})
})
