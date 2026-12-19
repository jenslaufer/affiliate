#!/usr/bin/env node
// Launch Kit tenant client: wires an affiliate install to a Launch Kit (OIDC) tenant.
// Usage: node tools/launch-kit.mjs connect --env .env
// Never prints tokens, secrets or passwords. Container values go into .env, agent secrets into .env.agent
// (both mode 600). Compose loads .env only, so the agent secrets never reach the API container.
import fs from 'node:fs'
import path from 'node:path'
import { parseArgs } from 'node:util'
import { fileURLToPath } from 'node:url'

const authUrl = (base, slug, p) => `${base.replace(/\/$/, '')}/t/${slug}/auth${p}`

// Error messages carry method, path and status only, never request or response bodies.
async function call(method, url, { json, form, token } = {}) {
  const headers = {}
  let body
  if (json) { headers['content-type'] = 'application/json'; body = JSON.stringify(json) }
  if (form) { headers['content-type'] = 'application/x-www-form-urlencoded'; body = new URLSearchParams(form).toString() }
  if (token) headers.authorization = `Bearer ${token}`
  const res = await fetch(url, { method, headers, body })
  if (!res.ok) throw new Error(`${method} ${new URL(url).pathname} failed: ${res.status}`)
  return res.json()
}

// No client_id: the token carries the tenant issuer as audience, which the admin API requires.
export async function adminLogin({ base, slug, email, password }) {
  const r = await call('POST', authUrl(base, slug, '/login'), { json: { email, password } })
  return { token: r.access_token }
}

// Reuses a client by name. On reuse it revokes an admin API grant the caller did not ask for and, with
// syncUris, adds missing redirect and post-logout URIs. Launch Kit's PUT keeps omitted fields.
export async function ensureClient({ base, slug, token, name, redirectUris, postLogoutUris = [], isPublic, canUseAdminApi = false, syncUris = false }) {
  const list = await call('GET', authUrl(base, slug, '/admin/clients'), { token })
  const found = list.find((c) => c.name === name)
  if (!found) {
    const r = await call('POST', authUrl(base, slug, '/clients'), {
      token,
      json: { name, redirect_uris: redirectUris, post_logout_redirect_uris: postLogoutUris, public: isPublic, can_use_admin_api: canUseAdminApi },
    })
    return { clientId: r.client_id, clientSecret: r.client_secret ?? null, created: true, updated: [] }
  }
  const patch = {}
  const merge = (have, want) => (want.every((u) => have.includes(u)) ? null : [...have, ...want.filter((u) => !have.includes(u))])
  if (syncUris) {
    const ru = merge(found.redirect_uris ?? [], redirectUris)
    const pl = merge(found.post_logout_redirect_uris ?? [], postLogoutUris)
    if (ru) patch.redirect_uris = ru
    if (pl) patch.post_logout_redirect_uris = pl
  }
  if (found.can_use_admin_api && !canUseAdminApi) patch.can_use_admin_api = false
  if (Object.keys(patch).length) {
    await call('PUT', authUrl(base, slug, `/admin/clients/${encodeURIComponent(found.client_id)}`), { token, json: patch })
  }
  return { clientId: found.client_id, clientSecret: null, created: false, updated: Object.keys(patch) }
}

export async function serviceToken({ base, slug, clientId, clientSecret }) {
  const r = await call('POST', authUrl(base, slug, '/token'), {
    form: { grant_type: 'client_credentials', client_id: clientId, client_secret: clientSecret },
  })
  return { token: r.access_token }
}

export async function discovery({ base, slug }) {
  const r = await call('GET', authUrl(base, slug, '/.well-known/openid-configuration'))
  return { issuer: r.issuer, jwks_uri: r.jwks_uri }
}

// Agent keys live in .env.agent (next to .env unless overridden), which Compose never loads.
export const isAgentKey = (k) => /^(LAUNCH_KIT_|AFFILIATE_AGENT_)/.test(k)
export const agentEnvPath = (envFile, override) => override ?? path.join(path.dirname(envFile), '.env.agent')
export const readAgentEnv = (file) => (fs.existsSync(file) ? readEnv(file) : {})

