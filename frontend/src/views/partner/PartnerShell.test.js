import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useMeStore } from '../../stores/me.js'
import { useAuthStore } from '../../stores/auth.js'

const router = { replace: vi.fn() }
vi.mock('vue-router', () => ({ useRouter: () => router }))
import PartnerShell from './PartnerShell.vue'

describe('PartnerShell', () => {
  it('wraps AppLayout with the partner nav and logs out to the landing page', () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    useMeStore().me = { partner: { email: 'a@b.test', status: 'active' }, is_admin: false }
    const auth = useAuthStore()
    auth.signOut = vi.fn()
    const w = mount(PartnerShell, { global: { plugins: [pinia], stubs: { AppLayout: true } } })
    const layout = w.getComponent({ name: 'AppLayout' })
    expect(layout.props('email')).toBe('a@b.test')
    expect(layout.props('sections')[0].items.map((i) => i.to)).toEqual(['/dashboard', '/links', '/ledger', '/payouts'])
    layout.vm.$emit('logout')
    expect(auth.signOut).toHaveBeenCalled()
  })

  it('adds the admin section for an admin', () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    useMeStore().me = { partner: { email: 'a@b.test', status: 'active' }, is_admin: true }
    const w = mount(PartnerShell, { global: { plugins: [pinia], stubs: { AppLayout: true } } })
    const sections = w.getComponent({ name: 'AppLayout' }).props('sections')
    expect(sections.map((s) => s.key)).toEqual(['partner', 'admin'])
    expect(sections[1].items.map((i) => i.to)).toContain('/admin/partners')
  })
})
