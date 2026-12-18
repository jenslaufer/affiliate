import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { PUT: vi.fn(), GET: vi.fn() } }))
import { api } from '../../api/client.js'
import { useToastStore } from '../../stores/toast.js'
import { useMeStore } from '../../stores/me.js'
import SettingsView from './SettingsView.vue'

const meWith = (payout, billing) => ({
  partner: { status: 'active', has_payout_details: payout, has_billing_details: billing },
  is_admin: false, current_terms_version: 'v1',
})

async function mountView({ payout = false, billing = false } = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useMeStore().me = meWith(payout, billing)
  const w = mount(SettingsView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}
const payoutForm = (w) => w.get('form[data-form=payout]')
async function fillPayout(w, { holder = 'Anna', iban = 'DE00', bic = '' } = {}) {
  const [h, i, b] = payoutForm(w).findAll('input')
  await h.setValue(holder)
  await i.setValue(iban)
  await b.setValue(bic)
  await payoutForm(w).trigger('submit')
  await flushPromises()
}

beforeEach(() => vi.clearAllMocks())

describe('SettingsView', () => {
  it('IBAN error from API', async () => {
    api.PUT.mockResolvedValue({ error: { code: 'invalid_iban' }, response: { status: 422 } })
    const w = await mountView()
    await fillPayout(w)
    const iban = payoutForm(w).findAll('input')[1]
    expect(iban.attributes('aria-invalid')).toBe('true')
    expect(payoutForm(w).text()).toContain('The IBAN is invalid.')
  })

  it.each([
    ['invalid_bic', 2, 'The BIC is invalid.'],
    ['invalid_account_holder', 0, 'The account holder is invalid.'],
  ])('%s is shown at its field', async (code, index, message) => {
    api.PUT.mockResolvedValue({ error: { code } })
    const w = await mountView()
    await fillPayout(w)
    expect(payoutForm(w).findAll('input')[index].attributes('aria-invalid')).toBe('true')
    expect(payoutForm(w).text()).toContain(message)
  })

  it('warns when payout data missing', async () => {
    const w = await mountView()
    expect(w.get('[data-testid=payout-warning]').text()).toContain('held')
  })

  it('warns when only the billing data is missing', async () => {
    const w = await mountView({ payout: true, billing: false })
    expect(w.find('[data-testid=payout-warning]').exists()).toBe(true)
  })

  it('shows no warning when both are stored', async () => {
    const w = await mountView({ payout: true, billing: true })
    expect(w.find('[data-testid=payout-warning]').exists()).toBe(false)
  })

  it('sends the payout details, drops an empty BIC, toasts, reloads me and clears the warning', async () => {
    api.PUT.mockResolvedValue({ data: { id: 'p' } })
    api.GET.mockResolvedValue({ data: meWith(true, true) })
    const w = await mountView()
    await fillPayout(w)
    expect(api.GET).toHaveBeenCalledWith('/v1/me')
    expect(api.PUT).toHaveBeenCalledWith('/v1/me/payout-details', { body: { account_holder: 'Anna', iban: 'DE00' } })
    expect(useToastStore().toasts[0].type).toBe('success')
    expect(w.find('[data-testid=payout-warning]').exists()).toBe(false)
  })

  it('saves billing details', async () => {
    api.PUT.mockResolvedValue({ data: { id: 'p' } })
    const w = await mountView()
    const form = w.get('form[data-form=billing]')
    const inputs = form.findAll('input[type=text]')
    const values = ['Anna GmbH', 'Weg 2', '', '20095', 'Hamburg', 'de', '', '']
    for (const [i, v] of values.entries()) await inputs[i].setValue(v)
    await form.trigger('submit')
    await flushPromises()
    expect(api.PUT).toHaveBeenCalledWith('/v1/me/billing-details', {
      body: {
        legal_name: 'Anna GmbH', address_line1: 'Weg 2', postal_code: '20095', city: 'Hamburg',
        country: 'DE', small_business: false,
      },
    })
  })

  it('shows a general billing error', async () => {
    api.PUT.mockResolvedValue({ error: { code: 'internal' } })
    const w = await mountView()
    await w.get('form[data-form=billing]').trigger('submit')
    await flushPromises()
    expect(w.get('form[data-form=billing] [role=alert]').text()).toContain('Internal error')
  })
})
