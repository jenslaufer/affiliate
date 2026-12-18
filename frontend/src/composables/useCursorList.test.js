import { describe, it, expect, vi } from 'vitest'
import { useCursorList } from './useCursorList.js'

describe('useCursorList', () => {
  it('ignores a second load() while one is in flight', async () => {
    let resolve
    const fetchPage = vi.fn(() => new Promise((r) => { resolve = r }))
    const list = useCursorList(fetchPage)
    const first = list.load()
    const second = list.load()
    resolve({ data: { items: [{ id: 'a' }], next_cursor: 'c1' } })
    await Promise.all([first, second])
    expect(fetchPage).toHaveBeenCalledTimes(1)
    expect(list.items.value.map((i) => i.id)).toEqual(['a'])
  })

  it('treats an empty next_cursor string as another page, only absence ends the list', async () => {
    const list = useCursorList(vi.fn().mockResolvedValue({ data: { items: [], next_cursor: '' } }))
    await list.load()
    expect(list.hasMore()).toBe(true)
    const done = useCursorList(vi.fn().mockResolvedValue({ data: { items: [] } }))
    await done.load()
    expect(done.hasMore()).toBe(false)
    const nulled = useCursorList(vi.fn().mockResolvedValue({ data: { items: [], next_cursor: null } }))
    await nulled.load()
    expect(nulled.hasMore()).toBe(false)
  })

  it('repeats the same page after a failure', async () => {
    const fetchPage = vi.fn()
      .mockResolvedValueOnce({ data: { items: [{ id: 'a' }], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ error: { code: 'internal' } })
      .mockResolvedValueOnce({ data: { items: [{ id: 'b' }] } })
    const list = useCursorList(fetchPage)
    await list.load()
    await list.load()
    expect(list.failed.value).toBe(true)
    await list.load()
    expect(fetchPage.mock.calls.map((c) => c[0])).toEqual([undefined, 'c1', 'c1'])
    expect(list.items.value.map((i) => i.id)).toEqual(['a', 'b'])
  })

  it('reset() empties the list and drops a response still in flight', async () => {
    let resolve
    const fetchPage = vi.fn()
      .mockReturnValueOnce(new Promise((r) => { resolve = r }))
      .mockResolvedValueOnce({ data: { items: [{ id: 'new' }] } })
    const list = useCursorList(fetchPage)
    const stale = list.load()
    list.reset()
    await list.load()
    resolve({ data: { items: [{ id: 'old' }], next_cursor: 'c9' } })
    await stale
    expect(list.items.value.map((i) => i.id)).toEqual(['new'])
    expect(list.hasMore()).toBe(false)
    expect(fetchPage.mock.calls.map((c) => c[0])).toEqual([undefined, undefined])
  })

  it('resets loading and flags failure when the fetch throws, and retries', async () => {
    const fetchPage = vi.fn()
      .mockRejectedValueOnce(new TypeError('network'))
      .mockResolvedValueOnce({ data: { items: [{ id: 'a' }] } })
    const list = useCursorList(fetchPage)
    await list.load()
    expect(list.loading.value).toBe(false)
    expect(list.failed.value).toBe(true)
    await list.load()
    expect(list.failed.value).toBe(false)
    expect(list.items.value.map((i) => i.id)).toEqual(['a'])
  })
})
