#!/usr/bin/env node
// Admin client for an affiliate instance. Wrapper names equal OpenAPI operationIds.
// Usage: node tools/affiliate-admin.mjs <operationId> [--json '<body>'] [--param k=v] [--confirm] [--agent-env .env.agent] --env .env
// PUBLIC_BASE_URL comes from .env, the Launch Kit and agent keys from .env.agent (next to it).
// It calls PUBLIC_BASE_URL only: admin routes accept the admin token on any host, other programs are
// selected by a `program` slug. No --base, so injected text cannot send the token elsewhere.
// Never prints tokens or secrets; errors carry status and the problem's type, title, code and detail (token redacted).
import fs from 'node:fs'
import { parseArgs } from 'node:util'
import { fileURLToPath } from 'node:url'
import { serviceToken, readEnv, readAgentEnv, agentEnvPath, isAgentKey } from './launch-kit.mjs'

export const WRAPPERS = [
  'listPrograms', 'createProgram', 'updateProgram', 'createIssuer', 'listIssuers',
  'createProduct', 'updateProduct', 'listProducts', 'createRule', 'listRules',
  'listPartners', 'getPartner', 'approvePartner', 'rejectPartner', 'suspendPartner',
  'reactivatePartner', 'setPartnerRate', 'createPartnerCode', 'createPayoutRun',
  'listPayouts', 'markPayoutPaid', 'exportPayoutsCsv', 'getOverview',
]
// updateProgram can change hosts and OIDC settings and lock admins out, so it asks first too.
export const IRREVERSIBLE = new Set(['approvePartner', 'rejectPartner', 'suspendPartner', 'markPayoutPaid', 'updateProgram'])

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
      param: { type: 'string', multiple: true, default: [] }, confirm: { type: 'boolean', default: false }, 'agent-env': { type: 'string' },
    },
  })
  const [op] = positionals
  if (!op) throw new Error('usage: affiliate-admin.mjs <operationId> [--json body] [--param k=v] [--confirm] --env .env')
  const env = readEnv(values.env)
  const agentFile = agentEnvPath(values.env, values['agent-env'])
  const agent = readAgentEnv(agentFile)
  if (!agent.AFFILIATE_AGENT_CLIENT_ID && Object.keys(env).some(isAgentKey)) {
    throw new Error(`agent keys found in ${values.env}: run \`node tools/launch-kit.mjs connect --env ${values.env}\` to move them to ${agentFile}`)
  }
  const left = Object.keys(env).filter(isAgentKey)
  if (left.length) console.error(`warning: ${values.env} still holds ${left.join(', ')}: run connect to move them to ${agentFile}`)
  const missing = [
    ...['PUBLIC_BASE_URL'].filter((k) => !env[k]).map((k) => `${k} in ${values.env}`),
    ...['LAUNCH_KIT_URL', 'LAUNCH_KIT_TENANT', 'AFFILIATE_AGENT_CLIENT_ID', 'AFFILIATE_AGENT_CLIENT_SECRET'].filter((k) => !agent[k]).map((k) => `${k} in ${agentFile}`),
  ]
  if (missing.length) throw new Error(`missing: ${missing.join(', ')}`)
  const params = Object.fromEntries(values.param.map((p) => {
    const i = p.indexOf('=')
    if (i < 1) throw new Error(`bad --param ${p}, want k=v`)
    return [p.slice(0, i), p.slice(i + 1)]
  }))
  let body
  if (values.json !== undefined) {
    try { body = JSON.parse(values.json) } catch { throw new Error('invalid --json') } // never echo the input
  }
  const { token } = await serviceToken({
    base: agent.LAUNCH_KIT_URL, slug: agent.LAUNCH_KIT_TENANT,
    clientId: agent.AFFILIATE_AGENT_CLIENT_ID, clientSecret: agent.AFFILIATE_AGENT_CLIENT_SECRET,
  })
  const out = await createAdminClient({ baseUrl: env.PUBLIC_BASE_URL, token }).call(op, { params, body, confirm: values.confirm })
  console.log(typeof out === 'string' ? out : JSON.stringify(out, null, 2))
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  main().catch((e) => { console.error(e.message); process.exit(1) })
}
