import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'

vi.mock('../api/client.js', () => ({ api: { GET: vi.fn(), POST: vi.fn() } }))
import { api } from '../api/client.js'
import { routes, installGuard } from './index.js'
import { useAuthStore } from '../stores/auth.js'
import { getPendingTarget } from './pending.js'

const stub = { template: '<div />' }
const extra = [
  { path: '/partner', component: stub, meta: { partner: true, statuses: ['active'] } },
]

async function navigate({ loggedIn = true, status = 'active', isAdmin = false, to, me }) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const auth = useAuthStore()
  auth.login = vi.fn()
  let signedIn = loggedIn
  Object.defineProperty(auth, 'isLoggedIn', { get: () => signedIn })
  auth.dropSession = () => { signedIn = false }
  api.GET.mockImplementation(me ?? (async () => ({
    data: { partner: { status }, is_admin: isAdmin, current_terms_version: 'v1' },
  })))
  const router = createRouter({ history: createMemoryHistory(), routes: [...routes, ...extra] })
  installGuard(router)
  await router.push('/callback') // public start
  await router.push(to).catch(() => {})
  return { path: router.currentRoute.value.fullPath, auth, route: router.currentRoute.value }
}

beforeEach(() => vi.clearAllMocks())

describe('guards route partner by status', () => {
  it.each([
    ['none', '/partner', '/apply'],
    ['none', '/apply', '/apply'],
    ['none', '/status', '/apply'],
    ['applied', '/partner', '/status'],
    ['applied', '/status', '/status'],
    ['applied', '/apply', '/status'],
    ['rejected', '/partner', '/status'],
    ['suspended', '/partner', '/status'],
    ['suspended', '/status', '/status'],
    ['active', '/partner', '/partner'],
    ['active', '/apply', '/dashboard'],
    ['active', '/status', '/dashboard'],
    ['active', '/dashboard', '/dashboard'],
    ['active', '/payouts/x', '/payouts/x'],
    ['none', '/dashboard', '/apply'],
    ['applied', '/settings', '/status'],
    ['suspended', '/ledger', '/status'],
  ])('status %s on %s ends on %s', async (status, to, expected) => {
    expect((await navigate({ status, to })).path).toBe(expected)
  })

  it('keeps the landing page public', async () => {
    const { path, auth } = await navigate({ loggedIn: false, to: '/' })
    expect(path).toBe('/')
    expect(auth.login).not.toHaveBeenCalled()
  })

  it('keeps the product partner page /p/:slug public', async () => {
    const { path, auth } = await navigate({ loggedIn: false, to: '/p/demoapp' })
    expect(path).toBe('/p/demoapp')
    expect(auth.login).not.toHaveBeenCalled()
    expect(routes.find((r) => r.path === '/p/:slug').name).toBe('ProductPartnerView')
  })

  it('starts the login for a protected route when signed out', async () => {
    const { auth } = await navigate({ loggedIn: false, to: '/partner?x=1' })
    expect(auth.login).toHaveBeenCalledWith('/partner?x=1')
    expect(api.GET).not.toHaveBeenCalled()
  })

  it('sends non-admins away from admin routes and lets admins in', async () => {
    expect((await navigate({ to: '/admin' })).path).toBe('/')
    expect((await navigate({ to: '/admin', isAdmin: true, status: 'none' })).path).toBe('/admin/overview')
    expect((await navigate({ to: '/admin/partners/p1', isAdmin: true, status: 'none' })).path).toBe('/admin/partners/p1')
    expect((await navigate({ to: '/admin/partners/p1' })).path).toBe('/')
  })

  it('shows the error view with the target when /v1/me fails with a problem', async () => {
    const { route } = await navigate({ to: '/ledger', me: async () => ({ error: { code: 'internal' } }) })
    expect([route.path, route.query.to]).toEqual(['/error', '/ledger'])
  })

  it('shows the error view when /v1/me throws a network error', async () => {
    const { route } = await navigate({ to: '/admin/partners?x=1', me: async () => { throw new TypeError('network') } })
    expect([route.path, route.query.to]).toEqual(['/error', '/admin/partners?x=1'])
  })

  it('exposes the target of a navigation in flight, so a 401 returns there', async () => {
    let seen
    const { auth } = await navigate({
      to: '/ledger',
      me: async () => { seen = getPendingTarget(); return { error: { code: 'unauthorized' } } },
    })
    expect(seen).toBe('/ledger')
    expect(getPendingTarget()).toBeNull()
    expect(auth).toBeTruthy()
  })

  it('does not show the error view when the failure signed the user out (login is starting)', async () => {
    let auth
    const { route } = await navigate({
      to: '/ledger',
      me: async () => { useAuthStore().dropSession(); return { error: { code: 'unauthorized' } } },
    })
    expect(route.path).not.toBe('/error')
    expect(auth).toBeUndefined()
  })
})
