import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

const { route, router } = await vi.hoisted(async () => {
  const { reactive } = await import('vue')
  return { route: reactive({ query: {} }), router: { replace: vi.fn() } }
})
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import PartnersView from './PartnersView.vue'

const partner = (id, over = {}) => ({
  id, email: `${id}@x.test`, ref: id, status: 'applied', has_payout_details: false, has_billing_details: false,
  created_at: '2026-11-01T10:00:00Z', rates: [], codes: [], ...over,
})

async function mountView() {
  const w = mount(PartnersView)
  mounted.push(w)
  await flushPromises()
  return w
}
// A mounted view keeps watching the shared route, so each test unmounts its own.
const mounted = []
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
})

describe('PartnersView', () => {
  it('filters by status via query', async () => {
    route.query = { status: 'applied' }
    api.GET
      .mockResolvedValueOnce({ data: { items: [partner('anna')] } })
      .mockResolvedValueOnce({ data: { items: [partner('bob', { status: 'active' })] } })
    const w = await mountView()
    expect(api.GET).toHaveBeenNthCalledWith(1, '/v1/admin/partners', { params: { query: { status: 'applied' } } })
    expect(w.get('select').element.value).toBe('applied')
    expect(w.text()).toContain('anna@x.test')

    await w.get('select').setValue('active')
    expect(router.replace).toHaveBeenCalledWith({ query: { status: 'active' } })

    route.query = { status: 'active' } // the router applies the replace
    await flushPromises()
    expect(api.GET).toHaveBeenNthCalledWith(2, '/v1/admin/partners', { params: { query: { status: 'active' } } })
    expect(w.text()).toContain('bob@x.test')
    expect(w.text()).not.toContain('anna@x.test')
  })

  it('clearing the filter drops the status', async () => {
    route.query = { status: 'applied' }
    api.GET.mockResolvedValue({ data: { items: [] } })
    const w = await mountView()
    await w.get('select').setValue('')
    expect(router.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('links rows to the partner and paginates', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [partner('anna')], next_cursor: 'c1' } })
      .mockResolvedValueOnce({ data: { items: [partner('bob')] } })
    const w = await mountView()
    expect(w.get('a[href="/admin/partners/anna"]').text()).toContain('anna@x.test')
    await w.findAll('button').find((b) => b.text() === 'Load more').trigger('click')
    await flushPromises()
    expect(api.GET).toHaveBeenNthCalledWith(2, '/v1/admin/partners', { params: { query: { cursor: 'c1' } } })
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })

  it('shows the empty state and the load error', async () => {
    api.GET.mockResolvedValueOnce({ data: { items: [] } })
    expect((await mountView()).text()).toContain('No partners')
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' } })
    expect((await mountView()).get('[role=alert]').exists()).toBe(true)
  })
})
