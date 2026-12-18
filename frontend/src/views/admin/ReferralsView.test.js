import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

const { route, router, confirm } = await vi.hoisted(async () => {
  const { reactive } = await import('vue')
  return { route: reactive({ query: {} }), router: { replace: vi.fn() }, confirm: vi.fn() }
})
vi.mock('../../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn() } }))
vi.mock('../../composables/useConfirm.js', () => ({ useConfirm: () => ({ confirm }) }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
import { api } from '../../api/client.js'
import { useToastStore } from '../../stores/toast.js'
import { createPinia, setActivePinia } from 'pinia'
import ReferralsView from './ReferralsView.vue'

const referral = (id, over = {}) => ({
  id, partner_id: 'p1', product_id: 'pr1', stripe_account: 'acct', stripe_customer: `cus_${id}`,
  source: 'link', bound_at: '2026-11-01T10:00:00Z', ...over,
})
const blocked = (id) => referral(id, { blocked_reason: 'self_referral' })

let pinia
async function mountView() {
  pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(ReferralsView, { global: { plugins: [pinia] } })
  mounted.push(w)
  await flushPromises()
  return w
}
const unblockButton = (w) => w.findAll('button').find((b) => b.text() === 'Unblock')

// A mounted view keeps watching the shared route, so each test unmounts its own.
const mounted = []
afterEach(() => mounted.splice(0).forEach((w) => w.unmount()))
beforeEach(() => {
  vi.clearAllMocks()
  route.query = {}
})

describe('ReferralsView', () => {
  it('filters blocked via query', async () => {
    route.query = { blocked: 'true' }
    api.GET.mockResolvedValue({ data: { items: [blocked('r1')] } })
    const w = await mountView()
    expect(api.GET).toHaveBeenCalledWith('/v1/admin/referrals', { params: { query: { blocked: true } } })
    expect(w.get('select').element.value).toBe('true')
    await w.get('select').setValue('false')
    expect(router.replace).toHaveBeenCalledWith({ query: { blocked: 'false' } })
    await w.get('select').setValue('')
    expect(router.replace).toHaveBeenLastCalledWith({ query: {} })
  })

  it('shows the block reason and offers unblock only on blocked rows', async () => {
    api.GET.mockResolvedValue({ data: { items: [blocked('r1'), referral('r2')] } })
    const w = await mountView()
    expect(w.text()).toContain('Self-referrals do not count.')
    expect(w.findAll('button').filter((b) => b.text() === 'Unblock')).toHaveLength(1)
  })

  it('unblock referral confirms and refreshes', async () => {
    api.GET
      .mockResolvedValueOnce({ data: { items: [blocked('r1')] } })
      .mockResolvedValueOnce({ data: { items: [referral('r1')] } })
    api.POST.mockResolvedValue({ data: referral('r1') })
    const w = await mountView()

    confirm.mockResolvedValueOnce(false)
    await unblockButton(w).trigger('click')
    await flushPromises()
    expect(api.POST).not.toHaveBeenCalled()

    confirm.mockResolvedValueOnce(true)
    await unblockButton(w).trigger('click')
    await flushPromises()
    expect(api.POST).toHaveBeenCalledWith('/v1/admin/referrals/{id}/unblock', { params: { path: { id: 'r1' } } })
    expect(api.GET).toHaveBeenCalledTimes(2)
    expect(unblockButton(w)).toBeUndefined()
  })

  it('shows the problem when unblocking fails, and keeps the list', async () => {
    api.GET.mockResolvedValue({ data: { items: [blocked('r1')] } })
    api.POST.mockResolvedValue({ error: { code: 'not_blocked' } })
    confirm.mockResolvedValue(true)
    const w = await mountView()
    await unblockButton(w).trigger('click')
    await flushPromises()
    expect(useToastStore(pinia).toasts.map((t) => t.message)).toContain('The entry is not blocked.')
    expect(api.GET).toHaveBeenCalledTimes(1)
  })

  it('disables unblock while the request runs', async () => {
    api.GET.mockResolvedValue({ data: { items: [blocked('r1')] } })
    let finish
    api.POST.mockReturnValue(new Promise((r) => { finish = r }))
    confirm.mockResolvedValue(true)
    const w = await mountView()
    await unblockButton(w).trigger('click')
    await flushPromises()
    expect(unblockButton(w).attributes('disabled')).toBeDefined()
    finish({ error: { code: 'internal' } })
    await flushPromises()
    expect(unblockButton(w).attributes('disabled')).toBeUndefined()
  })
})
