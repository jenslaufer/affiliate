import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { login, endSession, buildAuthorizeUrl, handleCallback, refresh, storeTokens, loadTokens, safePath, restartOnce } from './oidc.js'

const ISSUER = 'https://auth.test/t/affiliate'

beforeEach(() => {
  vi.stubEnv('VITE_OIDC_ISSUER_URL', ISSUER + '/')
  vi.stubEnv('VITE_OIDC_CLIENT_ID', 'client-1')
  vi.stubGlobal('location', { origin: 'http://app.test', assign: vi.fn() })
  sessionStorage.clear()
})
afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

const tokenResponse = (body = { access_token: 'a', refresh_token: 'r', expires_in: 300 }, status = 200) =>
  vi.fn(async () => new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } }))

describe('oidc', () => {
  it('builds authorize url with S256 challenge and state', async () => {
    const url = new URL(await buildAuthorizeUrl('/partner/ledger'))
    expect(url.origin + url.pathname).toBe(`${ISSUER}/auth/authorize`)
    const q = url.searchParams
    expect(q.get('response_type')).toBe('code')
    expect(q.get('client_id')).toBe('client-1')
    expect(q.get('redirect_uri')).toBe('http://app.test/callback')
    expect(q.get('code_challenge_method')).toBe('S256')
    expect(q.get('state')).toBe(sessionStorage.getItem('oidc.state'))
    // challenge = base64url(sha256(verifier))
    const verifier = sessionStorage.getItem('oidc.verifier')
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier))
    const expected = Buffer.from(digest).toString('base64url')
    expect(q.get('code_challenge')).toBe(expected)
    expect(sessionStorage.getItem('oidc.returnTo')).toBe('/partner/ledger')
  })

  it('login redirects the browser to the authorize url', async () => {
    await login('/x')
    expect(location.assign).toHaveBeenCalledOnce()
    expect(location.assign.mock.calls[0][0]).toContain('/auth/authorize?')
  })

  it('parallel login() calls start one flow, so verifier and state stay matched', async () => {
    vi.resetModules()
    const { login: fresh } = await import('./oidc.js')
    await Promise.all([fresh('/a'), fresh('/b')])
    expect(location.assign).toHaveBeenCalledOnce()
    const state = new URL(location.assign.mock.calls[0][0]).searchParams.get('state')
    expect(sessionStorage.getItem('oidc.state')).toBe(state)
    expect(sessionStorage.getItem('oidc.returnTo')).toBe('/a')
  })

  it('login redirects again after a bfcache restore (pageshow, persisted)', async () => {
    vi.resetModules()
    const { login: fresh } = await import('./oidc.js')
    await fresh('/a')
    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    await fresh('/b')
    expect(location.assign).toHaveBeenCalledTimes(2)
  })

  it('rejects callback with wrong state', async () => {
    await buildAuthorizeUrl('/')
    const fetch = tokenResponse()
    await expect(handleCallback('http://app.test/callback?code=c&state=evil', fetch)).rejects.toThrow('state')
    expect(fetch).not.toHaveBeenCalled()
  })

  it('marks a callback without a login pending in this tab as orphan (mail link opened in a new tab)', async () => {
    const fetch = tokenResponse()
    await expect(handleCallback('http://app.test/callback?code=c&state=other-tab', fetch)).rejects.toMatchObject({ orphan: true })
    expect(fetch).not.toHaveBeenCalled()
  })

  it('a wrong state with a login pending is no orphan', async () => {
    await buildAuthorizeUrl('/')
    await expect(handleCallback('http://app.test/callback?code=c&state=evil', tokenResponse())).rejects.not.toHaveProperty('orphan')
  })

  it('restartOnce starts one new login per tab, then refuses until a callback matches', async () => {
    sessionStorage.setItem('oidc.returnTo', '/partner')
    expect(await restartOnce()).toBe(true)
    expect(location.assign).toHaveBeenCalledTimes(1)
    expect(await restartOnce()).toBe(false)
    const state = sessionStorage.getItem('oidc.state')
    await handleCallback(`http://app.test/callback?code=c&state=${state}`, tokenResponse())
    expect(await restartOnce()).toBe(true)
  })

  it('restartOnce reports false when the new login cannot start', async () => {
    vi.spyOn(crypto.subtle, 'digest').mockRejectedValueOnce(new Error('no subtle crypto'))
    expect(await restartOnce()).toBe(false)
    expect(location.assign).not.toHaveBeenCalled()
  })

  it('rejects callback with an error parameter', async () => {
    await buildAuthorizeUrl('/')
    const state = sessionStorage.getItem('oidc.state')
    await expect(
      handleCallback(`http://app.test/callback?error=access_denied&state=${state}`, tokenResponse()),
    ).rejects.toThrow('access_denied')
  })

  it('exchanges the code with the verifier and clears the one-time values', async () => {
    await buildAuthorizeUrl('/p')
    const state = sessionStorage.getItem('oidc.state')
    const verifier = sessionStorage.getItem('oidc.verifier')
    const fetch = tokenResponse()
    const tokens = await handleCallback(`http://app.test/callback?code=abc&state=${state}`, fetch)
    expect(tokens).toEqual({ access_token: 'a', refresh_token: 'r', expires_in: 300 })
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe(`${ISSUER}/auth/token`)
    const body = new URLSearchParams(init.body)
    expect(body.get('grant_type')).toBe('authorization_code')
    expect(body.get('code')).toBe('abc')
    expect(body.get('code_verifier')).toBe(verifier)
    expect(body.get('client_id')).toBe('client-1')
    expect(sessionStorage.getItem('oidc.state')).toBeNull()
    expect(sessionStorage.getItem('oidc.verifier')).toBeNull()
  })

  it('refresh posts the refresh token', async () => {
    const fetch = tokenResponse({ access_token: 'a2', refresh_token: 'r2', expires_in: 300 })
    const tokens = await refresh('r1', fetch)
    expect(tokens.access_token).toBe('a2')
    const body = new URLSearchParams(fetch.mock.calls[0][1].body)
    expect(body.get('grant_type')).toBe('refresh_token')
    expect(body.get('refresh_token')).toBe('r1')
  })

  it('throws when the token endpoint fails', async () => {
    await expect(refresh('r1', tokenResponse({ error: 'invalid_grant' }, 400))).rejects.toMatchObject({ message: 'invalid_grant', rejected: true })
  })

  it('stores tokens in sessionStorage, not localStorage', () => {
    storeTokens({ access_token: 'a', refresh_token: 'r', expires_in: 300 })
    expect(JSON.parse(sessionStorage.getItem('oidc.tokens')).access_token).toBe('a')
    expect(localStorage.length).toBe(0)
    expect(loadTokens().refresh_token).toBe('r')
    storeTokens(null)
    expect(loadTokens()).toBeNull()
  })

  it('keeps the id_token of the token response', async () => {
    const fetch = tokenResponse({ access_token: 'a', refresh_token: 'r', id_token: 'idt', expires_in: 300 })
    sessionStorage.setItem('oidc.state', 's')
    sessionStorage.setItem('oidc.verifier', 'v')
    const tokens = await handleCallback('http://app.test/callback?code=c&state=s', fetch)
    expect(tokens.id_token).toBe('idt')
  })

  it('endSession sends the browser to the issuer logout with hint and return address', () => {
    endSession('idt')
    const url = new URL(location.assign.mock.calls[0][0])
    expect(url.origin + url.pathname).toBe(`${ISSUER}/auth/logout`)
    expect(url.searchParams.get('client_id')).toBe('client-1')
    expect(url.searchParams.get('id_token_hint')).toBe('idt')
    expect(url.searchParams.get('post_logout_redirect_uri')).toBe('http://app.test/')
  })

  it('endSession omits the hint when there is no id_token', () => {
    endSession(undefined)
    expect(new URL(location.assign.mock.calls[0][0]).searchParams.has('id_token_hint')).toBe(false)
  })
})

describe('safePath', () => {
  it('keeps same-origin paths', () => expect(safePath('/ledger?x=1')).toBe('/ledger?x=1'))
  it.each([['//evil.example'], ['/\\evil.example'], ['https://evil.example'], [undefined], [['/a', '/b']], [{}]])(
    'falls back to / for %j',
    (path) => expect(safePath(path)).toBe('/'),
  )
})
