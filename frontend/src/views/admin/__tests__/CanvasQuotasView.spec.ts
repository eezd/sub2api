import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import View from '../CanvasQuotasView.vue'
const mocks = vi.hoisted(() => ({ list: vi.fn(), update: vi.fn(), auth: { isAdmin: true, user: { id: 1 } } }))
vi.mock('@/api/imageWorkbench', () => ({ canvasQuotasAPI: mocks }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => mocks.auth }))
vi.mock('vue-i18n', async () => ({ ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')), useI18n: () => ({ t: (key: string) => key }) }))
const wrappers: ReturnType<typeof mount>[] = []
const row = { user_id: 7, email: 'user@example.test', used_bytes: 100, reserved_bytes: 20, storage_bytes: 200 }
beforeEach(() => { vi.resetAllMocks(); mocks.auth.isAdmin = true; mocks.list.mockResolvedValue({ items: [{ ...row }], total: 21 }); vi.spyOn(window, 'confirm').mockReturnValue(true) })
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.restoreAllMocks() })
async function ready() { const w = mount(View, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, NewFeatureBadge: true } } }); wrappers.push(w); await flushPromises(); return w }
describe('CanvasQuotasView', () => {
  it('does not request quotas for a non-admin', async () => { mocks.auth.isAdmin = false; const w = await ready(); expect(mocks.list).not.toHaveBeenCalled(); expect(w.text()).toContain('imageWorkbench.admin.forbidden') })
  it('validates byte limits and confirms lowering without deleting data', async () => {
    const w = await ready(), input = w.get('input[type=number]')
    await input.setValue('1099511627777'); expect(w.get('[data-testid=quota-row-7] button').attributes('disabled')).toBeDefined()
    await input.setValue('0'); expect(w.text()).toContain('imageWorkbench.admin.lowerWarning')
    await w.get('[data-testid=quota-row-7] button').trigger('click'); await flushPromises()
    expect(window.confirm).toHaveBeenCalled(); expect(mocks.update).toHaveBeenCalledOnce(); expect(mocks.update).toHaveBeenCalledWith(7, 0); expect(w.text()).toContain('imageWorkbench.canvas.overQuota'); expect(w.text()).toContain(row.email)
  })
  it('keeps the previous limit visible when an update fails', async () => {
    const w = await ready(); mocks.update.mockRejectedValue(new Error('offline')); await w.get('input[type=number]').setValue('300'); await w.get('[data-testid=quota-row-7] button').trigger('click'); await flushPromises(); expect(w.text()).toContain('offline'); expect(w.text()).not.toContain('imageWorkbench.canvas.overQuota')
  })
  it('searches from page one and paginates with the applied query', async () => {
    const w = await ready(); await w.get('[data-testid=quota-search]').setValue('example'); await w.get('form').trigger('submit'); await flushPromises()
    expect(mocks.list).toHaveBeenLastCalledWith(1, 'example')
    const next = w.findAll('nav button')[1]; await next.trigger('click'); await flushPromises(); expect(mocks.list).toHaveBeenLastCalledWith(2, 'example')
  })
})