// Values as Docker Compose reads them: a trailing CR is stripped. A quoted value ends at its closing
// quote (a trailing ` #...` comment after it is dropped); an unquoted value loses a ` #...` inline
// comment, but `#` inside quotes or without preceding whitespace stays.
// A duplicate key throws (naming the key, never its value): Compose and these tools would disagree.
export function readEnv(file) {
  const env = {}
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const m = line.replace(/\r$/, '').match(/^([A-Za-z_][A-Za-z0-9_]*)=(.*)$/)
    if (!m) continue
    if (m[1] in env) throw new Error(`duplicate key ${m[1]} in ${file}: keep one line`)
    env[m[1]] = parseValue(m[2])
  }
  return env
}

function parseValue(raw) {
  const quoted = /^(["'])(.*?)\1\s*(#.*)?$/.exec(raw)
  return quoted ? quoted[2] : raw.replace(/\s+#.*$/, '')
}

// The text to write for a value: plain, else quoted, whichever reads back unchanged. Throws naming the key.
function formatValue(key, v) {
  for (const c of [v, `"${v}"`, `'${v}'`]) if (parseValue(c) === v && !c.includes('\n')) return c
  throw new Error(`cannot write ${key}: its value does not survive the env file format`)
}

// Update the first KEY= line in place, drop later duplicates of written keys, append missing keys,
// keep everything else. Keys in `remove` are dropped. A missing file is created. The file is mode 600
// before any secret reaches it.
export function writeEnv(file, values, { remove = [] } = {}) {
  const formatted = Object.fromEntries(Object.entries(values).map(([k, v]) => [k, formatValue(k, v)])) // throws before any write
  if (!fs.existsSync(file)) fs.writeFileSync(file, '', { mode: 0o600 })
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  if (lines.at(-1) === '') lines.pop()
  const pending = new Map(Object.entries(values))
  const seen = new Set()
  const out = []
  for (const line of lines) {
    const key = line.match(/^([A-Za-z_][A-Za-z0-9_]*)=/)?.[1]
    if (key && remove.includes(key)) continue
    if (key && key in values) {
      if (seen.has(key)) continue
      seen.add(key)
      pending.delete(key)
      out.push(`${key}=${formatted[key]}`)
    } else out.push(line)
  }
  for (const [k] of pending) out.push(`${k}=${formatted[k]}`)
  fs.chmodSync(file, 0o600)
  fs.writeFileSync(file, out.join('\n') + '\n', { mode: 0o600 })
}

async function connect(file, agentFile, { rotate = false } = {}) {
  const env = readEnv(file)
  const agentEnv = readAgentEnv(agentFile)

  // Migration: agent keys that an older setup left in .env move to .env.agent (values never printed).
  // An empty value in .env.agent (copied from the example) counts as absent. A key leaves .env only
  // when its value is safe in .env.agent: the agent file is written first, so a failure loses nothing.
  const stray = Object.keys(env).filter(isAgentKey)
  if (stray.length) {
    const carry = {}
    const drop = []
    const conflicts = []
    for (const k of stray) {
      if (!env[k] || agentEnv[k] === env[k]) drop.push(k)
      else if (!agentEnv[k]) { carry[k] = env[k]; drop.push(k) }
      else conflicts.push(k)
    }
    if (Object.keys(carry).length) writeEnv(agentFile, carry)
    if (drop.length) writeEnv(file, {}, { remove: drop })
    Object.assign(agentEnv, carry)
    if (Object.keys(carry).length) console.log(`moved ${Object.keys(carry).join(', ')} from ${file} to ${agentFile}`)
    for (const k of conflicts) console.log(`${k} differs in ${file} and ${agentFile}: kept both, remove the stale one`)
    if (!agentEnv.LAUNCH_KIT_ADMIN_PASSWORD && agentEnv.AFFILIATE_AGENT_CLIENT_ID && agentEnv.AFFILIATE_AGENT_CLIENT_SECRET) {
      console.log('migrated; nothing else to do (type LAUNCH_KIT_ADMIN_PASSWORD into the agent file to rerun connect)')
      return
    }
  }

  const need = [
    ...['LAUNCH_KIT_URL', 'LAUNCH_KIT_TENANT', 'LAUNCH_KIT_ADMIN_EMAIL', 'LAUNCH_KIT_ADMIN_PASSWORD'].filter((k) => !agentEnv[k]).map((k) => [k, agentFile]),
    ...['PUBLIC_BASE_URL'].filter((k) => !env[k]).map((k) => [k, file]),
  ]
  if (need.length) throw new Error(`missing: ${need.map(([k, f]) => `${k} in ${f}`).join(', ')}`)
  const base = agentEnv.LAUNCH_KIT_URL
  const slug = agentEnv.LAUNCH_KIT_TENANT
  const origin = env.PUBLIC_BASE_URL.replace(/\/$/, '')
  const callback = `${origin}/callback`

  // Discovery first: a failure after creating the agent client would lose its one-time secret.
  const { issuer, jwks_uri } = await discovery({ base, slug })
  const { token } = await adminLogin({ base, slug, email: agentEnv.LAUNCH_KIT_ADMIN_EMAIL, password: agentEnv.LAUNCH_KIT_ADMIN_PASSWORD })
  const web = await ensureClient({ base, slug, token, name: 'affiliate-web', redirectUris: [callback], postLogoutUris: [`${origin}/`], isPublic: true, syncUris: true })
  // affiliate needs only client_credentials (aud == sub, listed in ADMIN_CLIENT_IDS), never Launch Kit's admin API.
  const agent = await ensureClient({ base, slug, token, name: 'affiliate-agent', redirectUris: [callback], isPublic: false })

  // A reused confidential client shows its secret never again: keep the one already in .env.agent.
  let agentSecret = agent.clientSecret ?? (agentEnv.AFFILIATE_AGENT_CLIENT_ID === agent.clientId ? agentEnv.AFFILIATE_AGENT_CLIENT_SECRET : '')
  if (!agentSecret && rotate) {
    const r = await call('POST', authUrl(base, slug, `/admin/clients/${encodeURIComponent(agent.clientId)}/secret`), { token })
    agentSecret = r.client_secret
  }
  if (!agentSecret) {
    throw new Error(`client affiliate-agent (${agent.clientId}) exists but its secret is not in ${agentFile}. Rerun with --rotate-agent-secret to issue a new one. Rotation invalidates the old secret: anything else using it stops working.`)
  }

  const adminIds = (env.ADMIN_CLIENT_IDS || '').split(',').map((s) => s.trim()).filter(Boolean)
  if (!adminIds.includes(agent.clientId)) adminIds.push(agent.clientId)

  // The agent secret goes first: it is the one value that cannot be fetched again.
  writeEnv(agentFile, {
    AFFILIATE_AGENT_CLIENT_ID: agent.clientId,
    AFFILIATE_AGENT_CLIENT_SECRET: agentSecret,
    LAUNCH_KIT_ADMIN_PASSWORD: '',
  })
  writeEnv(file, {
    OIDC_ISSUER: issuer,
    OIDC_JWKS_URI: jwks_uri,
    OIDC_CLIENT_ID: web.clientId,
    OIDC_AUDIENCE: web.clientId,
    OIDC_ISSUER_ORIGIN: new URL(issuer).origin,
    VITE_OIDC_ISSUER_URL: issuer,
    VITE_OIDC_CLIENT_ID: web.clientId,
    ADMIN_CLIENT_IDS: adminIds.join(','),
  })
  const status = (c) => (c.created ? 'created' : c.updated.length ? `reused, updated ${c.updated.join(', ')}` : 'reused')
  console.log(`affiliate-web   ${web.clientId} (${status(web)})`)
  console.log(`affiliate-agent ${agent.clientId} (${status(agent)})`)
  console.log(`wrote ${file} and ${agentFile}`)
  console.log(`Blanked LAUNCH_KIT_ADMIN_PASSWORD in ${agentFile}; a rerun asks for it again.`)
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  try {
    const { positionals, values } = parseArgs({ allowPositionals: true, options: { env: { type: 'string', default: '.env' }, 'agent-env': { type: 'string' }, 'rotate-agent-secret': { type: 'boolean', default: false } } })
    if (positionals[0] !== 'connect') throw new Error('usage: launch-kit.mjs connect [--rotate-agent-secret] [--agent-env .env.agent] --env .env')
    await connect(values.env, agentEnvPath(values.env, values['agent-env']), { rotate: values['rotate-agent-secret'] })
  } catch (e) {
    console.error(e.message)
    process.exit(1)
  }
}
