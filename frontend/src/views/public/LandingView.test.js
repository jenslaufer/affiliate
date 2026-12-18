import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { testI18n } from '../../test/i18n.js'

vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn() } }))
import { api } from '../../api/client.js'
import LandingView from './LandingView.vue'

const RouterLink = { props: ['to'], template: '<a :href="to"><slot /></a>' }
const mountView = (locale = 'en') =>
  mount(LandingView, { global: { plugins: [testI18n(locale)], stubs: { RouterLink } } })

beforeEach(() => vi.clearAllMocks())

describe('LandingView', () => {
  it('links each public product to its partner page', async () => {
    api.GET.mockResolvedValue({
      data: [
        { slug: 'a', name: 'Alpha', landing_url: 'https://alpha.example' },
        { slug: 'b', name: 'Beta', landing_url: 'https://beta.example' },
      ],
    })
    const wrapper = mountView()
    await flushPromises()
    expect(api.GET).toHaveBeenCalledWith('/v1/products/public')
    expect(wrapper.text()).toContain('Alpha')
    expect(wrapper.get('a[href="/p/b"]').text()).toBe('Beta')
  })

  it('offers the application in German by default copy', async () => {
    api.GET.mockResolvedValue({ data: [] })
    const wrapper = mountView('de')
    await flushPromises()
    expect(wrapper.get('h1').text()).toBe('Partnerprogramm')
    expect(wrapper.get('a[href="/apply"]').text()).toBe('Partner werden')
  })

  it('links the terms in the footer', async () => {
    api.GET.mockResolvedValue({ data: [] })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('footer a[href="/terms"]').text()).toBe('Partner terms')
  })

  it('shows a retry when the products fail to load', async () => {
    api.GET.mockResolvedValueOnce({ error: { code: 'internal' } }).mockResolvedValueOnce({ data: [] })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})
