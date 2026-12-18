import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('../api/client.js', () => ({ api: { GET: vi.fn() } }))

// The module caches state; re-import fresh per test.
async function fresh() {
  vi.resetModules()
  const mod = await import('./programFilter.js')
  const { api } = await import('../api/client.js')
  return { ...mod, api }
}

const list = [{ id: 'a', slug: 'acme', name: 'Acme' }, { id: 'b', slug: 'bext', name: 'Bext' }]

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
})

describe('programFilter', () => {
  it('setSelected updates the ref, persists it, and builds the query', async () => {
    const { selected, setSelected, programQuery } = await fresh()
    expect(selected.value).toBe('')
    expect(programQuery.value).toEqual({})
    setSelected('acme')
    expect(selected.value).toBe('acme')
    expect(localStorage.getItem('admin.program')).toBe('acme')
    expect(programQuery.value).toEqual({ program: 'acme' })
    setSelected('')
    expect(localStorage.getItem('admin.program')).toBeNull()
  })

  it('reads the persisted selection on load', async () => {
    localStorage.setItem('admin.program', 'bext')
    const { selected } = await fresh()
    expect(selected.value).toBe('bext')
  })

  it('ensurePrograms fetches once and shares concurrent calls', async () => {
    const { ensurePrograms, programs, loaded, api } = await fresh()
    api.GET.mockResolvedValue({ data: list })
    const [a, b] = await Promise.all([ensurePrograms(), ensurePrograms()])
    expect(api.GET).toHaveBeenCalledTimes(1)
    expect(a).toEqual(list)
    expect(b).toEqual(list)
    expect(programs.value).toEqual(list)
    expect(loaded.value).toBe(true)
    await ensurePrograms() // cached, no further fetch
    expect(api.GET).toHaveBeenCalledTimes(1)
  })

  it('loadPrograms drops a selection no program matches', async () => {
    localStorage.setItem('admin.program', 'gone')
    const { loadPrograms, selected, api } = await fresh()
    api.GET.mockResolvedValue({ data: list })
    await loadPrograms()
    expect(selected.value).toBe('')
  })

  it('ensurePrograms rejects and allows a retry after a failed fetch', async () => {
    const { ensurePrograms, loaded, api } = await fresh()
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' } })
    await expect(ensurePrograms()).rejects.toBeTruthy()
    expect(loaded.value).toBe(false)
    api.GET.mockResolvedValueOnce({ data: list })
    await expect(ensurePrograms()).resolves.toEqual(list)
  })
})
