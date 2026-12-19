import { beforeEach, describe, expect, it, vi } from 'vitest'
import { imageWorkbenchAPI } from '../imageWorkbench'
const client = vi.hoisted(() => ({ get: vi.fn(), delete: vi.fn() }))
vi.mock('../client', () => ({ apiClient: client }))
beforeEach(() => { vi.resetAllMocks(); client.get.mockResolvedValue({ data: [] }) })
describe('imageWorkbench API', () => {
  it('uses the dedicated key endpoint without fetching key secrets', async () => {
    await imageWorkbenchAPI.keys()
    expect(client.get).toHaveBeenCalledWith('/image-workbench/keys')
  })
  it('limits deletion to the selected image in a single task', async () => {
    client.delete.mockResolvedValue({ data: { retained: true } })
    expect(await imageWorkbenchAPI.removeResult('task', 'file')).toEqual({ retained: true })
    expect(client.delete).toHaveBeenCalledWith('/image-workbench/tasks/task/images/file')
  })
  it('distinguishes shared-only cleanup from older servers without a removal list', async () => {
    client.delete.mockResolvedValueOnce({ data: { removed_asset_ids: ['a'] } })
      .mockResolvedValueOnce({ data: { removed_asset_ids: [] } }).mockResolvedValueOnce({ data: null })
    expect(await imageWorkbenchAPI.remove('task')).toEqual(['a'])
    expect(client.delete).toHaveBeenCalledWith('/image-workbench/tasks/task')
    expect(await imageWorkbenchAPI.remove('shared')).toEqual([])
    expect(await imageWorkbenchAPI.remove('old')).toBeUndefined()
  })
  it('reads the admin gallery through its own endpoints', async () => {
    const cursor = '2026-12-18T09:01:02.123456Z,16b3b333-a2f5-4127-93f4-7413dc94590a'
    await imageWorkbenchAPI.adminImages(cursor, 'reference', 7)
    expect(client.get).toHaveBeenCalledWith('/admin/images', { params: { cursor, kind: 'reference', user_id: 7 } })
    await imageWorkbenchAPI.adminDownload('file')
    expect(client.get).toHaveBeenCalledWith('/admin/images/file', expect.objectContaining({ responseType: 'blob' }))
  })
  it('retains access to existing private assets', async () => {
    await imageWorkbenchAPI.assetInfo('asset')
    expect(client.get).toHaveBeenCalledWith('/image-workbench/assets/asset/info')
  })
})
