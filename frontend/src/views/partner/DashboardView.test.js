import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
import { api } from '../../api/client.js'
import DashboardView from './DashboardView.vue'

const totals = (currency, over = {}) => ({ currency, pending: 0, payable: 0, in_payout: 0, paid: 0, blocked: 0, ...over })
const stats = (commission) => ({ data: { clicks: 12, customers: 3, commission } })

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(DashboardView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}

beforeEach(() => vi.clearAllMocks())
afterEach(() => vi.useRealTimers())

describe('DashboardView', () => {
  it('shows totals per status and currency', async () => {
    api.GET.mockResolvedValue(stats([
      totals('eur', { pending: 1000, payable: 2000, in_payout: 3000, paid: 4000, blocked: 5000 }),
      totals('usd', { paid: 700 }),
    ]))
    const w = await mountView()
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('EUR')
    for (const money of ['€10.00', '€20.00', '€30.00', '€40.00', '€50.00']) expect(rows[0].text()).toContain(money)
    expect(rows[1].text()).toContain('USD')
    expect(rows[1].text()).toContain('$7.00')
    expect(w.text()).toContain('12')
  })

  it('shows negative payable', async () => {
    api.GET.mockResolvedValue(stats([totals('eur', { payable: -2500 })]))
    const w = await mountView()
    const negative = w.findAll('td span').find((s) => s.text().includes('25.00'))
    expect(negative.text()).toContain('-')
    expect(negative.classes()).toContain('text-danger')
  })

  it('date range defaults to last 30 days', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-11-24T10:00:00Z'))
    api.GET.mockResolvedValue(stats([]))
    const w = await mountView()
    const [from, to] = w.findAll('input[type=date]')
    expect(from.element.value).toBe('2026-10-25')
    expect(to.element.value).toBe('2026-11-24')
    // `to` is exclusive in the API, so the chosen last day is sent as the next day.
    expect(api.GET).toHaveBeenCalledWith('/v1/me/stats', { params: { query: { from: '2026-10-25T00:00:00Z', to: '2026-11-25T00:00:00Z' } } })
  })

  it('reloads when the range changes', async () => {
    api.GET.mockResolvedValue(stats([]))
    const w = await mountView()
    await w.findAll('input[type=date]')[0].setValue('2026-01-01')
    await flushPromises()
    expect(api.GET).toHaveBeenLastCalledWith('/v1/me/stats', expect.objectContaining({ params: { query: expect.objectContaining({ from: '2026-01-01T00:00:00Z' }) } }))
  })

  it('ignores a stale response that resolves after a newer one', async () => {
    let resolveOld
    api.GET.mockImplementationOnce(() => new Promise((r) => { resolveOld = r }))
    const pinia = createPinia()
    setActivePinia(pinia)
    const w = mount(DashboardView, { global: { plugins: [pinia] } })
    api.GET.mockResolvedValue(stats([totals('usd', { paid: 700 })]))
    await w.findAll('input[type=date]')[0].setValue('2026-01-01')
    await flushPromises()
    resolveOld(stats([totals('eur', { paid: 100 })]))
    await flushPromises()
    expect(w.text()).toContain('$7.00')
    expect(w.text()).not.toContain('€1.00')
  })

  it('offers a retry when loading fails', async () => {
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' } })
    const w = await mountView()
    expect(w.get('[role=alert]').exists()).toBe(true)
    api.GET.mockResolvedValue(stats([]))
    await w.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(w.find('[role=alert]').exists()).toBe(false)
  })
})
