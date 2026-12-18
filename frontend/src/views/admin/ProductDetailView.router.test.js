// Runs the view under the real admin routes: creating a product moves /new to /:id on the same instance.
import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn() } }))
import { api } from '../../api/client.js'
import { routes } from '../../router/index.js'

const created = {
  id: 'pr9', slug: 'g', name: 'G', issuer_id: 'i1', stripe_account: 'main', app_key: 'g',
  price_ids: [], allowed_origins: [], landing_url: 'https://a.test', active: true,
}
let products = []
api.GET.mockImplementation(async (path) => {
  if (path === '/v1/admin/products') return { data: products }
  if (path === '/v1/admin/issuers') return { data: [{ id: 'i1', legal_name: 'Acme' }] }
  return { data: [] }
})

let w
afterEach(() => w?.unmount())

const fieldOf = (label) => {
  const l = [...document.body.querySelectorAll('label')].find((x) => x.textContent.replace('*', '').trim() === label)
  return document.body.querySelector(`[id="${l.htmlFor}"]`)
}
async function type(el, value) {
  el.value = value
  el.dispatchEvent(new Event('input'))
  el.dispatchEvent(new Event('change'))
  await flushPromises()
}
const submit = async () => {
  document.body.querySelector('form[data-form=product]').dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}

describe('ProductDetailView under the real routes', () => {
  it('after create, shows the rules section and saves with PUT', async () => {
    const admin = routes.find((r) => r.path === '/admin')
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/admin', children: admin.children }] })
    router.push('/admin/products/new')
    await router.isReady()
    const pinia = createPinia()
    setActivePinia(pinia)
    w = mount({ components: { RouterView }, template: '<RouterView />' }, { attachTo: document.body, global: { plugins: [router, pinia] } })
    await flushPromises()
    expect(document.body.querySelector('[data-section=rules]')).toBeNull()

    await type(fieldOf('Slug'), 'g')
    await type(fieldOf('Name'), 'G')
    await type(fieldOf('Issuer'), 'i1')
    await type(fieldOf('Stripe account'), 'main')
    await type(fieldOf('App key'), 'g')
    await type(fieldOf('Landing page URL'), 'https://a.test')
    api.POST.mockResolvedValue({ data: created })
    products = [created] // what the list returns once the product exists
    await submit()
    await flushPromises()

    expect(router.currentRoute.value.path).toBe('/admin/products/pr9')
    expect(document.body.querySelector('[data-section=rules]')).not.toBeNull()
    expect(fieldOf('Slug').value).toBe('g')

    api.PUT.mockResolvedValue({ data: created })
    await submit()
    expect(api.POST).toHaveBeenCalledTimes(1)
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/products/{id}', expect.objectContaining({ params: { path: { id: 'pr9' } } }))
  })
})
