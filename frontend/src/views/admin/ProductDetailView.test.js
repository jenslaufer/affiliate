import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const route = vi.hoisted(() => ({ params: { id: 'pr1' } }))
const router = vi.hoisted(() => ({ replace: vi.fn() }))
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn() } }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import ProductDetailView from './ProductDetailView.vue'

const product = {
  id: 'pr1', slug: 'widget', name: 'Widget Pro', issuer_id: 'i1', stripe_account: 'main', app_key: 'widget',
  price_ids: ['price_1'], stripe_coupon_id: 'cp1', cookie_days: 30, hold_days: 14,
  allowed_origins: ['https://a.test'], landing_url: 'https://a.test/widget', active: true,
}
const issuers = [{ id: 'i1', legal_name: 'Acme GmbH' }]
const rules = [
  { id: 'r2', kind: 'fixed', value_amount: { amount: 500, currency: 'eur' }, recurring: false, valid_from: '2026-06-01T00:00:00Z' },
  { id: 'r1', kind: 'percent', value_bp: 2000, recurring: true, cap_months: 12, valid_from: '2026-01-01T00:00:00Z' },
]

function serve({ list = [product], ruleList = rules } = {}) {
  api.GET.mockImplementation(async (path) => {
    if (path === '/v1/admin/products') return { data: list }
    if (path === '/v1/admin/issuers') return { data: issuers }
    if (path === '/v1/admin/products/{id}/rules') return { data: ruleList }
    throw new Error(`unexpected ${path}`)
  })
}
const mounted = []
async function mountView(id = 'pr1') {
  route.params = id ? { id } : {}
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(ProductDetailView, { attachTo: document.body, global: { plugins: [pinia] } })
  mounted.push(w)
  await flushPromises()
  return w
}
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => {
  vi.clearAllMocks()
  serve()
})

const button = (label) => [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
const form = (name) => document.body.querySelector(`form[data-form=${name}]`)
const labelEl = (scope, label) => [...scope.querySelectorAll('label')].find((l) => l.textContent.replace('*', '').trim() === label)
const field = (scope, label) => scope.querySelector(`[id="${labelEl(scope, label).htmlFor}"]`)
async function type(el, value) {
  el.value = value
  el.dispatchEvent(new Event('input'))
  el.dispatchEvent(new Event('change'))
  await flushPromises()
}
async function enter(el) {
  el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }))
  await flushPromises()
}
async function submit(name) {
  form(name).dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}
const today = new Date().toISOString().slice(0, 10)

