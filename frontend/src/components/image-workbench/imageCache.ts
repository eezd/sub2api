import { inject, onBeforeUnmount, provide, ref, watch, type InjectionKey } from 'vue'
import { useAuthStore } from '@/stores/auth'

type Download = (id: string, signal: AbortSignal) => Promise<Blob>
const maxConcurrent = 4
const offscreenGraceMs = 1000
const cacheKey: InjectionKey<ReturnType<typeof createImageCache>> = Symbol('workbenchImages')

function newRead(id: string) {
  let resolve!: (blob: Blob) => void
  let reject!: (reason: unknown) => void
  const request = new Promise<Blob>((done, fail) => { resolve = done; reject = fail })
  return {
    id, request, resolve, reject, controller: new AbortController(),
    viewers: new Map<AbortSignal, () => void>(), downloading: false,
    expiry: undefined as ReturnType<typeof setTimeout> | undefined
  }
}
type ImageRead = ReturnType<typeof newRead>

// 只缓存压缩文件。组件各自管理可见图片的对象 URL，离开视区即可释放解码资源。
export function createImageCache(download: Download, maxBytes = 64 * 1024 * 1024) {
  const blobs = new Map<string, Blob>()
  const reads = new Map<string, ImageRead>()
  const active = new Set<ImageRead>()
  const closed = ref(false)
  let bytes = 0

  function evict(id: string) {
    const blob = blobs.get(id)
    if (blob) { bytes -= blob.size; blobs.delete(id) }
  }
  function put(id: string, blob: Blob) {
    if (closed.value || blob.size > maxBytes) return
    evict(id)
    blobs.set(id, blob)
    bytes += blob.size
    for (const key of blobs.keys()) {
      if (bytes <= maxBytes && blobs.size <= 64) break
      evict(key)
    }
  }
  function release(read: ImageRead) {
    clearTimeout(read.expiry)
    for (const [signal, leave] of read.viewers) signal.removeEventListener('abort', leave)
    reads.delete(read.id)
    active.delete(read)
  }
  function cancel(read: ImageRead) {
    release(read)
    read.controller.abort()
    read.reject(new DOMException('图片请求已取消', 'AbortError'))
  }
  async function start(read: ImageRead) {
    active.add(read)
    const { signal } = read.controller
    try {
      const blob = await download(read.id, signal)
      if (signal.aborted) return
      put(read.id, blob)
      read.resolve(blob)
    } catch (error) {
      read.reject(error)
    } finally {
      // 被取消的旧请求可能晚于同 ID 的新请求结束。
      if (reads.get(read.id) === read) {
        release(read)
        schedule()
      }
    }
  }
  function unused(read: ImageRead) { return !read.downloading && !read.viewers.size }
  function schedule() {
    if (closed.value) return
    for (const read of reads.values()) {
      if (active.has(read)) continue
      if (active.size >= maxConcurrent) {
        const idle = [...active].find(unused)
        if (!idle) return
        cancel(idle)
      }
      void start(read)
    }
  }
  function get(id: string, signal?: AbortSignal): Promise<Blob> {
    if (closed.value || signal?.aborted) return Promise.reject(new DOMException('图片请求已取消', 'AbortError'))
    const blob = blobs.get(id)
    if (blob) {
      blobs.delete(id)
      blobs.set(id, blob)
      return Promise.resolve(blob)
    }
    const read = reads.get(id) ?? newRead(id)
    reads.set(id, read)
    clearTimeout(read.expiry)
    if (!signal) {
      // 用户点击下载后，即使所有预览都已离屏也要保留请求。
      read.downloading = true
    } else if (!read.viewers.has(signal)) {
      const leave = () => {
        read.viewers.delete(signal)
        if (!unused(read)) return
        if (!active.has(read)) cancel(read)
        else read.expiry = setTimeout(() => cancel(read), offscreenGraceMs)
        // 有可见图片排队时，立即让出名额，不等宽限期结束。
        schedule()
      }
      read.viewers.set(signal, leave)
      signal.addEventListener('abort', leave, { once: true })
    }
    schedule()
    return read.request
  }
  function remove(id: string) {
    const read = reads.get(id)
    if (read) cancel(read)
    evict(id)
    schedule()
  }
  function close() {
    closed.value = true
    for (const read of reads.values()) cancel(read)
    blobs.clear()
    bytes = 0
  }
  return { get, put, remove, close, closed }
}

// 管理员与用户各自提供页面级实例，不跨页面、账号或权限复用私有图片。
export function provideImageCache(download: Download) {
  const auth = useAuthStore()
  const cache = createImageCache(download)
  provide(cacheKey, cache)
  // 身份变化时连同旧任务、表单、轮询和管理员路由权限一起重新初始化。
  let reloading = false
  function reloadSession() {
    if (reloading) return
    reloading = true
    cache.close()
    window.location.reload()
  }
  watch([() => auth.user?.id, () => auth.user?.role], ([id]) => {
    if (!id) cache.close() // 本标签页退出由登录流程负责跳转。
    else reloadSession()
  }, { flush: 'sync' })
  function onStorage(event: StorageEvent) {
    if (event.key === null || (event.key === 'auth_token' && !event.newValue)) reloadSession()
    if (event.key !== 'auth_user') return
    try {
      const user = JSON.parse(event.newValue ?? 'null')
      if (user?.id !== auth.user?.id || user?.role !== auth.user?.role) reloadSession()
    } catch { reloadSession() }
  }
  window.addEventListener('storage', onStorage)
  onBeforeUnmount(() => {
    window.removeEventListener('storage', onStorage)
    cache.close()
  })
  return cache
}

export function useImageCache() {
  return inject(cacheKey)!
}
