import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

// program.js caches module state across a test file, so reset modules per test.
async function load() {
  vi.resetModules()
  return import('../program.js')
}

const info = (over = {}) => ({
  slug: 'acme',
  name: 'Acme',
  oidc: { issuer: 'https://auth.test/t/acme/', client_id: 'acme-web', audience: 'acme-api' },
  terms_version: '2026-11-24',
  branding: { font: 'fredoka' },
  ...over,
})

const fetchOk = (body) => vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } }))

beforeEach(() => {
  document.documentElement.removeAttribute('style')
  vi.stubEnv('VITE_API_BASE', '')
})
afterEach(() => {
  vi.unstubAllEnvs()
  document.documentElement.removeAttribute('style')
})

describe('loadProgram', () => {
  it('fetches GET /v1/program, caches it, and applies the branding', async () => {
    const { loadProgram, getProgram } = await load()
    const fetchFn = fetchOk(info({ branding: { primary_color: '#0b5fff', background_color: '#101418', text_color: '#f5f5f5', font: 'fredoka' } }))
    const prog = await loadProgram(fetchFn)
    expect(fetchFn).toHaveBeenCalledWith('/v1/program')
    expect(prog.slug).toBe('acme')
    expect(getProgram()).toBe(prog)
    const style = document.documentElement.style
    expect(style.getPropertyValue('--color-primary')).toBe('#0b5fff')
    expect(style.getPropertyValue('--color-bg')).toBe('#101418')
    expect(style.getPropertyValue('--color-text')).toBe('#f5f5f5')
    expect(style.getPropertyValue('--font-sans')).toContain('Fredoka')
  })

  it('prepends VITE_API_BASE to the request', async () => {
    vi.stubEnv('VITE_API_BASE', 'https://api.test')
    const { loadProgram } = await load()
    const fetchFn = fetchOk(info())
    await loadProgram(fetchFn)
    expect(fetchFn).toHaveBeenCalledWith('https://api.test/v1/program')
  })

  it('falls back to the dev program when the fetch fails', async () => {
    vi.stubEnv('VITE_PROGRAM_NAME', 'DevName')
    vi.stubEnv('VITE_OIDC_ISSUER_URL', 'https://auth.test/t/dev')
    vi.stubEnv('VITE_OIDC_CLIENT_ID', 'dev-web')
    const { loadProgram, programOidc } = await load()
    const prog = await loadProgram(vi.fn(async () => { throw new Error('offline') }))
    expect(prog.name).toBe('DevName')
    expect(programOidc()).toMatchObject({ issuer: 'https://auth.test/t/dev', clientId: 'dev-web' })
  })

  it('falls back to the dev program on a non-OK response', async () => {
    const { loadProgram } = await load()
    const prog = await loadProgram(vi.fn(async () => new Response('', { status: 404 })))
    expect(prog.slug).toBe('dev')
  })
})

describe('programOidc', () => {
  it('returns the loaded program OIDC with the issuer trailing slash stripped', async () => {
    const { loadProgram, programOidc } = await load()
    await loadProgram(fetchOk(info()))
    expect(programOidc()).toEqual({ issuer: 'https://auth.test/t/acme', clientId: 'acme-web', audience: 'acme-api' })
  })

  it('uses the dev fallback before a program is loaded', async () => {
    vi.stubEnv('VITE_OIDC_ISSUER_URL', 'https://auth.test/t/dev/')
    vi.stubEnv('VITE_OIDC_CLIENT_ID', 'dev-web')
    const { programOidc } = await load()
    expect(programOidc()).toMatchObject({ issuer: 'https://auth.test/t/dev', clientId: 'dev-web' })
  })
})

describe('applyBranding', () => {
  it('sets on-primary to a legible colour and uses the system stack for an unknown font', async () => {
    const { applyBranding, FONT_STACKS } = await load()
    const root = document.createElement('html')
    applyBranding({ primary_color: '#000000', font: 'nope' }, root)
    expect(root.style.getPropertyValue('--color-on-primary')).toBe('#ffffff')
    expect(root.style.getPropertyValue('--color-link')).toBe('#000000')
    expect(root.style.getPropertyValue('--font-sans')).toBe(FONT_STACKS.system)
  })

  it('leaves a token unset when its colour is not a valid #RRGGBB', async () => {
    const { applyBranding } = await load()
    const root = document.createElement('html')
    applyBranding({ primary_color: 'red', background_color: '#fff', font: 'system' }, root)
    expect(root.style.getPropertyValue('--color-primary')).toBe('')
    expect(root.style.getPropertyValue('--color-bg')).toBe('')
  })

  it('does nothing without a branding object', async () => {
    const { applyBranding } = await load()
    const root = document.createElement('html')
    applyBranding(undefined, root)
    expect(root.getAttribute('style')).toBeNull()
  })
})
