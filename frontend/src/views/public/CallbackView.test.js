import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../../auth/oidc.js', async (orig) => ({ ...(await orig()), login: vi.fn(), handleCallback: vi.fn(), restartOnce: vi.fn() }))
import * as oidc from '../../auth/oidc.js'
import CallbackView from './CallbackView.vue'

const router = { replace: vi.fn() }
vi.mock('vue-router', () => ({ useRouter: () => router }))

const mountView = () => mount(CallbackView, { global: { plugins: [createPinia()] } })

beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
  setActivePinia(createPinia())
})

describe('CallbackView', () => {
  it('completes the login and navigates to the saved path', async () => {
    oidc.handleCallback.mockResolvedValue({ access_token: 'a', refresh_token: 'r' })
    sessionStorage.setItem('oidc.returnTo', '/partner/ledger')
    mountView()
    await flushPromises()
    expect(router.replace).toHaveBeenCalledWith('/partner/ledger')
  })

  it('shows the error and offers a new login', async () => {
    oidc.handleCallback.mockRejectedValue(new Error('invalid state'))
    sessionStorage.setItem('oidc.returnTo', '/partner/ledger')
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Sign-in failed.')
    expect(router.replace).not.toHaveBeenCalled()
    await wrapper.get('button').trigger('click')
    expect(oidc.login).toHaveBeenCalledWith('/partner/ledger')
  })
  it('restarts the login silently when the callback belongs to another tab', async () => {
    oidc.handleCallback.mockRejectedValue(Object.assign(new Error('no login pending'), { orphan: true }))
    oidc.restartOnce.mockResolvedValue(true)
    const wrapper = mountView()
    await flushPromises()
    expect(oidc.restartOnce).toHaveBeenCalled()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.find('[role=status]').exists()).toBe(true)
  })

  it('shows the error when the silent restart was already used', async () => {
    oidc.handleCallback.mockRejectedValue(Object.assign(new Error('no login pending'), { orphan: true }))
    oidc.restartOnce.mockResolvedValue(false)
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Sign-in failed.')
  })
})
