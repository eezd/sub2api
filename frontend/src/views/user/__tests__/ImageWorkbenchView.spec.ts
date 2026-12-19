import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import View from '../ImageWorkbenchView.vue'
import type { WorkbenchInput, WorkbenchJob } from '@/api/imageWorkbench'

const mocks = vi.hoisted(() => ({
  keys: vi.fn(), limits: vi.fn(), models: vi.fn(), list: vi.fn(), get: vi.fn(), submit: vi.fn(),
  cancel: vi.fn(), remove: vi.fn(), removeResult: vi.fn(), drafts: vi.fn(), upload: vi.fn(), download: vi.fn(), removeAsset: vi.fn(), assetInfo: vi.fn(), auth: { user: { id: 1, role: 'user' } }
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => mocks.auth }))
vi.mock('@/api/imageWorkbench', () => ({ imageWorkbenchAPI: mocks }))
vi.mock('vue-i18n', async () => ({ ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')), useI18n: () => ({ t: (key: string, params?: { tier?: string }) => params?.tier ? `${key} ${params.tier}` : key }) }))
const options = { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Icon: true } } }
const wrappers: ReturnType<typeof mount>[] = []
const job = (input: WorkbenchInput): WorkbenchJob => ({ id: 'job-1', api_key_id: input.api_key_id, input, status: 'running', deleting: false, created_at: new Date().toISOString(), updated_at: new Date().toISOString(), items: [{ position: 0, status: 'pending', asset_id: null, error: '', duration_ms: 0 }], assets: [] })
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear(); mocks.auth.user = reactive({ id: 1, role: 'user' })
  mocks.keys.mockResolvedValue([{ id: 1, name: 'own key' }])
  mocks.limits.mockResolvedValue({ used_bytes: 0, reserved_bytes: 0, storage_bytes: 100000000, file_bytes: 20971520, request_bytes: 100000000, item_reservation_bytes: 20975616 })
  mocks.models.mockResolvedValue({ ids: ['test-image'], protocol: 'images', native_gemini_available: true })
  mocks.list.mockResolvedValue([]); mocks.drafts.mockResolvedValue([])
  mocks.download.mockResolvedValue(new Blob(['image'], { type: 'image/png' }))
  vi.stubGlobal('URL', class extends URL { static createObjectURL = vi.fn(() => 'blob:image'); static revokeObjectURL = vi.fn() })
})
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.useRealTimers(); vi.unstubAllGlobals() })
async function ready() {
  const wrapper = mount(View, options); wrappers.push(wrapper); await flushPromises()
  expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
  await wrapper.findAll('select')[0].setValue(1); await flushPromises()
  await wrapper.findAll('select')[2].setValue('test-image')
  await wrapper.get('[data-testid=image-prompt]').setValue('Draw a bird')
  return wrapper
}
describe('Image workbench', () => {
  const previous: WorkbenchInput = { request_id: 'previous', api_key_id: 1, protocol: 'images', model: 'test-image', prompt: 'previous image', count: 1, size: 'auto', quality: 'auto', aspect_ratio: '', image_size: '', reference_ids: [] }
  const asset = { id: 'file', filename: 'a.png', mime_type: 'image/png', width: 10, height: 10, size: 100, draft: false }
  const complete: WorkbenchJob = { ...job(previous), status: 'complete', assets: [asset], items: [{ position: 0, status: 'complete', asset_id: asset.id, duration_ms: 100, error: '' }] }

  it('reuses the same file after scrolling, adding a reference and downloading, then clears on sign-out', async () => {
    const observers: ((entries: { isIntersecting: boolean }[]) => void)[] = []
    vi.stubGlobal('IntersectionObserver', class {
      constructor(callback: typeof observers[number]) { observers.push(callback) }
      observe() {}
      disconnect() {}
    })
    mocks.list.mockResolvedValue([complete])
    const wrapper = await ready()
    const show = async (index: number, visible: boolean) => {
      observers[index]([{ isIntersecting: visible }]); await flushPromises()
    }
    await show(0, true)
    expect(wrapper.findAll('img')).toHaveLength(1)
    for (let i = 0; i < 5; i++) {
      await show(0, false)
      expect(wrapper.findAll('img')).toHaveLength(0)
      await show(0, true)
    }
    const action = (key: string) => wrapper.findAll('button').find(b => b.text() === `imageWorkbench.${key}`)!
    await action('useReference').trigger('click'); await flushPromises()
    await show(1, true)
    expect(wrapper.findAll('img')).toHaveLength(2)
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    try {
      await action('download').trigger('click'); await flushPromises()
      expect(click).toHaveBeenCalledOnce()
    } finally { click.mockRestore() }
    expect(mocks.download).toHaveBeenCalledTimes(1)
    const reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, reload })
    window.dispatchEvent(new StorageEvent('storage', { key: 'auth_user', newValue: JSON.stringify({ id: 1, role: 'user' }) }))
    expect(reload).not.toHaveBeenCalled()
    window.dispatchEvent(new StorageEvent('storage', { key: 'auth_user', newValue: null }))
    expect(reload).toHaveBeenCalledOnce()
    await flushPromises()
    expect(wrapper.findAll('img')).toHaveLength(0)
    await show(0, true)
    expect(mocks.download).toHaveBeenCalledTimes(1)
  })

  it('clears previews and rechecks access on a role change even when the account stays the same', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, reload })
    mocks.list.mockResolvedValue([complete])
    const wrapper = await ready()
    expect(wrapper.find('img').exists()).toBe(true)
    mocks.auth.user.role = 'admin'
    await flushPromises()
    expect(reload).toHaveBeenCalledOnce()
    expect(wrapper.find('img').exists()).toBe(false)
  })

  it('reinitializes tasks, credentials and image reads when a different session takes over', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, reload })
    mocks.list.mockResolvedValueOnce([complete]).mockResolvedValueOnce([{ ...complete, input: { ...previous, prompt: 'new account' } }])
    let finishOld!: (file: Blob) => void
    mocks.download.mockReturnValueOnce(new Promise<Blob>(resolve => { finishOld = resolve }))
    const old = mount(View, options); await flushPromises()
    const oldSignal = mocks.download.mock.calls[0][1] as AbortSignal
    window.dispatchEvent(new StorageEvent('storage', { key: 'auth_user', newValue: JSON.stringify({ id: 2 }) }))
    expect(reload).toHaveBeenCalledOnce()
    expect(oldSignal.aborted).toBe(true)
    old.unmount()
    mocks.auth.user.id = 2
    const next = mount(View, options); wrappers.push(next); await flushPromises()
    finishOld(new Blob(['old'])); await flushPromises()
    expect(mocks.keys).toHaveBeenCalledTimes(2)
    expect(mocks.list).toHaveBeenCalledTimes(2)
    expect(mocks.download).toHaveBeenCalledTimes(2)
    expect(next.text()).toContain('new account')
    expect(next.text()).not.toContain('previous image')
    expect(next.find('img').exists()).toBe(true)
    expect(URL.createObjectURL).toHaveBeenCalledTimes(1)
  })

  it.each([['new', ['other']], ['legacy', undefined]])('keeps an active shared image when deleting a referencing task (%s)', async (_, removed) => {
    vi.stubGlobal('confirm', () => true)
    vi.stubGlobal('IntersectionObserver', undefined)
    const other = { ...asset, id: 'other' }
    const second = { ...complete, id: 'job-2', input: { ...previous, reference_ids: [asset.id] }, assets: [other], items: [{ ...complete.items[0], asset_id: other.id }] }
    mocks.list.mockResolvedValue([second, complete])
    mocks.remove.mockResolvedValue(removed)
    mocks.assetInfo.mockRejectedValue({ status: 404 })
    let finish!: (file: Blob) => void
    const read = new Promise<Blob>(resolve => { finish = resolve })
    mocks.download.mockImplementation((id: string) => id === asset.id ? read : Promise.resolve(new Blob(['other'])))
    const wrapper = await ready()
    await wrapper.findAll('button').filter(b => b.text() === 'imageWorkbench.useReference')[1].trigger('click')
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.delete')!.trigger('click'); await flushPromises()
    expect(mocks.remove).toHaveBeenCalledWith('job-2')
    expect(mocks.assetInfo.mock.calls).toEqual(removed ? [] : [['other']])
    expect(mocks.download.mock.calls.find(([id]) => id === asset.id)![1].aborted).toBe(false)
    finish(new Blob(['shared'])); await flushPromises()
    expect(wrapper.findAll('img')).toHaveLength(2)
    expect(mocks.download).toHaveBeenCalledTimes(2)
  })

  it.each([true, false])('preserves a shared result from another page (response received: %s)', async received => {
    vi.stubGlobal('confirm', () => true)
    vi.stubGlobal('IntersectionObserver', undefined)
    mocks.list.mockResolvedValue([{ ...complete }])
    if (received) mocks.removeResult.mockResolvedValue({ retained: true })
    else {
      mocks.removeResult.mockRejectedValue(new Error('response lost'))
      mocks.get.mockResolvedValue({ ...complete, assets: [], items: [] })
      mocks.assetInfo.mockResolvedValue(asset)
    }
    const wrapper = await ready()
    const action = (name: string) => wrapper.findAll('button').find(b => b.text() === `imageWorkbench.${name}`)!
    await action('useReference').trigger('click')
    await action('deleteImage').trigger('click'); await flushPromises()
    expect(wrapper.findAll('article')).toHaveLength(0)
    expect(mocks.removeResult).toHaveBeenCalledOnce()
    expect(mocks.assetInfo.mock.calls).toEqual(received ? [] : [[asset.id]])
    expect(wrapper.findAll('img')).toHaveLength(1)
    await wrapper.get('[data-testid=txt2img]').trigger('click')
    await wrapper.get('[data-testid=img2img]').trigger('click'); await flushPromises()
    expect(wrapper.findAll('img')).toHaveLength(1)
    expect(mocks.download).toHaveBeenCalledOnce()
  })

  it('previews uploaded bytes locally and refetches only after a decode failure', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    mocks.upload.mockResolvedValue({ ...asset, draft: true })
    const wrapper = await ready()
    await wrapper.get('[data-testid=img2img]').trigger('click')
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: [new File(['abc'], 'a.png', { type: 'image/png' })] })
    await input.trigger('change'); await flushPromises()
    expect(mocks.download).not.toHaveBeenCalled()
    await wrapper.get('img').trigger('error')
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.retryImage')!.trigger('click')
    await flushPromises()
    expect(mocks.download).toHaveBeenCalledOnce()
    expect(wrapper.find('img').exists()).toBe(true)
  })

  it('shows the estimated billing tier for all 27 presets and aligned custom sizes', async () => {
    const wrapper = await ready()
    const estimate = () => wrapper.get('[data-testid=billing-tier]').text()
    expect(wrapper.find('[data-testid=billing-tier]').exists()).toBe(false)
    for (const ratio of ['1:1', '4:3', '3:4', '2:3', '3:2', '16:9', '9:16', '21:9', '9:21']) {
      await wrapper.get('[data-testid=ratio]').setValue(ratio)
      const expected = ['1:1', '4:3', '3:4'].includes(ratio) ? ['1K', '2K', '4K'] : ratio.includes('21') ? ['2K', '4K', '4K'] : ['2K', '2K', '4K']
      for (const [i, resolution] of ['1K', '2K', '4K'].entries()) {
        await wrapper.get('[data-testid=resolution]').setValue(resolution)
        expect(estimate()).toBe(`imageWorkbench.estimatedTier ${expected[i]}`)
      }
    }
    await wrapper.get('[data-testid=height]').setValue('1024')
    await wrapper.get('[data-testid=width]').setValue('2049')
    expect(estimate()).toContain('4K')
    await wrapper.get('[data-testid=width]').setValue('2048')
    expect(estimate()).toContain('2K')
    await wrapper.get('[data-testid=width]').setValue('')
    expect(wrapper.find('[data-testid=billing-tier]').exists()).toBe(false)
  })

  it.each(['keys', 'limits', 'drafts', 'jobs'] as const)('isolates a failed %s request and retries only that section', async section => {
    mocks.list.mockResolvedValue([complete])
    const loaders = { keys: mocks.keys, limits: mocks.limits, drafts: mocks.drafts, jobs: mocks.list }
    loaders[section].mockRejectedValueOnce(new Error('offline'))
    const wrapper = mount(View, options); wrappers.push(wrapper); await flushPromises()
    expect(wrapper.text().includes(previous.prompt)).toBe(section !== 'jobs')
    expect(wrapper.find('[data-testid=workspace-capacity]').exists()).toBe(section !== 'limits')
    if (section !== 'keys') {
      await wrapper.findAll('select')[0].setValue(1); await flushPromises()
      await wrapper.findAll('select')[2].setValue('test-image')
      await wrapper.get('[data-testid=image-prompt]').setValue('new image')
      expect(wrapper.get<HTMLButtonElement>('[data-testid=image-generate]').element.disabled).toBe(section === 'limits')
    }
    await wrapper.get(`[data-testid=retry-${section}]`).trigger('click'); await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.text()).toContain(previous.prompt)
    expect(wrapper.text()).toContain('own key')
    for (const [name, fn] of Object.entries(loaders)) expect(fn).toHaveBeenCalledTimes(name === section ? 2 : 1)
  })

  it('continues polling when uploads fail and ignores an older storage response', async () => {
    vi.useFakeTimers()
    let resolveOld!: (value: object) => void
    mocks.limits.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
    mocks.drafts.mockRejectedValueOnce(new Error('offline'))
    mocks.list.mockResolvedValue([job(previous)])
    mocks.get.mockResolvedValueOnce(job(previous)).mockResolvedValueOnce(complete)
    const wrapper = mount(View, options); wrappers.push(wrapper); await flushPromises()
    expect(wrapper.find('[data-testid=retry-drafts]').exists()).toBe(true)
    resolveOld({ used_bytes: 200, reserved_bytes: 0, storage_bytes: 100 }); await flushPromises()
    expect(wrapper.text()).not.toContain('imageWorkbench.overQuota')
    await vi.advanceTimersByTimeAsync(3000); await flushPromises()
    expect(wrapper.text()).toContain('imageWorkbench.download')
    expect(mocks.submit).not.toHaveBeenCalled()
  })

  it.each([429, 500, 0])('only retries reads after a confirmed task detail returns %i', async status => {
    const wrapper = await ready()
    mocks.submit.mockRejectedValueOnce({ status: 0 }).mockResolvedValueOnce({ job: { ...complete, items: [], assets: [] }, existing: true })
    mocks.get.mockRejectedValueOnce({ status }).mockResolvedValueOnce(complete)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.checkSubmission')!.trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLButtonElement>('[data-testid=image-generate]').element.disabled).toBe(true)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.reloadDetail')!.trigger('click'); await flushPromises()
    expect(mocks.submit).toHaveBeenCalledTimes(2)
    expect(mocks.submit.mock.calls[0][0].request_id).toEqual(mocks.submit.mock.calls[1][0].request_id)
    expect(mocks.get.mock.calls).toEqual([[complete.id], [complete.id]])
    expect(wrapper.text()).toContain(previous.prompt)
    expect(wrapper.get<HTMLButtonElement>('[data-testid=image-generate]').element.disabled).toBe(false)
  })

  it('restores pending deletion after a storage failure and retries without fetching a broken image', async () => {
    vi.stubGlobal('confirm', () => true)
    mocks.list.mockResolvedValue([{ ...complete }])
    mocks.get.mockResolvedValue({ ...complete, assets: [{ ...asset, deleting: true }] })
    mocks.removeResult.mockRejectedValueOnce(new Error('storage unavailable')).mockResolvedValueOnce({ retained: false })
    const wrapper = await ready()
    const action = (key: string) => wrapper.findAll('button').find(b => b.text() === `imageWorkbench.${key}`)!
    await action('useReference').trigger('click'); await flushPromises()
    await action('deleteImage').trigger('click'); await flushPromises()
    expect(wrapper.text()).toContain('imageWorkbench.deletionPending')
    expect(wrapper.findAll('img')).toHaveLength(0)
    expect(action('download')).toBeUndefined()
    expect(action('useReference')).toBeUndefined()
    expect(wrapper.get<HTMLButtonElement>('[data-testid=image-generate]').element.disabled).toBe(true)
    await action('retryDelete').trigger('click'); await flushPromises()
    expect(mocks.removeResult.mock.calls).toEqual([[complete.id, asset.id], [complete.id, asset.id]])
    expect(wrapper.findAll('article')).toHaveLength(0)
    expect(mocks.limits).toHaveBeenCalledTimes(3)
  })

  it('applies canvas presets and rounds custom dimensions only when enabled', async () => {
    const wrapper = await ready()
    await wrapper.get('[data-testid=quality]').setValue('max')
    await wrapper.get('[data-testid=resolution]').setValue('4K')
    await wrapper.get('[data-testid=ratio]').setValue('9:21')
    expect(wrapper.get<HTMLInputElement>('[data-testid=width]').element.value).toBe('1648')
    expect(wrapper.get<HTMLInputElement>('[data-testid=height]').element.value).toBe('3840')
    const width = wrapper.get('[data-testid=width]')
    await width.setValue('1025'); await width.trigger('blur')
    expect((width.element as HTMLInputElement).value).toBe('1040')
    await wrapper.get('[data-testid=align]').setValue(false)
    await width.setValue('1025'); await width.trigger('blur')
    mocks.submit.mockRejectedValue({ status: 400 })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.submit).toHaveBeenCalledWith(expect.objectContaining({ size: '1025x3840', quality: 'max', reference_ids: [], aspect_ratio: '', image_size: '' }))
    await width.setValue('4097')
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
  })
  it('requires an image for edits and never sends selected references in text mode', async () => {
    mocks.drafts.mockResolvedValue([{ id: 'draft', filename: 'ref.png', draft: true, size: 10 }])
    const wrapper = await ready()
    await wrapper.get('[data-testid=img2img]').trigger('click')
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.add')!.trigger('click')
    mocks.submit.mockRejectedValue({ status: 400 })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.submit.mock.calls[0][0].reference_ids).toEqual(['draft'])
    await wrapper.get('[data-testid=txt2img]').trigger('click')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.submit.mock.calls[1][0].reference_ids).toEqual([])
  })
  it('shows all results, retries only image reads, reuses settings and deletes just one result', async () => {
    const input: WorkbenchInput = { request_id: 'id', api_key_id: 1, protocol: 'images', model: 'test-image', prompt: 'old task', count: 2, size: '3840x2160', quality: 'xhigh', aspect_ratio: '', image_size: '', reference_ids: [] }
    const assets = ['a','b'].map(id => ({ id, filename: id + '.png', size: 123, width: 100, height: 100, draft: false, mime_type: 'image/png' }))
    const complete = { ...job(input), status: 'complete' as const, assets, items: assets.map((a, position) => ({ position, asset_id: a.id, status: 'complete' as const, error: '', duration_ms: 4000 })) }
    mocks.list.mockResolvedValue([complete, { ...complete, id: 'another', assets: [], items: [{ ...complete.items[0], status: 'failed', error: 'another job', asset_id: null }] }])
    mocks.get.mockResolvedValue(complete)
    vi.stubGlobal('IntersectionObserver', undefined)
    mocks.download.mockRejectedValueOnce(new Error('offline'))
    const wrapper = await ready()
    expect(wrapper.text()).toContain('another job')
    expect(wrapper.text()).not.toContain('imageWorkbench.status.complete')
    expect(wrapper.text()).toContain('imageWorkbench.loadingImage')
    const action = (key: string) => wrapper.findAll('button').find(b => b.text() === `imageWorkbench.${key}`)!
    await action('retryImage').trigger('click'); await flushPromises()
    for (const image of wrapper.findAll('img')) await image.trigger('load')
    expect(wrapper.text()).not.toContain('imageWorkbench.loadingImage')
    await action('useReference').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid=img2img]').attributes('aria-pressed')).toBe('true')
    await action('reuse').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLSelectElement>('[data-testid=quality]').element.value).toBe('xhigh')
    expect(wrapper.get<HTMLSelectElement>('[data-testid=ratio]').element.value).toBe('16:9')
    expect(wrapper.get<HTMLSelectElement>('[data-testid=resolution]').element.value).toBe('4K')
    expect(wrapper.get('[data-testid=txt2img]').attributes('aria-pressed')).toBe('true')
    vi.stubGlobal('confirm', () => true)
    mocks.removeResult.mockResolvedValue({ retained: true })
    await action('deleteImage').trigger('click'); await flushPromises()
    expect(mocks.removeResult).toHaveBeenCalledWith('job-1','a')
    expect(wrapper.text()).toContain('imageWorkbench.retained')
    expect(wrapper.findAll('img')).toHaveLength(1)
    expect(mocks.remove).not.toHaveBeenCalled()
    expect(mocks.submit).not.toHaveBeenCalled()
  })
  it('keeps previous pages visible when appending older results', async () => {
    const input: WorkbenchInput = { request_id: 'id', api_key_id: 1, protocol: 'images', model: 'test-image', prompt: 'newest', count: 1, size: 'auto', quality: 'auto', aspect_ratio: '', image_size: '', reference_ids: [] }
    const first = Array.from({ length: 30 }, (_, i) => ({ ...job(input), id: `task-${i}`, status: 'failed' }))
    mocks.list.mockResolvedValueOnce(first).mockResolvedValueOnce([first[29], { ...first[0], id: 'older', input: { ...input, prompt: 'earlier prompt' } }])
    const wrapper = await ready()
    await wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.more')!.trigger('click'); await flushPromises()
    expect(mocks.list).toHaveBeenLastCalledWith(2)
    expect(wrapper.findAll('article')).toHaveLength(31)
    expect(wrapper.text()).toContain('earlier prompt')
    expect(wrapper.text()).toContain('newest')
    expect(mocks.get).not.toHaveBeenCalled()
  })
  it('keeps Gemini controls independent of custom Images pixel settings', async () => {
    const wrapper = await ready()
    await wrapper.get('[data-testid=ratio]').setValue('16:9')
    mocks.models.mockResolvedValue({ ids: ['test-image'], protocol: 'gemini', native_gemini_available: true })
    await wrapper.findAll('select')[1].setValue('gemini'); await flushPromises()
    await wrapper.get('[data-testid=resolution]').setValue('2K')
    await wrapper.get('[data-testid=ratio]').setValue('9:21')
    mocks.submit.mockRejectedValue({ status: 400 })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.submit).toHaveBeenCalledWith(expect.objectContaining({ protocol: 'gemini', image_size: '2K', aspect_ratio: '9:21', size: '', quality: '' }))
  })
  it('uses the workbench key list and blocks additions when over quota', async () => {
    mocks.limits.mockResolvedValue({ used_bytes: 101, reserved_bytes: 0, storage_bytes: 100, file_bytes: 20971520, request_bytes: 100000000, item_reservation_bytes: 20975616 })
    const wrapper = await ready()
    expect(mocks.keys).toHaveBeenCalledOnce()
    expect(wrapper.find('canvas-workspace-stub').exists()).toBe(false)
    expect(wrapper.get('[data-testid=workbench-topbar]').findAll('select')).toHaveLength(3)
    expect(wrapper.text()).toContain('imageWorkbench.overQuota')
    expect(wrapper.get('input[type=file]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
  })
  it('accounts for Go JSON HTML escaping in the storage estimate', async () => {
    mocks.limits.mockResolvedValue({ used_bytes: 0, reserved_bytes: 0, storage_bytes: 20990000, file_bytes: 20971520, request_bytes: 100000000, item_reservation_bytes: 20975616 })
    const wrapper = await ready()
    await wrapper.get('[data-testid=image-prompt]').setValue('&'.repeat(6000))
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
  })

  it('restores its key, model and Gemini protocol after remounting', async () => {
    mocks.models.mockImplementation(async (_key: number, preferred?: string) => ({ ids: ['test-image'], protocol: preferred ?? 'images', native_gemini_available: true }))
    const first = await ready()
    await first.findAll('select')[1].setValue('gemini'); await flushPromises()
    first.unmount(); wrappers.splice(wrappers.indexOf(first), 1)
    const second = mount(View, options); wrappers.push(second); await flushPromises()
    expect(second.findAll('select')[0].element.value).toBe('1')
    expect(second.findAll('select')[1].element.value).toBe('gemini')
    expect(second.findAll('select')[2].element.value).toBe('test-image')
    expect(second.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
    expect(mocks.submit).not.toHaveBeenCalled()
    expect(JSON.stringify(localStorage)).not.toContain('Draw a bird')
  })
  it('isolates remembered selections between users', async () => {
    const first = await ready(); first.unmount(); wrappers.splice(wrappers.indexOf(first), 1)
    mocks.auth.user.id = 2
    const second = mount(View, options); wrappers.push(second); await flushPromises()
    expect(second.findAll('select')[0].element.selectedIndex).toBe(0)
    second.unmount(); wrappers.splice(wrappers.indexOf(second), 1)
    mocks.auth.user.id = 1
    const third = mount(View, options); wrappers.push(third); await flushPromises()
    expect(third.findAll('select')[0].element.value).toBe('1')
    expect(third.findAll('select')[2].element.value).toBe('test-image')
  })
  it('requires selecting again when a remembered model or key is unavailable', async () => {
    const first = await ready(); first.unmount(); wrappers.splice(wrappers.indexOf(first), 1)
    mocks.models.mockResolvedValue({ ids: ['new-image'], protocol: 'images', native_gemini_available: false })
    const second = mount(View, options); wrappers.push(second); await flushPromises()
    expect(second.findAll('select')[0].element.value).toBe('1')
    expect(second.findAll('select')[2].element.value).toBe('')
    second.unmount(); wrappers.splice(wrappers.indexOf(second), 1)
    mocks.keys.mockResolvedValue([])
    const third = mount(View, options); wrappers.push(third); await flushPromises()
    expect(third.findAll('select')[0].element.selectedIndex).toBe(0)
    expect(mocks.submit).not.toHaveBeenCalled()
  })
  it('keeps the saved selection when loading models temporarily fails', async () => {
    const first = await ready(); first.unmount(); wrappers.splice(wrappers.indexOf(first), 1)
    mocks.models.mockRejectedValueOnce(new Error('offline'))
    const second = mount(View, options); wrappers.push(second); await flushPromises()
    expect(second.text()).toContain('offline')
    second.unmount(); wrappers.splice(wrappers.indexOf(second), 1)
    const third = mount(View, options); wrappers.push(third); await flushPromises()
    expect(third.findAll('select')[0].element.value).toBe('1')
    expect(third.findAll('select')[2].element.value).toBe('test-image')
  })
  it('requires an explicit key and preserves submission identity after network uncertainty', async () => {
    const wrapper = await ready()
    mocks.submit.mockRejectedValueOnce({ status: 0, message: 'lost response' })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    const first: WorkbenchInput = mocks.submit.mock.calls[0][0]
    expect(first.api_key_id).toBe(1); expect(first.count).toBe(1)
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
    const running = job(first); mocks.submit.mockResolvedValueOnce({ job: running, existing: true }); mocks.get.mockResolvedValue(running); mocks.list.mockResolvedValue([running])
    const retry = wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.checkSubmission')
    await retry!.trigger('click'); await flushPromises()
    expect(mocks.submit.mock.calls[1][0]).toEqual(first)
    expect(wrapper.text()).toContain('imageWorkbench.status.running')
    wrapper.unmount(); wrappers.splice(wrappers.indexOf(wrapper), 1)
    expect(mocks.cancel).not.toHaveBeenCalled()
  })
  it('allows editing and a new submission after a definite quota rejection', async () => {
    const wrapper = await ready(); mocks.submit.mockRejectedValue({ status: 400, message: 'quota exceeded' })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(wrapper.text()).toContain('quota exceeded')
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-testid=image-prompt]').setValue('Another bird')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.submit.mock.calls[1][0].request_id).not.toBe(mocks.submit.mock.calls[0][0].request_id)
  })
  it('keeps all unused uploads visible for quota cleanup beyond the five references', async () => {
    mocks.drafts.mockResolvedValue(Array.from({ length: 6 }, (_, i) => ({ id: `a${i}`, filename: `reference-${i}.png`, mime_type: 'image/png', size: 100, width: 1, height: 1, draft: true })))
    const wrapper = mount(View, options); wrappers.push(wrapper); await flushPromises()
    expect(wrapper.text()).toContain('reference-5.png')
    const removes = wrapper.findAll('button').filter(b => b.text() === 'imageWorkbench.deleteDraft')
    const remove=removes.at(-1)!
    await remove!.trigger('click'); await flushPromises()
    expect(mocks.removeAsset).toHaveBeenCalledWith('a5')
    expect(wrapper.text()).not.toContain('reference-5.png')
  })
  it('requires choosing a key again when the historical key is no longer available', async () => {
    const oldInput: WorkbenchInput = { request_id: 'old', api_key_id: 99, protocol: 'images', model: 'test-image', prompt: 'history', count: 1, size: 'auto', quality: 'auto', aspect_ratio: '', image_size: '', reference_ids: [] }
    const old = { ...job(oldInput), status: 'failed' as const }
    mocks.list.mockResolvedValue([old]); mocks.get.mockResolvedValue(old)
    const wrapper = await ready()
    expect(wrapper.findAll('select')[0].element.value).toBe('1')
    const reuse = wrapper.findAll('button').find(b => b.text() === 'imageWorkbench.reuse')
    await reuse!.trigger('click'); await flushPromises()
    expect(wrapper.findAll('select')[0].element.selectedIndex).toBe(0)
    expect(wrapper.get('[data-testid=image-generate]').attributes('disabled')).toBeDefined()
    expect(mocks.submit).not.toHaveBeenCalled()
  })
  it('reloads a running task and observes its terminal state without submitting again', async () => {
    const input: WorkbenchInput = { request_id: 'id', api_key_id: 1, protocol: 'gemini', model: 'test-image', prompt: 'old task', count: 1, size: '', quality: '', aspect_ratio: 'auto', image_size: 'auto', reference_ids: [] }
    const running = job(input); mocks.list.mockResolvedValue([running]); mocks.get.mockResolvedValueOnce(running)
    vi.useFakeTimers()
    const wrapper = mount(View, options); wrappers.push(wrapper); await flushPromises()
    expect(wrapper.text()).toContain('old task')
    const completed = { ...running, status: 'failed' as const, items: [{ ...running.items[0], status: 'failed' as const, error: 'provider error' }] }
    mocks.get.mockResolvedValue(completed); mocks.list.mockResolvedValue([completed])
    await vi.advanceTimersByTimeAsync(3000); await flushPromises()
    expect(wrapper.text()).toContain('provider error'); expect(wrapper.text()).toContain('imageWorkbench.status.failed')
    expect(mocks.submit).not.toHaveBeenCalled()
  })
})
