import { describe, expect, it, vi } from 'vitest'
import { createImageCache } from '../imageCache'

function deferred() {
  let resolve!: (blob: Blob) => void
  const promise = new Promise<Blob>(done => { resolve = done })
  return { promise, resolve }
}

describe('workbench image cache', () => {
  it('shares the active read even when the original card scrolls away', async () => {
    const read = deferred()
    const download = vi.fn((_id: string, _signal: AbortSignal) => read.promise)
    const cache = createImageCache(download)
    const card = new AbortController()
    const first = cache.get('a', card.signal)
    card.abort()
    expect(cache.get('a')).toBe(first)
    expect(download.mock.calls[0][1].aborted).toBe(false)
    const file = new Blob(['content'])
    read.resolve(file)
    expect(await first).toBe(file)
    expect(await cache.get('a')).toBe(file)
    expect(download).toHaveBeenCalledTimes(1)
  })

  it.each([true, false])('makes room for visible images when the queue fills (leave first: %s)', async leaveFirst => {
    const pending = Array.from({ length: 5 }, deferred)
    const download = vi.fn((id: string, _signal: AbortSignal) => pending[Number(id)].promise)
    const cache = createImageCache(download)
    const cards = Array.from({ length: 4 }, () => new AbortController())
    const original = cards.map((card, i) => cache.get(String(i), card.signal))
    const reference = new AbortController()
    expect(cache.get('0', reference.signal)).toBe(original[0])
    expect(cache.get('1')).toBe(original[1]) // 正在主动下载
    if (leaveFirst) cards.forEach(card => card.abort())
    const visible = cache.get('4', new AbortController().signal)
    if (!leaveFirst) cards.forEach(card => card.abort())
    expect(download.mock.calls.map(([id]) => id)).toEqual(['0', '1', '2', '3', '4'])
    expect(download.mock.calls.map(([, signal]) => signal.aborted)).toEqual([false, false, true, false, false])
    await expect(original[2]).rejects.toMatchObject({ name: 'AbortError' })
    pending.forEach((read, i) => read.resolve(new Blob([String(i)])))
    await Promise.all([visible, original[0], original[1], original[3]])
    cache.close()
  })

  it('cancels abandoned reads after a grace period and ignores late responses after a restart', async () => {
    vi.useFakeTimers()
    try {
      const stale = deferred(), fresh = deferred()
      const download = vi.fn((_id: string, _signal: AbortSignal) => fresh.promise).mockReturnValueOnce(stale.promise)
      const cache = createImageCache(download)
      const card = new AbortController()
      const first = cache.get('a', card.signal)
      card.abort()
      vi.advanceTimersByTime(999)
      expect(download.mock.calls[0][1].aborted).toBe(false)
      vi.advanceTimersByTime(1)
      await expect(first).rejects.toMatchObject({ name: 'AbortError' })
      expect(download.mock.calls[0][1].aborted).toBe(true)
      const next = cache.get('a')
      stale.resolve(new Blob(['late']))
      await stale.promise
      expect(cache.get('a')).toBe(next)
      const file = new Blob(['fresh'])
      fresh.resolve(file)
      expect(await next).toBe(file)
      expect(await cache.get('a')).toBe(file)
    } finally { vi.useRealTimers() }
  })

  it('evicts the least recently used file by byte size and drops failed reads', async () => {
    const download = vi.fn(async (id: string) => new Blob([id]))
    const cache = createImageCache(download, 4)
    await cache.get('aa'); await cache.get('bb'); await cache.get('aa'); await cache.get('cc')
    await cache.get('aa'); await cache.get('bb')
    expect(download.mock.calls.map(([id]) => id)).toEqual(['aa', 'bb', 'cc', 'bb'])
    cache.remove('bb')
    download.mockRejectedValueOnce(new Error('offline'))
    await expect(cache.get('bb')).rejects.toThrow('offline')
    expect((await cache.get('bb')).size).toBe(2)
    expect(download).toHaveBeenCalledTimes(6)
  })

  it('limits concurrency, cancels offscreen queued requests and deduplicates at dispatch', async () => {
    const read = deferred()
    const download = vi.fn((_id: string) => read.promise)
    const cache = createImageCache(download)
    const active = ['1', '2', '3', '4'].map(id => cache.get(id))
    const controller = new AbortController()
    const offscreen = cache.get('5', controller.signal)
    const visible = [cache.get('6'), cache.get('6')]
    expect(download).toHaveBeenCalledTimes(4)
    controller.abort()
    await expect(offscreen).rejects.toMatchObject({ name: 'AbortError' })
    read.resolve(new Blob(['file']))
    await Promise.all([...active, ...visible])
    expect(download.mock.calls.map(([id]) => id)).toEqual(['1', '2', '3', '4', '6'])
  })

  it('never restores an invalidated file from a late response and stops all reads on close', async () => {
    const read = deferred()
    const download = vi.fn((_id: string, _signal: AbortSignal) => read.promise)
    const cache = createImageCache(download)
    const old = cache.get('deleted')
    cache.remove('deleted')
    expect(download.mock.calls[0][1].aborted).toBe(true)
    const active = ['1', '2', '3', '4', '5'].map(id => cache.get(id))
    cache.close()
    read.resolve(new Blob(['late']))
    const results = await Promise.allSettled([old, ...active])
    expect(results.every(result => result.status === 'rejected')).toBe(true)
    expect(download.mock.calls.every(([, signal]) => signal.aborted)).toBe(true)
    await expect(cache.get('1')).rejects.toMatchObject({ name: 'AbortError' })
    expect(download).toHaveBeenCalledTimes(5)
  })
})
