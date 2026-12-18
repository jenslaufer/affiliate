// A stand-in for the Launch Kit tenant: authorize, token and JWKS, RS256 access tokens.
// The authorize step signs in without a form. The user is `login_hint` (admin | partner1 | ...),
// or else the one a test picked with POST /__user {"user": "..."}.
import { createServer } from 'node:http'
import { createSign, generateKeyPairSync, randomUUID } from 'node:crypto'
import { AUDIENCE, ISSUER, OIDC } from './ports.mjs'

const PREFIX = new URL(ISSUER).pathname
const { publicKey, privateKey } = generateKeyPairSync('rsa', { modulusLength: 2048 })
const jwk = { ...publicKey.export({ format: 'jwk' }), kid: 'e2e', alg: 'RS256', use: 'sig' }
let nextUser = 'partner1'
const logouts = [] // query strings of the end-session requests, for specs to assert

const b64 = (value) => Buffer.from(typeof value === 'string' ? value : JSON.stringify(value)).toString('base64url')

function accessToken(user) {
  const now = Math.floor(Date.now() / 1000)
  const claims = {
    iss: ISSUER, aud: AUDIENCE, sub: `sub-${user}`, email: `${user}@example.test`, token_use: 'access',
    iat: now, exp: now + 3600, ...(user === 'admin' && { role: 'admin' }),
  }
  const input = `${b64({ alg: 'RS256', typ: 'JWT', kid: 'e2e' })}.${b64(claims)}`
  return `${input}.${createSign('RSA-SHA256').update(input).sign(privateKey).toString('base64url')}`
}

const tokens = (user) => ({
  access_token: accessToken(user), id_token: `id.${user}`, refresh_token: `refresh.${user}.${randomUUID()}`, expires_in: 3600, token_type: 'Bearer',
})
const userOf = (value) => value?.split('.')[value.startsWith('refresh.') ? 1 : 0]

async function readBody(req) {
  const chunks = []
  for await (const chunk of req) chunks.push(chunk)
  return Buffer.concat(chunks).toString()
}

createServer(async (req, res) => {
  const url = new URL(req.url, OIDC)
  res.setHeader('access-control-allow-origin', '*')
  res.setHeader('access-control-allow-headers', 'content-type')
  const json = (status, body) => (res.writeHead(status, { 'content-type': 'application/json' }), res.end(JSON.stringify(body)))
  if (req.method === 'OPTIONS') return json(204, {})

  if (url.pathname === `${PREFIX}/jwks`) return json(200, { keys: [jwk] })
  if (url.pathname === '/__user' && req.method === 'POST') {
    nextUser = JSON.parse(await readBody(req)).user
    return json(200, { user: nextUser })
  }
  if (url.pathname === '/__logouts') return json(200, logouts)
  if (url.pathname === `${PREFIX}/auth/logout`) {
    logouts.push(Object.fromEntries(url.searchParams))
    const back = url.searchParams.get('post_logout_redirect_uri')
    if (!back) return json(200, { signedOut: true })
    res.writeHead(302, { location: back })
    return res.end()
  }
  if (url.pathname === `${PREFIX}/auth/authorize`) {
    const user = url.searchParams.get('login_hint') ?? nextUser
    const back = new URL(url.searchParams.get('redirect_uri'))
    back.searchParams.set('code', `${user}.${randomUUID()}`)
    back.searchParams.set('state', url.searchParams.get('state'))
    res.writeHead(302, { location: back })
    return res.end()
  }
  if (url.pathname === `${PREFIX}/auth/token` && req.method === 'POST') {
    const form = new URLSearchParams(await readBody(req))
    const user = userOf(form.get(form.get('grant_type') === 'refresh_token' ? 'refresh_token' : 'code'))
    return user ? json(200, tokens(user)) : json(400, { error: 'invalid_grant' })
  }
  json(404, { error: 'not_found' })
}).listen(Number(new URL(OIDC).port), '127.0.0.1', () => console.log(`mock OIDC on ${OIDC}`))
