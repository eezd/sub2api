import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import CanvasWorkspace from '../CanvasWorkspace.vue'
import type { CanvasNode } from '@/api/imageWorkbench'
const mocks = vi.hoisted(() => ({ canvases: vi.fn(), canvas: vi.fn(), createCanvas: vi.fn(), saveCanvas: vi.fn(), deleteCanvas: vi.fn(), download: vi.fn(), mount: vi.fn(), parseProject: vi.fn(), setNodes: vi.fn(), destroy: vi.fn(), leave: vi.fn() }))
vi.mock('@/api/imageWorkbench', () => ({ imageWorkbenchAPI: mocks }))
vi.mock('@canvas', () => ({ mount: mocks.mount, parseProject: mocks.parseProject }))
vi.mock('vue-router', () => ({ onBeforeRouteLeave: mocks.leave }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))
const wrappers: ReturnType<typeof mount>[] = []
const original = { id: 'one', revision: 3, name: 'Existing', nodes: [{ x: 0, y: 0, width: 100, height: 100, text: 'Hello' }] }
beforeEach(() => {
  vi.resetAllMocks(); mocks.canvases.mockResolvedValue([original]); mocks.canvas.mockResolvedValue(original); mocks.mount.mockReturnValue({ setNodes: mocks.setNodes, destroy: mocks.destroy }); vi.spyOn(window, 'confirm').mockReturnValue(true)
})
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.restoreAllMocks() })
async function ready(canAdd = true) { const w = mount(CanvasWorkspace, { props: { canAdd } }); wrappers.push(w); await flushPromises(); return w }
function change(nodes: CanvasNode[]) { mocks.mount.mock.calls[0][1].onChange(nodes) }
describe('CanvasWorkspace', () => {
  it('mounts the bridge with only authenticated media access and destroys it', async () => {
    const w = await ready()
    expect(mocks.mount.mock.calls[0][1]).toMatchObject({ nodes: original.nodes, load: mocks.download, locale: 'en' })
    mocks.mount.mock.calls[0][1].onReference('asset-one')
    expect(w.emitted('reference')).toEqual([['asset-one']])
    w.unmount(); wrappers.splice(wrappers.indexOf(w), 1); expect(mocks.destroy).toHaveBeenCalledOnce()
  })
  it('saves with revision and retains local edits on conflict without retry', async () => {
    const w = await ready(); const edited: CanvasNode[] = [{ x: 1, y: 2, width: 100, height: 100, text: 'Edited' }]
    change(edited); await flushPromises(); mocks.saveCanvas.mockRejectedValue(new Error('revision conflict'))
    await w.get('[data-testid=canvas-save]').trigger('click'); await flushPromises()
    expect(mocks.saveCanvas).toHaveBeenCalledOnce(); expect(mocks.saveCanvas).toHaveBeenCalledWith({ ...original, nodes: edited })
    expect(w.text()).toContain('revision conflict'); expect(w.text()).toContain('imageWorkbench.canvas.dirty')
  })
  it('does not replace the current canvas when import fails', async () => {
    const w = await ready(); mocks.parseProject.mockRejectedValue(new Error('External media rejected'))
    const input = w.get('[data-testid=canvas-import]'); Object.defineProperty(input.element, 'files', { value: [new File(['{}'], 'project.json')] })
    await input.trigger('change'); await flushPromises()
    expect(mocks.createCanvas).not.toHaveBeenCalled(); expect(w.get('[data-testid=canvas-select]').element).toHaveProperty('value', 'one'); expect(w.text()).toContain('External media rejected')
  })
  it('creates imported text as a separate project and supports delete', async () => {
    const w = await ready(); mocks.parseProject.mockResolvedValue({ name: 'Imported', nodes: original.nodes }); mocks.createCanvas.mockResolvedValue({ ...original, id: 'two', name: 'Imported', revision: 1 })
    const input = w.get('[data-testid=canvas-import]'); Object.defineProperty(input.element, 'files', { value: [new File(['{}'], 'project.json')] }); await input.trigger('change'); await flushPromises()
    expect(mocks.createCanvas).toHaveBeenCalledWith({ name: 'Imported', nodes: original.nodes }); expect(mocks.saveCanvas).not.toHaveBeenCalled()
    await w.get('[data-testid=canvas-delete]').trigger('click'); await flushPromises(); expect(mocks.deleteCanvas).toHaveBeenCalledWith('two',1)
  })
  it('blocks new data over quota but permits deleting and saving shrinking changes', async () => {
    const w = await ready(false)
    expect(w.get('[data-testid=canvas-new]').attributes('disabled')).toBeDefined(); expect(w.get('[data-testid=canvas-import]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid=canvas-delete]').attributes('disabled')).toBeUndefined()
    change([]); await flushPromises(); expect(w.get('[data-testid=canvas-save]').attributes('disabled')).toBeUndefined()
    mocks.saveCanvas.mockResolvedValue({ ...original, revision: 4, nodes: [] }); await w.get('[data-testid=canvas-save]').trigger('click'); await flushPromises(); expect(mocks.saveCanvas).toHaveBeenCalledOnce()
  })
})
