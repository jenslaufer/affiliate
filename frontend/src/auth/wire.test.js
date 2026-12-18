import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

vi.mock('./oidc.js', async (orig) => ({ ...(await orig()), login: vi.fn(), refresh: vi.fn() }))
import * as oidc from './oidc.js'
import { createApi } from '../api/client.js'
import { useAuthStore } from '../stores/auth.js'
import { wireAuth } from './wire.js'
import { setPendingTarget } from '../router/pending.js'

const problem = () =>
  new Response(JSON.stringify({ code: 'unauthorized' }), { status: 401, headers: { 'content-type': 'application/problem+json' } })
const ok = () => new Response(JSON.stringify({ status: 'ok' }), { status: 200, headers: { 'content-type': 'application/json' } })

function setup(responses, current = '/partner/ledger') {
  setActivePinia(createPinia())
  sessionStorage.setItem('oidc.tokens', JSON.stringify({ access_token: 'old', refresh_token: 'r1' }))
  const router = { currentRoute: { value: { fullPath: current } } }
  let hooks
  wireAuth(router, (h) => (hooks = h))
  const fetch = vi.fn(async () => responses.shift())
  return { api: createApi({ baseUrl: 'http://x.test', ...hooks, fetch }), fetch }
}

beforeEach(() => {
  setPendingTarget(null)
  sessionStorage.clear()
  vi.clearAllMocks()
})

describe('401 handling', () => {
  it('retries once after refresh', async () => {
    oidc.refresh.mockResolvedValue({ access_token: 'new', refresh_token: 'r2' })
    const { api, fetch } = setup([problem(), ok()])
    const { data, response } = await api.GET('/healthz')
    expect(response.status).toBe(200)
    expect(data).toEqual({ status: 'ok' })
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch.mock.calls[0][0].headers.get('authorization')).toBe('Bearer old')
    expect(fetch.mock.calls[1][0].headers.get('authorization')).toBe('Bearer new')
    expect(oidc.login).not.toHaveBeenCalled()
  })

  it('retries a POST with its body', async () => {
    oidc.refresh.mockResolvedValue({ access_token: 'new', refresh_token: 'r2' })
    const { api, fetch } = setup([problem(), ok()])
    const { response } = await api.POST('/partner/apply', { body: { name: 'x' } })
    expect(response.status).toBe(200)
    expect(await fetch.mock.calls[1][0].json()).toEqual({ name: 'x' })
  })

  it('redirects to login with return path when refresh fails', async () => {
    oidc.refresh.mockRejectedValue(new Error('invalid_grant'))
    const { api, fetch } = setup([problem()])
    await api.GET('/healthz')
    expect(fetch).toHaveBeenCalledOnce()
    expect(oidc.login).toHaveBeenCalledWith('/partner/ledger')
  })

  it('does not loop when the retry is 401 again', async () => {
    oidc.refresh.mockResolvedValue({ access_token: 'new', refresh_token: 'r2' })
    const { api, fetch } = setup([problem(), problem()])
    const { response } = await api.GET('/healthz')
    expect(response.status).toBe(401)
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(oidc.refresh).toHaveBeenCalledOnce()
    expect(oidc.login).toHaveBeenCalledWith('/partner/ledger')
  })

  it('shares one refresh between concurrent 401s', async () => {
    oidc.refresh.mockResolvedValue({ access_token: 'new', refresh_token: 'r2' })
    const { api } = setup([problem(), problem(), ok(), ok()])
    await Promise.all([api.GET('/healthz'), api.GET('/healthz')])
    expect(oidc.refresh).toHaveBeenCalledOnce()
    expect(useAuthStore().token).toBe('new')
  })

  it('returns to the target of a navigation in flight, not to the route it came from', async () => {
    oidc.refresh.mockRejectedValue(new Error('invalid_grant'))
    setPendingTarget('/ledger?page=2')
    const { api } = setup([problem()], '/')
    await api.GET('/healthz')
    expect(oidc.login).toHaveBeenCalledWith('/ledger?page=2')
  })

  it.each(['/callback?code=c&state=s', '/error?to=%2Fledger'])('never saves %s as the return path', async (current) => {
    oidc.refresh.mockRejectedValue(new Error('invalid_grant'))
    sessionStorage.setItem('oidc.returnTo', '/payouts')
    const { api } = setup([problem()], current)
    await api.GET('/healthz')
    expect(oidc.login).toHaveBeenCalledWith('/payouts')
  })
})
