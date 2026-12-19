#!/usr/bin/env node
// Launch Kit tenant client: wires an affiliate install to a Launch Kit (OIDC) tenant.
// Usage: node tools/launch-kit.mjs connect --env .env
// Never prints tokens, secrets or passwords. Secrets go only into the env file (mode 600).
import fs from 'node:fs'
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

export async function ensureClient({ base, slug, token, name, redirectUris, isPublic, canUseAdminApi = false }) {
  const list = await call('GET', authUrl(base, slug, '/admin/clients'), { token })
  const found = list.find((c) => c.name === name)
  if (found) return { clientId: found.client_id, clientSecret: null, created: false }
  const r = await call('POST', authUrl(base, slug, '/clients'), {
    token,
    json: { name, redirect_uris: redirectUris, public: isPublic, can_use_admin_api: canUseAdminApi },
  })
  return { clientId: r.client_id, clientSecret: r.client_secret ?? null, created: true }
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

// First occurrence of a key wins, like writeEnv, which updates the first occurrence.
export function readEnv(file) {
  const env = {}
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const m = line.match(/^([A-Za-z_][A-Za-z0-9_]*)=(.*)$/)
    if (m && !(m[1] in env)) env[m[1]] = m[2]
  }
  return env
}

// Update the first KEY= line in place, drop later duplicates of written keys, append missing keys,
// keep everything else. The file is mode 600 before any secret reaches it.
export function writeEnv(file, values) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  if (lines.at(-1) === '') lines.pop()
  const pending = new Map(Object.entries(values))
  const seen = new Set()
  const out = []
  for (const line of lines) {
    const key = line.match(/^([A-Za-z_][A-Za-z0-9_]*)=/)?.[1]
    if (key && key in values) {
      if (seen.has(key)) continue
      seen.add(key)
      pending.delete(key)
      out.push(`${key}=${values[key]}`)
    } else out.push(line)
  }
  for (const [k, v] of pending) out.push(`${k}=${v}`)
  fs.chmodSync(file, 0o600)
  fs.writeFileSync(file, out.join('\n') + '\n', { mode: 0o600 })
}

async function connect(file, { rotate = false } = {}) {
  const env = readEnv(file)
  const need = ['LAUNCH_KIT_URL', 'LAUNCH_KIT_TENANT', 'LAUNCH_KIT_ADMIN_EMAIL', 'LAUNCH_KIT_ADMIN_PASSWORD', 'PUBLIC_BASE_URL']
  const missing = need.filter((k) => !env[k])
  if (missing.length) throw new Error(`missing in ${file}: ${missing.join(', ')}`)
  const base = env.LAUNCH_KIT_URL
  const slug = env.LAUNCH_KIT_TENANT
  const callback = `${env.PUBLIC_BASE_URL.replace(/\/$/, '')}/callback`

  const { token } = await adminLogin({ base, slug, email: env.LAUNCH_KIT_ADMIN_EMAIL, password: env.LAUNCH_KIT_ADMIN_PASSWORD })
  const web = await ensureClient({ base, slug, token, name: 'affiliate-web', redirectUris: [callback], isPublic: true })
  const agent = await ensureClient({ base, slug, token, name: 'affiliate-agent', redirectUris: [callback], isPublic: false, canUseAdminApi: true })

  // A reused confidential client shows its secret never again: keep the one already in the env.
  let agentSecret = agent.clientSecret ?? (env.AFFILIATE_AGENT_CLIENT_ID === agent.clientId ? env.AFFILIATE_AGENT_CLIENT_SECRET : '')
  if (!agentSecret && rotate) {
    const r = await call('POST', authUrl(base, slug, `/admin/clients/${encodeURIComponent(agent.clientId)}/secret`), { token })
    agentSecret = r.client_secret
  }
  if (!agentSecret) {
    throw new Error(`client affiliate-agent (${agent.clientId}) exists but its secret is not in ${file}. Rerun with --rotate-agent-secret to issue a new one. Rotation invalidates the old secret: anything else using it stops working.`)
  }

  const { issuer, jwks_uri } = await discovery({ base, slug })
  const adminIds = (env.ADMIN_CLIENT_IDS || '').split(',').map((s) => s.trim()).filter(Boolean)
  if (!adminIds.includes(agent.clientId)) adminIds.push(agent.clientId)

  writeEnv(file, {
    OIDC_ISSUER: issuer,
    OIDC_JWKS_URI: jwks_uri,
    OIDC_CLIENT_ID: web.clientId,
    OIDC_AUDIENCE: web.clientId,
    OIDC_ISSUER_ORIGIN: new URL(issuer).origin,
    VITE_OIDC_ISSUER_URL: issuer,
    VITE_OIDC_CLIENT_ID: web.clientId,
    ADMIN_CLIENT_IDS: adminIds.join(','),
    AFFILIATE_AGENT_CLIENT_ID: agent.clientId,
    AFFILIATE_AGENT_CLIENT_SECRET: agentSecret,
  })
  console.log(`affiliate-web   ${web.clientId} (${web.created ? 'created' : 'reused'})`)
  console.log(`affiliate-agent ${agent.clientId} (${agent.created ? 'created' : 'reused'})`)
  console.log(`wrote ${file}`)
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  try {
    const { positionals, values } = parseArgs({ allowPositionals: true, options: { env: { type: 'string', default: '.env' }, 'rotate-agent-secret': { type: 'boolean', default: false } } })
    if (positionals[0] !== 'connect') throw new Error('usage: launch-kit.mjs connect [--rotate-agent-secret] --env .env')
    await connect(values.env, { rotate: values['rotate-agent-secret'] })
  } catch (e) {
    console.error(e.message)
    process.exit(1)
  }
}
