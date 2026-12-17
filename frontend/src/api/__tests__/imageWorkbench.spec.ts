import { beforeEach, describe, expect, it, vi } from 'vitest'
import { imageWorkbenchAPI } from '../imageWorkbench'
const client = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../client', () => ({ apiClient: client }))
beforeEach(() => { vi.resetAllMocks(); client.get.mockResolvedValue({ data: [] }) })
describe('imageWorkbench API', () => {
  it('uses the dedicated key endpoint without fetching key secrets', async () => {
    await imageWorkbenchAPI.keys()
    expect(client.get).toHaveBeenCalledWith('/image-workbench/keys')
  })
  it('retains access to existing private assets', async () => {
    await imageWorkbenchAPI.assetInfo('asset')
    expect(client.get).toHaveBeenCalledWith('/image-workbench/assets/asset/info')
  })
})
