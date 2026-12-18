import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn() } }))
vi.mock('vue-router', () => ({ useRouter: () => router, useRoute: () => route }))
import { api } from '../../api/client.js'
import { useMeStore } from '../../stores/me.js'
import ApplyView from './ApplyView.vue'

const router = { replace: vi.fn() }
const route = { query: {} }
const me = { partner: { status: 'none' }, is_admin: false, current_terms_version: '2026-11' }

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  useMeStore().me = me
  const wrapper = mount(ApplyView, { global: { plugins: [pinia] } })
  await flushPromises()
  return wrapper
}
const fill = async (wrapper, ref, check = true) => {
  await wrapper.get('input[type=text]').setValue(ref)
  if (check) await wrapper.get('input[type=checkbox]').setValue(true)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
}

beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
})

describe('ApplyView', () => {
  it('links the terms so they can be read before accepting', async () => {
    const wrapper = await mountView()
    expect(wrapper.get('label a[href="/terms"]').attributes('target')).toBe('_blank')
  })

  it('validates ref pattern without an API call', async () => {
    const wrapper = await mountView()
    await fill(wrapper, 'Ab.c')
    expect(wrapper.text()).toContain('This partner link is invalid.')
    expect(api.POST).not.toHaveBeenCalled()
  })

  it('shows ref_taken from the API', async () => {
    api.POST.mockResolvedValue({ error: { code: 'ref_taken' }, response: { status: 409 } })
    const wrapper = await mountView()
    await fill(wrapper, 'my-ref')
    expect(wrapper.text()).toContain('This partner link is already taken.')
    expect(router.replace).not.toHaveBeenCalled()
  })

  it('requires the terms checkbox and posts the current version', async () => {
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('2026-11')
    await fill(wrapper, 'my-ref', false)
    expect(api.POST).not.toHaveBeenCalled()
    expect(wrapper.get('input[type=checkbox]').attributes('aria-invalid')).toBe('true')

    api.POST.mockResolvedValue({ data: { status: 'applied' } })
    api.GET.mockResolvedValue({ data: { ...me, partner: { status: 'applied' } } })
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.POST).toHaveBeenCalledWith('/v1/me/application', {
      body: { ref: 'my-ref', terms_version: '2026-11' },
    })
    expect(router.replace).toHaveBeenCalledWith('/status')
  })

  describe('product context', () => {
    const demoapp = { slug: 'demoapp', name: 'Demoapp', landing_url: 'https://demoapp.de' }

    it('names the product the visitor came from', async () => {
      route.query = { product: 'demoapp' }
      api.GET.mockResolvedValue({ data: demoapp })
      const wrapper = await mountView()
      expect(api.GET).toHaveBeenCalledWith('/v1/products/public/{slug}', { params: { path: { slug: 'demoapp' } } })
      expect(wrapper.get('[data-product-context]').text()).toBe('Application for the partner program – Demoapp')
    })

    it('ignores an unknown product', async () => {
      route.query = { product: 'nope' }
      api.GET.mockResolvedValue({ error: { code: 'not_found' }, response: { status: 404 } })
      const wrapper = await mountView()
      expect(wrapper.find('[data-product-context]').exists()).toBe(false)
    })

    it('ignores a missing or repeated param without a request', async () => {
      route.query = { product: ['a', 'b'] }
      const wrapper = await mountView()
      expect(api.GET).not.toHaveBeenCalled()
      expect(wrapper.find('[data-product-context]').exists()).toBe(false)
    })

    it('keeps the application program-wide', async () => {
      route.query = { product: 'demoapp' }
      api.GET.mockResolvedValue({ data: demoapp })
      api.POST.mockResolvedValue({ data: { status: 'applied' } })
      const wrapper = await mountView()
      await fill(wrapper, 'my-ref')
      expect(api.POST).toHaveBeenCalledWith('/v1/me/application', { body: { ref: 'my-ref', terms_version: '2026-11' } })
    })
  })
})
