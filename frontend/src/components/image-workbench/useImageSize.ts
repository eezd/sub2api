import { computed, ref } from 'vue'

// 对照 infinite-canvas ccb4d385 的 media-size.ts，保留各档的实际像素尺寸。
const presets: Record<string, string[]> = {
  '1:1': ['1024x1024', '2048x2048', '2880x2880'],
  '2:3': ['1024x1536', '1360x2048', '2336x3520'],
  '3:2': ['1536x1024', '2048x1360', '3520x2336'],
  '4:3': ['1024x768', '2048x1536', '3312x2480'],
  '3:4': ['768x1024', '1536x2048', '2480x3312'],
  '16:9': ['1536x864', '2048x1152', '3840x2160'],
  '9:16': ['864x1536', '1152x2048', '2160x3840'],
  '21:9': ['2016x864', '2688x1152', '3840x1648'],
  '9:21': ['864x2016', '1152x2688', '1648x3840']
}
export const ratios = Object.keys(presets)
export const resolutions = ['1K', '2K', '4K']

export function useImageSize() {
  const width = ref<number | ''>(''), height = ref<number | ''>('')
  const align = ref(true), ratio = ref('auto'), resolution = ref('auto')
  const custom = ref(false)
  const valid = computed(() => !custom.value || [width.value, height.value].every(n => n !== '' && Number.isInteger(n) && n > 0 && n <= 4096))
  function pixels(n: number | '') {
    return n && align.value ? Math.ceil(n / 16) * 16 : n
  }
  const size = computed(() => width.value === '' && height.value === '' ? 'auto' : `${pixels(width.value)}x${pixels(height.value)}`)
  // 与后端 ClassifyImageBillingTier 一致，按提交时的实际像素估算。
  const billingTier = computed(() => {
    if (!valid.value || size.value === 'auto') return ''
    const longest = Math.max(...size.value.split('x').map(Number))
    return longest <= 1024 ? '1K' : longest <= 2048 ? '2K' : '4K'
  })
  function snap() {
    if (valid.value) {
      width.value = pixels(width.value)
      height.value = pixels(height.value)
    }
  }
  function edit() {
    custom.value = true
    ratio.value = resolution.value = 'auto'
  }
  function selectPreset(field: 'ratio' | 'resolution') {
    custom.value = false
    if ((field === 'ratio' ? ratio : resolution).value === 'auto') {
      ratio.value = resolution.value = 'auto'
      width.value = height.value = ''
      return
    }
    // Images 只接受像素尺寸。首选一项时同步显示默认的另一项。
    if (ratio.value === 'auto') ratio.value = '1:1'
    if (resolution.value === 'auto') resolution.value = '1K'
    const preset = presets[ratio.value][resolutions.indexOf(resolution.value)]
    ;[width.value, height.value] = preset.split('x').map(Number)
  }
  function restore(size: string) {
    ratio.value = resolution.value = 'auto'
    custom.value = false
    if (!size || size === 'auto') {
      width.value = height.value = ''
      return
    }
    [width.value, height.value] = size.split('x').map(Number)
    if (width.value % 16 || height.value % 16) align.value = false
    for (const r of ratios) {
      const index = presets[r].indexOf(size)
      if (index >= 0) {
        ratio.value = r
        resolution.value = resolutions[index]
        return
      }
    }
    custom.value = true
  }
  return { width, height, ratio, resolution, size, billingTier, align, valid, custom, edit, snap, selectPreset, restore }
}
