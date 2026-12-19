import { test, before, after, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import http from 'node:http'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { execFile } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { adminLogin, ensureClient, serviceToken, discovery, readEnv, writeEnv } from './launch-kit.mjs'

const CLI = fileURLToPath(new URL('./launch-kit.mjs', import.meta.url))
const SLUG = 'acme'
const P = `/t/${SLUG}/auth`
const SECRET = 'fake-secret-9f3a'
const ADMIN_TOKEN = 'fake-admin-token-77'
const SERVICE_TOKEN = 'fake-service-token-55'

let server, base, state

// A fake Launch Kit tenant: login, client list/create, token, discovery.
function reset() {
  state = { clients: [], posts: 0, puts: [], requests: [], rotations: 0, discoveryFails: false }
}

before(async () => {
  server = http.createServer(async (req, res) => {
    let raw = ''
    for await (const c of req) raw += c
    const url = req.url
    const send = (code, body) => {
      res.writeHead(code, { 'content-type': 'application/json' })
      res.end(JSON.stringify(body))
    }
    state.requests.push({ method: req.method, url, body: raw, auth: req.headers.authorization })
    if (req.method === 'POST' && url === `${P}/login`) {
      return send(200, { access_token: ADMIN_TOKEN, token_type: 'Bearer' })
    }
    if (url === `${P}/.well-known/openid-configuration`) {
      if (state.discoveryFails) return send(503, {})
      return send(200, { issuer: `${base}/t/${SLUG}`, jwks_uri: `${base}/t/${SLUG}/auth/jwks` })
    }
    if (req.method === 'POST' && url === `${P}/token`) {
      const f = new URLSearchParams(raw)
      if (f.get('grant_type') !== 'client_credentials' || f.get('client_secret') !== SECRET) {
        return send(401, { error: 'invalid_client' })
      }
      return send(200, { access_token: SERVICE_TOKEN })
    }
    if (url.startsWith(`${P}/admin/clients/`) && url.endsWith('/secret')) state.rotations++
    if (req.headers.authorization !== `Bearer ${ADMIN_TOKEN}`) return send(401, { error: 'invalid_token' })
    if (req.method === 'GET' && url === `${P}/admin/clients`) return send(200, state.clients)
    if (req.method === 'POST' && url === `${P}/clients`) {
      state.posts++
      const b = JSON.parse(raw)
      const c = {
        client_id: `id-${b.name}`, name: b.name, redirect_uris: b.redirect_uris,
        post_logout_redirect_uris: b.post_logout_redirect_uris ?? [],
        public: !!b.public, can_use_admin_api: !!b.can_use_admin_api,
      }
      state.clients.push(c)
      return send(201, b.public ? c : { ...c, client_secret: SECRET })
    }
    if (req.method === 'PUT' && url.startsWith(`${P}/admin/clients/`)) {
      const b = JSON.parse(raw)
      state.puts.push({ id: decodeURIComponent(url.split('/').at(-1)), body: b })
      const c = state.clients.find((x) => x.client_id === decodeURIComponent(url.split('/').at(-1)))
      if (!c) return send(404, {})
      Object.assign(c, b)
      return send(200, c)
    }
    if (req.method === 'POST' && url.startsWith(`${P}/admin/clients/`) && url.endsWith('/secret')) {
      return send(200, { client_id: decodeURIComponent(url.split('/').at(-2)), client_secret: SECRET })
    }
    send(404, {})
  })
  await new Promise((r) => server.listen(0, '127.0.0.1', r))
  base = `http://127.0.0.1:${server.address().port}`
})
after(() => server.close())
beforeEach(reset)

test('adminLogin sends no client_id', async () => {
  const { token } = await adminLogin({ base, slug: SLUG, email: 'a@x.io', password: 'pw' })
  assert.equal(token, ADMIN_TOKEN)
  const body = JSON.parse(state.requests[0].body)
  assert.deepEqual(body, { email: 'a@x.io', password: 'pw' })
})

test('ensureClient creates a public client', async () => {
  const r = await ensureClient({
    base, slug: SLUG, token: ADMIN_TOKEN, name: 'web', redirectUris: ['https://a/callback'], isPublic: true,
  })
  assert.deepEqual(r, { clientId: 'id-web', clientSecret: null, created: true, updated: [] })
  const post = JSON.parse(state.requests.find((q) => q.method === 'POST').body)
  assert.deepEqual(post, { name: 'web', redirect_uris: ['https://a/callback'], post_logout_redirect_uris: [], public: true, can_use_admin_api: false })
})

test('ensureClient creates a confidential client with its secret', async () => {
  const r = await ensureClient({
    base, slug: SLUG, token: ADMIN_TOKEN, name: 'agent', redirectUris: ['https://a/callback'], isPublic: false, canUseAdminApi: true,
  })
  assert.deepEqual(r, { clientId: 'id-agent', clientSecret: SECRET, created: true, updated: [] })
})

test('ensureClient reuses an existing client by name', async () => {
  const args = { base, slug: SLUG, token: ADMIN_TOKEN, name: 'web', redirectUris: ['https://a/callback'], isPublic: true }
  await ensureClient(args)
  const again = await ensureClient(args)
  assert.deepEqual(again, { clientId: 'id-web', clientSecret: null, created: false, updated: [] })
  assert.equal(state.posts, 1)
  assert.equal(state.puts.length, 0)
})

test('serviceToken posts client_credentials as a form', async () => {
  const { token } = await serviceToken({ base, slug: SLUG, clientId: 'id-agent', clientSecret: SECRET })
  assert.equal(token, SERVICE_TOKEN)
  const f = new URLSearchParams(state.requests[0].body)
  assert.equal(f.get('client_id'), 'id-agent')
})

test('serviceToken error does not leak the secret', async () => {
  await assert.rejects(
    serviceToken({ base, slug: SLUG, clientId: 'x', clientSecret: 'wrong-secret-zz' }),
    (e) => !e.message.includes('wrong-secret-zz') && /401/.test(e.message),
  )
})

test('discovery returns issuer and jwks_uri', async () => {
  const d = await discovery({ base, slug: SLUG })
  assert.deepEqual(d, { issuer: `${base}/t/${SLUG}`, jwks_uri: `${base}/t/${SLUG}/auth/jwks` })
})

// --- CLI ---

// .env holds the container values, .env.agent (next to it) the Launch Kit and agent keys.
// legacy: put the agent keys into .env, as before the split.
function tmpEnv(extra = '', { legacy = false, agentExtra = '' } = {}) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'lk-'))
  const file = path.join(dir, '.env')
  const agentLines = [
    `LAUNCH_KIT_URL=${base}`,
    `LAUNCH_KIT_TENANT=${SLUG}`,
    'LAUNCH_KIT_ADMIN_EMAIL=a@x.io',
    'LAUNCH_KIT_ADMIN_PASSWORD=hunter2-pw',
    agentExtra,
  ]
  fs.writeFileSync(file, [
    '# my comment',
    'UNRELATED=keep me',
    'PUBLIC_BASE_URL=https://aff.example.com',
    'OIDC_CLIENT_ID=',
    ...(legacy ? agentLines : []),
    extra,
  ].join('\n') + '\n')
  if (!legacy) fs.writeFileSync(path.join(dir, '.env.agent'), agentLines.join('\n') + '\n', { mode: 0o600 })
  return file
}
const agentFileOf = (file) => path.join(path.dirname(file), '.env.agent')

