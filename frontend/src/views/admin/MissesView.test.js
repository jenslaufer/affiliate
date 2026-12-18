import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
import { api } from '../../api/client.js'
import MissesView from './MissesView.vue'

const miss = (id, over = {}) => ({
  id, product_id: 'pr1', invoice_id: `in_${id}`, reason: 'click_expired',
  amount: { amount: 4900, currency: 'eur' }, created_at: '2026-11-01T10:00:00Z', ...over,
})
async function mountView() {
  const w = mount(MissesView)
  await flushPromises()
  return w
}
beforeEach(() => vi.clearAllMocks())

describe('MissesView', () => {
  it('lists misses with reason and amount', async () => {
    api.GET.mockResolvedValue({ data: { items: [miss('a'), miss('b', { reason: 'unknown_code' })] } })
    const w = await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/attribution-misses', { params: { query: {} } })
    const text = w.text()
    for (const part of ['in_a', '€49.00', 'The click had expired.', 'The code is unknown.']) expect(text).toContain(part)
  })

  it('paginates and shows the empty state', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [miss('a')], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ data: { items: [miss('b')] } })
    const w = await mountView()
    await w.findAll('button').find((b) => b.text() === 'Load more').trigger('click')
    await flushPromises()
    expect(api.GET).toHaveBeenNthCalledWith(2, '/v1/admin/attribution-misses', { params: { query: { cursor: 'c1' } } })
    expect(w.findAll('tbody tr')).toHaveLength(2)

    api.GET.mockResolvedValue({ data: { items: [] } })
    expect((await mountView()).text()).toContain('No attribution misses')
  })
})
