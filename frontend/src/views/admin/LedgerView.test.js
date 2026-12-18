import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const { route, router } = await vi.hoisted(async () => {
  const { reactive } = await import('vue')
  return { route: reactive({ query: {} }), router: { replace: vi.fn() } }
})
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn() } }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import { useToastStore } from '../../stores/toast.js'
import LedgerView from './LedgerView.vue'

const entry = (id, over = {}) => ({
  id, partner_id: 'p1', product_id: 'pr1', kind: 'commission', amount: { amount: 490, currency: 'eur' },
  status: 'payable', earned_at: '2026-11-01T10:00:00Z', hold_until: '2026-12-01T10:00:00Z', ...over,
})
const products = [{ id: 'pr1', name: 'Gizmo' }, { id: 'pr2', name: 'Widget' }]

let w
async function mountView() {
  setActivePinia(createPinia())
  w = mount(LedgerView, { attachTo: document.body })
  await flushPromises()
  return w
}
const button = (label) => [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
const fieldOf = (label) => {
  const l = [...document.body.querySelectorAll('form[data-form=adjustment] label')].find((x) => x.textContent.replace('*', '').trim() === label)
  return document.body.querySelector(`[id="${l.htmlFor}"]`)
}
async function type(el, value) {
  el.value = value
  el.dispatchEvent(new Event('input'))
  el.dispatchEvent(new Event('change'))
  await flushPromises()
}
const submit = async () => {
  document.body.querySelector('form[data-form=adjustment]').dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}
const ledgerCalls = () => api.GET.mock.calls.filter(([path]) => path === '/v1/admin/ledger')

beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
  api.GET.mockImplementation(async (path) => (path === '/v1/admin/products' ? { data: products } : { data: { items: [entry('a'), entry('b', { kind: 'reversal', amount: { amount: -490, currency: 'eur' }, note: 'refund' })] } }))
})
afterEach(() => {
  w?.unmount()
  document.body.innerHTML = ''
})

describe('LedgerView', () => {
  it('lists entries with product name, kind, amount and status', async () => {
    await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/ledger', { params: { query: {} } })
    for (const part of ['Gizmo', 'p1', 'Commission', 'Reversal', '€4.90', '-€4.90', 'refund']) expect(w.text()).toContain(part)
  })

  it('LedgerView filters by partner and product', async () => {
    route.query = { partner: 'p7', product: 'pr2' }
    await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/ledger', { params: { query: { partner: 'p7', product: 'pr2' } } })
    expect(w.get('select').element.value).toBe('pr2')

    await w.get('select').setValue('')
    expect(router.replace).toHaveBeenLastCalledWith({ query: { partner: 'p7' } })
    await w.get('input').setValue('p8')
    await w.get('form[data-form=filter]').trigger('submit')
    expect(router.replace).toHaveBeenLastCalledWith({ query: { partner: 'p8', product: 'pr2' } })

    const before = ledgerCalls().length
    route.query = { product: 'pr1' }
    await flushPromises()
    expect(ledgerCalls()).toHaveLength(before + 1)
    expect(ledgerCalls().at(-1)[1]).toEqual({ params: { query: { product: 'pr1' } } })
  })

  it('paginates', async () => {
    api.GET.mockImplementation(async (path, opts) =>
      path === '/v1/admin/products' ? { data: products } : { data: opts.params.query.cursor ? { items: [entry('b')] } : { items: [entry('a')], next_cursor: 'c1' } })
    await mountView()
    await button('Load more').click()
    await flushPromises()
    expect(ledgerCalls().at(-1)[1]).toEqual({ params: { query: { cursor: 'c1' } } })
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })

  describe('adjustment', () => {
    async function open() {
      await mountView()
      await button('Book adjustment').click()
      await flushPromises()
    }
    async function fill({ partner = 'p1', product = 'pr1', currency = 'eur', amount = '-12,50', note = 'goodwill' } = {}) {
      await type(fieldOf('Partner ID'), partner)
      await type(fieldOf('Product'), product)
      await type(fieldOf('Currency'), currency)
      await type(fieldOf('Amount'), amount)
      await type(fieldOf('Note'), note)
    }

    it('adjustment requires note and signed amount', async () => {
      await open()
      await fill({ amount: 'abc', note: '  ' })
      await submit()
      expect(api.POST).not.toHaveBeenCalled()
      const text = document.body.textContent
      expect(text).toContain('Enter a signed amount')
      expect(text).toContain('A note is required.')

      await fill({ amount: '0', note: 'x' })
      await submit()
      expect(api.POST).not.toHaveBeenCalled()
      expect(document.body.textContent).toContain('Enter a signed amount')
    })

    it('books a negative amount, closes, reloads and toasts', async () => {
      await open()
      await fill()
      api.POST.mockResolvedValue({ data: entry('n', { kind: 'adjustment' }) })
      api.GET.mockClear()
      await submit()
      expect(api.POST).toHaveBeenCalledWith('/v1/admin/adjustments', {
        body: { partner_id: 'p1', product_id: 'pr1', amount: { amount: -1250, currency: 'eur' }, note: 'goodwill' },
      })
      expect(document.body.querySelector('form[data-form=adjustment]')).toBeNull()
      expect(ledgerCalls()).toHaveLength(1)
      expect(useToastStore().toasts.at(-1)).toMatchObject({ type: 'success' })
    })

    it('shows a translated error, keeps the form, and sends once on a double submit', async () => {
      await open()
      await fill({ amount: '+5', partner: 'nope' })
      api.POST.mockResolvedValue({ error: { code: 'not_found' } })
      await submit()
      expect(document.body.querySelector('[role=alert]').textContent).toBe('Not found.')
      expect(fieldOf('Note').value).toBe('goodwill')

      let finish
      api.POST.mockClear()
      api.POST.mockReturnValue(new Promise((resolve) => (finish = resolve)))
      submit()
      submit()
      await flushPromises()
      expect(api.POST).toHaveBeenCalledTimes(1)
      finish({ error: { code: 'not_found' } })
      await flushPromises()
    })
  })
})