const run = (file, ...flags) => new Promise((resolve) =>
  execFile(process.execPath, [CLI, 'connect', ...flags, '--env', file], (err, stdout, stderr) =>
    resolve({ code: err ? err.code : 0, stdout, stderr })))

const parseEnv = (file) => Object.fromEntries(
  fs.readFileSync(file, 'utf8').split('\n').filter((l) => /^[A-Z_]+=/.test(l)).map((l) => [l.slice(0, l.indexOf('=')), l.slice(l.indexOf('=') + 1)]))

test('connect writes env with mode 600 and keeps unrelated lines', async () => {
  const file = tmpEnv('ADMIN_CLIENT_IDS=other-id')
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  assert.equal(fs.statSync(file).mode & 0o777, 0o600)
  const text = fs.readFileSync(file, 'utf8')
  assert.match(text, /^# my comment$/m)
  assert.match(text, /^UNRELATED=keep me$/m)
  const e = parseEnv(file)
  assert.equal(e.OIDC_ISSUER, `${base}/t/${SLUG}`)
  assert.equal(e.OIDC_JWKS_URI, `${base}/t/${SLUG}/auth/jwks`)
  assert.equal(e.OIDC_CLIENT_ID, 'id-affiliate-web')
  assert.equal(e.OIDC_AUDIENCE, 'id-affiliate-web')
  assert.equal(e.OIDC_ISSUER_ORIGIN, base)
  assert.equal(e.VITE_OIDC_ISSUER_URL, `${base}/t/${SLUG}`)
  assert.equal(e.VITE_OIDC_CLIENT_ID, 'id-affiliate-web')
  assert.equal(e.ADMIN_CLIENT_IDS, 'other-id,id-affiliate-agent')
  assert.ok(!Object.keys(e).some((k) => /^(AFFILIATE_AGENT_|LAUNCH_KIT_)/.test(k)), 'agent keys must stay out of .env')
  const a = parseEnv(agentFileOf(file))
  assert.equal(a.AFFILIATE_AGENT_CLIENT_ID, 'id-affiliate-agent')
  assert.equal(a.AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.equal(fs.statSync(agentFileOf(file)).mode & 0o777, 0o600)
  assert.equal((text.match(/^OIDC_CLIENT_ID=/gm) || []).length, 1)
  const web = state.clients.find((c) => c.name === 'affiliate-web')
  assert.deepEqual(web.redirect_uris, ['https://aff.example.com/callback'])
  assert.equal(web.public, true)
  assert.deepEqual(web.post_logout_redirect_uris, ['https://aff.example.com/'])
  const agentPost = JSON.parse(state.requests.find((q) => q.method === 'POST' && q.body.includes('affiliate-agent')).body)
  assert.equal(agentPost.can_use_admin_api, false)
  assert.equal(state.clients.find((c) => c.name === 'affiliate-agent').can_use_admin_api, false)
  assert.equal(a.LAUNCH_KIT_ADMIN_PASSWORD, '')
  assert.match(r.stdout, /Blanked LAUNCH_KIT_ADMIN_PASSWORD/)
})

test('connect blanks the admin password only after success', async () => {
  state.discoveryFails = true
  const file = tmpEnv()
  await run(file)
  assert.equal(parseEnv(agentFileOf(file)).LAUNCH_KIT_ADMIN_PASSWORD, 'hunter2-pw')
})

test('--agent-env overrides the agent file path', async () => {
  const file = tmpEnv()
  const other = path.join(path.dirname(file), 'custom.agent')
  fs.renameSync(agentFileOf(file), other)
  const r = await run(file, '--agent-env', other)
  assert.equal(r.code, 0, r.stderr)
  assert.equal(parseEnv(other).AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.ok(!fs.existsSync(agentFileOf(file)))
})

test('connect moves legacy agent keys from .env to .env.agent without printing values', async () => {
  state.clients.push({ client_id: 'id-affiliate-agent', name: 'affiliate-agent', redirect_uris: [], public: false })
  const file = tmpEnv(`AFFILIATE_AGENT_CLIENT_ID=id-affiliate-agent\nAFFILIATE_AGENT_CLIENT_SECRET=${SECRET}`, { legacy: true })
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  assert.match(r.stdout, /moved LAUNCH_KIT_URL, .*AFFILIATE_AGENT_CLIENT_SECRET from /)
  const e = parseEnv(file)
  assert.ok(!Object.keys(e).some((k) => /^(AFFILIATE_AGENT_|LAUNCH_KIT_)/.test(k)))
  assert.equal(e.UNRELATED, 'keep me')
  const a = parseEnv(agentFileOf(file))
  assert.equal(a.LAUNCH_KIT_URL, base)
  assert.equal(a.AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.equal(fs.statSync(agentFileOf(file)).mode & 0o777, 0o600)
  assert.equal(state.posts, 1, 'only the web client is created: the migrated secret is reused')
  for (const s of [SECRET, 'hunter2-pw']) assert.ok(!r.stdout.includes(s) && !r.stderr.includes(s), 'leaked')
})

test('migration fills an empty-keyed .env.agent from .env and loses nothing', async () => {
  state.clients.push({ client_id: 'id-affiliate-agent', name: 'affiliate-agent', redirect_uris: [], public: false })
  const file = tmpEnv(`AFFILIATE_AGENT_CLIENT_ID=id-affiliate-agent\nAFFILIATE_AGENT_CLIENT_SECRET=${SECRET}`, { legacy: true })
  fs.writeFileSync(agentFileOf(file), 'LAUNCH_KIT_URL=\nLAUNCH_KIT_TENANT=\nLAUNCH_KIT_ADMIN_EMAIL=\nLAUNCH_KIT_ADMIN_PASSWORD=\nAFFILIATE_AGENT_CLIENT_ID=\nAFFILIATE_AGENT_CLIENT_SECRET=\n', { mode: 0o600 })
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  const a = parseEnv(agentFileOf(file))
  assert.equal(a.LAUNCH_KIT_URL, base)
  assert.equal(a.AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.ok(!Object.keys(parseEnv(file)).some((k) => /^(AFFILIATE_AGENT_|LAUNCH_KIT_)/.test(k)))
})

test('migration keeps both files when a key holds different non-empty values', async () => {
  const file = tmpEnv(`AFFILIATE_AGENT_CLIENT_SECRET=${SECRET}`, { legacy: true })
  fs.writeFileSync(agentFileOf(file), 'AFFILIATE_AGENT_CLIENT_SECRET=other-secret\n', { mode: 0o600 })
  const r = await run(file)
  assert.match(r.stdout, /AFFILIATE_AGENT_CLIENT_SECRET differs/)
  assert.equal(parseEnv(file).AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.ok(!r.stdout.includes(SECRET) && !r.stdout.includes('other-secret'))
})

test('migration alone exits 0 when the password is blank and the agent client is present', async () => {
  const file = tmpEnv('', { legacy: true })
  writeEnv(file, { LAUNCH_KIT_ADMIN_PASSWORD: '', AFFILIATE_AGENT_CLIENT_ID: 'id-affiliate-agent', AFFILIATE_AGENT_CLIENT_SECRET: SECRET })
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  assert.match(r.stdout, /migrated; nothing else to do/)
  assert.equal(state.requests.length, 0)
  assert.equal(parseEnv(agentFileOf(file)).AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.ok(!('AFFILIATE_AGENT_CLIENT_SECRET' in parseEnv(file)))
})

test('migration with a blank password and no agent client still asks for the password', async () => {
  const file = tmpEnv('', { legacy: true })
  writeEnv(file, { LAUNCH_KIT_ADMIN_PASSWORD: '' })
  const r = await run(file)
  assert.equal(r.code, 1)
  assert.match(r.stderr, /LAUNCH_KIT_ADMIN_PASSWORD/)
})

test('writeEnv quotes values that would not round-trip', () => {
  const file = tmpEnv()
  const vals = { A: 'pw # not a comment', B: ' lead', C: '"q', D: 'plain#ok' }
  writeEnv(file, vals)
  const e = readEnv(file)
  for (const k of Object.keys(vals)) assert.equal(e[k], vals[k], k)
  assert.match(fs.readFileSync(file, 'utf8'), /^D=plain#ok$/m)
})

test('writeEnv round-trips an inner quote with a comment marker or throws naming the key only', () => {
  const file = tmpEnv()
  const v = 'a" #b'
  writeEnv(file, { Q: v })
  assert.equal(readEnv(file).Q, v)
  const bad = `x" #y' #z`
  const before = fs.readFileSync(file, 'utf8')
  assert.throws(() => writeEnv(file, { Q2: bad }), (e) => /Q2/.test(e.message) && !e.message.includes('x"'))
  assert.equal(fs.readFileSync(file, 'utf8'), before)
})

test('migration carries a value with an inner quote and a comment marker exactly', async () => {
  const file = tmpEnv(`AFFILIATE_AGENT_CLIENT_ID=id-affiliate-agent\nAFFILIATE_AGENT_CLIENT_SECRET='a" #b'`, { legacy: true })
  writeEnv(file, { LAUNCH_KIT_ADMIN_PASSWORD: '' })
  await run(file)
  assert.equal(readEnv(agentFileOf(file)).AFFILIATE_AGENT_CLIENT_SECRET, 'a" #b')
  assert.ok(!('AFFILIATE_AGENT_CLIENT_SECRET' in readEnv(file)))
})

test('connect adds a changed callback to a reused web client with one PUT', async () => {
  state.clients.push({
    client_id: 'id-affiliate-web', name: 'affiliate-web', public: true, can_use_admin_api: false,
    redirect_uris: ['http://localhost:3000/callback'], post_logout_redirect_uris: ['http://localhost:3000/'],
  })
  const r = await run(tmpEnv())
  assert.equal(r.code, 0, r.stderr)
  assert.deepEqual(state.puts, [{
    id: 'id-affiliate-web',
    body: {
      redirect_uris: ['http://localhost:3000/callback', 'https://aff.example.com/callback'],
      post_logout_redirect_uris: ['http://localhost:3000/', 'https://aff.example.com/'],
    },
  }])
  assert.match(r.stdout, /reused, updated redirect_uris, post_logout_redirect_uris/)
})

test('connect sends no PUT when the reused web client already has the URIs', async () => {
  state.clients.push({
    client_id: 'id-affiliate-web', name: 'affiliate-web', public: true, can_use_admin_api: false,
    redirect_uris: ['https://aff.example.com/callback'], post_logout_redirect_uris: ['https://aff.example.com/'],
  })
  const r = await run(tmpEnv())
  assert.equal(r.code, 0, r.stderr)
  assert.equal(state.puts.length, 0)
})

test('connect revokes the Launch Kit admin API grant of a reused agent client', async () => {
  state.clients.push({ client_id: 'id-affiliate-agent', name: 'affiliate-agent', redirect_uris: ['x'], public: false, can_use_admin_api: true })
  const file = tmpEnv('', { agentExtra: `AFFILIATE_AGENT_CLIENT_ID=id-affiliate-agent\nAFFILIATE_AGENT_CLIENT_SECRET=${SECRET}` })
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  assert.deepEqual(state.puts, [{ id: 'id-affiliate-agent', body: { can_use_admin_api: false } }])
  assert.match(r.stdout, /affiliate-agent .*updated can_use_admin_api/)
})

test('a discovery failure stops connect before any client is created', async () => {
  state.discoveryFails = true
  const r = await run(tmpEnv())
  assert.equal(r.code, 1)
  assert.equal(state.posts, 0)
})

test('connect is idempotent and adds no duplicate admin id', async () => {
  const file = tmpEnv()
  await run(file)
  const blank = await run(file)
  assert.equal(blank.code, 1)
  assert.match(blank.stderr, /LAUNCH_KIT_ADMIN_PASSWORD in .*\.env\.agent/)
  writeEnv(agentFileOf(file), { LAUNCH_KIT_ADMIN_PASSWORD: 'hunter2-pw' })
  const r = await run(file)
  assert.equal(r.code, 0, r.stderr)
  const e = parseEnv(file)
  assert.equal(e.ADMIN_CLIENT_IDS, 'id-affiliate-agent')
  assert.equal(parseEnv(agentFileOf(file)).AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.equal(state.posts, 2)
})

test('connect reports a reused confidential client without secret', async () => {
  state.clients.push({ client_id: 'id-affiliate-agent', name: 'affiliate-agent', redirect_uris: [], public: false })
  const file = tmpEnv()
  const r = await run(file)
  assert.equal(r.code, 1)
  assert.match(r.stderr, /affiliate-agent/)
  assert.match(r.stderr, /--rotate-agent-secret/)
  assert.match(r.stderr, /invalidates/)
  assert.equal(state.rotations, 0)
})

test('--rotate-agent-secret rotates once and writes both keys', async () => {
  state.clients.push({ client_id: 'id-affiliate-agent', name: 'affiliate-agent', redirect_uris: [], public: false })
  const file = tmpEnv()
  fs.chmodSync(file, 0o644)
  const r = await run(file, '--rotate-agent-secret')
  assert.equal(r.code, 0, r.stderr)
  assert.equal(state.rotations, 1)
  const a = parseEnv(agentFileOf(file))
  assert.equal(a.AFFILIATE_AGENT_CLIENT_ID, 'id-affiliate-agent')
  assert.equal(a.AFFILIATE_AGENT_CLIENT_SECRET, SECRET)
  assert.equal(fs.statSync(file).mode & 0o777, 0o600)
  assert.equal(fs.statSync(agentFileOf(file)).mode & 0o777, 0o600)
  for (const s of [SECRET, ADMIN_TOKEN, 'hunter2-pw']) assert.ok(!r.stdout.includes(s) && !r.stderr.includes(s), `leaked ${s}`)
  writeEnv(agentFileOf(file), { LAUNCH_KIT_ADMIN_PASSWORD: 'hunter2-pw' })
  const again = await run(file, '--rotate-agent-secret')
  assert.equal(again.code, 0, again.stderr)
  assert.equal(state.rotations, 1)
})

test('no secret in stdout', async () => {
  const file = tmpEnv()
  const r = await run(file)
  for (const s of [SECRET, ADMIN_TOKEN, 'hunter2-pw']) {
    assert.ok(!r.stdout.includes(s) && !r.stderr.includes(s), `leaked ${s}`)
  }
  assert.match(r.stdout, /id-affiliate-web/)
})

test('readEnv strips CR and one pair of surrounding quotes like Compose', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'lk-'))
  const file = path.join(dir, '.env')
  fs.writeFileSync(file, 'A=plain\r\nB="dq"\r\nC=\'sq\'\nD="mixed\'\nE=""\nF=say "hi"\n')
  assert.deepEqual(readEnv(file), { A: 'plain', B: 'dq', C: 'sq', D: '"mixed\'', E: '', F: 'say "hi"' })
})

test('readEnv strips an unquoted inline comment, keeps # in quotes and without whitespace', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'lk-'))
  const file = path.join(dir, '.env')
  fs.writeFileSync(file, 'A=plain # note\nB="has # hash" # note\nC=a#b\nD=\'sq # x\'\nE=   # only comment\nF="x"\n')
  assert.deepEqual(readEnv(file), { A: 'plain', B: 'has # hash', C: 'a#b', D: 'sq # x', E: '', F: 'x' })
})

test('readEnv fails on a duplicate key, naming the key, not the value', () => {
  const file = tmpEnv('', { agentExtra: 'LAUNCH_KIT_ADMIN_PASSWORD=dup-secret-pw' })
  assert.throws(() => readEnv(agentFileOf(file)), (e) => /duplicate key LAUNCH_KIT_ADMIN_PASSWORD/.test(e.message) && !e.message.includes('pw'))
})

test('connect fails on a duplicate key before any request', async () => {
  const r = await run(tmpEnv('PUBLIC_BASE_URL=https://other.example.com'))
  assert.equal(r.code, 1)
  assert.match(r.stderr, /duplicate key PUBLIC_BASE_URL/)
  assert.ok(!r.stderr.includes('other.example.com'))
  assert.equal(state.requests.length, 0)
})

test('writeEnv updates the first occurrence and drops later duplicates', () => {
  const file = tmpEnv('OIDC_CLIENT_ID=late-dup')
  writeEnv(file, { OIDC_CLIENT_ID: 'new' })
  const text = fs.readFileSync(file, 'utf8')
  assert.equal((text.match(/^OIDC_CLIENT_ID=/gm) || []).length, 1)
  assert.equal(readEnv(file).OIDC_CLIENT_ID, 'new')
})

test('writeEnv tightens the file mode before writing', () => {
  const file = tmpEnv()
  fs.chmodSync(file, 0o644)
  writeEnv(file, { AFFILIATE_AGENT_CLIENT_SECRET: SECRET })
  assert.equal(fs.statSync(file).mode & 0o777, 0o600)
})
