import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: 'po1' } }),
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import PayoutDetailView from './PayoutDetailView.vue'

const payout = {
  id: 'po1', partner_id: 'p', issuer_id: 'i', period: '2026-10', credit_note_number: 'GS-2026-0007',
  net: { amount: 10000, currency: 'eur' }, vat_rate_bp: 1900,
  vat_amount: { amount: 1900, currency: 'eur' }, gross: { amount: 11900, currency: 'eur' },
  tax_note: 'Reverse charge applies.',
  issuer: { legal_name: 'Acme GmbH', address_line1: 'Hauptstr. 1', postal_code: '10115', city: 'Berlin', country: 'DE', vat_id: 'DE123', credit_note_prefix: 'GS' },
  partner_billing: { legal_name: 'Anna Partner', address_line1: 'Weg 2', postal_code: '20095', city: 'Hamburg', country: 'DE', small_business: false },
  partner_payout: { account_holder: 'Anna Partner', iban: 'DE89370400440532013000' },
  entries_count: 4, created_at: '2026-11-01T00:00:00Z',
}

async function mountView(result) {
  api.GET.mockResolvedValue(result)
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(PayoutDetailView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}

beforeEach(() => vi.clearAllMocks())

describe('PayoutDetailView', () => {
  it('shows credit-note fields', async () => {
    const w = await mountView({ data: payout })
    expect(api.GET).toHaveBeenCalledWith('/v1/me/payouts/{id}', { params: { path: { id: 'po1' } } })
    const text = w.text()
    for (const part of [
      'GS-2026-0007', 'Acme GmbH', 'Hauptstr. 1', 'Berlin', 'DE123',
      'Anna Partner', 'Hamburg', '€100.00', '19%', '€19.00', '€119.00', 'Reverse charge applies.',
    ]) expect(text).toContain(part)
  })

  it('prints through the browser', async () => {
    const print = (window.print = vi.fn())
    const w = await mountView({ data: payout })
    await w.get('button').trigger('click')
    expect(print).toHaveBeenCalled()
  })

  it('shows not found for an unknown payout', async () => {
    const w = await mountView({ error: { code: 'not_found' } })
    expect(w.get('[role=alert]').text()).toContain('Not found.')
  })
})
