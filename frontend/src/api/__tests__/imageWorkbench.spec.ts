import { beforeEach, describe, expect, it, vi } from 'vitest'
import { canvasQuotasAPI, imageWorkbenchAPI } from '../imageWorkbench'
const client = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('../client', () => ({ apiClient: client }))
beforeEach(() => { vi.resetAllMocks(); client.get.mockResolvedValue({ data: [] }); client.post.mockResolvedValue({ data: {} }); client.put.mockResolvedValue({ data: {} }); client.delete.mockResolvedValue({}) })
describe('imageWorkbench canvas API', () => {
  it('uses the dedicated key endpoint without fetching key secrets', async () => { await imageWorkbenchAPI.keys(); expect(client.get).toHaveBeenCalledWith('/image-workbench/keys') })
  it('persists only canvas content and revision through the panel API', async () => {
    const nodes = [{ x: 0, y: 1, width: 100, height: 100, text: 'Example' }]
    await imageWorkbenchAPI.canvases(); expect(client.get).toHaveBeenCalledWith('/image-workbench/canvases', { params: { page: 1 } })
    await imageWorkbenchAPI.createCanvas({ name: 'Example', nodes }); expect(client.post).toHaveBeenCalledWith('/image-workbench/canvases', { name: 'Example', nodes })
    await imageWorkbenchAPI.saveCanvas({ id: 'one', revision: 3, name: 'Renamed', nodes }); expect(client.put).toHaveBeenCalledWith('/image-workbench/canvases/one', { revision: 3, name: 'Renamed', nodes })
    await imageWorkbenchAPI.deleteCanvas('one', 3); expect(client.delete).toHaveBeenCalledWith('/image-workbench/canvases/one', { params: { revision: 3 } })
    await imageWorkbenchAPI.assetInfo('asset'); expect(client.get).toHaveBeenCalledWith('/image-workbench/assets/asset/info')
  })
  it('sends byte quotas and a fixed-page query without owner overrides', async () => {
    await canvasQuotasAPI.list(2, 'example'); expect(client.get).toHaveBeenCalledWith('/admin/canvas-quotas', { params: { page: 2, search: 'example' } })
    await canvasQuotasAPI.update(7, 0); expect(client.put).toHaveBeenCalledWith('/admin/canvas-quotas/7', { storage_bytes: 0 })
  })
})
