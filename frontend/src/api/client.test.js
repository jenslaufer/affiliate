import { describe, it, expect, vi } from 'vitest'
import { createApi } from './client.js'

const json = (status, body, type = 'application/json') =>
  new Response(JSON.stringify(body), { status, headers: { 'content-type': type } })

function setup(response, opts = {}) {
  const fetch = vi.fn(async () => response)
  const onUnauthorized = vi.fn()
  const api = createApi({ baseUrl: 'http://x.test', getToken: () => 'tok', onUnauthorized, fetch, ...opts })
  return { api, fetch, onUnauthorized }
}

describe('createApi', () => {
  it('adds bearer header', async () => {
    const { api, fetch } = setup(json(200, { status: 'ok' }))
    await api.GET('/healthz')
    expect(fetch.mock.calls[0][0].headers.get('authorization')).toBe('Bearer tok')
  })

  it('sends no authorization header without a token', async () => {
    const { api, fetch } = setup(json(200, {}), { getToken: () => null })
    await api.GET('/healthz')
    expect(fetch.mock.calls[0][0].headers.has('authorization')).toBe(false)
  })

  it('parses problem+json into {code}', async () => {
    const problem = { type: 'about:blank', title: 'Conflict', status: 409, code: 'code_taken' }
    const { api } = setup(json(409, problem, 'application/problem+json'))
    const { error, response } = await api.GET('/healthz')
    expect(response.status).toBe(409)
    expect(error.code).toBe('code_taken')
  })

  it('calls onUnauthorized on 401', async () => {
    const problem = { type: 'about:blank', title: 'Unauthorized', status: 401, code: 'unauthorized' }
    const { api, onUnauthorized } = setup(json(401, problem, 'application/problem+json'))
    await api.GET('/healthz')
    expect(onUnauthorized).toHaveBeenCalledOnce()
  })
})
