import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'

const router = { replace: vi.fn() }
let query = {}
vi.mock('vue-router', () => ({ useRouter: () => router, useRoute: () => ({ query }) }))
import ErrorView from './ErrorView.vue'

beforeEach(() => vi.clearAllMocks())

describe('ErrorView', () => {
  it('shows the failure and retries the target', async () => {
    query = { to: '/ledger?x=1' }
    const w = mount(ErrorView)
    expect(w.get('[role=alert]').text()).toContain('could not be loaded')
    await w.get('button').trigger('click')
    expect(router.replace).toHaveBeenCalledWith('/ledger?x=1')
  })

  it.each([undefined, '//evil.test', 'https://evil.test'])('falls back to / for the target %s', async (to) => {
    query = { to }
    const w = mount(ErrorView)
    await w.get('button').trigger('click')
    expect(router.replace).toHaveBeenCalledWith('/')
  })
})
