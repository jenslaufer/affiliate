import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { testI18n } from '../../test/i18n.js'

const route = vi.hoisted(() => ({ params: { slug: 'demoapp' } }))
const router = vi.hoisted(() => ({ push: vi.fn() }))
const auth = vi.hoisted(() => ({ isLoggedIn: false, login: vi.fn() }))
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('../../stores/auth.js', () => ({ useAuthStore: () => auth }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import ProductPartnerView from './ProductPartnerView.vue'

// Intl separates number and symbol with a no-break space; compare with plain spaces.
const offerText = (w) => w.get('[data-offer]').text().replace(/\u00a0/g, ' ')

const product = {
  slug: 'demoapp', name: 'Demoapp', landing_url: 'https://demoapp.de',
  partner_headline: 'Empfiehl Demoapp', partner_pitch: ['Schnell eingerichtet', 'Faire Preise'],
  logo_url: 'https://demoapp.de/logo.svg', brand_color: '#FFD400', cookie_days: 30, hold_days: 14,
  commission: { kind: 'percent', value_bp: 3000, recurring: true, cap_months: 12 },
}

function serve(publicProduct, me = { partner: { status: 'none' }, is_admin: false }) {
  api.GET.mockImplementation(async (path) => {
    if (path === '/v1/products/public/{slug}') {
      return publicProduct ? { data: publicProduct } : { error: { code: 'not_found' }, response: { status: 404 } }
    }
    if (path === '/v1/me') return { data: me }
    throw new Error(`unexpected ${path}`)
  })
}

async function mountView(locale = 'de') {
  setActivePinia(createPinia())
  const w = mount(ProductPartnerView, { global: { plugins: [testI18n(locale)] } })
  await flushPromises()
  return w
}
const cta = (w) => w.get('[data-cta]')

beforeEach(() => {
  vi.clearAllMocks()
  auth.isLoggedIn = false
  serve(product)
})

describe('ProductPartnerView', () => {
  it('shows logo, name, headline and pitch of the product', async () => {
    const w = await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/products/public/{slug}', { params: { path: { slug: 'demoapp' } } })
    const logo = w.get('img')
    expect(logo.attributes('src')).toBe('https://demoapp.de/logo.svg')
    expect(logo.attributes('alt')).toBe('Demoapp')
    expect(w.get('h1').text()).toBe('Empfiehl Demoapp')
    expect(w.text()).toContain('Demoapp')
    expect(w.findAll('[data-pitch] li').map((li) => li.text())).toEqual(['Schnell eingerichtet', 'Faire Preise'])
  })

  it('applies the brand colour with readable text through custom properties only', async () => {
    const w = await mountView()
    const style = w.get('[data-brand]').attributes('style')
    expect(style).toContain('--brand: #FFD400')
    expect(style).toContain('--on-brand: #000000')
  })

  it('states a percent rule', async () => {
    const w = await mountView()
    expect(offerText(w)).toBe('30 % Provision auf jede Zahlung, 12 Monate lang')
    expect(w.text()).toContain('30 Tage')
    expect(w.text()).toContain('14 Tagen')
  })

  it('states a fixed rule with formatted money', async () => {
    serve({ ...product, commission: { kind: 'fixed', value_amount: { amount: 2500, currency: 'eur' }, recurring: false } })
    const w = await mountView()
    expect(offerText(w)).toBe('25,00 € Provision auf die erste Zahlung')
  })

  it('states an uncapped recurring rule in English', async () => {
    serve({ ...product, commission: { kind: 'percent', value_bp: 2000, recurring: true } })
    const w = await mountView('en')
    expect(offerText(w)).toBe('20% commission on every payment, for as long as the customer pays')
  })

  it('shows no numbers without a rule', async () => {
    const { commission, ...bare } = product
    serve({ ...bare, partner_headline: undefined, partner_pitch: undefined, logo_url: undefined, brand_color: undefined })
    const w = await mountView()
    expect(w.find('[data-offer]').exists()).toBe(false)
    expect(w.text()).not.toMatch(/\d/)
    expect(w.find('img').exists()).toBe(false)
    expect(w.get('h1').text()).toBe('Demoapp')
    expect(w.get('[data-brand]').attributes('style')).toContain('--brand: var(--color-primary)')
  })

  it('links the partner terms', async () => {
    const w = await mountView()
    expect(w.get('a[href="/terms"]').text()).toBe('Partnerbedingungen')
  })

  it('shows NotFound for an unknown slug', async () => {
    serve(null)
    const w = await mountView()
    expect(w.text()).toContain('Seite nicht gefunden')
    expect(w.find('[data-cta]').exists()).toBe(false)
  })

  it('offers a retry when loading fails otherwise', async () => {
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' }, response: { status: 500 } })
    const w = await mountView()
    await w.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(w.get('h1').text()).toBe('Empfiehl Demoapp')
  })

  describe('CTA', () => {
    it('signs a visitor in and returns to the application for this product', async () => {
      const w = await mountView()
      expect(cta(w).text()).toBe('Partner werden')
      await cta(w).trigger('click')
      expect(auth.login).toHaveBeenCalledWith('/apply?product=demoapp')
      expect(router.push).not.toHaveBeenCalled()
    })

    it.each([
      ['none', '/apply?product=demoapp'],
      ['active', '/links?product=demoapp'],
      ['applied', '/status'],
      ['rejected', '/status'],
      ['suspended', '/status'],
    ])('sends a signed-in user with status %s to %s', async (status, target) => {
      auth.isLoggedIn = true
      serve(product, status === 'none' ? { partner: null, is_admin: false } : { partner: { status }, is_admin: false })
      const w = await mountView()
      await cta(w).trigger('click')
      await flushPromises()
      expect(router.push).toHaveBeenCalledWith(target)
      expect(auth.login).not.toHaveBeenCalled()
    })

    it('leaves a failed /v1/me to the route guard', async () => {
      auth.isLoggedIn = true
      api.GET.mockImplementation(async (path) => (path === '/v1/me' ? { error: { code: 'internal' } } : { data: product }))
      const w = await mountView()
      await cta(w).trigger('click')
      await flushPromises()
      expect(router.push).toHaveBeenCalledWith('/apply?product=demoapp')
    })
  })
})
