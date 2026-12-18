import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import messages from '@/i18n/locales/zh/imageWorkbench'
import View from '../ImageManagementView.vue'

const api = vi.hoisted(() => ({ adminImages: vi.fn(), adminDownload: vi.fn(), download: vi.fn() }))
vi.mock('@/api/imageWorkbench', () => ({ imageWorkbenchAPI: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 72 } }) }))
function render() {
  return mount(View, { global: {
    plugins: [createPinia(), createI18n({ legacy: false, locale: 'zh', messages: { zh: { ...messages, common: { newFeature: '新', dismissNewFeature: '关闭' } } } })],
    stubs: { AppLayout: {
      components: { NewFeatureBadge },
      setup: () => ({ notices: NEW_FEATURE_NOTICES }),
      template: '<div><NewFeatureBadge :user-id="72" :notice-id="notices.mediaGeneration" /><NewFeatureBadge :user-id="72" :notice-id="notices.imageManagement" /><slot /></div>'
    } }
  } })
}

afterEach(() => { vi.unstubAllGlobals(); vi.resetAllMocks(); localStorage.clear() })
describe('Image management', () => {
  it('uses the admin reader, labels shared images and filters by owner and type', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    vi.stubGlobal('URL', class extends URL { static createObjectURL = () => 'blob:image'; static revokeObjectURL = vi.fn() })
    api.adminImages.mockResolvedValueOnce([{ id: 'file', filename: 'image.png', user_id: 2, email: 'artist@example.test', size: 10, generated: true, reference: true }]).mockResolvedValue([])
    api.adminDownload.mockResolvedValue(new Blob())
    const wrapper = render(); await flushPromises()
    expect(wrapper.get('article').text()).toContain('artist@example.test')
    expect(wrapper.get('article').text()).toContain('生成图')
    expect(wrapper.get('article').text()).toContain('参考图')
    expect(api.adminDownload).toHaveBeenCalledWith('file', expect.any(AbortSignal))
    expect(api.download).not.toHaveBeenCalled()
    await wrapper.get('input').setValue('2')
    await wrapper.get('select').setValue('reference'); await flushPromises()
    expect(api.adminImages).toHaveBeenLastCalledWith(undefined, 'reference', 2)
    expect(wrapper.text()).toContain('没有匹配的图片')
    wrapper.unmount()
  })
  it('keeps cursor precision across a failed read and resets the cursor on filter changes', async () => {
    vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
    const stamp = '2026-12-18T10:20:00.123456Z'
    const items = Array.from({ length: 30 }, (_, i) => ({ id: `image-${i}`, filename: 'a.png', created_at: stamp, size: 10 }))
    api.adminImages.mockResolvedValueOnce(items).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([{ ...items[0], id: 'older' }]).mockResolvedValue([])
    const wrapper = render(); await flushPromises()
    for (let attempt = 0; attempt < 2; attempt++) {
      await wrapper.findAll('button').find(b => b.text() === '加载更多')!.trigger('click'); await flushPromises()
      expect(api.adminImages).toHaveBeenLastCalledWith(`${stamp},image-29`, '', undefined)
    }
    expect(wrapper.findAll('article')).toHaveLength(31)
    await wrapper.get('select').setValue('generated'); await flushPromises()
    expect(api.adminImages).toHaveBeenLastCalledWith(undefined, 'generated', undefined)
    wrapper.unmount()
  })
  it('keeps old dismissals and synchronizes the menu and title across sign-ins', async () => {
    api.adminImages.mockResolvedValue([])
    localStorage.setItem('sub2api:new-feature-notices:v1:72', JSON.stringify([NEW_FEATURE_NOTICES.mediaGeneration]))
    const wrapper = render(); await flushPromises()
    const badge = '[data-testid="new-feature-badge"]'
    expect(wrapper.findAll(badge)).toHaveLength(2)
    await wrapper.get(`header ${badge}`).trigger('click')
    expect(wrapper.findAll(badge)).toHaveLength(0)
    wrapper.unmount()
    const again = render(); await flushPromises()
    expect(again.findAll(badge)).toHaveLength(0)
    again.unmount()
  })
})