describe('ProductDetailView', () => {
  it('product form edits price_ids and allowed_origins as tag lists', async () => {
    await mountView()
    const f = form('product')
    expect(f.textContent).toContain('price_1')
    expect(f.textContent).toContain('https://a.test')
    await type(field(f, 'Stripe price IDs'), 'price_2')
    await enter(field(f, 'Stripe price IDs'))
    button('Remove price_1').click()
    await flushPromises()
    await type(field(f, 'Allowed origins'), 'https://b.test')
    await enter(field(f, 'Allowed origins'))
    expect(f.textContent).toContain('price_2')
    expect(f.textContent).not.toContain('price_1')
    api.PUT.mockResolvedValue({ data: product })
    await submit('product')
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/products/{id}', {
      params: { path: { id: 'pr1' } },
      body: { ...product, id: undefined, price_ids: ['price_2'], allowed_origins: ['https://a.test', 'https://b.test'] },
    })
    expect(api.PUT.mock.calls[0][1].body).not.toHaveProperty('id')
  })

  it('product form shows unknown_stripe_account', async () => {
    await mountView()
    api.PUT.mockResolvedValue({ error: { code: 'unknown_stripe_account' } })
    await submit('product')
    expect(form('product').textContent).toContain('Unknown Stripe account.')
  })

  it('creates a product and opens its page', async () => {
    await mountView(null)
    const f = form('product')
    await submit('product')
    expect(api.POST).not.toHaveBeenCalled()
    await type(field(f, 'Slug'), 'gadget')
    await type(field(f, 'Name'), 'Gadget')
    await type(field(f, 'Issuer'), 'i1')
    await type(field(f, 'Stripe account'), 'main')
    await type(field(f, 'App key'), 'gadget')
    await type(field(f, 'Landing page URL'), 'https://a.test/gadget')
    api.POST.mockResolvedValue({ data: { ...product, id: 'pr9' } })
    await submit('product')
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/products', {
      body: {
        slug: 'gadget', name: 'Gadget', issuer_id: 'i1', stripe_account: 'main', app_key: 'gadget', price_ids: [],
        allowed_origins: [], landing_url: 'https://a.test/gadget', active: true,
      },
    })
    expect(router.replace).toHaveBeenCalledWith('/admin/products/pr9')
  })

  it('creates a product in the switcher program when one is selected', async () => {
    const { selected } = await import('../../stores/programFilter.js')
    selected.value = 'acme'
    try {
      await mountView(null)
      const f = form('product')
      await type(field(f, 'Slug'), 'gadget')
      await type(field(f, 'Name'), 'Gadget')
      await type(field(f, 'Issuer'), 'i1')
      await type(field(f, 'Stripe account'), 'main')
      await type(field(f, 'App key'), 'gadget')
      await type(field(f, 'Landing page URL'), 'https://a.test/gadget')
      api.POST.mockResolvedValue({ data: { ...product, id: 'pr9' } })
      await submit('product')
      expect(api.POST.mock.calls[0][1].params).toEqual({ query: { program: 'acme' } })
    } finally {
      selected.value = ''
    }
  })

  it('rules list is read-only with add form', async () => {
    await mountView()
    const list = document.body.querySelector('[data-section=rules]')
    expect(list.textContent).toContain('20%')
    expect(list.textContent).toContain('€5.00')
    const table = list.querySelector('table')
    expect(table.querySelectorAll('button')).toHaveLength(0)
    expect(field(form('rule'), 'Valid from').value).toBe(today)
  })

  it('rule form switches percent and fixed fields', async () => {
    await mountView()
    const f = form('rule')
    expect(labelEl(f, 'Rate (basis points)')).toBeDefined()
    expect(labelEl(f, 'Currency')).toBeUndefined()
    await type(field(f, 'Kind'), 'fixed')
    expect(labelEl(f, 'Rate (basis points)')).toBeUndefined()
    expect(labelEl(f, 'Currency')).toBeDefined()
    await type(field(f, 'Amount'), '12,50')
    await type(field(f, 'Currency'), 'EUR')
    await type(field(f, 'Cap in months'), '6')
    api.POST.mockResolvedValue({ data: { id: 'r3' } })
    await submit('rule')
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/products/{id}/rules', {
      params: { path: { id: 'pr1' } },
      body: { kind: 'fixed', value_amount: { amount: 1250, currency: 'eur' }, recurring: true, cap_months: 6, valid_from: `${today}T00:00:00Z` },
    })
    expect(api.GET.mock.calls.filter(([p]) => p === '/v1/admin/products/{id}/rules')).toHaveLength(2)
  })

  it('sends a percent rule and shows rule_exists', async () => {
    await mountView()
    const f = form('rule')
    await type(field(f, 'Rate (basis points)'), '1500')
    api.POST.mockResolvedValue({ error: { code: 'rule_exists' } })
    await submit('rule')
    expect(api.POST.mock.calls[0][1].body).toEqual({ kind: 'percent', value_bp: 1500, recurring: true, valid_from: `${today}T00:00:00Z` })
    expect(f.textContent).toContain('A rule already exists for this case.')
  })

  it('rejects cookie days below 1', async () => {
    await mountView()
    await type(field(form('product'), 'Cookie days'), '0')
    await submit('product')
    expect(api.PUT).not.toHaveBeenCalled()
    expect(form('product').textContent).toContain('Enter a whole number of days')
  })

  it('rejects cookie days above 365 (click retention)', async () => {
    await mountView()
    await type(field(form('product'), 'Cookie days'), '366')
    await submit('product')
    expect(api.PUT).not.toHaveBeenCalled()
    expect(form('product').textContent).toContain('Enter a whole number of days')
  })

  it('clears the rule value and errors when the kind switches', async () => {
    await mountView()
    const f = form('rule')
    await type(field(f, 'Rate (basis points)'), 'abc')
    await submit('rule')
    expect(f.textContent).toContain('Enter a whole number from 0 to 10000.')
    await type(field(f, 'Kind'), 'fixed')
    expect(f.textContent).not.toContain('Enter a whole number from 0 to 10000.')
    expect(field(f, 'Amount').value).toBe('')
  })

  it('disables the save button while the request runs', async () => {
    await mountView()
    let release
    api.PUT.mockReturnValue(new Promise((r) => (release = r)))
    await submit('product')
    expect(form('product').querySelector('button[type=submit]').disabled).toBe(true)
    release({ data: product })
    await flushPromises()
    expect(form('product').querySelector('button[type=submit]').disabled).toBe(false)
  })

  it('shows not found for an unknown product', async () => {
    serve({ list: [] })
    await mountView('nope')
    expect(document.body.textContent).toContain('Product not found')
  })

  describe('partner page', () => {
    const branded = {
      ...product, partner_headline: 'Earn with Widget', partner_pitch: ['Fast', 'Fair'],
      logo_url: 'https://a.test/logo.svg', brand_color: '#112233',
    }
    const section = () => document.body.querySelector('[data-section=partner-page]')

    it('edits the branding and sends the pitch one point per line', async () => {
      serve({ list: [branded] })
      await mountView()
      const s = section()
      expect(s.textContent).toContain('Partner page')
      expect(field(s, 'Headline').value).toBe('Earn with Widget')
      expect(field(s, 'Selling points').value).toBe('Fast\nFair')
      await type(field(s, 'Selling points'), 'Fast\n\n  Fair  \nFree trial\n')
      await type(field(s, 'Brand colour'), '#AABBCC')
      api.PUT.mockResolvedValue({ data: branded })
      await submit('product')
      expect(api.PUT.mock.calls[0][1].body).toMatchObject({
        partner_headline: 'Earn with Widget', partner_pitch: ['Fast', 'Fair', 'Free trial'],
        logo_url: 'https://a.test/logo.svg', brand_color: '#AABBCC',
      })
    })

    it('links the live partner page of a saved product', async () => {
      await mountView()
      const link = section().querySelector('a[href="/p/widget"]')
      expect(link.textContent).toContain('Open partner page')
      expect(link.getAttribute('target')).toBe('_blank')
    })

    it('has no live link before the product exists', async () => {
      await mountView(null)
      expect(section().querySelector('a[href^="/p/"]')).toBeNull()
    })

    it.each([
      ['Brand colour', '#12345', 'Enter a colour as #RRGGBB.'],
      ['Brand colour', 'blue', 'Enter a colour as #RRGGBB.'],
      ['Logo URL', 'http://a.test/logo.svg', 'Enter an https URL.'],
      ['Logo URL', 'logo.svg', 'Enter an https URL.'],
      ['Headline', 'x'.repeat(121), 'At most 120 characters.'],
      ['Selling points', 'a\nb\nc\nd\ne\nf', 'At most 5 points, each up to 160 characters.'],
      ['Selling points', 'y'.repeat(161), 'At most 5 points, each up to 160 characters.'],
    ])('rejects %s %j', async (label, value, message) => {
      await mountView()
      await type(field(section(), label), value)
      await submit('product')
      expect(api.PUT).not.toHaveBeenCalled()
      expect(section().textContent).toContain(message)
    })

    it('omits cleared fields, so the API removes them', async () => {
      serve({ list: [branded] })
      await mountView()
      for (const label of ['Headline', 'Selling points', 'Logo URL', 'Brand colour']) await type(field(section(), label), '')
      api.PUT.mockResolvedValue({ data: product })
      await submit('product')
      const body = api.PUT.mock.calls[0][1].body
      for (const key of ['partner_headline', 'partner_pitch', 'logo_url', 'brand_color']) expect(body).not.toHaveProperty(key)
    })
  })
})
