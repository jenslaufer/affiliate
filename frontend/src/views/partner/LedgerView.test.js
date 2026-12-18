import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
import { api } from '../../api/client.js'
import LedgerView from './LedgerView.vue'

const entry = (id, over = {}) => ({
  id, partner_id: 'p', product_id: 'pr', kind: 'commission', status: 'payable',
  amount: { amount: 1000, currency: 'eur' }, earned_at: '2026-11-01T10:00:00Z', hold_until: '2026-12-01T10:00:00Z', ...over,
})

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(LedgerView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}
const loadMore = (w) => w.findAll('button').find((b) => b.text() === 'Load more')

beforeEach(() => vi.clearAllMocks())

describe('LedgerView', () => {
  it('paginates', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [entry('a')], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ data: { items: [entry('b')], next_cursor: 'c2' } })
      .mockResolvedValueOnce({ data: { items: [entry('c', { amount: { amount: -300, currency: 'eur' }, kind: 'reversal' })] } })
    const w = await mountView()
    expect(w.findAll('tbody tr')).toHaveLength(1)
    await loadMore(w).trigger('click')
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(2)
    await loadMore(w).trigger('click')
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(3)
    expect(loadMore(w)).toBeUndefined()
    expect(api.GET).toHaveBeenNthCalledWith(1, '/v1/me/ledger', { params: { query: {} } })
    expect(api.GET).toHaveBeenNthCalledWith(2, '/v1/me/ledger', { params: { query: { cursor: 'c1' } } })
    expect(api.GET).toHaveBeenNthCalledWith(3, '/v1/me/ledger', { params: { query: { cursor: 'c2' } } })
  })

  // 120 entries, as the plan's Review Focus names; 25 pages ran past 5 s under full-suite load.
  it('keeps earlier pages, with no duplicate rows, across a very long list', async () => {
    const pages = 6
    const perPage = 20
    for (let p = 0; p < pages; p++) {
      const items = Array.from({ length: perPage }, (_, i) => entry(`e-${p}-${i}`, { note: `note-${p}-${i}` }))
      api.GET.mockResolvedValueOnce({ data: { items, next_cursor: p < pages - 1 ? `c${p}` : undefined } })
    }
    const w = await mountView()
    while (loadMore(w)) {
      await loadMore(w).trigger('click')
      await flushPromises()
    }
    const notes = w.findAll('tbody tr').map((r) => r.text())
    expect(notes).toHaveLength(pages * perPage)
    expect(new Set(notes).size).toBe(pages * perPage)
    expect(notes[0]).toContain('note-0-0')
    expect(notes.at(-1)).toContain(`note-${pages - 1}-${perPage - 1}`)
  })

  it('empty state', async () => {
    api.GET.mockResolvedValue({ data: { items: [] } })
    const w = await mountView()
    expect(w.find('tbody tr').exists()).toBe(true)
    expect(w.text()).toContain('No entries yet')
    expect(loadMore(w)).toBeUndefined()
  })

  it('keeps the loaded rows when a further page fails', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [entry('a')], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ error: { code: 'internal' } })
    const w = await mountView()
    await loadMore(w).trigger('click')
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.get('[role=alert]').exists()).toBe(true)
  })
})
