import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({ RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }))
import { api } from '../../api/client.js'
import OverviewView from './OverviewView.vue'

const overview = {
  products: [{
    product: { id: 'pr1', name: 'Widget Pro', slug: 'widget' },
    totals: [{ currency: 'eur', pending: 1000, payable: 2000, in_payout: 0, paid: 3000, blocked: 500 }],
  }],
  negative_balances: [{ partner_id: 'p1', ref: 'anna', balance: { amount: -1500, currency: 'eur' } }],
  pending_applications: 3,
  attribution_misses: 4,
  blocked_referrals: 2,
}

async function mountView() {
  const w = mount(OverviewView)
  await flushPromises()
  return w
}
beforeEach(() => vi.clearAllMocks())

describe('OverviewView', () => {
  it('badges link to queues', async () => {
    api.GET.mockResolvedValue({ data: overview })
    const w = await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/overview')
    const link = (href) => w.get(`a[href="${href}"]`)
    expect(link('/admin/partners?status=applied').text()).toContain('3')
    expect(link('/admin/misses').text()).toContain('4')
    expect(link('/admin/referrals?blocked=true').text()).toContain('2')
  })

  it('shows product totals and negative balances', async () => {
    api.GET.mockResolvedValue({ data: overview })
    const text = (await mountView()).text()
    for (const part of ['Widget Pro', '€20.00', '€30.00', 'anna', '-€15.00']) expect(text).toContain(part)
  })

  it('offers a retry when loading fails', async () => {
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' } }).mockResolvedValueOnce({ data: overview })
    const w = await mountView()
    expect(w.get('[role=alert]').exists()).toBe(true)
    await w.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(w.find('[role=alert]').exists()).toBe(false)
    expect(w.text()).toContain('Widget Pro')
  })
})
