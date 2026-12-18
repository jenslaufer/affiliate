import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const { route, router, confirm, download } = vi.hoisted(() => ({
  route: { query: {} }, router: { replace: vi.fn() }, confirm: vi.fn(), download: vi.fn(),
}))
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn() } }))
vi.mock('../../composables/useConfirm.js', () => ({ useConfirm: () => ({ confirm }) }))
vi.mock('../../utils/download.js', () => ({ downloadBlob: download }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import { useToastStore } from '../../stores/toast.js'
import PayoutsView from './PayoutsView.vue'

const money = (amount) => ({ amount, currency: 'eur' })
const payout = (id, over = {}) => ({
  id, partner_id: 'p1', issuer_id: 'i1', period: '2026-10', credit_note_number: `GS-${id}`,
  net: money(1000), gross: money(1190), partner_billing: { legal_name: `Partner ${id}` }, ...over,
})
const issuers = [{ id: 'i1', legal_name: 'Acme GmbH' }, { id: 'i2', legal_name: 'Beta AG' }]

let w
let pinia
async function mountView() {
  pinia = createPinia()
  setActivePinia(pinia)
  w = mount(PayoutsView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}
const button = (label) => w.findAll('button').find((b) => b.text() === label)

beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-24T10:00:00Z'))
  api.GET.mockImplementation(async (path) => (path === '/v1/admin/issuers' ? { data: issuers } : { data: { items: [payout('a'), payout('b', { paid_at: '2026-11-02T10:00:00Z' })] } }))
})
afterEach(() => {
  w?.unmount()
  vi.useRealTimers()
})

describe('PayoutsView', () => {
  it('lists the payouts of the previous month, or of the period in the query', async () => {
    await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/payouts', { params: { query: { period: '2026-10' } } })
    for (const part of ['GS-a', 'Partner a', '€11.90', 'Open', 'Paid']) expect(w.text()).toContain(part)
    w.unmount()

    route.query = { period: '2026-08' }
    await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/payouts', { params: { query: { period: '2026-08' } } })
  })

  it('CSV download per issuer: calls exportPayoutsCsv and saves gutschriften-<issuer>-<period>.csv', async () => {
    await mountView()
    const blob = new Blob(['a;b'])
    api.GET.mockResolvedValueOnce({ data: blob })
    await button('Download CSV: Acme GmbH').trigger('click')
    await flushPromises()
    expect(api.GET).toHaveBeenLastCalledWith('/v1/admin/payouts.csv', { params: { query: { period: '2026-10', issuer: 'i1' } }, parseAs: 'blob' })
    expect(download).toHaveBeenCalledWith(blob, 'gutschriften-acme-gmbh-2026-10.csv')
    expect(button('Download CSV: Beta AG')).toBeDefined()
  })

  it('shows a translated error and no download when the export fails', async () => {
    await mountView()
    api.GET.mockResolvedValueOnce({ error: { code: 'invalid_request' } })
    await button('Download CSV: Acme GmbH').trigger('click')
    await flushPromises()
    expect(download).not.toHaveBeenCalled()
    expect(useToastStore().toasts.at(-1)).toMatchObject({ type: 'error', message: 'The request is invalid.' })
  })

  it('changing the period updates the query', async () => {
    await mountView()
    await w.get('input[type=month]').setValue('2026-09')
    expect(router.replace).toHaveBeenCalledWith({ query: { period: '2026-09' } })
  })

  it('marks paid behind a confirm, once, with the button disabled while pending', async () => {
    await mountView()
    confirm.mockResolvedValue(false)
    await button('Mark paid').trigger('click')
    await flushPromises()
    expect(api.POST).not.toHaveBeenCalled()

    confirm.mockResolvedValue(true)
    let finish
    api.POST.mockReturnValue(new Promise((resolve) => (finish = resolve)))
    const mark = button('Mark paid')
    await mark.trigger('click')
    await mark.trigger('click')
    await flushPromises()
    expect(api.POST).toHaveBeenCalledTimes(1)
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/payouts/{id}/paid', { params: { path: { id: 'a' } } })
    expect(mark.attributes('disabled')).toBeDefined()
    finish({ data: payout('a', { paid_at: '2026-11-24T10:00:00Z' }) })
    await flushPromises()
    expect(button('Mark paid')).toBeUndefined()
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })

  it('on already_paid, says so and reloads the list', async () => {
    await mountView()
    confirm.mockResolvedValue(true)
    api.POST.mockResolvedValue({ error: { code: 'already_paid' } })
    api.GET.mockClear()
    await button('Mark paid').trigger('click')
    await flushPromises()
    expect(useToastStore().toasts.at(-1)).toMatchObject({ type: 'error', message: 'The payout is already paid.' })
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/payouts', { params: { query: { period: '2026-10' } } })
  })

  it('shows the empty state and a load error', async () => {
    api.GET.mockImplementation(async (path) => (path === '/v1/admin/issuers' ? { data: [] } : { data: { items: [] } }))
    await mountView()
    expect(w.text()).toContain('No payouts')
    w.unmount()
    api.GET.mockImplementation(async (path) => (path === '/v1/admin/issuers' ? { data: [] } : { error: { code: 'internal' } }))
    await mountView()
    expect(w.text()).toContain('The payouts could not be loaded.')
  })
})
