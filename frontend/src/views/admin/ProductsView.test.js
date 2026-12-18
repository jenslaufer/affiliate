import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({ RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }))
import { api } from '../../api/client.js'
import ProductsView from './ProductsView.vue'

const mounted = []
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => vi.clearAllMocks())

async function mountView() {
  const w = mount(ProductsView, { attachTo: document.body })
  mounted.push(w)
  await flushPromises()
  return w
}

describe('ProductsView', () => {
  it('lists products with links to their pages and a link to create one', async () => {
    api.GET.mockResolvedValue({
      data: [{ id: 'pr1', slug: 'widget', name: 'Widget Pro', stripe_account: 'main', app_key: 'widget', active: true }],
    })
    await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/products')
    expect(document.body.querySelector('a[href="/admin/products/pr1"]').textContent).toContain('Widget Pro')
    expect(document.body.querySelector('a[href="/admin/products/new"]')).not.toBeNull()
  })

  it('shows the load error with retry', async () => {
    api.GET.mockResolvedValue({ error: { code: 'internal' } })
    await mountView()
    expect(document.body.querySelector('[role=alert]')).not.toBeNull()
  })
})
