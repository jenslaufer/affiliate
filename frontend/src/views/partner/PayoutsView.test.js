import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({ RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }))
import { api } from '../../api/client.js'
import PayoutsView from './PayoutsView.vue'

const payout = (id, over = {}) => ({
  id, period: '2026-10', credit_note_number: `GS-${id}`,
  net: { amount: 10000, currency: 'eur' }, gross: { amount: 11900, currency: 'eur' }, ...over,
})

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(PayoutsView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}

beforeEach(() => vi.clearAllMocks())

describe('PayoutsView', () => {
  it('lists credit notes with a link to each and loads more', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [payout('a', { paid_at: '2026-11-05T00:00:00Z' })], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ data: { items: [payout('b')] } })
    const w = await mountView()
    expect(w.get('a').attributes('href')).toBe('/payouts/a')
    expect(w.text()).toContain('GS-a')
    expect(w.text()).toContain('€119.00')
    await w.findAll('button').find((b) => b.text() === 'Load more').trigger('click')
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(2)
    expect(api.GET).toHaveBeenLastCalledWith('/v1/me/payouts', { params: { query: { cursor: 'c1' } } })
  })

  it('empty state', async () => {
    api.GET.mockResolvedValue({ data: { items: [] } })
    expect((await mountView()).text()).toContain('No payouts yet')
  })
})
