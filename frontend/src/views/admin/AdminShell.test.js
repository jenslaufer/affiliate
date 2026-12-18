import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useMeStore } from '../../stores/me.js'
import { useAuthStore } from '../../stores/auth.js'

const router = { replace: vi.fn() }
vi.mock('vue-router', () => ({ useRouter: () => router }))
import AdminShell from './AdminShell.vue'

function shell(me) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useMeStore().me = me
  const auth = useAuthStore()
  auth.signOut = vi.fn()
  const w = mount(AdminShell, { global: { plugins: [pinia], stubs: { AppLayout: true } } })
  return { layout: w.getComponent({ name: 'AppLayout' }), auth }
}
const routes = (layout) => layout.props('sections').map((s) => [s.key, s.items.map((i) => i.to)])

describe('AdminShell', () => {
  it('shows the admin nav and logs out to the landing page', () => {
    const { layout, auth } = shell({ partner: { email: 'root@x.test', status: 'none' }, is_admin: true })
    expect(layout.props('email')).toBe('root@x.test')
    expect(routes(layout)).toEqual([['admin', ['/admin/overview', '/admin/programs', '/admin/partners', '/admin/referrals', '/admin/misses', '/admin/products', '/admin/issuers', '/admin/ledger', '/admin/payouts']]])
    layout.vm.$emit('logout')
    expect(auth.signOut).toHaveBeenCalled()
  })

  it('an admin who is also an active partner sees both sections', () => {
    const { layout } = shell({ partner: { email: 'a@x.test', status: 'active' }, is_admin: true })
    expect(routes(layout).map(([key]) => key)).toEqual(['admin', 'partner'])
  })
})
