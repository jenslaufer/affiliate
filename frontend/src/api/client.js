// The one place that talks HTTP. Components import types from schema.d.ts and
// call `api` from here; no URL strings or fetch calls anywhere else.
import createClient from 'openapi-fetch'

/**
 * On a 401 the request is retried exactly once, after `refresh()` reports new
 * tokens. When there is no refresh, it fails, or the retry is 401 again,
 * `onUnauthorized()` runs (login redirect) and the 401 response is returned.
 * @param {object} opts
 * @param {string} opts.baseUrl
 * @param {() => string | null | undefined} opts.getToken  current bearer token
 * @param {() => Promise<boolean>} [opts.refresh]  resolves true when new tokens are in place
 * @param {() => void} opts.onUnauthorized  called when the 401 is final
 * @param {typeof fetch} [opts.fetch]  for tests
 * @returns {import('openapi-fetch').Client<import('./schema').paths>}
 */
export function createApi({ baseUrl, getToken, refresh, onUnauthorized, fetch }) {
  const send = fetch ?? ((request) => globalThis.fetch(request))
  const client = createClient({ baseUrl, fetch: send })
  const copies = new WeakMap() // unsent clones, kept for the retry
  client.use({
    onRequest({ request }) {
      copies.set(request, request.clone())
      const token = getToken?.()
      if (token) request.headers.set('Authorization', `Bearer ${token}`)
      return request
    },
    async onResponse({ request, response }) {
      if (response.status !== 401) return
      if (await refresh?.()) {
        const retry = copies.get(request)
        const token = getToken?.()
        if (token) retry.headers.set('Authorization', `Bearer ${token}`)
        response = await send(retry)
      }
      if (response.status === 401) onUnauthorized?.()
      return response
    },
  })
  return client
}

// wireAuth() installs the real hooks through configureApi().
let hooks = { getToken: () => null, refresh: async () => false, onUnauthorized: () => {} }
export const configureApi = (next) => { hooks = { ...hooks, ...next } }

export const api = createApi({
  baseUrl: import.meta.env.VITE_API_BASE ?? '',
  getToken: () => hooks.getToken(),
  refresh: () => hooks.refresh(),
  onUnauthorized: () => hooks.onUnauthorized(),
})
