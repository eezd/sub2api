<template>
  <div ref="container" class="relative flex items-center justify-center overflow-hidden bg-gray-100 dark:bg-dark-800" :aria-busy="!ready && !failed">
    <button v-if="failed" type="button" class="btn btn-ghost text-xs" @click="load">{{ t('imageWorkbench.retryImage') }}</button>
    <template v-else>
      <span v-if="!ready" role="status" class="absolute inset-0 flex flex-col items-center justify-center gap-2 text-xs text-gray-500">
        <span class="h-5 w-5 animate-spin rounded-full border-2 border-gray-300 border-t-primary-600" />
        <span :class="{ 'sr-only': compact }">{{ t('imageWorkbench.loadingImage') }}</span>
      </span>
      <button v-if="url" type="button" class="h-full w-full" :disabled="!ready" :aria-label="t('imageWorkbench.preview')" @click="expanded = true">
        <img :key="url" :src="url" :alt="alt" class="h-full w-full object-contain" :class="{ 'opacity-0': !ready }" @load="ready = true" @error="imageFailed" />
      </button>
    </template>
    <Teleport to="body">
      <div v-if="expanded" role="dialog" aria-modal="true" :aria-label="t('imageWorkbench.preview')" class="fixed inset-0 z-[100] flex items-center justify-center bg-black/90 p-4" @click.self="expanded = false">
        <button type="button" class="absolute right-4 top-4 rounded-lg bg-white/20 px-3 py-2 text-white" :aria-label="t('imageWorkbench.close')" @click="expanded = false">×</button>
        <img :src="url" :alt="alt" class="max-h-[90dvh] max-w-full object-contain" />
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useImageCache } from './imageCache'

const props = defineProps<{ id: string; alt: string; compact?: boolean }>()
const cache = useImageCache()
const { t } = useI18n()
const container = ref<HTMLElement>()
const url = ref(''), ready = ref(false), failed = ref(false), expanded = ref(false)
let observer: IntersectionObserver | undefined
let request: AbortController | undefined
let visible = false

function clear() {
  request?.abort()
  request = undefined
  if (url.value) URL.revokeObjectURL(url.value)
  url.value = ''
  ready.value = false
}
function imageFailed() {
  cache.remove(props.id)
  clear()
  failed.value = true
}
async function load() {
  if (cache.closed.value) return
  clear()
  failed.value = false
  const controller = new AbortController()
  request = controller
  try {
    const blob = await cache.get(props.id, controller.signal)
    if (!controller.signal.aborted) url.value = URL.createObjectURL(blob)
  } catch {
    if (!controller.signal.aborted) failed.value = true
  }
}
function close(event: KeyboardEvent) {
  if (event.key === 'Escape') expanded.value = false
}
watch(expanded, open => {
  if (open) window.addEventListener('keydown', close)
  else {
    window.removeEventListener('keydown', close)
    if (!visible) clear()
  }
})
watch(cache.closed, () => {
  expanded.value = false
  clear()
}, { flush: 'sync' })
watch(() => props.id, () => {
  expanded.value = false
  failed.value = false
  clear()
  if (visible) void load()
})
onMounted(() => {
  if (typeof IntersectionObserver === 'undefined') {
    visible = true
    void load()
    return
  }
  observer = new IntersectionObserver(entries => {
    visible = entries[entries.length - 1].isIntersecting
    if (!visible && !expanded.value) clear()
    if (visible && !failed.value && !request) void load()
  })
  observer.observe(container.value!)
})
onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('keydown', close)
  clear()
})
</script>
