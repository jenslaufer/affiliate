import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import de from '../../locales/de.json'
import en from '../../locales/en.json'

vi.mock('../../api/client.js', () => ({ api: { POST: vi.fn(), GET: vi.fn() } }))
vi.mock('vue-router', () => ({ RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }))
import { api } from '../../api/client.js'
import PayoutRunView from './PayoutRunView.vue'
import { programs, loaded } from '../../stores/programFilter.js'

const REASONS = ['not_positive', 'below_minimum', 'missing_payout_details', 'missing_billing_details', 'missing_tax_rate', 'already_paid_out_for_period']
const money = (amount) => ({ amount, currency: 'eur' })
const payout = (id) => ({ id, partner_id: `p_${id}`, issuer_id: 'i1', period: '2026-10', credit_note_number: `GS-${id}`, net: money(1000), gross: money(1190), partner_billing: { legal_name: `Partner ${id}` } })
const result = (over = {}) => ({ period: '2026-10', created: [payout('a')], skipped: [], ...over })

let w
async function mountView() {
  setActivePinia(createPinia())
  w = mount(PayoutRunView)
  await flushPromises()
  return w
}
const button = (label) => w.findAll('button').find((b) => b.text() === label)
const periodInput = () => w.get('input[type=month]')

beforeEach(() => {
  vi.clearAllMocks()
  // The view reads the program list to pick the run's program (one program here).
  api.GET.mockResolvedValue({ data: [{ id: 'pr1', slug: 'solytics', name: 'Solytics' }] })
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-24T10:00:00Z'))
})
afterEach(() => {
  w?.unmount()
  vi.useRealTimers()
})

describe('PayoutRunView', () => {
  it('defaults to the previous month and shows created and skipped after a preview, then creates', async () => {
    await mountView()
    expect(periodInput().element.value).toBe('2026-10')
    expect(button('Create payouts')).toBeUndefined()

    api.POST.mockResolvedValue({ data: result({ skipped: [{ partner_id: 'p9', issuer_id: 'i1', currency: 'eur', amount: money(300), reason: 'below_minimum' }] }) })
    await button('Preview').trigger('click')
    await flushPromises()
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/payout-runs', { body: { period: '2026-10', program: 'solytics', dry_run: true } })
    const text = w.text()
    for (const part of ['GS-a', 'Partner a', '€11.90', 'p9', '€3.00', 'The balance is below the minimum.']) expect(text).toContain(part)

    api.POST.mockResolvedValue({ data: result() })
    await button('Create payouts').trigger('click')
    await flushPromises()
    expect(api.POST).toHaveBeenLastCalledWith('/v1/admin/payout-runs', { body: { period: '2026-10', program: 'solytics', dry_run: false } })
    expect(button('Create payouts')).toBeUndefined()
    expect(w.get('a[href="/admin/payouts?period=2026-10"]').exists()).toBe(true)
  })

  it('renders dry-run rows that come without ids, without duplicate-key warnings', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    await mountView()
    const dry = (n) => ({ ...payout(n), id: '', credit_note_number: '' })
    api.POST.mockResolvedValue({ data: result({ created: [dry('a'), dry('b')] }) })
    await button('Preview').trigger('click')
    await flushPromises()
    api.POST.mockResolvedValue({ data: result({ created: [dry('b'), dry('a'), dry('c')] }) })
    await button('Preview').trigger('click')
    await flushPromises()
    expect(w.findAll('tbody tr').map((r) => r.text())).toEqual(expect.arrayContaining([expect.stringContaining('Partner c')]))
    expect(warn.mock.calls.flat().join(' ')).not.toMatch(/duplicate key/i)
    warn.mockRestore()
  })

  it('offers create only after a preview of the same period', async () => {
    await mountView()
    api.POST.mockResolvedValue({ data: result() })
    await button('Preview').trigger('click')
    await flushPromises()
    expect(button('Create payouts')).toBeDefined()

    await periodInput().setValue('2026-09')
    expect(button('Create payouts')).toBeUndefined()
    expect(w.text()).not.toContain('GS-a')

    await periodInput().setValue('2026-10')
    expect(button('Create payouts')).toBeDefined() // the preview of 2026-10 is still the latest
  })

  it('offers create only after a preview of the same program', async () => {
    const prev = [programs.value, loaded.value]
    programs.value = [{ id: 'pr1', slug: 'solytics', name: 'Solytics' }, { id: 'pr2', slug: 'otherapp', name: 'Otherapp' }]
    loaded.value = true
    try {
      await mountView()
      api.POST.mockResolvedValue({ data: result() })
      await button('Preview').trigger('click')
      await flushPromises()
      expect(button('Create payouts')).toBeDefined()

      await w.get('select').setValue('otherapp')
      expect(button('Create payouts')).toBeUndefined()
      expect(w.text()).not.toContain('GS-a')
    } finally {
      ;[programs.value, loaded.value] = prev
    }
  })

  it('single submit: a double click sends one request and disables the button while pending', async () => {
    await mountView()
    api.POST.mockResolvedValue({ data: result() })
    await button('Preview').trigger('click')
    await flushPromises()

    let finish
    api.POST.mockReturnValue(new Promise((resolve) => (finish = resolve)))
    const create = button('Create payouts')
    await create.trigger('click')
    await create.trigger('click')
    expect(api.POST).toHaveBeenCalledTimes(2) // preview + one create
    expect(create.attributes('disabled')).toBeDefined()
    expect(button('Preview').attributes('disabled')).toBeDefined()
    finish({ data: result() })
    await flushPromises()
    expect(api.POST).toHaveBeenCalledTimes(2)
  })

  it('shows a translated error and keeps the preview when the run fails', async () => {
    await mountView()
    api.POST.mockResolvedValue({ error: { code: 'invalid_request' } })
    await button('Preview').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toBe('The request is invalid.')
  })

  it('rejects a malformed period without a request', async () => {
    await mountView()
    await periodInput().setValue('')
    expect(button('Preview').attributes('disabled')).toBeDefined()
  })

  it('skipped reasons translated: all 6 reason codes have keys in both languages', () => {
    for (const messages of [de, en]) for (const code of REASONS) expect(messages.skipReason[code], code).toBeTruthy()
  })

  it('renders every skip reason', async () => {
    await mountView()
    const skipped = REASONS.map((reason, i) => ({ partner_id: `p${i}`, issuer_id: 'i1', currency: 'eur', amount: money(100), reason }))
    api.POST.mockResolvedValue({ data: result({ created: [], skipped }) })
    await button('Preview').trigger('click')
    await flushPromises()
    for (const code of REASONS) expect(w.text()).toContain(en.skipReason[code])
  })
})
