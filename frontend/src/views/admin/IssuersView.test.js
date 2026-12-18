import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn() } }))
import { api } from '../../api/client.js'
import IssuersView from './IssuersView.vue'

const issuer = {
  id: 'i1', legal_name: 'Acme GmbH', address_line1: 'Hauptstr. 1', postal_code: '10115', city: 'Berlin',
  country: 'DE', vat_id: 'DE123', credit_note_prefix: 'AC',
}
const mounted = []
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => {
  vi.clearAllMocks()
  api.GET.mockResolvedValue({ data: [issuer] })
})

async function mountView() {
  const w = mount(IssuersView, { attachTo: document.body })
  mounted.push(w)
  await flushPromises()
  return w
}
const button = (label) => [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
const field = (label) => document.body.querySelector(`input[id="${[...document.body.querySelectorAll('label')].find((l) => l.textContent.replace('*', '').trim() === label).htmlFor}"]`)
async function type(input, value) {
  input.value = value
  input.dispatchEvent(new Event('input'))
  await flushPromises()
}
async function submit() {
  document.body.querySelector('form[data-form=issuer]').dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}

describe('IssuersView', () => {
  it('issuer form edits credit_note_prefix', async () => {
    await mountView()
    expect(document.body.textContent).toContain('Acme GmbH')
    button('Edit').click()
    await flushPromises()
    expect(field('Credit note prefix').value).toBe('AC')
    await type(field('Credit note prefix'), 'ACME')
    api.PUT.mockResolvedValue({ data: { ...issuer, credit_note_prefix: 'ACME' } })
    await submit()
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/issuers/{id}', {
      params: { path: { id: 'i1' } },
      body: {
        legal_name: 'Acme GmbH', address_line1: 'Hauptstr. 1', postal_code: '10115', city: 'Berlin',
        country: 'DE', vat_id: 'DE123', credit_note_prefix: 'ACME',
      },
    })
    expect(document.body.textContent).toContain('ACME')
  })

  it('creates an issuer after validating the required fields', async () => {
    api.GET.mockResolvedValue({ data: [] })
    await mountView()
    await submit()
    expect(api.POST).not.toHaveBeenCalled()
    await type(field('Legal name'), 'New Ltd')
    await type(field('Address'), 'Road 2')
    await type(field('Postal code'), '1000')
    await type(field('City'), 'Wien')
    await type(field('Country'), 'at')
    await type(field('Credit note prefix'), 'NL')
    api.POST.mockResolvedValue({ data: { ...issuer, id: 'i2', legal_name: 'New Ltd', credit_note_prefix: 'NL' } })
    await submit()
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/issuers', {
      body: { legal_name: 'New Ltd', address_line1: 'Road 2', postal_code: '1000', city: 'Wien', country: 'AT', credit_note_prefix: 'NL' },
    })
    expect(document.body.textContent).toContain('New Ltd')
  })

  it('shows a translated API error', async () => {
    await mountView()
    button('Edit').click()
    await flushPromises()
    api.PUT.mockResolvedValue({ error: { code: 'invalid_request' } })
    await submit()
    expect(document.body.textContent).toContain('The request is invalid.')
  })
})
