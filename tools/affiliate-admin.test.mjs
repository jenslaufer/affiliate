import { test, before, after, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import http from 'node:http'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { execFile } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { createAdminClient, WRAPPERS } from './affiliate-admin.mjs'

const CLI = fileURLToPath(new URL('./affiliate-admin.mjs', import.meta.url))
const SPEC = fileURLToPath(new URL('../api/openapi.yaml', import.meta.url))
const TOKEN = 'fake-admin-token-77'
const SECRET = 'fake-secret-9f3a'

let server, base, requests, respond

before(async () => {
  server = http.createServer(async (req, res) => {
    let raw = ''
    for await (const c of req) raw += c
    requests.push({ method: req.method, url: req.url, body: raw, auth: req.headers.authorization })
    if (req.url.startsWith('/t/acme/auth/token')) {
      res.writeHead(200, { 'content-type': 'application/json' })
      return res.end(JSON.stringify({ access_token: TOKEN }))
    }
    const [code, type, body] = respond(req)
    res.writeHead(code, { 'content-type': type })
    res.end(body)
  })
  await new Promise((r) => server.listen(0, '127.0.0.1', r))
  base = `http://127.0.0.1:${server.address().port}`
})
after(() => server.close())
beforeEach(() => {
  requests = []
  respond = () => [200, 'application/json', '{"ok":true}']
})

test('wrappers send operationId paths and bearer', async () => {
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  await c.listPartners({ params: { status: 'pending' } })
  await c.updateProduct({ params: { id: 'p 1' }, body: { name: 'X' } })
  await c.setPartnerRate({ params: { id: 'a', productId: 'b' }, body: { rate: 1 } })
  assert.deepEqual(requests.map((r) => [r.method, r.url]), [
    ['GET', '/v1/admin/partners?status=pending'],
    ['PUT', '/v1/admin/products/p%201'],
    ['PUT', '/v1/admin/partners/a/rates/b'],
  ])
  assert.ok(requests.every((r) => r.auth === `Bearer ${TOKEN}`))
  assert.equal(requests[1].body, '{"name":"X"}')
})

test('missing path param fails before any request', async () => {
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  await assert.rejects(c.getPartner({}), /id/)
  assert.equal(requests.length, 0)
})

test('irreversible ops refuse without confirm', async () => {
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  for (const op of ['approvePartner', 'rejectPartner', 'suspendPartner', 'markPayoutPaid', 'updateProgram']) {
    await assert.rejects(c[op]({ params: { id: 'x' } }), /needs confirm/)
  }
  await assert.rejects(c.createPayoutRun({ body: { period: '2026-11', dry_run: false, program: 'p' } }), /needs confirm/)
  assert.equal(requests.length, 0)
  await c.approvePartner({ params: { id: 'x' }, confirm: true })
  assert.equal(requests.length, 1)
})

test('payout run dry_run passes without confirm', async () => {
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  await c.createPayoutRun({ body: { period: '2026-11', dry_run: true, program: 'p' } })
  assert.equal(requests[0].url, '/v1/admin/payout-runs')
})

test('problem responses surface type and status, redact the token', async () => {
  respond = () => [401, 'application/problem+json', JSON.stringify({ type: 'unauthorized', title: 'Bad token', status: 401, detail: `rejected ${TOKEN} here` })]
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  await assert.rejects(c.listPartners(), (e) => {
    assert.equal(e.status, 401)
    assert.equal(e.type, 'unauthorized')
    assert.match(e.message, /status 401/)
    assert.match(e.message, /unauthorized/)
    assert.ok(!e.message.includes(TOKEN) && !/bearer/i.test(e.message))
    assert.match(e.message, /rejected \[redacted\] here/)
    return true
  })
})

test('problem code and detail appear in the error', async () => {
  respond = () => [422, 'application/problem+json', JSON.stringify({ type: 'about:blank', title: 'Unprocessable', code: 'unknown_stripe_account', detail: "can't decode JSON body" })]
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  await assert.rejects(c.createProduct({ body: {} }), (e) => {
    assert.match(e.message, /status 422/)
    assert.match(e.message, /unknown_stripe_account/)
    assert.match(e.message, /can't decode JSON body/)
    return true
  })
})

test('operations outside the wrapper set are refused before any request', async () => {
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  for (const op of ['createAdjustment', 'deletePartnerRate', 'unblockReferral', 'setPartnerTax', 'nope']) {
    await assert.rejects(c.call(op, { params: { id: 'x' }, body: {} }), /unknown operation/)
  }
  assert.equal(requests.length, 0)
})

test('non-JSON responses come back as raw text', async () => {
  respond = () => [200, 'text/csv', 'a,b\n1,2\n']
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  assert.equal(await c.exportPayoutsCsv({ params: { period: '2026-11' } }), 'a,b\n1,2\n')
})

test('every wrapper name is an operationId in api/openapi.yaml', () => {
  const ids = new Set([...fs.readFileSync(SPEC, 'utf8').matchAll(/operationId:\s*(\w+)/g)].map((m) => m[1]))
  assert.equal(WRAPPERS.length, 23)
  for (const w of WRAPPERS) assert.ok(ids.has(w), w)
  const c = createAdminClient({ baseUrl: base, token: TOKEN })
  for (const w of WRAPPERS) assert.equal(typeof c[w], 'function', w)
})

test('CLI fetches a service token and calls the op on PUBLIC_BASE_URL', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'aff-'))
  const env = path.join(dir, '.env')
  const agentEnv = path.join(dir, '.env.agent')
  fs.writeFileSync(env, `PUBLIC_BASE_URL=${base}\n`)
  fs.writeFileSync(agentEnv, [
    `LAUNCH_KIT_URL=${base}`, 'LAUNCH_KIT_TENANT=acme', 'AFFILIATE_AGENT_CLIENT_ID=cid',
    `AFFILIATE_AGENT_CLIENT_SECRET=${SECRET}`, '',
  ].join('\n'))
  const run = (...args) => new Promise((resolve) =>
    execFile('node', [CLI, ...args, '--env', env], (err, stdout, stderr) => resolve({ code: err ? err.code : 0, stdout, stderr })))

  const ok = await run('listPartners', '--param', 'status=pending')
  assert.equal(ok.code, 0, ok.stderr)
  assert.deepEqual(JSON.parse(ok.stdout), { ok: true })
  assert.ok(requests.some((r) => r.url === '/v1/admin/partners?status=pending' && r.auth === `Bearer ${TOKEN}`))

  const refused = await run('approvePartner', '--param', 'id=x')
  assert.notEqual(refused.code, 0)
  assert.match(refused.stderr, /needs confirm/)

  respond = () => [403, 'application/problem+json', '{"type":"forbidden","status":403}']
  const bad = await run('listPartners')
  assert.notEqual(bad.code, 0)
  assert.match(bad.stderr, /403/)
  const n = requests.length
  const other = await run('listPartners', '--base', 'http://127.0.0.1:1')
  assert.notEqual(other.code, 0)
  assert.match(other.stderr, /--base/)
  assert.equal(requests.length, n)

  fs.appendFileSync(agentEnv, `AFFILIATE_AGENT_CLIENT_SECRET=${SECRET}-dup\n`)
  const dup = await run('listPartners')
  assert.notEqual(dup.code, 0)
  assert.match(dup.stderr, /duplicate key AFFILIATE_AGENT_CLIENT_SECRET/)
  assert.equal(requests.length, n)
  fs.writeFileSync(agentEnv, `LAUNCH_KIT_URL=${base}\nLAUNCH_KIT_TENANT=acme\nAFFILIATE_AGENT_CLIENT_ID=cid\nAFFILIATE_AGENT_CLIENT_SECRET=${SECRET}\n`)
  const badJson = await run('createProduct', '--json', `{"name": "${SECRET}`)
  assert.notEqual(badJson.code, 0)
  assert.match(badJson.stderr, /^invalid --json$/m)
  assert.ok(!badJson.stderr.includes(SECRET))
  const custom = path.join(dir, 'elsewhere')
  fs.renameSync(agentEnv, custom)
  respond = () => [200, 'application/json', '{"ok":true}']
  const viaFlag = await run('listPartners', '--agent-env', custom)
  assert.equal(viaFlag.code, 0, viaFlag.stderr)

  // Agent keys only in .env (old layout): one-line hint, no request.
  fs.writeFileSync(env, `PUBLIC_BASE_URL=${base}\nAFFILIATE_AGENT_CLIENT_ID=cid\nAFFILIATE_AGENT_CLIENT_SECRET=${SECRET}\n`)
  const m = requests.length
  const legacy = await run('listPartners')
  assert.notEqual(legacy.code, 0)
  assert.match(legacy.stderr, /launch-kit\.mjs connect/)
  assert.equal(legacy.stderr.trim().split('\n').length, 1)
  assert.equal(requests.length, m)
  // Keys in .env while .env.agent exists: warn on stderr, names only, and continue.
  fs.writeFileSync(env, `PUBLIC_BASE_URL=${base}\nLAUNCH_KIT_ADMIN_PASSWORD=${SECRET}-pw\n`)
  fs.renameSync(custom, agentEnv)
  const warned = await run('listPartners')
  assert.equal(warned.code, 0, warned.stderr)
  assert.match(warned.stderr, /warning: .*LAUNCH_KIT_ADMIN_PASSWORD/)
  assert.ok(!warned.stderr.includes(`${SECRET}-pw`))
  for (const out of [ok, refused, bad, other, dup, badJson, viaFlag, legacy, warned]) assert.ok(!(out.stdout + out.stderr).includes(SECRET) && !(out.stdout + out.stderr).includes(TOKEN))
})
