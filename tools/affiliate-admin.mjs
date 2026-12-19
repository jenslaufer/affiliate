#!/usr/bin/env node
// Admin client for an affiliate instance. Wrapper names equal OpenAPI operationIds.
// Usage: node tools/affiliate-admin.mjs <operationId> [--json '<body>'] [--param k=v] [--confirm] --env .env
// It calls PUBLIC_BASE_URL only: admin routes accept the admin token on any host, other programs are
// selected by a `program` slug. No --base, so injected text cannot send the token elsewhere.
// Never prints tokens or secrets; errors carry status and the problem's type, title, code and detail (token redacted).
import fs from 'node:fs'
import { parseArgs } from 'node:util'
import { fileURLToPath } from 'node:url'
import { serviceToken, readEnv } from './launch-kit.mjs'

export const WRAPPERS = [
  'listPrograms', 'createProgram', 'updateProgram', 'createIssuer', 'listIssuers',
  'createProduct', 'updateProduct', 'listProducts', 'createRule', 'listRules',
  'listPartners', 'getPartner', 'approvePartner', 'rejectPartner', 'suspendPartner',
  'reactivatePartner', 'setPartnerRate', 'createPartnerCode', 'createPayoutRun',
  'listPayouts', 'markPayoutPaid', 'exportPayoutsCsv', 'getOverview',
]
export const IRREVERSIBLE = new Set(['approvePartner', 'rejectPartner', 'suspendPartner', 'markPayoutPaid'])

// operationId -> [METHOD, path template], read from the spec so wrappers cannot drift.
function loadOperations() {
  const ops = {}
  let path
  let method
  for (const line of fs.readFileSync(new URL('../api/openapi.yaml', import.meta.url), 'utf8').split('\n')) {
    path = line.match(/^ {2}(\/\S*):\s*$/)?.[1] ?? path
    method = line.match(/^ {4}(get|post|put|patch|delete):\s*$/)?.[1] ?? method
    const id = line.match(/^ {6}operationId:\s*(\w+)/)?.[1]
    if (id) ops[id] = [method.toUpperCase(), path]
  }
  return ops
}
const OPERATIONS = loadOperations()

const needsConfirm = (op, body) => IRREVERSIBLE.has(op) || (op === 'createPayoutRun' && body?.dry_run !== true)

export function createAdminClient({ baseUrl, token }) {
  async function call(op, { params = {}, body, confirm = false } = {}) {
    const entry = WRAPPERS.includes(op) ? OPERATIONS[op] : undefined
    if (!entry) throw new Error(`unknown operation: ${op}`)
    if (needsConfirm(op, body) && confirm !== true) throw new Error(`${op}: needs confirm`)
    const rest = { ...params }
    const path = entry[1].replace(/\{(\w+)\}/g, (_, name) => {
      if (rest[name] === undefined) throw new Error(`${op}: missing path param ${name}`)
      const v = encodeURIComponent(rest[name])
      delete rest[name]
      return v
    })
    const qs = new URLSearchParams(rest).toString()
    const headers = { authorization: `Bearer ${token}` }
    if (body !== undefined) headers['content-type'] = 'application/json'
    const res = await fetch(`${baseUrl.replace(/\/$/, '')}${path}${qs ? `?${qs}` : ''}`, {
      method: entry[0], headers, body: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await res.text()
    if (!res.ok) {
      let p = {}
      try { p = JSON.parse(text) } catch { /* not a problem document */ }
      const field = (k) => (typeof p[k] === 'string' && p[k] ? ` ${k} ${p[k].split(token).join('[redacted]')}` : '')
      const err = new Error(`${op} failed: status ${res.status}${field('type')}${field('title')}${field('code')}${field('detail')}`)
      err.status = res.status
      err.type = p.type
      throw err
    }
    return /json/.test(res.headers.get('content-type') || '') ? JSON.parse(text) : text
  }
  return { call, ...Object.fromEntries(WRAPPERS.map((op) => [op, (opts) => call(op, opts)])) }
}

async function main() {
  const { positionals, values } = parseArgs({
    allowPositionals: true,
    options: {
      env: { type: 'string', default: '.env' }, json: { type: 'string' },
      param: { type: 'string', multiple: true, default: [] }, confirm: { type: 'boolean', default: false },
    },
  })
  const [op] = positionals
  if (!op) throw new Error('usage: affiliate-admin.mjs <operationId> [--json body] [--param k=v] [--confirm] --env .env')
  const env = readEnv(values.env)
  const need = ['LAUNCH_KIT_URL', 'LAUNCH_KIT_TENANT', 'AFFILIATE_AGENT_CLIENT_ID', 'AFFILIATE_AGENT_CLIENT_SECRET', 'PUBLIC_BASE_URL']
  const missing = need.filter((k) => !env[k])
  if (missing.length) throw new Error(`missing in ${values.env}: ${missing.join(', ')}`)
  const params = Object.fromEntries(values.param.map((p) => {
    const i = p.indexOf('=')
    if (i < 1) throw new Error(`bad --param ${p}, want k=v`)
    return [p.slice(0, i), p.slice(i + 1)]
  }))
  const body = values.json === undefined ? undefined : JSON.parse(values.json)
  const { token } = await serviceToken({
    base: env.LAUNCH_KIT_URL, slug: env.LAUNCH_KIT_TENANT,
    clientId: env.AFFILIATE_AGENT_CLIENT_ID, clientSecret: env.AFFILIATE_AGENT_CLIENT_SECRET,
  })
  const out = await createAdminClient({ baseUrl: env.PUBLIC_BASE_URL, token }).call(op, { params, body, confirm: values.confirm })
  console.log(typeof out === 'string' ? out : JSON.stringify(out, null, 2))
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  main().catch((e) => { console.error(e.message); process.exit(1) })
}
