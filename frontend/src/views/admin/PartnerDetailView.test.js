import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const { confirm } = vi.hoisted(() => ({ confirm: vi.fn() }))
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn(), DELETE: vi.fn() } }))
vi.mock('../../composables/useConfirm.js', () => ({ useConfirm: () => ({ confirm }) }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: 'p1' } }),
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import PartnerDetailView from './PartnerDetailView.vue'

const products = [
  { id: 'pr1', name: 'Widget Pro', slug: 'widget' },
  { id: 'pr2', name: 'Gadget', slug: 'gadget' },
]
const partner = (over = {}) => ({
  id: 'p1', email: 'anna@x.test', ref: 'anna', status: 'active', terms_version: 'v1',
  has_payout_details: true, has_billing_details: true, created_at: '2026-11-01T10:00:00Z',
  rates: [], codes: [], ...over,
})

let current
function serve() {
  api.GET.mockImplementation(async (path) =>
    path === '/v1/admin/products' ? { data: products } : { data: current })
}

const mounted = []
async function mountView(over = {}) {
  current = partner(over)
  serve()
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(PartnerDetailView, { attachTo: document.body, global: { plugins: [pinia] } })
  mounted.push(w)
  await flushPromises()
  return w
}
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => vi.clearAllMocks())

const button = (label) => [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
const form = (name) => document.body.querySelector(`form[data-form=${name}]`)
const click = async (el) => { el.click(); await flushPromises() }
async function type(input, value) {
  input.value = value
  input.dispatchEvent(new Event('input'))
  await flushPromises()
}
async function submit(name) {
  form(name).dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}

describe('PartnerDetailView', () => {
  it('loads the partner and the products', async () => {
    await mountView({ rates: [{ product_id: 'pr1', kind: 'percent', value_bp: 2000, recurring: true }] })
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/partners/{id}', { params: { path: { id: 'p1' } } })
    expect(document.body.textContent).toContain('anna@x.test')
    expect(document.body.textContent).toContain('Widget Pro')
    expect(document.body.textContent).toContain('20%')
  })

  it('approves an applied partner', async () => {
    await mountView({ status: 'applied' })
    api.POST.mockResolvedValue({ data: partner({ status: 'active' }) })
    await click(button('Approve'))
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/partners/{id}/approve', { params: { path: { id: 'p1' } } })
    expect(button('Approve')).toBeUndefined()
    expect(button('Suspend')).toBeDefined()
  })

  it('suspend asks for mode', async () => {
    await mountView()
    api.POST.mockResolvedValue({ data: partner({ status: 'suspended', suspend_mode: 'all' }) })
    await click(button('Suspend'))

    const radios = [...document.body.querySelectorAll('input[type=radio]')]
    expect(radios.map((r) => r.value)).toEqual(['new_only', 'all'])
    expect(radios.some((r) => r.checked)).toBe(false)
    expect(document.body.textContent).toContain('existing customers keep earning')
    expect(document.body.textContent).toContain('all commission stops')
    const submitButton = () => [...document.body.querySelectorAll('[role=dialog] button')].find((b) => b.textContent.trim() === 'Suspend')
    expect(submitButton().disabled).toBe(true)
    expect(api.POST).not.toHaveBeenCalled()

    radios[1].click()
    await flushPromises()
    expect(submitButton().disabled).toBe(false)
    await click(submitButton())
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/partners/{id}/suspend', { params: { path: { id: 'p1' } }, body: { mode: 'all' } })
    expect(document.body.querySelector('[role=dialog]')).toBeNull()
    expect(button('Reactivate')).toBeDefined()
  })

  it('reopens the suspend dialog without the earlier choice', async () => {
    await mountView()
    await click(button('Suspend'))
    document.body.querySelector('input[value=new_only]').click()
    await flushPromises()
    await click(button('Cancel'))
    await click(button('Suspend'))
    expect([...document.body.querySelectorAll('input[type=radio]')].some((r) => r.checked)).toBe(false)
  })

  it('reject and suspend confirm', async () => {
    await mountView({ status: 'applied' })
    api.POST.mockResolvedValue({ data: partner({ status: 'rejected' }) })
    confirm.mockResolvedValueOnce(false)
    await click(button('Reject'))
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(api.POST).not.toHaveBeenCalled()
    confirm.mockResolvedValueOnce(true)
    await click(button('Reject'))
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/partners/{id}/reject', { params: { path: { id: 'p1' } } })
  })

  it('shows the problem of a failed action and keeps the status', async () => {
    await mountView({ status: 'suspended', suspend_mode: 'new_only' })
    api.POST.mockResolvedValue({ error: { code: 'stripe_unavailable' } })
    await click(button('Reactivate'))
    expect(document.body.querySelector('[role=alert]').textContent).toContain('Stripe is unavailable')
    expect(button('Reactivate')).toBeDefined()
  })

  it('disables the status actions while one runs', async () => {
    await mountView({ status: 'applied' })
    let finish
    api.POST.mockReturnValue(new Promise((r) => { finish = r }))
    await click(button('Approve'))
    expect(button('Approve').disabled).toBe(true)
    expect(button('Reject').disabled).toBe(true)
    finish({ error: { code: 'internal' } })
    await flushPromises()
    expect(button('Approve').disabled).toBe(false)
  })

  it('rate override form validates bp 0..10000', async () => {
    await mountView()
    api.PUT.mockResolvedValue({ data: partner({ rates: [{ product_id: 'pr1', kind: 'percent', value_bp: 1500, recurring: true }] }) })
    const [product] = form('rate').querySelectorAll('select')
    product.value = 'pr1'
    product.dispatchEvent(new Event('change'))
    const value = () => form('rate').querySelector('input')
    for (const bad of ['10001', '-1', '', '12.5', 'abc']) {
      await type(value(), bad)
      await submit('rate')
      expect(api.PUT).not.toHaveBeenCalled()
      expect(form('rate').querySelector('[id$=-error]')).not.toBeNull()
    }
    await type(value(), '1500')
    await submit('rate')
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/partners/{id}/rates/{productId}', {
      params: { path: { id: 'p1', productId: 'pr1' } },
      body: { kind: 'percent', value_bp: 1500, recurring: true },
    })
    expect(document.body.textContent).toContain('15%')
  })

  it('requires a product for the rate override', async () => {
    await mountView()
    await type(form('rate').querySelector('input'), '1500')
    await submit('rate')
    expect(api.PUT).not.toHaveBeenCalled()
  })

  it('sets a fixed rate in major units', async () => {
    await mountView()
    api.PUT.mockResolvedValue({ data: partner() })
    const [product, kind] = form('rate').querySelectorAll('select')
    product.value = 'pr2'
    product.dispatchEvent(new Event('change'))
    kind.value = 'fixed'
    kind.dispatchEvent(new Event('change'))
    await flushPromises()
    const [amount, currency] = form('rate').querySelectorAll('input')
    await type(amount, '12.50')
    await type(currency, 'eur')
    await submit('rate')
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/partners/{id}/rates/{productId}', {
      params: { path: { id: 'p1', productId: 'pr2' } },
      body: { kind: 'fixed', value_amount: { amount: 1250, currency: 'eur' }, recurring: true },
    })
  })

  it('removes an override after confirming', async () => {
    await mountView({ rates: [{ product_id: 'pr1', kind: 'percent', value_bp: 2000, recurring: true }] })
    api.DELETE.mockResolvedValue({ data: partner() })
    confirm.mockResolvedValueOnce(false)
    await click(button('Remove override'))
    expect(api.DELETE).not.toHaveBeenCalled()
    confirm.mockResolvedValueOnce(true)
    await click(button('Remove override'))
    expect(api.DELETE).toHaveBeenCalledWith('/v1/admin/partners/{id}/rates/{productId}', {
      params: { path: { id: 'p1', productId: 'pr1' } },
    })
    expect(button('Remove override')).toBeUndefined()
  })

  it('create code shows product_has_no_coupon', async () => {
    await mountView()
    api.POST.mockResolvedValue({ error: { code: 'product_has_no_coupon' } })
    const select = form('code').querySelector('select')
    select.value = 'pr2'
    select.dispatchEvent(new Event('change'))
    await type(form('code').querySelector('input'), 'ANNA10')
    await submit('code')
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/partners/{id}/codes', {
      params: { path: { id: 'p1' } }, body: { product_id: 'pr2', code: 'ANNA10' },
    })
    expect(form('code').querySelector('[role=alert]').textContent).toContain('The product has no coupon.')
  })

  it('adds a created code to the list', async () => {
    await mountView()
    api.POST.mockResolvedValue({ data: { id: 'c1', product_id: 'pr1', code: 'ANNA10', active: true } })
    const select = form('code').querySelector('select')
    select.value = 'pr1'
    select.dispatchEvent(new Event('change'))
    await type(form('code').querySelector('input'), 'ANNA10')
    await submit('code')
    expect(document.body.textContent).toContain('ANNA10')
  })

  it('tax form saves vat_rate_bp from percent input', async () => {
    await mountView()
    api.PUT.mockResolvedValue({ data: partner({ vat_rate_bp: 1900 }) })
    await type(form('tax').querySelector('input'), '19')
    await submit('tax')
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/partners/{id}/tax', {
      params: { path: { id: 'p1' } }, body: { vat_rate_bp: 1900 },
    })
  })

  it('tax form accepts a decimal comma, sends the note, and rejects bad rates', async () => {
    await mountView({ vat_rate_bp: 700, tax_note: 'old' })
    expect(form('tax').querySelector('input').value).toBe('7')
    api.PUT.mockResolvedValue({ data: partner({ vat_rate_bp: 1950 }) })
    const [rate, note] = form('tax').querySelectorAll('input')
    expect(note.value).toBe('old')
    await type(rate, '-1')
    await submit('tax')
    await type(rate, 'x')
    await submit('tax')
    await type(rate, '101')
    await submit('tax')
    expect(api.PUT).not.toHaveBeenCalled()
    await type(rate, '19,5')
    await type(note, 'Reverse charge')
    await submit('tax')
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/partners/{id}/tax', {
      params: { path: { id: 'p1' } }, body: { vat_rate_bp: 1950, tax_note: 'Reverse charge' },
    })
  })

  it('shows not found for an unknown partner', async () => {
    current = null
    api.GET.mockImplementation(async (path) =>
      path === '/v1/admin/products' ? { data: products } : { error: { code: 'not_found' }, response: { status: 404 } })
    const w = mount(PartnerDetailView, { attachTo: document.body, global: { plugins: [createPinia()] } })
    mounted.push(w)
    await flushPromises()
    expect(document.body.textContent).toContain('Partner not found')
  })
})
