// OIDC Authorization Code flow with PKCE against the Launch Kit tenant.
// Pure functions plus sessionStorage; the Pinia store owns the in-memory state.
// The issuer and client come from the program this host resolves to (program.js),
// read at call time so the program loaded at startup is in place.
import { programOidc } from '../program.js'
const cfg = () => programOidc()
const redirectUri = () => `${location.origin}/callback`

const KEY = { verifier: 'oidc.verifier', state: 'oidc.state', returnTo: 'oidc.returnTo', tokens: 'oidc.tokens', restarted: 'oidc.restarted' }

const base64url = (bytes) => btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
const random = () => base64url(crypto.getRandomValues(new Uint8Array(32)))

export async function buildAuthorizeUrl(returnTo = '/') {
  const { issuer, clientId } = cfg()
  const verifier = random()
  const state = random()
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier))
  sessionStorage.setItem(KEY.verifier, verifier)
  sessionStorage.setItem(KEY.state, state)
  sessionStorage.setItem(KEY.returnTo, returnTo)
  const query = new URLSearchParams({
    response_type: 'code',
    client_id: clientId,
    redirect_uri: redirectUri(),
    scope: 'openid profile email',
    state,
    code_challenge: base64url(new Uint8Array(digest)),
    code_challenge_method: 'S256',
  })
  return `${issuer}/auth/authorize?${query}`
}

let starting = null

// A page restored from the back/forward cache keeps its module state: start fresh.
if (typeof addEventListener === 'function') addEventListener('pageshow', (event) => event.persisted && (starting = null))

/** Starts the login. Parallel calls (several final 401s at once) share one flow, so verifier and state stay matched. */
export function login(returnTo = '/') {
  const mine = (starting ??= buildAuthorizeUrl(returnTo)
    .then((url) => location.assign(url))
    .finally(() => { if (starting === mine) starting = null }))
  return mine
}

/** Ends the Launch Kit session (OIDC RP-initiated logout); the issuer sends the browser back to `/`. */
export function endSession(idToken) {
  const { issuer, clientId } = cfg()
  const query = new URLSearchParams({ client_id: clientId, post_logout_redirect_uri: `${location.origin}/` })
  if (idToken) query.set('id_token_hint', idToken)
  location.assign(`${issuer}/auth/logout?${query}`)
}

async function tokenRequest(params, fetchFn) {
  const { issuer, clientId } = cfg()
  const res = await fetchFn(`${issuer}/auth/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ ...params, client_id: clientId }),
  })
  const body = await res.json().catch(() => ({}))
  // `rejected` marks an answer from the server, as opposed to a network failure.
  if (!res.ok) throw Object.assign(new Error(body.error || `token request failed (${res.status})`), { rejected: true })
  const { access_token, refresh_token, id_token, expires_in } = body
  return { access_token, refresh_token, id_token, expires_in }
}

/** Validates state, exchanges the code, clears the one-time values. */
export async function handleCallback(url, fetchFn = globalThis.fetch) {
  const params = new URL(url).searchParams
  const state = sessionStorage.getItem(KEY.state)
  const verifier = sessionStorage.getItem(KEY.verifier)
  sessionStorage.removeItem(KEY.state)
  sessionStorage.removeItem(KEY.verifier)
  // No login started in this tab: a mail link (sign-up verification) opened the callback in a new tab.
  if (!state) throw Object.assign(new Error('no login pending in this tab'), { orphan: true })
  sessionStorage.removeItem(KEY.restarted)
  if (params.get('state') !== state) throw new Error('invalid state')
  if (params.get('error')) throw new Error(params.get('error'))
  if (!params.get('code') || !verifier) throw new Error('missing code')
  return tokenRequest(
    { grant_type: 'authorization_code', code: params.get('code'), redirect_uri: redirectUri(), code_verifier: verifier },
    fetchFn,
  )
}

export const refresh = (refreshToken, fetchFn = globalThis.fetch) =>
  tokenRequest({ grant_type: 'refresh_token', refresh_token: refreshToken }, fetchFn)

/**
 * Discards an orphan callback's code and starts a login in this tab. The Launch Kit session
 * answers at once without a form. Resolves true when started; false after one restart (the flag
 * stays set until a callback matches, which is the loop guard) or when the login cannot start.
 */
export async function restartOnce() {
  if (sessionStorage.getItem(KEY.restarted)) return false
  sessionStorage.setItem(KEY.restarted, '1')
  try {
    await login(peekReturnTo())
    return true
  } catch {
    return false
  }
}

/** The saved return path, left in place (for a retry after a failed callback). */
export const peekReturnTo = () => sessionStorage.getItem(KEY.returnTo) ?? '/'

/** The path if it stays on this origin, else `/`. */
export const safePath = (path) => (typeof path === 'string' && /^\/(?![/\\])/.test(path) ? path : '/')

/** The path to return to after login. Same-origin paths only. */
export function takeReturnTo() {
  const path = sessionStorage.getItem(KEY.returnTo)
  sessionStorage.removeItem(KEY.returnTo)
  return safePath(path)
}

export function storeTokens(tokens) {
  if (tokens) sessionStorage.setItem(KEY.tokens, JSON.stringify(tokens))
  else sessionStorage.removeItem(KEY.tokens)
}

export function loadTokens() {
  try {
    return JSON.parse(sessionStorage.getItem(KEY.tokens))
  } catch {
    return null
  }
}
