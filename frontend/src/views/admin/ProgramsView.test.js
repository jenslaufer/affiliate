import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn() } }))
import { api } from '../../api/client.js'
import ProgramsView from './ProgramsView.vue'

const program = {
  id: 'pr1', slug: 'solytics', name: 'Solytics', hosts: ['affiliate.solytics.de'],
  oidc: { issuer: 'https://auth.test/t/affiliate', client_id: 'affiliate-web', audience: 'affiliate-api' },
  oidc_jwks_uri: 'https://auth.test/t/affiliate/jwks', terms_version: '2026-11-24', terms_text: '',
  branding: { font: 'system' }, created_at: '2026-11-01T10:00:00Z',
}
const mounted = []
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => {
  vi.clearAllMocks()
  api.GET.mockResolvedValue({ data: [program] })
})

async function mountView() {
  const w = mount(ProgramsView, { attachTo: document.body })
  mounted.push(w)
  await flushPromises()
  return w
}
const button = (label) => [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
const field = (label) => {
  const lbl = [...document.body.querySelectorAll('label')].find((l) => l.textContent.replace('*', '').trim() === label)
  return document.body.querySelector(`#${CSS.escape(lbl.htmlFor)}`)
}
async function type(input, value) {
  input.value = value
  input.dispatchEvent(new Event('input'))
  await flushPromises()
}
async function submit() {
  document.body.querySelector('form[data-form=program]').dispatchEvent(new Event('submit', { cancelable: true }))
  await flushPromises()
}

describe('ProgramsView', () => {
  it('lists programs with their hosts', async () => {
    await mountView()
    expect(document.body.textContent).toContain('Solytics')
    expect(document.body.textContent).toContain('affiliate.solytics.de')
  })

  it('creates a program with its branding and host list', async () => {
    await mountView()
    await type(field('Slug'), 'acme')
    await type(field('Name'), 'Acme')
    const host = field('Hosts')
    await type(host, 'affiliate.acme.test')
    host.dispatchEvent(new Event('focusout', { bubbles: true }))
    await flushPromises()
    await type(field('OIDC issuer'), 'https://auth.test/t/acme')
    await type(field('OIDC JWKS URI'), 'https://auth.test/t/acme/jwks')
    await type(field('OIDC client ID'), 'acme-web')
    await type(field('OIDC audience'), 'acme-api')
    await type(field('Terms version'), '2026-12-01')
    await type(field('Primary colour'), '#0b5fff')
    api.POST.mockResolvedValue({ data: { ...program, id: 'pr2', slug: 'acme', name: 'Acme' } })
    await submit()
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/programs', {
      body: {
        slug: 'acme', name: 'Acme', hosts: ['affiliate.acme.test'],
        oidc_issuer: 'https://auth.test/t/acme', oidc_jwks_uri: 'https://auth.test/t/acme/jwks',
        oidc_client_id: 'acme-web', oidc_audience: 'acme-api', terms_version: '2026-12-01',
        branding: { font: 'system', primary_color: '#0b5fff' },
      },
    })
  })

  it('reports invalid fields before sending', async () => {
    await mountView()
    await type(field('Slug'), 'Not Valid')
    await type(field('Name'), 'Acme')
    await type(field('OIDC issuer'), 'http://insecure.test')
    await submit()
    expect(api.POST).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('Lowercase letters, digits and hyphens only.')
    expect(document.body.textContent).toContain('Enter an https URL.')
  })

  it('edits a program, keeping its slug fixed, via PUT', async () => {
    await mountView()
    button('Edit').click()
    await flushPromises()
    expect(field('Slug').disabled).toBe(true)
    await type(field('Name'), 'Solytics Partners')
    api.PUT.mockResolvedValue({ data: { ...program, name: 'Solytics Partners' } })
    await submit()
    expect(api.PUT).toHaveBeenCalledWith('/v1/admin/programs/{id}', expect.objectContaining({ params: { path: { id: 'pr1' } } }))
    expect(api.PUT.mock.calls[0][1].body.slug).toBe('solytics')
  })

  it('shows a translated error when a host is taken', async () => {
    await mountView()
    await type(field('Slug'), 'acme')
    await type(field('Name'), 'Acme')
    const host = field('Hosts')
    await type(host, 'affiliate.solytics.de')
    host.dispatchEvent(new Event('focusout', { bubbles: true }))
    await flushPromises()
    await type(field('OIDC issuer'), 'https://auth.test/t/acme')
    await type(field('OIDC JWKS URI'), 'https://auth.test/t/acme/jwks')
    await type(field('OIDC client ID'), 'acme-web')
    await type(field('OIDC audience'), 'acme-api')
    await type(field('Terms version'), '2026-12-01')
    api.POST.mockResolvedValue({ error: { code: 'host_taken' } })
    await submit()
    expect(document.body.querySelector('[role=alert]').textContent).toContain('A host already belongs to another program.')
  })
})
