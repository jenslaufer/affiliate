import { readFileSync } from 'node:fs'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const file = `${import.meta.dirname}/../backend/internal/snippet/s.js`
const src = readFileSync(file, 'utf8')
const SCRIPT_SRC = 'https://aff.example.com/s.js'

let jar, writes

// Replaces document.cookie with a recording jar; max-age=0 deletes.
function installCookies() {
  jar = new Map()
  writes = []
  Object.defineProperty(document, 'cookie', {
    configurable: true,
    get: () => [...jar].map(([k, v]) => `${k}=${v}`).join('; '),
    set: (raw) => {
      writes.push(raw)
      const [pair] = raw.split(';')
      const i = pair.indexOf('=')
      jar.set(pair.slice(0, i).trim(), pair.slice(i + 1))
    },
  })
}

function load({ url = 'https://demoapp.de/pricing?via=alice', attrs = {}, fetchImpl } = {}) {
  window.happyDOM.setURL(url)
  installCookies()
  delete window.affiliate
  const script = document.createElement('script')
  script.setAttribute('data-product', 'demoapp')
  Object.entries(attrs).forEach(([k, v]) => script.setAttribute(k, v))
  Object.defineProperty(script, 'src', { value: SCRIPT_SRC })
  Object.defineProperty(document, 'currentScript', { configurable: true, value: script })
  const fetchMock = fetchImpl ?? vi.fn(async () => ({ ok: true, status: 201, json: async () => ({ click_id: 'abcdefghjkmn', cookie_days: 30 }) }))
  vi.stubGlobal('fetch', fetchMock)
  window.eval(src)
  return fetchMock
}

const flush = () => new Promise((r) => setTimeout(r, 0))

beforeEach(() => vi.unstubAllGlobals())

describe('snippet', () => {
  it('ignores a ref that does not match the service pattern (no cookie attribute injection)', async () => {
    const fetchMock = load({ url: 'https://demoapp.de/?via=x%3B%20domain%3Devil.com', attrs: { 'data-consent': 'none' } })
    await flush()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(writes).toEqual([])
  })

  it('ignores ?ref=, which sites use for their own tracking', async () => {
    const fetchMock = load({ url: 'https://demoapp.de/?ref=alice', attrs: { 'data-consent': 'none' } })
    await flush()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(writes).toEqual([])
  })

  it('writes no aff_ref for a malformed click id', async () => {
    load({
      attrs: { 'data-consent': 'none' },
      fetchImpl: vi.fn(async () => ({ ok: true, json: async () => ({ click_id: 'x; domain=evil', cookie_days: 30 }) })),
    })
    await flush()
    expect(writes.some((w) => w.startsWith('aff_ref='))).toBe(false)
  })

  it('does nothing without consent', async () => {
    const f = load()
    await flush()
    expect(f).not.toHaveBeenCalled()
    expect(writes).toEqual([])
  })

  it('consent() triggers tracking', async () => {
    const f = load()
    window.affiliate.consent()
    await flush()
    expect(f).toHaveBeenCalledTimes(1)
    const [url, init] = f.mock.calls[0]
    expect(url).toBe('https://aff.example.com/v1/clicks')
    expect(init.method).toBe('POST')
    expect(init.keepalive).toBe(true)
    const body = JSON.parse(init.body)
    expect(body).toMatchObject({ product: 'demoapp', ref: 'alice', path: '/pricing' })
    expect(body.visitor_id).toMatch(/^[A-Za-z0-9-]{1,64}$/)
    expect(jar.get('aff_ref')).toBe('alice.abcdefghjkmn')
    const refWrite = writes.find((w) => w.startsWith('aff_ref='))
    expect(refWrite).toContain('max-age=2592000')
    expect(refWrite).toContain('path=/')
    expect(refWrite).toMatch(/samesite=lax/i)
    expect(refWrite).toMatch(/secure/i)
    const vidWrite = writes.find((w) => w.startsWith('aff_vid='))
    expect(vidWrite).toContain(`max-age=${365 * 86400}`)
    expect(jar.get('aff_vid')).toBe(body.visitor_id)
    expect(window.affiliate.ref()).toBe('alice.abcdefghjkmn')
  })

  it('tracks once and reuses the visitor id', async () => {
    const f = load()
    window.affiliate.consent()
    window.affiliate.consent()
    await flush()
    expect(f).toHaveBeenCalledTimes(1)
  })

  it('consent() without ?ref does nothing', async () => {
    const f = load({ url: 'https://demoapp.de/' })
    window.affiliate.consent()
    await flush()
    expect(f).not.toHaveBeenCalled()
  })

  it('data-consent="none" tracks immediately', async () => {
    const f = load({ attrs: { 'data-consent': 'none' } })
    await flush()
    expect(f).toHaveBeenCalledTimes(1)
    expect(jar.get('aff_ref')).toBe('alice.abcdefghjkmn')
  })

  it('last click wins', async () => {
    const f = load({ url: 'https://demoapp.de/?via=new', attrs: { 'data-consent': 'none' } })
    jar.set('aff_ref', 'old.abc')
    window.affiliate.consent()
    await flush()
    expect(jar.get('aff_ref')).toBe('new.abcdefghjkmn')
    expect(f).toHaveBeenCalledTimes(1)
  })

  it('404 leaves the existing cookie', async () => {
    const f = vi.fn(async () => ({ ok: false, status: 404, json: async () => ({}) }))
    load({ attrs: { 'data-consent': 'none' }, fetchImpl: f })
    jar.set('aff_ref', 'old.abc')
    window.affiliate.consent()
    await flush()
    expect(jar.get('aff_ref')).toBe('old.abc')
  })

  it('network error does not throw', async () => {
    const f = vi.fn(() => Promise.reject(new TypeError('offline')))
    expect(() => load({ attrs: { 'data-consent': 'none' }, fetchImpl: f })).not.toThrow()
    await flush()
    expect(jar.has('aff_ref')).toBe(false)
  })

  it('fetch throwing synchronously does not throw', () => {
    const f = vi.fn(() => { throw new Error('boom') })
    expect(() => load({ attrs: { 'data-consent': 'none' }, fetchImpl: f })).not.toThrow()
  })

  it('data-cookie-domain sets domain', async () => {
    load({ attrs: { 'data-consent': 'none', 'data-cookie-domain': '.demoapp.de' } })
    await flush()
    expect(writes.find((w) => w.startsWith('aff_ref='))).toContain('domain=.demoapp.de')
  })

  it('omits Secure on http', async () => {
    load({ url: 'http://localhost:3000/?via=alice', attrs: { 'data-consent': 'none' } })
    await flush()
    expect(writes.find((w) => w.startsWith('aff_ref='))).not.toMatch(/secure/i)
  })

  it('ref() returns the cookie value or null', () => {
    load({ url: 'https://demoapp.de/' })
    expect(window.affiliate.ref()).toBeNull()
    jar.set('aff_ref', 'x.y')
    expect(window.affiliate.ref()).toBe('x.y')
  })

  it('file stays small', () => {
    expect(readFileSync(file).length).toBeLessThan(3072)
  })
})
