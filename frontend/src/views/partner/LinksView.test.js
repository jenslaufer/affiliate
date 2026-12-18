import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const route = vi.hoisted(() => ({ query: {} }))
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
import { api } from '../../api/client.js'
import LinksView from './LinksView.vue'

const link = {
  product: { slug: 'tool', name: 'Tool', landing_url: 'https://tool.test' },
  url: 'https://tool.test/?via=anna',
  codes: ['ANNA10'],
}

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(LinksView, { global: { plugins: [pinia] } })
  await flushPromises()
  return w
}

beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
})

describe('LinksView', () => {
  it('copy link and code', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    api.GET.mockResolvedValue({ data: [link] })
    const w = await mountView()
    expect(w.text()).toContain('Tool')
    const buttons = w.findAll('button')
    expect(buttons).toHaveLength(2)
    await buttons[0].trigger('click')
    await buttons[1].trigger('click')
    expect(writeText).toHaveBeenNthCalledWith(1, 'https://tool.test/?via=anna')
    expect(writeText).toHaveBeenNthCalledWith(2, 'ANNA10')
  })

  it('shows an empty state without products', async () => {
    api.GET.mockResolvedValue({ data: [] })
    const w = await mountView()
    expect(w.find('input').exists()).toBe(false)
    expect(w.find('h2').exists()).toBe(true)
  })

  it('highlights the product from ?product=', async () => {
    route.query = { product: 'tool' }
    const other = { ...link, product: { slug: 'other', name: 'Other', landing_url: 'https://other.test' } }
    api.GET.mockResolvedValue({ data: [other, link] })
    const w = await mountView()
    const sections = w.findAll('section')
    expect(sections[0].attributes('aria-current')).toBeUndefined()
    expect(sections[1].attributes('aria-current')).toBe('true')
    expect(sections[1].classes()).toContain('border-border-strong')
  })

  it('highlights nothing without the param', async () => {
    api.GET.mockResolvedValue({ data: [link] })
    const w = await mountView()
    expect(w.get('section').attributes('aria-current')).toBeUndefined()
  })
})
