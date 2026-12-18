import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

vi.mock('../auth/oidc.js', async (orig) => ({
  ...(await orig()),
  login: vi.fn(),
  handleCallback: vi.fn(),
  refresh: vi.fn(),
  endSession: vi.fn(),
}))
import * as oidc from '../auth/oidc.js'
import { useAuthStore } from './auth.js'

const tokens = (n) => ({ access_token: `a${n}`, refresh_token: `r${n}`, expires_in: 300 })

beforeEach(() => {
  sessionStorage.clear()
  vi.clearAllMocks()
  setActivePinia(createPinia())
})

describe('auth store', () => {
  it('completeLogin keeps the token in memory and sessionStorage and returns the path', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    sessionStorage.setItem('oidc.returnTo', '/partner/ledger')
    const auth = useAuthStore()
    expect(await auth.completeLogin('http://x/callback?code=1')).toBe('/partner/ledger')
    expect(auth.token).toBe('a1')
    expect(auth.isLoggedIn).toBe(true)
    expect(localStorage.length).toBe(0)
  })

  it('restores the session after a reload', () => {
    sessionStorage.setItem('oidc.tokens', JSON.stringify(tokens(1)))
    expect(useAuthStore().token).toBe('a1')
  })

  it('refresh replaces the tokens', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockResolvedValue(tokens(2))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    expect(await auth.refresh()).toBe(true)
    expect(oidc.refresh).toHaveBeenCalledWith('r1')
    expect(auth.token).toBe('a2')
  })

  it('concurrent refreshes share one request', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockResolvedValue(tokens(2))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    await Promise.all([auth.refresh(), auth.refresh()])
    expect(oidc.refresh).toHaveBeenCalledOnce()
  })

  it('failed refresh logs out and resolves false', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockRejectedValue(Object.assign(new Error('invalid_grant'), { rejected: true }))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    expect(await auth.refresh()).toBe(false)
    expect(auth.isLoggedIn).toBe(false)
    expect(sessionStorage.getItem('oidc.tokens')).toBeNull()
  })

  it('keeps the old refresh token when the server does not rotate it', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockResolvedValue({ access_token: 'a2', expires_in: 300 })
    const auth = useAuthStore()
    await auth.completeLogin('u')
    await auth.refresh()
    oidc.refresh.mockResolvedValue({ access_token: 'a3', expires_in: 300 })
    expect(await auth.refresh()).toBe(true)
    expect(oidc.refresh).toHaveBeenLastCalledWith('r1')
    expect(auth.token).toBe('a3')
  })

  it('keeps the session when the refresh fails on a network error', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockRejectedValue(new TypeError('fetch failed'))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    expect(await auth.refresh()).toBe(false)
    expect(auth.token).toBe('a1')
  })

  it('refresh without a refresh token resolves false', async () => {
    expect(await useAuthStore().refresh()).toBe(false)
    expect(oidc.refresh).not.toHaveBeenCalled()
  })

  it('logout clears the session', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    auth.logout()
    expect(auth.token).toBeNull()
    expect(sessionStorage.getItem('oidc.tokens')).toBeNull()
  })

  it('signOut clears the session, then ends the Launch Kit session with the id_token', async () => {
    oidc.handleCallback.mockResolvedValue({ ...tokens(1), id_token: 'idt' })
    const auth = useAuthStore()
    await auth.completeLogin('u')
    auth.signOut()
    expect(auth.token).toBeNull()
    expect(sessionStorage.getItem('oidc.tokens')).toBeNull()
    expect(oidc.endSession).toHaveBeenCalledWith('idt')
  })

  it('a rejected refresh clears the session without leaving for the issuer', async () => {
    oidc.handleCallback.mockResolvedValue(tokens(1))
    oidc.refresh.mockRejectedValue(Object.assign(new Error('x'), { rejected: true }))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    expect(await auth.refresh()).toBe(false)
    expect(auth.token).toBeNull()
    expect(oidc.endSession).not.toHaveBeenCalled()
  })

  it('keeps the id_token when a refresh response has none', async () => {
    oidc.handleCallback.mockResolvedValue({ ...tokens(1), id_token: 'idt' })
    oidc.refresh.mockResolvedValue(tokens(2))
    const auth = useAuthStore()
    await auth.completeLogin('u')
    await auth.refresh()
    auth.signOut()
    expect(oidc.endSession).toHaveBeenCalledWith('idt')
  })
})
